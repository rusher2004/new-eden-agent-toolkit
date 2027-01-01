// Package factionwarfare answers questions about faction warfare: a
// character's or corporation's standing in it, every faction's stats, the
// leaderboards, which faction holds each system, and which factions are at
// war. Its operations are exposed by the MCP server and the CLI through
// operation.Operation.
package factionwarfare

import (
	"context"
	"fmt"
	"time"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"

	"github.com/rusher2004/new-eden-agent-toolkit/character"
	"github.com/rusher2004/new-eden-agent-toolkit/config"
	"github.com/rusher2004/new-eden-agent-toolkit/operation"
)

// characterESI is the ESI calls the two private stats operations make.
type characterESI interface {
	CharacterFwStats(ctx context.Context) (*esiapi.CharactersCharacterIdFwStatsGet, error)
	CorporationFwStats(ctx context.Context, corporationID int64) (*esiapi.CorporationsCorporationIdFwStatsGet, error)
}

// publicESI is the public ESI calls the other operations make.
type publicESI interface {
	FwLeaderboards(ctx context.Context) (*esiapi.FwLeaderboardsGet, error)
	FwCharacterLeaderboards(ctx context.Context) (*esiapi.FwLeaderboardsCharactersGet, error)
	FwCorporationLeaderboards(ctx context.Context) (*esiapi.FwLeaderboardsCorporationsGet, error)
	FwStats(ctx context.Context) ([]esiapi.FwStatsGetInner, error)
	FwSystems(ctx context.Context) ([]esiapi.FwSystemsGetInner, error)
	FwWars(ctx context.Context) ([]esiapi.FwWarsGetInner, error)
}

// loader is the config call the logged-in check makes. *config.Store
// satisfies it.
type loader interface {
	Load() (config.Config, error)
}

// namer resolves faction and solar system IDs to names for the additive name
// fields.
type namer interface {
	FactionNames(ctx context.Context, ids []int64) map[int64]string
	SystemNames(ctx context.Context, ids []int64) map[int64]string
}

// Service holds the faction warfare operations.
type Service struct {
	openCharacter func(ctx context.Context, characterID int32) (characterESI, error)
	openPublic    func() publicESI
	characters    loader
	names         namer
}

// New returns a Service. openCharacter builds a character's ESI client,
// openPublic a public one, characters is the logged-in character registry and
// names resolves faction and system names. It is generic so callers outside
// the package can pass concrete values without naming the unexported
// interfaces.
func New[C characterESI, P publicESI, L loader, N namer](
	openCharacter func(ctx context.Context, characterID int32) (C, error),
	openPublic func() P, characters L, names N,
) *Service {
	return &Service{
		openCharacter: func(ctx context.Context, characterID int32) (characterESI, error) {
			c, err := openCharacter(ctx, characterID)
			if err != nil {
				// Untyped nil: a typed nil C inside characterESI would compare non-nil.
				return nil, err
			}
			return c, nil
		},
		openPublic: func() publicESI { return openPublic() },
		characters: characters,
		names:      names,
	}
}

// Operations wraps each method as an operation.Operation.
func (s *Service) Operations() []operation.Operation {
	return []operation.Operation{
		operation.New("get_character_fw_stats",
			"Get a logged-in EVE Online character's faction warfare stats.",
			operation.Read, s.CharacterStats),
		operation.New("get_corporation_fw_stats",
			"Get a corporation's faction warfare stats, using a logged-in character's roles to authorize.",
			operation.Read, s.CorporationStats),
		operation.New("get_fw_leaderboards",
			"Get the top faction rankings by kills and victory points (public data, no character required).",
			operation.Read, s.Leaderboards),
		operation.New("get_fw_character_leaderboards",
			"Get the top pilot rankings by kills and victory points (public data, no character required).",
			operation.Read, s.CharacterLeaderboards),
		operation.New("get_fw_corporation_leaderboards",
			"Get the top corporation rankings by kills and victory points (public data, no character required).",
			operation.Read, s.CorporationLeaderboards),
		operation.New("list_fw_stats",
			"List every faction's faction warfare stats (public data, no character required).",
			operation.Read, s.FactionStats),
		operation.New("list_fw_systems",
			"List every solar system's faction warfare occupation/contest state (public data, no character required).",
			operation.Read, s.Systems),
		operation.New("list_fw_wars",
			"List every faction warfare declaration (public data, no character required).",
			operation.Read, s.Wars),
	}
}

// KillsOrPointsStats is the shared {last_week, total, yesterday} shape used by every FW
// endpoint's Kills/VictoryPoints sub-fields (character, corporation, and per-faction stats) --
// 6 distinct generated Go types collapse to this one identical shape, verified from source.
type KillsOrPointsStats struct {
	LastWeek  int64 `json:"lastWeek"`
	Total     int64 `json:"total"`
	Yesterday int64 `json:"yesterday"`
}

// factionName returns the name of the one faction a stats result names, or
// "" when it names none or the lookup misses.
func (s *Service) factionName(ctx context.Context, id *int64) string {
	if id == nil {
		return ""
	}
	return s.names.FactionNames(ctx, []int64{*id})[*id]
}

// --- get_character_fw_stats (private) ---

type CharacterStatsInput struct {
	CharacterID int32 `json:"characterId" jsonschema:"the character ID to check"`
}
type CharacterStatsOutput struct {
	CharacterID   int32              `json:"characterId"`
	CurrentRank   *int64             `json:"currentRank,omitempty"`
	HighestRank   *int64             `json:"highestRank,omitempty"`
	FactionID     *int64             `json:"factionId,omitempty"`
	FactionName   string             `json:"factionName,omitempty"`
	EnlistedOn    *time.Time         `json:"enlistedOn,omitempty"`
	Kills         KillsOrPointsStats `json:"kills"`
	VictoryPoints KillsOrPointsStats `json:"victoryPoints"`
}

// CharacterStats returns a logged-in character's faction warfare stats. An
// unknown character fails with character.ErrNotFound before any ESI client is
// opened.
func (s *Service) CharacterStats(ctx context.Context, in CharacterStatsInput) (CharacterStatsOutput, error) {
	client, err := character.Open(ctx, s.characters, s.openCharacter, in.CharacterID, "get character fw stats")
	if err != nil {
		return CharacterStatsOutput{}, err
	}
	stats, err := client.CharacterFwStats(ctx)
	if err != nil {
		return CharacterStatsOutput{}, fmt.Errorf("get character fw stats: %w", err)
	}
	return CharacterStatsOutput{
		CharacterID: in.CharacterID, CurrentRank: stats.CurrentRank, HighestRank: stats.HighestRank,
		FactionID: stats.FactionId, FactionName: s.factionName(ctx, stats.FactionId), EnlistedOn: stats.EnlistedOn,
		Kills:         KillsOrPointsStats{LastWeek: stats.Kills.LastWeek, Total: stats.Kills.Total, Yesterday: stats.Kills.Yesterday},
		VictoryPoints: KillsOrPointsStats{LastWeek: stats.VictoryPoints.LastWeek, Total: stats.VictoryPoints.Total, Yesterday: stats.VictoryPoints.Yesterday},
	}, nil
}

// --- get_corporation_fw_stats (private) ---

type CorporationStatsInput struct {
	CharacterID   int32 `json:"characterId" jsonschema:"the character ID to check"`
	CorporationID int64 `json:"corporationId" jsonschema:"the corporation ID to look up"`
}
type CorporationStatsOutput struct {
	CharacterID   int32              `json:"characterId"`
	CorporationID int64              `json:"corporationId"`
	FactionID     *int64             `json:"factionId,omitempty"`
	FactionName   string             `json:"factionName,omitempty"`
	Pilots        *int64             `json:"pilots,omitempty"`
	EnlistedOn    *time.Time         `json:"enlistedOn,omitempty"`
	Kills         KillsOrPointsStats `json:"kills"`
	VictoryPoints KillsOrPointsStats `json:"victoryPoints"`
}

// CorporationStats returns a corporation's faction warfare stats, read as the
// given logged-in character. An unknown character fails with
// character.ErrNotFound before any ESI client is opened.
func (s *Service) CorporationStats(ctx context.Context, in CorporationStatsInput) (CorporationStatsOutput, error) {
	client, err := character.Open(ctx, s.characters, s.openCharacter, in.CharacterID, "get corporation fw stats")
	if err != nil {
		return CorporationStatsOutput{}, err
	}
	stats, err := client.CorporationFwStats(ctx, in.CorporationID)
	if err != nil {
		return CorporationStatsOutput{}, fmt.Errorf("get corporation fw stats: %w", err)
	}
	return CorporationStatsOutput{
		CharacterID: in.CharacterID, CorporationID: in.CorporationID, FactionID: stats.FactionId, FactionName: s.factionName(ctx, stats.FactionId),
		Pilots: stats.Pilots, EnlistedOn: stats.EnlistedOn,
		Kills:         KillsOrPointsStats{LastWeek: stats.Kills.LastWeek, Total: stats.Kills.Total, Yesterday: stats.Kills.Yesterday},
		VictoryPoints: KillsOrPointsStats{LastWeek: stats.VictoryPoints.LastWeek, Total: stats.VictoryPoints.Total, Yesterday: stats.VictoryPoints.Yesterday},
	}, nil
}

// mapAll converts each element of in with f, keeping an empty slice (not
// nil) for no elements so the JSON is [] and never null.
func mapAll[T, E any](in []T, f func(T) E) []E {
	out := make([]E, len(in))
	for i, v := range in {
		out[i] = f(v)
	}
	return out
}

// --- get_fw_leaderboards (public, no input) ---

type LeaderboardFactionEntry struct {
	FactionID   *int64 `json:"factionId,omitempty"`
	FactionName string `json:"factionName,omitempty"`
	Amount      *int64 `json:"amount,omitempty"`
}
type FactionLeaderboardMetric struct {
	ActiveTotal []LeaderboardFactionEntry `json:"activeTotal"`
	LastWeek    []LeaderboardFactionEntry `json:"lastWeek"`
	Yesterday   []LeaderboardFactionEntry `json:"yesterday"`
}

type LeaderboardsInput struct{}
type LeaderboardsOutput struct {
	Kills         FactionLeaderboardMetric `json:"kills"`
	VictoryPoints FactionLeaderboardMetric `json:"victoryPoints"`
}

// Leaderboards returns the top faction rankings, naming each faction with one
// combined lookup across all six rankings.
func (s *Service) Leaderboards(ctx context.Context, _ LeaderboardsInput) (LeaderboardsOutput, error) {
	lb, err := s.openPublic().FwLeaderboards(ctx)
	if err != nil {
		return LeaderboardsOutput{}, fmt.Errorf("get fw leaderboards: %w", err)
	}
	out := LeaderboardsOutput{
		Kills: FactionLeaderboardMetric{
			ActiveTotal: mapAll(lb.Kills.ActiveTotal, func(v esiapi.FwLeaderboardsGetKillsActiveTotalInner) LeaderboardFactionEntry {
				return LeaderboardFactionEntry{FactionID: v.FactionId, Amount: v.Amount}
			}),
			LastWeek: mapAll(lb.Kills.LastWeek, func(v esiapi.FwLeaderboardsGetKillsLastWeekInner) LeaderboardFactionEntry {
				return LeaderboardFactionEntry{FactionID: v.FactionId, Amount: v.Amount}
			}),
			Yesterday: mapAll(lb.Kills.Yesterday, func(v esiapi.FwLeaderboardsGetKillsYesterdayInner) LeaderboardFactionEntry {
				return LeaderboardFactionEntry{FactionID: v.FactionId, Amount: v.Amount}
			}),
		},
		VictoryPoints: FactionLeaderboardMetric{
			ActiveTotal: mapAll(lb.VictoryPoints.ActiveTotal, func(v esiapi.FwLeaderboardsGetVictoryPointsActiveTotalInner) LeaderboardFactionEntry {
				return LeaderboardFactionEntry{FactionID: v.FactionId, Amount: v.Amount}
			}),
			LastWeek: mapAll(lb.VictoryPoints.LastWeek, func(v esiapi.FwLeaderboardsGetVictoryPointsLastWeekInner) LeaderboardFactionEntry {
				return LeaderboardFactionEntry{FactionID: v.FactionId, Amount: v.Amount}
			}),
			Yesterday: mapAll(lb.VictoryPoints.Yesterday, func(v esiapi.FwLeaderboardsGetVictoryPointsYesterdayInner) LeaderboardFactionEntry {
				return LeaderboardFactionEntry{FactionID: v.FactionId, Amount: v.Amount}
			}),
		},
	}
	groups := [][]LeaderboardFactionEntry{
		out.Kills.ActiveTotal, out.Kills.LastWeek, out.Kills.Yesterday,
		out.VictoryPoints.ActiveTotal, out.VictoryPoints.LastWeek, out.VictoryPoints.Yesterday,
	}
	var factionIDs []int64
	for _, group := range groups {
		for _, e := range group {
			if e.FactionID != nil {
				factionIDs = append(factionIDs, *e.FactionID)
			}
		}
	}
	factionNames := s.names.FactionNames(ctx, factionIDs)
	for _, group := range groups {
		for i := range group {
			if group[i].FactionID != nil {
				group[i].FactionName = factionNames[*group[i].FactionID]
			}
		}
	}
	return out, nil
}

// --- get_fw_character_leaderboards (public, no input) ---

type LeaderboardCharacterEntry struct {
	CharacterID *int64 `json:"characterId,omitempty"`
	Amount      *int64 `json:"amount,omitempty"`
}
type CharacterLeaderboardMetric struct {
	ActiveTotal []LeaderboardCharacterEntry `json:"activeTotal"`
	LastWeek    []LeaderboardCharacterEntry `json:"lastWeek"`
	Yesterday   []LeaderboardCharacterEntry `json:"yesterday"`
}

type CharacterLeaderboardsInput struct{}
type CharacterLeaderboardsOutput struct {
	Kills         CharacterLeaderboardMetric `json:"kills"`
	VictoryPoints CharacterLeaderboardMetric `json:"victoryPoints"`
}

// CharacterLeaderboards returns the top pilot rankings.
func (s *Service) CharacterLeaderboards(ctx context.Context, _ CharacterLeaderboardsInput) (CharacterLeaderboardsOutput, error) {
	lb, err := s.openPublic().FwCharacterLeaderboards(ctx)
	if err != nil {
		return CharacterLeaderboardsOutput{}, fmt.Errorf("get fw character leaderboards: %w", err)
	}
	return CharacterLeaderboardsOutput{
		Kills: CharacterLeaderboardMetric{
			ActiveTotal: mapAll(lb.Kills.ActiveTotal, func(v esiapi.FwLeaderboardsCharactersGetKillsActiveTotalInner) LeaderboardCharacterEntry {
				return LeaderboardCharacterEntry{CharacterID: v.CharacterId, Amount: v.Amount}
			}),
			LastWeek: mapAll(lb.Kills.LastWeek, func(v esiapi.FwLeaderboardsCharactersGetKillsLastWeekInner) LeaderboardCharacterEntry {
				return LeaderboardCharacterEntry{CharacterID: v.CharacterId, Amount: v.Amount}
			}),
			Yesterday: mapAll(lb.Kills.Yesterday, func(v esiapi.FwLeaderboardsCharactersGetKillsYesterdayInner) LeaderboardCharacterEntry {
				return LeaderboardCharacterEntry{CharacterID: v.CharacterId, Amount: v.Amount}
			}),
		},
		VictoryPoints: CharacterLeaderboardMetric{
			ActiveTotal: mapAll(lb.VictoryPoints.ActiveTotal, func(v esiapi.FwLeaderboardsCharactersGetVictoryPointsActiveTotalInner) LeaderboardCharacterEntry {
				return LeaderboardCharacterEntry{CharacterID: v.CharacterId, Amount: v.Amount}
			}),
			LastWeek: mapAll(lb.VictoryPoints.LastWeek, func(v esiapi.FwLeaderboardsCharactersGetVictoryPointsLastWeekInner) LeaderboardCharacterEntry {
				return LeaderboardCharacterEntry{CharacterID: v.CharacterId, Amount: v.Amount}
			}),
			Yesterday: mapAll(lb.VictoryPoints.Yesterday, func(v esiapi.FwLeaderboardsCharactersGetVictoryPointsYesterdayInner) LeaderboardCharacterEntry {
				return LeaderboardCharacterEntry{CharacterID: v.CharacterId, Amount: v.Amount}
			}),
		},
	}, nil
}

// --- get_fw_corporation_leaderboards (public, no input) ---

type LeaderboardCorporationEntry struct {
	CorporationID *int64 `json:"corporationId,omitempty"`
	Amount        *int64 `json:"amount,omitempty"`
}
type CorporationLeaderboardMetric struct {
	ActiveTotal []LeaderboardCorporationEntry `json:"activeTotal"`
	LastWeek    []LeaderboardCorporationEntry `json:"lastWeek"`
	Yesterday   []LeaderboardCorporationEntry `json:"yesterday"`
}

type CorporationLeaderboardsInput struct{}
type CorporationLeaderboardsOutput struct {
	Kills         CorporationLeaderboardMetric `json:"kills"`
	VictoryPoints CorporationLeaderboardMetric `json:"victoryPoints"`
}

// CorporationLeaderboards returns the top corporation rankings.
func (s *Service) CorporationLeaderboards(ctx context.Context, _ CorporationLeaderboardsInput) (CorporationLeaderboardsOutput, error) {
	lb, err := s.openPublic().FwCorporationLeaderboards(ctx)
	if err != nil {
		return CorporationLeaderboardsOutput{}, fmt.Errorf("get fw corporation leaderboards: %w", err)
	}
	return CorporationLeaderboardsOutput{
		Kills: CorporationLeaderboardMetric{
			ActiveTotal: mapAll(lb.Kills.ActiveTotal, func(v esiapi.FwLeaderboardsCorporationsGetKillsActiveTotalInner) LeaderboardCorporationEntry {
				return LeaderboardCorporationEntry{CorporationID: v.CorporationId, Amount: v.Amount}
			}),
			LastWeek: mapAll(lb.Kills.LastWeek, func(v esiapi.FwLeaderboardsCorporationsGetKillsLastWeekInner) LeaderboardCorporationEntry {
				return LeaderboardCorporationEntry{CorporationID: v.CorporationId, Amount: v.Amount}
			}),
			Yesterday: mapAll(lb.Kills.Yesterday, func(v esiapi.FwLeaderboardsCorporationsGetKillsYesterdayInner) LeaderboardCorporationEntry {
				return LeaderboardCorporationEntry{CorporationID: v.CorporationId, Amount: v.Amount}
			}),
		},
		VictoryPoints: CorporationLeaderboardMetric{
			ActiveTotal: mapAll(lb.VictoryPoints.ActiveTotal, func(v esiapi.FwLeaderboardsCorporationsGetVictoryPointsActiveTotalInner) LeaderboardCorporationEntry {
				return LeaderboardCorporationEntry{CorporationID: v.CorporationId, Amount: v.Amount}
			}),
			LastWeek: mapAll(lb.VictoryPoints.LastWeek, func(v esiapi.FwLeaderboardsCorporationsGetVictoryPointsLastWeekInner) LeaderboardCorporationEntry {
				return LeaderboardCorporationEntry{CorporationID: v.CorporationId, Amount: v.Amount}
			}),
			Yesterday: mapAll(lb.VictoryPoints.Yesterday, func(v esiapi.FwLeaderboardsCorporationsGetVictoryPointsYesterdayInner) LeaderboardCorporationEntry {
				return LeaderboardCorporationEntry{CorporationID: v.CorporationId, Amount: v.Amount}
			}),
		},
	}, nil
}

// --- list_fw_stats (public, no input) ---

type FwFactionStats struct {
	FactionID         int64              `json:"factionId"`
	FactionName       string             `json:"factionName,omitempty"`
	Pilots            int64              `json:"pilots"`
	SystemsControlled int64              `json:"systemsControlled"`
	Kills             KillsOrPointsStats `json:"kills"`
	VictoryPoints     KillsOrPointsStats `json:"victoryPoints"`
}

type FactionStatsInput struct{}
type FactionStatsOutput struct {
	Stats []FwFactionStats `json:"stats"`
}

// FactionStats lists every faction's faction warfare stats.
func (s *Service) FactionStats(ctx context.Context, _ FactionStatsInput) (FactionStatsOutput, error) {
	stats, err := s.openPublic().FwStats(ctx)
	if err != nil {
		return FactionStatsOutput{}, fmt.Errorf("list fw stats: %w", err)
	}
	out := make([]FwFactionStats, len(stats))
	for i, st := range stats {
		out[i] = FwFactionStats{
			FactionID: st.FactionId, Pilots: st.Pilots, SystemsControlled: st.SystemsControlled,
			Kills:         KillsOrPointsStats{LastWeek: st.Kills.LastWeek, Total: st.Kills.Total, Yesterday: st.Kills.Yesterday},
			VictoryPoints: KillsOrPointsStats{LastWeek: st.VictoryPoints.LastWeek, Total: st.VictoryPoints.Total, Yesterday: st.VictoryPoints.Yesterday},
		}
	}
	factionIDs := make([]int64, len(out))
	for i, st := range out {
		factionIDs[i] = st.FactionID
	}
	factionNames := s.names.FactionNames(ctx, factionIDs)
	for i := range out {
		out[i].FactionName = factionNames[out[i].FactionID]
	}
	return FactionStatsOutput{Stats: out}, nil
}

// --- list_fw_systems (public, no input) ---

type FwSystem struct {
	Contested              string `json:"contested"`
	OccupierFactionID      int64  `json:"occupierFactionId"`
	OccupierFactionName    string `json:"occupierFactionName,omitempty"`
	OwnerFactionID         int64  `json:"ownerFactionId"`
	OwnerFactionName       string `json:"ownerFactionName,omitempty"`
	SolarSystemID          int64  `json:"solarSystemId"`
	SolarSystemName        string `json:"solarSystemName,omitempty"`
	VictoryPoints          int64  `json:"victoryPoints"`
	VictoryPointsThreshold int64  `json:"victoryPointsThreshold"`
}

type SystemsInput struct{}
type SystemsOutput struct {
	Systems []FwSystem `json:"systems"`
}

// Systems lists every solar system's faction warfare occupation and contest
// state.
func (s *Service) Systems(ctx context.Context, _ SystemsInput) (SystemsOutput, error) {
	systems, err := s.openPublic().FwSystems(ctx)
	if err != nil {
		return SystemsOutput{}, fmt.Errorf("list fw systems: %w", err)
	}
	out := make([]FwSystem, len(systems))
	for i, sys := range systems {
		out[i] = FwSystem{
			Contested: sys.Contested, OccupierFactionID: sys.OccupierFactionId, OwnerFactionID: sys.OwnerFactionId,
			SolarSystemID: sys.SolarSystemId, VictoryPoints: sys.VictoryPoints, VictoryPointsThreshold: sys.VictoryPointsThreshold,
		}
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
		factionIDs = append(factionIDs, sys.OccupierFactionID, sys.OwnerFactionID)
	}
	factionNames := s.names.FactionNames(ctx, factionIDs)
	for i := range out {
		out[i].OccupierFactionName = factionNames[out[i].OccupierFactionID]
		out[i].OwnerFactionName = factionNames[out[i].OwnerFactionID]
	}
	return SystemsOutput{Systems: out}, nil
}

// --- list_fw_wars (public, no input) ---

type FwWar struct {
	AgainstID          int64  `json:"againstId"`
	AgainstFactionName string `json:"againstFactionName,omitempty"`
	FactionID          int64  `json:"factionId"`
	FactionName        string `json:"factionName,omitempty"`
}

type WarsInput struct{}
type WarsOutput struct {
	Wars []FwWar `json:"wars"`
}

// Wars lists every faction warfare declaration.
func (s *Service) Wars(ctx context.Context, _ WarsInput) (WarsOutput, error) {
	wars, err := s.openPublic().FwWars(ctx)
	if err != nil {
		return WarsOutput{}, fmt.Errorf("list fw wars: %w", err)
	}
	out := make([]FwWar, len(wars))
	for i, w := range wars {
		out[i] = FwWar{AgainstID: w.AgainstId, FactionID: w.FactionId}
	}
	var factionIDs []int64
	for _, w := range out {
		factionIDs = append(factionIDs, w.AgainstID, w.FactionID)
	}
	factionNames := s.names.FactionNames(ctx, factionIDs)
	for i := range out {
		out[i].AgainstFactionName = factionNames[out[i].AgainstID]
		out[i].FactionName = factionNames[out[i].FactionID]
	}
	return WarsOutput{Wars: out}, nil
}
