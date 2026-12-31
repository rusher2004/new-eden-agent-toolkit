// Package incursion answers questions about Sansha incursions: the ones
// currently active, with their constellations, staging and infested systems.
// It is public data, so no operation needs a logged-in character. Its
// operations are exposed by the MCP server and the CLI through
// operation.Operation.
package incursion

import (
	"context"
	"fmt"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"

	"github.com/rusher2004/new-eden-agent-toolkit/operation"
)

// publicESI is the public ESI call Service makes.
type publicESI interface {
	Incursions(ctx context.Context) ([]esiapi.IncursionsGetInner, error)
}

// placeNames resolves constellation, faction and system IDs to names for the
// additive *Name fields.
type placeNames interface {
	ConstellationNames(ctx context.Context, ids []int64) map[int64]string
	FactionNames(ctx context.Context, ids []int64) map[int64]string
	SystemNames(ctx context.Context, ids []int64) map[int64]string
}

// Service holds the incursion operations.
type Service struct {
	openPublic func() publicESI
	names      placeNames
}

// New returns a Service. openPublic builds a public ESI client and names
// resolves constellation, faction and system names. It is generic so callers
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
		operation.New("list_incursions",
			"List every currently active incursion (public data, no character required).",
			operation.Read, s.List),
	}
}

// --- list_incursions (public, no input) ---

type Incursion struct {
	ConstellationID          int64    `json:"constellationId"`
	ConstellationName        string   `json:"constellationName,omitempty"`
	FactionID                int64    `json:"factionId"`
	FactionName              string   `json:"factionName,omitempty"`
	HasBoss                  bool     `json:"hasBoss"`
	InfestedSolarSystemIDs   []int64  `json:"infestedSolarSystemIds"`
	InfestedSolarSystemNames []string `json:"infestedSolarSystemNames,omitempty"`
	Influence                float64  `json:"influence"`
	StagingSolarSystemID     int64    `json:"stagingSolarSystemId"`
	StagingSolarSystemName   string   `json:"stagingSolarSystemName,omitempty"`
	State                    string   `json:"state"`
	Type                     string   `json:"type"`
}

type ListInput struct{}
type ListOutput struct {
	Incursions []Incursion `json:"incursions"`
}

// List lists every active incursion, naming each one's constellation, faction,
// staging system and infested systems. A name the SDE lacks stays empty rather
// than failing the call; infested system names are left out altogether when
// none of them resolves.
func (s *Service) List(ctx context.Context, _ ListInput) (ListOutput, error) {
	raw, err := s.openPublic().Incursions(ctx)
	if err != nil {
		return ListOutput{}, fmt.Errorf("list incursions: %w", err)
	}
	incursions := make([]Incursion, len(raw))
	for i, inc := range raw {
		incursions[i] = Incursion{
			ConstellationID: inc.ConstellationId, FactionID: inc.FactionId, HasBoss: inc.HasBoss,
			InfestedSolarSystemIDs: inc.InfestedSolarSystems, Influence: inc.Influence,
			StagingSolarSystemID: inc.StagingSolarSystemId, State: inc.State, Type: inc.Type,
		}
	}

	var constellationIDs, systemIDs, factionIDs []int64
	for _, inc := range incursions {
		constellationIDs = append(constellationIDs, inc.ConstellationID)
		factionIDs = append(factionIDs, inc.FactionID)
		systemIDs = append(systemIDs, inc.StagingSolarSystemID)
		systemIDs = append(systemIDs, inc.InfestedSolarSystemIDs...)
	}
	constellationNames := s.names.ConstellationNames(ctx, constellationIDs)
	factionNames := s.names.FactionNames(ctx, factionIDs)
	systemNames := s.names.SystemNames(ctx, systemIDs)
	for i := range incursions {
		incursions[i].ConstellationName = constellationNames[incursions[i].ConstellationID]
		incursions[i].FactionName = factionNames[incursions[i].FactionID]
		incursions[i].StagingSolarSystemName = systemNames[incursions[i].StagingSolarSystemID]
		infestedNames := make([]string, len(incursions[i].InfestedSolarSystemIDs))
		var resolved bool
		for j, id := range incursions[i].InfestedSolarSystemIDs {
			if name, ok := systemNames[id]; ok {
				infestedNames[j] = name
				resolved = true
			}
		}
		if resolved {
			incursions[i].InfestedSolarSystemNames = infestedNames
		}
	}

	return ListOutput{Incursions: incursions}, nil
}
