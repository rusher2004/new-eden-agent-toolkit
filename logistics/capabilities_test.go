package logistics_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/rusher2004/new-eden-agent-toolkit/esi"
	"github.com/rusher2004/new-eden-agent-toolkit/logistics"
	"github.com/rusher2004/new-eden-agent-toolkit/operation"
)

const capabilitiesTool = "list_character_capabilities"

// trainedPilots fly a Falcon with a standard cyno, and an Archon with Capital
// Jump Portal Generation I.
func trainedPilots(t *testing.T) *world {
	return &world{skills: map[int32]map[int64]int64{
		reconPilot:   reconSkills(t),
		carrierPilot: trainedFor(t, map[int64]int64{83094: 1}, 23757),
	}}
}

// What the mcp/ handler this operation was moved from returned for the same
// input, keys sorted: with every ability, and with only those they have.
const (
	wantCapabilitiesAll = `{"characters":[{"abilities":[{"can":true,"hulls":["Falcon"],"kind":"cyno","module":"Cynosural Field Generator I","variant":"standard"},{"can":false,"kind":"cyno","module":"Industrial Cynosural Field Generator","variant":"industrial"},{"can":false,"hulls":["Falcon"],"kind":"cyno","missingSkills":["Cynosural Field Theory V"],"module":"Covert Cynosural Field Generator I","variant":"covert"},{"can":false,"kind":"bridge","missingSkills":["Jump Portal Generation I"],"module":"Covert Jump Portal Generator I","variant":"covert"},{"can":false,"kind":"bridge","missingSkills":["Jump Portal Generation I"],"module":"Industrial Jump Portal Generator I","variant":"industrial"},{"can":false,"kind":"bridge","missingSkills":["Jump Portal Generation I"],"module":"Jump Portal Generator I","variant":"titan"},{"can":false,"kind":"conduit","missingSkills":["Jump Portal Generation I"],"module":"Covert Jump Portal Generator I","variant":"covert"},{"can":false,"kind":"conduit","missingSkills":["Jump Portal Generation I"],"module":"Industrial Jump Portal Generator I","variant":"industrial"},{"can":false,"kind":"conduit","missingSkills":["Capital Jump Portal Generation I"],"module":"built into the hull","variant":"carrier"}],"account":"Main","characterId":101,"characterName":"Recon Pilot","hulls":[]},{"abilities":[{"can":false,"kind":"cyno","missingSkills":["Cynosural Field Theory I"],"module":"Cynosural Field Generator I","variant":"standard"},{"can":false,"kind":"cyno","missingSkills":["Cynosural Field Theory I"],"module":"Industrial Cynosural Field Generator","variant":"industrial"},{"can":false,"kind":"cyno","missingSkills":["Cynosural Field Theory V"],"module":"Covert Cynosural Field Generator I","variant":"covert"},{"can":false,"kind":"bridge","missingSkills":["Jump Portal Generation I"],"module":"Covert Jump Portal Generator I","variant":"covert"},{"can":false,"kind":"bridge","missingSkills":["Jump Portal Generation I"],"module":"Industrial Jump Portal Generator I","variant":"industrial"},{"can":false,"kind":"bridge","missingSkills":["Jump Portal Generation I"],"module":"Jump Portal Generator I","variant":"titan"},{"can":false,"kind":"conduit","missingSkills":["Jump Portal Generation I"],"module":"Covert Jump Portal Generator I","variant":"covert"},{"can":false,"kind":"conduit","missingSkills":["Jump Portal Generation I"],"module":"Industrial Jump Portal Generator I","variant":"industrial"},{"can":true,"hulls":["Archon"],"kind":"conduit","module":"built into the hull","variant":"carrier"}],"account":"Alt","characterId":102,"characterName":"Carrier Pilot","hulls":[{"class":"Carrier","hulls":["Archon"]}]}]}`
	wantCapabilities    = `{"characters":[{"abilities":[{"can":true,"hulls":["Falcon"],"kind":"cyno","module":"Cynosural Field Generator I","variant":"standard"}],"account":"Main","characterId":101,"characterName":"Recon Pilot","hulls":[]},{"abilities":[{"can":true,"hulls":["Archon"],"kind":"conduit","module":"built into the hull","variant":"carrier"}],"account":"Alt","characterId":102,"characterName":"Carrier Pilot","hulls":[{"class":"Carrier","hulls":["Archon"]}]}]}`
)

func TestCapabilities_PinsFullOutput(t *testing.T) {
	for in, want := range map[string]string{`{"includeMissing":true}`: wantCapabilitiesAll, `{}`: wantCapabilities} {
		got, err := newPlanEnv(t, trainedPilots(t), nil).run(t, context.Background(), capabilitiesTool, in)
		if err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Errorf("%s: result = %s\nwant %s", in, got, want)
		}
	}
}

func TestCapabilities_FromSDERequirements(t *testing.T) {
	e := newPlanEnv(t, trainedPilots(t), nil)
	out := planned[logistics.ListCharacterCapabilitiesOutput](t, e, capabilitiesTool, `{"includeMissing":true}`)
	find := func(cc logistics.CharacterCapabilities, kind, variant string) logistics.AbilityView {
		for _, a := range cc.Abilities {
			if a.Kind == kind && a.Variant == variant {
				return a
			}
		}
		t.Fatalf("%s has no %s %s entry", cc.CharacterName, variant, kind)
		return logistics.AbilityView{}
	}
	if len(out.Characters) != 2 {
		t.Fatalf("characters = %+v, want 2", out.Characters)
	}
	recon, carrier := out.Characters[0], out.Characters[1]
	if a := find(recon, "cyno", "standard"); !a.Can || !slices.Equal(a.Hulls, []string{"Falcon"}) {
		t.Errorf("standard cyno = %+v", a)
	}
	if a := find(recon, "cyno", "covert"); a.Can || !slices.Equal(a.MissingSkills, []string{"Cynosural Field Theory V"}) {
		t.Errorf("covert cyno = %+v, want missing CFT V", a)
	}
	if a := find(recon, "cyno", "industrial"); a.Can {
		t.Errorf("industrial cyno = %+v, want no hull they can fly", a)
	}
	if a := find(carrier, "conduit", "carrier"); !a.Can || !slices.Equal(a.Hulls, []string{"Archon"}) {
		t.Errorf("carrier conduit = %+v", a)
	}
	if a := find(carrier, "cyno", "standard"); a.Can {
		t.Errorf("carrier pilot can light a cyno? %+v", a)
	}
	if len(carrier.Hulls) != 1 || carrier.Hulls[0].Class != "Carrier" || !slices.Equal(carrier.Hulls[0].Hulls, []string{"Archon"}) {
		t.Errorf("carrier hulls = %+v", carrier.Hulls)
	}

	only := planned[logistics.ListCharacterCapabilitiesOutput](t, e, capabilitiesTool, `{"characterIds":[101]}`)
	if len(only.Characters) != 1 || len(only.Characters[0].Abilities) != 1 {
		t.Errorf("without includeMissing = %+v, want only the standard cyno", only.Characters)
	}
}

// A character whose skills can't be read is a warning, and the others are
// still listed.
func TestCapabilities_UnreadableSkillsAreAWarning(t *testing.T) {
	for name, tc := range map[string]struct {
		world *world
		want  string
	}{
		"refused":           {&world{}, "couldn't read Carrier Pilot's skills: skills of 102: missing scope"},
		"client won't open": {&world{unopened: map[int32]bool{carrierPilot: true}}, "couldn't read Carrier Pilot's skills: read skills: no refresh token"},
	} {
		t.Run(name, func(t *testing.T) {
			tc.world.skills = map[int32]map[int64]int64{reconPilot: {}}
			out := planned[logistics.ListCharacterCapabilitiesOutput](t, newPlanEnv(t, tc.world, nil), capabilitiesTool, `{}`)
			if len(out.Characters) != 1 || out.Characters[0].CharacterID != reconPilot || !slices.Equal(out.Warnings, []string{tc.want}) {
				t.Errorf("out = %+v, want the recon pilot and the warning %q", out, tc.want)
			}
		})
	}
}

func TestCapabilities_Errors(t *testing.T) {
	for _, tc := range planFailures(errors.New("boom")) {
		t.Run(tc.name, func(t *testing.T) {
			e := newPlanEnv(t, &world{}, nil)
			tc.breakIt(e)
			_, err := e.run(t, context.Background(), capabilitiesTool, tc.in)
			if !errors.Is(err, tc.is) || err.Error() != tc.capabilities {
				t.Errorf("err = %v, want %q", err, tc.capabilities)
			}
			if len(e.world.opened) != 0 {
				t.Errorf("opened %v, want nobody", e.world.opened)
			}
		})
	}
}

func TestCapabilities_MissingScopeIsWordedForTheAdapter(t *testing.T) {
	w := &world{skills: map[int32]map[int64]int64{reconPilot: {}}, refused: map[string]bool{"skills 102": true},
		refusal: &esi.MissingScopeError{CharacterID: carrierPilot, Scope: "esi-skills.read_skills.v1", Group: "skills"}}
	got, err := newPlanEnv(t, w, nil).run(t, operation.WithNames(context.Background(), cliNames{}), capabilitiesTool, `{}`)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "call neat add_character") {
		t.Errorf("result = %s, want the warning to name the adapter's command", got)
	}
}
