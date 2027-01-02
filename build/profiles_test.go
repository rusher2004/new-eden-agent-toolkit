package build_test

import (
	"strings"
	"testing"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"

	"github.com/rusher2004/new-eden-agent-toolkit/config"
)

const saveSotiyo = `{"name":" New Sotiyo ","kind":"upwell","structureType":"Sotiyo","system":"PF-QHK",` +
	`"rigs":["Standup XL-Set Ship Manufacturing Efficiency I","Standup XL-Set Structure and Component Manufacturing Efficiency I"],` +
	`"services":["manufacturing","capital_shipyard"],"facilityTax":0.01`

// sotiyoModifiers is every bonus of a nullsec Sotiyo with the two rigs saveSotiyo
// fits, as the old handlers in mcp/ resolved them.
const sotiyoModifiers = `[{"activity":"copying","appliesTo":"everything","kind":"cost","multiplier":0.95,"source":"Sotiyo role bonus"},` +
	`{"activity":"copying","appliesTo":"everything","kind":"time","multiplier":0.7,"source":"Sotiyo role bonus"},` +
	`{"activity":"invention","appliesTo":"everything","kind":"cost","multiplier":0.95,"source":"Sotiyo role bonus"},` +
	`{"activity":"invention","appliesTo":"everything","kind":"time","multiplier":0.7,"source":"Sotiyo role bonus"},` +
	`{"activity":"manufacturing","appliesTo":"everything","kind":"cost","multiplier":0.95,"source":"Sotiyo role bonus"},` +
	`{"activity":"manufacturing","appliesTo":"everything","kind":"material","multiplier":0.99,"source":"Sotiyo role bonus"},` +
	`{"activity":"manufacturing","appliesTo":"everything","kind":"time","multiplier":0.7,"source":"Sotiyo role bonus"},` +
	`{"activity":"researchMaterial","appliesTo":"everything","kind":"cost","multiplier":0.95,"source":"Sotiyo role bonus"},` +
	`{"activity":"researchMaterial","appliesTo":"everything","kind":"time","multiplier":0.7,"source":"Sotiyo role bonus"},` +
	`{"activity":"researchTime","appliesTo":"everything","kind":"cost","multiplier":0.95,"source":"Sotiyo role bonus"},` +
	`{"activity":"researchTime","appliesTo":"everything","kind":"time","multiplier":0.7,"source":"Sotiyo role bonus"},` +
	`{"activity":"manufacturing","appliesTo":"Ships","kind":"material","multiplier":0.958,"source":"Standup XL-Set Ship Manufacturing Efficiency I (-2.0% × 2.1 nullsec)"},` +
	`{"activity":"manufacturing","appliesTo":"Ships","kind":"time","multiplier":0.58,"source":"Standup XL-Set Ship Manufacturing Efficiency I (-20.0% × 2.1 nullsec)"},` +
	`{"activity":"manufacturing","appliesTo":"Components","kind":"material","multiplier":0.958,"source":"Standup XL-Set Structure and Component Manufacturing Efficiency I (-2.0% × 2.1 nullsec)"},` +
	`{"activity":"manufacturing","appliesTo":"Capital Components","kind":"material","multiplier":0.958,"source":"Standup XL-Set Structure and Component Manufacturing Efficiency I (-2.0% × 2.1 nullsec)"},` +
	`{"activity":"manufacturing","appliesTo":"Structures","kind":"material","multiplier":0.958,"source":"Standup XL-Set Structure and Component Manufacturing Efficiency I (-2.0% × 2.1 nullsec)"},` +
	`{"activity":"manufacturing","appliesTo":"Advanced Capital Components","kind":"material","multiplier":0.958,"source":"Standup XL-Set Structure and Component Manufacturing Efficiency I (-2.0% × 2.1 nullsec)"},` +
	`{"activity":"manufacturing","appliesTo":"Components","kind":"time","multiplier":0.58,"source":"Standup XL-Set Structure and Component Manufacturing Efficiency I (-20.0% × 2.1 nullsec)"},` +
	`{"activity":"manufacturing","appliesTo":"Capital Components","kind":"time","multiplier":0.58,"source":"Standup XL-Set Structure and Component Manufacturing Efficiency I (-20.0% × 2.1 nullsec)"},` +
	`{"activity":"manufacturing","appliesTo":"Structures","kind":"time","multiplier":0.58,"source":"Standup XL-Set Structure and Component Manufacturing Efficiency I (-20.0% × 2.1 nullsec)"},` +
	`{"activity":"manufacturing","appliesTo":"Advanced Capital Components","kind":"time","multiplier":0.58,"source":"Standup XL-Set Structure and Component Manufacturing Efficiency I (-20.0% × 2.1 nullsec)"}]`

func TestSaveProfile_ResolvesBonusesAndDescribeShowsThem(t *testing.T) {
	e := newEnv(t)
	// The answer is the profile as given: the notes and the system's name are
	// saved but not shown.
	e.ok(t, "save_facility_profile", saveSotiyo+`,"notes":" measured "}`, `{"displaySecurity":-0.1,"modifiers":`+sotiyoModifiers+`,"profile":{"facilityTax":0.01,"kind":"upwell","name":"New Sotiyo","rigTypeIds":[37180,43704],"services":["manufacturing","capital_shipyard"],"structureType":35827,"systemId":30001324},"securityBand":"nullsec","securityColor":"#8D3163","systemName":"PF-QHK"}`)
	if e.store.updates != 1 {
		t.Errorf("Update called %d times, want once", e.store.updates)
	}
	if got := e.store.profile(t, "New Sotiyo"); got.SystemName != "PF-QHK" || got.Notes != "measured" || len(got.RigTypeIDs) != 2 {
		t.Errorf("saved %+v", got)
	}
	e.ok(t, "describe_facility", `{"name":"new sotiyo"}`, `{"displaySecurity":-0.1,"modifiers":`+sotiyoModifiers+`,"profile":{"facilityTax":0.01,"kind":"upwell","name":"New Sotiyo","notes":"measured","rigTypeIds":[37180,43704],"services":["manufacturing","capital_shipyard"],"structureType":35827,"systemId":30001324,"systemName":"PF-QHK"},"securityBand":"nullsec","securityColor":"#8D3163","systemName":"PF-QHK"}`)
	// The Siege Array gets the component rig, not the ship one: material 0.99 ×
	// 0.958 and time 0.7 × 0.58.
	e.ok(t, "describe_facility", `{"name":"new sotiyo","productName":"Capital Siege Array"}`, `{"canRun":{"copying":"can't run copying for Capital Siege Array at New Sotiyo: New Sotiyo has no research service","invention":"can't run invention for Capital Siege Array at New Sotiyo: New Sotiyo has no invention service","manufacturing":"yes","reaction":"can't run reaction for Capital Siege Array at New Sotiyo: reactions need an Athanor or Tatara","researchMaterial":"can't run researchMaterial for Capital Siege Array at New Sotiyo: New Sotiyo has no research service"},"displaySecurity":-0.1,"modifiers":`+sotiyoModifiers+`,"multipliers":{"Cost":0.95,"Material":0.94842,"Sources":["manufacturing cost ×0.9500: Sotiyo role bonus","manufacturing material ×0.9900: Sotiyo role bonus","manufacturing time ×0.7000: Sotiyo role bonus","manufacturing material ×0.9580: Standup XL-Set Structure and Component Manufacturing Efficiency I (-2.0% × 2.1 nullsec)","manufacturing time ×0.5800: Standup XL-Set Structure and Component Manufacturing Efficiency I (-20.0% × 2.1 nullsec)"],"Time":0.406},"product":"Capital Siege Array","profile":{"facilityTax":0.01,"kind":"upwell","name":"New Sotiyo","notes":"measured","rigTypeIds":[37180,43704],"services":["manufacturing","capital_shipyard"],"structureType":35827,"systemId":30001324,"systemName":"PF-QHK"},"securityBand":"nullsec","securityColor":"#8D3163","systemName":"PF-QHK"}`)
	if e.store.updates != 1 || len(e.world.opened) != 0 {
		t.Errorf("describing updated the config or opened clients for %v", e.world.opened)
	}
}

func TestSaveProfile_StationStarbaseAndWarnings(t *testing.T) {
	e := newEnv(t)
	// A station's system is the SDE's, whatever the caller says.
	e.ok(t, "save_facility_profile", `{"name":"Jita 4-4","kind":"npc_station","stationId":60003760,"system":"PF-QHK","standing":5}`, `{"displaySecurity":0.9,"modifiers":null,"profile":{"kind":"npc_station","name":"Jita 4-4","standing":5,"stationId":60003760,"systemId":30000142},"securityBand":"highsec","securityColor":"#399AEB","systemName":"Jita"}`)
	e.ok(t, "save_facility_profile", `{"name":"POS","kind":"starbase","structureType":"Capital Ship Assembly Array","system":"Hakonen"}`, `{"displaySecurity":0.3,"modifiers":null,"profile":{"kind":"starbase","name":"POS","structureType":24656,"systemId":30001448},"securityBand":"lowsec","securityColor":"#CE440F","systemName":"Hakonen"}`)
	// A Tatara doesn't take XL rigs, and 20% is over the tax cap.
	e.ok(t, "save_facility_profile", `{"name":"Odd","kind":"upwell","structureType":"Tatara","system":"Jita","facilityTax":0.2,"rigs":["Standup XL-Set Ship Manufacturing Efficiency I"],"reprocessingRigTier":2,"reprocessingTax":0.5,"supercapUpgrade":true,"stationId":99}`, `{"displaySecurity":0.9,"modifiers":[{"activity":"reaction","appliesTo":"everything","kind":"time","multiplier":0.75,"source":"Tatara role bonus"}],"profile":{"facilityTax":0.2,"kind":"upwell","name":"Odd","reprocessingRigTier":2,"reprocessingTax":0.5,"rigTypeIds":[37180],"stationId":99,"structureType":35836,"supercapUpgrade":true,"systemId":30000142},"securityBand":"highsec","securityColor":"#399AEB","systemName":"Jita","warnings":["facility tax 20.00% is above the 10% cap; the cap is used","Standup XL-Set Ship Manufacturing Efficiency I is size 4 but Tatara takes size 3 rigs; ignored"]}`)
	e.ok(t, "describe_facility", `{"name":"Jita","productName":"Archon"}`, `{"canRun":{"copying":"yes","invention":"yes","manufacturing":"can't run manufacturing for Archon at Jita: Archon can't be built in highsec","reaction":"can't run reaction for Archon at Jita: reactions can't run in highsec; reactions need an Athanor or Tatara","researchMaterial":"yes"},"displaySecurity":0.9,"modifiers":null,"multipliers":{"Cost":1,"Material":1,"Sources":null,"Time":1},"product":"Archon","profile":{"kind":"npc_station","name":"Jita","standing":3.335,"stationId":60003760,"systemId":30000142},"securityBand":"highsec","securityColor":"#399AEB","systemName":"Jita"}`)
	// What nobody builds is described as manufacturing; a reaction as one.
	e.ok(t, "describe_facility", `{"name":"Home Tatara","productName":"Reinforced Carbon Fiber"}`, `{"canRun":{"copying":"can't run copying for Reinforced Carbon Fiber at Home Tatara: Home Tatara has no research service","invention":"can't run invention for Reinforced Carbon Fiber at Home Tatara: Home Tatara has no invention service","manufacturing":"can't run manufacturing for Reinforced Carbon Fiber at Home Tatara: Home Tatara has no manufacturing service","reaction":"yes","researchMaterial":"can't run researchMaterial for Reinforced Carbon Fiber at Home Tatara: Home Tatara has no research service"},"displaySecurity":-0.1,"modifiers":[{"activity":"reaction","appliesTo":"everything","kind":"time","multiplier":0.75,"source":"Tatara role bonus"}],"multipliers":{"Cost":1,"Material":1,"Sources":["reaction time ×0.7500: Tatara role bonus"],"Time":0.75},"product":"Reinforced Carbon Fiber","profile":{"kind":"upwell","name":"Home Tatara","reprocessingRigTier":1,"reprocessingTax":0.01,"services":["reprocessing","composite_reactor"],"structureType":35836,"systemId":30001324},"securityBand":"nullsec","securityColor":"#8D3163","systemName":"PF-QHK"}`)
	e.ok(t, "describe_facility", `{"name":"Home Tatara","productName":"Tritanium"}`, `{"canRun":{"copying":"can't run copying for Tritanium at Home Tatara: Home Tatara has no research service","invention":"can't run invention for Tritanium at Home Tatara: Home Tatara has no invention service","manufacturing":"can't run manufacturing for Tritanium at Home Tatara: Home Tatara has no manufacturing service","reaction":"yes","researchMaterial":"can't run researchMaterial for Tritanium at Home Tatara: Home Tatara has no research service"},"displaySecurity":-0.1,"modifiers":[{"activity":"reaction","appliesTo":"everything","kind":"time","multiplier":0.75,"source":"Tatara role bonus"}],"multipliers":{"Cost":1,"Material":1,"Sources":null,"Time":1},"product":"Tritanium","profile":{"kind":"upwell","name":"Home Tatara","reprocessingRigTier":1,"reprocessingTax":0.01,"services":["reprocessing","composite_reactor"],"structureType":35836,"systemId":30001324},"securityBand":"nullsec","securityColor":"#8D3163","systemName":"PF-QHK"}`)
}

// Bonuses are read from the SDE each time a profile is used, never saved with
// it or written in code.
func TestDescribe_BonusesComeFromTheSDEAtUseTime(t *testing.T) {
	e := newEnv(t)
	e.sde.attrs = map[int64]map[int64]float64{35827: {2600: 0.5}} // the Sotiyo's material bonus
	got, err := e.run(t, "describe_facility", `{"name":"Home Sotiyo"}`)
	if err != nil || !strings.Contains(got, `{"activity":"manufacturing","appliesTo":"everything","kind":"material","multiplier":0.5,"source":"Sotiyo role bonus"}`) {
		t.Errorf("describe = %s, %v, want the SDE's new bonus", got, err)
	}
}

// Saving a name again replaces the profile but keeps how its name is written
// and, unless given new ones, its notes.
func TestSaveProfile_KeepsNotesAndCapitalizationOnResave(t *testing.T) {
	e := newEnv(t)
	save := func(rest string) config.FacilityProfile {
		t.Helper()
		if _, err := e.run(t, "save_facility_profile", rest); err != nil {
			t.Fatal(err)
		}
		return e.store.profile(t, "New Sotiyo")
	}
	save(saveSotiyo + `,"notes":"fee measured 2026-11-17"}`)
	again := strings.Replace(saveSotiyo, " New Sotiyo ", "NEW sotiyo", 1)
	if got := save(strings.Replace(again, "0.01", "0.02", 1) + `}`); got.Name != "New Sotiyo" || got.Notes != "fee measured 2026-11-17" || got.SystemName != "PF-QHK" || got.FacilityTax != 0.02 {
		t.Errorf("saved again without notes: %+v", got)
	}
	if got := save(again + `,"notes":""}`); got.Notes != "" {
		t.Errorf("empty notes kept %q", got.Notes)
	}
	cfg, err := e.store.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.FacilityProfiles) != 4 {
		t.Errorf("%d profiles saved, want the three there were and one more", len(cfg.FacilityProfiles))
	}
}

// Everything wrong with the input is found before Update, so nothing is saved.
func TestSaveProfile_BadInputSavesNothing(t *testing.T) {
	e := newEnv(t)
	for input, want := range map[string]string{
		`{"name":"  ","kind":"upwell"}`: `name is required`,
		`{"name":"X","kind":""}`:        `kind must be npc_station, upwell or starbase, not ""`,
		`{"name":"X","kind":"citadel"}`: `kind must be npc_station, upwell or starbase, not "citadel"`,
		`{"name":"X","kind":"upwell","structureType":"Sotiyo","system":"PF-QHK","services":["teleporter"]}`: `unknown service "teleporter"; known: manufacturing, capital_shipyard, supercapital_shipyard, research, invention, reprocessing, biochemical_reactor, composite_reactor, hybrid_reactor`,
		`{"name":"X","kind":"upwell","reprocessingRigTier":3}`:                                              `reprocessingRigTier must be 0, 1 or 2`,
		`{"name":"X","kind":"upwell","reprocessingRigTier":-1}`:                                             `reprocessingRigTier must be 0, 1 or 2`,
		`{"name":"X","kind":"npc_station","stationId":5}`:                                                   `5 isn't an NPC station`,
		`{"name":"X","kind":"upwell","structureType":"Sotiyo"}`:                                             `unknown system ""`,
		`{"name":"X","kind":"upwell","structureType":"Sotiyo","system":"Nowhere"}`:                          `unknown system "Nowhere"`,
		`{"name":"X","kind":"upwell","structureType":"Sotiya","system":"PF-QHK"}`:                           `unknown structure type "Sotiya"`,
		`{"name":"X","kind":"upwell","system":"PF-QHK"}`:                                                    `structureType is required for Upwell structures`,
		`{"name":"X","kind":"upwell","structureType":"Sotiyo","system":"PF-QHK","rigs":["Big Rig"]}`:        `unknown rig "Big Rig"`,
	} {
		e.fails(t, "save_facility_profile", input, "save facility profile: "+want, true)
	}
	if e.store.updates != 0 {
		t.Errorf("Update called %d times, want none", e.store.updates)
	}
	if cfg, err := e.store.Load(); err != nil || len(cfg.FacilityProfiles) != 3 {
		t.Errorf("%d profiles saved (%v), want the three there were", len(cfg.FacilityProfiles), err)
	}
}

func TestDescribe_Errors(t *testing.T) {
	e := newEnv(t)
	e.fails(t, "describe_facility", `{"name":"Nope"}`, `no facility profile named "Nope" (saved: Home Sotiyo, Home Tatara, Jita)`, true)
	e.fails(t, "describe_facility", `{"name":"Jita","productName":"Nothing"}`, `describe facility: unknown product "Nothing"`, true)
}

// --- calibrate_facility_profile ---

func charJob(id, blueprint, activity, runs int64, cost *float64) esiapi.CharactersCharacterIdIndustryJobsGetInner {
	return esiapi.CharactersCharacterIdIndustryJobsGetInner{JobId: id, BlueprintTypeId: blueprint, ActivityId: activity, Runs: runs, Cost: cost}
}

func TestCalibrate_SavesTheChargedRateOnTheNamedProfileOnly(t *testing.T) {
	e := newEnv(t)
	e.store.edit(t, func(cfg *config.Config) {
		p, _ := cfg.FacilityProfile("Home Sotiyo")
		p.Notes = "ours"
		cfg.UpsertFacilityProfile(p)
	})
	before, err := e.store.Load()
	if err != nil {
		t.Fatal(err)
	}
	e.world.charJobs = []esiapi.CharactersCharacterIdIndustryJobsGetInner{
		charJob(1, 21040, 1, 9, new(1.0)), charJob(2, 21040, 1, 10, new(28313600.0)),
	}
	e.ok(t, "calibrate_facility_profile", `{"name":"home sotiyo","characterId":90000001,"jobId":2}`, `{"chargedFee":28313600,"estimatedItemValue":91809840,"estimatedRateFromCostIndex":0.34,"feeRate":0.308393958643,"profile":{"calibration":{"feeRate":0.308393958643,"fromJobId":2,"observedAt":"2027-01-01T12:30:00Z"},"facilityTax":0.0625,"kind":"upwell","name":"Home Sotiyo","notes":"ours","rigTypeIds":[37180,43704],"services":["manufacturing","capital_shipyard","research","invention"],"structureType":35827,"systemId":30001324}}`)
	want := &config.Calibration{FeeRate: e.store.profile(t, "Home Sotiyo").Calibration.FeeRate, FromJobID: 2, ObservedAt: "2027-01-01T12:30:00Z"}
	after, err := e.store.Load()
	if err != nil {
		t.Fatal(err)
	}
	for i, p := range after.FacilityProfiles {
		old := before.FacilityProfiles[i]
		if p.Name == "Home Sotiyo" {
			if p.Calibration == nil || *p.Calibration != *want {
				t.Errorf("calibration = %+v, want %+v", p.Calibration, want)
			}
			if p.Notes != "ours" || p.FacilityTax != old.FacilityTax || len(p.RigTypeIDs) != 2 {
				t.Errorf("calibrating changed the rest of the profile: %+v", p)
			}
		} else if p.Calibration != nil {
			t.Errorf("%s was calibrated too: %+v", p.Name, p.Calibration)
		}
	}
	if e.store.updates != 1 {
		t.Errorf("Update called %d times, want once", e.store.updates)
	}
}

// A corporation's job is looked for on every page, and a reaction is priced
// from the reaction's own materials and cost index.
func TestCalibrate_CorporationReactionJob(t *testing.T) {
	e := newEnv(t)
	e.world.corpJobs = map[int32][]esiapi.CorporationsCorporationIdIndustryJobsGetInner{
		1: {{JobId: 1}}, 2: {{JobId: 3, BlueprintTypeId: 57493, ActivityId: 11, Runs: 5, Cost: new(100250.0)}},
	}
	e.ok(t, "calibrate_facility_profile", `{"name":"Home Tatara","characterId":90000001,"corporationId":98000001,"jobId":3}`, `{"chargedFee":100250,"estimatedItemValue":401000,"estimatedRateFromCostIndex":0.165,"feeRate":0.25,"profile":{"calibration":{"feeRate":0.25,"fromJobId":3,"observedAt":"2027-01-01T12:30:00Z"},"kind":"upwell","name":"Home Tatara","reprocessingRigTier":1,"reprocessingTax":0.01,"services":["reprocessing","composite_reactor"],"structureType":35836,"systemId":30001324}}`)
}

// Only the calibration is written, on the profile as it is by then: an edit
// saved while the job was being looked up stays.
func TestCalibrate_KeepsAnEditMadeDuringTheLookup(t *testing.T) {
	e := newEnv(t)
	e.world.charJobs = []esiapi.CharactersCharacterIdIndustryJobsGetInner{charJob(2, 21040, 1, 10, new(28313600.0))}
	e.world.onJobs = func() {
		e.store.edit(t, func(cfg *config.Config) {
			p, _ := cfg.FacilityProfile("Home Sotiyo")
			p.Notes, p.FacilityTax = "edited", 0.03
			cfg.UpsertFacilityProfile(p)
		})
	}
	got, err := e.run(t, "calibrate_facility_profile", `{"name":"Home Sotiyo","characterId":90000001,"jobId":2}`)
	if err != nil || !strings.Contains(got, `"notes":"edited"`) {
		t.Errorf("calibrate = %s, %v, want the edited profile", got, err)
	}
	if p := e.store.profile(t, "Home Sotiyo"); p.Notes != "edited" || p.FacilityTax != 0.03 || p.Calibration == nil {
		t.Errorf("saved %+v, want the edit and the calibration", p)
	}
	// Deleted meanwhile, there is nothing to calibrate.
	e.world.onJobs = func() {
		e.store.edit(t, func(cfg *config.Config) {
			if err := cfg.DeleteFacilityProfile("Home Sotiyo"); err != nil {
				t.Error(err)
			}
		})
	}
	e.fails(t, "calibrate_facility_profile", `{"name":"Home Sotiyo","characterId":90000001,"jobId":2}`, `no facility profile named "Home Sotiyo"`, false)
}

func TestCalibrate_ErrorsSaveNothing(t *testing.T) {
	e := newEnv(t)
	in := func(character, job, rest string) string {
		return `{"name":"Home Sotiyo","characterId":` + character + `,"jobId":` + job + rest + `}`
	}
	e.fails(t, "calibrate_facility_profile", in("5", "1", ""), `character 5: character not found`, false)
	e.fails(t, "calibrate_facility_profile", `{"name":"Nope","characterId":90000001,"jobId":1}`, `no facility profile named "Nope" (saved: Home Sotiyo, Home Tatara, Jita)`, true)
	if len(e.world.opened) != 0 {
		t.Errorf("opened clients for %v, want none", e.world.opened)
	}
	e.world.charJobs = []esiapi.CharactersCharacterIdIndustryJobsGetInner{
		charJob(1, 21040, 1, 1, nil), charJob(2, 21040, 1, 1, new(0.0)), charJob(3, 5, 1, 1, new(1.0)), charJob(4, 21040, 8, 1, new(1.0)), charJob(6, 21040, 1, 1, new(1.0)),
	}
	e.fails(t, "calibrate_facility_profile", in("90000001", "99", ""), `job 99 not found`, false)
	e.fails(t, "calibrate_facility_profile", in("90000001", "99", `,"corporationId":98000001`), `job 99 not found`, false)
	e.fails(t, "calibrate_facility_profile", in("90000001", "1", ""), `calibrate: job 1 has no recorded cost`, false)
	e.fails(t, "calibrate_facility_profile", in("90000001", "2", ""), `calibrate: job 2 has no recorded cost`, false)
	e.fails(t, "calibrate_facility_profile", in("90000001", "3", ""), `calibrate: blueprint 5 not in the SDE: <nil>`, false)
	e.fails(t, "calibrate_facility_profile", in("90000001", "4", ""), `calibrate: blueprint 21040 has no activity 8`, false)
	e.world.fail = map[string]bool{"indices": true, "character jobs": false}
	e.fails(t, "calibrate_facility_profile", in("90000001", "6", ""), `cost indices: no scope`, false)
	e.world.fail = map[string]bool{"character jobs": true, "corporation jobs": true}
	e.fails(t, "calibrate_facility_profile", in("90000001", "6", ""), `character jobs: no scope`, false)
	e.fails(t, "calibrate_facility_profile", in("90000001", "6", `,"corporationId":98000001`), `corporation jobs: page 1: no scope`, false)
	e.world.unopened = true
	e.fails(t, "calibrate_facility_profile", in("90000001", "6", ""), `character jobs: no refresh token`, false)
	e.fails(t, "calibrate_facility_profile", in("90000001", "6", `,"corporationId":98000001`), `corporation jobs: no refresh token`, false)
	if e.store.updates != 0 {
		t.Errorf("Update called %d times, want none", e.store.updates)
	}
}
