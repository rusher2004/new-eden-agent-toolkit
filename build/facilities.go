package build

import (
	"context"
	"fmt"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"
)

// IndustryFacility is one industry facility in the game.
type IndustryFacility struct {
	FacilityID      int64    `json:"facilityId"`
	OwnerID         int64    `json:"ownerId"`
	RegionID        int64    `json:"regionId"`
	RegionName      string   `json:"regionName,omitempty"`
	SolarSystemID   int64    `json:"solarSystemId"`
	SolarSystemName string   `json:"solarSystemName,omitempty"`
	TypeID          int64    `json:"typeId"`
	TypeName        string   `json:"typeName,omitempty"`
	Tax             *float64 `json:"tax,omitempty"`
}

// CostIndex is one activity's cost index in a system.
type CostIndex struct {
	Activity  string  `json:"activity"`
	CostIndex float64 `json:"costIndex"`
}

// IndustrySystem is a system's cost indices.
type IndustrySystem struct {
	SolarSystemID   int64       `json:"solarSystemId"`
	SolarSystemName string      `json:"solarSystemName,omitempty"`
	CostIndices     []CostIndex `json:"costIndices"`
}

// industrySystemsESI is the public ESI call list_industry_systems makes.
type industrySystemsESI interface {
	IndustrySystems(ctx context.Context) ([]esiapi.IndustrySystemsGetInner, error)
}

// ListIndustrySystems reads every system's cost indices, without names. The
// industry planning tools read cost indices through it too.
func ListIndustrySystems[C industrySystemsESI](ctx context.Context, client C) ([]IndustrySystem, error) {
	systems, err := client.IndustrySystems(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]IndustrySystem, len(systems))
	for i, s := range systems {
		costIndices := make([]CostIndex, len(s.CostIndices))
		for j, ci := range s.CostIndices {
			costIndices[j] = CostIndex{Activity: ci.Activity, CostIndex: ci.CostIndex}
		}
		out[i] = IndustrySystem{SolarSystemID: s.SolarSystemId, CostIndices: costIndices}
	}
	return out, nil
}

// FacilitiesInput is list_industry_facilities' input: none.
type FacilitiesInput struct{}

// FacilitiesOutput is every industry facility.
type FacilitiesOutput struct {
	Facilities []IndustryFacility `json:"facilities"`
}

// Facilities returns every industry facility in the game, naming each one's
// type, region and system. A name the SDE lacks stays empty rather than
// failing the call.
func (s *Service) Facilities(ctx context.Context, _ FacilitiesInput) (FacilitiesOutput, error) {
	facilities, err := s.openPublic().IndustryFacilities(ctx)
	if err != nil {
		return FacilitiesOutput{}, fmt.Errorf("list industry facilities: %w", err)
	}
	out := make([]IndustryFacility, len(facilities))
	for i, f := range facilities {
		out[i] = IndustryFacility{
			FacilityID: f.FacilityId, OwnerID: f.OwnerId, RegionID: f.RegionId,
			SolarSystemID: f.SolarSystemId, TypeID: f.TypeId, Tax: f.Tax,
		}
	}
	ids := make([]int64, len(out))
	for i, f := range out {
		ids[i] = f.TypeID
	}
	names := s.types.TypeNames(ctx, ids)
	for i := range out {
		out[i].TypeName = names[out[i].TypeID]
	}
	regionIDs := make([]int64, len(out))
	systemIDs := make([]int64, len(out))
	for i, f := range out {
		regionIDs[i] = f.RegionID
		systemIDs[i] = f.SolarSystemID
	}
	regionNames := s.names.RegionNames(ctx, regionIDs)
	systemNames := s.names.SystemNames(ctx, systemIDs)
	for i := range out {
		out[i].RegionName = regionNames[out[i].RegionID]
		out[i].SolarSystemName = systemNames[out[i].SolarSystemID]
	}
	return FacilitiesOutput{Facilities: out}, nil
}

// SystemsInput is list_industry_systems' input: none.
type SystemsInput struct{}

// SystemsOutput is every system's cost indices.
type SystemsOutput struct {
	Systems []IndustrySystem `json:"systems"`
}

// Systems returns every solar system's industry cost indices, naming each
// system. A name the SDE lacks stays empty rather than failing the call.
func (s *Service) Systems(ctx context.Context, _ SystemsInput) (SystemsOutput, error) {
	out, err := ListIndustrySystems(ctx, s.openPublic())
	if err != nil {
		return SystemsOutput{}, fmt.Errorf("list industry systems: %w", err)
	}
	systemIDs := make([]int64, len(out))
	for i, sys := range out {
		systemIDs[i] = sys.SolarSystemID
	}
	systemNames := s.names.SystemNames(ctx, systemIDs)
	for i := range out {
		out[i].SolarSystemName = systemNames[out[i].SolarSystemID]
	}
	return SystemsOutput{Systems: out}, nil
}
