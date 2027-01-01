package freelancejob_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"
	"github.com/zalando/go-keyring"

	"github.com/rusher2004/new-eden-agent-toolkit/character"
	"github.com/rusher2004/new-eden-agent-toolkit/config"
	"github.com/rusher2004/new-eden-agent-toolkit/freelancejob"
)

var errBoom = errors.New("boom")

// fakeCharacterESI fakes the private calls and records what it was asked.
type fakeCharacterESI struct {
	jobs          []esiapi.FreelanceJobsDetailFreelancejob
	participation *esiapi.CharactersFreelanceJobsParticipation
	corpJobs      []esiapi.FreelanceJobsDetailFreelancejob
	participants  []esiapi.CorporationsFreelanceJobsParticipantsParticipant
	cursor        *esiapi.Cursor
	err           error

	gotJobID                 string
	gotCorporationID         int64
	gotAfter, gotBefore      string
	gotLimit                 int64
	corporationJobsCalls     int
	corporationParticipantsN int
}

func (f *fakeCharacterESI) CharacterFreelanceJobs(context.Context) ([]esiapi.FreelanceJobsDetailFreelancejob, error) {
	return f.jobs, f.err
}

func (f *fakeCharacterESI) CharacterFreelanceJobParticipation(_ context.Context, jobID string) (*esiapi.CharactersFreelanceJobsParticipation, error) {
	f.gotJobID = jobID
	return f.participation, f.err
}

func (f *fakeCharacterESI) CorporationFreelanceJobs(_ context.Context, corporationID int64, after, before string, limit int64) ([]esiapi.FreelanceJobsDetailFreelancejob, *esiapi.Cursor, error) {
	f.corporationJobsCalls++
	f.gotCorporationID, f.gotAfter, f.gotBefore, f.gotLimit = corporationID, after, before, limit
	return f.corpJobs, f.cursor, f.err
}

func (f *fakeCharacterESI) CorporationFreelanceJobParticipants(_ context.Context, corporationID int64, jobID string, after, before string, limit int64) ([]esiapi.CorporationsFreelanceJobsParticipantsParticipant, *esiapi.Cursor, error) {
	f.corporationParticipantsN++
	f.gotCorporationID, f.gotJobID, f.gotAfter, f.gotBefore, f.gotLimit = corporationID, jobID, after, before, limit
	return f.participants, f.cursor, f.err
}

// fakePublicESI fakes the public calls and records what it was asked.
type fakePublicESI struct {
	detail *esiapi.FreelanceJobsDetail
	jobs   []esiapi.FreelanceJobsDetailFreelancejob
	cursor *esiapi.Cursor
	err    error

	gotJobID            string
	gotAfter, gotBefore string
	gotLimit            int64
	gotCorporationID    int64
}

func (f *fakePublicESI) FreelanceJobDetail(_ context.Context, jobID string) (*esiapi.FreelanceJobsDetail, error) {
	f.gotJobID = jobID
	return f.detail, f.err
}

func (f *fakePublicESI) FreelanceJobsListing(_ context.Context, after, before string, limit, corporationID int64) ([]esiapi.FreelanceJobsDetailFreelancejob, *esiapi.Cursor, error) {
	f.gotAfter, f.gotBefore, f.gotLimit, f.gotCorporationID = after, before, limit, corporationID
	return f.jobs, f.cursor, f.err
}

func storeWithPilot(t *testing.T) *config.Store {
	t.Helper()
	keyring.MockInit()
	store := config.NewStoreAt(t.TempDir() + "/config.json")
	if err := store.Save(config.Config{Characters: []config.Character{{ID: 7, Name: "Test Pilot"}}}); err != nil {
		t.Fatalf("store.Save: %v", err)
	}
	return store
}

func service(t *testing.T, c *fakeCharacterESI, p *fakePublicESI) *freelancejob.Service {
	t.Helper()
	open := func(context.Context, int32) (*fakeCharacterESI, error) { return c, nil }
	return freelancejob.New(open, func() *fakePublicESI { return p }, storeWithPilot(t))
}

func jsonOf(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return string(b)
}

func job(id, name string, current, desired int64, reward *esiapi.FreelanceJobsDetailReward) esiapi.FreelanceJobsDetailFreelancejob {
	return esiapi.FreelanceJobsDetailFreelancejob{
		Id: id, Name: name, State: "Active", LastModified: time.Unix(1000, 0).UTC(),
		Progress: esiapi.FreelanceJobsDetailProgress{Current: current, Desired: desired}, Reward: reward,
	}
}

const jobJSON = `{"jobId":"job-1","name":"Test Job","state":"Active","lastModified":"1970-01-01T00:16:40Z","progress":{"current":10,"desired":100},"reward":{"initial":1000000,"remaining":500000}}`

func TestCharacterJobs_MapsFields(t *testing.T) {
	c := &fakeCharacterESI{jobs: []esiapi.FreelanceJobsDetailFreelancejob{
		job("job-1", "Test Job", 10, 100, &esiapi.FreelanceJobsDetailReward{Initial: 1000000, Remaining: 500000}),
		job("job-2", "No Reward", 1, 2, nil),
	}}

	out, err := service(t, c, &fakePublicESI{}).CharacterJobs(context.Background(), freelancejob.CharacterJobsInput{CharacterID: 7})
	if err != nil {
		t.Fatalf("CharacterJobs returned error: %v", err)
	}
	want := `{"characterId":7,"jobs":[` + jobJSON + `,` +
		`{"jobId":"job-2","name":"No Reward","state":"Active","lastModified":"1970-01-01T00:16:40Z","progress":{"current":1,"desired":2}}]}`
	if got := jsonOf(t, out); got != want {
		t.Errorf("out = %s, want %s", got, want)
	}
}

func TestParticipation_MapsFields(t *testing.T) {
	c := &fakeCharacterESI{participation: &esiapi.CharactersFreelanceJobsParticipation{
		Contributed: 500, LastModified: time.Unix(2000, 0).UTC(), State: "committed",
	}}

	out, err := service(t, c, &fakePublicESI{}).Participation(context.Background(), freelancejob.ParticipationInput{CharacterID: 7, JobID: "job-1"})
	if err != nil {
		t.Fatalf("Participation returned error: %v", err)
	}
	want := `{"characterId":7,"jobId":"job-1","state":"committed","contributed":500,"lastModified":"1970-01-01T00:33:20Z"}`
	if got := jsonOf(t, out); got != want {
		t.Errorf("out = %s, want %s", got, want)
	}
	if c.gotJobID != "job-1" {
		t.Errorf("asked about job %q, want job-1", c.gotJobID)
	}
}

func TestCorporationJobs_MapsFieldsAndForwardsCursor(t *testing.T) {
	after, before := "cursor-after", "cursor-before"
	c := &fakeCharacterESI{
		corpJobs: []esiapi.FreelanceJobsDetailFreelancejob{job("job-1", "Test Job", 10, 100, &esiapi.FreelanceJobsDetailReward{Initial: 1000000, Remaining: 500000})},
		cursor:   &esiapi.Cursor{After: &after, Before: &before},
	}

	out, err := service(t, c, &fakePublicESI{}).CorporationJobs(context.Background(),
		freelancejob.CorporationJobsInput{CharacterID: 7, CorporationID: 98000001, After: "a", Before: "b", Limit: 25})
	if err != nil {
		t.Fatalf("CorporationJobs returned error: %v", err)
	}
	want := `{"characterId":7,"corporationId":98000001,"jobs":[` + jobJSON + `],"nextAfter":"cursor-after","nextBefore":"cursor-before"}`
	if got := jsonOf(t, out); got != want {
		t.Errorf("out = %s, want %s", got, want)
	}
	if c.gotCorporationID != 98000001 || c.gotAfter != "a" || c.gotBefore != "b" || c.gotLimit != 25 {
		t.Errorf("forwarded corp=%d after=%q before=%q limit=%d, want 98000001/a/b/25", c.gotCorporationID, c.gotAfter, c.gotBefore, c.gotLimit)
	}
}

func TestCorporationJobs_NoCursorStaysAbsent(t *testing.T) {
	c := &fakeCharacterESI{}

	out, err := service(t, c, &fakePublicESI{}).CorporationJobs(context.Background(),
		freelancejob.CorporationJobsInput{CharacterID: 7, CorporationID: 98000001})
	if err != nil {
		t.Fatalf("CorporationJobs returned error: %v", err)
	}
	if got, want := jsonOf(t, out), `{"characterId":7,"corporationId":98000001,"jobs":[]}`; got != want {
		t.Errorf("out = %s, want %s", got, want)
	}
	if c.gotAfter != "" || c.gotBefore != "" || c.gotLimit != 0 {
		t.Errorf("forwarded after=%q before=%q limit=%d, want none given", c.gotAfter, c.gotBefore, c.gotLimit)
	}
}

func TestParticipants_MapsFieldsAndForwardsCursor(t *testing.T) {
	after, before := "participants-after", "participants-before"
	c := &fakeCharacterESI{
		participants: []esiapi.CorporationsFreelanceJobsParticipantsParticipant{{Contributed: 250, Id: 998879, Name: "Some Pilot", State: "committed"}},
		cursor:       &esiapi.Cursor{After: &after, Before: &before},
	}

	out, err := service(t, c, &fakePublicESI{}).Participants(context.Background(),
		freelancejob.ParticipantsInput{CharacterID: 7, CorporationID: 98000001, JobID: "job-1", After: "a", Limit: 50})
	if err != nil {
		t.Fatalf("Participants returned error: %v", err)
	}
	want := `{"characterId":7,"corporationId":98000001,"jobId":"job-1","participants":[` +
		`{"participantId":998879,"name":"Some Pilot","state":"committed","contributed":250}],` +
		`"nextAfter":"participants-after","nextBefore":"participants-before"}`
	if got := jsonOf(t, out); got != want {
		t.Errorf("out = %s, want %s", got, want)
	}
	if c.gotCorporationID != 98000001 || c.gotJobID != "job-1" || c.gotAfter != "a" || c.gotBefore != "" || c.gotLimit != 50 {
		t.Errorf("forwarded corp=%d job=%q after=%q before=%q limit=%d, want 98000001/job-1/a/\"\"/50", c.gotCorporationID, c.gotJobID, c.gotAfter, c.gotBefore, c.gotLimit)
	}
}

func TestParticipants_NoCursorStaysAbsent(t *testing.T) {
	out, err := service(t, &fakeCharacterESI{}, &fakePublicESI{}).Participants(context.Background(),
		freelancejob.ParticipantsInput{CharacterID: 7, CorporationID: 98000001, JobID: "job-1"})
	if err != nil {
		t.Fatalf("Participants returned error: %v", err)
	}
	if got, want := jsonOf(t, out), `{"characterId":7,"corporationId":98000001,"jobId":"job-1","participants":[]}`; got != want {
		t.Errorf("out = %s, want %s", got, want)
	}
}

// baseDetail returns a job detail with every field but its configuration
// parameter set, so each variant test pins the whole mapping, in particular
// the creator, which comes from Details.Creator.
func baseDetail(param esiapi.FreelanceJobsDetailConfigurationParametersValue) *esiapi.FreelanceJobsDetail {
	return &esiapi.FreelanceJobsDetail{
		AccessAndVisibility: esiapi.FreelanceJobsDetailAccessandvisibility{AclProtected: true},
		Configuration: esiapi.FreelanceJobsDetailConfiguration{
			Method:     "test_method",
			Parameters: map[string]esiapi.FreelanceJobsDetailConfigurationParametersValue{"test_param": param},
			Version:    3,
		},
		Details: esiapi.FreelanceJobsDetailDetails{
			Career:  "Exploration",
			Created: time.Unix(4000, 0).UTC(),
			Creator: esiapi.FreelanceJobsDetailCreator{
				Character:   esiapi.FreelanceJobsDetailCreatorcharacter{Id: 998877, Name: "Creator Pilot"},
				Corporation: esiapi.FreelanceJobsDetailCreatorcorporation{Id: 98000002, Name: "Creator Corp"},
			},
			Description: "A test job",
		},
		Id:           "job-detail-1",
		LastModified: time.Unix(5000, 0).UTC(),
		Name:         "Test Job Detail",
		Progress:     esiapi.FreelanceJobsDetailProgress{Current: 1, Desired: 2},
		State:        "Active",
	}
}

// detailJSON is baseDetail's mapping with param standing for the one
// configuration parameter's JSON.
func detailJSON(param string) string {
	return `{"jobId":"job-detail-1","name":"Test Job Detail","state":"Active","lastModified":"1970-01-01T01:23:20Z",` +
		`"progress":{"current":1,"desired":2},` +
		`"configuration":{"method":"test_method","parameters":{"test_param":` + param + `},"version":3},` +
		`"creator":{"character":{"id":998877,"name":"Creator Pilot"},"corporation":{"id":98000002,"name":"Creator Corp"}},` +
		`"details":{"career":"Exploration","created":"1970-01-01T01:06:40Z","description":"A test job"},` +
		`"accessAndVisibility":{"aclProtected":true}}`
}

func TestGet_ConfigurationVariants(t *testing.T) {
	for _, tc := range []struct {
		name  string
		param esiapi.FreelanceJobsDetailConfigurationParametersValue
		want  string
	}{
		{"boolean", esiapi.FreelanceJobsDetailConfigurationParametersValue{
			Boolean: &esiapi.Boolean{Boolean: &esiapi.FreelanceJobsDetailParameterboolean{Value: true}},
		}, `{"kind":"boolean","booleanValue":true}`},
		{"boolean false is kept", esiapi.FreelanceJobsDetailConfigurationParametersValue{
			Boolean: &esiapi.Boolean{Boolean: &esiapi.FreelanceJobsDetailParameterboolean{Value: false}},
		}, `{"kind":"boolean","booleanValue":false}`},
		{"corporation item delivery", esiapi.FreelanceJobsDetailConfigurationParametersValue{
			CorporationItemDelivery: &esiapi.CorporationItemDelivery{
				CorporationItemDelivery: &esiapi.FreelanceJobsDetailParametercorporationitemdelivery{
					CorporationOfficeLocation: esiapi.FreelanceJobsDetailParametermatcher{
						Values: []esiapi.FreelanceJobsDetailParametermatchervalue{{ValueType: "station_id", Values: []string{"60003760"}}},
					},
					ItemType: esiapi.FreelanceJobsDetailParametermatcher{
						Values: []esiapi.FreelanceJobsDetailParametermatchervalue{{ValueType: "type_id", Values: []string{"34", "35"}}},
					},
				},
			},
		}, `{"kind":"corporation_item_delivery","corporationItemDelivery":{` +
			`"corporationOfficeLocation":{"values":[{"valueType":"station_id","values":["60003760"]}]},` +
			`"itemType":{"values":[{"valueType":"type_id","values":["34","35"]}]}}}`},
		{"matcher", esiapi.FreelanceJobsDetailConfigurationParametersValue{
			Matcher: &esiapi.Matcher{Matcher: &esiapi.FreelanceJobsDetailParametermatcher{
				Values: []esiapi.FreelanceJobsDetailParametermatchervalue{{ValueType: "region_id", Values: []string{"10000002"}}},
			}},
		}, `{"kind":"matcher","matcher":{"values":[{"valueType":"region_id","values":["10000002"]}]}}`},
		{"options", esiapi.FreelanceJobsDetailConfigurationParametersValue{
			Options: &esiapi.Options{Options: &esiapi.FreelanceJobsDetailParameteroptions{Selected: []string{"opt-a", "opt-b"}}},
		}, `{"kind":"options","options":{"selected":["opt-a","opt-b"]}}`},
		{"unrecognized variant", esiapi.FreelanceJobsDetailConfigurationParametersValue{}, `{"kind":""}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := &fakePublicESI{detail: baseDetail(tc.param)}

			out, err := service(t, &fakeCharacterESI{}, p).Get(context.Background(), freelancejob.GetInput{JobID: "job-detail-1"})
			if err != nil {
				t.Fatalf("Get returned error: %v", err)
			}
			if got, want := jsonOf(t, out), detailJSON(tc.want); got != want {
				t.Errorf("out = %s, want %s", got, want)
			}
			if p.gotJobID != "job-detail-1" {
				t.Errorf("asked about job %q, want job-detail-1", p.gotJobID)
			}
		})
	}
}

// Optional parts of a job (reward, contribution limits, dates, broadcast
// locations, age restrictions) are all mapped when present.
func TestGet_MapsEveryOptionalPart(t *testing.T) {
	d := baseDetail(esiapi.FreelanceJobsDetailConfigurationParametersValue{})
	d.Reward = &esiapi.FreelanceJobsDetailReward{Initial: 1000, Remaining: 400}
	limit, per, sub := int64(5), 12.5, int64(9)
	mult := 1.5
	d.Contribution = &esiapi.FreelanceJobsDetailContribution{
		ContributionPerParticipantLimit: &limit, MaxCommittedParticipants: 20,
		RewardPerContribution: &per, SubmissionLimit: &sub, SubmissionMultiplier: &mult,
	}
	expires, finished := time.Unix(6000, 0).UTC(), time.Unix(7000, 0).UTC()
	d.Details.Expires, d.Details.Finished = &expires, &finished
	minAge, maxAge := int64(30), int64(365)
	d.AccessAndVisibility.BroadcastLocations = []esiapi.FreelanceJobsDetailBroadcastlocations{{Id: 30000142, Name: "Jita"}}
	d.AccessAndVisibility.Restrictions = &esiapi.FreelanceJobsDetailRestrictions{MinimumAge: &minAge, MaximumAge: &maxAge}
	p := &fakePublicESI{detail: d}

	out, err := service(t, &fakeCharacterESI{}, p).Get(context.Background(), freelancejob.GetInput{JobID: "job-detail-1"})
	if err != nil {
		t.Fatalf("Get returned error: %v", err)
	}
	want := `{"jobId":"job-detail-1","name":"Test Job Detail","state":"Active","lastModified":"1970-01-01T01:23:20Z",` +
		`"progress":{"current":1,"desired":2},"reward":{"initial":1000,"remaining":400},` +
		`"configuration":{"method":"test_method","parameters":{"test_param":{"kind":""}},"version":3},` +
		`"contribution":{"contributionPerParticipantLimit":5,"maxCommittedParticipants":20,"rewardPerContribution":12.5,"submissionLimit":9,"submissionMultiplier":1.5},` +
		`"creator":{"character":{"id":998877,"name":"Creator Pilot"},"corporation":{"id":98000002,"name":"Creator Corp"}},` +
		`"details":{"career":"Exploration","created":"1970-01-01T01:06:40Z","description":"A test job","expires":"1970-01-01T01:40:00Z","finished":"1970-01-01T01:56:40Z"},` +
		`"accessAndVisibility":{"aclProtected":true,"broadcastLocations":[{"systemId":30000142,"name":"Jita"}],"restrictions":{"minimumAge":30,"maximumAge":365}}}`
	if got := jsonOf(t, out); got != want {
		t.Errorf("out = %s, want %s", got, want)
	}
}

func TestList_MapsFieldsAndForwardsCursorAndFilter(t *testing.T) {
	after, before := "list-after", "list-before"
	p := &fakePublicESI{
		jobs:   []esiapi.FreelanceJobsDetailFreelancejob{job("job-1", "Test Job", 10, 100, &esiapi.FreelanceJobsDetailReward{Initial: 1000000, Remaining: 500000})},
		cursor: &esiapi.Cursor{After: &after, Before: &before},
	}

	out, err := service(t, &fakeCharacterESI{}, p).List(context.Background(),
		freelancejob.ListInput{After: "a", Before: "b", Limit: 40, CorporationID: 98000001})
	if err != nil {
		t.Fatalf("List returned error: %v", err)
	}
	want := `{"jobs":[` + jobJSON + `],"nextAfter":"list-after","nextBefore":"list-before"}`
	if got := jsonOf(t, out); got != want {
		t.Errorf("out = %s, want %s", got, want)
	}
	if p.gotAfter != "a" || p.gotBefore != "b" || p.gotLimit != 40 || p.gotCorporationID != 98000001 {
		t.Errorf("forwarded after=%q before=%q limit=%d corp=%d, want a/b/40/98000001", p.gotAfter, p.gotBefore, p.gotLimit, p.gotCorporationID)
	}
}

func TestList_NoCursorOrFilterStaysAbsent(t *testing.T) {
	p := &fakePublicESI{}

	out, err := service(t, &fakeCharacterESI{}, p).List(context.Background(), freelancejob.ListInput{})
	if err != nil {
		t.Fatalf("List returned error: %v", err)
	}
	if got, want := jsonOf(t, out), `{"jobs":[]}`; got != want {
		t.Errorf("out = %s, want %s", got, want)
	}
	if p.gotAfter != "" || p.gotBefore != "" || p.gotLimit != 0 || p.gotCorporationID != 0 {
		t.Errorf("forwarded after=%q before=%q limit=%d corp=%d, want none given", p.gotAfter, p.gotBefore, p.gotLimit, p.gotCorporationID)
	}
}

func TestPrivateOperations_UnknownCharacter(t *testing.T) {
	keyring.MockInit()
	store := config.NewStoreAt(t.TempDir() + "/config.json")
	open := func(context.Context, int32) (*fakeCharacterESI, error) {
		t.Fatal("no ESI client should be opened for an unknown character")
		return nil, nil
	}
	svc := freelancejob.New(open, func() *fakePublicESI { return &fakePublicESI{} }, store)
	ctx := context.Background()

	for name, call := range map[string]func() error{
		"list character freelance jobs": func() error {
			_, err := svc.CharacterJobs(ctx, freelancejob.CharacterJobsInput{CharacterID: 999})
			return err
		},
		"get character freelance job participation": func() error {
			_, err := svc.Participation(ctx, freelancejob.ParticipationInput{CharacterID: 999, JobID: "j"})
			return err
		},
		"list corporation freelance jobs": func() error {
			_, err := svc.CorporationJobs(ctx, freelancejob.CorporationJobsInput{CharacterID: 999, CorporationID: 1})
			return err
		},
		"list corporation freelance job participants": func() error {
			_, err := svc.Participants(ctx, freelancejob.ParticipantsInput{CharacterID: 999, CorporationID: 1, JobID: "j"})
			return err
		},
	} {
		err := call()
		if !errors.Is(err, character.ErrNotFound) {
			t.Errorf("%s: err = %v, want wrapping character.ErrNotFound", name, err)
		}
		if want := name + " for character 999: character not found"; err != nil && err.Error() != want {
			t.Errorf("%s: err = %q, want %q", name, err, want)
		}
	}
}

// A failed ESI client build is reported, wrapped so errors.Is finds the cause.
func TestPrivateOperations_PropagateOpenError(t *testing.T) {
	open := func(context.Context, int32) (*fakeCharacterESI, error) { return nil, errBoom }
	svc := freelancejob.New(open, func() *fakePublicESI { return &fakePublicESI{} }, storeWithPilot(t))
	ctx := context.Background()

	for name, call := range map[string]func() error{
		"list_character_freelance_jobs": func() error {
			_, err := svc.CharacterJobs(ctx, freelancejob.CharacterJobsInput{CharacterID: 7})
			return err
		},
		"get_character_freelance_job_participation": func() error {
			_, err := svc.Participation(ctx, freelancejob.ParticipationInput{CharacterID: 7, JobID: "j"})
			return err
		},
		"list_corporation_freelance_jobs": func() error {
			_, err := svc.CorporationJobs(ctx, freelancejob.CorporationJobsInput{CharacterID: 7, CorporationID: 1})
			return err
		},
		"list_corporation_freelance_job_participants": func() error {
			_, err := svc.Participants(ctx, freelancejob.ParticipantsInput{CharacterID: 7, CorporationID: 1, JobID: "j"})
			return err
		},
	} {
		if err := call(); !errors.Is(err, errBoom) {
			t.Errorf("%s: err = %v, want wrapping errBoom", name, err)
		}
	}
}

func TestOperations_PropagateESIErrors(t *testing.T) {
	svc := service(t, &fakeCharacterESI{err: errBoom}, &fakePublicESI{err: errBoom})
	ctx := context.Background()
	for name, call := range map[string]func() error{
		"list_character_freelance_jobs": func() error {
			_, err := svc.CharacterJobs(ctx, freelancejob.CharacterJobsInput{CharacterID: 7})
			return err
		},
		"get_character_freelance_job_participation": func() error {
			_, err := svc.Participation(ctx, freelancejob.ParticipationInput{CharacterID: 7, JobID: "j"})
			return err
		},
		"list_corporation_freelance_jobs": func() error {
			_, err := svc.CorporationJobs(ctx, freelancejob.CorporationJobsInput{CharacterID: 7, CorporationID: 1})
			return err
		},
		"list_corporation_freelance_job_participants": func() error {
			_, err := svc.Participants(ctx, freelancejob.ParticipantsInput{CharacterID: 7, CorporationID: 1, JobID: "j"})
			return err
		},
		"get_freelance_job": func() error {
			_, err := svc.Get(ctx, freelancejob.GetInput{JobID: "j"})
			return err
		},
		"list_freelance_jobs": func() error {
			_, err := svc.List(ctx, freelancejob.ListInput{})
			return err
		},
	} {
		if err := call(); !errors.Is(err, errBoom) {
			t.Errorf("%s: err = %v, want wrapping errBoom", name, err)
		}
	}
}
