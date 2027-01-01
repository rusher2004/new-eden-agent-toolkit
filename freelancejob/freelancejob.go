// Package freelancejob answers questions about freelance jobs: the public
// board anyone can browse, one job's full details, and, for a logged-in
// character, their own jobs and contribution, plus a corporation's jobs and
// their participants. Its operations are exposed by the MCP server and the CLI
// through operation.Operation.
package freelancejob

import (
	"context"
	"fmt"
	"time"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"

	"github.com/rusher2004/new-eden-agent-toolkit/character"
	"github.com/rusher2004/new-eden-agent-toolkit/config"
	"github.com/rusher2004/new-eden-agent-toolkit/operation"
)

// characterESI is the ESI calls the private operations make.
type characterESI interface {
	CharacterFreelanceJobs(ctx context.Context) ([]esiapi.FreelanceJobsDetailFreelancejob, error)
	CharacterFreelanceJobParticipation(ctx context.Context, jobID string) (*esiapi.CharactersFreelanceJobsParticipation, error)
	CorporationFreelanceJobs(ctx context.Context, corporationID int64, after, before string, limit int64) ([]esiapi.FreelanceJobsDetailFreelancejob, *esiapi.Cursor, error)
	CorporationFreelanceJobParticipants(ctx context.Context, corporationID int64, jobID string, after, before string, limit int64) ([]esiapi.CorporationsFreelanceJobsParticipantsParticipant, *esiapi.Cursor, error)
}

// publicESI is the public ESI calls the other operations make.
type publicESI interface {
	FreelanceJobDetail(ctx context.Context, jobID string) (*esiapi.FreelanceJobsDetail, error)
	FreelanceJobsListing(ctx context.Context, after, before string, limit, corporationID int64) ([]esiapi.FreelanceJobsDetailFreelancejob, *esiapi.Cursor, error)
}

// loader is the config call the logged-in check makes. *config.Store
// satisfies it.
type loader interface {
	Load() (config.Config, error)
}

// Service holds the freelance job operations.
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
		operation.New("list_character_freelance_jobs",
			"List a logged-in EVE Online character's freelance jobs.",
			operation.Read, s.CharacterJobs),
		operation.New("get_character_freelance_job_participation",
			"Get a logged-in character's contribution to a freelance job.",
			operation.Read, s.Participation),
		operation.New("list_corporation_freelance_jobs",
			"List a corporation's freelance jobs, using a logged-in character's roles to authorize.",
			operation.Read, s.CorporationJobs),
		operation.New("list_corporation_freelance_job_participants",
			"List the participants in a corporation's freelance job, using a logged-in character's roles to authorize.",
			operation.Read, s.Participants),
		operation.New("get_freelance_job",
			"Get the full details of a freelance job (public data, no character required).",
			operation.Read, s.Get),
		operation.New("list_freelance_jobs",
			"List freelance jobs game-wide, optionally filtered by corporation (public data, no character required).",
			operation.Read, s.List),
	}
}

// --- shared types ---

type JobProgress struct {
	Current int64 `json:"current"`
	Desired int64 `json:"desired"`
}

func toJobProgress(p esiapi.FreelanceJobsDetailProgress) JobProgress {
	return JobProgress{Current: p.Current, Desired: p.Desired}
}

type JobReward struct {
	Initial   float64 `json:"initial"`
	Remaining float64 `json:"remaining"`
}

func toJobReward(r *esiapi.FreelanceJobsDetailReward) *JobReward {
	if r == nil {
		return nil
	}
	return &JobReward{Initial: r.Initial, Remaining: r.Remaining}
}

type FreelanceJobSummary struct {
	JobID        string      `json:"jobId"`
	Name         string      `json:"name"`
	State        string      `json:"state"`
	LastModified time.Time   `json:"lastModified"`
	Progress     JobProgress `json:"progress"`
	Reward       *JobReward  `json:"reward,omitempty"`
}

func toFreelanceJobSummary(j esiapi.FreelanceJobsDetailFreelancejob) FreelanceJobSummary {
	return FreelanceJobSummary{
		JobID: j.Id, Name: j.Name, State: j.State, LastModified: j.LastModified,
		Progress: toJobProgress(j.Progress), Reward: toJobReward(j.Reward),
	}
}

func toFreelanceJobSummaries(js []esiapi.FreelanceJobsDetailFreelancejob) []FreelanceJobSummary {
	out := make([]FreelanceJobSummary, len(js))
	for i, j := range js {
		out[i] = toFreelanceJobSummary(j)
	}
	return out
}

// --- list_character_freelance_jobs (private) ---

type CharacterJobsInput struct {
	CharacterID int32 `json:"characterId" jsonschema:"the character ID to check"`
}
type CharacterJobsOutput struct {
	CharacterID int32                 `json:"characterId"`
	Jobs        []FreelanceJobSummary `json:"jobs"`
}

// CharacterJobs lists a logged-in character's freelance jobs. An unknown
// character fails with character.ErrNotFound before any ESI client is opened.
func (s *Service) CharacterJobs(ctx context.Context, in CharacterJobsInput) (CharacterJobsOutput, error) {
	client, err := character.Open(ctx, s.characters, s.openCharacter, in.CharacterID, "list character freelance jobs")
	if err != nil {
		return CharacterJobsOutput{}, err
	}
	jobs, err := client.CharacterFreelanceJobs(ctx)
	if err != nil {
		return CharacterJobsOutput{}, fmt.Errorf("list character freelance jobs: %w", err)
	}
	return CharacterJobsOutput{CharacterID: in.CharacterID, Jobs: toFreelanceJobSummaries(jobs)}, nil
}

// --- get_character_freelance_job_participation (private) ---

type ParticipationInput struct {
	CharacterID int32  `json:"characterId" jsonschema:"the character ID to check"`
	JobID       string `json:"jobId" jsonschema:"the freelance job ID"`
}
type ParticipationOutput struct {
	CharacterID  int32     `json:"characterId"`
	JobID        string    `json:"jobId"`
	State        string    `json:"state"`
	Contributed  int64     `json:"contributed"`
	LastModified time.Time `json:"lastModified"`
}

// Participation returns a logged-in character's contribution to a freelance
// job. An unknown character fails with character.ErrNotFound before any ESI
// client is opened.
func (s *Service) Participation(ctx context.Context, in ParticipationInput) (ParticipationOutput, error) {
	client, err := character.Open(ctx, s.characters, s.openCharacter, in.CharacterID, "get character freelance job participation")
	if err != nil {
		return ParticipationOutput{}, err
	}
	p, err := client.CharacterFreelanceJobParticipation(ctx, in.JobID)
	if err != nil {
		return ParticipationOutput{}, fmt.Errorf("get character freelance job participation: %w", err)
	}
	return ParticipationOutput{
		CharacterID: in.CharacterID, JobID: in.JobID, State: p.State, Contributed: p.Contributed, LastModified: p.LastModified,
	}, nil
}

// --- list_corporation_freelance_jobs (private, cursor-paginated) ---

type CorporationJobsInput struct {
	CharacterID   int32  `json:"characterId" jsonschema:"the character ID to check"`
	CorporationID int64  `json:"corporationId" jsonschema:"the corporation ID to look up"`
	After         string `json:"after,omitempty" jsonschema:"cursor to walk forward from; omit to start from the beginning. Mutually exclusive with before"`
	Before        string `json:"before,omitempty" jsonschema:"cursor to walk backward from; omit to start from the end. Mutually exclusive with after"`
	Limit         int64  `json:"limit,omitempty" jsonschema:"max records to return; omit for ESI's default"`
}
type CorporationJobsOutput struct {
	CharacterID   int32                 `json:"characterId"`
	CorporationID int64                 `json:"corporationId"`
	Jobs          []FreelanceJobSummary `json:"jobs"`
	NextAfter     *string               `json:"nextAfter,omitempty"`
	NextBefore    *string               `json:"nextBefore,omitempty"`
}

// CorporationJobs lists one page of a corporation's freelance jobs, read as
// the given logged-in character. An unknown character fails with
// character.ErrNotFound before any ESI client is opened.
func (s *Service) CorporationJobs(ctx context.Context, in CorporationJobsInput) (CorporationJobsOutput, error) {
	client, err := character.Open(ctx, s.characters, s.openCharacter, in.CharacterID, "list corporation freelance jobs")
	if err != nil {
		return CorporationJobsOutput{}, err
	}
	jobs, cursor, err := client.CorporationFreelanceJobs(ctx, in.CorporationID, in.After, in.Before, in.Limit)
	if err != nil {
		return CorporationJobsOutput{}, fmt.Errorf("list corporation freelance jobs: %w", err)
	}
	out := CorporationJobsOutput{CharacterID: in.CharacterID, CorporationID: in.CorporationID, Jobs: toFreelanceJobSummaries(jobs)}
	if cursor != nil {
		out.NextAfter = cursor.After
		out.NextBefore = cursor.Before
	}
	return out, nil
}

// --- list_corporation_freelance_job_participants (private, cursor-paginated) ---

type JobParticipant struct {
	ParticipantID int64  `json:"participantId"`
	Name          string `json:"name"`
	State         string `json:"state"`
	Contributed   int64  `json:"contributed"`
}

type ParticipantsInput struct {
	CharacterID   int32  `json:"characterId" jsonschema:"the character ID to check"`
	CorporationID int64  `json:"corporationId" jsonschema:"the corporation ID the job belongs to"`
	JobID         string `json:"jobId" jsonschema:"the freelance job ID"`
	After         string `json:"after,omitempty" jsonschema:"cursor to walk forward from; omit to start from the beginning. Mutually exclusive with before"`
	Before        string `json:"before,omitempty" jsonschema:"cursor to walk backward from; omit to start from the end. Mutually exclusive with after"`
	Limit         int64  `json:"limit,omitempty" jsonschema:"max records to return; omit for ESI's default"`
}
type ParticipantsOutput struct {
	CharacterID   int32            `json:"characterId"`
	CorporationID int64            `json:"corporationId"`
	JobID         string           `json:"jobId"`
	Participants  []JobParticipant `json:"participants"`
	NextAfter     *string          `json:"nextAfter,omitempty"`
	NextBefore    *string          `json:"nextBefore,omitempty"`
}

// Participants lists one page of the participants in a corporation's freelance
// job, read as the given logged-in character. An unknown character fails with
// character.ErrNotFound before any ESI client is opened.
func (s *Service) Participants(ctx context.Context, in ParticipantsInput) (ParticipantsOutput, error) {
	client, err := character.Open(ctx, s.characters, s.openCharacter, in.CharacterID, "list corporation freelance job participants")
	if err != nil {
		return ParticipantsOutput{}, err
	}
	participants, cursor, err := client.CorporationFreelanceJobParticipants(ctx, in.CorporationID, in.JobID, in.After, in.Before, in.Limit)
	if err != nil {
		return ParticipantsOutput{}, fmt.Errorf("list corporation freelance job participants: %w", err)
	}
	out := make([]JobParticipant, len(participants))
	for i, p := range participants {
		out[i] = JobParticipant{ParticipantID: p.Id, Name: p.Name, State: p.State, Contributed: p.Contributed}
	}
	result := ParticipantsOutput{CharacterID: in.CharacterID, CorporationID: in.CorporationID, JobID: in.JobID, Participants: out}
	if cursor != nil {
		result.NextAfter = cursor.After
		result.NextBefore = cursor.Before
	}
	return result, nil
}

// --- get_freelance_job (public) ---

type ParameterMatcherValue struct {
	ValueType string   `json:"valueType"`
	Values    []string `json:"values"`
}

type ParameterMatcher struct {
	Values []ParameterMatcherValue `json:"values"`
}

func toParameterMatcher(m esiapi.FreelanceJobsDetailParametermatcher) ParameterMatcher {
	values := make([]ParameterMatcherValue, len(m.Values))
	for i, v := range m.Values {
		values[i] = ParameterMatcherValue{ValueType: v.ValueType, Values: v.Values}
	}
	return ParameterMatcher{Values: values}
}

type ParameterCorporationItemDelivery struct {
	CorporationOfficeLocation ParameterMatcher `json:"corporationOfficeLocation"`
	ItemType                  ParameterMatcher `json:"itemType"`
}

type ParameterOptions struct {
	Selected []string `json:"selected"`
}

// ConfigParameter is the flattened form of FreelanceJobsDetailConfigurationParametersValue, a
// 4-variant oneOf. Kind names the active variant ("boolean", "corporation_item_delivery",
// "matcher", "options"); only the fields relevant to that Kind are populated.
type ConfigParameter struct {
	Kind                    string                            `json:"kind"`
	BooleanValue            *bool                             `json:"booleanValue,omitempty"`
	CorporationItemDelivery *ParameterCorporationItemDelivery `json:"corporationItemDelivery,omitempty"`
	Matcher                 *ParameterMatcher                 `json:"matcher,omitempty"`
	Options                 *ParameterOptions                 `json:"options,omitempty"`
}

func toConfigParameter(v esiapi.FreelanceJobsDetailConfigurationParametersValue) ConfigParameter {
	switch {
	case v.Boolean != nil && v.Boolean.Boolean != nil:
		val := v.Boolean.Boolean.Value
		return ConfigParameter{Kind: "boolean", BooleanValue: &val}
	case v.CorporationItemDelivery != nil && v.CorporationItemDelivery.CorporationItemDelivery != nil:
		d := v.CorporationItemDelivery.CorporationItemDelivery
		return ConfigParameter{Kind: "corporation_item_delivery", CorporationItemDelivery: &ParameterCorporationItemDelivery{
			CorporationOfficeLocation: toParameterMatcher(d.CorporationOfficeLocation),
			ItemType:                  toParameterMatcher(d.ItemType),
		}}
	case v.Matcher != nil && v.Matcher.Matcher != nil:
		m := toParameterMatcher(*v.Matcher.Matcher)
		return ConfigParameter{Kind: "matcher", Matcher: &m}
	case v.Options != nil && v.Options.Options != nil:
		return ConfigParameter{Kind: "options", Options: &ParameterOptions{Selected: v.Options.Options.Selected}}
	default:
		return ConfigParameter{}
	}
}

type JobConfiguration struct {
	Method     string                     `json:"method"`
	Parameters map[string]ConfigParameter `json:"parameters"`
	Version    int64                      `json:"version"`
}

func toJobConfiguration(cfg esiapi.FreelanceJobsDetailConfiguration) JobConfiguration {
	params := make(map[string]ConfigParameter, len(cfg.Parameters))
	for k, v := range cfg.Parameters {
		params[k] = toConfigParameter(v)
	}
	return JobConfiguration{Method: cfg.Method, Parameters: params, Version: cfg.Version}
}

type JobContributionLimits struct {
	ContributionPerParticipantLimit *int64   `json:"contributionPerParticipantLimit,omitempty"`
	MaxCommittedParticipants        int64    `json:"maxCommittedParticipants"`
	RewardPerContribution           *float64 `json:"rewardPerContribution,omitempty"`
	SubmissionLimit                 *int64   `json:"submissionLimit,omitempty"`
	SubmissionMultiplier            *float64 `json:"submissionMultiplier,omitempty"`
}

func toJobContributionLimits(c *esiapi.FreelanceJobsDetailContribution) *JobContributionLimits {
	if c == nil {
		return nil
	}
	return &JobContributionLimits{
		ContributionPerParticipantLimit: c.ContributionPerParticipantLimit, MaxCommittedParticipants: c.MaxCommittedParticipants,
		RewardPerContribution: c.RewardPerContribution, SubmissionLimit: c.SubmissionLimit, SubmissionMultiplier: c.SubmissionMultiplier,
	}
}

type JobCreatorEntity struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}
type JobCreator struct {
	Character   JobCreatorEntity `json:"character"`
	Corporation JobCreatorEntity `json:"corporation"`
}

type JobDetails struct {
	Career      string     `json:"career"`
	Created     time.Time  `json:"created"`
	Description string     `json:"description"`
	Expires     *time.Time `json:"expires,omitempty"`
	Finished    *time.Time `json:"finished,omitempty"`
}

type JobBroadcastLocation struct {
	SystemID int64  `json:"systemId"`
	Name     string `json:"name"`
}
type JobRestrictions struct {
	MinimumAge *int64 `json:"minimumAge,omitempty"`
	MaximumAge *int64 `json:"maximumAge,omitempty"`
}
type JobAccessAndVisibility struct {
	AclProtected       bool                   `json:"aclProtected"`
	BroadcastLocations []JobBroadcastLocation `json:"broadcastLocations,omitempty"`
	Restrictions       *JobRestrictions       `json:"restrictions,omitempty"`
}

type GetInput struct {
	JobID string `json:"jobId" jsonschema:"the freelance job ID"`
}
type GetOutput struct {
	JobID               string                 `json:"jobId"`
	Name                string                 `json:"name"`
	State               string                 `json:"state"`
	LastModified        time.Time              `json:"lastModified"`
	Progress            JobProgress            `json:"progress"`
	Reward              *JobReward             `json:"reward,omitempty"`
	Configuration       JobConfiguration       `json:"configuration"`
	Contribution        *JobContributionLimits `json:"contribution,omitempty"`
	Creator             JobCreator             `json:"creator"`
	Details             JobDetails             `json:"details"`
	AccessAndVisibility JobAccessAndVisibility `json:"accessAndVisibility"`
}

// Get returns the full details of a freelance job.
func (s *Service) Get(ctx context.Context, in GetInput) (GetOutput, error) {
	detail, err := s.openPublic().FreelanceJobDetail(ctx, in.JobID)
	if err != nil {
		return GetOutput{}, fmt.Errorf("get freelance job: %w", err)
	}
	locations := make([]JobBroadcastLocation, len(detail.AccessAndVisibility.BroadcastLocations))
	for i, l := range detail.AccessAndVisibility.BroadcastLocations {
		locations[i] = JobBroadcastLocation{SystemID: l.Id, Name: l.Name}
	}
	var restrictions *JobRestrictions
	if detail.AccessAndVisibility.Restrictions != nil {
		restrictions = &JobRestrictions{
			MinimumAge: detail.AccessAndVisibility.Restrictions.MinimumAge,
			MaximumAge: detail.AccessAndVisibility.Restrictions.MaximumAge,
		}
	}
	return GetOutput{
		JobID: in.JobID, Name: detail.Name, State: detail.State, LastModified: detail.LastModified,
		Progress: toJobProgress(detail.Progress), Reward: toJobReward(detail.Reward),
		Configuration: toJobConfiguration(detail.Configuration), Contribution: toJobContributionLimits(detail.Contribution),
		Creator: JobCreator{
			Character:   JobCreatorEntity{ID: detail.Details.Creator.Character.Id, Name: detail.Details.Creator.Character.Name},
			Corporation: JobCreatorEntity{ID: detail.Details.Creator.Corporation.Id, Name: detail.Details.Creator.Corporation.Name},
		},
		Details: JobDetails{
			Career: detail.Details.Career, Created: detail.Details.Created, Description: detail.Details.Description,
			Expires: detail.Details.Expires, Finished: detail.Details.Finished,
		},
		AccessAndVisibility: JobAccessAndVisibility{
			AclProtected: detail.AccessAndVisibility.AclProtected, BroadcastLocations: locations, Restrictions: restrictions,
		},
	}, nil
}

// --- list_freelance_jobs (public, cursor-paginated) ---

type ListInput struct {
	After         string `json:"after,omitempty" jsonschema:"cursor to walk forward from; omit to start from the beginning. Mutually exclusive with before"`
	Before        string `json:"before,omitempty" jsonschema:"cursor to walk backward from; omit to start from the end. Mutually exclusive with after"`
	Limit         int64  `json:"limit,omitempty" jsonschema:"max records to return; omit for ESI's default"`
	CorporationID int64  `json:"corporationId,omitempty" jsonschema:"filter to only this corporation's jobs; omit for all corporations"`
}
type ListOutput struct {
	Jobs       []FreelanceJobSummary `json:"jobs"`
	NextAfter  *string               `json:"nextAfter,omitempty"`
	NextBefore *string               `json:"nextBefore,omitempty"`
}

// List lists one page of the freelance jobs game-wide, optionally filtered to
// one corporation.
func (s *Service) List(ctx context.Context, in ListInput) (ListOutput, error) {
	jobs, cursor, err := s.openPublic().FreelanceJobsListing(ctx, in.After, in.Before, in.Limit, in.CorporationID)
	if err != nil {
		return ListOutput{}, fmt.Errorf("list freelance jobs: %w", err)
	}
	out := ListOutput{Jobs: toFreelanceJobSummaries(jobs)}
	if cursor != nil {
		out.NextAfter = cursor.After
		out.NextBefore = cursor.Before
	}
	return out, nil
}
