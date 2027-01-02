package haul_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"

	"github.com/rusher2004/new-eden-agent-toolkit/config"
	"github.com/rusher2004/new-eden-agent-toolkit/esi"
	"github.com/rusher2004/new-eden-agent-toolkit/haul"
	"github.com/rusher2004/new-eden-agent-toolkit/operation"
)

func item(id, typeID, loc int64, kind, flag string, assembled bool) esiapi.CharactersCharacterIdAssetsGetInner {
	return esiapi.CharactersCharacterIdAssetsGetInner{ItemId: id, TypeId: typeID, LocationId: loc, LocationType: kind, LocationFlag: flag, Quantity: 1, IsSingleton: assembled}
}

func corpItem(id, typeID, loc int64, kind, flag string) esiapi.CorporationsCorporationIdAssetsGetInner {
	return esiapi.CorporationsCorporationIdAssetsGetInner{ItemId: id, TypeId: typeID, LocationId: loc, LocationType: kind, LocationFlag: flag, Quantity: 1, IsSingleton: true}
}

// hangars is a world whose first character owns ships in every kind of place
// and whose second owns one Nomad; the corporation keeps a Rorqual and a cyno
// Venture in its office.
func hangars() *world {
	return &world{
		assets: map[int32][]esiapi.CharactersCharacterIdAssetsGetInner{
			jfPilot: {
				item(1, 23757, jitaStation, "station", "Hangar", true),     // Archon
				item(2, 648, 1, "item", "ShipHangar", true),                // Badger in its bay
				item(3, 32880, jitaStation, "station", "Hangar", true),     // cyno Venture
				item(4, 52694, 3, "item", "HiSlot0", true),                 // its generator
				item(5, 32880, jitaStation, "station", "Hangar", true),     // plain Venture
				item(6, 28352, jita, "solar_system", "AutoFit", true),      // Rorqual in space
				item(7, 22430, keepstar, "item", "Hangar", true),           // Sin in a saved structure
				item(8, 648, jitaStation, "station", "Hangar", false),      // packaged Badger
				item(9, 648, 1049000000009, "item", "Hangar", true),        // Badger in an unknown structure
				item(10, 28352, 31000005, "solar_system", "AutoFit", true), // Rorqual in an unknown system
				item(11, 3293, jitaStation, "station", "Hangar", true),     // container
				item(12, 23757, 11, "item", "Unlocked", true),              // Archon in it
			},
			carrierPilot: {item(20, 28846, jitaStation, "station", "Hangar", true)},
		},
		names: map[int32][]esiapi.CharactersCharacterIdAssetsNamesPostInner{jfPilot: {{ItemId: 1, Name: "Big Brick"}}},
		corpAssets: map[int64][]esiapi.CorporationsCorporationIdAssetsGetInner{corpID: {
			corpItem(30, 27, jitaStation, "station", "OfficeFolder"),
			corpItem(31, 28352, 30, "item", "CorpSAG1"), // Rorqual in the office
			corpItem(32, 1319, 31, "item", "LoSlot0"),   // with an expander
			corpItem(33, 32880, 30, "item", "CorpSAG1"), // Venture in the office
			corpItem(34, 52694, 33, "item", "HiSlot0"),  // with a generator
		}},
	}
}

// What the mcp/ handler this operation was moved from returned for the same
// input, keys sorted.
const wantShips = `{"ships":[{"class":"Hauler","inside":"Archon","insideItemId":1,"itemId":2,"location":"Jita IV - Moon 4 - Caldari Navy Assembly Plant","locationId":60003760,"owner":"Freighter Pilot","ownerId":101,"securityColor":"#399AEB","securityDisplay":"0.9","system":"Jita","type":"Badger"},{"class":"Hauler","itemId":9,"location":"structure 1049000000009","locationId":1049000000009,"owner":"Freighter Pilot","ownerId":101,"type":"Badger"},{"class":"Capital Industrial Ship","itemId":6,"location":"Jita (in space)","locationId":30000142,"owner":"Freighter Pilot","ownerId":101,"securityColor":"#399AEB","securityDisplay":"0.9","system":"Jita","type":"Rorqual"},{"class":"Capital Industrial Ship","itemId":10,"location":"solar system 31000005 (in space)","locationId":31000005,"owner":"Freighter Pilot","ownerId":101,"type":"Rorqual"},{"class":"Black Ops","itemId":7,"location":"Jita Keepstar","locationId":1049345291823,"owner":"Freighter Pilot","ownerId":101,"securityColor":"#399AEB","securityDisplay":"0.9","system":"Jita","type":"Sin"},{"class":"Carrier","itemId":1,"location":"Jita IV - Moon 4 - Caldari Navy Assembly Plant","locationId":60003760,"name":"Big Brick","owner":"Freighter Pilot","ownerId":101,"securityColor":"#399AEB","securityDisplay":"0.9","system":"Jita","type":"Archon"},{"class":"Carrier","insideItemId":11,"itemId":12,"location":"Jita IV - Moon 4 - Caldari Navy Assembly Plant","locationId":60003760,"owner":"Freighter Pilot","ownerId":101,"securityColor":"#399AEB","securityDisplay":"0.9","system":"Jita","type":"Archon"},{"class":"cyno ship","cynoGenerator":"Industrial Cynosural Field Generator","itemId":3,"location":"Jita IV - Moon 4 - Caldari Navy Assembly Plant","locationId":60003760,"owner":"Freighter Pilot","ownerId":101,"securityColor":"#399AEB","securityDisplay":"0.9","system":"Jita","type":"Venture"},{"class":"Jump Freighter","itemId":20,"location":"Jita IV - Moon 4 - Caldari Navy Assembly Plant","locationId":60003760,"owner":"Carrier Pilot","ownerId":102,"securityColor":"#399AEB","securityDisplay":"0.9","system":"Jita","type":"Nomad"},{"class":"Capital Industrial Ship","itemId":31,"location":"Jita IV - Moon 4 - Caldari Navy Assembly Plant","locationId":60003760,"modules":["Expanded Cargohold II"],"owner":"corporation 98000001","securityColor":"#399AEB","securityDisplay":"0.9","system":"Jita","type":"Rorqual"},{"class":"cyno ship","cynoGenerator":"Industrial Cynosural Field Generator","itemId":33,"location":"Jita IV - Moon 4 - Caldari Navy Assembly Plant","locationId":60003760,"modules":["Industrial Cynosural Field Generator"],"owner":"corporation 98000001","securityColor":"#399AEB","securityDisplay":"0.9","system":"Jita","type":"Venture"}]}`

func TestListShips_PinsFullOutput(t *testing.T) {
	got, err := newEnv(t, hangars(), nil).run(t, "list_haul_ships", `{"corporationId":98000001,"corporationCharacterId":102}`)
	if err != nil {
		t.Fatal(err)
	}
	if got != wantShips {
		t.Errorf("result = %s\nwant %s", got, wantShips)
	}
}

func TestListShips_Filters(t *testing.T) {
	for _, tc := range []struct {
		name, in string
		want     []int64
	}{
		{"classes, in any case", `{"classes":[" carrier","Cyno ship"]}`, []int64{1, 12, 3}},
		{"one character, named twice", `{"characterIds":[102,102]}`, []int64{20}},
		{"a class nobody has", `{"classes":["Black Ops"],"characterIds":[102]}`, []int64{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out := result[haul.ListHaulShipsOutput](t, newEnv(t, hangars(), nil), "list_haul_ships", tc.in)
			ids := []int64{}
			for _, s := range out.Ships {
				ids = append(ids, s.ItemID)
			}
			if !slices.Equal(ids, tc.want) || len(out.Warnings) != 0 {
				t.Errorf("ships = %v, warnings %q, want %v", ids, out.Warnings, tc.want)
			}
		})
	}
}

// An owner that can't be read in full is a warning, and the others' ships are
// still listed.
func TestListShips_Warnings(t *testing.T) {
	noAssets := hangars()
	delete(noAssets.assets, jfPilot)
	unopened := hangars()
	unopened.unopened = map[int32]bool{jfPilot: true}
	unnamed := hangars()
	unnamed.fail = map[string]bool{"names": true}
	corp := hangars()
	corp.fail = map[string]bool{"corporation assets": true}
	long := hangars()
	long.pages = 51
	for _, tc := range []struct {
		name  string
		in    string
		world *world
		want  []string
	}{
		{"assets refused", `{}`, noAssets, []string{"couldn't read Freighter Pilot's assets: no scope"}},
		{"client won't open", `{}`, unopened, []string{"couldn't read Freighter Pilot's assets: no refresh token"}},
		{"names refused", `{"characterIds":[102]}`, unnamed, []string{"couldn't read the names of Carrier Pilot's ships, so they're left out: no scope"}},
		{"corporation refused", `{"characterIds":[102],"corporationId":98000001,"corporationCharacterId":102}`, corp, []string{"couldn't read corporation 98000001's assets: no scope"}},
		{"too many assets", `{"characterIds":[102]}`, long, []string{"Carrier Pilot has more than 50 pages of assets, so only the first 50 were read: items and totals here may be incomplete"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out := result[haul.ListHaulShipsOutput](t, newEnv(t, tc.world, nil), "list_haul_ships", tc.in)
			if !slices.Equal(out.Warnings, tc.want) || len(out.Ships) == 0 || out.Ships[len(out.Ships)-1].ItemID != 20 {
				t.Errorf("warnings = %q, ships %+v, want %q beside Carrier Pilot's Nomad", out.Warnings, out.Ships, tc.want)
			}
		})
	}
}

func TestListShips_Errors(t *testing.T) {
	const classes = "Hauler"
	checkFailures(t, "list_haul_ships", []failure{
		{"corporation alone", `{"corporationId":98000001}`, "list haul ships: corporationId and corporationCharacterId go together", true, hangars(), nil},
		{"its character alone", `{"corporationCharacterId":101}`, "list haul ships: corporationId and corporationCharacterId go together", true, hangars(), nil},
		{"unknown character", `{"characterIds":[9]}`, "character 9: character not found", false, hangars(), nil},
		{"unknown corporation character", `{"corporationId":98000001,"corporationCharacterId":9}`, "list haul ships for character 9: character not found", false, hangars(), nil},
		{"nothing readable", `{"characterIds":[101]}`, "list haul ships: no assets could be read: [couldn't read Freighter Pilot's assets: no scope]", false, &world{}, nil},
	})
	_, err := newEnv(t, hangars(), nil).run(t, "list_haul_ships", `{"classes":["Battleship"]}`)
	if err == nil || !strings.HasPrefix(err.Error(), `list haul ships: unknown class "battleship"; use one of `) || !strings.Contains(err.Error(), classes) ||
		!strings.HasSuffix(err.Error(), ` or "cyno ship"`) || !errors.Is(err, operation.ErrInvalidInput) {
		t.Errorf("unknown class: err = %v, want bad input listing the classes", err)
	}
}

// The class is checked before anyone's assets are read.
func TestListShips_UnknownClassReadsNothing(t *testing.T) {
	e := newEnv(t, hangars(), func(c *config.Config) { c.HaulProfiles = nil })
	if _, err := e.run(t, "list_haul_ships", `{"classes":["Battleship"]}`); err == nil || len(e.world.opened) != 0 {
		t.Errorf("err = %v after opening %v, want an error and nobody opened", err, e.world.opened)
	}
}

// Every warning about a scope not granted names the adapter's own command.
func TestListShips_MissingScopeIsWordedForTheAdapter(t *testing.T) {
	ctx := operation.WithNames(context.Background(), cliNames{})
	for name, edit := range map[string]func(*world){
		"assets":             func(w *world) { delete(w.assets, jfPilot) },
		"names":              func(w *world) { w.fail = map[string]bool{"names": true} },
		"corporation assets": func(w *world) { w.fail = map[string]bool{"corporation assets": true} },
	} {
		t.Run(name, func(t *testing.T) {
			w := hangars()
			w.refusal = &esi.MissingScopeError{CharacterID: jfPilot, Scope: "esi-assets.read_assets.v1", Group: "assets"}
			edit(w)
			got, err := newEnv(t, w, nil).runWith(t, ctx, "list_haul_ships", `{"corporationId":98000001,"corporationCharacterId":102}`)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(got, "call neat add_character") || strings.Contains(got, "call add_character") {
				t.Errorf("result = %s, want only the adapter's command named", got)
			}
		})
	}
}

// Interrupted between owners, or while reading ships' names, it fails instead
// of returning what it had.
func TestListShips_CancelledIsAnError(t *testing.T) {
	for name, at := range map[string]int{"between owners": 2, "reading the last names": 4} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			w, opens := hangars(), 0
			w.onOpen = func(int32) {
				if opens++; opens == at {
					cancel()
				}
			}
			if got, err := newEnv(t, w, nil).runWith(t, ctx, "list_haul_ships", `{}`); !errors.Is(err, context.Canceled) {
				t.Errorf("result = %s, err = %v, want context.Canceled", got, err)
			}
		})
	}
}
