package build

import (
	"context"
	"fmt"
	"time"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"

	"github.com/rusher2004/new-eden-agent-toolkit/character"
)

// IndustryJob is shared by list_character_industry_jobs and list_corporation_industry_jobs --
// the two underlying ESI models are 95% identical, differing only in StationID (character-scoped
// jobs) vs LocationID (corp-scoped jobs). Only the applicable field is populated; the other is
// left at its zero value.
type IndustryJob struct {
	ActivityID           int64      `json:"activityId"`
	BlueprintID          int64      `json:"blueprintId"`
	BlueprintLocationID  int64      `json:"blueprintLocationId"`
	BlueprintTypeID      int64      `json:"blueprintTypeId"`
	BlueprintTypeName    string     `json:"blueprintTypeName,omitempty"`
	Duration             int64      `json:"duration"`
	EndDate              time.Time  `json:"endDate"`
	FacilityID           int64      `json:"facilityId"`
	InstallerID          int64      `json:"installerId"`
	JobID                int64      `json:"jobId"`
	OutputLocationID     int64      `json:"outputLocationId"`
	Runs                 int64      `json:"runs"`
	StartDate            time.Time  `json:"startDate"`
	Status               string     `json:"status"`
	StationID            int64      `json:"stationId,omitempty"`
	StationName          string     `json:"stationName,omitempty"`
	LocationID           int64      `json:"locationId,omitempty"`
	CompletedCharacterID *int64     `json:"completedCharacterId,omitempty"`
	CompletedDate        *time.Time `json:"completedDate,omitempty"`
	Cost                 *float64   `json:"cost,omitempty"`
	LicensedRuns         *int64     `json:"licensedRuns,omitempty"`
	PauseDate            *time.Time `json:"pauseDate,omitempty"`
	Probability          *float64   `json:"probability,omitempty"`
	ProductTypeID        *int64     `json:"productTypeId,omitempty"`
	ProductTypeName      string     `json:"productTypeName,omitempty"`
	SuccessfulRuns       *int64     `json:"successfulRuns,omitempty"`
}

func toIndustryJobFromCharacter(j esiapi.CharactersCharacterIdIndustryJobsGetInner) IndustryJob {
	return IndustryJob{
		ActivityID: j.ActivityId, BlueprintID: j.BlueprintId, BlueprintLocationID: j.BlueprintLocationId,
		BlueprintTypeID: j.BlueprintTypeId, Duration: j.Duration, EndDate: j.EndDate, FacilityID: j.FacilityId,
		InstallerID: j.InstallerId, JobID: j.JobId, OutputLocationID: j.OutputLocationId, Runs: j.Runs,
		StartDate: j.StartDate, Status: j.Status, StationID: j.StationId,
		CompletedCharacterID: j.CompletedCharacterId, CompletedDate: j.CompletedDate, Cost: j.Cost,
		LicensedRuns: j.LicensedRuns, PauseDate: j.PauseDate, Probability: j.Probability,
		ProductTypeID: j.ProductTypeId, SuccessfulRuns: j.SuccessfulRuns,
	}
}

func toIndustryJobFromCorporation(j esiapi.CorporationsCorporationIdIndustryJobsGetInner) IndustryJob {
	return IndustryJob{
		ActivityID: j.ActivityId, BlueprintID: j.BlueprintId, BlueprintLocationID: j.BlueprintLocationId,
		BlueprintTypeID: j.BlueprintTypeId, Duration: j.Duration, EndDate: j.EndDate, FacilityID: j.FacilityId,
		InstallerID: j.InstallerId, JobID: j.JobId, OutputLocationID: j.OutputLocationId, Runs: j.Runs,
		StartDate: j.StartDate, Status: j.Status, LocationID: j.LocationId,
		CompletedCharacterID: j.CompletedCharacterId, CompletedDate: j.CompletedDate, Cost: j.Cost,
		LicensedRuns: j.LicensedRuns, PauseDate: j.PauseDate, Probability: j.Probability,
		ProductTypeID: j.ProductTypeId, SuccessfulRuns: j.SuccessfulRuns,
	}
}

// characterJobsESI is the ESI call list_character_industry_jobs makes.
type characterJobsESI interface {
	CharacterIndustryJobs(ctx context.Context, includeCompleted bool) ([]esiapi.CharactersCharacterIdIndustryJobsGetInner, error)
}

// corporationJobsESI is the ESI call list_corporation_industry_jobs makes.
type corporationJobsESI interface {
	CorporationIndustryJobs(ctx context.Context, corporationID int64, includeCompleted bool, page int32) ([]esiapi.CorporationsCorporationIdIndustryJobsGetInner, int32, error)
}

// ListCharacterIndustryJobs reads a character's industry jobs, without names.
// The industry planning tools read jobs through it too.
func ListCharacterIndustryJobs[C characterJobsESI](ctx context.Context, client C, includeCompleted bool) ([]IndustryJob, error) {
	jobs, err := client.CharacterIndustryJobs(ctx, includeCompleted)
	if err != nil {
		return nil, err
	}
	out := make([]IndustryJob, len(jobs))
	for i, j := range jobs {
		out[i] = toIndustryJobFromCharacter(j)
	}
	return out, nil
}

// ListCorporationIndustryJobs reads one page of a corporation's industry
// jobs, without names. The industry planning tools read jobs through it too.
func ListCorporationIndustryJobs[C corporationJobsESI](ctx context.Context, client C, corporationID int64, includeCompleted bool, page int32) ([]IndustryJob, int32, error) {
	jobs, totalPages, err := client.CorporationIndustryJobs(ctx, corporationID, includeCompleted, page)
	if err != nil {
		return nil, 0, err
	}
	out := make([]IndustryJob, len(jobs))
	for i, j := range jobs {
		out[i] = toIndustryJobFromCorporation(j)
	}
	return out, totalPages, nil
}

// CharacterJobsInput is list_character_industry_jobs' input.
type CharacterJobsInput struct {
	CharacterID      int32 `json:"characterId" jsonschema:"the character ID to check"`
	IncludeCompleted bool  `json:"includeCompleted,omitempty" jsonschema:"whether to include completed jobs"`
}

// CharacterJobsOutput is a character's industry jobs.
type CharacterJobsOutput struct {
	CharacterID      int32         `json:"characterId"`
	IncludeCompleted bool          `json:"includeCompleted"`
	Jobs             []IndustryJob `json:"jobs"`
}

// CharacterJobs returns a character's industry jobs, naming each job's
// blueprint, product and station. A name the SDE lacks stays empty rather
// than failing the call.
func (s *Service) CharacterJobs(ctx context.Context, in CharacterJobsInput) (CharacterJobsOutput, error) {
	const what = "list character industry jobs"
	client, err := character.Open(ctx, s.store, s.openCharacter, in.CharacterID, what)
	if err != nil {
		return CharacterJobsOutput{}, err
	}
	out, err := ListCharacterIndustryJobs(ctx, client, in.IncludeCompleted)
	if err != nil {
		return CharacterJobsOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	s.nameJobs(ctx, out)
	stationIDs := make([]int64, 0, len(out))
	for _, j := range out {
		if j.StationID != 0 {
			stationIDs = append(stationIDs, j.StationID)
		}
	}
	stationNames := s.names.StationNames(ctx, stationIDs)
	for i := range out {
		if out[i].StationID != 0 {
			out[i].StationName = stationNames[out[i].StationID]
		}
	}
	return CharacterJobsOutput{CharacterID: in.CharacterID, IncludeCompleted: in.IncludeCompleted, Jobs: out}, nil
}

// CorporationJobsInput is list_corporation_industry_jobs' input.
type CorporationJobsInput struct {
	CharacterID      int32 `json:"characterId" jsonschema:"the character ID to check"`
	CorporationID    int64 `json:"corporationId" jsonschema:"the corporation ID to look up"`
	IncludeCompleted bool  `json:"includeCompleted,omitempty" jsonschema:"whether to include completed jobs"`
	Page             int32 `json:"page,omitempty" jsonschema:"page number, 1-indexed; omit for page 1"`
}

// CorporationJobsOutput is one page of a corporation's industry jobs.
type CorporationJobsOutput struct {
	CharacterID      int32         `json:"characterId"`
	CorporationID    int64         `json:"corporationId"`
	IncludeCompleted bool          `json:"includeCompleted"`
	Page             int32         `json:"page"`
	TotalPages       int32         `json:"totalPages"`
	Jobs             []IndustryJob `json:"jobs"`
}

// CorporationJobs returns one page of a corporation's industry jobs, naming
// each job's blueprint and product. A name the SDE lacks stays empty rather
// than failing the call.
func (s *Service) CorporationJobs(ctx context.Context, in CorporationJobsInput) (CorporationJobsOutput, error) {
	const what = "list corporation industry jobs"
	client, err := character.Open(ctx, s.store, s.openCharacter, in.CharacterID, what)
	if err != nil {
		return CorporationJobsOutput{}, err
	}
	out, totalPages, err := ListCorporationIndustryJobs(ctx, client, in.CorporationID, in.IncludeCompleted, in.Page)
	if err != nil {
		return CorporationJobsOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	s.nameJobs(ctx, out)
	return CorporationJobsOutput{
		CharacterID: in.CharacterID, CorporationID: in.CorporationID, IncludeCompleted: in.IncludeCompleted,
		Page: pageOrFirst(in.Page), TotalPages: totalPages, Jobs: out,
	}, nil
}

// nameJobs resolves BlueprintTypeName (always populated) and ProductTypeName
// (only when ProductTypeID is non-nil) in place, sharing one batch across
// both fields.
func (s *Service) nameJobs(ctx context.Context, jobs []IndustryJob) {
	ids := make([]int64, 0, len(jobs)*2)
	for _, j := range jobs {
		ids = append(ids, j.BlueprintTypeID)
		if j.ProductTypeID != nil {
			ids = append(ids, *j.ProductTypeID)
		}
	}
	names := s.types.TypeNames(ctx, ids)
	for i := range jobs {
		jobs[i].BlueprintTypeName = names[jobs[i].BlueprintTypeID]
		if jobs[i].ProductTypeID != nil {
			jobs[i].ProductTypeName = names[*jobs[i].ProductTypeID]
		}
	}
}
