// Package alliance answers questions about EVE alliances: every alliance in
// the game, one alliance's details, the corporations in it and its icons. All
// of it is public data, so no operation needs a logged-in character. Its
// operations are exposed by the MCP server and the CLI through
// operation.Operation.
package alliance

import (
	"context"
	"fmt"
	"time"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"

	"github.com/rusher2004/new-eden-agent-toolkit/operation"
)

// publicESI is the public ESI calls Service makes.
type publicESI interface {
	Alliances(ctx context.Context) ([]int64, error)
	AllianceDetail(ctx context.Context, allianceID int64) (*esiapi.AlliancesDetail, error)
	AllianceCorporations(ctx context.Context, allianceID int64) ([]int64, error)
	AllianceIcons(ctx context.Context, allianceID int64) (*esiapi.AlliancesAllianceIdIconsGet, error)
}

// factionNames resolves faction IDs to names for the additive FactionName
// field.
type factionNames interface {
	FactionNames(ctx context.Context, ids []int64) map[int64]string
}

// Service holds the alliance operations.
type Service struct {
	openPublic func() publicESI
	names      factionNames
}

// New returns a Service. openPublic builds a public ESI client and names
// resolves faction names. It is generic so callers outside the package can
// pass concrete values without naming the unexported interfaces.
func New[P publicESI, N factionNames](openPublic func() P, names N) *Service {
	return &Service{
		openPublic: func() publicESI { return openPublic() },
		names:      names,
	}
}

// Operations wraps each method as an operation.Operation.
func (s *Service) Operations() []operation.Operation {
	return []operation.Operation{
		operation.New("list_alliances",
			"List every alliance ID currently in EVE Online (public data, no character required).",
			operation.Read, s.List),
		operation.New("get_alliance",
			"Get an alliance's name, ticker, founding info, and executor corporation (public data, no character required).",
			operation.Read, s.Get),
		operation.New("list_alliance_corporations",
			"List the corporation IDs currently in an alliance (public data, no character required).",
			operation.Read, s.Corporations),
		operation.New("get_alliance_icons",
			"Get an alliance's icon URLs (public data, no character required).",
			operation.Read, s.Icons),
	}
}

// --- list_alliances ---

// ListInput takes no fields at all: the endpoint is fully public and returns
// every alliance ID in the game.
type ListInput struct{}

type ListOutput struct {
	AllianceIDs []int64 `json:"allianceIds"`
}

// List lists every alliance ID in the game.
func (s *Service) List(ctx context.Context, _ ListInput) (ListOutput, error) {
	ids, err := s.openPublic().Alliances(ctx)
	if err != nil {
		return ListOutput{}, fmt.Errorf("list alliances: %w", err)
	}
	return ListOutput{AllianceIDs: ids}, nil
}

// --- get_alliance ---

type GetInput struct {
	AllianceID int64 `json:"allianceId" jsonschema:"the alliance ID to look up"`
}

type GetOutput struct {
	AllianceID            int64     `json:"allianceId"`
	Name                  string    `json:"name"`
	Ticker                string    `json:"ticker"`
	CreatorID             int64     `json:"creatorId"`
	CreatorCorporationID  int64     `json:"creatorCorporationId"`
	DateFounded           time.Time `json:"dateFounded"`
	ExecutorCorporationID *int64    `json:"executorCorporationId,omitempty"`
	FactionID             *int64    `json:"factionId,omitempty"`
	FactionName           string    `json:"factionName,omitempty"`
}

// Get returns an alliance's details, naming its faction. A faction the SDE
// lacks leaves FactionName empty rather than failing the call.
func (s *Service) Get(ctx context.Context, in GetInput) (GetOutput, error) {
	detail, err := s.openPublic().AllianceDetail(ctx, in.AllianceID)
	if err != nil {
		return GetOutput{}, fmt.Errorf("get alliance detail: %w", err)
	}
	out := GetOutput{
		AllianceID:            in.AllianceID,
		Name:                  detail.Name,
		Ticker:                detail.Ticker,
		CreatorID:             detail.CreatorId,
		CreatorCorporationID:  detail.CreatorCorporationId,
		DateFounded:           detail.DateFounded,
		ExecutorCorporationID: detail.ExecutorCorporationId,
		FactionID:             detail.FactionId,
	}
	if out.FactionID != nil {
		out.FactionName = s.names.FactionNames(ctx, []int64{*out.FactionID})[*out.FactionID]
	}
	return out, nil
}

// --- list_alliance_corporations ---

type CorporationsInput struct {
	AllianceID int64 `json:"allianceId" jsonschema:"the alliance ID to look up"`
}

type CorporationsOutput struct {
	AllianceID     int64   `json:"allianceId"`
	CorporationIDs []int64 `json:"corporationIds"`
}

// Corporations lists the corporation IDs in an alliance.
func (s *Service) Corporations(ctx context.Context, in CorporationsInput) (CorporationsOutput, error) {
	ids, err := s.openPublic().AllianceCorporations(ctx, in.AllianceID)
	if err != nil {
		return CorporationsOutput{}, fmt.Errorf("list alliance corporations: %w", err)
	}
	return CorporationsOutput{AllianceID: in.AllianceID, CorporationIDs: ids}, nil
}

// --- get_alliance_icons ---

type IconsInput struct {
	AllianceID int64 `json:"allianceId" jsonschema:"the alliance ID to look up"`
}

type IconsOutput struct {
	AllianceID int64   `json:"allianceId"`
	Px128x128  *string `json:"px128x128,omitempty"`
	Px64x64    *string `json:"px64x64,omitempty"`
}

// Icons returns an alliance's icon URLs.
func (s *Service) Icons(ctx context.Context, in IconsInput) (IconsOutput, error) {
	icons, err := s.openPublic().AllianceIcons(ctx, in.AllianceID)
	if err != nil {
		return IconsOutput{}, fmt.Errorf("get alliance icons: %w", err)
	}
	return IconsOutput{AllianceID: in.AllianceID, Px128x128: icons.Px128x128, Px64x64: icons.Px64x64}, nil
}
