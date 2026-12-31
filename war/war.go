// Package war answers questions about wars between corporations and
// alliances: the war IDs, one war's parties and dates, and its killmails. All
// of it is public data, so no operation needs a logged-in character. Its
// operations are exposed by the MCP server and the CLI through
// operation.Operation.
package war

import (
	"context"
	"fmt"
	"time"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"

	"github.com/rusher2004/new-eden-agent-toolkit/operation"
)

// publicESI is the public ESI calls Service makes.
type publicESI interface {
	Wars(ctx context.Context, maxWarID int64) ([]int64, error)
	WarDetail(ctx context.Context, warID int64) (*esiapi.WarsWarIdGet, error)
	WarKillmails(ctx context.Context, warID int64, page int32) ([]esiapi.CharactersCharacterIdKillmailsRecentGetInner, int32, error)
}

// Service holds the war operations.
type Service struct {
	openPublic func() publicESI
}

// New returns a Service. openPublic builds a public ESI client. It is generic
// so callers outside the package can pass a concrete value without naming the
// unexported interface.
func New[P publicESI](openPublic func() P) *Service {
	return &Service{openPublic: func() publicESI { return openPublic() }}
}

// Operations wraps each method as an operation.Operation.
func (s *Service) Operations() []operation.Operation {
	return []operation.Operation{
		operation.New("list_wars",
			"List war IDs, optionally only those older than a given war ID (public data, no character required).",
			operation.Read, s.List),
		operation.New("get_war",
			"Get a war's aggressor/defender/allies, declared/started/retracted/finished times, and mutual/open-for-allies flags (public data, no character required).",
			operation.Read, s.Get),
		operation.New("list_war_killmails",
			"List killmail references for a war, paginated (public data, no character required).",
			operation.Read, s.Killmails),
	}
}

// --- list_wars (public) ---

type ListInput struct {
	MaxWarID int64 `json:"maxWarId,omitempty" jsonschema:"only return wars with an ID less than this; omit to get the most recent wars"`
}
type ListOutput struct {
	WarIDs []int64 `json:"warIds"`
}

// List lists war IDs, optionally only those older than MaxWarID.
func (s *Service) List(ctx context.Context, in ListInput) (ListOutput, error) {
	ids, err := s.openPublic().Wars(ctx, in.MaxWarID)
	if err != nil {
		return ListOutput{}, fmt.Errorf("list wars: %w", err)
	}
	return ListOutput{WarIDs: ids}, nil
}

// --- get_war (public) ---

// WarParty flattens ESI's Aggressor/Defender shapes -- both are the identical
// {allianceId, corporationId, iskDestroyed, shipsKilled} shape.
type WarParty struct {
	AllianceID    *int64  `json:"allianceId,omitempty"`
	CorporationID *int64  `json:"corporationId,omitempty"`
	IskDestroyed  float64 `json:"iskDestroyed"`
	ShipsKilled   int64   `json:"shipsKilled"`
}

type WarAlly struct {
	AllianceID    *int64 `json:"allianceId,omitempty"`
	CorporationID *int64 `json:"corporationId,omitempty"`
}

type War struct {
	WarID         int64      `json:"warId"`
	Aggressor     WarParty   `json:"aggressor"`
	Defender      WarParty   `json:"defender"`
	Allies        []WarAlly  `json:"allies,omitempty"`
	Declared      time.Time  `json:"declared"`
	Finished      *time.Time `json:"finished,omitempty"`
	Mutual        bool       `json:"mutual"`
	OpenForAllies bool       `json:"openForAllies"`
	Retracted     *time.Time `json:"retracted,omitempty"`
	Started       *time.Time `json:"started,omitempty"`
}

type GetInput struct {
	WarID int64 `json:"warId" jsonschema:"the war ID to look up"`
}

// Get returns one war's parties, allies, dates and flags.
func (s *Service) Get(ctx context.Context, in GetInput) (War, error) {
	w, err := s.openPublic().WarDetail(ctx, in.WarID)
	if err != nil {
		return War{}, fmt.Errorf("get war: %w", err)
	}
	out := War{
		WarID: w.Id,
		Aggressor: WarParty{
			AllianceID: w.Aggressor.AllianceId, CorporationID: w.Aggressor.CorporationId,
			IskDestroyed: w.Aggressor.IskDestroyed, ShipsKilled: w.Aggressor.ShipsKilled,
		},
		Defender: WarParty{
			AllianceID: w.Defender.AllianceId, CorporationID: w.Defender.CorporationId,
			IskDestroyed: w.Defender.IskDestroyed, ShipsKilled: w.Defender.ShipsKilled,
		},
		Declared: w.Declared, Finished: w.Finished, Mutual: w.Mutual, OpenForAllies: w.OpenForAllies,
		Retracted: w.Retracted, Started: w.Started,
	}
	if len(w.Allies) > 0 {
		out.Allies = make([]WarAlly, len(w.Allies))
		for i, a := range w.Allies {
			out.Allies[i] = WarAlly{AllianceID: a.AllianceId, CorporationID: a.CorporationId}
		}
	}
	return out, nil
}

// --- list_war_killmails (public, paginated) ---

// KillmailRef is one killmail reference. It has the same JSON as
// killmail.KillmailRef; the war package keeps its own copy rather than import
// another domain package.
type KillmailRef struct {
	KillmailID   int64  `json:"killmailId"`
	KillmailHash string `json:"killmailHash"`
}

type KillmailsInput struct {
	WarID int64 `json:"warId" jsonschema:"the war ID to look up"`
	Page  int32 `json:"page,omitempty" jsonschema:"page number, 1-indexed; omit for page 1"`
}
type KillmailsOutput struct {
	Killmails  []KillmailRef `json:"killmails"`
	Page       int32         `json:"page"`
	TotalPages int32         `json:"totalPages"`
}

// Killmails lists one page of a war's killmail references. The page shown is
// 1 when none (or a non-positive one) was asked for, as ESI answers.
func (s *Service) Killmails(ctx context.Context, in KillmailsInput) (KillmailsOutput, error) {
	refs, totalPages, err := s.openPublic().WarKillmails(ctx, in.WarID, in.Page)
	if err != nil {
		return KillmailsOutput{}, fmt.Errorf("list war killmails: %w", err)
	}
	killmails := make([]KillmailRef, len(refs))
	for i, r := range refs {
		killmails[i] = KillmailRef{KillmailID: r.KillmailId, KillmailHash: r.KillmailHash}
	}
	return KillmailsOutput{Killmails: killmails, Page: max(in.Page, 1), TotalPages: totalPages}, nil
}
