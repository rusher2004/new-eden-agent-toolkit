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

	categoryIDs, groupIDs, typeIDs, graphicIDs []int64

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
	graphicFile := "file.gr2"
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
			wantHit:   `"dogmaAttributes":[{"attributeId":182,"value":3386}],"dogmaEffects":[{"effectId":4,"isDefault":true}]`,
			wantMiss:  `"dogmaAttributes":[{"attributeId":9,"value":2500}],"dogmaEffects":[{"effectId":1,"isDefault":true}]`,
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
			if len(cache.written) == 1 && !reflect.DeepEqual(cache.written[0], tc.wantPut) {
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
				e.factions = []esiapi.UniverseFactionsGetInner{{FactionId: 500001, Name: "Caldari State", IsUnique: true, StationCount: 100}}
			},
			wantH: `"factions":[{"corporationId":1000035,"description":"","factionId":500001,"name":"Caldari State","sizeFactor":0,"stationCount":120,"stationSystemCount":0}]`,
			wantM: `"factions":[{"description":"","factionId":500001,"isUnique":true,"name":"Caldari State","sizeFactor":0,"stationCount":100,"stationSystemCount":0}]`,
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
