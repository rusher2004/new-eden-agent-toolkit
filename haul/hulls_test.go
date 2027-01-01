package haul_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/rusher2004/new-eden-agent-toolkit/haul"
	"github.com/rusher2004/new-eden-agent-toolkit/operation"
)

// What the mcp/ handler this operation was moved from returned for the same
// input, keys sorted.
const wantHulls = `{"hulls":[{"alignSeconds":62.521876,"class":"Jump Freighter","covertOpsCloak":false,"docking":{"npcStations":true,"upwell":["Astrahus","Fortizar","Keepstar","Raitaru","Azbel","Sotiyo","Athanor","Tatara"]},"entersHighsec":true,"fuelName":"Hydrogen Isotopes","holdsM3":{"cargo":132000,"fuel_bay":12000},"inertiaModifier":0.055,"jump":{"baseFuelPerLy":8200,"baseRangeLy":5,"cynoTypes":["standard","industrial"],"fatigueMultiplier":0.1,"fuelTypeId":17889},"massKg":820000000,"maxVelocityMPerSecond":96,"name":"Nomad","pilotCanFly":false,"pilotFuelPerLy":2460,"pilotRangeLy":10,"typeId":28846,"warpSpeedAuPerSecond":1.5},{"alignSeconds":13.878193,"class":"Hauler","covertOpsCloak":false,"docking":{"npcStations":true,"upwell":["Astrahus","Fortizar","Keepstar","Raitaru","Azbel","Sotiyo","Athanor","Tatara"]},"entersHighsec":true,"holdsM3":{"cargo":3900},"inertiaModifier":0.94,"interdictionNullification":"module","massKg":10650000,"maxVelocityMPerSecond":127,"name":"Badger","pilotCanFly":false,"typeId":648,"warpSpeedAuPerSecond":3.5}]}`

func TestCompareHulls_PinsFullOutput(t *testing.T) {
	got, err := newEnv(t, &world{}, nil).run(t, "compare_haul_hulls", `{"hulls":["Nomad"," Badger "],"pilotId":101}`)
	if err != nil {
		t.Fatal(err)
	}
	if rounded(t, got) != wantHulls {
		t.Errorf("result = %s\nwant %s", rounded(t, got), wantHulls)
	}
}

// Without a pilot, whether they can fly a hull is left out, not false.
func TestCompareHulls_WithoutAPilot(t *testing.T) {
	e := newEnv(t, &world{}, nil)
	got, err := e.run(t, "compare_haul_hulls", `{"classes":["jump freighter"]}`)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, `"name":"Nomad"`) || strings.Contains(got, `"pilot`) || len(e.world.opened) != 0 {
		t.Errorf("result = %s after opening %v, want the Nomad with no pilot fields and nobody's skills read", got, e.world.opened)
	}
	got, err = e.run(t, "compare_haul_hulls", `{"classes":["jump freighter"],"pilotId":102}`)
	if err != nil || !strings.Contains(got, `"pilotCanFly":false`) {
		t.Errorf("with a pilot who can't fly it = %s, %v, want false said", got, err)
	}
}

func TestCompareHulls_Selection(t *testing.T) {
	names := func(in string) []string {
		var out []string
		for _, h := range result[haul.CompareHaulHullsOutput](t, newEnv(t, &world{}, nil), "compare_haul_hulls", in).Hulls {
			out = append(out, h.Name)
		}
		return out
	}
	// A hull in a named class and named itself is compared once.
	if got := names(`{"classes":["Jump Freighter"],"hulls":["Nomad","Archon","Archon"]}`); !slices.Equal(got, []string{"Ark", "Nomad", "Archon"}) {
		t.Errorf("hulls = %v, want each once", got)
	}
	if got := names(`{}`); len(got) < 5 || !slices.Contains(got, "Archon") || !slices.Contains(got, "Badger") {
		t.Errorf("with nothing named = %v, want every class", got)
	}
}

func TestCompareHulls_Errors(t *testing.T) {
	checkFailures(t, "compare_haul_hulls", []failure{
		{"unknown hull", `{"hulls":["Nomda"]}`, `unknown hull "Nomda"`, true, nil, nil},
		{"not a ship", `{"hulls":["Tritanium"]}`, "Tritanium isn't a ship", true, nil, nil},
		{"pilot not logged in", `{"hulls":["Nomad"],"pilotId":9}`, "character 9: character not found", false, nil, nil},
		{"skills refused", `{"hulls":["Nomad"],"pilotId":101}`, "skills of 101: no scope", false, &world{fail: map[string]bool{"skills": true}}, nil},
	})
	_, err := newEnv(t, &world{}, nil).run(t, "compare_haul_hulls", `{"classes":["Gunboat"]}`)
	if err == nil || !strings.HasPrefix(err.Error(), `unknown ship class "Gunboat"; known: `) || !strings.Contains(err.Error(), "Jump Freighter") || !errors.Is(err, operation.ErrInvalidInput) {
		t.Errorf("unknown class: err = %v, want bad input listing the classes", err)
	}
}
