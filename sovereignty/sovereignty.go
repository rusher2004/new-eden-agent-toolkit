// Package sovereignty answers questions about nullsec sovereignty: the active
// sovereignty campaigns and every solar system's current claim. Both are
// public data, so no operation needs a logged-in character. Its operations
// are exposed by the MCP server and the CLI through operation.Operation.
package sovereignty

import (
	"context"
	"fmt"
	"time"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"

	"github.com/rusher2004/new-eden-agent-toolkit/operation"
)

// publicESI is the public ESI calls Service makes.
type publicESI interface {
	SovereigntyCampaigns(ctx context.Context) ([]esiapi.SovereigntyCampaignsGetInner, error)
	SovereigntySystems(ctx context.Context) ([]esiapi.SovereigntySystemsSolarsystem, error)
}

// placeNames resolves constellation, system and faction IDs to names for the
// additive *Name fields.
type placeNames interface {
	ConstellationNames(ctx context.Context, ids []int64) map[int64]string
	SystemNames(ctx context.Context, ids []int64) map[int64]string
	FactionNames(ctx context.Context, ids []int64) map[int64]string
}

// Service holds the sovereignty operations.
type Service struct {
	openPublic func() publicESI
	names      placeNames
}

// New returns a Service. openPublic builds a public ESI client and names
// resolves constellation, system and faction names. It is generic so callers
// outside the package can pass concrete values without naming the unexported
// interfaces.
func New[P publicESI, N placeNames](openPublic func() P, names N) *Service {
	return &Service{
		openPublic: func() publicESI { return openPublic() },
		names:      names,
	}
}

// Operations wraps each method as an operation.Operation.
func (s *Service) Operations() []operation.Operation {
	return []operation.Operation{
		operation.New("list_sovereignty_campaigns",
			"List every active sovereignty campaign in the game (public data, no character required).",
			operation.Read, s.Campaigns),
		operation.New("list_sovereignty_systems",
			"List every solar system and its current sovereignty claim, if any (public data, no character required).",
			operation.Read, s.Systems),
	}
}

// --- list_sovereignty_campaigns (public) ---

type SovereigntyParticipant struct {
	AllianceID int64   `json:"allianceId"`
	Score      float64 `json:"score"`
}

type SovereigntyCampaign struct {
	CampaignID        int64                    `json:"campaignId"`
	ConstellationID   int64                    `json:"constellationId"`
	ConstellationName string                   `json:"constellationName,omitempty"`
	SolarSystemID     int64                    `json:"solarSystemId"`
	SolarSystemName   string                   `json:"solarSystemName,omitempty"`
	StructureID       int64                    `json:"structureId"`
	EventType         string                   `json:"eventType"`
	StartTime         time.Time                `json:"startTime"`
	AttackersScore    *float64                 `json:"attackersScore,omitempty"`
	DefenderID        *int64                   `json:"defenderId,omitempty"`
	DefenderScore     *float64                 `json:"defenderScore,omitempty"`
	Participants      []SovereigntyParticipant `json:"participants,omitempty"`
}

type CampaignsInput struct{}
type CampaignsOutput struct {
	Campaigns []SovereigntyCampaign `json:"campaigns"`
}

// Campaigns lists every active sovereignty campaign, naming each one's
// constellation and system. A name the SDE lacks stays empty rather than
// failing the call.
func (s *Service) Campaigns(ctx context.Context, _ CampaignsInput) (CampaignsOutput, error) {
	campaigns, err := s.openPublic().SovereigntyCampaigns(ctx)
	if err != nil {
		return CampaignsOutput{}, fmt.Errorf("list sovereignty campaigns: %w", err)
	}
	out := make([]SovereigntyCampaign, len(campaigns))
	for i, c := range campaigns {
		participants := make([]SovereigntyParticipant, len(c.Participants))
		for j, p := range c.Participants {
			participants[j] = SovereigntyParticipant{AllianceID: p.AllianceId, Score: p.Score}
		}
		out[i] = SovereigntyCampaign{
			CampaignID: c.CampaignId, ConstellationID: c.ConstellationId, SolarSystemID: c.SolarSystemId,
			StructureID: c.StructureId, EventType: c.EventType, StartTime: c.StartTime,
			AttackersScore: c.AttackersScore, DefenderID: c.DefenderId, DefenderScore: c.DefenderScore,
			Participants: participants,
		}
	}

	constellationIDs := make([]int64, len(out))
	systemIDs := make([]int64, len(out))
	for i, c := range out {
		constellationIDs[i] = c.ConstellationID
		systemIDs[i] = c.SolarSystemID
	}
	constellationNames := s.names.ConstellationNames(ctx, constellationIDs)
	systemNames := s.names.SystemNames(ctx, systemIDs)
	for i := range out {
		out[i].ConstellationName = constellationNames[out[i].ConstellationID]
		out[i].SolarSystemName = systemNames[out[i].SolarSystemID]
	}

	return CampaignsOutput{Campaigns: out}, nil
}

// --- list_sovereignty_systems (public) ---
//
// Each solar system's Claim is ESI's own oneOf discriminated union of exactly one of Alliance,
// Faction, or Unclaimed (esiapi.SovereigntySystemsSolarsystemClaim{Alliance *Alliance, Faction
// *Faction, Unclaimed *Unclaimed}) -- flattened here into a single Kind-discriminated
// SovereigntyClaim type, following the same pattern established for Faction Warfare's
// leaderboards and Corporation Projects' Configuration. Not a self-referential type: Alliance's
// nested Development/SovereigntyHub/VulnerabilityWindow details go one level deeper but never
// loop back to SovereigntyClaim, SovereigntySystem, or each other.

type SovereigntyDevelopment struct {
	ActivityDefenseMultiplier float64 `json:"activityDefenseMultiplier"`
	IndustrialLevel           int64   `json:"industrialLevel"`
	MilitaryLevel             int64   `json:"militaryLevel"`
	StrategicLevel            int64   `json:"strategicLevel"`
}

type SovereigntyVulnerabilityWindow struct {
	Start time.Time `json:"start"`
	End   time.Time `json:"end"`
}

type SovereigntyHub struct {
	ID                  int64                           `json:"id"`
	VulnerabilityWindow *SovereigntyVulnerabilityWindow `json:"vulnerabilityWindow,omitempty"`
}

type SovereigntyClaim struct {
	Kind            string                  `json:"kind"` // alliance, faction, or unclaimed
	AllianceID      *int64                  `json:"allianceId,omitempty"`
	CorporationID   *int64                  `json:"corporationId,omitempty"`
	ClaimedSince    *time.Time              `json:"claimedSince,omitempty"`
	IsCapitalSystem *bool                   `json:"isCapitalSystem,omitempty"`
	Development     *SovereigntyDevelopment `json:"development,omitempty"`
	SovereigntyHub  *SovereigntyHub         `json:"sovereigntyHub,omitempty"`
	FactionID       *int64                  `json:"factionId,omitempty"`
	FactionName     string                  `json:"factionName,omitempty"`
}

func toSovereigntyClaim(claim esiapi.SovereigntySystemsSolarsystemClaim) SovereigntyClaim {
	if claim.Alliance != nil && claim.Alliance.Alliance != nil {
		a := claim.Alliance.Alliance
		isCapital := a.IsCapitalSystem
		var hub *SovereigntyHub
		var vw *SovereigntyVulnerabilityWindow
		if a.SovereigntyHub.VulnerabilityWindow != nil {
			vw = &SovereigntyVulnerabilityWindow{Start: a.SovereigntyHub.VulnerabilityWindow.Start, End: a.SovereigntyHub.VulnerabilityWindow.End}
		}
		hub = &SovereigntyHub{ID: a.SovereigntyHub.Id, VulnerabilityWindow: vw}
		return SovereigntyClaim{
			Kind: "alliance", AllianceID: &a.AllianceId, CorporationID: &a.CorporationId,
			ClaimedSince: &a.ClaimedSince, IsCapitalSystem: &isCapital,
			Development: &SovereigntyDevelopment{
				ActivityDefenseMultiplier: a.Development.ActivityDefenseMultiplier,
				IndustrialLevel:           a.Development.IndustrialLevel,
				MilitaryLevel:             a.Development.MilitaryLevel,
				StrategicLevel:            a.Development.StrategicLevel,
			},
			SovereigntyHub: hub,
		}
	}
	if claim.Faction != nil && claim.Faction.Faction != nil {
		return SovereigntyClaim{Kind: "faction", FactionID: &claim.Faction.Faction.FactionId}
	}
	if claim.Unclaimed != nil {
		return SovereigntyClaim{Kind: "unclaimed"}
	}
	// None of the 3 known oneOf variants matched -- an unrecognized ESI variant, not a genuine
	// unclaimed system. Surface this distinctly rather than silently reporting "unclaimed".
	return SovereigntyClaim{Kind: "unknown"}
}

type SovereigntySystem struct {
	SolarSystemID   int64            `json:"solarSystemId"`
	SolarSystemName string           `json:"solarSystemName,omitempty"`
	Claim           SovereigntyClaim `json:"claim"`
}

type SystemsInput struct{}
type SystemsOutput struct {
	Systems []SovereigntySystem `json:"systems"`
}

// Systems lists every solar system and its sovereignty claim, naming each
// system and each faction claim. A name the SDE lacks stays empty rather than
// failing the call.
func (s *Service) Systems(ctx context.Context, _ SystemsInput) (SystemsOutput, error) {
	systems, err := s.openPublic().SovereigntySystems(ctx)
	if err != nil {
		return SystemsOutput{}, fmt.Errorf("list sovereignty systems: %w", err)
	}
	out := make([]SovereigntySystem, len(systems))
	for i, sys := range systems {
		out[i] = SovereigntySystem{SolarSystemID: sys.SolarSystemId, Claim: toSovereigntyClaim(sys.Claim)}
	}

	systemIDs := make([]int64, len(out))
	for i, sys := range out {
		systemIDs[i] = sys.SolarSystemID
	}
	systemNames := s.names.SystemNames(ctx, systemIDs)
	for i := range out {
		out[i].SolarSystemName = systemNames[out[i].SolarSystemID]
	}

	var factionIDs []int64
	for _, sys := range out {
		if sys.Claim.FactionID != nil {
			factionIDs = append(factionIDs, *sys.Claim.FactionID)
		}
	}
	factionNames := s.names.FactionNames(ctx, factionIDs)
	for i := range out {
		if out[i].Claim.FactionID != nil {
			out[i].Claim.FactionName = factionNames[*out[i].Claim.FactionID]
		}
	}

	return SystemsOutput{Systems: out}, nil
}
