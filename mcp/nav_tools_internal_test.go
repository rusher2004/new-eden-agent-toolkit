package mcp

import (
	"context"
	"math"
	"strings"
	"testing"

	"github.com/zalando/go-keyring"

	"github.com/rusher2004/new-eden-agent-toolkit/asset"
	"github.com/rusher2004/new-eden-agent-toolkit/config"
	"github.com/rusher2004/new-eden-agent-toolkit/sde/sdetest"
	"github.com/rusher2004/new-eden-agent-toolkit/skill"
)

func shipToolsEnv(t *testing.T) (*config.Store, *planner) {
	t.Helper()
	keyring.MockInit()
	store := config.NewStoreAt(t.TempDir() + "/config.json")
	if err := store.Save(config.Config{Characters: []config.Character{{ID: reconPilot, Name: "Hauler"}}}); err != nil {
		t.Fatal(err)
	}
	s := sdetest.NewStore(t, sdetest.Fixture("industry"), sdetest.Fixture("readiness"), sdetest.Fixture("dogma"))
	openESI, openPublicESI := noESI()
	return store, newPlanner("test", openESI, openPublicESI, store, s)
}

func stubOwnedArk(p *planner) {
	stubAssets(p, func(int32) ([]asset.AssetItem, error) {
		return []asset.AssetItem{
			{ItemID: 500, TypeID: 28850, LocationID: 60003760, LocationFlag: "Hangar", Quantity: 1, IsSingleton: true},
			{ItemID: 501, TypeID: 1319, LocationID: 500, LocationFlag: "LoSlot0", Quantity: 1, IsSingleton: true},
			{ItemID: 502, TypeID: 1319, LocationID: 500, LocationFlag: "LoSlot1", Quantity: 1, IsSingleton: true},
			{ItemID: 503, TypeID: 16273, LocationID: 500, LocationFlag: "Cargo", Quantity: 100},
		}, nil
	})
	stubAssetNames(p, func(int32, []int64) ([]asset.AssetName, error) {
		return []asset.AssetName{{ItemID: 500, Name: "Big Box"}}, nil
	})
}

func TestSaveHaulProfile_HoldFromShipItem(t *testing.T) {
	store, p := shipToolsEnv(t)
	stubOwnedArk(p)
	stubSkills(p, map[int32][]skill.CharacterSkill{reconPilot: {{SkillID: 20524, ActiveSkillLevel: 4}}})
	_, prof, err := saveHaulProfileHandler("test", p.openESI, p.openPublicESI, store, p.sde)(context.Background(), nil, SaveHaulProfileInput{Name: "Ark run", PilotID: int64(reconPilot), ShipItemID: 500})
	if err != nil {
		t.Fatal(err)
	}
	if prof.ShipTypeID != 28850 || math.Abs(prof.HoldM3-263351.25) > 1e-6 {
		t.Errorf("profile = %+v", prof)
	}
}

func TestSaveHaulProfile_ShipMustMatchShipItem(t *testing.T) {
	store, p := shipToolsEnv(t)
	stubOwnedArk(p)
	stubSkills(p, map[int32][]skill.CharacterSkill{reconPilot: {{SkillID: 20524, ActiveSkillLevel: 4}}})
	save := saveHaulProfileHandler("test", p.openESI, p.openPublicESI, store, p.sde)
	if _, _, err := save(context.Background(), nil, SaveHaulProfileInput{Name: "Wrong hull", Ship: "Rhea", PilotID: int64(reconPilot), ShipItemID: 500}); err == nil || !strings.Contains(err.Error(), "Ark") {
		t.Errorf("Rhea named for an Ark: err = %v, want a mismatch error", err)
	}
	if _, prof, err := save(context.Background(), nil, SaveHaulProfileInput{Name: "Right hull", Ship: "ark", PilotID: int64(reconPilot), ShipItemID: 500}); err != nil || prof.ShipTypeID != 28850 {
		t.Errorf("matching name in other case: prof %+v err %v", prof, err)
	}
}
