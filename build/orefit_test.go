package build_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/rusher2004/new-eden-agent-toolkit/config"
	"github.com/rusher2004/new-eden-agent-toolkit/sde"
)

// sellOre puts compressed ore and minerals on sale at Jita.
func sellOre(e *env) {
	e.world.book = map[int64]float64{34: 4, 35: 16, 36: 55, 37: 206, 38: 780, 57453: 1, 57454: 1, 57455: 1, 62555: 2000}
	// The fixture's only ore is Compressed Gneiss IV-Grade. These reuse other
	// types' IDs, so their volumes and names in the SDE exist.
	e.sde.ores = []sde.Ore{
		{TypeID: 57453, Name: "Compressed Moon Ore", GroupName: "Ubiquitous Moon Asteroids", Volume: 0.1, PortionSize: 100, SkillID: 60379, Materials: []sde.TypeQuantity{{TypeID: 35, Quantity: 4000}}},
		{TypeID: 57454, Name: "Compressed Ice", GroupName: "Ice", Volume: 0.1, PortionSize: 1, SkillID: 60379, Materials: []sde.TypeQuantity{{TypeID: 35, Quantity: 4000}}},
		{TypeID: 57455, Name: "Compressed Useless Ore", GroupName: "Veldspar", Volume: 0.1, PortionSize: 100, SkillID: 60379, Materials: []sde.TypeQuantity{{TypeID: 40, Quantity: 4000}}},
	}
}

// --- solve_ore_mix ---

func TestOreMix_CompressedOreAndMinerals(t *testing.T) {
	e := newEnv(t)
	sellOre(e)
	e.world.implants = []int64{27174}
	// Minerals given twice add up, and by type ID or name.
	const need = `{"minerals":[{"name":"Tritanium","quantity":1000},{"name":"Pyerite","quantity":60000},{"typeId":35,"quantity":40000},{"name":"Mexallon","quantity":20000}],"refinerId":90000001,"facility":"Home Tatara"`
	got := e.matches(t, "solve_ore_mix", need+`}`, "oremix")
	if !strings.Contains(got, `with Zainou 'Beancounter' Reprocessing RX-804, after 1.00% reprocessing tax`) {
		t.Errorf("the yield's basis lacks the implant and the tax: %s", got)
	}
	// Ice and ore that gives nothing needed are never priced, and moon ore
	// only when it is asked for.
	for _, id := range []string{"Compressed Moon Ore", "Compressed Ice", "Compressed Useless Ore"} {
		if strings.Contains(got, id) {
			t.Errorf("the mix has %s: %s", id, got)
		}
	}
	if got := e.matches(t, "solve_ore_mix", need+`,"includeMoonOre":true}`, "oremix_moon"); !strings.Contains(got, "Compressed Moon Ore") {
		t.Errorf("the mix lacks the cheap moon ore: %s", got)
	}
	implants := e.world.reads("implants")
	if got := e.matches(t, "solve_ore_mix", need+`,"useImplant":false}`, "oremix_no_implant"); strings.Contains(got, "Beancounter") || e.world.reads("implants") != implants {
		t.Errorf("useImplant false still read the implants or used one: %s", got)
	}
	if got, err := e.run(t, "solve_ore_mix", need+`,"useImplant":true}`); err != nil || !strings.Contains(got, "Beancounter") {
		t.Errorf("useImplant true = %s, %v, want the implant counted", got, err)
	}
}

// Freight is charged on what is hauled, so a dear enough trip changes what is
// bought.
func TestOreMix_FreightPerM3(t *testing.T) {
	e := newEnv(t)
	sellOre(e)
	const need = `{"minerals":[{"name":"Pyerite","quantity":1000}],"refinerId":90000001,"facility":"Jita"`
	e.matches(t, "solve_ore_mix", need+`}`, "oremix_minerals_only")
	e.matches(t, "solve_ore_mix", need+`,"freightPerM3":100000}`, "oremix_freight")
}

// A structure hub is read through the refiner, unless it remembers who reads it.
func TestOreMix_AtAStructureHub(t *testing.T) {
	e := newEnv(t)
	sellOre(e)
	const in = `{"minerals":[{"typeId":34,"quantity":1}],"refinerId":90000001,"facility":"Home Tatara","hub":"Amamake"}`
	e.ok(t, "solve_ore_mix", in, `{"byproducts":null,"freightCost":0,"fromOre":null,"minerals":[{"cost":8,"m3":0.01,"name":"Tritanium","quantity":1,"typeId":34}],"multibuy":"Tritanium\t1","names":null,"ores":null,"refinedM3":0,"surplus":null,"totalCost":8,"totalM3":0.01,"yieldBasis":"yields per ore at Home Tatara by character 90000001, after 1.00% reprocessing tax"}`)
	e.world.fail = map[string]bool{"structure market": true}
	e.fails(t, "solve_ore_mix", in, `read structure 1022167642188's market through character 90000001 (it needs docking access and the market scope group): page 1: no scope`, false)
	e.store.edit(t, func(cfg *config.Config) {
		hub, _ := cfg.HubProfile("Amamake")
		hub.ReadVia = &config.NamedID{ID: int64(rookie)}
		cfg.UpsertHubProfile(hub)
	})
	e.fails(t, "solve_ore_mix", in, `read structure 1022167642188's market through character 90000002 (it needs docking access and the market scope group): page 1: no scope`, false)
	if !slices.Equal(e.world.markets, []int32{pilot, pilot, rookie}) {
		t.Errorf("the market was read by %v, want the refiner twice, then the one remembered", e.world.markets)
	}
}

func TestOreMix_Errors(t *testing.T) {
	e := newEnv(t)
	sellOre(e)
	in := func(mineral, facility, rest string) string {
		return `{"minerals":[{"name":"` + mineral + `","quantity":1000}],"refinerId":90000001,"facility":"` + facility + `"` + rest + `}`
	}
	e.fails(t, "solve_ore_mix", in("Nothing", "Home Tatara", ""), `unknown item "Nothing"`, true)
	e.fails(t, "solve_ore_mix", in("Pyerite", "Nope", ""), `no facility profile named "Nope" (saved: Home Sotiyo, Home Tatara, Jita)`, true)
	e.fails(t, "solve_ore_mix", in("Pyerite", "Home Tatara", `,"hub":"Nope"`), `no hub profile named "Nope"`, true)
	e.fails(t, "solve_ore_mix", in("Zydrine", "Home Tatara", ""), `solve ore mix: the market can't cover type 39 (need 1000, books supply 0)`, false)
	_, err := e.run(t, "solve_ore_mix", `{"minerals":[{"name":"Pyerite","quantity":1}],"refinerId":5,"facility":"Home Tatara"}`)
	if err == nil || err.Error() != "character 5: character not found" {
		t.Errorf("unknown refiner: %v", err)
	}
	for call, want := range map[string]string{
		"skills": "skills of 90000001: no scope", "implants": "implants of 90000001: no scope", "ores": "no scope", "type 35": "no scope",
	} {
		e.world.fail = map[string]bool{call: true}
		e.fails(t, "solve_ore_mix", in("Pyerite", "Home Tatara", ""), want, false)
	}
	e.world.fail = map[string]bool{"orders": true}
	if _, err := e.run(t, "solve_ore_mix", in("Pyerite", "Home Tatara", "")); err == nil || !strings.HasSuffix(err.Error(), "page 1: no scope") || !errors.Is(err, errUnread) {
		t.Errorf("unreadable order book: %v, want wrapping %v", err, errUnread)
	}
}
