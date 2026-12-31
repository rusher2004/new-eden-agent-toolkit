package planet_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"

	"github.com/rusher2004/new-eden-agent-toolkit/character"
	"github.com/rusher2004/new-eden-agent-toolkit/config"
	"github.com/rusher2004/new-eden-agent-toolkit/operation"
	"github.com/rusher2004/new-eden-agent-toolkit/planet"
)

const pilot = int32(7)

var errBoom = errors.New("boom")

// fakeCharacterESI fakes the ESI calls made as a logged-in character,
// recording the corporation and page it was asked for. Every call fails with
// err when it is set.
type fakeCharacterESI struct {
	planets    []esiapi.CharactersCharacterIdPlanetsGetInner
	detail     *esiapi.CharactersCharacterIdPlanetsPlanetIdGet
	offices    []esiapi.CorporationsCorporationIdCustomsOfficesGetInner
	totalPages int32
	err        error

	gotPlanetID      int64
	gotCorporationID int64
	gotPage          int32
}

func (f *fakeCharacterESI) CharacterPlanets(context.Context) ([]esiapi.CharactersCharacterIdPlanetsGetInner, error) {
	return f.planets, f.err
}

func (f *fakeCharacterESI) CharacterPlanetDetail(_ context.Context, planetID int64) (*esiapi.CharactersCharacterIdPlanetsPlanetIdGet, error) {
	f.gotPlanetID = planetID
	return f.detail, f.err
}

func (f *fakeCharacterESI) CorporationCustomsOffices(_ context.Context, corporationID int64, page int32) ([]esiapi.CorporationsCorporationIdCustomsOfficesGetInner, int32, error) {
	f.gotCorporationID, f.gotPage = corporationID, page
	return f.offices, f.totalPages, f.err
}

// fakePublicESI fakes the public schematic call, recording the schematic it
// was asked for. It fails with err when it is set.
type fakePublicESI struct {
	schematic *esiapi.UniverseSchematicsSchematicIdGet
	err       error

	gotSchematicID int64
}

func (f *fakePublicESI) PlanetarySchematic(_ context.Context, id int64) (*esiapi.UniverseSchematicsSchematicIdGet, error) {
	f.gotSchematicID = id
	return f.schematic, f.err
}

// fakeNames resolves names from fixed maps.
type fakeNames struct {
	types, systems, planets map[int64]string
}

func (f fakeNames) TypeNames(_ context.Context, ids []int64) map[int64]string {
	return pick(f.types, ids)
}

func (f fakeNames) SystemNames(_ context.Context, ids []int64) map[int64]string {
	return pick(f.systems, ids)
}

func (f fakeNames) PlanetNames(_ context.Context, ids []int64) map[int64]string {
	return pick(f.planets, ids)
}

func pick(names map[int64]string, ids []int64) map[int64]string {
	out := map[int64]string{}
	for _, id := range ids {
		if n, ok := names[id]; ok {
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
func privateService(t *testing.T, client *fakeCharacterESI, names fakeNames) *planet.Service {
	t.Helper()
	open := func(_ context.Context, id int32) (*fakeCharacterESI, error) {
		if id != pilot {
			t.Errorf("opened character %d's client, want %d", id, pilot)
		}
		return client, nil
	}
	return planet.New(open, neverPublic(t), onePilot, names, names)
}

// publicService returns a Service whose public client is client, over an
// empty character registry, and which fails the test if a character's client
// is opened.
func publicService(t *testing.T, client *fakePublicESI) *planet.Service {
	t.Helper()
	return planet.New(neverOpen(t), func() *fakePublicESI { return client }, fakeLoader{}, fakeNames{}, fakeNames{})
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

// --- list_character_planets ---

func TestList_MapsFields(t *testing.T) {
	lastUpdate := time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC)
	client := &fakeCharacterESI{planets: []esiapi.CharactersCharacterIdPlanetsGetInner{{
		PlanetId: 40000001, SolarSystemId: 30000001, PlanetType: "plasma",
		OwnerId: 90000001, UpgradeLevel: 3, NumPins: 5, LastUpdate: lastUpdate,
	}}}

	out, err := privateService(t, client, fakeNames{}).List(context.Background(), planet.ListInput{CharacterID: pilot})
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	if out.CharacterID != pilot || len(out.Planets) != 1 {
		t.Fatalf("out = %+v, want CharacterID=%d with one planet", out, pilot)
	}
	p := out.Planets[0]
	if p.PlanetID != 40000001 || p.SolarSystemID != 30000001 || p.PlanetType != "plasma" ||
		p.OwnerID != 90000001 || p.UpgradeLevel != 3 || p.NumPins != 5 || !p.LastUpdate.Equal(lastUpdate) {
		t.Errorf("planet = %+v, want PlanetID=40000001 SolarSystemID=30000001 PlanetType=plasma OwnerID=90000001 UpgradeLevel=3 NumPins=5 LastUpdate=%v", p, lastUpdate)
	}
	if p.SolarSystemName != "" || p.PlanetName != "" {
		t.Errorf("planet = %+v, want no names when none resolve", p)
	}
}

func TestList_ResolvesLocationNames(t *testing.T) {
	client := &fakeCharacterESI{planets: []esiapi.CharactersCharacterIdPlanetsGetInner{{PlanetId: 40009086, SolarSystemId: 30000142}}}
	names := fakeNames{systems: map[int64]string{30000142: "Jita"}, planets: map[int64]string{40009086: "Jita IV"}}

	out, err := privateService(t, client, names).List(context.Background(), planet.ListInput{CharacterID: pilot})
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	if out.Planets[0].SolarSystemName != "Jita" {
		t.Errorf("SolarSystemName = %q, want %q", out.Planets[0].SolarSystemName, "Jita")
	}
	if out.Planets[0].PlanetName != "Jita IV" {
		t.Errorf("PlanetName = %q, want %q", out.Planets[0].PlanetName, "Jita IV")
	}
}

// --- get_character_planet ---
//
// This test exercises every nested level of the colony-layout mapping: top-level Links/Pins/
// Routes, plus a Pin carrying Contents, ExtractorDetails (with a nested Heads entry), and
// FactoryDetails, and a second Pin with none of those optional nested fields set (proving the
// pointer/slice fields are correctly left nil/empty rather than defaulted to zero-value structs).

func TestGet_MapsFields(t *testing.T) {
	expiryTime := time.Date(2026, 7, 2, 0, 0, 0, 0, time.UTC)
	installTime := time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC)
	lastCycleStart := time.Date(2026, 7, 1, 12, 0, 0, 0, time.UTC)
	schematicID := int64(100)
	cycleTime := int64(1800)
	headRadius := 200.5
	productTypeID := int64(2073)
	qtyPerCycle := int64(100)

	detail := &esiapi.CharactersCharacterIdPlanetsPlanetIdGet{
		Links: []esiapi.CharactersCharacterIdPlanetsPlanetIdGetLinksInner{
			{SourcePinId: 1001, DestinationPinId: 1002, LinkLevel: 1},
		},
		Pins: []esiapi.CharactersCharacterIdPlanetsPlanetIdGetPinsInner{
			{
				PinId: 1001, TypeId: 2254, Latitude: 0.1, Longitude: 0.2,
				SchematicId: &schematicID, ExpiryTime: &expiryTime, InstallTime: &installTime,
				LastCycleStart: &lastCycleStart,
				Contents: []esiapi.CharactersCharacterIdPlanetsPlanetIdGetPinsInnerContentsInner{
					{TypeId: 2073, Amount: 500},
				},
				ExtractorDetails: &esiapi.CharactersCharacterIdPlanetsPlanetIdGetPinsInnerExtractorDetails{
					CycleTime: &cycleTime, HeadRadius: &headRadius, ProductTypeId: &productTypeID, QtyPerCycle: &qtyPerCycle,
					Heads: []esiapi.CharactersCharacterIdPlanetsPlanetIdGetPinsInnerExtractorDetailsHeadsInner{
						{HeadId: 0, Latitude: 0.3, Longitude: 0.4},
					},
				},
				FactoryDetails: &esiapi.CharactersCharacterIdPlanetsPlanetIdGetPinsInnerFactoryDetails{SchematicId: 100},
			},
			{PinId: 1002, TypeId: 2255, Latitude: 0.5, Longitude: 0.6},
		},
		Routes: []esiapi.CharactersCharacterIdPlanetsPlanetIdGetRoutesInner{
			{
				RouteId: 5001, SourcePinId: 1001, DestinationPinId: 1002, ContentTypeId: 2073,
				Quantity: 20, Waypoints: []int64{1003, 1004},
			},
		},
	}

	client := &fakeCharacterESI{detail: detail}

	out, err := privateService(t, client, fakeNames{}).Get(context.Background(), planet.GetInput{CharacterID: pilot, PlanetID: 40000001})
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	if client.gotPlanetID != 40000001 {
		t.Errorf("ESI got planet %d, want 40000001", client.gotPlanetID)
	}
	if out.CharacterID != pilot || out.PlanetID != 40000001 {
		t.Fatalf("out = %+v, want CharacterID=7 PlanetID=40000001", out)
	}

	if len(out.Links) != 1 {
		t.Fatalf("Links = %+v, want one entry", out.Links)
	}
	l := out.Links[0]
	if l.SourcePinID != 1001 || l.DestinationPinID != 1002 || l.LinkLevel != 1 {
		t.Errorf("Links[0] = %+v, want SourcePinID=1001 DestinationPinID=1002 LinkLevel=1", l)
	}

	if len(out.Pins) != 2 {
		t.Fatalf("Pins = %+v, want two entries", out.Pins)
	}
	p0 := out.Pins[0]
	if p0.PinID != 1001 || p0.TypeID != 2254 || p0.Latitude != 0.1 || p0.Longitude != 0.2 {
		t.Errorf("Pins[0] = %+v, want PinID=1001 TypeID=2254 Latitude=0.1 Longitude=0.2", p0)
	}
	if p0.SchematicID == nil || *p0.SchematicID != 100 {
		t.Errorf("Pins[0].SchematicID = %v, want *100", p0.SchematicID)
	}
	if p0.ExpiryTime == nil || !p0.ExpiryTime.Equal(expiryTime) {
		t.Errorf("Pins[0].ExpiryTime = %v, want %v", p0.ExpiryTime, expiryTime)
	}
	if p0.InstallTime == nil || !p0.InstallTime.Equal(installTime) {
		t.Errorf("Pins[0].InstallTime = %v, want %v", p0.InstallTime, installTime)
	}
	if p0.LastCycleStart == nil || !p0.LastCycleStart.Equal(lastCycleStart) {
		t.Errorf("Pins[0].LastCycleStart = %v, want %v", p0.LastCycleStart, lastCycleStart)
	}
	if len(p0.Contents) != 1 || p0.Contents[0].TypeID != 2073 || p0.Contents[0].Amount != 500 {
		t.Errorf("Pins[0].Contents = %+v, want one entry {TypeID:2073 Amount:500}", p0.Contents)
	}
	if p0.ExtractorDetails == nil {
		t.Fatal("Pins[0].ExtractorDetails = nil, want non-nil")
	}
	ed := p0.ExtractorDetails
	if ed.CycleTime == nil || *ed.CycleTime != 1800 {
		t.Errorf("ExtractorDetails.CycleTime = %v, want *1800", ed.CycleTime)
	}
	if ed.HeadRadius == nil || *ed.HeadRadius != 200.5 {
		t.Errorf("ExtractorDetails.HeadRadius = %v, want *200.5", ed.HeadRadius)
	}
	if ed.ProductTypeID == nil || *ed.ProductTypeID != 2073 {
		t.Errorf("ExtractorDetails.ProductTypeID = %v, want *2073", ed.ProductTypeID)
	}
	if ed.QtyPerCycle == nil || *ed.QtyPerCycle != 100 {
		t.Errorf("ExtractorDetails.QtyPerCycle = %v, want *100", ed.QtyPerCycle)
	}
	if len(ed.Heads) != 1 || ed.Heads[0].HeadID != 0 || ed.Heads[0].Latitude != 0.3 || ed.Heads[0].Longitude != 0.4 {
		t.Errorf("ExtractorDetails.Heads = %+v, want one entry {HeadID:0 Latitude:0.3 Longitude:0.4}", ed.Heads)
	}
	if p0.FactoryDetails == nil || p0.FactoryDetails.SchematicID != 100 {
		t.Errorf("Pins[0].FactoryDetails = %+v, want non-nil with SchematicID=100", p0.FactoryDetails)
	}
	p1 := out.Pins[1]
	if p1.PinID != 1002 || p1.TypeID != 2255 {
		t.Errorf("Pins[1] = %+v, want PinID=1002 TypeID=2255", p1)
	}
	if p1.ExtractorDetails != nil || p1.FactoryDetails != nil || len(p1.Contents) != 0 || p1.SchematicID != nil {
		t.Errorf("Pins[1] = %+v, want no extractor/factory details, no contents, no schematicId", p1)
	}

	if len(out.Routes) != 1 {
		t.Fatalf("Routes = %+v, want one entry", out.Routes)
	}
	r := out.Routes[0]
	if r.RouteID != 5001 || r.SourcePinID != 1001 || r.DestinationPinID != 1002 || r.ContentTypeID != 2073 || r.Quantity != 20 {
		t.Errorf("Routes[0] = %+v, want RouteID=5001 SourcePinID=1001 DestinationPinID=1002 ContentTypeID=2073 Quantity=20", r)
	}
	if len(r.Waypoints) != 2 || r.Waypoints[0] != 1003 || r.Waypoints[1] != 1004 {
		t.Errorf("Routes[0].Waypoints = %+v, want [1003 1004]", r.Waypoints)
	}
}

func TestGet_ResolvesTypeNames(t *testing.T) {
	// All four enrichment sites share one lookup: a pin's flat TypeID, a pin
	// content's nested TypeID, an extractor's *int64 ProductTypeID and a
	// route's flat ContentTypeID.
	productTypeID := int64(587)
	client := &fakeCharacterESI{detail: &esiapi.CharactersCharacterIdPlanetsPlanetIdGet{
		Pins: []esiapi.CharactersCharacterIdPlanetsPlanetIdGetPinsInner{{
			TypeId:           587,
			Contents:         []esiapi.CharactersCharacterIdPlanetsPlanetIdGetPinsInnerContentsInner{{TypeId: 588, Amount: 100}},
			ExtractorDetails: &esiapi.CharactersCharacterIdPlanetsPlanetIdGetPinsInnerExtractorDetails{ProductTypeId: &productTypeID},
		}},
		Routes: []esiapi.CharactersCharacterIdPlanetsPlanetIdGetRoutesInner{{ContentTypeId: 588}},
	}}
	names := fakeNames{types: map[int64]string{587: "Command Center", 588: "Water"}}

	out, err := privateService(t, client, names).Get(context.Background(), planet.GetInput{CharacterID: pilot, PlanetID: 1})
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	if len(out.Pins) != 1 {
		t.Fatalf("Pins = %+v, want one entry", out.Pins)
	}
	if out.Pins[0].TypeName != "Command Center" {
		t.Errorf("Pins[0].TypeName = %q, want %q", out.Pins[0].TypeName, "Command Center")
	}
	if len(out.Pins[0].Contents) != 1 || out.Pins[0].Contents[0].TypeName != "Water" {
		t.Errorf("Pins[0].Contents = %+v, want one entry with TypeName=Water", out.Pins[0].Contents)
	}
	if out.Pins[0].ExtractorDetails == nil || out.Pins[0].ExtractorDetails.ProductTypeName != "Command Center" {
		t.Errorf("Pins[0].ExtractorDetails = %+v, want non-nil with ProductTypeName=Command Center", out.Pins[0].ExtractorDetails)
	}
	if len(out.Routes) != 1 || out.Routes[0].ContentTypeName != "Water" {
		t.Errorf("Routes = %+v, want one entry with ContentTypeName=Water", out.Routes)
	}
}

// A pin with no ExtractorDetails, or ExtractorDetails with no ProductTypeID,
// must not panic or be named.
func TestGet_ResolvesTypeNames_NoExtractorDetails(t *testing.T) {
	client := &fakeCharacterESI{detail: &esiapi.CharactersCharacterIdPlanetsPlanetIdGet{
		Pins: []esiapi.CharactersCharacterIdPlanetsPlanetIdGetPinsInner{
			{TypeId: 587},
			{TypeId: 588, ExtractorDetails: &esiapi.CharactersCharacterIdPlanetsPlanetIdGetPinsInnerExtractorDetails{}},
		},
	}}

	out, err := privateService(t, client, fakeNames{}).Get(context.Background(), planet.GetInput{CharacterID: pilot, PlanetID: 1})
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	if len(out.Pins) != 2 {
		t.Fatalf("Pins = %+v, want two entries", out.Pins)
	}
	if out.Pins[1].ExtractorDetails == nil || out.Pins[1].ExtractorDetails.ProductTypeName != "" {
		t.Errorf("Pins[1].ExtractorDetails = %+v, want non-nil with empty ProductTypeName", out.Pins[1].ExtractorDetails)
	}
}

// --- list_corporation_customs_offices ---

func TestCustomsOffices_MapsFields(t *testing.T) {
	allianceTax := 0.1
	badTax := 0.5
	corpTax := 0.05
	excellentTax := 0.02
	goodTax := 0.03
	neutralTax := 0.08
	terribleTax := 0.75
	standingLevel := "good"
	typeID := int64(2233)

	offices := []esiapi.CorporationsCorporationIdCustomsOfficesGetInner{
		{
			OfficeId: 1234567890, SystemId: 30000001, TypeId: &typeID,
			ReinforceExitStart: 16, ReinforceExitEnd: 18,
			AllowAllianceAccess: true, AllowAccessWithStandings: true,
			StandingLevel: &standingLevel, AllianceTaxRate: &allianceTax, CorporationTaxRate: &corpTax,
			ExcellentStandingTaxRate: &excellentTax, GoodStandingTaxRate: &goodTax, NeutralStandingTaxRate: &neutralTax,
			BadStandingTaxRate: &badTax, TerribleStandingTaxRate: &terribleTax,
		},
	}

	client := &fakeCharacterESI{offices: offices, totalPages: 3}

	out, err := privateService(t, client, fakeNames{}).CustomsOffices(context.Background(), planet.CustomsOfficesInput{CharacterID: pilot, CorporationID: 98000001, Page: 2})
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	if client.gotCorporationID != 98000001 || client.gotPage != 2 {
		t.Errorf("captured corporationID/page = %d/%d, want 98000001/2", client.gotCorporationID, client.gotPage)
	}
	if out.CharacterID != pilot || out.CorporationID != 98000001 || out.Page != 2 || out.TotalPages != 3 {
		t.Fatalf("out = %+v, want CharacterID=7 CorporationID=98000001 Page=2 TotalPages=3", out)
	}
	if len(out.Offices) != 1 {
		t.Fatalf("Offices = %+v, want one entry", out.Offices)
	}
	o := out.Offices[0]
	if o.OfficeID != 1234567890 || o.SystemID != 30000001 {
		t.Errorf("office = %+v, want OfficeID=1234567890 SystemID=30000001", o)
	}
	if o.TypeID == nil || *o.TypeID != 2233 {
		t.Errorf("office.TypeID = %v, want *2233", o.TypeID)
	}
	if o.ReinforceExitStart != 16 || o.ReinforceExitEnd != 18 {
		t.Errorf("office reinforce window = start=%d end=%d, want start=16 end=18", o.ReinforceExitStart, o.ReinforceExitEnd)
	}
	if !o.AllowAllianceAccess || !o.AllowAccessWithStandings {
		t.Errorf("office = %+v, want AllowAllianceAccess and AllowAccessWithStandings both true", o)
	}
	if o.StandingLevel == nil || *o.StandingLevel != "good" {
		t.Errorf("office.StandingLevel = %v, want *\"good\"", o.StandingLevel)
	}
	if o.AllianceTaxRate == nil || *o.AllianceTaxRate != 0.1 {
		t.Errorf("office.AllianceTaxRate = %v, want *0.1", o.AllianceTaxRate)
	}
	if o.CorporationTaxRate == nil || *o.CorporationTaxRate != 0.05 {
		t.Errorf("office.CorporationTaxRate = %v, want *0.05", o.CorporationTaxRate)
	}
	if o.ExcellentStandingTaxRate == nil || *o.ExcellentStandingTaxRate != 0.02 {
		t.Errorf("office.ExcellentStandingTaxRate = %v, want *0.02", o.ExcellentStandingTaxRate)
	}
	if o.GoodStandingTaxRate == nil || *o.GoodStandingTaxRate != 0.03 {
		t.Errorf("office.GoodStandingTaxRate = %v, want *0.03", o.GoodStandingTaxRate)
	}
	if o.NeutralStandingTaxRate == nil || *o.NeutralStandingTaxRate != 0.08 {
		t.Errorf("office.NeutralStandingTaxRate = %v, want *0.08", o.NeutralStandingTaxRate)
	}
	if o.BadStandingTaxRate == nil || *o.BadStandingTaxRate != 0.5 {
		t.Errorf("office.BadStandingTaxRate = %v, want *0.5", o.BadStandingTaxRate)
	}
	if o.TerribleStandingTaxRate == nil || *o.TerribleStandingTaxRate != 0.75 {
		t.Errorf("office.TerribleStandingTaxRate = %v, want *0.75", o.TerribleStandingTaxRate)
	}
}

func TestCustomsOffices_DefaultsPageToOne(t *testing.T) {
	client := &fakeCharacterESI{totalPages: 1}

	out, err := privateService(t, client, fakeNames{}).CustomsOffices(context.Background(), planet.CustomsOfficesInput{CharacterID: pilot, CorporationID: 98000001})
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	if out.Page != 1 {
		t.Errorf("Page = %d, want 1 when input page is omitted", out.Page)
	}
}

func TestCustomsOffices_ResolvesSystemName(t *testing.T) {
	client := &fakeCharacterESI{offices: []esiapi.CorporationsCorporationIdCustomsOfficesGetInner{{OfficeId: 1, SystemId: 30000142}}, totalPages: 1}
	names := fakeNames{systems: map[int64]string{30000142: "Jita"}}

	out, err := privateService(t, client, names).CustomsOffices(context.Background(), planet.CustomsOfficesInput{CharacterID: pilot, CorporationID: 98000001})
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	if out.Offices[0].SystemName != "Jita" {
		t.Errorf("SystemName = %q, want %q", out.Offices[0].SystemName, "Jita")
	}
}

// One office with a TypeID gets a resolved name, one without is left alone.
func TestCustomsOffices_ResolvesTypeName(t *testing.T) {
	typeID := int64(2233)
	client := &fakeCharacterESI{offices: []esiapi.CorporationsCorporationIdCustomsOfficesGetInner{
		{OfficeId: 1, TypeId: &typeID},
		{OfficeId: 2},
	}, totalPages: 1}
	names := fakeNames{types: map[int64]string{2233: "Customs Office"}}

	out, err := privateService(t, client, names).CustomsOffices(context.Background(), planet.CustomsOfficesInput{CharacterID: pilot, CorporationID: 1})
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	if len(out.Offices) != 2 {
		t.Fatalf("Offices = %+v, want two entries", out.Offices)
	}
	if out.Offices[0].TypeName != "Customs Office" {
		t.Errorf("Offices[0].TypeName = %q, want %q", out.Offices[0].TypeName, "Customs Office")
	}
	if out.Offices[1].TypeID != nil || out.Offices[1].TypeName != "" {
		t.Errorf("Offices[1] = %+v, want nil TypeID and empty TypeName", out.Offices[1])
	}
}

// --- get_planetary_schematic (public) ---

func TestSchematic_MapsFieldsWithoutACharacter(t *testing.T) {
	client := &fakePublicESI{schematic: &esiapi.UniverseSchematicsSchematicIdGet{SchematicName: "Water", CycleTime: 1800}}

	out, err := publicService(t, client).Schematic(context.Background(), planet.SchematicInput{SchematicID: 90})
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	if out != (planet.SchematicOutput{SchematicID: 90, SchematicName: "Water", CycleTime: 1800}) {
		t.Errorf("out = %+v, want SchematicID=90 SchematicName=\"Water\" CycleTime=1800", out)
	}
	if client.gotSchematicID != 90 {
		t.Errorf("ESI got schematic %d, want 90", client.gotSchematicID)
	}
}

func TestSchematic_PropagatesESIError(t *testing.T) {
	_, err := publicService(t, &fakePublicESI{err: errBoom}).Schematic(context.Background(), planet.SchematicInput{SchematicID: 90})
	checkErr(t, err, errBoom, "get planetary schematic: boom")
}

// --- private lookups ---

// privateCall runs one lookup as a logged-in character, returning only its
// error. label is the text its errors start with.
type privateCall struct {
	name, label string
	call        func(s *planet.Service, characterID int32) error
}

func privateCalls() []privateCall {
	ctx := context.Background()
	return []privateCall{
		{"list_character_planets", "list character planets", func(s *planet.Service, id int32) error {
			_, err := s.List(ctx, planet.ListInput{CharacterID: id})
			return err
		}},
		{"get_character_planet", "get character planet", func(s *planet.Service, id int32) error {
			_, err := s.Get(ctx, planet.GetInput{CharacterID: id, PlanetID: 1})
			return err
		}},
		{"list_corporation_customs_offices", "list corporation customs offices", func(s *planet.Service, id int32) error {
			_, err := s.CustomsOffices(ctx, planet.CustomsOfficesInput{CharacterID: id, CorporationID: 1})
			return err
		}},
	}
}

func TestPrivateLookups_UnknownCharacterOpensNoClient(t *testing.T) {
	for _, tc := range privateCalls() {
		t.Run(tc.name, func(t *testing.T) {
			s := planet.New(neverOpen(t), neverPublic(t), onePilot, fakeNames{}, fakeNames{})
			checkErr(t, tc.call(s, 999), character.ErrNotFound, tc.label+" for character 999: character not found")
		})
	}
}

func TestPrivateLookups_LoadErrorOpensNoClient(t *testing.T) {
	for _, tc := range privateCalls() {
		t.Run(tc.name, func(t *testing.T) {
			s := planet.New(neverOpen(t), neverPublic(t), fakeLoader{err: errBoom}, fakeNames{}, fakeNames{})
			checkErr(t, tc.call(s, pilot), errBoom, "load config: boom")
		})
	}
}

func TestPrivateLookups_PropagateOpenAndESIErrors(t *testing.T) {
	for _, tc := range privateCalls() {
		t.Run(tc.name+"/open", func(t *testing.T) {
			open := func(context.Context, int32) (*fakeCharacterESI, error) { return nil, errBoom }
			s := planet.New(open, neverPublic(t), onePilot, fakeNames{}, fakeNames{})
			checkErr(t, tc.call(s, pilot), errBoom, tc.label+": boom")
		})
		t.Run(tc.name+"/esi", func(t *testing.T) {
			checkErr(t, tc.call(privateService(t, &fakeCharacterESI{err: errBoom}, fakeNames{}), pilot), errBoom, tc.label+": boom")
		})
	}
}

func TestOperations_NamesAndKinds(t *testing.T) {
	want := []string{"list_character_planets", "get_character_planet", "list_corporation_customs_offices", "get_planetary_schematic"}
	var got []string
	for _, op := range publicService(t, &fakePublicESI{}).Operations() {
		got = append(got, op.Name)
		if op.Kind != operation.Read {
			t.Errorf("%s: Kind = %v, want operation.Read", op.Name, op.Kind)
		}
	}
	if !slices.Equal(got, want) {
		t.Errorf("operation names = %v, want %v", got, want)
	}
}
