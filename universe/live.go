package universe

import (
	"context"
	"fmt"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"

	"github.com/rusher2004/new-eden-agent-toolkit/operation"
)

// The tools in this file are ESI-direct: they resolve live, non-cacheable data
// (activity counters over the last hour, arbitrary names and IDs), so they
// never read the SDE.

// --- list_universe_system_jumps ---

type SystemJumps struct {
	SystemID  int64 `json:"systemId"`
	ShipJumps int64 `json:"shipJumps"`
}

type ListSystemJumpsInput struct{}
type ListSystemJumpsOutput struct {
	SystemJumps []SystemJumps `json:"systemJumps"`
}

// SystemJumps lists ship jump activity per solar system over the last hour.
func (s *Service) SystemJumps(ctx context.Context, _ ListSystemJumpsInput) (ListSystemJumpsOutput, error) {
	jumps, err := s.open().UniverseSystemJumps(ctx)
	if err != nil {
		return ListSystemJumpsOutput{}, fmt.Errorf("list universe system jumps: %w", err)
	}
	out := make([]SystemJumps, len(jumps))
	for i, j := range jumps {
		out[i] = SystemJumps{SystemID: j.SystemId, ShipJumps: j.ShipJumps}
	}
	return ListSystemJumpsOutput{SystemJumps: out}, nil
}

// --- list_universe_system_kills ---

type SystemKills struct {
	SystemID  int64 `json:"systemId"`
	NPCKills  int64 `json:"npcKills"`
	PodKills  int64 `json:"podKills"`
	ShipKills int64 `json:"shipKills"`
}

// systemKillsESI is the public ESI call list_universe_system_kills makes;
// route planning reads recent kills through ListSystemKills too.
type systemKillsESI interface {
	UniverseSystemKills(ctx context.Context) ([]esiapi.UniverseSystemKillsGetInner, error)
}

// ListSystemKills reads NPC, pod and ship kills per solar system over the last
// hour. It returns ESI's error as it is; callers word it.
func ListSystemKills(ctx context.Context, client systemKillsESI) ([]SystemKills, error) {
	kills, err := client.UniverseSystemKills(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]SystemKills, len(kills))
	for i, k := range kills {
		out[i] = SystemKills{SystemID: k.SystemId, NPCKills: k.NpcKills, PodKills: k.PodKills, ShipKills: k.ShipKills}
	}
	return out, nil
}

type ListSystemKillsInput struct{}
type ListSystemKillsOutput struct {
	SystemKills []SystemKills `json:"systemKills"`
}

// SystemKills lists NPC, pod and ship kill activity per solar system over the
// last hour.
func (s *Service) SystemKills(ctx context.Context, _ ListSystemKillsInput) (ListSystemKillsOutput, error) {
	kills, err := ListSystemKills(ctx, s.open())
	if err != nil {
		return ListSystemKillsOutput{}, fmt.Errorf("list universe system kills: %w", err)
	}
	return ListSystemKillsOutput{SystemKills: kills}, nil
}

// --- resolve_universe_ids ---

// IDNamePair flattens ESI's UniverseIdsPost category-item shape -- all 10 categories
// (agents, alliances, characters, constellations, corporations, factions, inventory_types,
// regions, stations, systems) use this identical {id, name} shape, verified individually from
// generated source for every one of the 10 inner types.
type IDNamePair struct {
	ID   *int64  `json:"id,omitempty"`
	Name *string `json:"name,omitempty"`
}

type ResolveIDsOutput struct {
	Agents         []IDNamePair `json:"agents,omitempty"`
	Alliances      []IDNamePair `json:"alliances,omitempty"`
	Characters     []IDNamePair `json:"characters,omitempty"`
	Constellations []IDNamePair `json:"constellations,omitempty"`
	Corporations   []IDNamePair `json:"corporations,omitempty"`
	Factions       []IDNamePair `json:"factions,omitempty"`
	InventoryTypes []IDNamePair `json:"inventoryTypes,omitempty"`
	Regions        []IDNamePair `json:"regions,omitempty"`
	Stations       []IDNamePair `json:"stations,omitempty"`
	Systems        []IDNamePair `json:"systems,omitempty"`
}

type ResolveIDsInput struct {
	Names []string `json:"names" jsonschema:"the names to resolve to IDs, grouped by category in the response"`
}

// ResolveIDs resolves 1 to 500 names to IDs, grouped by category.
func (s *Service) ResolveIDs(ctx context.Context, in ResolveIDsInput) (ResolveIDsOutput, error) {
	// ESI's own documented cap for this endpoint (esi/api/openapi.yaml): 1-500 names.
	// Validate client-side rather than let an out-of-range request reach ESI as an opaque 400.
	if len(in.Names) == 0 {
		return ResolveIDsOutput{}, operation.BadInput(fmt.Errorf("resolve universe ids: names must not be empty"))
	}
	if len(in.Names) > 500 {
		return ResolveIDsOutput{}, operation.BadInput(fmt.Errorf("resolve universe ids: got %d names, ESI accepts at most 500 per request", len(in.Names)))
	}
	result, err := s.open().UniverseIDsByName(ctx, in.Names)
	if err != nil {
		return ResolveIDsOutput{}, fmt.Errorf("resolve universe ids: %w", err)
	}
	out := ResolveIDsOutput{}
	for _, a := range result.Agents {
		out.Agents = append(out.Agents, IDNamePair{ID: a.Id, Name: a.Name})
	}
	for _, a := range result.Alliances {
		out.Alliances = append(out.Alliances, IDNamePair{ID: a.Id, Name: a.Name})
	}
	for _, c := range result.Characters {
		out.Characters = append(out.Characters, IDNamePair{ID: c.Id, Name: c.Name})
	}
	for _, c := range result.Constellations {
		out.Constellations = append(out.Constellations, IDNamePair{ID: c.Id, Name: c.Name})
	}
	for _, c := range result.Corporations {
		out.Corporations = append(out.Corporations, IDNamePair{ID: c.Id, Name: c.Name})
	}
	for _, f := range result.Factions {
		out.Factions = append(out.Factions, IDNamePair{ID: f.Id, Name: f.Name})
	}
	for _, i := range result.InventoryTypes {
		out.InventoryTypes = append(out.InventoryTypes, IDNamePair{ID: i.Id, Name: i.Name})
	}
	for _, r := range result.Regions {
		out.Regions = append(out.Regions, IDNamePair{ID: r.Id, Name: r.Name})
	}
	for _, s := range result.Stations {
		out.Stations = append(out.Stations, IDNamePair{ID: s.Id, Name: s.Name})
	}
	for _, s := range result.Systems {
		out.Systems = append(out.Systems, IDNamePair{ID: s.Id, Name: s.Name})
	}
	return out, nil
}

// --- resolve_universe_names ---

type ResolvedName struct {
	Category string `json:"category"`
	ID       int64  `json:"id"`
	Name     string `json:"name"`
}

// namesESI is the public ESI call resolve_universe_names makes;
// save_structure names a structure's owner through ResolveNames too.
type namesESI interface {
	UniverseNamesByID(ctx context.Context, ids []int64) ([]esiapi.UniverseNamesPostInner, error)
}

// ResolveNames asks ESI for the names and categories of ids. It returns ESI's
// error as it is, and checks no length; the operation checks its own.
func ResolveNames(ctx context.Context, client namesESI, ids []int64) ([]ResolvedName, error) {
	names, err := client.UniverseNamesByID(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make([]ResolvedName, len(names))
	for i, n := range names {
		out[i] = ResolvedName{Category: n.Category, ID: n.Id, Name: n.Name}
	}
	return out, nil
}

type ResolveNamesInput struct {
	IDs []int64 `json:"ids" jsonschema:"the IDs to resolve to names and categories"`
}
type ResolveNamesOutput struct {
	Names []ResolvedName `json:"names"`
}

// ResolveNames resolves 1 to 1000 IDs to their names and categories.
func (s *Service) ResolveNames(ctx context.Context, in ResolveNamesInput) (ResolveNamesOutput, error) {
	// ESI's own documented cap for this endpoint (esi/api/openapi.yaml): 1-1000 IDs.
	// Validate client-side rather than let an out-of-range request reach ESI as an opaque 400.
	if len(in.IDs) == 0 {
		return ResolveNamesOutput{}, operation.BadInput(fmt.Errorf("resolve universe names: ids must not be empty"))
	}
	if len(in.IDs) > 1000 {
		return ResolveNamesOutput{}, operation.BadInput(fmt.Errorf("resolve universe names: got %d ids, ESI accepts at most 1000 per request", len(in.IDs)))
	}
	names, err := ResolveNames(ctx, s.open(), in.IDs)
	if err != nil {
		return ResolveNamesOutput{}, fmt.Errorf("resolve universe names: %w", err)
	}
	return ResolveNamesOutput{Names: names}, nil
}
