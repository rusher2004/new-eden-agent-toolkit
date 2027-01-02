package build_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/rusher2004/new-eden-agent-toolkit/build"
	"github.com/rusher2004/new-eden-agent-toolkit/config"
	"github.com/rusher2004/new-eden-agent-toolkit/industry"
	"github.com/rusher2004/new-eden-agent-toolkit/sde"
)

// A starbase's security limit is its array's, read from the SDE: Hakonen shows
// 0.3, which the array's own 0.4 allows and a limit of 0.2 wouldn't.
func TestStarbase_LimitComesFromTheSDE(t *testing.T) {
	e := newEnv(t)
	e.store.edit(t, func(cfg *config.Config) {
		cfg.UpsertFacilityProfile(config.FacilityProfile{Name: "POS", Kind: industry.KindStarbase, StructureType: 24656, SystemID: 30001448})
	})
	canBuild := func() string {
		t.Helper()
		got, err := e.run(t, "describe_facility", `{"name":"POS","productName":"Archon"}`)
		if err != nil {
			t.Fatal(err)
		}
		var view build.FacilityView
		if err := json.Unmarshal([]byte(got), &view); err != nil {
			t.Fatal(err)
		}
		return view.CanRun[industry.ActManufacturing]
	}
	if got := canBuild(); got != "yes" {
		t.Errorf("at the array's 0.4: %q, want yes", got)
	}
	e.sde.attrs = map[int64]map[int64]float64{24656: {sde.AttrAnchoringSecurityMax: 0.2}}
	if got := canBuild(); !strings.Contains(got, "this starbase array can't operate above 0.2 security") {
		t.Errorf("at 0.2: %q, want the limit as the reason", got)
	}
}

// Failures keep their cause, so callers can branch on it.
func TestReads_ErrorsKeepTheirCause(t *testing.T) {
	e := newEnv(t)
	for name, call := range map[string][2]string{
		"skills":   {"estimate_reprocessing_yield", `{"characterId":90000001,"facility":"Home Tatara"}`},
		"implants": {"estimate_reprocessing_yield", `{"characterId":90000001,"facility":"Home Tatara"}`},
		"prices":   {"estimate_job_cost", `{"product":"Capital Siege Array","runs":1,"facility":"Home Sotiyo"}`},
		"indices":  {"estimate_job_cost", `{"product":"Capital Siege Array","runs":1,"facility":"Home Sotiyo"}`},
	} {
		e.world.fail = map[string]bool{name: true}
		if _, err := e.run(t, call[0], call[1]); !errors.Is(err, errUnread) {
			t.Errorf("%s: err = %v, want wrapping %v", name, err, errUnread)
		}
	}
	e.world.fail = map[string]bool{"skills": true}
	if _, err := e.run(t, "check_build_skills", `{"product":"Capital Siege Array","characterIds":[90000001]}`); !errors.Is(err, errUnread) {
		t.Errorf("builders: err = %v, want wrapping %v", err, errUnread)
	}
}

// Every read through a character's client reports one that can't be opened,
// with what it was reading.
func TestReads_ReportUnopenableClients(t *testing.T) {
	e := newEnv(t)
	sellOre(e)
	for _, tc := range []struct {
		name, tool, input, want string
		opens                   int // clients that open before none do
	}{
		{"skills", "estimate_reprocessing_yield", `{"characterId":90000001,"facility":"Home Tatara"}`, "read skills", 0},
		{"implants", "estimate_reprocessing_yield", `{"characterId":90000001,"facility":"Home Tatara"}`, "implants: ", 1},
		{"character jobs", "calibrate_facility_profile", `{"name":"Home Sotiyo","characterId":90000001,"jobId":1}`, "character jobs: ", 0},
		{"corporation jobs", "calibrate_facility_profile", `{"name":"Home Sotiyo","characterId":90000001,"corporationId":98000001,"jobId":1}`, "corporation jobs: ", 0},
		{"character blueprints", "find_owned_blueprints", `{"characterId":90000001}`, "character blueprints: ", 0},
		{"corporation blueprints", "find_owned_blueprints", `{"characterId":90000001,"corporationId":98000001}`, "corporation blueprints: ", 0},
		{"structure market", "solve_ore_mix", `{"minerals":[{"typeId":34,"quantity":1}],"refinerId":90000001,"facility":"Home Tatara","hub":"Amamake"}`, "read structure 1022167642188's market through character 90000001", 2},
	} {
		e.world.opensLeft = new(tc.opens)
		if _, err := e.run(t, tc.tool, tc.input); !errors.Is(err, errUnopened) || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err = %v, want %q wrapping %v", tc.name, err, tc.want, errUnopened)
		}
	}
}
