// Package route answers questions about getting around New Eden: the route
// between two solar systems that ESI computes. Its operations are exposed by
// the MCP server and the CLI through operation.Operation.
package route

import (
	"context"
	"fmt"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"

	"github.com/rusher2004/new-eden-agent-toolkit/operation"
)

// publicESI is the public ESI call Service makes.
type publicESI interface {
	Route(ctx context.Context, originSystemID, destinationSystemID int64, avoidSystems []int64, connections []esiapi.RouteConnection, preference *string, securityPenalty *int64) ([]int64, error)
}

// systemNames resolves system IDs to names for the additive *Name fields.
type systemNames interface {
	SystemNames(ctx context.Context, ids []int64) map[int64]string
}

// Service holds the route operations.
type Service struct {
	openPublic func() publicESI
	names      systemNames
}

// New returns a Service. openPublic builds a public ESI client and names
// resolves system names. It is generic so callers outside the package can
// pass concrete values without naming the unexported interfaces.
func New[P publicESI, N systemNames](openPublic func() P, names N) *Service {
	return &Service{
		openPublic: func() publicESI { return openPublic() },
		names:      names,
	}
}

// Operations wraps each method as an operation.Operation.
func (s *Service) Operations() []operation.Operation {
	return []operation.Operation{
		operation.New("get_route",
			"Compute a route between two solar systems, optionally avoiding systems or adding extra connections (public data, no character required).",
			operation.Read, s.Get),
	}
}

// --- get_route (public) ---

// RouteConnectionInput is one extra one-way connection between two systems.
type RouteConnectionInput struct {
	From int64 `json:"from" jsonschema:"the origin system ID of this one-way connection"`
	To   int64 `json:"to" jsonschema:"the destination system ID of this one-way connection"`
}

// GetRouteInput is get_route's input.
type GetRouteInput struct {
	OriginSystemID      int64                  `json:"originSystemId" jsonschema:"the origin solar system ID"`
	DestinationSystemID int64                  `json:"destinationSystemId" jsonschema:"the destination solar system ID"`
	AvoidSystems        []int64                `json:"avoidSystems,omitempty" jsonschema:"solar system IDs to avoid; omit for no restriction"`
	Connections         []RouteConnectionInput `json:"connections,omitempty" jsonschema:"additional one-way connections (e.g. jump bridges) between systems; omit for none"`
	Preference          *string                `json:"preference,omitempty" jsonschema:"route preference: Shorter, Safer or LessSecure, spelled exactly so; omit for ESI's default (Shorter)"`
	SecurityPenalty     *int64                 `json:"securityPenalty,omitempty" jsonschema:"strictness of the security preference; omit for ESI's default"`
}

// GetRouteOutput is get_route's result.
type GetRouteOutput struct {
	OriginSystemID        int64    `json:"originSystemId"`
	OriginSystemName      string   `json:"originSystemName,omitempty"`
	DestinationSystemID   int64    `json:"destinationSystemId"`
	DestinationSystemName string   `json:"destinationSystemName,omitempty"`
	Route                 []int64  `json:"route"`
	RouteNames            []string `json:"routeNames,omitempty"`
}

// Get computes the route between two systems through ESI and names each system
// on it.
func (s *Service) Get(ctx context.Context, in GetRouteInput) (GetRouteOutput, error) {
	esiConnections := make([]esiapi.RouteConnection, len(in.Connections))
	for i, c := range in.Connections {
		esiConnections[i] = esiapi.RouteConnection{From: c.From, To: c.To}
	}
	route, err := s.openPublic().Route(ctx, in.OriginSystemID, in.DestinationSystemID, in.AvoidSystems, esiConnections, in.Preference, in.SecurityPenalty)
	if err != nil {
		return GetRouteOutput{}, fmt.Errorf("get route: %w", err)
	}

	// ESI's route response always includes origin/destination as its first/last elements, so
	// names already covers both -- no second lookup needed.
	names := s.names.SystemNames(ctx, route)
	routeNames := make([]string, len(route))
	var resolved bool
	for i, id := range route {
		if name, ok := names[id]; ok {
			routeNames[i] = name
			resolved = true
		}
	}
	if !resolved {
		routeNames = nil
	}

	return GetRouteOutput{
		OriginSystemID: in.OriginSystemID, OriginSystemName: names[in.OriginSystemID],
		DestinationSystemID: in.DestinationSystemID, DestinationSystemName: names[in.DestinationSystemID],
		Route: route, RouteNames: routeNames,
	}, nil
}
