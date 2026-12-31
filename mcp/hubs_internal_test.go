package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"

	"github.com/rusher2004/new-eden-agent-toolkit/config"
	"github.com/rusher2004/new-eden-agent-toolkit/market"
)

const (
	jitaHub     = int64(60003760)
	amarrHub    = int64(60008494)
	amamakeHub  = int64(1022167642188)
	forgeRegion = int64(10000002)
)

// stubHubMarkets fakes p's ESI market and contract reads. regionOrders
// holds every order by region; structure orders come from structOrders and
// need docking[character].
func stubHubMarkets(t *testing.T, p *planner, regionOrders map[int64][]market.BookOrder, structOrders []market.BookOrder, docking map[int32]bool) {
	t.Helper()
	origT, origN := today, now
	t.Cleanup(func() { today, now = origT, origN })
	today = func() string { return "2026-11-20" }
	now = func() time.Time { return time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC) }
	var fake fakeESI
	fake.marketOrders = func(_ context.Context, regionID int64, orderType string, typeID int64, _ int32) ([]esiapi.MarketsRegionIdOrdersGetInner, int32, error) {
		var out []esiapi.MarketsRegionIdOrdersGetInner
		for _, o := range regionOrders[regionID] {
			if o.TypeID == typeID && (orderType == "all" || (orderType == "sell") == !o.IsBuy) {
				out = append(out, esiapi.MarketsRegionIdOrdersGetInner{TypeId: o.TypeID, Price: o.Price, VolumeRemain: o.Volume, LocationId: o.LocationID, IsBuyOrder: o.IsBuy})
			}
		}
		return out, 1, nil
	}
	price := func(p float64) *float64 { return &p }
	loc := func(l int64) *int64 { return &l }
	fake.publicContracts = func(context.Context, int64, int32) ([]esiapi.ContractsPublicRegionIdGetInner, int32, error) {
		return []esiapi.ContractsPublicRegionIdGetInner{
			{ContractId: 1, Type: "item_exchange", Price: price(12e9), StartLocationId: loc(jitaHub)},
			{ContractId: 2, Type: "item_exchange", Price: price(2e9), StartLocationId: loc(jitaHub)},
			{ContractId: 3, Type: "courier", Price: price(50e9), StartLocationId: loc(jitaHub)},
		}, 1, nil
	}
	fake.publicContractItems = func(_ context.Context, contractID int64, _ int32) ([]esiapi.ContractsPublicItemsContractIdGetInner, int32, error) {
		if contractID == 1 {
			return []esiapi.ContractsPublicItemsContractIdGetInner{{TypeId: 28846, Quantity: 1, IsIncluded: true}}, 1, nil
		}
		return []esiapi.ContractsPublicItemsContractIdGetInner{{TypeId: 34, Quantity: 5, IsIncluded: true}}, 1, nil
	}
	p.openPublicESI = openFakePublicESI(fake)
	p.openESI = openFakeESIFor(func(characterID int32) fakeESI {
		f := fake
		f.structureMarketOrders = func(context.Context, int64, int32) ([]esiapi.MarketsStructuresStructureIdGetInner, int32, error) {
			if !docking[characterID] {
				return nil, 0, errors.New("403 Forbidden")
			}
			var out []esiapi.MarketsStructuresStructureIdGetInner
			for _, o := range structOrders {
				out = append(out, esiapi.MarketsStructuresStructureIdGetInner{TypeId: o.TypeID, Price: o.Price, VolumeRemain: o.Volume, LocationId: o.LocationID, IsBuyOrder: o.IsBuy})
			}
			return out, 1, nil
		}
		return f
	})
}

func TestListHubProfiles_BuiltinsAndStaleness(t *testing.T) {
	store, p := industryTestEnv(t)
	stubHubMarkets(t, p, nil, nil, nil)
	_, out, err := listHubProfilesHandler(store)(context.Background(), nil, struct{}{})
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Hubs) != len(config.BuiltinHubs) || out.Hubs[0].StationID != jitaHub || !out.Hubs[0].ValidationStale {
		t.Errorf("hubs = %+v", out.Hubs)
	}
}

func TestValidateTradeHub_NPCBasketAndContracts(t *testing.T) {
	store, p := industryTestEnv(t)
	stubHubMarkets(t, p, map[int64][]market.BookOrder{forgeRegion: {
		{TypeID: 34, Price: 4, Volume: 1000, LocationID: jitaHub},
		{TypeID: 34, Price: 3.9, Volume: 500, LocationID: jitaHub, IsBuy: true},
		{TypeID: 35, Price: 9, Volume: 10, LocationID: 1}, // elsewhere in The Forge
	}}, nil, nil)
	_, out, err := validateTradeHubHandler("test", p.openESI, p.openPublicESI, store, p.sde)(context.Background(), nil, ValidateTradeHubInput{
		Hub: "Jita", Basket: []ItemInput{{Name: "Tritanium"}, {TypeID: 35}}, Contracts: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	v := out.Hub.Validation
	if v == nil || v.Date != "2026-11-20" || v.Basket.Stocked != 1 || v.Basket.Of != 2 || v.Basket.SellOrders != 1 || v.Basket.BuyOrders != 1 || len(v.Basket.Missing) != 1 {
		t.Fatalf("validation = %+v basket %+v", v, v.Basket)
	}
	if c := v.Contracts; c == nil || c.Public != 2 || c.Over1B != 2 || c.Over10B != 1 || len(c.ShipGroups) != 1 {
		t.Errorf("contracts = %+v", c)
	}
	if len(out.Changes) == 0 || out.Changes[0].Entry != "60003760" {
		t.Errorf("changes = %+v", out.Changes)
	}
	_, list, _ := listHubProfilesHandler(store)(context.Background(), nil, struct{}{})
	if list.Hubs[0].ValidationStale {
		t.Error("a hub validated today is marked stale")
	}
}

func TestValidateTradeHub_StructureNeedsACharacterAndRemembersIt(t *testing.T) {
	store, p := industryTestEnv(t)
	stubHubMarkets(t, p, nil, []market.BookOrder{
		{TypeID: 34, Price: 5, Volume: 10, LocationID: amamakeHub},
		{TypeID: 35, Price: 5, Volume: 10, LocationID: amamakeHub, IsBuy: true},
	}, map[int32]bool{testPilot: true})
	validate := validateTradeHubHandler("test", p.openESI, p.openPublicESI, store, p.sde)
	if _, _, err := validate(context.Background(), nil, ValidateTradeHubInput{Hub: "Amamake"}); err == nil || !strings.Contains(err.Error(), "docking access") {
		t.Errorf("a structure hub with no character: err = %v", err)
	}
	_, out, err := validate(context.Background(), nil, ValidateTradeHubInput{Hub: "Amamake", CharacterID: testPilot, Basket: []ItemInput{{TypeID: 34}, {TypeID: 35}}})
	if err != nil {
		t.Fatal(err)
	}
	if out.Hub.ReadVia == nil || out.Hub.ReadVia.ID != int64(testPilot) || out.Hub.Validation.Basket.Stocked != 1 || out.Hub.Validation.Basket.BuyOrders != 1 {
		t.Errorf("hub = %+v validation %+v", out.Hub, out.Hub.Validation.Basket)
	}

	// The remembered character prices purchases there from now on.
	_, quote, err := quoteMarketPurchaseHandler("test", p.openESI, p.openPublicESI, store, p.sde)(context.Background(), nil, QuoteMarketPurchaseInput{Hub: "Amamake", Items: []ItemInput{{TypeID: 34, Quantity: 5}}})
	if err != nil || len(quote.Lines) != 1 || quote.Lines[0].Total != 25 {
		t.Errorf("quote = %+v, %v", quote, err)
	}
}

func TestCompareTradeHubs_RanksByCoverageThenPriceAndSkipsUnreadable(t *testing.T) {
	store, p := industryTestEnv(t)
	stubHubMarkets(t, p, map[int64][]market.BookOrder{
		forgeRegion: {{TypeID: 34, Price: 4, Volume: 1000, LocationID: jitaHub}, {TypeID: 35, Price: 10, Volume: 1000, LocationID: jitaHub}},
		10000043:    {{TypeID: 34, Price: 3, Volume: 1000, LocationID: amarrHub}},
	}, nil, nil)
	_, out, err := compareTradeHubsHandler("test", p.openESI, p.openPublicESI, store, p.sde)(context.Background(), nil, CompareTradeHubsInput{
		Items: []ItemInput{{TypeID: 34, Quantity: 100}, {TypeID: 35, Quantity: 10}}, Hubs: []string{"Amarr", "Jita", "Amamake"}, From: "Jita",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Hubs) != 2 || out.Hubs[0].HubID != jitaHub || out.Hubs[0].Covered != 2 || out.Hubs[0].Total != 500 || out.Hubs[0].Jumps != 0 || out.Hubs[1].HubID != amarrHub {
		t.Errorf("hubs = %+v", out.Hubs)
	}
	if out.Hubs[0].SecurityDisplay != "0.9" {
		t.Errorf("Jita security = %q", out.Hubs[0].SecurityDisplay)
	}
	if len(out.Warnings) != 1 || !strings.Contains(out.Warnings[0], "Amamake") {
		t.Errorf("warnings = %v, want Amamake skipped for lack of a character", out.Warnings)
	}
}

func TestSaveAndDeleteHubProfile(t *testing.T) {
	store, p := industryTestEnv(t)
	stubHubMarkets(t, p, nil, nil, nil)
	_, out, err := saveHubProfileHandler("test", p.openESI, p.openPublicESI, store, p.sde)(context.Background(), nil, SaveHubProfileInput{ID: jitaHub, Name: "Jita 4-4", Notes: new("my default")})
	if err != nil {
		t.Fatal(err)
	}
	if out.Hub.Name != "Jita 4-4" || out.Hub.Notes != "my default" || out.Hub.Region.ID != forgeRegion || len(out.Changes) != 2 {
		t.Errorf("out = %+v changes %+v", out.Hub, out.Changes)
	}
	_, del, err := deleteHubProfileHandler(store)(context.Background(), nil, DeleteHubProfileInput{Hub: "Amarr"})
	if err != nil || !strings.HasPrefix(del.Deleted, "Amarr VIII") {
		t.Errorf("delete = %+v, %v", del, err)
	}
	cfg, _ := store.Load()
	if _, ok := cfg.HubProfile("Amarr"); ok {
		t.Error("Amarr came back after deleting it")
	}
}

// quoteJSON runs quote_market_purchase over p's sources and returns its
// output as JSON.
func quoteJSON(t *testing.T, store *config.Store, p *planner, in QuoteMarketPurchaseInput) (string, error) {
	t.Helper()
	_, out, err := quoteMarketPurchaseHandler("test", p.openESI, p.openPublicESI, store, p.sde)(context.Background(), nil, in)
	if err != nil {
		return "", err
	}
	raw, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw), nil
}

// With no hub named, a quote walks the first hub's book cheapest first,
// ignoring buy orders and orders elsewhere in the region.
func TestQuoteMarketPurchase_NPCHubWalksDepth(t *testing.T) {
	store, p := industryTestEnv(t)
	stubHubMarkets(t, p, map[int64][]market.BookOrder{forgeRegion: {
		{TypeID: 34, Price: 5, Volume: 1000, LocationID: jitaHub},
		{TypeID: 34, Price: 4, Volume: 100, LocationID: jitaHub},
		{TypeID: 34, Price: 1, Volume: 1000, LocationID: 1},
		{TypeID: 34, Price: 3.9, Volume: 500, LocationID: jitaHub, IsBuy: true},
		{TypeID: 35, Price: 10, Volume: 50, LocationID: jitaHub},
	}}, nil, nil)
	got, err := quoteJSON(t, store, p, QuoteMarketPurchaseInput{Items: []ItemInput{{Name: "Tritanium", Quantity: 200}, {TypeID: 35, Quantity: 10}}})
	if err != nil {
		t.Fatal(err)
	}
	want := `{"hub":"Jita IV - Moon 4 - Caldari Navy Assembly Plant","lines":[` +
		`{"typeId":34,"name":"Tritanium","quantity":200,"averagePrice":4.5,"lowestPrice":4,"total":900,"depthAtHub":1100,"m3":2},` +
		`{"typeId":35,"name":"Pyerite","quantity":10,"averagePrice":10,"lowestPrice":10,"total":100,"depthAtHub":50,"m3":0.1}],` +
		`"total":1000,"m3":2.1,"multibuy":"Tritanium\t200\nPyerite\t10"}`
	if got != want {
		t.Errorf("quote\n got %s\nwant %s", got, want)
	}
}

// A hub without enough for sale prices what it has and reports the rest as a
// shortfall; an item with no orders at all is a shortfall with no price.
func TestQuoteMarketPurchase_Shortfall(t *testing.T) {
	store, p := industryTestEnv(t)
	stubHubMarkets(t, p, map[int64][]market.BookOrder{forgeRegion: {{TypeID: 34, Price: 4, Volume: 100, LocationID: jitaHub}}}, nil, nil)
	got, err := quoteJSON(t, store, p, QuoteMarketPurchaseInput{Hub: "Jita", Items: []ItemInput{{TypeID: 34, Quantity: 250}, {TypeID: 35, Quantity: 100}}})
	if err != nil {
		t.Fatal(err)
	}
	want := `{"hub":"Jita IV - Moon 4 - Caldari Navy Assembly Plant","lines":[` +
		`{"typeId":34,"name":"Tritanium","quantity":250,"averagePrice":4,"lowestPrice":4,"total":400,"shortfall":150,"depthAtHub":100,"m3":2.5},` +
		`{"typeId":35,"name":"Pyerite","quantity":100,"averagePrice":0,"lowestPrice":0,"total":0,"shortfall":100,"depthAtHub":0,"m3":1}],` +
		`"total":400,"m3":3.5,"multibuy":"Tritanium\t250\nPyerite\t100"}`
	if got != want {
		t.Errorf("quote\n got %s\nwant %s", got, want)
	}
}

func TestQuoteMarketPurchase_UnknownItemOrHub(t *testing.T) {
	store, p := industryTestEnv(t)
	stubHubMarkets(t, p, nil, nil, nil)
	for _, tc := range []struct {
		in   QuoteMarketPurchaseInput
		want string
	}{
		{QuoteMarketPurchaseInput{Items: []ItemInput{{TypeID: 34, Quantity: 1}, {Name: "Tritanum", Quantity: 1}}}, `unknown item "Tritanum"`},
		{QuoteMarketPurchaseInput{Hub: "Nowhere", Items: []ItemInput{{Name: "Tritanum", Quantity: 1}}}, `no hub profile named "Nowhere"`},
	} {
		if _, err := quoteJSON(t, store, p, tc.in); err == nil || err.Error() != tc.want {
			t.Errorf("%+v: err = %v, want %q", tc.in, err, tc.want)
		}
	}
}

// A structure hub is read through the named character, and only through it: a
// refusal is the answer, never a reason to try another character.
func TestQuoteMarketPurchase_StructureHub(t *testing.T) {
	const otherPilot = testPilot + 1
	store, p := industryTestEnv(t)
	stubHubMarkets(t, p, nil, []market.BookOrder{
		{TypeID: 34, Price: 5, Volume: 10, LocationID: amamakeHub},
		{TypeID: 34, Price: 1, Volume: 10, LocationID: amamakeHub, IsBuy: true},
		{TypeID: 35, Price: 7, Volume: 10, LocationID: amamakeHub},
	}, map[int32]bool{testPilot: true})
	var opened []int32
	addESILayer(p, func(id int32, _ *fakeESI) { opened = append(opened, id) })
	items := []ItemInput{{TypeID: 34, Quantity: 5}}

	_, err := quoteJSON(t, store, p, QuoteMarketPurchaseInput{Hub: "Amamake", Items: items})
	want := "Amamake - 5 times nearly AT winners is a player structure, so its market can only be read through a character with docking access: pass characterId, or run validate_trade_hub with one so neat remembers it"
	if err == nil || err.Error() != want || len(opened) != 0 {
		t.Errorf("no character: err = %v, opened %v, want %q and none opened", err, opened, want)
	}

	_, err = quoteJSON(t, store, p, QuoteMarketPurchaseInput{Hub: "Amamake", CharacterID: otherPilot, Items: items})
	want = fmt.Sprintf("read structure 1022167642188's market through character %d (it needs docking access and the market scope group): page 1: 403 Forbidden", otherPilot)
	if err == nil || err.Error() != want || !slices.Equal(opened, []int32{otherPilot}) {
		t.Errorf("no docking access: err = %v, opened %v, want %q and only %d", err, opened, want, otherPilot)
	}

	opened = nil
	got, err := quoteJSON(t, store, p, QuoteMarketPurchaseInput{Hub: "Amamake", CharacterID: testPilot, Items: items})
	if err != nil {
		t.Fatal(err)
	}
	wantOut := `{"hub":"Amamake - 5 times nearly AT winners","lines":[{"typeId":34,"name":"Tritanium","quantity":5,"averagePrice":5,"lowestPrice":5,"total":25,"depthAtHub":10,"m3":0.05}],"total":25,"m3":0.05,"multibuy":"Tritanium\t5"}`
	if got != wantOut || !slices.Equal(opened, []int32{testPilot}) {
		t.Errorf("docking character: opened %v\n got %s\nwant %s", opened, got, wantOut)
	}
}
