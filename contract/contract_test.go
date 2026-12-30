package contract_test

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"

	"github.com/rusher2004/new-eden-agent-toolkit/character"
	"github.com/rusher2004/new-eden-agent-toolkit/config"
	"github.com/rusher2004/new-eden-agent-toolkit/contract"
	"github.com/rusher2004/new-eden-agent-toolkit/operation"
)

const (
	pilot      = int32(7)
	corp       = int64(98000001)
	theForge   = int64(10000002)
	contractID = int64(3)
)

var errBoom = errors.New("boom")

// asked is what a fake ESI call was asked for; a call leaves what it doesn't
// take at zero.
type asked struct {
	corporation, contract, region int64
	page                          int32
}

// fakeCharacterESI fakes the ESI calls made as a logged-in character,
// recording what it was asked for. Every call fails with err when it is set.
type fakeCharacterESI struct {
	contracts     []esiapi.CharactersCharacterIdContractsGetInner
	corpContracts []esiapi.CorporationsCorporationIdContractsGetInner
	items         []esiapi.CharactersCharacterIdContractsContractIdItemsGetInner
	bids          []esiapi.CharactersCharacterIdContractsContractIdBidsGetInner
	totalPages    int32
	err           error

	got asked
}

func (f *fakeCharacterESI) CharacterContracts(_ context.Context, page int32) ([]esiapi.CharactersCharacterIdContractsGetInner, int32, error) {
	f.got = asked{page: page}
	return f.contracts, f.totalPages, f.err
}

func (f *fakeCharacterESI) CharacterContractItems(_ context.Context, id int64) ([]esiapi.CharactersCharacterIdContractsContractIdItemsGetInner, error) {
	f.got = asked{contract: id}
	return f.items, f.err
}

func (f *fakeCharacterESI) CharacterContractBids(_ context.Context, id int64) ([]esiapi.CharactersCharacterIdContractsContractIdBidsGetInner, error) {
	f.got = asked{contract: id}
	return f.bids, f.err
}

func (f *fakeCharacterESI) CorporationContracts(_ context.Context, corporation int64, page int32) ([]esiapi.CorporationsCorporationIdContractsGetInner, int32, error) {
	f.got = asked{corporation: corporation, page: page}
	return f.corpContracts, f.totalPages, f.err
}

func (f *fakeCharacterESI) CorporationContractItems(_ context.Context, corporation, id int64) ([]esiapi.CharactersCharacterIdContractsContractIdItemsGetInner, error) {
	f.got = asked{corporation: corporation, contract: id}
	return f.items, f.err
}

func (f *fakeCharacterESI) CorporationContractBids(_ context.Context, corporation, id int64, page int32) ([]esiapi.CharactersCharacterIdContractsContractIdBidsGetInner, int32, error) {
	f.got = asked{corporation: corporation, contract: id, page: page}
	return f.bids, f.totalPages, f.err
}

// fakePublicESI fakes the public ESI calls, recording what it was asked for.
// Every call fails with err when it is set.
type fakePublicESI struct {
	contracts  []esiapi.ContractsPublicRegionIdGetInner
	items      []esiapi.ContractsPublicItemsContractIdGetInner
	bids       []esiapi.ContractsPublicBidsContractIdGetInner
	totalPages int32
	err        error

	got asked
}

func (f *fakePublicESI) PublicContracts(_ context.Context, region int64, page int32) ([]esiapi.ContractsPublicRegionIdGetInner, int32, error) {
	f.got = asked{region: region, page: page}
	return f.contracts, f.totalPages, f.err
}

func (f *fakePublicESI) PublicContractItems(_ context.Context, id int64, page int32) ([]esiapi.ContractsPublicItemsContractIdGetInner, int32, error) {
	f.got = asked{contract: id, page: page}
	return f.items, f.totalPages, f.err
}

func (f *fakePublicESI) PublicContractBids(_ context.Context, id int64, page int32) ([]esiapi.ContractsPublicBidsContractIdGetInner, int32, error) {
	f.got = asked{contract: id, page: page}
	return f.bids, f.totalPages, f.err
}

// fakeTypes resolves type names from a fixed map, leaving out the IDs it lacks.
type fakeTypes map[int64]string

func (f fakeTypes) TypeNames(_ context.Context, ids []int64) map[int64]string {
	out := map[int64]string{}
	for _, id := range ids {
		if n, ok := f[id]; ok {
			out[id] = n
		}
	}
	return out
}

// fakeLoader is a registry of logged-in characters that fails with err when
// it is set.
type fakeLoader struct {
	cfg config.Config
	err error
}

func (f fakeLoader) Load() (config.Config, error) { return f.cfg, f.err }

// onePilot is a registry with one logged-in character, pilot.
var onePilot = fakeLoader{cfg: config.Config{Characters: []config.Character{{ID: pilot, Name: "Test Pilot"}}}}

// privateService returns a Service whose logged-in character's client is
// client. It fails the test if another character's client, or a public one,
// is opened.
func privateService(t *testing.T, client *fakeCharacterESI, types fakeTypes) *contract.Service {
	t.Helper()
	open := func(_ context.Context, id int32) (*fakeCharacterESI, error) {
		if id != pilot {
			t.Errorf("opened character %d's client, want %d", id, pilot)
		}
		return client, nil
	}
	return contract.New(open, neverPublic(t), onePilot, types)
}

// publicService returns a Service whose public client is client, and which
// fails the test if a public lookup opens a character's client.
func publicService(t *testing.T, client *fakePublicESI, types fakeTypes) *contract.Service {
	t.Helper()
	return contract.New(neverOpen(t), func() *fakePublicESI { return client }, fakeLoader{err: errBoom}, types)
}

func neverOpen(t *testing.T) func(context.Context, int32) (*fakeCharacterESI, error) {
	return func(context.Context, int32) (*fakeCharacterESI, error) {
		t.Error("no character ESI client should be opened")
		return nil, errBoom
	}
}

func neverPublic(t *testing.T) func() *fakePublicESI {
	return func() *fakePublicESI {
		t.Error("no public ESI client should be opened")
		return &fakePublicESI{err: errBoom}
	}
}

// checkOut fails unless the call succeeded and returned want.
func checkOut[T any](t *testing.T, got T, err error, want T) {
	t.Helper()
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("out = %+v, want %+v", got, want)
	}
}

// checkErr fails unless err wraps cause and reads exactly want.
func checkErr(t *testing.T, err, cause error, want string) {
	t.Helper()
	if !errors.Is(err, cause) {
		t.Fatalf("err = %v, want wrapping %v", err, cause)
	}
	if err.Error() != want {
		t.Errorf("err = %q, want %q", err, want)
	}
}

func checkAsked(t *testing.T, got, want asked) {
	t.Helper()
	if got != want {
		t.Errorf("ESI was asked for %+v, want %+v", got, want)
	}
}

var (
	issued    = time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	expired   = issued.AddDate(0, 0, 14)
	accepted  = issued.AddDate(0, 0, 1)
	completed = issued.AddDate(0, 0, 2)
)

// fullContract is a contract with every field set, as a character's or
// corporation's listing maps it.
func fullContract() contract.Contract {
	return contract.Contract{
		ContractID: 1, AcceptorID: 2, AssigneeID: 3, IssuerID: 4, IssuerCorporationID: 5,
		Availability: "personal", Status: "finished", Type: "courier", ForCorporation: true,
		DateIssued: issued, DateExpired: expired, DateAccepted: &accepted, DateCompleted: &completed,
		DaysToComplete: new(int64(6)), EndLocationID: new(int64(7)), StartLocationID: new(int64(8)),
		Buyout: new(9.5), Collateral: new(10.5), Price: new(11.5), Reward: new(12.5), Volume: new(13.5),
		Title: new("Haul this"),
	}
}

// --- as a logged-in character ---

func TestCharacterContracts_MapsFieldsAndDefaultsPageTo1(t *testing.T) {
	client := &fakeCharacterESI{totalPages: 3, contracts: []esiapi.CharactersCharacterIdContractsGetInner{{
		ContractId: 1, AcceptorId: 2, AssigneeId: 3, IssuerId: 4, IssuerCorporationId: 5,
		Availability: "personal", Status: "finished", Type: "courier", ForCorporation: true,
		DateIssued: issued, DateExpired: expired, DateAccepted: &accepted, DateCompleted: &completed,
		DaysToComplete: new(int64(6)), EndLocationId: new(int64(7)), StartLocationId: new(int64(8)),
		Buyout: new(9.5), Collateral: new(10.5), Price: new(11.5), Reward: new(12.5), Volume: new(13.5),
		Title: new("Haul this"),
	}}}

	out, err := privateService(t, client, nil).CharacterContracts(context.Background(), contract.CharacterContractsInput{CharacterID: pilot})
	checkOut(t, out, err, contract.CharacterContractsOutput{CharacterID: pilot, Page: 1, TotalPages: 3, Contracts: []contract.Contract{fullContract()}})
	checkAsked(t, client.got, asked{})
}

func TestCorporationContracts_MapsFieldsAndDefaultsPageTo1(t *testing.T) {
	client := &fakeCharacterESI{totalPages: 2, corpContracts: []esiapi.CorporationsCorporationIdContractsGetInner{{
		ContractId: 1, AcceptorId: 2, AssigneeId: 3, IssuerId: 4, IssuerCorporationId: 5,
		Availability: "personal", Status: "finished", Type: "courier", ForCorporation: true,
		DateIssued: issued, DateExpired: expired, DateAccepted: &accepted, DateCompleted: &completed,
		DaysToComplete: new(int64(6)), EndLocationId: new(int64(7)), StartLocationId: new(int64(8)),
		Buyout: new(9.5), Collateral: new(10.5), Price: new(11.5), Reward: new(12.5), Volume: new(13.5),
		Title: new("Haul this"),
	}}}

	out, err := privateService(t, client, nil).CorporationContracts(context.Background(), contract.CorporationContractsInput{CharacterID: pilot, CorporationID: corp})
	checkOut(t, out, err, contract.CorporationContractsOutput{CharacterID: pilot, CorporationID: corp, Page: 1, TotalPages: 2, Contracts: []contract.Contract{fullContract()}})
	checkAsked(t, client.got, asked{corporation: corp})
}

func TestCharacterBids_MapsFields(t *testing.T) {
	client := &fakeCharacterESI{bids: []esiapi.CharactersCharacterIdContractsContractIdBidsGetInner{
		{BidId: 1, BidderId: 42, Amount: 1000000, DateBid: issued},
		{BidId: 2, BidderId: 43, Amount: 2000000, DateBid: accepted},
	}}

	out, err := privateService(t, client, nil).CharacterBids(context.Background(), contract.CharacterBidsInput{CharacterID: pilot, ContractID: contractID})
	checkOut(t, out, err, contract.CharacterBidsOutput{CharacterID: pilot, ContractID: contractID, Bids: []contract.Bid{
		{BidID: 1, BidderID: new(int64(42)), Amount: 1000000, DateBid: issued},
		{BidID: 2, BidderID: new(int64(43)), Amount: 2000000, DateBid: accepted},
	}})
	checkAsked(t, client.got, asked{contract: contractID})
}

func TestCorporationBids_MapsFieldsAndDefaultsPageTo1(t *testing.T) {
	client := &fakeCharacterESI{totalPages: 1, bids: []esiapi.CharactersCharacterIdContractsContractIdBidsGetInner{
		{BidId: 5, BidderId: 42, Amount: 1000000, DateBid: issued},
	}}

	out, err := privateService(t, client, nil).CorporationBids(context.Background(), contract.CorporationBidsInput{CharacterID: pilot, CorporationID: corp, ContractID: contractID})
	checkOut(t, out, err, contract.CorporationBidsOutput{CharacterID: pilot, CorporationID: corp, ContractID: contractID, Page: 1, TotalPages: 1, Bids: []contract.Bid{
		{BidID: 5, BidderID: new(int64(42)), Amount: 1000000, DateBid: issued},
	}})
	checkAsked(t, client.got, asked{corporation: corp, contract: contractID})
}

// ownedItems is what ESI returns for a character's or corporation's contract
// items; wantOwnedItems is what they map to with no type names.
func ownedItems() []esiapi.CharactersCharacterIdContractsContractIdItemsGetInner {
	return []esiapi.CharactersCharacterIdContractsContractIdItemsGetInner{
		{RecordId: 1, TypeId: 587, Quantity: 2, IsIncluded: true, IsSingleton: true, RawQuantity: new(int64(-1))},
		{RecordId: 2, TypeId: 34, Quantity: 100},
	}
}

func wantOwnedItems() []contract.Item {
	return []contract.Item{
		{RecordID: 1, TypeID: 587, Quantity: 2, IsIncluded: true, IsSingleton: true, RawQuantity: new(int64(-1))},
		{RecordID: 2, TypeID: 34, Quantity: 100},
	}
}

func TestCharacterItems_MapsFields(t *testing.T) {
	client := &fakeCharacterESI{items: ownedItems()}

	out, err := privateService(t, client, nil).CharacterItems(context.Background(), contract.CharacterItemsInput{CharacterID: pilot, ContractID: contractID})
	checkOut(t, out, err, contract.CharacterItemsOutput{CharacterID: pilot, ContractID: contractID, Items: wantOwnedItems()})
	checkAsked(t, client.got, asked{contract: contractID})
}

// A type the SDE lacks keeps its item, unnamed.
func TestCharacterItems_ResolvesTypeName(t *testing.T) {
	client := &fakeCharacterESI{items: ownedItems()}
	want := wantOwnedItems()
	want[0].TypeName = "Rifter"

	out, err := privateService(t, client, fakeTypes{587: "Rifter"}).CharacterItems(context.Background(), contract.CharacterItemsInput{CharacterID: pilot, ContractID: contractID})
	checkOut(t, out, err, contract.CharacterItemsOutput{CharacterID: pilot, ContractID: contractID, Items: want})
}

func TestCorporationItems_MapsFields(t *testing.T) {
	client := &fakeCharacterESI{items: ownedItems()}

	out, err := privateService(t, client, nil).CorporationItems(context.Background(), contract.CorporationItemsInput{CharacterID: pilot, CorporationID: corp, ContractID: contractID})
	checkOut(t, out, err, contract.CorporationItemsOutput{CharacterID: pilot, CorporationID: corp, ContractID: contractID, Items: wantOwnedItems()})
	checkAsked(t, client.got, asked{corporation: corp, contract: contractID})
}

func TestCorporationItems_ResolvesTypeName(t *testing.T) {
	client := &fakeCharacterESI{items: ownedItems()}
	want := wantOwnedItems()
	want[0].TypeName = "Rifter"

	out, err := privateService(t, client, fakeTypes{587: "Rifter"}).CorporationItems(context.Background(), contract.CorporationItemsInput{CharacterID: pilot, CorporationID: corp, ContractID: contractID})
	checkOut(t, out, err, contract.CorporationItemsOutput{CharacterID: pilot, CorporationID: corp, ContractID: contractID, Items: want})
}

// privateCall runs one lookup as a logged-in character, returning only its
// error. label is the text its errors start with.
type privateCall struct {
	name, label string
	call        func(s *contract.Service, characterID int32) error
}

func privateCalls() []privateCall {
	ctx := context.Background()
	return []privateCall{
		{"list_character_contracts", "list character contracts", func(s *contract.Service, id int32) error {
			_, err := s.CharacterContracts(ctx, contract.CharacterContractsInput{CharacterID: id})
			return err
		}},
		{"list_character_contract_bids", "list character contract bids", func(s *contract.Service, id int32) error {
			_, err := s.CharacterBids(ctx, contract.CharacterBidsInput{CharacterID: id, ContractID: contractID})
			return err
		}},
		{"list_character_contract_items", "list character contract items", func(s *contract.Service, id int32) error {
			_, err := s.CharacterItems(ctx, contract.CharacterItemsInput{CharacterID: id, ContractID: contractID})
			return err
		}},
		{"list_corporation_contracts", "list corporation contracts", func(s *contract.Service, id int32) error {
			_, err := s.CorporationContracts(ctx, contract.CorporationContractsInput{CharacterID: id, CorporationID: corp})
			return err
		}},
		{"list_corporation_contract_bids", "list corporation contract bids", func(s *contract.Service, id int32) error {
			_, err := s.CorporationBids(ctx, contract.CorporationBidsInput{CharacterID: id, CorporationID: corp, ContractID: contractID})
			return err
		}},
		{"list_corporation_contract_items", "list corporation contract items", func(s *contract.Service, id int32) error {
			_, err := s.CorporationItems(ctx, contract.CorporationItemsInput{CharacterID: id, CorporationID: corp, ContractID: contractID})
			return err
		}},
	}
}

func TestPrivateLookups_UnknownCharacterOpensNoClient(t *testing.T) {
	for _, tc := range privateCalls() {
		t.Run(tc.name, func(t *testing.T) {
			s := contract.New(neverOpen(t), neverPublic(t), onePilot, fakeTypes{})
			checkErr(t, tc.call(s, 999), character.ErrNotFound, tc.label+" for character 999: character not found")
		})
	}
}

func TestPrivateLookups_LoadErrorOpensNoClient(t *testing.T) {
	for _, tc := range privateCalls() {
		t.Run(tc.name, func(t *testing.T) {
			s := contract.New(neverOpen(t), neverPublic(t), fakeLoader{err: errBoom}, fakeTypes{})
			checkErr(t, tc.call(s, pilot), errBoom, "load config: boom")
		})
	}
}

func TestPrivateLookups_PropagateOpenAndESIErrors(t *testing.T) {
	for _, tc := range privateCalls() {
		t.Run(tc.name+"/open", func(t *testing.T) {
			open := func(context.Context, int32) (*fakeCharacterESI, error) { return nil, errBoom }
			s := contract.New(open, neverPublic(t), onePilot, fakeTypes{})
			checkErr(t, tc.call(s, pilot), errBoom, tc.label+": boom")
		})
		t.Run(tc.name+"/esi", func(t *testing.T) {
			checkErr(t, tc.call(privateService(t, &fakeCharacterESI{err: errBoom}, nil), pilot), errBoom, tc.label+": boom")
		})
	}
}

// --- public lookups ---

// publicContracts is what ESI returns for a region: one contract with every
// field set, and one without the optional ones. wantPublicContracts is what
// they map to.
func publicContracts() []esiapi.ContractsPublicRegionIdGetInner {
	return []esiapi.ContractsPublicRegionIdGetInner{
		{
			ContractId: 10, IssuerId: 4, IssuerCorporationId: 5, Type: "auction", ForCorporation: new(true),
			DateIssued: issued, DateExpired: expired,
			DaysToComplete: new(int64(6)), EndLocationId: new(int64(7)), StartLocationId: new(int64(8)),
			Buyout: new(9.5), Collateral: new(10.5), Price: new(11.5), Reward: new(12.5), Volume: new(13.5),
			Title: new("Cheap"),
		},
		{ContractId: 11, Type: "item_exchange"},
	}
}

func wantPublicContracts() []contract.Contract {
	return []contract.Contract{
		{
			ContractID: 10, IssuerID: 4, IssuerCorporationID: 5, Type: "auction", ForCorporation: true,
			DateIssued: issued, DateExpired: expired,
			DaysToComplete: new(int64(6)), EndLocationID: new(int64(7)), StartLocationID: new(int64(8)),
			Buyout: new(9.5), Collateral: new(10.5), Price: new(11.5), Reward: new(12.5), Volume: new(13.5),
			Title: new("Cheap"),
		},
		{ContractID: 11, Type: "item_exchange"},
	}
}

func TestPublicContracts_MapsFieldsAndDefaultsPageTo1(t *testing.T) {
	client := &fakePublicESI{contracts: publicContracts(), totalPages: 5}

	out, err := publicService(t, client, nil).PublicContracts(context.Background(), contract.PublicContractsInput{RegionID: theForge})
	checkOut(t, out, err, contract.PublicContractsOutput{RegionID: theForge, Page: 1, TotalPages: 5, Contracts: wantPublicContracts()})
	checkAsked(t, client.got, asked{region: theForge})
}

func TestPublicBids_MapsFieldsAndDefaultsPageTo1(t *testing.T) {
	client := &fakePublicESI{totalPages: 1, bids: []esiapi.ContractsPublicBidsContractIdGetInner{{BidId: 7, Amount: 1000000, DateBid: issued}}}

	out, err := publicService(t, client, nil).PublicBids(context.Background(), contract.PublicBidsInput{ContractID: contractID})
	checkOut(t, out, err, contract.PublicBidsOutput{ContractID: contractID, Page: 1, TotalPages: 1, Bids: []contract.Bid{
		{BidID: 7, Amount: 1000000, DateBid: issued},
	}})
	checkAsked(t, client.got, asked{contract: contractID})
}

// publicItems is what ESI returns for a public contract's items;
// wantPublicItems is what they map to with no type names.
func publicItems() []esiapi.ContractsPublicItemsContractIdGetInner {
	return []esiapi.ContractsPublicItemsContractIdGetInner{
		{
			RecordId: 1, TypeId: 34, Quantity: 1, IsIncluded: true, ItemId: new(int64(1000)), MaterialEfficiency: new(int64(10)),
			Runs: new(int64(5)), TimeEfficiency: new(int64(20)), IsBlueprintCopy: new(true),
		},
		{RecordId: 2, TypeId: 35, Quantity: 3},
	}
}

func wantPublicItems() []contract.Item {
	return []contract.Item{
		{
			RecordID: 1, TypeID: 34, Quantity: 1, IsIncluded: true, ItemID: new(int64(1000)), MaterialEfficiency: new(int64(10)),
			Runs: new(int64(5)), TimeEfficiency: new(int64(20)), IsBlueprintCopy: new(true),
		},
		{RecordID: 2, TypeID: 35, Quantity: 3},
	}
}

func TestPublicItems_MapsFieldsAndDefaultsPageTo1(t *testing.T) {
	client := &fakePublicESI{items: publicItems(), totalPages: 2}

	out, err := publicService(t, client, nil).PublicItems(context.Background(), contract.PublicItemsInput{ContractID: contractID})
	checkOut(t, out, err, contract.PublicItemsOutput{ContractID: contractID, Page: 1, TotalPages: 2, Items: wantPublicItems()})
	checkAsked(t, client.got, asked{contract: contractID})
}

func TestPublicItems_ResolvesTypeName(t *testing.T) {
	client := &fakePublicESI{items: publicItems(), totalPages: 1}
	want := wantPublicItems()
	want[0].TypeName = "Tritanium"

	out, err := publicService(t, client, fakeTypes{34: "Tritanium"}).PublicItems(context.Background(), contract.PublicItemsInput{ContractID: contractID})
	checkOut(t, out, err, contract.PublicItemsOutput{ContractID: contractID, Page: 1, TotalPages: 1, Items: want})
}

func TestPublicLookups_PropagateESIErrors(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name, want string
		call       func(s *contract.Service) error
	}{
		{"list_public_contracts", "list public contracts: boom", func(s *contract.Service) error {
			_, err := s.PublicContracts(ctx, contract.PublicContractsInput{RegionID: theForge})
			return err
		}},
		{"list_public_contract_bids", "list public contract bids: boom", func(s *contract.Service) error {
			_, err := s.PublicBids(ctx, contract.PublicBidsInput{ContractID: contractID})
			return err
		}},
		{"list_public_contract_items", "list public contract items: boom", func(s *contract.Service) error {
			_, err := s.PublicItems(ctx, contract.PublicItemsInput{ContractID: contractID})
			return err
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkErr(t, tc.call(publicService(t, &fakePublicESI{err: errBoom}, nil)), errBoom, tc.want)
		})
	}
}

// --- the functions other packages read contracts with ---

func TestListPublic(t *testing.T) {
	client := &fakePublicESI{contracts: publicContracts(), totalPages: 5}
	got, totalPages, err := contract.ListPublic(context.Background(), client, theForge, 4)
	checkOut(t, got, err, wantPublicContracts())
	if totalPages != 5 {
		t.Errorf("totalPages = %d, want 5", totalPages)
	}
	checkAsked(t, client.got, asked{region: theForge, page: 4})

	_, _, err = contract.ListPublic(context.Background(), &fakePublicESI{err: errBoom}, theForge, 1)
	checkErr(t, err, errBoom, "boom")
}

func TestPublicItemsFunc(t *testing.T) {
	client := &fakePublicESI{items: publicItems(), totalPages: 2}
	got, totalPages, err := contract.PublicItems(context.Background(), client, contractID, 2)
	checkOut(t, got, err, wantPublicItems())
	if totalPages != 2 {
		t.Errorf("totalPages = %d, want 2", totalPages)
	}
	checkAsked(t, client.got, asked{contract: contractID, page: 2})

	_, _, err = contract.PublicItems(context.Background(), &fakePublicESI{err: errBoom}, contractID, 1)
	checkErr(t, err, errBoom, "boom")
}

// The page asked for reaches ESI as given and is echoed back.
func TestPagedLookups_PassPage(t *testing.T) {
	ctx := context.Background()
	character, public := &fakeCharacterESI{}, &fakePublicESI{}
	private, open := privateService(t, character, nil), publicService(t, public, nil)
	for _, tc := range []struct {
		name string
		got  *asked
		call func(page int32) (int32, error)
	}{
		{"list_character_contracts", &character.got, func(page int32) (int32, error) {
			out, err := private.CharacterContracts(ctx, contract.CharacterContractsInput{CharacterID: pilot, Page: page})
			return out.Page, err
		}},
		{"list_corporation_contracts", &character.got, func(page int32) (int32, error) {
			out, err := private.CorporationContracts(ctx, contract.CorporationContractsInput{CharacterID: pilot, CorporationID: corp, Page: page})
			return out.Page, err
		}},
		{"list_corporation_contract_bids", &character.got, func(page int32) (int32, error) {
			out, err := private.CorporationBids(ctx, contract.CorporationBidsInput{CharacterID: pilot, CorporationID: corp, ContractID: contractID, Page: page})
			return out.Page, err
		}},
		{"list_public_contracts", &public.got, func(page int32) (int32, error) {
			out, err := open.PublicContracts(ctx, contract.PublicContractsInput{RegionID: theForge, Page: page})
			return out.Page, err
		}},
		{"list_public_contract_bids", &public.got, func(page int32) (int32, error) {
			out, err := open.PublicBids(ctx, contract.PublicBidsInput{ContractID: contractID, Page: page})
			return out.Page, err
		}},
		{"list_public_contract_items", &public.got, func(page int32) (int32, error) {
			out, err := open.PublicItems(ctx, contract.PublicItemsInput{ContractID: contractID, Page: page})
			return out.Page, err
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			*tc.got = asked{}
			page, err := tc.call(3)
			if err != nil {
				t.Fatalf("returned error: %v", err)
			}
			if tc.got.page != 3 || page != 3 {
				t.Errorf("ESI got page %d and output has page %d, want 3 and 3", tc.got.page, page)
			}
		})
	}
}

func TestOperations_NamesAndKinds(t *testing.T) {
	want := []string{
		"list_character_contracts", "list_character_contract_bids", "list_character_contract_items",
		"list_corporation_contracts", "list_corporation_contract_bids", "list_corporation_contract_items",
		"list_public_contracts", "list_public_contract_bids", "list_public_contract_items",
	}
	var got []string
	for _, op := range publicService(t, &fakePublicESI{}, nil).Operations() {
		got = append(got, op.Name)
		if op.Kind != operation.Read {
			t.Errorf("%s: Kind = %v, want operation.Read", op.Name, op.Kind)
		}
	}
	if !slices.Equal(got, want) {
		t.Errorf("operation names = %v, want %v", got, want)
	}
}
