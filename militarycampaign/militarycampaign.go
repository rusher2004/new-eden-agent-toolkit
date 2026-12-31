// Package militarycampaign answers questions about military campaigns: the
// campaigns and their objectives, which anyone can read, and what one
// logged-in character has contributed to each objective. Its operations are
// exposed by the MCP server and the CLI through operation.Operation.
package militarycampaign

import (
	"context"
	"fmt"
	"time"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"

	"github.com/rusher2004/new-eden-agent-toolkit/character"
	"github.com/rusher2004/new-eden-agent-toolkit/config"
	"github.com/rusher2004/new-eden-agent-toolkit/operation"
)

// Every cursor-paginated operation here documents its limit as "10-100":
// verified against the live 2026-08-18 spec (minimum 10, maximum 100, default 10) and against
// ESI itself, which rejects a limit below 10 with a 422 rather than clamping it.

// characterESI is the ESI calls the private operations make.
type characterESI interface {
	CharacterMilitaryCampaignObjectives(ctx context.Context, after, before string, limit int64) ([]esiapi.CharactersMilitaryCampaignsObjectivesParticipationCharacterobjective, *esiapi.Cursor, error)
	CharacterMilitaryCampaignObjectiveParticipation(ctx context.Context, objectiveID string) (*esiapi.CharactersMilitaryCampaignsObjectivesParticipation, error)
}

// publicESI is the public ESI calls the other operations make.
type publicESI interface {
	MilitaryCampaigns(ctx context.Context) ([]esiapi.MilitaryCampaignsDetailCampaign, error)
	MilitaryCampaignDetail(ctx context.Context, campaignID string) (*esiapi.MilitaryCampaignsDetail, error)
	MilitaryCampaignObjectives(ctx context.Context, campaignID, after, before string, limit int64) ([]esiapi.MilitaryCampaignsObjectivesDetailObjective, *esiapi.Cursor, error)
	MilitaryCampaignObjectiveDetail(ctx context.Context, campaignID, objectiveID string) (*esiapi.MilitaryCampaignsObjectivesDetail, error)
}

// loader is the config call the logged-in check makes. *config.Store
// satisfies it.
type loader interface {
	Load() (config.Config, error)
}

// Service holds the military campaign operations.
type Service struct {
	openCharacter func(ctx context.Context, characterID int32) (characterESI, error)
	openPublic    func() publicESI
	characters    loader
}

// New returns a Service. openCharacter builds a character's ESI client,
// openPublic a public one and characters is the logged-in character registry.
// It is generic so callers outside the package can pass concrete values
// without naming the unexported interfaces.
func New[C characterESI, P publicESI, L loader](
	openCharacter func(ctx context.Context, characterID int32) (C, error),
	openPublic func() P, characters L,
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
	}
}

// Operations wraps each method as an operation.Operation.
func (s *Service) Operations() []operation.Operation {
	return []operation.Operation{
		operation.New("list_military_campaigns",
			"List EVE Online military campaigns with their state, progress, and start/finish times (public data, no character required).",
			operation.Read, s.List),
		operation.New("get_military_campaign",
			"Get one military campaign's state, progress, and start/finish times (public data, no character required).",
			operation.Read, s.Get),
		operation.New("list_military_campaign_objectives",
			"List a military campaign's objectives with progress and participant counts, cursor-paginated (public data, no character required).",
			operation.Read, s.Objectives),
		operation.New("get_military_campaign_objective",
			"Get one military campaign objective's state, progress, and participant counts (public data, no character required).",
			operation.Read, s.Objective),
		operation.New("list_character_military_campaign_objectives",
			"List the military campaign objectives a logged-in character has participated in, with contribution and commitment, cursor-paginated.",
			operation.Read, s.CharacterObjectives),
		operation.New("get_character_military_campaign_objective_participation",
			"Get a logged-in character's contribution to and commitment status in one military campaign objective.",
			operation.Read, s.Participation),
	}
}

// --- shared types ---

type MilitaryCampaign struct {
	CampaignID string     `json:"campaignId"`
	State      string     `json:"state"`
	Progress   int64      `json:"progress"`
	Started    *time.Time `json:"started,omitempty"`
	Finished   *time.Time `json:"finished,omitempty"`
}

type CampaignObjectiveParticipants struct {
	Total        int64 `json:"total"`
	Committed    int64 `json:"committed"`
	Contributors int64 `json:"contributors"`
}

type CampaignObjective struct {
	ObjectiveID  string                        `json:"objectiveId"`
	State        string                        `json:"state"`
	Progress     int64                         `json:"progress"`
	Participants CampaignObjectiveParticipants `json:"participants"`
	LastModified time.Time                     `json:"lastModified"`
	Started      *time.Time                    `json:"started,omitempty"`
	Finished     *time.Time                    `json:"finished,omitempty"`
}

func toCampaignObjectiveParticipants(p esiapi.MilitaryCampaignsObjectivesDetailParticipants) CampaignObjectiveParticipants {
	return CampaignObjectiveParticipants{Total: p.Total, Committed: p.Committed, Contributors: p.Contributors}
}

type CharacterCampaignObjective struct {
	ObjectiveID  string    `json:"objectiveId"`
	CampaignID   string    `json:"campaignId"`
	Contributed  int64     `json:"contributed"`
	IsCommitted  bool      `json:"isCommitted"`
	LastModified time.Time `json:"lastModified"`
}

// --- list_military_campaigns (public) ---

type ListInput struct{}
type ListOutput struct {
	Campaigns []MilitaryCampaign `json:"campaigns"`
}

// List lists the military campaigns.
func (s *Service) List(ctx context.Context, _ ListInput) (ListOutput, error) {
	campaigns, err := s.openPublic().MilitaryCampaigns(ctx)
	if err != nil {
		return ListOutput{}, fmt.Errorf("list military campaigns: %w", err)
	}
	out := make([]MilitaryCampaign, len(campaigns))
	for i, c := range campaigns {
		out[i] = MilitaryCampaign{CampaignID: c.Id, State: c.State, Progress: c.Progress, Started: c.Started, Finished: c.Finished}
	}
	return ListOutput{Campaigns: out}, nil
}

// --- get_military_campaign (public) ---

type GetInput struct {
	CampaignID string `json:"campaignId" jsonschema:"the military campaign ID (a UUID, from {{op list_military_campaigns}})"`
}
type GetOutput = MilitaryCampaign

// Get returns one military campaign.
func (s *Service) Get(ctx context.Context, in GetInput) (GetOutput, error) {
	c, err := s.openPublic().MilitaryCampaignDetail(ctx, in.CampaignID)
	if err != nil {
		return GetOutput{}, fmt.Errorf("get military campaign: %w", err)
	}
	return GetOutput{CampaignID: c.Id, State: c.State, Progress: c.Progress, Started: c.Started, Finished: c.Finished}, nil
}

// --- list_military_campaign_objectives (public, cursor-paginated) ---

type ObjectivesInput struct {
	CampaignID string `json:"campaignId" jsonschema:"the military campaign ID (a UUID, from {{op list_military_campaigns}})"`
	After      string `json:"after,omitempty" jsonschema:"cursor to walk forward from; omit to start from the beginning. Mutually exclusive with before"`
	Before     string `json:"before,omitempty" jsonschema:"cursor to walk backward from; omit to start from the end. Mutually exclusive with after"`
	Limit      int64  `json:"limit,omitempty" jsonschema:"records to return per page, 10-100; omit for ESI's default of 10"`
}
type ObjectivesOutput struct {
	CampaignID string              `json:"campaignId"`
	Objectives []CampaignObjective `json:"objectives"`
	NextAfter  *string             `json:"nextAfter,omitempty"`
	NextBefore *string             `json:"nextBefore,omitempty"`
}

// Objectives lists one page of a campaign's objectives. A cursor ESI doesn't
// return leaves NextAfter and NextBefore absent.
func (s *Service) Objectives(ctx context.Context, in ObjectivesInput) (ObjectivesOutput, error) {
	objectives, cursor, err := s.openPublic().MilitaryCampaignObjectives(ctx, in.CampaignID, in.After, in.Before, in.Limit)
	if err != nil {
		return ObjectivesOutput{}, fmt.Errorf("list military campaign objectives: %w", err)
	}
	out := ObjectivesOutput{CampaignID: in.CampaignID, Objectives: make([]CampaignObjective, len(objectives))}
	for i, o := range objectives {
		out.Objectives[i] = CampaignObjective{
			ObjectiveID: o.Id, State: o.State, Progress: o.Progress, Participants: toCampaignObjectiveParticipants(o.Participants),
			LastModified: o.LastModified, Started: o.Started, Finished: o.Finished,
		}
	}
	if cursor != nil {
		out.NextAfter, out.NextBefore = cursor.After, cursor.Before
	}
	return out, nil
}

// --- get_military_campaign_objective (public) ---

type ObjectiveInput struct {
	CampaignID  string `json:"campaignId" jsonschema:"the military campaign ID (a UUID, from {{op list_military_campaigns}})"`
	ObjectiveID string `json:"objectiveId" jsonschema:"the objective ID (a UUID, from {{op list_military_campaign_objectives}})"`
}
type ObjectiveOutput struct {
	CampaignID   string                        `json:"campaignId"`
	ObjectiveID  string                        `json:"objectiveId"`
	State        string                        `json:"state"`
	Progress     int64                         `json:"progress"`
	Participants CampaignObjectiveParticipants `json:"participants"`
	LastModified time.Time                     `json:"lastModified"`
	Started      *time.Time                    `json:"started,omitempty"`
	Finished     *time.Time                    `json:"finished,omitempty"`
}

// Objective returns one objective of a campaign.
func (s *Service) Objective(ctx context.Context, in ObjectiveInput) (ObjectiveOutput, error) {
	o, err := s.openPublic().MilitaryCampaignObjectiveDetail(ctx, in.CampaignID, in.ObjectiveID)
	if err != nil {
		return ObjectiveOutput{}, fmt.Errorf("get military campaign objective: %w", err)
	}
	return ObjectiveOutput{
		CampaignID: in.CampaignID, ObjectiveID: o.Id, State: o.State, Progress: o.Progress,
		Participants: toCampaignObjectiveParticipants(o.Participants), LastModified: o.LastModified,
		Started: o.Started, Finished: o.Finished,
	}, nil
}

// --- list_character_military_campaign_objectives (private, cursor-paginated) ---

type CharacterObjectivesInput struct {
	CharacterID int32  `json:"characterId" jsonschema:"the character ID to check"`
	After       string `json:"after,omitempty" jsonschema:"cursor to walk forward from; omit to start from the beginning. Mutually exclusive with before"`
	Before      string `json:"before,omitempty" jsonschema:"cursor to walk backward from; omit to start from the end. Mutually exclusive with after"`
	Limit       int64  `json:"limit,omitempty" jsonschema:"records to return per page, 10-100; omit for ESI's default of 10"`
}
type CharacterObjectivesOutput struct {
	CharacterID int32                        `json:"characterId"`
	Objectives  []CharacterCampaignObjective `json:"objectives"`
	NextAfter   *string                      `json:"nextAfter,omitempty"`
	NextBefore  *string                      `json:"nextBefore,omitempty"`
}

// CharacterObjectives lists one page of the objectives a logged-in character
// has taken part in. An unknown character fails with character.ErrNotFound
// before any ESI client is opened.
func (s *Service) CharacterObjectives(ctx context.Context, in CharacterObjectivesInput) (CharacterObjectivesOutput, error) {
	client, err := character.Open(ctx, s.characters, s.openCharacter, in.CharacterID, "list character military campaign objectives")
	if err != nil {
		return CharacterObjectivesOutput{}, err
	}
	objectives, cursor, err := client.CharacterMilitaryCampaignObjectives(ctx, in.After, in.Before, in.Limit)
	if err != nil {
		return CharacterObjectivesOutput{}, fmt.Errorf("list character military campaign objectives: %w", err)
	}
	out := CharacterObjectivesOutput{CharacterID: in.CharacterID, Objectives: make([]CharacterCampaignObjective, len(objectives))}
	for i, o := range objectives {
		out.Objectives[i] = CharacterCampaignObjective{
			ObjectiveID: o.Id, CampaignID: o.CampaignId, Contributed: o.Contributed, IsCommitted: o.IsCommitted, LastModified: o.LastModified,
		}
	}
	if cursor != nil {
		out.NextAfter, out.NextBefore = cursor.After, cursor.Before
	}
	return out, nil
}

// --- get_character_military_campaign_objective_participation (private) ---

type ParticipationInput struct {
	CharacterID int32  `json:"characterId" jsonschema:"the character ID to check"`
	ObjectiveID string `json:"objectiveId" jsonschema:"the objective ID (a UUID, from {{op list_military_campaign_objectives}} or {{op list_character_military_campaign_objectives}})"`
}
type ParticipationOutput struct {
	CharacterID  int32     `json:"characterId"`
	ObjectiveID  string    `json:"objectiveId"`
	CampaignID   string    `json:"campaignId"`
	Contributed  int64     `json:"contributed"`
	IsCommitted  bool      `json:"isCommitted"`
	LastModified time.Time `json:"lastModified"`
}

// Participation returns a logged-in character's contribution to and
// commitment status in one objective. An unknown character fails with
// character.ErrNotFound before any ESI client is opened.
func (s *Service) Participation(ctx context.Context, in ParticipationInput) (ParticipationOutput, error) {
	client, err := character.Open(ctx, s.characters, s.openCharacter, in.CharacterID, "get character military campaign objective participation")
	if err != nil {
		return ParticipationOutput{}, err
	}
	p, err := client.CharacterMilitaryCampaignObjectiveParticipation(ctx, in.ObjectiveID)
	if err != nil {
		return ParticipationOutput{}, fmt.Errorf("get character military campaign objective participation: %w", err)
	}
	return ParticipationOutput{
		CharacterID: in.CharacterID, ObjectiveID: p.Id, CampaignID: p.CampaignId, Contributed: p.Contributed,
		IsCommitted: p.IsCommitted, LastModified: p.LastModified,
	}, nil
}
