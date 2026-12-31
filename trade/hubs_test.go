package trade_test

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"

	"github.com/rusher2004/new-eden-agent-toolkit/character"
	"github.com/rusher2004/new-eden-agent-toolkit/config"
	pricing "github.com/rusher2004/new-eden-agent-toolkit/market"
	"github.com/rusher2004/new-eden-agent-toolkit/nav"
	"github.com/rusher2004/new-eden-agent-toolkit/operation"
	"github.com/rusher2004/new-eden-agent-toolkit/sde"
	"github.com/rusher2004/new-eden-agent-toolkit/trade"
)

const (
	jitaHub      = int64(60003760)
	amarrHub     = int64(60008494)
	dodixieHub   = int64(60011866)
	amamakeHub   = int64(1022167642188)
	newKeepstar  = int64(1049345291823)
	forgeRegion  = int64(10000002)
	domainRegion = int64(10000043)

	pilot = int32(7)
	other = int32(8)
)

func hubClock() time.Time { return time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC) }

// hubSDE knows three NPC stations and a few types.
type hubSDE struct{}

func (hubSDE) Station(_ context.Context, _ string, id int64) (sde.Station, bool, error) {
	switch id {
	case jitaHub:
		return sde.Station{ID: id, Name: "Jita IV - Moon 4 - Caldari Navy Assembly Plant", SystemID: 30000142}, true, nil
	case dodixieHub:
		return sde.Station{ID: id, Name: "Dodixie IX - Moon 20 - Federation Navy Assembly Plant", SystemID: 30002659}, true, nil
	case 60000001:
		return sde.Station{ID: id, Name: "Lost Station", SystemID: 31999999}, true, nil
	case 60000002:
		return sde.Station{}, false, errBoom
	}
	return sde.Station{}, false, nil
}

var hubTypes = map[int64]sde.TypeBasic{
	34:    {TypeID: 34, Name: "Tritanium", GroupName: "Mineral", CategoryID: 4, Volume: 0.01},
	35:    {TypeID: 35, Name: "Pyerite", GroupName: "Mineral", CategoryID: 4, Volume: 0.01},
	587:   {TypeID: 587, Name: "Rifter", GroupName: "Frigate", CategoryID: 6, Volume: 2500},
	28846: {TypeID: 28846, Name: "Nomad", GroupName: "Jump Freighter", CategoryID: 6, Volume: 1300000},
}

func (hubSDE) TypeBasics(_ context.Context, _ string, ids []int64) (map[int64]sde.TypeBasic, error) {
	out := map[int64]sde.TypeBasic{}
	for _, id := range ids {
		if b, ok := hubTypes[id]; ok {
			out[id] = b
		}
	}
	return out, nil
}

func (hubSDE) TypesByName(_ context.Context, _ string, names []string) (map[string]int64, error) {
	out := map[string]int64{}
	for id, b := range hubTypes {
		if slices.Contains(names, b.Name) {
			out[b.Name] = id
		}
	}
	return out, nil
}

// hubRouting is four systems: Jita, one jump from Perimeter, one from Amarr
// here, and Dodixie and Amamake, which no gate reaches.
type hubRouting struct{}

func newHubRouting() hubRouting { return hubRouting{} }

var hubSystems = map[int64]sde.RoutingSystem{
	30000142: {ID: 30000142, Name: "Jita", RegionID: forgeRegion, RegionName: "The Forge", Security: 0.945913},
	30000144: {ID: 30000144, Name: "Perimeter", RegionID: forgeRegion, RegionName: "The Forge", Security: 0.95},
	30002187: {ID: 30002187, Name: "Amarr", RegionID: domainRegion, RegionName: "Domain", Security: 1},
	30002659: {ID: 30002659, Name: "Dodixie", RegionID: 10000032, RegionName: "Sinq Laison", Security: 0.87},
	30002537: {ID: 30002537, Name: "Amamake", RegionID: 10000030, RegionName: "Heimatar", Security: 0.44},
}

func (hubRouting) System(_ context.Context, id int64) (sde.RoutingSystem, error) {
	s, ok := hubSystems[id]
	if !ok {
		return sde.RoutingSystem{}, fmt.Errorf("unknown solar system %d", id)
	}
	return s, nil
}

func (hubRouting) SystemIDs(_ context.Context, names []string) ([]int64, error) {
	var out []int64
	for _, n := range names {
		found := false
		for id, s := range hubSystems {
			if s.Name == n {
				out, found = append(out, id), true
			}
		}
		if !found {
			return nil, operation.BadInput(fmt.Errorf("unknown system %q", n))
		}
	}
	return out, nil
}

func (hubRouting) RouteGraph(context.Context) (*nav.RouteGraph, error) {
	var rs []nav.RouteSystem
	for _, s := range hubSystems {
		rs = append(rs, nav.RouteSystem{ID: s.ID, Name: s.Name, RegionID: s.RegionID, Security: s.Security})
	}
	return nav.NewRouteGraph(rs, [][2]int64{{30000142, 30000144}, {30000144, 30002187}}), nil
}

// hubWorld is what the hub operations see of the game: order books by region
// and for the one structure market, public contracts, and who can dock.
type hubWorld struct {
	mu           sync.Mutex
	regionOrders map[int64][]pricing.BookOrder
	structOrders []pricing.BookOrder
	docking      map[int32]bool
	contracts    []esiapi.ContractsPublicRegionIdGetInner
	items        map[int64][]esiapi.ContractsPublicItemsContractIdGetInner
	contractsErr error
	itemsErr     map[int64]error
	ordersErr    error
	// onRead runs at the start of every ESI read, for a test that changes
	// something while an operation is on the network.
	onRead func()

	opened []int32  // characters a client was opened for
	asked  []string // public order reads, as "region type side"
	failed map[int32]error
}

func (w *hubWorld) read() {
	if w.onRead != nil {
		w.onRead()
	}
}

// hubESI is the client opened for one character, or for the public (0).
type hubESI struct {
	*market
	w         *hubWorld
	character int32
}

func (c hubESI) MarketOrders(_ context.Context, regionID int64, orderType string, typeID int64, page int32) ([]esiapi.MarketsRegionIdOrdersGetInner, int32, error) {
	c.w.read()
	c.w.mu.Lock()
	defer c.w.mu.Unlock()
	c.w.asked = append(c.w.asked, fmt.Sprintf("%d %d %s", regionID, typeID, orderType))
	if c.w.ordersErr != nil {
		return nil, 0, c.w.ordersErr
	}
	var all []esiapi.MarketsRegionIdOrdersGetInner
	for _, o := range c.w.regionOrders[regionID] {
		if o.TypeID == typeID && (orderType == "all" || (orderType == "sell") == !o.IsBuy) {
			all = append(all, esiapi.MarketsRegionIdOrdersGetInner{TypeId: o.TypeID, Price: o.Price, VolumeRemain: o.Volume, LocationId: o.LocationID, IsBuyOrder: o.IsBuy})
		}
	}
	// One order a page, so a read that stops at page 1 is seen.
	if int(page) > len(all) {
		return nil, int32(len(all)), nil
	}
	return all[page-1 : page], int32(len(all)), nil
}

func (c hubESI) StructureMarketOrders(_ context.Context, structureID int64, page int32) ([]esiapi.MarketsStructuresStructureIdGetInner, int32, error) {
	c.w.read()
	if !c.w.docking[c.character] {
		return nil, 0, errors.New("403 Forbidden")
	}
	var all []esiapi.MarketsStructuresStructureIdGetInner
	for _, o := range c.w.structOrders {
		all = append(all, esiapi.MarketsStructuresStructureIdGetInner{TypeId: o.TypeID, Price: o.Price, VolumeRemain: o.Volume, LocationId: structureID, IsBuyOrder: o.IsBuy})
	}
	if int(page) > len(all) {
		return nil, int32(len(all)), nil
	}
	return all[page-1 : page], int32(len(all)), nil
}

func (c hubESI) UniverseStructureDetail(_ context.Context, id int64) (*esiapi.UniverseStructuresStructureIdGet, error) {
	c.w.read()
	if !c.w.docking[c.character] {
		return nil, errors.New("403 Forbidden")
	}
	return &esiapi.UniverseStructuresStructureIdGet{Name: "Amamake - New Keepstar", OwnerId: 98000001, SolarSystemId: 30002537}, nil
}

func (c hubESI) PublicContracts(context.Context, int64, int32) ([]esiapi.ContractsPublicRegionIdGetInner, int32, error) {
	c.w.read()
	return c.w.contracts, 1, c.w.contractsErr
}

func (c hubESI) PublicContractItems(_ context.Context, contractID int64, _ int32) ([]esiapi.ContractsPublicItemsContractIdGetInner, int32, error) {
	c.w.read()
	return c.w.items[contractID], 1, c.w.itemsErr[contractID]
}

func (w *hubWorld) open(_ context.Context, id int32) (hubESI, error) {
	w.opened = append(w.opened, id)
	if err := w.failed[id]; err != nil {
		return hubESI{}, err
	}
	return hubESI{market: &market{}, w: w, character: id}, nil
}

func (w *hubWorld) public() hubESI { return hubESI{market: &market{}, w: w} }

func (w *hubWorld) wantOpened(t *testing.T, want ...int32) {
	t.Helper()
	if !slices.Equal(w.opened, want) {
		t.Errorf("clients opened for %v, want %v", w.opened, want)
	}
}

// hubEnv is a Service over a real config store in a temporary directory, holding
// two characters and only the built-in hubs named in keep.
func hubEnv(t *testing.T, w *hubWorld, keep ...int64) (*config.Store, *trade.Service) {
	t.Helper()
	store := config.NewStoreAt(filepath.Join(t.TempDir(), "config.json"))
	if _, err := store.Update(func(c *config.Config) error {
		c.Characters = []config.Character{{ID: pilot, Name: "Test Pilot"}, {ID: other, Name: "Other Pilot"}}
		c.HubProfiles = slices.DeleteFunc(c.HubProfiles, func(h config.HubProfile) bool { return !slices.Contains(keep, h.StationID) })
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return store, trade.New(w.open, w.public, store, fixtureNames(), fixtureNames(), hubSDE{}, newHubRouting, "test", hubClock)
}

func savedHub(t *testing.T, store *config.Store, id int64) config.HubProfile {
	t.Helper()
	cfg, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range cfg.HubProfiles {
		if h.StationID == id {
			return h
		}
	}
	t.Fatalf("hub %d isn't saved", id)
	return config.HubProfile{}
}

func updateConfig(t *testing.T, store *config.Store, change func(*config.Config)) {
	t.Helper()
	if _, err := store.Update(func(c *config.Config) error { change(c); return nil }); err != nil {
		t.Fatal(err)
	}
}

// cliNames words operations and inputs as the CLI does.
type cliNames struct{}

func (cliNames) Op(name string) string {
	return map[string]string{"validate_trade_hub": "neat market hub validate"}[name]
}
func (cliNames) Input(_, field string) string {
	return map[string]string{"characterId": "--character"}[field]
}

// wantBadInput checks err is the caller's bad input with exactly this text.
func wantBadInput(t *testing.T, err error, want string) {
	t.Helper()
	if err == nil || err.Error() != want || !errors.Is(err, operation.ErrInvalidInput) {
		t.Errorf("err = %v (bad input: %v), want bad input %q", err, errors.Is(err, operation.ErrInvalidInput), want)
	}
}

// wantFailure checks err is a failure, not bad input, with exactly this text.
func wantFailure(t *testing.T, err error, want string) {
	t.Helper()
	if err == nil || err.Error() != want || errors.Is(err, operation.ErrInvalidInput) {
		t.Errorf("err = %v (bad input: %v), want a failure %q", err, errors.Is(err, operation.ErrInvalidInput), want)
	}
}

// wantWorded checks an error's text for each adapter.
func wantWorded(t *testing.T, err error, mcp, cli string) {
	t.Helper()
	wantBadInput(t, err, mcp)
	if got := operation.ErrorText(err, operation.NamesFrom(context.Background())); got != mcp {
		t.Errorf("MCP text = %q, want %q", got, mcp)
	}
	if got := operation.ErrorText(err, cliNames{}); got != cli {
		t.Errorf("CLI text = %q, want %q", got, cli)
	}
}

const (
	amamakeName = "Amamake - 5 times nearly AT winners"
	jitaName    = "Jita IV - Moon 4 - Caldari Navy Assembly Plant"

	needsCharacterMCP = amamakeName + " is a player structure, so its market can only be read through a character with docking access: pass characterId, or run validate_trade_hub with one so neat remembers it"
	needsCharacterCLI = amamakeName + " is a player structure, so its market can only be read through a character with docking access: pass --character, or characterId in the --json input, or run neat market hub validate with one so neat remembers it"

	notAStationMCP = "1049345291823 isn't an NPC station, so it's read as a player structure, which needs characterId: a logged-in character with docking access"
	notAStationCLI = "1049345291823 isn't an NPC station, so it's read as a player structure, which needs --character, or characterId in the --json input: a logged-in character with docking access"

	amarrJSON   = `"id":60008494,"name":"Amarr VIII (Oris) - Emperor Family Academy","kind":"npc_station","tier":"major","system":{"id":30002187,"name":"Amarr"},"region":{"id":10000043,"name":"Domain"},"traits":["the clear second hub"]`
	dodixieJSON = `"id":60011866,"name":"Dodixie IX - Moon 20 - Federation Navy Assembly Plant","kind":"npc_station","tier":"major","system":{"id":30002659,"name":"Dodixie"},"region":{"id":10000032,"name":"Sinq Laison"}`
)

// --- list_hub_profiles ---

func TestListHubs_BuiltinsAreAllStaleAndJitaIsFirst(t *testing.T) {
	var all []int64
	for _, h := range config.BuiltinHubs {
		all = append(all, h.StationID)
	}
	_, svc := hubEnv(t, &hubWorld{}, all...)
	out, err := svc.ListHubs(context.Background(), trade.ListHubsInput{})
	if err != nil {
		t.Fatal(err)
	}
	var got []int64
	for _, h := range out.Hubs {
		got = append(got, h.StationID)
		if !h.ValidationStale {
			t.Errorf("%s was never validated but isn't stale", h.Name)
		}
	}
	if !slices.Equal(got, all) || got[0] != jitaHub {
		t.Errorf("hubs = %v, want %v", got, all)
	}
}

// A validation is stale once it is over 30 days old, or its date can't be read.
func TestListHubs_StalenessAndFullOutput(t *testing.T) {
	store, svc := hubEnv(t, &hubWorld{}, dodixieHub)
	for _, tc := range []struct{ date, stale string }{
		{"2026-10-22", ""},
		{"2026-10-21", `,"validationStale":true`},
		{"last week", `,"validationStale":true`},
	} {
		updateConfig(t, store, func(c *config.Config) { c.HubProfiles[0].Validation = &config.HubValidation{Date: tc.date} })
		out, err := svc.ListHubs(context.Background(), trade.ListHubsInput{})
		if err != nil {
			t.Fatal(err)
		}
		wantJSON(t, out, `{"hubs":[{`+dodixieJSON+`,"validation":{"date":"`+tc.date+`"}`+tc.stale+`}]}`)
	}
}

func TestListHubs_NoneSavedIsAnEmptyList(t *testing.T) {
	_, svc := hubEnv(t, &hubWorld{})
	out, err := svc.ListHubs(context.Background(), trade.ListHubsInput{})
	if err != nil {
		t.Fatal(err)
	}
	wantJSON(t, out, `{"hubs":[]}`)
}

// --- validate_trade_hub ---

func contractAt(id int64, kind string, price float64, station int64) esiapi.ContractsPublicRegionIdGetInner {
	return esiapi.ContractsPublicRegionIdGetInner{ContractId: id, Type: kind, Price: &price, StartLocationId: &station}
}

func TestValidateHub_NPCBasketAndContracts(t *testing.T) {
	w := &hubWorld{
		regionOrders: map[int64][]pricing.BookOrder{10000032: {
			{TypeID: 34, Price: 4, Volume: 1000, LocationID: dodixieHub},
			{TypeID: 34, Price: 3.9, Volume: 500, LocationID: dodixieHub, IsBuy: true},
			{TypeID: 35, Price: 9, Volume: 10, LocationID: 1}, // elsewhere in the region
		}},
		contracts: []esiapi.ContractsPublicRegionIdGetInner{
			contractAt(1, "item_exchange", 12e9, dodixieHub),
			contractAt(2, "item_exchange", 2e9, dodixieHub),
			contractAt(3, "courier", 50e9, dodixieHub),
			contractAt(4, "auction", 1e6, dodixieHub),
			{ContractId: 5, Type: "item_exchange"}, // no price or place given
		},
		items: map[int64][]esiapi.ContractsPublicItemsContractIdGetInner{
			1: {{TypeId: 28846, Quantity: 1, IsIncluded: true}, {TypeId: 34, Quantity: 5, IsIncluded: true}},
			2: {{TypeId: 587, Quantity: 1, IsIncluded: false}}, // asked for, not on offer
		},
		// A contract can expire between the listing and the read of its items.
		itemsErr: map[int64]error{4: errors.New("404 Not Found")},
	}
	store, svc := hubEnv(t, w, dodixieHub)
	out, err := svc.ValidateHub(context.Background(), trade.ValidateHubInput{
		Hub: "Dodixie", Basket: []trade.ItemInput{{Name: "Tritanium"}, {TypeID: 35}, {TypeID: 999}}, Contracts: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	const validation = `{"date":"2026-11-20","basket":{"stocked":1,"of":3,"sellOrders":1,"buyOrders":1,"missing":["Pyerite","type 999"]},"contracts":{"public":3,"over1b":2,"over10b":1,"shipGroups":["Jump Freighter"]}}`
	wantJSON(t, out.Hub, `{`+dodixieJSON+`,"validation":`+validation+`}`)
	if len(out.Changes) == 0 || out.Changes[0].File != "hubs.yaml" || out.Changes[0].Entry != "60011866" {
		t.Errorf("changes = %+v", out.Changes)
	}
	wantJSON(t, savedHub(t, store, dodixieHub).Validation, validation)
	if want := []string{"10000032 34 all", "10000032 34 all", "10000032 35 all", "10000032 999 all"}; !slices.Equal(w.asked, want) {
		t.Errorf("order reads = %v, want %v (Tritanium has two pages)", w.asked, want)
	}
	w.wantOpened(t)

	list, err := svc.ListHubs(context.Background(), trade.ListHubsInput{})
	if err != nil {
		t.Fatal(err)
	}
	wantJSON(t, list, `{"hubs":[{`+dodixieJSON+`,"validation":`+validation+`}]}`)
}

// With no basket, the 24 everyday goods are checked and contracts are not.
func TestValidateHub_DefaultBasket(t *testing.T) {
	w := &hubWorld{contractsErr: errBoom, regionOrders: map[int64][]pricing.BookOrder{forgeRegion: {{TypeID: 34, Price: 4, Volume: 1, LocationID: jitaHub}}}}
	_, svc := hubEnv(t, w, jitaHub)
	out, err := svc.ValidateHub(context.Background(), trade.ValidateHubInput{Hub: "Jita"})
	if err != nil {
		t.Fatal(err)
	}
	v := out.Hub.Validation
	if v.Basket.Of != 24 || v.Basket.Stocked != 1 || len(v.Basket.Missing) != 23 || v.Basket.Missing[0] != "Pyerite" || v.Contracts != nil {
		t.Errorf("validation = %+v basket %+v", v, v.Basket)
	}
	var want []string
	for _, id := range pricing.DefaultBasket {
		want = append(want, fmt.Sprintf("10000002 %d all", id))
	}
	if !slices.Equal(w.asked, want) {
		t.Errorf("order reads = %v, want %v", w.asked, want)
	}
}

func TestValidateHub_StructureNeedsACharacterAndRemembersIt(t *testing.T) {
	w := &hubWorld{docking: map[int32]bool{pilot: true}, structOrders: []pricing.BookOrder{
		{TypeID: 34, Price: 5, Volume: 10}, {TypeID: 35, Price: 5, Volume: 10, IsBuy: true},
	}}
	store, svc := hubEnv(t, w, amamakeHub)
	_, err := svc.ValidateHub(context.Background(), trade.ValidateHubInput{Hub: "Amamake"})
	wantWorded(t, err, needsCharacterMCP, needsCharacterCLI)
	w.wantOpened(t)

	// A refusal is the answer: no other character is tried.
	_, err = svc.ValidateHub(context.Background(), trade.ValidateHubInput{Hub: "Amamake", CharacterID: other})
	wantFailure(t, err, "read structure 1022167642188's market through character 8 (it needs docking access and the market scope group): page 1: 403 Forbidden")
	w.wantOpened(t, other)
	if h := savedHub(t, store, amamakeHub); h.Validation != nil || h.ReadVia != nil {
		t.Errorf("a failed validation was recorded: %+v", h)
	}

	basket := []trade.ItemInput{{TypeID: 34}, {TypeID: 35}}
	w.opened = nil
	out, err := svc.ValidateHub(context.Background(), trade.ValidateHubInput{Hub: "Amamake", CharacterID: pilot, Basket: basket})
	if err != nil {
		t.Fatal(err)
	}
	wantJSON(t, out.Hub.ReadVia, `{"id":7,"name":"Test Pilot"}`)
	wantJSON(t, out.Hub.Validation, `{"date":"2026-11-20","basket":{"stocked":1,"of":2,"sellOrders":1,"buyOrders":1,"missing":["Pyerite"]}}`)
	w.wantOpened(t, pilot)

	// The remembered character reads the hub from now on, and stays
	// remembered by name even after it logs out of neat.
	updateConfig(t, store, func(c *config.Config) { c.Characters = nil })
	w.opened = nil
	if out, err = svc.ValidateHub(context.Background(), trade.ValidateHubInput{Hub: "Amamake", Basket: basket}); err != nil {
		t.Fatal(err)
	}
	wantJSON(t, out.Hub.ReadVia, `{"id":7,"name":"Test Pilot"}`)
	w.wantOpened(t, pilot)
}

// A station or structure that isn't a hub yet is looked up and saved.
func TestValidateHub_NewIDs(t *testing.T) {
	w := &hubWorld{docking: map[int32]bool{pilot: true}, structOrders: []pricing.BookOrder{{TypeID: 34, Price: 5, Volume: 10}}}
	store, svc := hubEnv(t, w)
	basket := []trade.ItemInput{{TypeID: 34}}

	out, err := svc.ValidateHub(context.Background(), trade.ValidateHubInput{Hub: " 60011866 ", Basket: basket})
	if err != nil {
		t.Fatal(err)
	}
	wantJSON(t, out.Hub, `{"id":60011866,"name":"Dodixie IX - Moon 20 - Federation Navy Assembly Plant","kind":"npc_station","system":{"id":30002659,"name":"Dodixie"},"region":{"id":10000032,"name":"Sinq Laison"},"validation":{"date":"2026-11-20","basket":{"stocked":0,"of":1,"sellOrders":0,"buyOrders":0,"missing":["Tritanium"]}}}`)
	w.wantOpened(t)

	out, err = svc.ValidateHub(context.Background(), trade.ValidateHubInput{Hub: "1049345291823", CharacterID: pilot, Basket: basket})
	if err != nil {
		t.Fatal(err)
	}
	const keepstar = `{"id":1049345291823,"name":"Amamake - New Keepstar","kind":"structure","system":{"id":30002537,"name":"Amamake"},"region":{"id":10000030,"name":"Heimatar"},"readVia":{"id":7,"name":"Test Pilot"},"validation":{"date":"2026-11-20","basket":{"stocked":1,"of":1,"sellOrders":1,"buyOrders":0}}}`
	wantJSON(t, out.Hub, keepstar)
	wantJSON(t, savedHub(t, store, newKeepstar), keepstar)
}

func TestValidateHub_Errors(t *testing.T) {
	w := &hubWorld{}
	_, svc := hubEnv(t, w, jitaHub)
	validate := func(in trade.ValidateHubInput) error {
		_, err := svc.ValidateHub(context.Background(), in)
		return err
	}
	wantBadInput(t, validate(trade.ValidateHubInput{}), `no hub named ""; give a saved hub's name or a station or structure ID`)
	wantBadInput(t, validate(trade.ValidateHubInput{Hub: "Nowhere"}), `no hub named "Nowhere"; give a saved hub's name or a station or structure ID`)
	wantBadInput(t, validate(trade.ValidateHubInput{Hub: "Jita", Basket: []trade.ItemInput{{Name: "Tritanum"}}}), `unknown item "Tritanum"`)
	wantWorded(t, validate(trade.ValidateHubInput{Hub: "1049345291823"}), "validate trade hub: "+notAStationMCP, "validate trade hub: "+notAStationCLI)

	err := validate(trade.ValidateHubInput{Hub: "Jita", CharacterID: 999})
	wantFailure(t, err, "validate trade hub through character 999: character not found")
	if !errors.Is(err, character.ErrNotFound) {
		t.Errorf("err = %v, want it to wrap character.ErrNotFound", err)
	}
	wantFailure(t, validate(trade.ValidateHubInput{Hub: "60000001"}), "validate trade hub: unknown solar system 31999999")
	wantFailure(t, validate(trade.ValidateHubInput{Hub: "60000002"}), "validate trade hub: look up station 60000002: boom")

	w.contractsErr = errBoom
	wantFailure(t, validate(trade.ValidateHubInput{Hub: "Jita", Contracts: true}), "public contracts in The Forge: page 1: boom")
	w.ordersErr = errBoom
	wantFailure(t, validate(trade.ValidateHubInput{Hub: "Jita"}), "orders for type 34: page 1: boom")
}

// A cancelled call stops instead of taking every contract for an expired one.
func TestValidateHub_CancelledWhileReadingContracts(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	w := &hubWorld{contracts: []esiapi.ContractsPublicRegionIdGetInner{contractAt(1, "item_exchange", 12e9, jitaHub)}, itemsErr: map[int64]error{1: errBoom}}
	_, svc := hubEnv(t, w, jitaHub)
	w.onRead = cancel
	_, err := svc.ValidateHub(ctx, trade.ValidateHubInput{Hub: "Jita", Basket: []trade.ItemInput{{TypeID: 34}}, Contracts: true})
	if want := "items of contract 1: context canceled"; err == nil || err.Error() != want || !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, want %q", err, want)
	}
}

// The measuring goes over the network, so what is saved meanwhile survives.
func TestValidateHub_KeepsWritesMadeWhileMeasuring(t *testing.T) {
	w := &hubWorld{}
	store, svc := hubEnv(t, w, dodixieHub)
	w.onRead = sync.OnceFunc(func() {
		updateConfig(t, store, func(c *config.Config) {
			c.HubProfiles[0].Notes = "written meanwhile"
			c.UpsertHubProfile(config.HubProfile{StationID: 60000003, Name: "Added meanwhile", Kind: config.HubNPCStation})
		})
	})
	out, err := svc.ValidateHub(context.Background(), trade.ValidateHubInput{Hub: "Dodixie", Basket: []trade.ItemInput{{TypeID: 34}}})
	if err != nil {
		t.Fatal(err)
	}
	if out.Hub.Notes != "written meanwhile" || savedHub(t, store, dodixieHub).Validation == nil {
		t.Errorf("hub = %+v, want the note and the validation", out.Hub)
	}
	savedHub(t, store, 60000003)
}

// --- compare_trade_hubs ---

func compareWorld() *hubWorld {
	return &hubWorld{regionOrders: map[int64][]pricing.BookOrder{
		forgeRegion:  {{TypeID: 34, Price: 4, Volume: 1000, LocationID: jitaHub}, {TypeID: 35, Price: 10, Volume: 1000, LocationID: jitaHub}},
		domainRegion: {{TypeID: 34, Price: 3, Volume: 1000, LocationID: amarrHub}},
	}}
}

var compareItems = []trade.ItemInput{{Name: "Tritanium", Quantity: 100}, {TypeID: 35, Quantity: 10}}

const (
	jitaRank  = `{"hub":"` + jitaName + `","covered":2,"of":2,"total":500,"jumps":%d,"hubId":60003760,"system":"Jita","securityDisplay":"0.9","securityColor":"#399AEB"%s}`
	amarrRank = `{"hub":"Amarr VIII (Oris) - Emperor Family Academy","covered":1,"of":2,"total":300,"shortfallTypeIds":[35],"jumps":%d,"hubId":60008494,"system":"Amarr","securityDisplay":"1.0","securityColor":"#2C75E1","validationStale":true}`
)

func TestCompareHubs_RanksByCoverageThenPriceAndSkipsUnreadable(t *testing.T) {
	w := compareWorld()
	store, svc := hubEnv(t, w, jitaHub, amarrHub, amamakeHub)
	updateConfig(t, store, func(c *config.Config) { c.HubProfiles[0].Validation = &config.HubValidation{Date: "2026-11-19"} })
	in := trade.CompareHubsInput{Items: compareItems, Hubs: []string{"Amarr", "Jita", "Amamake"}, From: "Jita"}
	for _, tc := range []struct {
		names   operation.Names
		warning string
	}{
		{operation.NamesFrom(context.Background()), needsCharacterMCP},
		{cliNames{}, needsCharacterCLI},
	} {
		out, err := svc.CompareHubs(operation.WithNames(context.Background(), tc.names), in)
		if err != nil {
			t.Fatal(err)
		}
		wantJSON(t, out, `{"hubs":[`+fmt.Sprintf(jitaRank, 0, "")+`,`+fmt.Sprintf(amarrRank, 2)+`],"warnings":["skipped `+amamakeName+`: `+tc.warning+`"]}`)
	}
	w.wantOpened(t)
}

// With no hubs named every saved one is compared, and with no system to
// start from the jumps are unknown.
func TestCompareHubs_EverySavedHubWithoutFrom(t *testing.T) {
	_, svc := hubEnv(t, compareWorld(), jitaHub, amarrHub)
	out, err := svc.CompareHubs(context.Background(), trade.CompareHubsInput{Items: compareItems})
	if err != nil {
		t.Fatal(err)
	}
	wantJSON(t, out, `{"hubs":[`+fmt.Sprintf(jitaRank, -1, `,"validationStale":true`)+`,`+fmt.Sprintf(amarrRank, -1)+`]}`)
}

// The character given is for structure hubs none has read: a hub's own
// read_via still wins.
func TestCompareHubs_CharacterIsAFallbackForReadVia(t *testing.T) {
	w := compareWorld()
	w.docking = map[int32]bool{pilot: true, other: true}
	w.structOrders = []pricing.BookOrder{{TypeID: 34, Price: 5, Volume: 1000}}
	store, svc := hubEnv(t, w, amamakeHub)
	in := trade.CompareHubsInput{Items: compareItems, CharacterID: other}
	out, err := svc.CompareHubs(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	wantJSON(t, out, `{"hubs":[{"hub":"`+amamakeName+`","covered":1,"of":2,"total":500,"shortfallTypeIds":[35],"jumps":-1,"hubId":1022167642188,"system":"Amamake","securityDisplay":"0.4","securityColor":"#DC6C06","validationStale":true}]}`)
	w.wantOpened(t, other)

	updateConfig(t, store, func(c *config.Config) {
		c.HubProfiles[0].ReadVia = &config.NamedID{ID: int64(pilot), Name: "Test Pilot"}
	})
	w.opened = nil
	if _, err := svc.CompareHubs(context.Background(), in); err != nil {
		t.Fatal(err)
	}
	w.wantOpened(t, pilot)
}

// A cancelled call stops instead of ranking only the hubs already read.
func TestCompareHubs_CancelledWhileReadingAHub(t *testing.T) {
	w := compareWorld()
	w.ordersErr = context.Canceled
	_, svc := hubEnv(t, w, jitaHub, amarrHub)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	w.onRead = cancel
	_, err := svc.CompareHubs(ctx, trade.CompareHubsInput{Items: compareItems, Hubs: []string{"Jita", "Amarr"}})
	wantFailure(t, err, "compare trade hubs: read "+jitaName+": context canceled")
	if !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, want it to wrap context.Canceled", err)
	}
}

func TestCompareHubs_BadInput(t *testing.T) {
	_, svc := hubEnv(t, compareWorld(), jitaHub)
	for _, tc := range []struct {
		in   trade.CompareHubsInput
		want string
	}{
		{trade.CompareHubsInput{}, "compare trade hubs: give at least one item"},
		{trade.CompareHubsInput{Items: compareItems, Hubs: []string{"Jita", "Nowhere"}}, `no hub named "Nowhere"`},
		{trade.CompareHubsInput{Items: []trade.ItemInput{{Name: "Tritanum", Quantity: 1}}}, `unknown item "Tritanum"`},
		{trade.CompareHubsInput{Items: compareItems, From: "Jitta"}, `unknown system "Jitta"`},
	} {
		_, err := svc.CompareHubs(context.Background(), tc.in)
		wantBadInput(t, err, tc.want)
	}
}

// --- save_hub_profile and delete_hub_profile ---

func TestSaveHub_NPCStation(t *testing.T) {
	store, svc := hubEnv(t, &hubWorld{}, dodixieHub)
	// An update keeps what it doesn't mention.
	out, err := svc.SaveHub(context.Background(), trade.SaveHubInput{ID: dodixieHub, Name: " Dodixie ", Notes: new(" my default ")})
	if err != nil {
		t.Fatal(err)
	}
	wantJSON(t, out, `{"hub":{"id":60011866,"name":"Dodixie","kind":"npc_station","tier":"major","system":{"id":30002659,"name":"Dodixie"},"region":{"id":10000032,"name":"Sinq Laison"},"notes":"my default"},`+
		`"changes":[{"file":"hubs.yaml","entry":"60011866","field":"name","old":"Dodixie IX - Moon 20 - Federation Navy Assembly Plant","new":"Dodixie"},{"file":"hubs.yaml","entry":"60011866","field":"notes","new":"my default"}]}`)
	wantJSON(t, savedHub(t, store, dodixieHub), jsonOf(t, out.Hub))

	// Saving the same again changes nothing.
	out, err = svc.SaveHub(context.Background(), trade.SaveHubInput{ID: dodixieHub})
	if err != nil {
		t.Fatal(err)
	}
	wantJSON(t, out.Changes, `[]`)

	// A new one takes the station's name.
	out, err = svc.SaveHub(context.Background(), trade.SaveHubInput{ID: jitaHub, Tier: "major", Traits: []string{"busy"}})
	if err != nil {
		t.Fatal(err)
	}
	wantJSON(t, out.Hub, `{"id":60003760,"name":"`+jitaName+`","kind":"npc_station","tier":"major","system":{"id":30000142,"name":"Jita"},"region":{"id":10000002,"name":"The Forge"},"traits":["busy"]}`)
}

func TestSaveHub_Structure(t *testing.T) {
	w := &hubWorld{docking: map[int32]bool{pilot: true}, failed: map[int32]error{other: errNoAuth}}
	store, svc := hubEnv(t, w)
	save := func(ctx context.Context, in trade.SaveHubInput) (trade.SaveHubOutput, error) {
		in.ID = newKeepstar
		return svc.SaveHub(ctx, in)
	}
	ctx := context.Background()

	_, err := save(ctx, trade.SaveHubInput{})
	wantWorded(t, err, "save hub profile: "+notAStationMCP, "save hub profile: "+notAStationCLI)
	_, err = save(ctx, trade.SaveHubInput{CharacterID: other})
	wantFailure(t, err, "save hub profile: read structure 1049345291823 through character 8 (it needs docking access and the structures scope group): no refresh token")
	if !errors.Is(err, errNoAuth) {
		t.Errorf("err = %v, want it to wrap errNoAuth", err)
	}

	w.opened = nil
	out, err := save(ctx, trade.SaveHubInput{CharacterID: pilot})
	if err != nil {
		t.Fatal(err)
	}
	const saved = `"id":1049345291823,"name":"Amamake - New Keepstar","kind":"structure","system":{"id":30002537,"name":"Amamake"},"region":{"id":10000030,"name":"Heimatar"},"readVia":{"id":7,"name":"Test Pilot"}`
	wantJSON(t, out.Hub, `{`+saved+`}`)
	wantJSON(t, savedHub(t, store, newKeepstar), `{`+saved+`}`)
	w.wantOpened(t, pilot)

	// Once saved, a lookup that fails keeps what is known and says why, in
	// the adapter's words.
	const kept = "kept the saved name, system and region, since they couldn't be read from the game: "
	for _, tc := range []struct {
		names operation.Names
		want  string
	}{{operation.NamesFrom(ctx), notAStationMCP}, {cliNames{}, notAStationCLI}} {
		out, err = save(operation.WithNames(ctx, tc.names), trade.SaveHubInput{Tier: "lowsec"})
		if err != nil {
			t.Fatal(err)
		}
		wantJSON(t, out.Warnings, `["`+kept+tc.want+`"]`)
		if out.Hub.Tier != "lowsec" || out.Hub.Name != "Amamake - New Keepstar" || out.Hub.ReadVia == nil {
			t.Errorf("hub = %+v, want the saved facts kept", out.Hub)
		}
	}

	w.docking = nil
	out, err = save(ctx, trade.SaveHubInput{CharacterID: pilot})
	if err != nil {
		t.Fatal(err)
	}
	wantJSON(t, out.Warnings, `["`+kept+`read structure 1049345291823 through character 7 (it needs docking access and the structures scope group): 403 Forbidden"]`)
}

func TestSaveHub_Errors(t *testing.T) {
	store, svc := hubEnv(t, &hubWorld{})
	_, err := svc.SaveHub(context.Background(), trade.SaveHubInput{Name: "x"})
	wantBadInput(t, err, "save hub profile: id is required")
	_, err = svc.SaveHub(context.Background(), trade.SaveHubInput{ID: jitaHub, CharacterID: 999})
	wantFailure(t, err, "save hub profile through character 999: character not found")
	_, err = svc.SaveHub(context.Background(), trade.SaveHubInput{ID: 60000001})
	wantFailure(t, err, "save hub profile: unknown solar system 31999999")
	cfg, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.HubProfiles) != 0 {
		t.Errorf("a failed save wrote %+v", cfg.HubProfiles)
	}
}

// A cancelled call saves nothing, whether its lookup failed or had just
// succeeded, instead of keeping the saved facts and writing the rest.
func TestSaveHub_CancelledDuringTheLookupSavesNothing(t *testing.T) {
	for name, docking := range map[string]map[int32]bool{"lookup fails": nil, "lookup succeeds": {pilot: true}} {
		t.Run(name, func(t *testing.T) {
			w := &hubWorld{docking: docking}
			store, svc := hubEnv(t, w)
			updateConfig(t, store, func(c *config.Config) {
				c.UpsertHubProfile(config.HubProfile{StationID: newKeepstar, Name: "Staging", Kind: config.HubStructure, Tier: "secondary"})
			})
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			w.onRead = cancel
			_, err := svc.SaveHub(ctx, trade.SaveHubInput{ID: newKeepstar, CharacterID: pilot, Tier: "lowsec"})
			wantFailure(t, err, "save hub profile 1049345291823: context canceled")
			if !errors.Is(err, context.Canceled) {
				t.Errorf("err = %v, want it to wrap context.Canceled", err)
			}
			if h := savedHub(t, store, newKeepstar); h.Tier != "secondary" || h.ReadVia != nil {
				t.Errorf("a cancelled save wrote %+v", h)
			}
		})
	}
}

func TestSaveHub_ConcurrentSavesKeepEveryHub(t *testing.T) {
	w := &hubWorld{docking: map[int32]bool{pilot: true}}
	store, svc := hubEnv(t, w)
	var wg sync.WaitGroup
	for _, id := range []int64{jitaHub, dodixieHub} {
		wg.Go(func() {
			if _, err := svc.SaveHub(context.Background(), trade.SaveHubInput{ID: id}); err != nil {
				t.Errorf("save %d: %v", id, err)
			}
		})
	}
	wg.Wait()
	savedHub(t, store, jitaHub)
	savedHub(t, store, dodixieHub)
}

func TestDeleteHub(t *testing.T) {
	store, svc := hubEnv(t, &hubWorld{}, amarrHub, 1044752365771, 1042508032148)
	out, err := svc.DeleteHub(context.Background(), trade.DeleteHubInput{Hub: "Amarr"})
	if err != nil {
		t.Fatal(err)
	}
	wantJSON(t, out, `{"deleted":"Amarr VIII (Oris) - Emperor Family Academy"}`)
	cfg, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := cfg.HubProfile("Amarr"); ok || len(cfg.HubProfiles) != 2 {
		t.Errorf("hubs after deleting Amarr = %+v, want the two in Perimeter", cfg.HubProfiles)
	}
	for hub, want := range map[string]string{
		"":          `no hub named ""`,
		"  ":        `no hub named "  "`,
		"Amarr":     `no hub named "Amarr"`,
		"Perimeter": "2 hubs are in Perimeter (Perimeter - 0.0% Neutral States Market HQ; Perimeter - Tranquility Trading Tower): name one",
	} {
		_, err := svc.DeleteHub(context.Background(), trade.DeleteHubInput{Hub: hub})
		wantBadInput(t, err, want)
	}
}

// A default hub is still found by name after it was deleted, so deleting it
// again reaches the saved list and finds nothing there.
func TestDeleteHub_DefaultHubAlreadyDeleted(t *testing.T) {
	store, svc := hubEnv(t, &hubWorld{}, amarrHub)
	_, err := svc.DeleteHub(context.Background(), trade.DeleteHubInput{Hub: "Jita 4-4"})
	wantBadInput(t, err, `no hub named "60003760"`)
	savedHub(t, store, amarrHub)
}

// --- quote_market_purchase ---

// With no hub named, a quote walks the first hub's book cheapest first,
// ignoring buy orders and orders elsewhere in the region.
func TestQuotePurchase_NPCHubWalksDepth(t *testing.T) {
	w := &hubWorld{regionOrders: map[int64][]pricing.BookOrder{forgeRegion: {
		{TypeID: 34, Price: 5, Volume: 1000, LocationID: jitaHub},
		{TypeID: 34, Price: 4, Volume: 100, LocationID: jitaHub},
		{TypeID: 34, Price: 1, Volume: 1000, LocationID: 1},
		{TypeID: 34, Price: 3.9, Volume: 500, LocationID: jitaHub, IsBuy: true},
		{TypeID: 35, Price: 10, Volume: 50, LocationID: jitaHub},
	}}}
	_, svc := hubEnv(t, w, jitaHub, amarrHub)
	out, err := svc.QuotePurchase(context.Background(), trade.QuotePurchaseInput{Items: []trade.ItemInput{{Name: "Tritanium", Quantity: 200}, {TypeID: 35, Quantity: 10}}})
	if err != nil {
		t.Fatal(err)
	}
	wantJSON(t, out, `{"hub":"`+jitaName+`","lines":[`+
		`{"typeId":34,"name":"Tritanium","quantity":200,"averagePrice":4.5,"lowestPrice":4,"total":900,"depthAtHub":1100,"m3":2},`+
		`{"typeId":35,"name":"Pyerite","quantity":10,"averagePrice":10,"lowestPrice":10,"total":100,"depthAtHub":50,"m3":0.1}],`+
		`"total":1000,"m3":2.1,"multibuy":"Tritanium\t200\nPyerite\t10"}`)
	w.wantOpened(t)
}

// A hub without enough for sale prices what it has and reports the rest as a
// shortfall; an item with no orders at all is a shortfall with no price.
func TestQuotePurchase_Shortfall(t *testing.T) {
	w := &hubWorld{regionOrders: map[int64][]pricing.BookOrder{forgeRegion: {{TypeID: 34, Price: 4, Volume: 100, LocationID: jitaHub}}}}
	_, svc := hubEnv(t, w, jitaHub)
	out, err := svc.QuotePurchase(context.Background(), trade.QuotePurchaseInput{Hub: "Jita", Items: []trade.ItemInput{{TypeID: 34, Quantity: 250}, {TypeID: 35, Quantity: 100}}})
	if err != nil {
		t.Fatal(err)
	}
	wantJSON(t, out, `{"hub":"`+jitaName+`","lines":[`+
		`{"typeId":34,"name":"Tritanium","quantity":250,"averagePrice":4,"lowestPrice":4,"total":400,"shortfall":150,"depthAtHub":100,"m3":2.5},`+
		`{"typeId":35,"name":"Pyerite","quantity":100,"averagePrice":0,"lowestPrice":0,"total":0,"shortfall":100,"depthAtHub":0,"m3":1}],`+
		`"total":400,"m3":3.5,"multibuy":"Tritanium\t250\nPyerite\t100"}`)
}

func TestQuotePurchase_Errors(t *testing.T) {
	w := &hubWorld{ordersErr: errBoom}
	_, svc := hubEnv(t, w, jitaHub)
	quote := func(in trade.QuotePurchaseInput) error {
		_, err := svc.QuotePurchase(context.Background(), in)
		return err
	}
	wantBadInput(t, quote(trade.QuotePurchaseInput{Items: []trade.ItemInput{{TypeID: 34, Quantity: 1}, {Name: "Tritanum", Quantity: 1}}}), `unknown item "Tritanum"`)
	// The hub is checked before the items.
	wantBadInput(t, quote(trade.QuotePurchaseInput{Hub: "Nowhere", Items: []trade.ItemInput{{Name: "Tritanum", Quantity: 1}}}), `no hub profile named "Nowhere"`)
	wantFailure(t, quote(trade.QuotePurchaseInput{Items: []trade.ItemInput{{TypeID: 34, Quantity: 1}}}), "sell orders for type 34: page 1: boom")
}

func TestQuotePurchase_StructureHub(t *testing.T) {
	w := &hubWorld{docking: map[int32]bool{pilot: true}, structOrders: []pricing.BookOrder{
		{TypeID: 34, Price: 5, Volume: 10}, {TypeID: 34, Price: 1, Volume: 10, IsBuy: true}, {TypeID: 35, Price: 7, Volume: 10},
	}}
	_, svc := hubEnv(t, w, amamakeHub)
	in := trade.QuotePurchaseInput{Hub: "Amamake", Items: []trade.ItemInput{{TypeID: 34, Quantity: 5}}}
	_, err := svc.QuotePurchase(context.Background(), in)
	wantWorded(t, err, needsCharacterMCP, needsCharacterCLI)
	w.wantOpened(t)

	in.CharacterID = other
	_, err = svc.QuotePurchase(context.Background(), in)
	wantFailure(t, err, "read structure 1022167642188's market through character 8 (it needs docking access and the market scope group): page 1: 403 Forbidden")
	w.wantOpened(t, other)

	w.opened = nil
	in.CharacterID = pilot
	out, err := svc.QuotePurchase(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	wantJSON(t, out, `{"hub":"`+amamakeName+`","lines":[{"typeId":34,"name":"Tritanium","quantity":5,"averagePrice":5,"lowestPrice":5,"total":25,"depthAtHub":10,"m3":0.05}],"total":25,"m3":0.05,"multibuy":"Tritanium\t5"}`)
	w.wantOpened(t, pilot)
}

// --- Pricer ---

// A structure hub is read through the market character, else the one the hub
// remembers, else the fallback; never through more than one.
func TestPricer_ChoosesOneCharacter(t *testing.T) {
	readVia := &config.NamedID{ID: 20, Name: "Remembered"}
	for name, tc := range map[string]struct {
		market, fallback int32
		readVia          *config.NamedID
		want             []int32
	}{
		"market character wins": {market: 10, fallback: 30, readVia: readVia, want: []int32{10}},
		"then read_via":         {fallback: 30, readVia: readVia, want: []int32{20}},
		"then the fallback":     {fallback: 30, want: []int32{30}},
		"empty read_via":        {fallback: 30, readVia: &config.NamedID{}, want: []int32{30}},
		"none":                  {},
	} {
		t.Run(name, func(t *testing.T) {
			w := &hubWorld{} // nobody can dock
			p := trade.NewPricer("test", w.open, w.public, registry{}, hubSDE{})
			p.SetMarketCharacter(tc.market)
			p.SetFallbackMarketCharacter(tc.fallback)
			hub := config.HubProfile{StationID: amamakeHub, Name: "X", Kind: config.HubStructure, ReadVia: tc.readVia}
			if _, err := p.HubBooks(context.Background(), hub, []int64{34}); err == nil {
				t.Error("no error, want a refusal")
			}
			w.wantOpened(t, tc.want...)
		})
	}
}

// A hub's books are read four at a time, one read per distinct type. Every read
// blocks until the test lets it go, and synctest.Wait returns only once nothing
// but blocked reads is left, so the overlap counted doesn't depend on timing.
func TestPricer_HubBooksReadsFourAtATime(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var waiting atomic.Int32
		release := make(chan struct{})
		w := &hubWorld{regionOrders: map[int64][]pricing.BookOrder{forgeRegion: {{TypeID: 3, Price: 2, Volume: 5, LocationID: jitaHub}, {TypeID: 3, Price: 1, Volume: 5, LocationID: jitaHub, IsBuy: true}}}}
		w.onRead = func() {
			waiting.Add(1)
			<-release
			waiting.Add(-1)
		}
		p := trade.NewPricer("test", w.open, w.public, registry{}, hubSDE{})
		var books map[int64][]pricing.Order
		var err error
		go func() {
			books, err = p.HubBooks(context.Background(), config.BuiltinHubs[0], []int64{8, 7, 6, 5, 4, 3, 2, 1, 3, 8})
		}()
		var overlaps []int32
		for {
			synctest.Wait()
			n := waiting.Load()
			if n == 0 {
				break
			}
			overlaps = append(overlaps, n)
			for range n {
				release <- struct{}{}
			}
		}
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(overlaps, []int32{4, 4}) {
			t.Errorf("reads ran in overlaps of %v, want [4 4]", overlaps)
		}
		if ids := slices.Sorted(maps.Keys(books)); !slices.Equal(ids, []int64{1, 2, 3, 4, 5, 6, 7, 8}) || !slices.Equal(books[3], []pricing.Order{{Price: 2, Volume: 5, LocationID: jitaHub}}) {
			t.Errorf("books = %v", books)
		}
		slices.Sort(w.asked)
		want := []string{"10000002 1 sell", "10000002 2 sell", "10000002 3 sell", "10000002 4 sell", "10000002 5 sell", "10000002 6 sell", "10000002 7 sell", "10000002 8 sell"}
		if !slices.Equal(w.asked, want) {
			t.Errorf("order reads = %v, want %v", w.asked, want)
		}
	})
}

// Several failed reads give one error, the first, and no partial books.
func TestPricer_HubBooksReportsOneError(t *testing.T) {
	w := &hubWorld{ordersErr: errBoom}
	p := trade.NewPricer("test", w.open, w.public, registry{}, hubSDE{})
	books, err := p.HubBooks(context.Background(), config.BuiltinHubs[0], []int64{1, 2, 3, 4, 5, 6})
	if books != nil || !errors.Is(err, errBoom) || strings.Count(err.Error(), "boom") != 1 || !strings.HasPrefix(err.Error(), "sell orders for type ") {
		t.Errorf("books = %v, err = %v, want one sell order error", books, err)
	}
}

// Books already read are used as they are, with no more ESI calls.
func TestPricer_QuoteUsesTheBooksGiven(t *testing.T) {
	w := &hubWorld{ordersErr: errBoom}
	p := trade.NewPricer("test", w.open, w.public, registry{}, hubSDE{})
	lines, err := p.Quote(context.Background(), config.BuiltinHubs[0], []trade.Item{{TypeID: 34, Quantity: 2}}, map[int64][]pricing.Order{34: {{Price: 6, Volume: 9, LocationID: jitaHub}}})
	if err != nil {
		t.Fatal(err)
	}
	wantJSON(t, lines, `[{"typeId":34,"name":"Tritanium","quantity":2,"averagePrice":6,"lowestPrice":6,"total":12,"depthAtHub":9,"m3":0.02}]`)
	if len(w.asked) != 0 {
		t.Errorf("order reads = %v, want none", w.asked)
	}
}

func TestPricer_HubReportsAConfigError(t *testing.T) {
	p := trade.NewPricer("test", (&hubWorld{}).open, (&hubWorld{}).public, registry{err: errBoom}, hubSDE{})
	if _, err := p.Hub("Jita"); err != errBoom {
		t.Errorf("err = %v, want the store's own error", err)
	}
}
