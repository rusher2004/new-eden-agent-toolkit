package ship_test

import (
	"context"
	"errors"
	"math"
	"reflect"
	"testing"

	"github.com/rusher2004/new-eden-agent-toolkit/nav"
	"github.com/rusher2004/new-eden-agent-toolkit/sde"
	"github.com/rusher2004/new-eden-agent-toolkit/sde/sdetest"
	"github.com/rusher2004/new-eden-agent-toolkit/ship"
)

func TestIsFittedFlag(t *testing.T) {
	for flag, want := range map[string]bool{
		"HiSlot0": true, "MedSlot7": true, "LoSlot2": true, "RigSlot1": true, "SubSystemSlot3": true,
		"Cargo": false, "DroneBay": false, "Hangar": false, "": false,
	} {
		if got := ship.IsFittedFlag(flag); got != want {
			t.Errorf("IsFittedFlag(%q) = %v, want %v", flag, got, want)
		}
	}
}

func TestRequiredSkills(t *testing.T) {
	attrs := map[int64]float64{182: 3300, 277: 4, 183: 21603, 278: 1, 1289: 99, 1287: 2}
	want := []nav.SkillReq{{SkillID: 3300, Level: 4}, {SkillID: 21603, Level: 1}, {SkillID: 99, Level: 2}}
	if got := ship.RequiredSkills(attrs); !reflect.DeepEqual(got, want) {
		t.Errorf("RequiredSkills = %+v, want %+v", got, want)
	}
	if got := ship.RequiredSkills(nil); got != nil {
		t.Errorf("RequiredSkills(nil) = %+v, want none", got)
	}
}

func TestSkillLabel(t *testing.T) {
	for level, want := range map[int]string{1: "Cynosural Field Theory I", 5: "Cynosural Field Theory V", 0: "Cynosural Field Theory 0", 6: "Cynosural Field Theory 6"} {
		if got := ship.SkillLabel("Cynosural Field Theory", nav.SkillReq{SkillID: 21603, Level: level}); got != want {
			t.Errorf("level %d: %q, want %q", level, got, want)
		}
	}
}

func TestFitListAndRule(t *testing.T) {
	groups, types := ship.FitList(map[int64]float64{1298: 28, 1299: 380, 1302: 32880, 9999: 5})
	if !reflect.DeepEqual(groups, []int64{28, 380}) || !reflect.DeepEqual(types, []int64{32880}) {
		t.Errorf("FitList = %v and %v, want groups [28 380] and types [32880]", groups, types)
	}
	rule := ship.NewFitRule(map[int64]float64{1298: 28, 1302: 32880})
	for _, tc := range []struct {
		typeID, groupID int64
		want            bool
	}{{1, 28, true}, {32880, 25, true}, {2, 25, false}, {0, 0, false}} {
		if got := rule.Allows(tc.typeID, tc.groupID); got != tc.want {
			t.Errorf("Allows(%d, %d) = %v, want %v", tc.typeID, tc.groupID, got, tc.want)
		}
	}
}

func TestReadFitRuleAndJumpDrive(t *testing.T) {
	ctx := context.Background()
	store := sdetest.NewStore(t, sdetest.Fixture("industry"), sdetest.Fixture("readiness"), sdetest.Fixture("dogma"))
	// The industrial cyno generator fits the Venture by type and the haulers by group.
	rule, err := ship.ReadFitRule(ctx, store, "test", ship.CynoGenerators["industrial"])
	if err != nil {
		t.Fatal(err)
	}
	if !rule.Allows(32880, 25) || !rule.Allows(0, 28) || rule.Allows(28850, 902) {
		t.Errorf("rule allows the Venture %v, a hauler %v and an Ark %v, want true, true, false", rule.Allows(32880, 25), rule.Allows(0, 28), rule.Allows(28850, 902))
	}
	drive, err := ship.JumpDrive(ctx, store, "test", 28850)
	if err != nil {
		t.Fatal(err)
	}
	want := nav.JumpDrive{ShipTypeID: 28850, ShipName: "Ark", BaseRangeLY: 5, FuelPerLY: 8800, FuelTypeID: 16274, SkillBonusPerLevel: -10, FatigueMultiplier: 0.1}
	if drive != want {
		t.Errorf("JumpDrive = %+v, want %+v", drive, want)
	}
	// A nil store has no SDE: the reads fail with its own error, under the
	// rule's context when it names the module.
	var none *sde.Store
	if _, err := ship.ReadFitRule(ctx, none, "test", 1); !errors.Is(err, sde.ErrUnavailable) {
		t.Errorf("ReadFitRule on a nil store: err = %v, want ErrUnavailable", err)
	}
	if _, err := ship.JumpDrive(ctx, none, "test", 1); !errors.Is(err, sde.ErrUnavailable) {
		t.Errorf("JumpDrive on a nil store: err = %v, want ErrUnavailable", err)
	}
}

func TestFit_UnknownHullAndModule(t *testing.T) {
	ctx := context.Background()
	store := sdetest.NewStore(t, sdetest.Fixture("industry"), sdetest.Fixture("readiness"), sdetest.Fixture("dogma"))
	if _, err := ship.Fit(ctx, store, "test", 1, nil, nil); err == nil || err.Error() != "unknown hull type 1" {
		t.Errorf("unknown hull: err = %v", err)
	}
	if _, err := ship.Fit(ctx, store, "test", 32880, []int64{1}, nil); err == nil || err.Error() != "unknown module type 1" {
		t.Errorf("unknown module: err = %v", err)
	}
	f, err := ship.Fit(ctx, store, "test", 32880, []int64{1319}, map[int64]int{20524: 4})
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(f.ShipAttr(sde.AttrCapacity)-50*1.275) > 1e-6 {
		t.Errorf("Venture with one Expanded Cargohold II and Spaceship skills: capacity %v, want %v", f.ShipAttr(sde.AttrCapacity), 50*1.275)
	}
}
