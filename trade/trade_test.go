package trade_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"

	"github.com/rusher2004/new-eden-agent-toolkit/config"
	"github.com/rusher2004/new-eden-agent-toolkit/operation"
	"github.com/rusher2004/new-eden-agent-toolkit/trade"
)

var (
	errBoom   = errors.New("boom")
	errNoAuth = errors.New("no refresh token")
	issued    = time.Date(2026, 7, 1, 12, 0, 0, 0, time.UTC)
)

// market fakes every ESI call the trade operations make, as a character and
// as the public. It records what it was asked, and fails every call with err
// when set.
type market struct {
	err error

	characterOrders []esiapi.CharactersCharacterIdOrdersGetInner
	characterHist   []esiapi.CharactersCharacterIdOrdersHistoryGetInner
	corpOrders      []esiapi.CorporationsCorporationIdOrdersGetInner
	corpHist        []esiapi.CorporationsCorporationIdOrdersHistoryGetInner
	structure       []esiapi.MarketsStructuresStructureIdGetInner
	regionOrders    []esiapi.MarketsRegionIdOrdersGetInner
	groupIDs        []int64
	group           *esiapi.MarketsGroupsMarketGroupIdGet
	prices          []esiapi.MarketsPricesGetInner
	history         []esiapi.MarketsRegionIdHistoryGetInner
	types           []int64
	totalPages      int32

	// asked records each call as its name and arguments.
	asked []string
}

func (m *market) record(call string, args ...any) {
	m.asked = append(m.asked, fmt.Sprintf("%s%v", call, args))
}

func (m *market) CharacterMarketOrders(context.Context) ([]esiapi.CharactersCharacterIdOrdersGetInner, error) {
	m.record("CharacterMarketOrders")
	return m.characterOrders, m.err
}

func (m *market) CharacterMarketOrderHistory(_ context.Context, page int32) ([]esiapi.CharactersCharacterIdOrdersHistoryGetInner, int32, error) {
	m.record("CharacterMarketOrderHistory", page)
	return m.characterHist, m.totalPages, m.err
}

func (m *market) CorporationMarketOrders(_ context.Context, corporationID int64, page int32) ([]esiapi.CorporationsCorporationIdOrdersGetInner, int32, error) {
	m.record("CorporationMarketOrders", corporationID, page)
	return m.corpOrders, m.totalPages, m.err
}

func (m *market) CorporationMarketOrderHistory(_ context.Context, corporationID int64, page int32) ([]esiapi.CorporationsCorporationIdOrdersHistoryGetInner, int32, error) {
	m.record("CorporationMarketOrderHistory", corporationID, page)
	return m.corpHist, m.totalPages, m.err
}

func (m *market) StructureMarketOrders(_ context.Context, structureID int64, page int32) ([]esiapi.MarketsStructuresStructureIdGetInner, int32, error) {
	m.record("StructureMarketOrders", structureID, page)
	return m.structure, m.totalPages, m.err
}

func (m *market) MarketGroups(context.Context) ([]int64, error) {
	m.record("MarketGroups")
	return m.groupIDs, m.err
}

func (m *market) MarketGroup(_ context.Context, id int64) (*esiapi.MarketsGroupsMarketGroupIdGet, error) {
	m.record("MarketGroup", id)
	return m.group, m.err
}

func (m *market) MarketPrices(context.Context) ([]esiapi.MarketsPricesGetInner, error) {
	m.record("MarketPrices")
	return m.prices, m.err
}

func (m *market) MarketHistory(_ context.Context, regionID, typeID int64) ([]esiapi.MarketsRegionIdHistoryGetInner, error) {
	m.record("MarketHistory", regionID, typeID)
	return m.history, m.err
}

func (m *market) MarketOrders(_ context.Context, regionID int64, orderType string, typeID int64, page int32) ([]esiapi.MarketsRegionIdOrdersGetInner, int32, error) {
	m.record("MarketOrders", regionID, orderType, typeID, page)
	return m.regionOrders, m.totalPages, m.err
}

func (m *market) MarketTypes(_ context.Context, regionID int64, page int32) ([]int64, int32, error) {
	m.record("MarketTypes", regionID, page)
	return m.types, m.totalPages, m.err
}

// names fakes both name lookups from fixed maps and counts how often each is
// asked.
type names struct {
	types, systems, regions map[int64]string
	typeCalls, systemCalls  int
}

func (n *names) TypeNames(_ context.Context, ids []int64) map[int64]string {
	n.typeCalls++
	return pick(n.types, ids)
}

func (n *names) SystemNames(_ context.Context, ids []int64) map[int64]string {
	n.systemCalls++
	return pick(n.systems, ids)
}

func (n *names) RegionNames(_ context.Context, ids []int64) map[int64]string {
	return pick(n.regions, ids)
}

func pick(from map[int64]string, ids []int64) map[int64]string {
	out := map[int64]string{}
	for _, id := range ids {
		if name, ok := from[id]; ok {
			out[id] = name
		}
	}
	return out
}

func fixtureNames() *names {
	return &names{
		types:   map[int64]string{34: "Tritanium", 587: "Rifter"},
		systems: map[int64]string{30000142: "Jita"},
		regions: map[int64]string{10000002: "The Forge"},
	}
}

// registry is the logged-in characters: only 7.
type registry struct{ err error }

func (r registry) Load() (config.Config, error) {
	if r.err != nil {
		return config.Config{}, r.err
	}
	return config.Config{Characters: []config.Character{{ID: 7, Name: "Test Pilot"}}}, nil
}

func (r registry) Update(func(*config.Config) error) ([]config.Change, error) {
	return nil, errors.New("the market data operations change no saved state")
}

// UniverseStructureDetail, PublicContracts and PublicContractItems belong to
// the hub operations, whose tests fake them in hubs_test.go.
func (m *market) UniverseStructureDetail(context.Context, int64) (*esiapi.UniverseStructuresStructureIdGet, error) {
	return nil, errors.New("market: UniverseStructureDetail is not faked")
}

func (m *market) PublicContracts(context.Context, int64, int32) ([]esiapi.ContractsPublicRegionIdGetInner, int32, error) {
	return nil, 0, errors.New("market: PublicContracts is not faked")
}

func (m *market) PublicContractItems(context.Context, int64, int32) ([]esiapi.ContractsPublicItemsContractIdGetInner, int32, error) {
	return nil, 0, errors.New("market: PublicContractItems is not faked")
}

// service builds a Service whose character and public clients are m, and
// counts the character clients it opened.
func service(m *market, n *names) (*trade.Service, *int) {
	opened := new(int)
	open := func(context.Context, int32) (*market, error) {
		*opened++
		return m, nil
	}
	return trade.New(open, func() *market { return m }, registry{}, n, n, hubSDE{}, newHubRouting, "test", hubClock), opened
}

func jsonOf(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return string(b)
}

func wantJSON(t *testing.T, got any, want string) {
	t.Helper()
	if g := jsonOf(t, got); g != want {
		t.Errorf("output\n got %s\nwant %s", g, want)
	}
}

func wantAsked(t *testing.T, m *market, want ...string) {
	t.Helper()
	if !slices.Equal(m.asked, want) {
		t.Errorf("ESI calls = %v, want %v", m.asked, want)
	}
}

//go:fix inline
func ptr[T any](v T) *T { return new(v) }

// --- the four owner order lists ---

func TestCharacterOrders_MapsFieldsAndNamesTypeAndRegion(t *testing.T) {
	m := &market{characterOrders: []esiapi.CharactersCharacterIdOrdersGetInner{
		{Duration: 90, Escrow: new(100.5), IsBuyOrder: new(true), IsCorporation: true, Issued: issued, LocationId: 60003760, MinVolume: new(int64(2)),
			OrderId: 123456, Price: 5.55, Range: "region", RegionId: 10000002, TypeId: 34, VolumeRemain: 40, VolumeTotal: 50},
		{Duration: 30, Issued: issued, LocationId: 60008494, OrderId: 654321, Price: 9, Range: "station", RegionId: 10000043, TypeId: 999, VolumeRemain: 1, VolumeTotal: 1},
	}}
	svc, _ := service(m, fixtureNames())

	out, err := svc.CharacterOrders(context.Background(), trade.CharacterOrdersInput{CharacterID: 7})
	if err != nil {
		t.Fatalf("CharacterOrders: %v", err)
	}
	wantJSON(t, out, `{"characterId":7,"orders":[`+
		`{"duration":90,"escrow":100.5,"isBuyOrder":true,"issued":"2026-07-01T12:00:00Z","locationId":60003760,"minVolume":2,"orderId":123456,"price":5.55,"range":"region","regionId":10000002,"regionName":"The Forge","typeId":34,"typeName":"Tritanium","volumeRemain":40,"volumeTotal":50,"isCorporation":true},`+
		`{"duration":30,"issued":"2026-07-01T12:00:00Z","locationId":60008494,"orderId":654321,"price":9,"range":"station","regionId":10000043,"typeId":999,"volumeRemain":1,"volumeTotal":1,"isCorporation":false}]}`)
	wantAsked(t, m, "CharacterMarketOrders[]")
}

func TestCharacterHistory_MapsFieldsAndDefaultsPage(t *testing.T) {
	m := &market{totalPages: 3, characterHist: []esiapi.CharactersCharacterIdOrdersHistoryGetInner{
		{Duration: 90, IsCorporation: false, Issued: issued, LocationId: 60003760, OrderId: 111222, Price: 5.5, Range: "region", RegionId: 10000002, State: "expired", TypeId: 587, VolumeRemain: 0, VolumeTotal: 10},
	}}
	svc, _ := service(m, fixtureNames())

	out, err := svc.CharacterHistory(context.Background(), trade.CharacterHistoryInput{CharacterID: 7})
	if err != nil {
		t.Fatalf("CharacterHistory: %v", err)
	}
	wantJSON(t, out, `{"characterId":7,"page":1,"totalPages":3,"orders":[`+
		`{"duration":90,"issued":"2026-07-01T12:00:00Z","locationId":60003760,"orderId":111222,"price":5.5,"range":"region","regionId":10000002,"regionName":"The Forge","typeId":587,"typeName":"Rifter","volumeRemain":0,"volumeTotal":10,"isCorporation":false,"state":"expired"}]}`)
	// The page ESI is asked for is the raw input; only the reported page defaults.
	wantAsked(t, m, "CharacterMarketOrderHistory[0]")

	m.asked = nil
	out, err = svc.CharacterHistory(context.Background(), trade.CharacterHistoryInput{CharacterID: 7, Page: 2})
	if err != nil {
		t.Fatalf("CharacterHistory page 2: %v", err)
	}
	if out.Page != 2 {
		t.Errorf("page = %d, want 2", out.Page)
	}
	wantAsked(t, m, "CharacterMarketOrderHistory[2]")
}

func TestCorporationOrders_MapsFieldsAndDefaultsPage(t *testing.T) {
	m := &market{totalPages: 2, corpOrders: []esiapi.CorporationsCorporationIdOrdersGetInner{
		{Duration: 90, Escrow: new(7.25), IsBuyOrder: new(false), Issued: issued, IssuedBy: 9, LocationId: 60003760, MinVolume: new(int64(1)),
			OrderId: 333444, Price: 5.5, Range: "region", RegionId: 10000002, TypeId: 34, VolumeRemain: 5, VolumeTotal: 10, WalletDivision: 1},
	}}
	svc, _ := service(m, fixtureNames())

	out, err := svc.CorporationOrders(context.Background(), trade.CorporationOrdersInput{CharacterID: 7, CorporationID: 98000001})
	if err != nil {
		t.Fatalf("CorporationOrders: %v", err)
	}
	wantJSON(t, out, `{"characterId":7,"corporationId":98000001,"page":1,"totalPages":2,"orders":[`+
		`{"duration":90,"escrow":7.25,"isBuyOrder":false,"issued":"2026-07-01T12:00:00Z","locationId":60003760,"minVolume":1,"orderId":333444,"price":5.5,"range":"region","regionId":10000002,"regionName":"The Forge","typeId":34,"typeName":"Tritanium","volumeRemain":5,"volumeTotal":10,"issuedBy":9,"walletDivision":1}]}`)
	wantAsked(t, m, "CorporationMarketOrders[98000001 0]")
}

func TestCorporationHistory_MapsFieldsAndKeepsAbsentIssuedBy(t *testing.T) {
	m := &market{totalPages: 1, corpHist: []esiapi.CorporationsCorporationIdOrdersHistoryGetInner{
		{Duration: 90, Issued: issued, IssuedBy: new(int64(9)), LocationId: 60003760, OrderId: 555, Price: 5.5, Range: "region", RegionId: 10000002, State: "cancelled", TypeId: 34, VolumeTotal: 10, WalletDivision: 2},
		{Duration: 90, Issued: issued, LocationId: 60003760, OrderId: 777, Price: 5.5, Range: "region", RegionId: 10000002, State: "expired", TypeId: 34, VolumeTotal: 10, WalletDivision: 3},
	}}
	svc, _ := service(m, fixtureNames())

	out, err := svc.CorporationHistory(context.Background(), trade.CorporationHistoryInput{CharacterID: 7, CorporationID: 98000001, Page: 4})
	if err != nil {
		t.Fatalf("CorporationHistory: %v", err)
	}
	wantJSON(t, out, `{"characterId":7,"corporationId":98000001,"page":4,"totalPages":1,"orders":[`+
		`{"duration":90,"issued":"2026-07-01T12:00:00Z","locationId":60003760,"orderId":555,"price":5.5,"range":"region","regionId":10000002,"regionName":"The Forge","typeId":34,"typeName":"Tritanium","volumeRemain":0,"volumeTotal":10,"state":"cancelled","issuedBy":9,"walletDivision":2},`+
		`{"duration":90,"issued":"2026-07-01T12:00:00Z","locationId":60003760,"orderId":777,"price":5.5,"range":"region","regionId":10000002,"regionName":"The Forge","typeId":34,"typeName":"Tritanium","volumeRemain":0,"volumeTotal":10,"state":"expired","walletDivision":3}]}`)
	wantAsked(t, m, "CorporationMarketOrderHistory[98000001 4]")
}

// Every character-scoped operation stops before opening a client for a
// character that isn't logged in, names the failure after the operation, and
// wraps what went wrong.
func TestCharacterScopedOperations_Failures(t *testing.T) {
	calls := map[string]func(*trade.Service, int32) error{
		"list character market orders": func(s *trade.Service, id int32) error {
			_, err := s.CharacterOrders(context.Background(), trade.CharacterOrdersInput{CharacterID: id})
			return err
		},
		"list character market order history": func(s *trade.Service, id int32) error {
			_, err := s.CharacterHistory(context.Background(), trade.CharacterHistoryInput{CharacterID: id})
			return err
		},
		"list corporation market orders": func(s *trade.Service, id int32) error {
			_, err := s.CorporationOrders(context.Background(), trade.CorporationOrdersInput{CharacterID: id, CorporationID: 1})
			return err
		},
		"list corporation market order history": func(s *trade.Service, id int32) error {
			_, err := s.CorporationHistory(context.Background(), trade.CorporationHistoryInput{CharacterID: id, CorporationID: 1})
			return err
		},
		"list structure market orders": func(s *trade.Service, id int32) error {
			_, err := s.StructureBook(context.Background(), trade.StructureBookInput{CharacterID: id, StructureID: 1000000000001})
			return err
		},
	}
	for what, call := range calls {
		t.Run(what, func(t *testing.T) {
			m := &market{}
			svc, opened := service(m, fixtureNames())

			err := call(svc, 999)
			if want := what + " for character 999: character not found"; err == nil || err.Error() != want {
				t.Errorf("unknown character: err = %v, want %q", err, want)
			}
			if *opened != 0 || len(m.asked) != 0 {
				t.Errorf("unknown character opened %d clients and made calls %v, want none", *opened, m.asked)
			}

			m.err = errBoom
			err = call(svc, 7)
			if want := what + ": boom"; err == nil || err.Error() != want || !errors.Is(err, errBoom) {
				t.Errorf("ESI error: err = %v, want %q wrapping errBoom", err, want)
			}

			failOpen := trade.New(func(context.Context, int32) (*market, error) { return nil, errNoAuth },
				func() *market { return m }, registry{}, fixtureNames(), fixtureNames(), hubSDE{}, newHubRouting, "test", hubClock)
			err = call(failOpen, 7)
			if want := what + ": no refresh token"; err == nil || err.Error() != want || !errors.Is(err, errNoAuth) {
				t.Errorf("open error: err = %v, want %q wrapping errNoAuth", err, want)
			}
		})
	}
}

// --- groups, prices and history ---

func TestGroups_ListsIDs(t *testing.T) {
	m := &market{groupIDs: []int64{1, 2, 3}}
	svc, _ := service(m, fixtureNames())

	out, err := svc.Groups(context.Background(), trade.GroupsInput{})
	if err != nil {
		t.Fatalf("Groups: %v", err)
	}
	wantJSON(t, out, `{"marketGroupIds":[1,2,3]}`)
}

func TestGroup_MapsFieldsWithAndWithoutParent(t *testing.T) {
	m := &market{group: &esiapi.MarketsGroupsMarketGroupIdGet{MarketGroupId: 9, Name: "Ammo & Charges", Description: "Things that go bang", ParentGroupId: new(int64(1)), Types: []int64{10, 11}}}
	svc, _ := service(m, fixtureNames())

	out, err := svc.Group(context.Background(), trade.GroupInput{MarketGroupID: 9})
	if err != nil {
		t.Fatalf("Group: %v", err)
	}
	b, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"marketGroupId":9,"name":"Ammo \u0026 Charges","description":"Things that go bang","parentGroupId":1,"types":[10,11]}`; string(b) != want {
		t.Errorf("output\n got %s\nwant %s", b, want)
	}
	wantAsked(t, m, "MarketGroup[9]")

	m.group = &esiapi.MarketsGroupsMarketGroupIdGet{MarketGroupId: 1, Name: "Root", Description: "d", Types: []int64{}}
	out, err = svc.Group(context.Background(), trade.GroupInput{MarketGroupID: 1})
	if err != nil {
		t.Fatalf("Group root: %v", err)
	}
	wantJSON(t, out, `{"marketGroupId":1,"name":"Root","description":"d","types":[]}`)
}

func TestPrices_MapsFieldsAndNamesTypes(t *testing.T) {
	m := &market{prices: []esiapi.MarketsPricesGetInner{
		{TypeId: 34, AdjustedPrice: new(306.11), AveragePrice: new(306.29)},
		{TypeId: 999},
	}}
	svc, _ := service(m, fixtureNames())

	out, err := svc.Prices(context.Background(), trade.PricesInput{})
	if err != nil {
		t.Fatalf("Prices: %v", err)
	}
	wantJSON(t, out, `{"prices":[{"typeId":34,"typeName":"Tritanium","adjustedPrice":306.11,"averagePrice":306.29},{"typeId":999}]}`)
}

func TestHistory_MapsFields(t *testing.T) {
	m := &market{history: []esiapi.MarketsRegionIdHistoryGetInner{{Average: 5.5, Date: "2026-07-20", Highest: 6, Lowest: 5, OrderCount: 10, Volume: 1000}}}
	svc, _ := service(m, fixtureNames())

	out, err := svc.History(context.Background(), trade.HistoryInput{RegionID: 10000002, TypeID: 34})
	if err != nil {
		t.Fatalf("History: %v", err)
	}
	wantJSON(t, out, `{"regionId":10000002,"typeId":34,"history":[{"average":5.5,"date":"2026-07-20","highest":6,"lowest":5,"orderCount":10,"volume":1000}]}`)
	wantAsked(t, m, "MarketHistory[10000002 34]")
}

// --- order books ---

func TestRegionOrders_MapsFieldsAndNamesTypeAndSystem(t *testing.T) {
	m := &market{totalPages: 5, regionOrders: []esiapi.MarketsRegionIdOrdersGetInner{
		{Duration: 90, IsBuyOrder: true, Issued: issued, LocationId: 60003760, MinVolume: 1, OrderId: 106, Price: 5.55, Range: "region", SystemId: 30000142, TypeId: 34, VolumeRemain: 500, VolumeTotal: 1000},
		{Duration: 30, Issued: issued, LocationId: 60008494, OrderId: 107, Price: 9, Range: "station", SystemId: 30002187, TypeId: 999, VolumeRemain: 1, VolumeTotal: 1},
	}}
	svc, _ := service(m, fixtureNames())

	out, err := svc.RegionOrders(context.Background(), trade.RegionOrdersInput{RegionID: 10000002, OrderType: "all", TypeID: 34})
	if err != nil {
		t.Fatalf("RegionOrders: %v", err)
	}
	wantJSON(t, out, `{"regionId":10000002,"orderType":"all","page":1,"totalPages":5,"orders":[`+
		`{"duration":90,"isBuyOrder":true,"issued":"2026-07-01T12:00:00Z","locationId":60003760,"minVolume":1,"orderId":106,"price":5.55,"range":"region","systemId":30000142,"systemName":"Jita","typeId":34,"typeName":"Tritanium","volumeRemain":500,"volumeTotal":1000},`+
		`{"duration":30,"isBuyOrder":false,"issued":"2026-07-01T12:00:00Z","locationId":60008494,"minVolume":0,"orderId":107,"price":9,"range":"station","systemId":30002187,"typeId":999,"volumeRemain":1,"volumeTotal":1}]}`)
	wantAsked(t, m, "MarketOrders[10000002 all 34 0]")
}

// ESI is the one to reject an order type, so a bad one reaches it unchanged.
func TestRegionOrders_PassesOrderTypeThroughUnvalidated(t *testing.T) {
	m := &market{err: errBoom}
	svc, _ := service(m, fixtureNames())

	_, err := svc.RegionOrders(context.Background(), trade.RegionOrdersInput{RegionID: 10000002, OrderType: "sideways", Page: 3})
	if err == nil || err.Error() != "list market orders: boom" || !errors.Is(err, errBoom) {
		t.Errorf("err = %v, want %q wrapping errBoom", err, "list market orders: boom")
	}
	wantAsked(t, m, "MarketOrders[10000002 sideways 0 3]")
}

func TestStructureBook_MapsFieldsAndHasNoSystemName(t *testing.T) {
	m := &market{totalPages: 2, structure: []esiapi.MarketsStructuresStructureIdGetInner{
		{Duration: 90, IsBuyOrder: false, Issued: issued, LocationId: 1000000000001, MinVolume: 1, OrderId: 105, Price: 12.5, Range: "station", TypeId: 34, VolumeRemain: 250, VolumeTotal: 1000},
	}}
	n := fixtureNames()
	svc, _ := service(m, n)

	out, err := svc.StructureBook(context.Background(), trade.StructureBookInput{CharacterID: 7, StructureID: 1000000000001, Page: 2})
	if err != nil {
		t.Fatalf("StructureBook: %v", err)
	}
	wantJSON(t, out, `{"characterId":7,"structureId":1000000000001,"page":2,"totalPages":2,"orders":[`+
		`{"duration":90,"isBuyOrder":false,"issued":"2026-07-01T12:00:00Z","locationId":1000000000001,"minVolume":1,"orderId":105,"price":12.5,"range":"station","typeId":34,"typeName":"Tritanium","volumeRemain":250,"volumeTotal":1000}]}`)
	if n.systemCalls != 1 {
		t.Errorf("system names asked %d times, want once (every order has system 0, which has no name)", n.systemCalls)
	}
	wantAsked(t, m, "StructureMarketOrders[1000000000001 2]")
}

func TestTypes_NamesAlignWithIDsAndMissesAreEmpty(t *testing.T) {
	m := &market{totalPages: 7, types: []int64{587, 999, 34}}
	svc, _ := service(m, fixtureNames())

	out, err := svc.Types(context.Background(), trade.TypesInput{RegionID: 10000002})
	if err != nil {
		t.Fatalf("Types: %v", err)
	}
	wantJSON(t, out, `{"regionId":10000002,"page":1,"totalPages":7,"typeIds":[587,999,34],"typeNames":["Rifter","","Tritanium"]}`)
	wantAsked(t, m, "MarketTypes[10000002 0]")
}

func TestPublicOperations_WrapErrors(t *testing.T) {
	calls := map[string]func(*trade.Service) error{
		"list market groups": func(s *trade.Service) error {
			_, err := s.Groups(context.Background(), trade.GroupsInput{})
			return err
		},
		"get market group": func(s *trade.Service) error {
			_, err := s.Group(context.Background(), trade.GroupInput{MarketGroupID: 9})
			return err
		},
		"list market prices": func(s *trade.Service) error {
			_, err := s.Prices(context.Background(), trade.PricesInput{})
			return err
		},
		"get market history": func(s *trade.Service) error {
			_, err := s.History(context.Background(), trade.HistoryInput{RegionID: 1, TypeID: 2})
			return err
		},
		"list market orders": func(s *trade.Service) error {
			_, err := s.RegionOrders(context.Background(), trade.RegionOrdersInput{RegionID: 1, OrderType: "all"})
			return err
		},
		"list market types": func(s *trade.Service) error {
			_, err := s.Types(context.Background(), trade.TypesInput{RegionID: 1})
			return err
		},
	}
	for what, call := range calls {
		t.Run(what, func(t *testing.T) {
			svc, opened := service(&market{err: errBoom}, fixtureNames())
			err := call(svc)
			if want := what + ": boom"; err == nil || err.Error() != want || !errors.Is(err, errBoom) {
				t.Errorf("err = %v, want %q wrapping errBoom", err, want)
			}
			if *opened != 0 {
				t.Errorf("a public operation opened %d character clients, want none", *opened)
			}
		})
	}
}

// --- the plain functions the planners call ---

func TestOrders_MapsAFullPageAndKeepsTheClientsError(t *testing.T) {
	m := &market{totalPages: 4, regionOrders: []esiapi.MarketsRegionIdOrdersGetInner{
		{Duration: 90, IsBuyOrder: true, Issued: issued, LocationId: 60003760, MinVolume: 1, OrderId: 106, Price: 5.55, Range: "region", SystemId: 30000142, TypeId: 34, VolumeRemain: 500, VolumeTotal: 1000},
	}}

	got, pages, err := trade.Orders(context.Background(), m, 10000002, "sell", 34, 3)
	if err != nil || pages != 4 {
		t.Fatalf("Orders = %v pages, err %v; want 4, nil", pages, err)
	}
	wantJSON(t, got, `[{"duration":90,"isBuyOrder":true,"issued":"2026-07-01T12:00:00Z","locationId":60003760,"minVolume":1,"orderId":106,"price":5.55,"range":"region","systemId":30000142,"typeId":34,"volumeRemain":500,"volumeTotal":1000}]`)
	wantAsked(t, m, "MarketOrders[10000002 sell 34 3]")

	m.err = errBoom
	if _, _, err := trade.Orders(context.Background(), m, 1, "all", 0, 1); err != errBoom {
		t.Errorf("err = %v, want the client's own errBoom, unwrapped", err)
	}
}

func TestStructureOrders_MapsAFullPageAndKeepsTheClientsError(t *testing.T) {
	m := &market{totalPages: 2, structure: []esiapi.MarketsStructuresStructureIdGetInner{
		{Duration: 90, Issued: issued, LocationId: 1000000000001, MinVolume: 1, OrderId: 105, Price: 12.5, Range: "station", TypeId: 34, VolumeRemain: 250, VolumeTotal: 1000},
	}}

	got, pages, err := trade.StructureOrders(context.Background(), m, 1000000000001, 5)
	if err != nil || pages != 2 {
		t.Fatalf("StructureOrders = %v pages, err %v; want 2, nil", pages, err)
	}
	wantJSON(t, got, `[{"duration":90,"isBuyOrder":false,"issued":"2026-07-01T12:00:00Z","locationId":1000000000001,"minVolume":1,"orderId":105,"price":12.5,"range":"station","typeId":34,"volumeRemain":250,"volumeTotal":1000}]`)
	wantAsked(t, m, "StructureMarketOrders[1000000000001 5]")

	m.err = errBoom
	if _, _, err := trade.StructureOrders(context.Background(), m, 1, 1); err != errBoom {
		t.Errorf("err = %v, want the client's own errBoom, unwrapped", err)
	}
}

func TestPrices_MapsEveryPriceAndKeepsTheClientsError(t *testing.T) {
	m := &market{prices: []esiapi.MarketsPricesGetInner{{TypeId: 34, AdjustedPrice: new(306.11)}}}

	got, err := trade.Prices(context.Background(), m)
	if err != nil {
		t.Fatalf("Prices: %v", err)
	}
	wantJSON(t, got, `[{"typeId":34,"adjustedPrice":306.11}]`)

	m.err = errBoom
	if _, err := trade.Prices(context.Background(), m); err != errBoom {
		t.Errorf("err = %v, want the client's own errBoom, unwrapped", err)
	}
}

func TestOperations_NamesKindsAndDescriptions(t *testing.T) {
	svc, _ := service(&market{}, fixtureNames())
	want := map[string]string{
		"list_character_market_orders":          "List a logged-in EVE Online character's open market orders.",
		"list_character_market_order_history":   "List a logged-in EVE Online character's cancelled/expired market orders from the last 90 days.",
		"list_corporation_market_orders":        "List a corporation's open market orders, using a logged-in character's roles to authorize.",
		"list_corporation_market_order_history": "List a corporation's cancelled/expired market orders from the last 90 days, using a logged-in character's roles to authorize.",
		"list_market_groups":                    "List every market group ID in the game (public data, no character required).",
		"get_market_group":                      "Get detail for one market group, including its item types (public data, no character required).",
		"list_market_prices":                    "List ESI's adjusted/average price for every priced item type in the game (public data, no character required).",
		"get_market_history":                    "Get daily historical market statistics for one item type in one region (public data, no character required).",
		"list_market_orders":                    "List live market orders in a region, optionally filtered to one item type (public data, no character required).",
		"list_market_types":                     "List the item type IDs with at least one active market order in a region (public data, no character required).",
		"list_structure_market_orders":          "List live market orders in a player structure, using a logged-in character's docking access to authorize.",
		"list_hub_profiles":                     "List the trade hubs to buy and sell at (~/.neat/hubs.yaml): the five NPC hubs, the player markets near Jita and the Amamake Keepstar to start with, plus any the user saved. Each has its kind (NPC station or player structure), tier, system and region, what it's good for, its latest validation, and whether that validation is stale. The first hub is the default for pricing.",
		"save_hub_profile":                      "Save a trade hub, or update one: its name, system and region are read from the game (a player structure needs a character with docking access, which neat then uses to read its market). Records the user's tier, traits and notes. Returns every value it changed. Writes to ~/.neat/hubs.yaml only.",
		"delete_hub_profile":                    "Delete a trade hub from ~/.neat/hubs.yaml. A built-in hub the user deletes stays deleted.",
		"validate_trade_hub":                    "Measure how good a trade hub is on live ESI data and record the dated result on it: how many of a basket of 24 everyday goods it has for sale (or a basket you give), with its sell and buy order counts, and optionally its public contracts by value with the capital ship groups on offer (the check for a capital market). Works for a saved hub or a new station or structure ID, which it then saves. Run it before relying on a hub whose validation is stale. Writes to ~/.neat/hubs.yaml only.",
		"compare_trade_hubs":                    "Rank trade hubs for a shopping list: how many items each supplies in full, the total walking each hub's live order book, and, with from, the gate jumps from a system such as the staging system. Use it to find the nearest hub that actually stocks what a plan needs.",
		"quote_market_purchase":                 "Price a shopping list against a trade hub's live sell order book, walking depth for the full quantity; returns average and total per item, shortfalls, volume, and an in-game Multibuy list.",
	}
	writes := map[string]bool{"save_hub_profile": true, "delete_hub_profile": true, "validate_trade_hub": true}
	got := map[string]string{}
	for _, op := range svc.Operations() {
		got[op.Name] = op.Description
		if isWrite := op.Kind == operation.Write; isWrite != writes[op.Name] {
			t.Errorf("%s: write = %v, want %v", op.Name, isWrite, writes[op.Name])
		}
	}
	if len(got) != len(want) {
		t.Errorf("%d operations, want %d", len(got), len(want))
	}
	for name, desc := range want {
		if got[name] != desc {
			t.Errorf("%s description = %q, want %q", name, got[name], desc)
		}
	}
}
