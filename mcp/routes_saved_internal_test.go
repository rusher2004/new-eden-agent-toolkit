package mcp

import (
	"context"
	"testing"

	"github.com/rusher2004/new-eden-agent-toolkit/industry"
)

func TestSaveFacilityProfile_KeepsNotesWhenOmitted(t *testing.T) {
	store, p := industryTestEnv(t)
	save := saveFacilityProfileHandler("test", p.openESI, p.openPublicESI, store, p.sde)
	in := SaveFacilityProfileInput{Name: "Home Sotiyo", Kind: industry.KindUpwell, StructureType: "Sotiyo", System: "PF-QHK", Notes: new("fee measured 2026-11-17")}
	if _, _, err := save(context.Background(), nil, in); err != nil {
		t.Fatal(err)
	}
	in.Notes = nil
	if _, _, err := save(context.Background(), nil, in); err != nil {
		t.Fatal(err)
	}
	cfg, _ := store.Load()
	f, _ := cfg.FacilityProfile("Home Sotiyo")
	if f.Notes != "fee measured 2026-11-17" || f.SystemName != "PF-QHK" {
		t.Errorf("facility = %+v", f)
	}
}
