package mcp

import (
	"context"
	"testing"

	"github.com/rusher2004/new-eden-agent-toolkit/industry"
)

func TestSaveHaulProfile_PinsRoutesAndKeepsNotes(t *testing.T) {
	store, p := industryTestEnv(t)
	save := saveHaulProfileHandler("test", p.openESI, p.openPublicESI, store, p.sde)
	_, prof, err := save(context.Background(), nil, SaveHaulProfileInput{Name: "JF Nomad", Ship: "Nomad", PilotID: int64(testPilot), HoldM3: 158400,
		Outbound: []string{"Jita", "Hakonen", "NL6V-7", "PF-QHK"}, Notes: new("Only under 300M ISK through Jita.")})
	if err != nil {
		t.Fatal(err)
	}
	if prof.OutboundRoute != "JF Nomad outbound" || prof.ShipName != "Nomad" || prof.PilotName != "Test Pilot" {
		t.Errorf("profile = %+v", prof)
	}
	_, prof, err = save(context.Background(), nil, SaveHaulProfileInput{Name: "JF Nomad", Ship: "Nomad", PilotID: int64(testPilot), HoldM3: 160000, OutboundRoute: "JF Nomad outbound"})
	if err != nil {
		t.Fatal(err)
	}
	if prof.Notes != "Only under 300M ISK through Jita." || prof.OutboundRoute != "JF Nomad outbound" {
		t.Errorf("re-saved profile = %+v", prof)
	}
	if _, _, err := save(context.Background(), nil, SaveHaulProfileInput{Name: "X", Ship: "Nomad", PilotID: int64(testPilot), HoldM3: 1, OutboundRoute: "Nope"}); err == nil {
		t.Error("pinning a route that isn't saved: want an error")
	}
}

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
