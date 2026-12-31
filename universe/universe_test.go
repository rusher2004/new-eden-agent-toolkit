package universe_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"reflect"
	"strings"
	"testing"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"

	"github.com/rusher2004/new-eden-agent-toolkit/operation"
	"github.com/rusher2004/new-eden-agent-toolkit/sde"
	"github.com/rusher2004/new-eden-agent-toolkit/universe"
)

var errBoom = errors.New("boom")

// fakeSDE is the SDE the read-through tools consult. Every read fails with
// readErr when it is set; every write-back fails with putErr.
type fakeSDE struct {
	ancestries []sde.Ancestry
	bloodlines []sde.Bloodline
	races      []sde.Race
	factions   []sde.Faction

	category   sde.Category
	categoryOK bool
	group      sde.Group
	groupOK    bool
	typ        sde.Type
	typeOK     bool
	graphic    sde.Graphic
	graphicOK  bool

	region        sde.Region
	regionOK      bool
	constellation sde.Constellation
	constellOK    bool
	system        sde.System
	systemOK      bool
	belt          sde.AsteroidBelt
	beltOK        bool
	moon          sde.Moon
	moonOK        bool
	planet        sde.Planet
	planetOK      bool
	stargate      sde.Stargate
	stargateOK    bool
	star          sde.Star
	starOK        bool
	station       sde.Station
	stationOK     bool

	categoryIDs, groupIDs, typeIDs, graphicIDs []int64
	regionIDs, constellationIDs, systemIDs     []int64

	readErr error
	putErr  error
	// puts lists each write-back as "<kind> <id>"; written holds the records.
	puts    []string
	written []any
}

func (f *fakeSDE) Ancestries(context.Context, string) ([]sde.Ancestry, error) {
	return f.ancestries, f.readErr
}
func (f *fakeSDE) Bloodlines(context.Context, string) ([]sde.Bloodline, error) {
	return f.bloodlines, f.readErr
}
func (f *fakeSDE) Races(context.Context, string) ([]sde.Race, error) { return f.races, f.readErr }
func (f *fakeSDE) Factions(context.Context, string) ([]sde.Faction, error) {
	return f.factions, f.readErr
}
func (f *fakeSDE) Category(context.Context, string, int64) (sde.Category, bool, error) {
	return f.category, f.categoryOK, f.readErr
}
func (f *fakeSDE) PutCategory(c sde.Category) error {
	f.puts = append(f.puts, fmt.Sprintf("category %d", c.ID))
	f.written = append(f.written, c)
	return f.putErr
}
func (f *fakeSDE) CategoryIDs(context.Context, string) ([]int64, error) {
	return f.categoryIDs, f.readErr
}
func (f *fakeSDE) Group(context.Context, string, int64) (sde.Group, bool, error) {
	return f.group, f.groupOK, f.readErr
}
func (f *fakeSDE) PutGroup(g sde.Group) error {
	f.puts = append(f.puts, fmt.Sprintf("group %d", g.ID))
	f.written = append(f.written, g)
	return f.putErr
}
func (f *fakeSDE) GroupIDs(context.Context, string) ([]int64, error) { return f.groupIDs, f.readErr }
func (f *fakeSDE) Type(context.Context, string, int64) (sde.Type, bool, error) {
	return f.typ, f.typeOK, f.readErr
}
func (f *fakeSDE) PutType(t sde.Type) error {
	f.puts = append(f.puts, fmt.Sprintf("type %d", t.ID))
	f.written = append(f.written, t)
	return f.putErr
}
func (f *fakeSDE) TypeIDs(context.Context, string) ([]int64, error) { return f.typeIDs, f.readErr }
func (f *fakeSDE) Graphic(context.Context, string, int64) (sde.Graphic, bool, error) {
	return f.graphic, f.graphicOK, f.readErr
}
func (f *fakeSDE) PutGraphic(g sde.Graphic) error {
	f.puts = append(f.puts, fmt.Sprintf("graphic %d", g.ID))
	f.written = append(f.written, g)
	return f.putErr
}
func (f *fakeSDE) GraphicIDs(context.Context, string) ([]int64, error) {
	return f.graphicIDs, f.readErr
}

func (f *fakeSDE) Region(context.Context, string, int64) (sde.Region, bool, error) {
	return f.region, f.regionOK, f.readErr
}
func (f *fakeSDE) PutRegion(r sde.Region) error {
	f.puts = append(f.puts, fmt.Sprintf("region %d", r.ID))
	f.written = append(f.written, r)
	return f.putErr
}
func (f *fakeSDE) RegionIDs(context.Context, string) ([]int64, error) { return f.regionIDs, f.readErr }
func (f *fakeSDE) Constellation(context.Context, string, int64) (sde.Constellation, bool, error) {
	return f.constellation, f.constellOK, f.readErr
}
func (f *fakeSDE) PutConstellation(c sde.Constellation) error {
	f.puts = append(f.puts, fmt.Sprintf("constellation %d", c.ID))
	f.written = append(f.written, c)
	return f.putErr
}
func (f *fakeSDE) ConstellationIDs(context.Context, string) ([]int64, error) {
	return f.constellationIDs, f.readErr
}
func (f *fakeSDE) System(context.Context, string, int64) (sde.System, bool, error) {
	return f.system, f.systemOK, f.readErr
}
func (f *fakeSDE) PutSystem(v sde.System) error {
	f.puts = append(f.puts, fmt.Sprintf("system %d", v.ID))
	f.written = append(f.written, v)
	return f.putErr
}
func (f *fakeSDE) SystemIDs(context.Context, string) ([]int64, error) { return f.systemIDs, f.readErr }
func (f *fakeSDE) AsteroidBelt(context.Context, string, int64) (sde.AsteroidBelt, bool, error) {
	return f.belt, f.beltOK, f.readErr
}
func (f *fakeSDE) PutAsteroidBelt(b sde.AsteroidBelt) error {
	f.puts = append(f.puts, fmt.Sprintf("belt %d", b.ID))
	f.written = append(f.written, b)
	return f.putErr
}
func (f *fakeSDE) Moon(context.Context, string, int64) (sde.Moon, bool, error) {
	return f.moon, f.moonOK, f.readErr
}
func (f *fakeSDE) PutMoon(m sde.Moon) error {
	f.puts = append(f.puts, fmt.Sprintf("moon %d", m.ID))
	f.written = append(f.written, m)
	return f.putErr
}
func (f *fakeSDE) Planet(context.Context, string, int64) (sde.Planet, bool, error) {
	return f.planet, f.planetOK, f.readErr
}
func (f *fakeSDE) PutPlanet(p sde.Planet) error {
	f.puts = append(f.puts, fmt.Sprintf("planet %d", p.ID))
	f.written = append(f.written, p)
	return f.putErr
}
func (f *fakeSDE) Stargate(context.Context, string, int64) (sde.Stargate, bool, error) {
	return f.stargate, f.stargateOK, f.readErr
}
func (f *fakeSDE) PutStargate(g sde.Stargate) error {
	f.puts = append(f.puts, fmt.Sprintf("stargate %d", g.ID))
	f.written = append(f.written, g)
	return f.putErr
}
func (f *fakeSDE) Star(context.Context, string, int64) (sde.Star, bool, error) {
	return f.star, f.starOK, f.readErr
}
func (f *fakeSDE) PutStar(st sde.Star) error {
	f.puts = append(f.puts, fmt.Sprintf("star %d", st.ID))
	f.written = append(f.written, st)
	return f.putErr
}
func (f *fakeSDE) Station(context.Context, string, int64) (sde.Station, bool, error) {
	return f.station, f.stationOK, f.readErr
}
func (f *fakeSDE) PutStation(st sde.Station) error {
	f.puts = append(f.puts, fmt.Sprintf("station %d", st.ID))
	f.written = append(f.written, st)
	return f.putErr
}

// fakeESI is the public ESI client. It counts its calls and fails each of
// them with err when it is set.
type fakeESI struct {
	ancestries     []esiapi.UniverseAncestriesGetInner
	bloodlines     []esiapi.UniverseBloodlinesGetInner
	races          []esiapi.UniverseRacesGetInner
	factions       []esiapi.UniverseFactionsGetInner
	categories     []int64
	categoryDetail *esiapi.UniverseCategoriesCategoryIdGet
	groups         []int64
	groupPages     int32
	groupDetail    *esiapi.UniverseGroupsGroupIdGet
	types          []int64
	typePages      int32
	typeDetail     *esiapi.UniverseTypesTypeIdGet
	graphics       []int64
	graphicDetail  *esiapi.UniverseGraphicsGraphicIdGet
	regions        []int64
	regionDetail   *esiapi.UniverseRegionsRegionIdGet
	constellations []int64
	constellDetail *esiapi.UniverseConstellationsConstellationIdGet
	systems        []int64
	systemDetail   *esiapi.UniverseSystemsSystemIdGet
	beltDetail     *esiapi.UniverseAsteroidBeltsAsteroidBeltIdGet
	moonDetail     *esiapi.UniverseMoonsMoonIdGet
	planetDetail   *esiapi.UniversePlanetsPlanetIdGet
	stargateDetail *esiapi.UniverseStargatesStargateIdGet
	starDetail     *esiapi.UniverseStarsStarIdGet
	stationDetail  *esiapi.UniverseStationsStationIdGet
	jumps          []esiapi.UniverseSystemJumpsGetInner
	kills          []esiapi.UniverseSystemKillsGetInner
	idsByName      *esiapi.UniverseIdsPost
	namesByID      []esiapi.UniverseNamesPostInner

	err error

	calls    int
	gotPage  int32
	gotNames []string
	gotIDs   []int64
}

func (f *fakeESI) UniverseAncestries(context.Context) ([]esiapi.UniverseAncestriesGetInner, error) {
	f.calls++
	return f.ancestries, f.err
}
func (f *fakeESI) UniverseBloodlines(context.Context) ([]esiapi.UniverseBloodlinesGetInner, error) {
	f.calls++
	return f.bloodlines, f.err
}
func (f *fakeESI) UniverseRaces(context.Context) ([]esiapi.UniverseRacesGetInner, error) {
	f.calls++
	return f.races, f.err
}
func (f *fakeESI) UniverseFactions(context.Context) ([]esiapi.UniverseFactionsGetInner, error) {
	f.calls++
	return f.factions, f.err
}
func (f *fakeESI) UniverseCategories(context.Context) ([]int64, error) {
	f.calls++
	return f.categories, f.err
}
func (f *fakeESI) UniverseCategoryDetail(context.Context, int64) (*esiapi.UniverseCategoriesCategoryIdGet, error) {
	f.calls++
	return f.categoryDetail, f.err
}
func (f *fakeESI) UniverseGroups(_ context.Context, page int32) ([]int64, int32, error) {
	f.calls++
	f.gotPage = page
	return f.groups, f.groupPages, f.err
}
func (f *fakeESI) UniverseGroupDetail(context.Context, int64) (*esiapi.UniverseGroupsGroupIdGet, error) {
	f.calls++
	return f.groupDetail, f.err
}
func (f *fakeESI) UniverseTypes(_ context.Context, page int32) ([]int64, int32, error) {
	f.calls++
	f.gotPage = page
	return f.types, f.typePages, f.err
}
func (f *fakeESI) UniverseTypeDetail(context.Context, int64) (*esiapi.UniverseTypesTypeIdGet, error) {
	f.calls++
	return f.typeDetail, f.err
}
func (f *fakeESI) UniverseGraphics(context.Context) ([]int64, error) {
	f.calls++
	return f.graphics, f.err
}
func (f *fakeESI) UniverseGraphicDetail(context.Context, int64) (*esiapi.UniverseGraphicsGraphicIdGet, error) {
	f.calls++
	return f.graphicDetail, f.err
}
func (f *fakeESI) UniverseRegions(context.Context) ([]int64, error) {
	f.calls++
	return f.regions, f.err
}
func (f *fakeESI) UniverseRegionDetail(context.Context, int64) (*esiapi.UniverseRegionsRegionIdGet, error) {
	f.calls++
	return f.regionDetail, f.err
}
func (f *fakeESI) UniverseConstellations(context.Context) ([]int64, error) {
	f.calls++
	return f.constellations, f.err
}
func (f *fakeESI) UniverseConstellationDetail(context.Context, int64) (*esiapi.UniverseConstellationsConstellationIdGet, error) {
	f.calls++
	return f.constellDetail, f.err
}
func (f *fakeESI) UniverseSystems(context.Context) ([]int64, error) {
	f.calls++
	return f.systems, f.err
}
func (f *fakeESI) UniverseSystemDetail(context.Context, int64) (*esiapi.UniverseSystemsSystemIdGet, error) {
	f.calls++
	return f.systemDetail, f.err
}
func (f *fakeESI) UniverseAsteroidBeltDetail(context.Context, int64) (*esiapi.UniverseAsteroidBeltsAsteroidBeltIdGet, error) {
	f.calls++
	return f.beltDetail, f.err
}
func (f *fakeESI) UniverseMoonDetail(context.Context, int64) (*esiapi.UniverseMoonsMoonIdGet, error) {
	f.calls++
	return f.moonDetail, f.err
}
func (f *fakeESI) UniversePlanetDetail(context.Context, int64) (*esiapi.UniversePlanetsPlanetIdGet, error) {
	f.calls++
	return f.planetDetail, f.err
}
func (f *fakeESI) UniverseStargateDetail(context.Context, int64) (*esiapi.UniverseStargatesStargateIdGet, error) {
	f.calls++
	return f.stargateDetail, f.err
}
func (f *fakeESI) UniverseStarDetail(context.Context, int64) (*esiapi.UniverseStarsStarIdGet, error) {
	f.calls++
	return f.starDetail, f.err
}
func (f *fakeESI) UniverseStationDetail(context.Context, int64) (*esiapi.UniverseStationsStationIdGet, error) {
	f.calls++
	return f.stationDetail, f.err
}
func (f *fakeESI) UniverseSystemJumps(context.Context) ([]esiapi.UniverseSystemJumpsGetInner, error) {
	f.calls++
	return f.jumps, f.err
}
func (f *fakeESI) UniverseSystemKills(context.Context) ([]esiapi.UniverseSystemKillsGetInner, error) {
	f.calls++
	return f.kills, f.err
}
func (f *fakeESI) UniverseIDsByName(_ context.Context, names []string) (*esiapi.UniverseIdsPost, error) {
	f.calls++
	f.gotNames = names
	return f.idsByName, f.err
}
func (f *fakeESI) UniverseNamesByID(_ context.Context, ids []int64) ([]esiapi.UniverseNamesPostInner, error) {
	f.calls++
	f.gotIDs = ids
	return f.namesByID, f.err
}

// run calls the named operation of a service over cache and client the way an
// adapter does: decode the JSON input, run, encode the output.
func run(t *testing.T, cache *fakeSDE, client *fakeESI, tool, input string) (string, error) {
	t.Helper()
	svc := universe.New(cache, func() *fakeESI { return client }, "test-agent")
	for _, op := range svc.Operations() {
		if op.Name != tool {
			continue
		}
		in, err := op.Decode([]byte(input))
		if err != nil {
			t.Fatalf("%s: decoding %s: %v", tool, input, err)
		}
		out, err := op.Run(context.Background(), in)
		if err != nil {
			return "", err
		}
		raw, err := op.EncodeOutput(out)
		if err != nil {
			t.Fatalf("%s: encoding output: %v", tool, err)
		}
		return string(raw), nil
	}
	t.Fatalf("service has no operation %q", tool)
	return "", nil
}

// captureLog replaces slog's default logger for the test and returns what it
// writes.
func captureLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(old) })
	return &buf
}

// A record tool reads the SDE first: a hit makes no ESI call and writes
// nothing back; a miss calls ESI once and writes the record back; an SDE
// error is returned and never falls back to ESI; a failed write-back logs a
// warning and still returns the record.
func TestRecordTools_ReadThrough(t *testing.T) {
	mass, packaged := 1067000.0, 2500.0
	graphicFile, secClass := "file.gr2", "B"
	regionDesc, stationOwner, stationServices := "Trade.", int64(1000035), []string{"market"}
	for _, tc := range []struct {
		name  string
		tool  string
		input string
		kind  string // the write-back kind and id
		// hit seeds the SDE with the record.
		hit func(*fakeSDE)
		// esi seeds the ESI client with the same record, as ESI words it.
		esi func(*fakeESI)
		// wantHit and wantMiss are in each result.
		wantHit, wantMiss string
		// wantPut is the record written back on a miss.
		wantPut   any
		errPrefix string
		warning   string
	}{
		{
			name: "category", tool: "get_universe_category", input: `{"categoryId":6}`, kind: "category 6",
			hit: func(s *fakeSDE) {
				s.category, s.categoryOK = sde.Category{ID: 6, Name: "Ship", Published: true, GroupIDs: []int64{25}}, true
			},
			esi: func(e *fakeESI) {
				e.categoryDetail = &esiapi.UniverseCategoriesCategoryIdGet{CategoryId: 6, Groups: []int64{25, 26}, Name: "Ship", Published: true}
			},
			wantHit:   `{"categoryId":6,"groupIds":[25],"name":"Ship","published":true}`,
			wantMiss:  `{"categoryId":6,"groupIds":[25,26],"name":"Ship","published":true}`,
			errPrefix: "get universe category: ", warning: "sde: failed to write read-through category into cache",
			wantPut: sde.Category{ID: 6, Name: "Ship", Published: true, GroupIDs: []int64{25, 26}},
		},
		{
			name: "group", tool: "get_universe_group", input: `{"groupId":25}`, kind: "group 25",
			hit: func(s *fakeSDE) {
				s.group, s.groupOK = sde.Group{ID: 25, CategoryID: 6, Name: "Frigate", Published: true, TypeIDs: []int64{587}}, true
			},
			esi: func(e *fakeESI) {
				e.groupDetail = &esiapi.UniverseGroupsGroupIdGet{GroupId: 25, CategoryId: 6, Name: "Frigate", Published: true, Types: []int64{587, 588}}
			},
			wantHit:   `{"categoryId":6,"groupId":25,"name":"Frigate","published":true,"typeIds":[587]}`,
			wantMiss:  `{"categoryId":6,"groupId":25,"name":"Frigate","published":true,"typeIds":[587,588]}`,
			errPrefix: "get universe group: ", warning: "sde: failed to write read-through group into cache",
			wantPut: sde.Group{ID: 25, CategoryID: 6, Name: "Frigate", Published: true, TypeIDs: []int64{587, 588}},
		},
		{
			name: "type", tool: "get_universe_type", input: `{"typeId":587}`, kind: "type 587",
			hit: func(s *fakeSDE) {
				s.typ, s.typeOK = sde.Type{
					ID: 587, GroupID: 25, Name: "Rifter", Description: "Fast.", Published: true, Mass: &mass, PackagedVolume: &packaged,
					DogmaAttributes: []sde.TypeDogmaAttribute{{AttributeID: 182, Value: 3386}},
					DogmaEffects:    []sde.TypeDogmaEffect{{EffectID: 4, IsDefault: true}},
				}, true
			},
			esi: func(e *fakeESI) {
				e.typeDetail = &esiapi.UniverseTypesTypeIdGet{
					TypeId: 587, GroupId: 25, Name: "Rifter", Description: "Fast.", Published: true, Mass: &mass, PackagedVolume: &packaged,
					DogmaAttributes: []esiapi.DogmaDynamicItemsTypeIdItemIdGetDogmaAttributesInner{{AttributeId: 9, Value: 2500}},
					DogmaEffects:    []esiapi.DogmaDynamicItemsTypeIdItemIdGetDogmaEffectsInner{{EffectId: 1, IsDefault: true}},
				}
			},
			// The dogma fields survive both paths.
			wantHit:   `{"description":"Fast.","dogmaAttributes":[{"attributeId":182,"value":3386}],"dogmaEffects":[{"effectId":4,"isDefault":true}],"groupId":25,"mass":1067000,"name":"Rifter","packagedVolume":2500,"published":true,"typeId":587}`,
			wantMiss:  `{"description":"Fast.","dogmaAttributes":[{"attributeId":9,"value":2500}],"dogmaEffects":[{"effectId":1,"isDefault":true}],"groupId":25,"mass":1067000,"name":"Rifter","packagedVolume":2500,"published":true,"typeId":587}`,
			errPrefix: "get universe type: ", warning: "sde: failed to write read-through type into cache",
			wantPut: sde.Type{
				ID: 587, GroupID: 25, Name: "Rifter", Description: "Fast.", Published: true, Mass: &mass, PackagedVolume: &packaged,
				DogmaAttributes: []sde.TypeDogmaAttribute{{AttributeID: 9, Value: 2500}},
				DogmaEffects:    []sde.TypeDogmaEffect{{EffectID: 1, IsDefault: true}},
			},
		},
		{
			name: "graphic", tool: "get_universe_graphic", input: `{"graphicId":1234}`, kind: "graphic 1234",
			hit: func(s *fakeSDE) {
				file := "file.gr2"
				s.graphic, s.graphicOK = sde.Graphic{ID: 1234, GraphicFile: &file}, true
			},
			esi: func(e *fakeESI) {
				file, collision := "file.gr2", "collision.gr2"
				e.graphicDetail = &esiapi.UniverseGraphicsGraphicIdGet{GraphicId: 1234, GraphicFile: &file, CollisionFile: &collision}
			},
			// The collision file comes only fresh off ESI.
			wantHit:   `{"graphicFile":"file.gr2","graphicId":1234}`,
			wantMiss:  `{"collisionFile":"collision.gr2","graphicFile":"file.gr2","graphicId":1234}`,
			errPrefix: "get universe graphic: ", warning: "sde: failed to write read-through graphic into cache",
			wantPut: sde.Graphic{ID: 1234, GraphicFile: &graphicFile},
		},
		{
			name: "region", tool: "get_universe_region", input: `{"regionId":10000002}`, kind: "region 10000002",
			hit: func(s *fakeSDE) {
				s.region, s.regionOK = sde.Region{ID: 10000002, Name: "The Forge", ConstellationIDs: []int64{20000020}}, true
			},
			esi: func(e *fakeESI) {
				desc := "Trade."
				e.regionDetail = &esiapi.UniverseRegionsRegionIdGet{RegionId: 10000002, Name: "The Forge", Description: &desc, Constellations: []int64{20000020}}
			},
			// The description comes only fresh off ESI.
			wantHit:   `{"constellationIds":[20000020],"name":"The Forge","regionId":10000002}`,
			wantMiss:  `{"constellationIds":[20000020],"description":"Trade.","name":"The Forge","regionId":10000002}`,
			errPrefix: "get universe region: ", warning: "sde: failed to write read-through region into cache",
			wantPut: sde.Region{ID: 10000002, Name: "The Forge", Description: &regionDesc, ConstellationIDs: []int64{20000020}},
		},
		{
			name: "constellation", tool: "get_universe_constellation", input: `{"constellationId":20000020}`, kind: "constellation 20000020",
			hit: func(s *fakeSDE) {
				s.constellation, s.constellOK = sde.Constellation{ID: 20000020, RegionID: 10000002, Name: "Kimotoro", Position: sde.Position{X: 1, Y: 2, Z: 3}, SystemIDs: []int64{30000142}}, true
			},
			esi: func(e *fakeESI) {
				e.constellDetail = &esiapi.UniverseConstellationsConstellationIdGet{
					ConstellationId: 20000020, RegionId: 10000002, Name: "Kimotoro",
					Position: esiapi.CharactersCharacterIdAssetsLocationsPostInnerPosition{X: 4, Y: 5, Z: 6}, Systems: []int64{30000142, 30000144},
				}
			},
			wantHit:   `{"constellationId":20000020,"name":"Kimotoro","position":{"x":1,"y":2,"z":3},"regionId":10000002,"systemIds":[30000142]}`,
			wantMiss:  `{"constellationId":20000020,"name":"Kimotoro","position":{"x":4,"y":5,"z":6},"regionId":10000002,"systemIds":[30000142,30000144]}`,
			errPrefix: "get universe constellation: ", warning: "sde: failed to write read-through constellation into cache",
			wantPut: sde.Constellation{ID: 20000020, RegionID: 10000002, Name: "Kimotoro", Position: sde.Position{X: 4, Y: 5, Z: 6}, SystemIDs: []int64{30000142, 30000144}},
		},
		{
			name: "system", tool: "get_universe_system", input: `{"systemId":30000142}`, kind: "system 30000142",
			hit: func(s *fakeSDE) {
				s.system, s.systemOK = sde.System{
					ID: 30000142, ConstellationID: 20000020, Name: "Jita", SecurityStatus: 0.9459,
					Planets: []sde.SystemPlanet{{PlanetID: 40009077, MoonIDs: []int64{40009078}}},
				}, true
			},
			esi: func(e *fakeESI) {
				e.systemDetail = &esiapi.UniverseSystemsSystemIdGet{
					SystemId: 30000142, ConstellationId: 20000020, Name: "Jita", SecurityStatus: 0.9459, SecurityClass: &secClass,
					Stargates: []int64{50001248}, Stations: []int64{60003760},
					Planets: []esiapi.UniverseSystemsSystemIdGetPlanetsInner{{PlanetId: 40009077, Moons: []int64{40009078}, AsteroidBelts: []int64{40009079}}},
				}
			},
			// The planets list, with its moons and belts, survives both paths; the
			// displayed security is derived either way.
			wantHit:   `{"constellationId":20000020,"name":"Jita","planets":[{"moonIds":[40009078],"planetId":40009077}],"position":{"x":0,"y":0,"z":0},"securityColor":"#399AEB","securityDisplay":"0.9","securityStatus":0.9459,"systemId":30000142}`,
			wantMiss:  `{"constellationId":20000020,"name":"Jita","planets":[{"asteroidBeltIds":[40009079],"moonIds":[40009078],"planetId":40009077}],"position":{"x":0,"y":0,"z":0},"securityClass":"B","securityColor":"#399AEB","securityDisplay":"0.9","securityStatus":0.9459,"stargateIds":[50001248],"stationIds":[60003760],"systemId":30000142}`,
			errPrefix: "get universe system: ", warning: "sde: failed to write read-through system into cache",
			wantPut: sde.System{
				ID: 30000142, ConstellationID: 20000020, Name: "Jita", SecurityStatus: 0.9459, SecurityClass: &secClass,
				StargateIDs: []int64{50001248}, StationIDs: []int64{60003760},
				Planets: []sde.SystemPlanet{{PlanetID: 40009077, AsteroidBeltIDs: []int64{40009079}, MoonIDs: []int64{40009078}}},
			},
		},
		{
			name: "asteroid belt", tool: "get_universe_asteroid_belt", input: `{"asteroidBeltId":40009079}`, kind: "belt 40009079",
			hit: func(s *fakeSDE) {
				s.belt, s.beltOK = sde.AsteroidBelt{ID: 40009079, Name: "Belt (SDE)", SystemID: 30000142, Position: sde.Position{X: 1}}, true
			},
			esi: func(e *fakeESI) {
				e.beltDetail = &esiapi.UniverseAsteroidBeltsAsteroidBeltIdGet{Name: "Belt (ESI)", SystemId: 30000142, Position: esiapi.CharactersCharacterIdAssetsLocationsPostInnerPosition{X: 2}}
			},
			wantHit:   `{"name":"Belt (SDE)","position":{"x":1,"y":0,"z":0},"systemId":30000142}`,
			wantMiss:  `{"name":"Belt (ESI)","position":{"x":2,"y":0,"z":0},"systemId":30000142}`,
			errPrefix: "get universe asteroid belt: ", warning: "sde: failed to write read-through asteroid belt into cache",
			wantPut: sde.AsteroidBelt{ID: 40009079, Name: "Belt (ESI)", SystemID: 30000142, Position: sde.Position{X: 2}},
		},
		{
			name: "moon", tool: "get_universe_moon", input: `{"moonId":40009078}`, kind: "moon 40009078",
			hit: func(s *fakeSDE) {
				s.moon, s.moonOK = sde.Moon{ID: 40009078, Name: "Moon (SDE)", SystemID: 30000142, Position: sde.Position{Y: 1}}, true
			},
			esi: func(e *fakeESI) {
				e.moonDetail = &esiapi.UniverseMoonsMoonIdGet{MoonId: 40009078, Name: "Moon (ESI)", SystemId: 30000142, Position: esiapi.CharactersCharacterIdAssetsLocationsPostInnerPosition{Y: 2}}
			},
			wantHit:   `{"moonId":40009078,"name":"Moon (SDE)","position":{"x":0,"y":1,"z":0},"systemId":30000142}`,
			wantMiss:  `{"moonId":40009078,"name":"Moon (ESI)","position":{"x":0,"y":2,"z":0},"systemId":30000142}`,
			errPrefix: "get universe moon: ", warning: "sde: failed to write read-through moon into cache",
			wantPut: sde.Moon{ID: 40009078, Name: "Moon (ESI)", SystemID: 30000142, Position: sde.Position{Y: 2}},
		},
		{
			name: "planet", tool: "get_universe_planet", input: `{"planetId":40009077}`, kind: "planet 40009077",
			hit: func(s *fakeSDE) {
				s.planet, s.planetOK = sde.Planet{ID: 40009077, Name: "Planet (SDE)", TypeID: 2015, SystemID: 30000142}, true
			},
			esi: func(e *fakeESI) {
				e.planetDetail = &esiapi.UniversePlanetsPlanetIdGet{PlanetId: 40009077, Name: "Planet (ESI)", TypeId: 11, SystemId: 30000142}
			},
			wantHit:   `{"name":"Planet (SDE)","planetId":40009077,"position":{"x":0,"y":0,"z":0},"systemId":30000142,"typeId":2015}`,
			wantMiss:  `{"name":"Planet (ESI)","planetId":40009077,"position":{"x":0,"y":0,"z":0},"systemId":30000142,"typeId":11}`,
			errPrefix: "get universe planet: ", warning: "sde: failed to write read-through planet into cache",
			wantPut: sde.Planet{ID: 40009077, Name: "Planet (ESI)", TypeID: 11, SystemID: 30000142},
		},
		{
			name: "stargate", tool: "get_universe_stargate", input: `{"stargateId":50001248}`, kind: "stargate 50001248",
			hit: func(s *fakeSDE) {
				s.stargate, s.stargateOK = sde.Stargate{ID: 50001248, Name: "Gate (SDE)", TypeID: 16, SystemID: 30000142, DestinationStargateID: 50001249, DestinationSystemID: 30000144}, true
			},
			esi: func(e *fakeESI) {
				e.stargateDetail = &esiapi.UniverseStargatesStargateIdGet{
					StargateId: 50001248, Name: "Gate (ESI)", TypeId: 16, SystemId: 30000142,
					Destination: esiapi.UniverseStargatesStargateIdGetDestination{StargateId: 50001250, SystemId: 30000145},
				}
			},
			wantHit:   `{"destinationStargateId":50001249,"destinationSystemId":30000144,"name":"Gate (SDE)","position":{"x":0,"y":0,"z":0},"stargateId":50001248,"systemId":30000142,"typeId":16}`,
			wantMiss:  `{"destinationStargateId":50001250,"destinationSystemId":30000145,"name":"Gate (ESI)","position":{"x":0,"y":0,"z":0},"stargateId":50001248,"systemId":30000142,"typeId":16}`,
			errPrefix: "get universe stargate: ", warning: "sde: failed to write read-through stargate into cache",
			wantPut: sde.Stargate{ID: 50001248, Name: "Gate (ESI)", TypeID: 16, SystemID: 30000142, DestinationStargateID: 50001250, DestinationSystemID: 30000145},
		},
		{
			name: "star", tool: "get_universe_star", input: `{"starId":40009076}`, kind: "star 40009076",
			hit: func(s *fakeSDE) {
				s.star, s.starOK = sde.Star{ID: 40009076, Name: "Star (SDE)", SpectralClass: "K2 V", SolarSystemID: 30000142}, true
			},
			esi: func(e *fakeESI) {
				e.starDetail = &esiapi.UniverseStarsStarIdGet{Name: "Star (ESI)", SpectralClass: "G5 V", SolarSystemId: 30000142, Age: 5, Luminosity: 1.5, Radius: 7, Temperature: 3000, TypeId: 45041}
			},
			wantHit:   `{"age":0,"luminosity":0,"name":"Star (SDE)","radius":0,"solarSystemId":30000142,"spectralClass":"K2 V","starId":40009076,"temperature":0,"typeId":0}`,
			wantMiss:  `{"age":5,"luminosity":1.5,"name":"Star (ESI)","radius":7,"solarSystemId":30000142,"spectralClass":"G5 V","starId":40009076,"temperature":3000,"typeId":45041}`,
			errPrefix: "get universe star: ", warning: "sde: failed to write read-through star into cache",
			wantPut: sde.Star{ID: 40009076, Age: 5, Luminosity: 1.5, Name: "Star (ESI)", Radius: 7, SolarSystemID: 30000142, SpectralClass: "G5 V", Temperature: 3000, TypeID: 45041},
		},
		{
			name: "station", tool: "get_universe_station", input: `{"stationId":60003760}`, kind: "station 60003760",
			hit: func(s *fakeSDE) {
				s.station, s.stationOK = sde.Station{ID: 60003760, Name: "Station (SDE)", SystemID: 30000142, TypeID: 52678}, true
			},
			esi: func(e *fakeESI) {
				owner := int64(1000035)
				e.stationDetail = &esiapi.UniverseStationsStationIdGet{
					StationId: 60003760, Name: "Station (ESI)", SystemId: 30000142, TypeId: 52678, Owner: &owner,
					MaxDockableShipVolume: 1e9, Services: []string{"market"},
				}
			},
			// The services come only fresh off ESI.
			wantHit:   `{"maxDockableShipVolume":0,"name":"Station (SDE)","officeRentalCost":0,"position":{"x":0,"y":0,"z":0},"reprocessingEfficiency":0,"reprocessingStationsTake":0,"stationId":60003760,"systemId":30000142,"typeId":52678}`,
			wantMiss:  `{"maxDockableShipVolume":1000000000,"name":"Station (ESI)","officeRentalCost":0,"owner":1000035,"position":{"x":0,"y":0,"z":0},"reprocessingEfficiency":0,"reprocessingStationsTake":0,"services":["market"],"stationId":60003760,"systemId":30000142,"typeId":52678}`,
			errPrefix: "get universe station: ", warning: "sde: failed to write read-through station into cache",
			wantPut: sde.Station{
				ID: 60003760, Name: "Station (ESI)", SystemID: 30000142, TypeID: 52678, Owner: &stationOwner,
				MaxDockableShipVolume: 1e9, Services: &stationServices,
			},
		},
	} {
		t.Run(tc.name+" hit makes no ESI call", func(t *testing.T) {
			cache, client := &fakeSDE{}, &fakeESI{}
			tc.hit(cache)
			got, err := run(t, cache, client, tc.tool, tc.input)
			if err != nil {
				t.Fatalf("returned error: %v", err)
			}
			if !strings.Contains(got, tc.wantHit) {
				t.Errorf("result = %s, want it to contain %s", got, tc.wantHit)
			}
			if client.calls != 0 || len(cache.puts) != 0 {
				t.Errorf("ESI calls = %d, write-backs = %v, want none of either", client.calls, cache.puts)
			}
		})
		t.Run(tc.name+" miss calls ESI once and writes back", func(t *testing.T) {
			cache, client := &fakeSDE{}, &fakeESI{}
			tc.esi(client)
			got, err := run(t, cache, client, tc.tool, tc.input)
			if err != nil {
				t.Fatalf("returned error: %v", err)
			}
			if !strings.Contains(got, tc.wantMiss) {
				t.Errorf("result = %s, want it to contain %s", got, tc.wantMiss)
			}
			if client.calls != 1 {
				t.Errorf("ESI calls = %d, want 1", client.calls)
			}
			if len(cache.puts) != 1 || cache.puts[0] != tc.kind {
				t.Errorf("write-backs = %v, want [%s]", cache.puts, tc.kind)
			}
			if len(cache.written) != 1 {
				t.Fatalf("records written back = %d, want 1", len(cache.written))
			}
			if !reflect.DeepEqual(cache.written[0], tc.wantPut) {
				t.Errorf("record written back = %+v, want %+v", cache.written[0], tc.wantPut)
			}
		})
		t.Run(tc.name+" SDE error never calls ESI", func(t *testing.T) {
			cache, client := &fakeSDE{readErr: errBoom}, &fakeESI{}
			tc.esi(client)
			_, err := run(t, cache, client, tc.tool, tc.input)
			if !errors.Is(err, errBoom) {
				t.Fatalf("err = %v, want wrapping %v", err, errBoom)
			}
			if want := tc.errPrefix + "read sde cache: boom"; err.Error() != want {
				t.Errorf("err = %q, want %q", err, want)
			}
			if client.calls != 0 || len(cache.puts) != 0 {
				t.Errorf("ESI calls = %d, write-backs = %v, want none of either", client.calls, cache.puts)
			}
		})
		t.Run(tc.name+" ESI error is returned and writes nothing", func(t *testing.T) {
			cache, client := &fakeSDE{}, &fakeESI{err: errBoom}
			_, err := run(t, cache, client, tc.tool, tc.input)
			if want := tc.errPrefix + "boom"; err == nil || err.Error() != want || !errors.Is(err, errBoom) {
				t.Errorf("err = %v, want %q wrapping %v", err, want, errBoom)
			}
			if len(cache.puts) != 0 {
				t.Errorf("write-backs = %v, want none after an ESI failure", cache.puts)
			}
		})
		t.Run(tc.name+" failed write-back logs a warning and returns the record", func(t *testing.T) {
			logs := captureLog(t)
			cache, client := &fakeSDE{putErr: errBoom}, &fakeESI{}
			tc.esi(client)
			got, err := run(t, cache, client, tc.tool, tc.input)
			if err != nil {
				t.Fatalf("returned error: %v", err)
			}
			if !strings.Contains(got, tc.wantMiss) {
				t.Errorf("result = %s, want it to contain %s", got, tc.wantMiss)
			}
			if !strings.Contains(logs.String(), tc.warning) || !strings.Contains(logs.String(), "level=WARN") {
				t.Errorf("log = %q, want a warning %q", logs, tc.warning)
			}
		})
	}
}

// A whole-record list answers from the SDE; an empty SDE means ESI, with no
// write-back (there is no Put for these); an SDE error never calls ESI.
func TestWholeRecordLists_ReadThrough(t *testing.T) {
	iconID, corp := int64(100), int64(1000035)
	for _, tc := range []struct {
		name  string
		tool  string
		hit   func(*fakeSDE)
		esi   func(*fakeESI)
		wantH string
		wantM string
		prefx string
	}{
		{
			name: "ancestries", tool: "list_universe_ancestries", prefx: "list universe ancestries: ",
			hit: func(s *fakeSDE) {
				s.ancestries = []sde.Ancestry{{ID: 1, BloodlineID: 5, Name: "Liberal Holders", Description: "d", IconID: &iconID}}
			},
			esi: func(e *fakeESI) {
				e.ancestries = []esiapi.UniverseAncestriesGetInner{{Id: 11, BloodlineId: 1, Name: "Tribal", Description: "d"}}
			},
			wantH: `"ancestries":[{"bloodlineId":5,"description":"d","iconId":100,"id":1,"name":"Liberal Holders"}]`,
			wantM: `"ancestries":[{"bloodlineId":1,"description":"d","id":11,"name":"Tribal"}]`,
		},
		{
			name: "bloodlines", tool: "list_universe_bloodlines", prefx: "list universe bloodlines: ",
			// A cached bloodline with no ship type reads as ship type 0.
			hit: func(s *fakeSDE) { s.bloodlines = []sde.Bloodline{{ID: 1, Name: "Deteis", RaceID: 1}} },
			esi: func(e *fakeESI) {
				e.bloodlines = []esiapi.UniverseBloodlinesGetInner{{BloodlineId: 2, Name: "Civire", RaceId: 1, ShipTypeId: 601}}
			},
			wantH: `"id":1,"intelligence":0,"memory":0,"name":"Deteis","perception":0,"raceId":1,"shipTypeId":0`,
			wantM: `"id":2,"intelligence":0,"memory":0,"name":"Civire","perception":0,"raceId":1,"shipTypeId":601`,
		},
		{
			name: "races", tool: "list_universe_races", prefx: "list universe races: ",
			hit: func(s *fakeSDE) { s.races = []sde.Race{{ID: 1, Name: "Caldari", Description: "d"}} },
			esi: func(e *fakeESI) {
				e.races = []esiapi.UniverseRacesGetInner{{RaceId: 1, AllianceId: 500001, Name: "Caldari", Description: "d"}}
			},
			wantH: `"races":[{"description":"d","name":"Caldari","raceId":1}]`,
			wantM: `"races":[{"allianceId":500001,"description":"d","name":"Caldari","raceId":1}]`,
		},
		{
			name: "factions", tool: "list_universe_factions", prefx: "list universe factions: ",
			// A cached faction never carries isUnique; ESI's always does.
			hit: func(s *fakeSDE) {
				s.factions = []sde.Faction{{ID: 500001, Name: "Caldari State", CorporationID: &corp, StationCount: 120}}
			},
			esi: func(e *fakeESI) {
				e.factions = []esiapi.UniverseFactionsGetInner{{FactionId: 500001, Name: "Caldari State", CorporationId: &corp, IsUnique: true, StationCount: 100}}
			},
			wantH: `"factions":[{"corporationId":1000035,"description":"","factionId":500001,"name":"Caldari State","sizeFactor":0,"stationCount":120,"stationSystemCount":0}]`,
			wantM: `"factions":[{"corporationId":1000035,"description":"","factionId":500001,"isUnique":true,"name":"Caldari State","sizeFactor":0,"stationCount":100,"stationSystemCount":0}]`,
		},
	} {
		t.Run(tc.name+" from the SDE", func(t *testing.T) {
			cache, client := &fakeSDE{}, &fakeESI{}
			tc.hit(cache)
			got, err := run(t, cache, client, tc.tool, `{}`)
			if err != nil {
				t.Fatalf("returned error: %v", err)
			}
			if !strings.Contains(got, tc.wantH) {
				t.Errorf("result = %s, want it to contain %s", got, tc.wantH)
			}
			if client.calls != 0 {
				t.Errorf("ESI calls = %d, want 0 on an SDE hit", client.calls)
			}
		})
		t.Run(tc.name+" empty SDE means ESI", func(t *testing.T) {
			cache, client := &fakeSDE{}, &fakeESI{}
			tc.esi(client)
			got, err := run(t, cache, client, tc.tool, `{}`)
			if err != nil {
				t.Fatalf("returned error: %v", err)
			}
			if !strings.Contains(got, tc.wantM) {
				t.Errorf("result = %s, want it to contain %s", got, tc.wantM)
			}
			if client.calls != 1 || len(cache.puts) != 0 {
				t.Errorf("ESI calls = %d, write-backs = %v, want one call and no write-back", client.calls, cache.puts)
			}
		})
		t.Run(tc.name+" SDE error never calls ESI", func(t *testing.T) {
			cache, client := &fakeSDE{readErr: errBoom}, &fakeESI{}
			tc.esi(client)
			_, err := run(t, cache, client, tc.tool, `{}`)
			if want := tc.prefx + "read sde cache: boom"; err == nil || err.Error() != want || !errors.Is(err, errBoom) {
				t.Errorf("err = %v, want %q wrapping %v", err, want, errBoom)
			}
			if client.calls != 0 {
				t.Errorf("ESI calls = %d, want 0 after an SDE error", client.calls)
			}
		})
		t.Run(tc.name+" ESI error is returned", func(t *testing.T) {
			_, err := run(t, &fakeSDE{}, &fakeESI{err: errBoom}, tc.tool, `{}`)
			if want := tc.prefx + "boom"; err == nil || err.Error() != want || !errors.Is(err, errBoom) {
				t.Errorf("err = %v, want %q wrapping %v", err, want, errBoom)
			}
		})
	}
}

func idRange(n int) []int64 {
	ids := make([]int64, n)
	for i := range ids {
		ids[i] = int64(i + 1)
	}
	return ids
}

// An unpaged ID list returns every ID at once, past the 1,000 a page of the
// paged lists, and takes no page or totalPages.
func TestUnpagedIDLists_ReturnEveryID(t *testing.T) {
	for _, tc := range []struct {
		tool  string
		seed  func(*fakeSDE, []int64)
		esi   func(*fakeESI, []int64)
		prefx string
	}{
		{"list_universe_categories", func(s *fakeSDE, ids []int64) { s.categoryIDs = ids }, func(e *fakeESI, ids []int64) { e.categories = ids }, "list universe categories: "},
		{"list_universe_graphics", func(s *fakeSDE, ids []int64) { s.graphicIDs = ids }, func(e *fakeESI, ids []int64) { e.graphics = ids }, "list universe graphics: "},
		{"list_universe_regions", func(s *fakeSDE, ids []int64) { s.regionIDs = ids }, func(e *fakeESI, ids []int64) { e.regions = ids }, "list universe regions: "},
		{"list_universe_constellations", func(s *fakeSDE, ids []int64) { s.constellationIDs = ids }, func(e *fakeESI, ids []int64) { e.constellations = ids }, "list universe constellations: "},
		{"list_universe_systems", func(s *fakeSDE, ids []int64) { s.systemIDs = ids }, func(e *fakeESI, ids []int64) { e.systems = ids }, "list universe systems: "},
	} {
		t.Run(tc.tool+" from the SDE", func(t *testing.T) {
			cache, client := &fakeSDE{}, &fakeESI{}
			tc.seed(cache, idRange(2500))
			got, err := run(t, cache, client, tc.tool, `{}`)
			if err != nil {
				t.Fatalf("returned error: %v", err)
			}
			if !strings.HasPrefix(got, `{"ids":[1,2,3,`) || !strings.HasSuffix(got, `,2499,2500]}`) || strings.Contains(got, "page") {
				t.Errorf("result = %.60s...%s, want all 2500 IDs and no page fields", got, got[len(got)-20:])
			}
			if client.calls != 0 {
				t.Errorf("ESI calls = %d, want 0", client.calls)
			}
		})
		t.Run(tc.tool+" empty SDE means ESI", func(t *testing.T) {
			cache, client := &fakeSDE{}, &fakeESI{}
			tc.esi(client, []int64{6, 7, 8})
			got, err := run(t, cache, client, tc.tool, `{}`)
			if err != nil || got != `{"ids":[6,7,8]}` || client.calls != 1 {
				t.Errorf("result = %s, err = %v, ESI calls = %d, want {\"ids\":[6,7,8]}, one call", got, err, client.calls)
			}
		})
		t.Run(tc.tool+" SDE error never calls ESI", func(t *testing.T) {
			cache, client := &fakeSDE{readErr: errBoom}, &fakeESI{}
			_, err := run(t, cache, client, tc.tool, `{}`)
			if want := tc.prefx + "read sde cache: boom"; err == nil || err.Error() != want {
				t.Errorf("err = %v, want %q", err, want)
			}
			if client.calls != 0 {
				t.Errorf("ESI calls = %d, want 0", client.calls)
			}
		})
	}
}

// A record read from the SDE keeps the optional fields the SDE has, including
// those that come from EVE Ref (a race's alliance, a graphic's SOF DNA) and a
// region's description, which only a written-back ESI record carries.
func TestSDEHits_KeepOptionalFields(t *testing.T) {
	alliance, ship := int64(500001), int64(601)
	short, desc, folder, sof := "Short.", "A dangerous frontier region.", "res:/icons", "ab1_t1:caldaribase:caldari"
	for _, tc := range []struct {
		tool, input string
		sde         *fakeSDE
		want        string
	}{
		{"list_universe_ancestries", `{}`, &fakeSDE{ancestries: []sde.Ancestry{{ID: 1, BloodlineID: 5, Name: "Liberal Holders", Description: "d", ShortDescription: &short}}},
			`{"ancestries":[{"bloodlineId":5,"description":"d","id":1,"name":"Liberal Holders","shortDescription":"Short."}]}`},
		{"list_universe_bloodlines", `{}`, &fakeSDE{bloodlines: []sde.Bloodline{{ID: 1, Name: "Deteis", RaceID: 1, ShipTypeID: &ship}}},
			`{"bloodlines":[{"charisma":0,"corporationId":0,"description":"","id":1,"intelligence":0,"memory":0,"name":"Deteis","perception":0,"raceId":1,"shipTypeId":601,"willpower":0}]}`},
		{"list_universe_races", `{}`, &fakeSDE{races: []sde.Race{{ID: 1, Name: "Caldari", Description: "d", AllianceID: &alliance}}},
			`{"races":[{"allianceId":500001,"description":"d","name":"Caldari","raceId":1}]}`},
		{"list_universe_factions", `{}`, &fakeSDE{factions: []sde.Faction{{ID: 500001, Name: "Caldari State", StationCount: 120, StationSystemCount: 45}}},
			`{"factions":[{"description":"","factionId":500001,"name":"Caldari State","sizeFactor":0,"stationCount":120,"stationSystemCount":45}]}`},
		{"get_universe_graphic", `{"graphicId":38}`, &fakeSDE{graphicOK: true, graphic: sde.Graphic{ID: 38, IconFolder: &folder, SofDNA: &sof}},
			`{"graphicId":38,"iconFolder":"res:/icons","sofDna":"ab1_t1:caldaribase:caldari"}`},
		{"get_universe_region", `{"regionId":10000001}`, &fakeSDE{regionOK: true, region: sde.Region{ID: 10000001, Name: "Derelik", Description: &desc, ConstellationIDs: []int64{20000001}}},
			`{"constellationIds":[20000001],"description":"A dangerous frontier region.","name":"Derelik","regionId":10000001}`},
		{"get_universe_system", `{"systemId":30000001}`, &fakeSDE{systemOK: true, system: sde.System{
			ID: 30000001, ConstellationID: 20000001, Name: "Tanoo", SecurityStatus: 0.85, StargateIDs: []int64{50000056}, StationIDs: []int64{60000001},
			Planets: []sde.SystemPlanet{{PlanetID: 40000002, MoonIDs: []int64{40000004}, AsteroidBeltIDs: []int64{40000003}}},
		}},
			`{"constellationId":20000001,"name":"Tanoo","planets":[{"asteroidBeltIds":[40000003],"moonIds":[40000004],"planetId":40000002}],"position":{"x":0,"y":0,"z":0},"securityColor":"#399AEB","securityDisplay":"0.9","securityStatus":0.85,"stargateIds":[50000056],"stationIds":[60000001],"systemId":30000001}`},
	} {
		t.Run(tc.tool, func(t *testing.T) {
			client := &fakeESI{}
			got, err := run(t, tc.sde, client, tc.tool, tc.input)
			if err != nil || got != tc.want {
				t.Errorf("result = %s, err = %v, want %s", got, err, tc.want)
			}
			if client.calls != 0 {
				t.Errorf("ESI calls = %d, want 0 on an SDE hit", client.calls)
			}
		})
	}
}

// A paged ID list slices the SDE's IDs 1,000 to a page, and on an empty SDE
// passes ESI's page and total through.
func TestPagedIDLists_ReadThrough(t *testing.T) {
	for _, tc := range []struct {
		tool  string
		seed  func(*fakeSDE, []int64)
		esi   func(*fakeESI, []int64, int32)
		prefx string
	}{
		{"list_universe_groups", func(s *fakeSDE, ids []int64) { s.groupIDs = ids },
			func(e *fakeESI, ids []int64, pages int32) { e.groups, e.groupPages = ids, pages }, "list universe groups: "},
		{"list_universe_types", func(s *fakeSDE, ids []int64) { s.typeIDs = ids },
			func(e *fakeESI, ids []int64, pages int32) { e.types, e.typePages = ids, pages }, "list universe types: "},
	} {
		t.Run(tc.tool+" page 2 of 1500", func(t *testing.T) {
			cache, client := &fakeSDE{}, &fakeESI{}
			tc.seed(cache, idRange(1500))
			got, err := run(t, cache, client, tc.tool, `{"page":2}`)
			if err != nil {
				t.Fatalf("returned error: %v", err)
			}
			if !strings.HasPrefix(got, `{"ids":[1001,1002,`) || !strings.HasSuffix(got, `,1499,1500],"page":2,"totalPages":2}`) {
				t.Errorf("result = %.40s...%s, want IDs 1001 to 1500, page 2 of 2", got, got[len(got)-40:])
			}
			if client.calls != 0 {
				t.Errorf("ESI calls = %d, want 0", client.calls)
			}
		})
		t.Run(tc.tool+" page 1 holds 1000", func(t *testing.T) {
			cache := &fakeSDE{}
			tc.seed(cache, idRange(1500))
			got, err := run(t, cache, &fakeESI{}, tc.tool, `{"page":1}`)
			if err != nil || !strings.HasPrefix(got, `{"ids":[1,2,`) || !strings.HasSuffix(got, `,999,1000],"page":1,"totalPages":2}`) {
				t.Errorf("result = %.40s, err = %v, want IDs 1 to 1000 of 2 pages", got, err)
			}
		})
		t.Run(tc.tool+" past the end is empty", func(t *testing.T) {
			cache := &fakeSDE{}
			tc.seed(cache, idRange(1500))
			got, err := run(t, cache, &fakeESI{}, tc.tool, `{"page":3}`)
			if err != nil || got != `{"ids":[],"page":3,"totalPages":2}` {
				t.Errorf("result = %s, err = %v, want an empty page 3 of 2", got, err)
			}
		})
		t.Run(tc.tool+" omitted page is page 1", func(t *testing.T) {
			cache := &fakeSDE{}
			tc.seed(cache, []int64{25, 26})
			got, err := run(t, cache, &fakeESI{}, tc.tool, `{}`)
			if err != nil || got != `{"ids":[25,26],"page":1,"totalPages":1}` {
				t.Errorf("result = %s, err = %v, want page 1 of 1", got, err)
			}
		})
		t.Run(tc.tool+" miss passes ESI's page and total through", func(t *testing.T) {
			cache, client := &fakeSDE{}, &fakeESI{}
			tc.esi(client, []int64{25, 26, 27}, 3)
			got, err := run(t, cache, client, tc.tool, `{"page":2}`)
			if err != nil || got != `{"ids":[25,26,27],"page":2,"totalPages":3}` {
				t.Errorf("result = %s, err = %v, want ESI's three IDs as page 2 of 3", got, err)
			}
			if client.calls != 1 || client.gotPage != 2 {
				t.Errorf("ESI calls = %d, page asked = %d, want one call for page 2", client.calls, client.gotPage)
			}
		})
		t.Run(tc.tool+" SDE error never calls ESI", func(t *testing.T) {
			cache, client := &fakeSDE{readErr: errBoom}, &fakeESI{}
			_, err := run(t, cache, client, tc.tool, `{}`)
			if want := tc.prefx + "read sde cache: boom"; err == nil || err.Error() != want {
				t.Errorf("err = %v, want %q", err, want)
			}
			if client.calls != 0 {
				t.Errorf("ESI calls = %d, want 0", client.calls)
			}
		})
		t.Run(tc.tool+" ESI error is returned", func(t *testing.T) {
			_, err := run(t, &fakeSDE{}, &fakeESI{err: errBoom}, tc.tool, `{}`)
			if want := tc.prefx + "boom"; err == nil || err.Error() != want || !errors.Is(err, errBoom) {
				t.Errorf("err = %v, want %q wrapping %v", err, want, errBoom)
			}
		})
	}
}

// New accepts a nil *sde.Store the way the real server builds it when the
// cache can't open; the lookups then read through to ESI.
func TestNew_WorksWithoutASDE(t *testing.T) {
	var store *sde.Store
	client := &fakeESI{categories: []int64{6}}
	svc := universe.New(store, func() *fakeESI { return client }, "test-agent")
	for _, op := range svc.Operations() {
		if op.Name != "list_universe_categories" {
			continue
		}
		in, err := op.Decode(nil)
		if err != nil {
			t.Fatalf("decoding: %v", err)
		}
		if _, err := op.Run(context.Background(), in); err != nil {
			t.Fatalf("list_universe_categories over a nil store: %v", err)
		}
		if client.calls != 1 {
			t.Errorf("ESI calls = %d, want 1", client.calls)
		}
		return
	}
	t.Fatal("no list_universe_categories operation")
}

// The operations are all reads. (Results are what the adapters send: keys
// in alphabetical order.)
func TestOperations_AreReadsWithTheirToolNames(t *testing.T) {
	want := []string{
		"list_universe_ancestries", "list_universe_bloodlines", "list_universe_races", "list_universe_factions",
		"list_universe_categories", "get_universe_category", "list_universe_groups", "get_universe_group",
		"list_universe_types", "get_universe_type", "list_universe_graphics", "get_universe_graphic",
		"list_universe_system_jumps", "list_universe_system_kills", "resolve_universe_ids", "resolve_universe_names",
		"list_universe_regions", "get_universe_region", "list_universe_constellations", "get_universe_constellation",
		"list_universe_systems", "get_universe_system", "get_universe_asteroid_belt", "get_universe_moon",
		"get_universe_planet", "get_universe_stargate", "get_universe_star", "get_universe_station",
	}
	got := map[string]bool{}
	for _, op := range universe.New(&fakeSDE{}, func() *fakeESI { return &fakeESI{} }, "ua").Operations() {
		got[op.Name] = true
		if op.Kind != operation.Read {
			t.Errorf("%s is not a Read", op.Name)
		}
	}
	for _, name := range want {
		if !got[name] {
			t.Errorf("missing operation %s", name)
		}
	}
	if len(got) != len(want) {
		t.Errorf("service has %d operations, want %d", len(got), len(want))
	}
}
