package build_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"

	"github.com/rusher2004/new-eden-agent-toolkit/character"
)

// holdings is what a world's character (or its corporation) owns, each list by
// page, and the jobs it has running.
type holdings struct {
	blueprints     map[int32][]esiapi.CharactersCharacterIdBlueprintsGetInner
	corpBlueprints map[int32][]esiapi.CorporationsCorporationIdBlueprintsGetInner
	running        []esiapi.CharactersCharacterIdIndustryJobsGetInner
	corpRunning    map[int32][]esiapi.CorporationsCorporationIdIndustryJobsGetInner
	assets         map[int32][]esiapi.CharactersCharacterIdAssetsGetInner
	corpAssets     map[int32][]esiapi.CorporationsCorporationIdAssetsGetInner
	itemNames      map[int64]string
	named          [][]int64 // the item IDs of each name lookup
}

func (m member) CharacterBlueprints(_ context.Context, page int32) ([]esiapi.CharactersCharacterIdBlueprintsGetInner, int32, error) {
	return m.blueprints[page], int32(len(m.blueprints)), m.call("character blueprints")
}

func (m member) CorporationBlueprints(_ context.Context, corporation int64, page int32) ([]esiapi.CorporationsCorporationIdBlueprintsGetInner, int32, error) {
	if corporation != corp {
		return nil, 0, errors.New("the wrong corporation's blueprints were asked for")
	}
	return m.corpBlueprints[page], int32(len(m.corpBlueprints)), m.call("corporation blueprints")
}

func (m member) Assets(_ context.Context, page int32) ([]esiapi.CharactersCharacterIdAssetsGetInner, int32, error) {
	return m.assets[page], int32(len(m.assets)), m.call("character assets")
}

func (m member) CorporationAssets(_ context.Context, corporation int64, page int32) ([]esiapi.CorporationsCorporationIdAssetsGetInner, int32, error) {
	if corporation != corp {
		return nil, 0, errors.New("the wrong corporation's assets were asked for")
	}
	return m.corpAssets[page], int32(len(m.corpAssets)), m.call("corporation assets")
}

func (w *world) namesOf(ids []int64) []esiapi.CharactersCharacterIdAssetsNamesPostInner {
	w.named = append(w.named, ids)
	var out []esiapi.CharactersCharacterIdAssetsNamesPostInner
	for _, id := range ids {
		if n, ok := w.itemNames[id]; ok {
			out = append(out, esiapi.CharactersCharacterIdAssetsNamesPostInner{ItemId: id, Name: n})
		}
	}
	return out
}

func (m member) AssetNames(_ context.Context, ids []int64) ([]esiapi.CharactersCharacterIdAssetsNamesPostInner, error) {
	return m.namesOf(ids), m.call("character names")
}

func (m member) CorporationAssetNames(_ context.Context, corporation int64, ids []int64) ([]esiapi.CharactersCharacterIdAssetsNamesPostInner, error) {
	if corporation != corp {
		return nil, errors.New("the wrong corporation's items were named")
	}
	return m.namesOf(ids), m.call("corporation names")
}

// canonical is a tool's output as JSON with sorted keys, rounded, without
// planPath, which is checked on its own.
func canonical(t *testing.T, data []byte) string {
	t.Helper()
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var v map[string]any
	if err := dec.Decode(&v); err != nil {
		t.Fatalf("decoding %s: %v", data, err)
	}
	delete(v, "planPath")
	out, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	return roundedLines(t, string(out)) + "\n"
}

func roundedLines(t *testing.T, indented string) string {
	t.Helper()
	return strings.ReplaceAll(rounded(t, strings.ReplaceAll(indented, `": `, `":`)), `":`, `": `)
}

// matches runs a tool that must succeed, compares its whole output with
// testdata/<name>.json and returns it. Those files are what the tools answered
// when they were still in the mcp package, not what this package answers.
func (e *env) matches(t *testing.T, tool, input, name string) string {
	t.Helper()
	got, err := e.run(t, tool, input)
	if err != nil {
		t.Fatalf("%s %s: %v", tool, input, err)
	}
	want, err := os.ReadFile(filepath.Join("testdata", name+".json"))
	if err != nil {
		t.Fatal(err)
	}
	if g, w := canonical(t, []byte(got)), strings.ReplaceAll(string(want), "\r\n", "\n"); g != w {
		t.Errorf("%s %s\n got %s\nwant %s", tool, input, g, w)
	}
	return got
}

const (
	siegeBlueprint    int64 = 21040
	thrasherBlueprint int64 = 16243
)

// ownedByPilot gives the character blueprints on two pages, in and out of
// containers and ships, and stock in a station and a structure.
func ownedByPilot(w *world) {
	bp := func(item, typeID, location int64, flag string, quantity, runs, me, te int64) esiapi.CharactersCharacterIdBlueprintsGetInner {
		return esiapi.CharactersCharacterIdBlueprintsGetInner{ItemId: item, TypeId: typeID, LocationId: location, LocationFlag: flag,
			Quantity: quantity, Runs: runs, MaterialEfficiency: me, TimeEfficiency: te}
	}
	w.blueprints = map[int32][]esiapi.CharactersCharacterIdBlueprintsGetInner{
		1: {
			bp(1, siegeBlueprint, 500, "Unlocked", -2, 10, 10, 20),      // in a named container
			bp(2, siegeBlueprint, 500, "Unlocked", -2, 5, 9, 18),        // and its runs are in a job
			bp(3, siegeBlueprint, jitaStation, "Hangar", -1, -1, 8, 16), // a researched original
			bp(4, thrasherBlueprint, 601, "Cargo", 3, -1, 0, 0),         // a stack of originals, in a ship's container
		},
		2: {
			bp(5, thrasherBlueprint, 999, "Hangar", -2, 7, 2, 4), // somewhere no asset explains
			bp(6, 5, jitaStation, "Hangar", -2, 1, 0, 0),         // of a type the SDE doesn't know
		},
	}
	w.running = []esiapi.CharactersCharacterIdIndustryJobsGetInner{{BlueprintId: 2, Status: "active"}, {BlueprintId: 404, Status: "active"}}
	item := func(id, typeID, location int64, flag string, quantity int64) esiapi.CharactersCharacterIdAssetsGetInner {
		return esiapi.CharactersCharacterIdAssetsGetInner{ItemId: id, TypeId: typeID, LocationId: location, LocationFlag: flag, Quantity: quantity}
	}
	yes := true
	w.assets = map[int32][]esiapi.CharactersCharacterIdAssetsGetInner{
		1: {
			item(500, 3467, jitaStation, "Hangar", 1),
			item(600, 648, keepstar, "Hangar", 1),
			item(601, 3467, 600, "Cargo", 1),
			item(700, 34, jitaStation, "Hangar", 1000),
			item(701, 34, 500, "Unlocked", 500),
			item(702, 34, 601, "Unlocked", 70),
			item(703, 35, jitaStation, "Hangar", 20),
		},
		2: {
			item(704, 2876, jitaStation, "Deliveries", 3),
			{ItemId: 705, TypeId: 36, LocationId: jitaStation, LocationFlag: "Hangar", Quantity: 9, IsBlueprintCopy: &yes},
		},
	}
	w.itemNames = map[int64]string{500: "Blueprints"}
}

// ownedByCorp gives the corporation blueprints and stock in the hangar
// divisions of an office.
func ownedByCorp(w *world) {
	bp := func(item, typeID, location int64, flag string, quantity, runs, me, te int64) esiapi.CorporationsCorporationIdBlueprintsGetInner {
		return esiapi.CorporationsCorporationIdBlueprintsGetInner{ItemId: item, TypeId: typeID, LocationId: location, LocationFlag: flag,
			Quantity: quantity, Runs: runs, MaterialEfficiency: me, TimeEfficiency: te}
	}
	w.corpBlueprints = map[int32][]esiapi.CorporationsCorporationIdBlueprintsGetInner{
		1: {
			bp(11, siegeBlueprint, 800, "CorpSAG6", -2, 10, 10, 20), // in the office itself
			bp(12, siegeBlueprint, 801, "Unlocked", -2, 1, 10, 20),
			bp(13, siegeBlueprint, 801, "Unlocked", -2, 2, 10, 20),
		},
		2: {
			bp(14, siegeBlueprint, 801, "Unlocked", -2, 3, 10, 20),
			bp(15, siegeBlueprint, 801, "Unlocked", -2, 4, 10, 20),
		},
	}
	w.corpRunning = map[int32][]esiapi.CorporationsCorporationIdIndustryJobsGetInner{
		1: {{BlueprintId: 12, Status: "active"}, {BlueprintId: 13, Status: "paused"}},
		2: {{BlueprintId: 14, Status: "ready"}, {BlueprintId: 15, Status: "delivered"}},
	}
	item := func(id, typeID, location int64, flag string, quantity int64) esiapi.CorporationsCorporationIdAssetsGetInner {
		return esiapi.CorporationsCorporationIdAssetsGetInner{ItemId: id, TypeId: typeID, LocationId: location, LocationFlag: flag, Quantity: quantity}
	}
	w.corpAssets = map[int32][]esiapi.CorporationsCorporationIdAssetsGetInner{
		1: {
			item(800, 27, jitaStation, "OfficeFolder", 1),
			item(801, 3467, 800, "CorpSAG3", 1),
			item(802, 34, 800, "CorpSAG3", 100),
			item(803, 34, 801, "Unlocked", 40), // in the container, so in division 3 too
		},
		2: {
			item(804, 34, 800, "CorpSAG1", 7),
			item(805, 35, 800, "CorpSAG1", 8),
			item(806, 34, keepstar, "CorpSAG3", 5),
		},
	}
	w.itemNames = map[int64]string{801: "BPC box", 800: "never asked for"}
}

// --- find_owned_blueprints ---

func TestFindBlueprints_OfACharacter(t *testing.T) {
	e := newEnv(t)
	ownedByPilot(e.world)
	e.matches(t, "find_owned_blueprints", `{"characterId":90000001}`, "blueprints_character")
	// Only what holds a blueprint is named, each once, and not an item that
	// isn't among the assets.
	if len(e.world.named) != 1 || !slices.Equal(e.world.named[0], []int64{500, 601}) {
		t.Errorf("asked for the names of %v, want [[500 601]]", e.world.named)
	}
	if e.world.reads("corporation blueprints") != 0 {
		t.Error("read the corporation's blueprints without a corporation")
	}
	e.matches(t, "find_owned_blueprints", `{"characterId":90000001,"product":"Capital Siege Array"}`, "blueprints_by_product")
	e.matches(t, "find_owned_blueprints", `{"characterId":90000001,"blueprint":"THRASH"}`, "blueprints_by_name")
	e.matches(t, "find_owned_blueprints", `{"characterId":90000001,"product":"Capital Siege Array","blueprint":"thrash"}`, "blueprints_none")
	// Nothing builds Tritanium, which is no mistake.
	e.matches(t, "find_owned_blueprints", `{"characterId":90000001,"product":"Tritanium"}`, "blueprints_none")
}

func TestFindBlueprints_OfACorporation(t *testing.T) {
	e := newEnv(t)
	ownedByCorp(e.world)
	e.matches(t, "find_owned_blueprints", `{"characterId":90000001,"corporationId":98000001}`, "blueprints_corporation")
	if len(e.world.named) != 1 || !slices.Equal(e.world.named[0], []int64{801}) {
		t.Errorf("asked for the names of %v, want only the container's: an office has none", e.world.named)
	}
	for _, name := range []string{"character blueprints", "character jobs", "character assets", "character names"} {
		if e.world.reads(name) != 0 {
			t.Errorf("read the %s for a corporation", name)
		}
	}
	if slices.ContainsFunc(e.world.opened, func(id int32) bool { return id != pilot }) {
		t.Errorf("opened clients for %v, want the acting character only", e.world.opened)
	}
}

// A container's name is a convenience: when none can be read the blueprints
// are listed without.
func TestFindBlueprints_UnreadableNamesAreDropped(t *testing.T) {
	e := newEnv(t)
	ownedByPilot(e.world)
	ownedByCorp(e.world)
	e.world.fail = map[string]bool{"character names": true, "corporation names": true}
	for _, in := range []string{`{"characterId":90000001}`, `{"characterId":90000001,"corporationId":98000001}`} {
		got, err := e.run(t, "find_owned_blueprints", in)
		if err != nil || strings.Contains(got, `"container"`) || !strings.Contains(got, `"copies":`) {
			t.Errorf("%s = %s, %v, want the blueprints without container names", in, got, err)
		}
	}
	// So is the client they would be read through.
	e.world.fail = nil
	e.world.opensLeft = new(1)
	got, err := e.run(t, "find_owned_blueprints", `{"characterId":90000001}`)
	if err != nil || strings.Contains(got, `"container"`) || !strings.Contains(got, `"copies":`) {
		t.Errorf("with no second client = %s, %v, want the blueprints without container names", got, err)
	}
}

// ESI names at most 1000 items a call.
func TestFindBlueprints_NamesAThousandContainersAtATime(t *testing.T) {
	e := newEnv(t)
	var bps []esiapi.CharactersCharacterIdBlueprintsGetInner
	var items []esiapi.CharactersCharacterIdAssetsGetInner
	for i := range int64(1001) {
		bps = append(bps, esiapi.CharactersCharacterIdBlueprintsGetInner{ItemId: 10000 + i, TypeId: siegeBlueprint, Quantity: -2, Runs: 1, LocationId: 20000 + i})
		items = append(items, esiapi.CharactersCharacterIdAssetsGetInner{ItemId: 20000 + i, TypeId: 3467, LocationId: jitaStation})
	}
	e.world.blueprints = map[int32][]esiapi.CharactersCharacterIdBlueprintsGetInner{1: bps}
	e.world.assets = map[int32][]esiapi.CharactersCharacterIdAssetsGetInner{1: items}
	e.world.itemNames = map[int64]string{20000: "First", 21000: "Last"}
	got, err := e.run(t, "find_owned_blueprints", `{"characterId":90000001}`)
	if err != nil {
		t.Fatal(err)
	}
	if len(e.world.named) != 2 || len(e.world.named[0]) != 1000 || !slices.Equal(e.world.named[1], []int64{21000}) {
		t.Errorf("made %d name lookups, want one of 1000 items and one of the last", len(e.world.named))
	}
	if !strings.Contains(got, `"container":"First"`) || !strings.Contains(got, `"container":"Last"`) {
		t.Error("lost a name from one of the lookups")
	}
}

func TestFindBlueprints_Errors(t *testing.T) {
	e := newEnv(t)
	ownedByPilot(e.world)
	ownedByCorp(e.world)
	const mine, ours = `{"characterId":90000001}`, `{"characterId":90000001,"corporationId":98000001}`
	_, err := e.run(t, "find_owned_blueprints", `{"characterId":5}`)
	if err == nil || err.Error() != "character 5: character not found" || !errors.Is(err, character.ErrNotFound) {
		t.Errorf("unknown character: %v, want character.ErrNotFound", err)
	}
	if len(e.world.opened) != 0 {
		t.Errorf("opened clients for %v, want none", e.world.opened)
	}
	e.fails(t, "find_owned_blueprints", `{"characterId":90000001,"product":"Nothing"}`, `unknown item "Nothing"`, true)
	for _, tc := range []struct{ in, call, want string }{
		{mine, "character blueprints", "character blueprints: page 1: no scope"},
		{mine, "character jobs", "character jobs: no scope"},
		{mine, "character assets", "character assets: page 1: no scope"},
		{ours, "corporation blueprints", "corporation blueprints: page 1: no scope"},
		{ours, "corporation jobs", "corporation jobs: page 1: no scope"},
		{ours, "corporation assets", "corporation assets: page 1: no scope"},
		{mine, "type 21040", "no scope"},
		{`{"characterId":90000001,"product":"Capital Siege Array"}`, "blueprints of 21039", "no scope"},
	} {
		e.world.fail = map[string]bool{tc.call: true}
		e.fails(t, "find_owned_blueprints", tc.in, tc.want, false)
	}
	e.world.unopened = true
	e.fails(t, "find_owned_blueprints", mine, "character blueprints: no refresh token", false)
	e.fails(t, "find_owned_blueprints", ours, "corporation blueprints: no refresh token", false)
}

// --- check_material_stock ---

func TestCheckStock_NetsWhatIsAtTheLocation(t *testing.T) {
	e := newEnv(t)
	ownedByPilot(e.world)
	in := func(location int64, rest string) string {
		return fmt.Sprintf(`{"characterId":90000001,"locationId":%d,"materials":[{"name":"Tritanium","quantity":1200},{"typeId":35,"quantity":50},{"name":"Wetware Mainframe","quantity":2},{"name":"Mexallon","quantity":4}]%s}`, location, rest)
	}
	// The container's Tritanium counts, what is in the structure doesn't, and a
	// blueprint copy is never stock.
	e.ok(t, "check_material_stock", in(jitaStation, ""), `{"lines":[{"inStock":1500,"name":"Tritanium","needed":1200,"remaining":0,"stockM3":12,"typeId":34},{"inStock":20,"name":"Pyerite","needed":50,"remaining":30,"stockM3":0.2,"typeId":35},{"inStock":3,"name":"Wetware Mainframe","needed":2,"remaining":0,"stockM3":100,"typeId":2876},{"inStock":0,"name":"Mexallon","needed":4,"remaining":4,"stockM3":0,"typeId":36}]}`)
	// Inside a container inside a ship still counts as the structure's.
	e.ok(t, "check_material_stock", in(keepstar, ""), `{"lines":[{"inStock":70,"name":"Tritanium","needed":1200,"remaining":1130,"stockM3":0.7,"typeId":34},{"inStock":0,"name":"Pyerite","needed":50,"remaining":50,"stockM3":0,"typeId":35},{"inStock":0,"name":"Wetware Mainframe","needed":2,"remaining":2,"stockM3":0,"typeId":2876},{"inStock":0,"name":"Mexallon","needed":4,"remaining":4,"stockM3":0,"typeId":36}]}`)
	e.ok(t, "check_material_stock", in(jitaStation, `,"division":"Deliveries"`), `{"lines":[{"inStock":0,"name":"Tritanium","needed":1200,"remaining":1200,"stockM3":0,"typeId":34},{"inStock":0,"name":"Pyerite","needed":50,"remaining":50,"stockM3":0,"typeId":35},{"inStock":3,"name":"Wetware Mainframe","needed":2,"remaining":0,"stockM3":100,"typeId":2876},{"inStock":0,"name":"Mexallon","needed":4,"remaining":4,"stockM3":0,"typeId":36}]}`)
	// No location is nowhere, not everywhere.
	e.ok(t, "check_material_stock", `{"characterId":90000001,"locationId":0,"materials":[{"name":"Tritanium","quantity":1}]}`, `{"lines":[{"inStock":0,"name":"Tritanium","needed":1,"remaining":1,"stockM3":0,"typeId":34}]}`)
}

func TestCheckStock_ByCorporationDivision(t *testing.T) {
	e := newEnv(t)
	ownedByCorp(e.world)
	in := func(rest string) string {
		return `{"characterId":90000001,"corporationId":98000001,"locationId":60003760,"materials":[{"name":"Tritanium","quantity":1000},{"name":"Pyerite","quantity":1}]` + rest + `}`
	}
	line := func(stock, remaining int64, m3 string, pyerite, left int64, pyeriteM3 string) string {
		return fmt.Sprintf(`{"lines":[{"inStock":%d,"name":"Tritanium","needed":1000,"remaining":%d,"stockM3":%s,"typeId":34},{"inStock":%d,"name":"Pyerite","needed":1,"remaining":%d,"stockM3":%s,"typeId":35}]}`, stock, remaining, m3, pyerite, left, pyeriteM3)
	}
	e.ok(t, "check_material_stock", in(""), line(147, 853, "1.47", 8, 0, "0.01"))
	// The division's flag is on the item or the container it is in, one level
	// below the office.
	e.ok(t, "check_material_stock", in(`,"division":"CorpSAG3"`), line(140, 860, "1.4", 0, 1, "0"))
	e.ok(t, "check_material_stock", in(`,"division":"CorpSAG1"`), line(7, 993, "0.07", 8, 0, "0.01"))
	e.ok(t, "check_material_stock", in(`,"division":"OfficeFolder"`), line(147, 853, "1.47", 8, 0, "0.01"))
}

func TestCheckStock_Errors(t *testing.T) {
	e := newEnv(t)
	in := func(character int32, name string) string {
		return fmt.Sprintf(`{"characterId":%d,"locationId":60003760,"materials":[{"name":%q,"quantity":1}]}`, character, name)
	}
	// The materials are looked up before the character is.
	e.fails(t, "check_material_stock", in(5, "Nothing"), `unknown item "Nothing"`, true)
	e.fails(t, "check_material_stock", in(5, "Tritanium"), `character 5: character not found`, false)
	e.world.fail = map[string]bool{"character assets": true}
	e.fails(t, "check_material_stock", in(pilot, "Tritanium"), `character assets: page 1: no scope`, false)
	e.world.fail = map[string]bool{"type 34": true}
	e.fails(t, "check_material_stock", in(pilot, "Tritanium"), `no scope`, false)
}
