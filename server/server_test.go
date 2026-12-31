package server_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"

	"github.com/rusher2004/new-eden-agent-toolkit/operation"
	"github.com/rusher2004/new-eden-agent-toolkit/server"
)

var errBoom = errors.New("boom")

// fakeESI fakes the public server and meta calls; err is returned by every call.
type fakeESI struct {
	status    *esiapi.Status
	changelog *esiapi.MetaChangelog
	dates     *esiapi.MetaCompatibilityDates
	name      *esiapi.MetaName
	routes    *esiapi.MetaStatus
	err       error
}

func (f fakeESI) Status(context.Context) (*esiapi.Status, error) { return f.status, f.err }
func (f fakeESI) MetaChangelog(context.Context) (*esiapi.MetaChangelog, error) {
	return f.changelog, f.err
}
func (f fakeESI) MetaCompatibilityDates(context.Context) (*esiapi.MetaCompatibilityDates, error) {
	return f.dates, f.err
}
func (f fakeESI) MetaName(context.Context) (*esiapi.MetaName, error) { return f.name, f.err }
func (f fakeESI) MetaStatus(context.Context) (*esiapi.MetaStatus, error) {
	return f.routes, f.err
}

func service(c fakeESI) *server.Service { return server.New(func() fakeESI { return c }) }

func jsonOf(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return string(b)
}

func TestStatus_MapsFields(t *testing.T) {
	startTime := time.Date(2026, 7, 25, 11, 0, 0, 0, time.UTC)
	c := fakeESI{status: &esiapi.Status{Players: 23456, ServerVersion: "1234567", StartTime: startTime, Vip: true}}

	out, err := service(c).Status(context.Background(), server.StatusInput{})
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	want := `{"players":23456,"serverVersion":"1234567","startTime":"2026-07-25T11:00:00Z","vip":true}`
	if got := jsonOf(t, out); got != want {
		t.Errorf("out = %s, want %s", got, want)
	}
}

func TestStatus_PropagatesError(t *testing.T) {
	_, err := service(fakeESI{err: errBoom}).Status(context.Background(), server.StatusInput{})
	if !errors.Is(err, errBoom) {
		t.Fatalf("err = %v, want wrapping %v", err, errBoom)
	}
	if want := "get status: boom"; err.Error() != want {
		t.Errorf("err = %q, want %q", err, want)
	}
}

func TestEsiChangelog_MapsFields(t *testing.T) {
	c := fakeESI{changelog: &esiapi.MetaChangelog{Changelog: map[string][]esiapi.MetaChangelogEntry{
		"2026-07-01": {{CompatibilityDate: "2026-07-01", Description: "Added a thing", Method: "GET", Path: "/foo", Type: "added"}},
	}}}

	out, err := service(c).EsiChangelog(context.Background(), server.EsiChangelogInput{})
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	want := `{"changelog":{"2026-07-01":[{"compatibilityDate":"2026-07-01","description":"Added a thing","method":"GET","path":"/foo","type":"added"}]}}`
	if got := jsonOf(t, out); got != want {
		t.Errorf("out = %s, want %s", got, want)
	}
}

func TestEsiChangelog_PropagatesError(t *testing.T) {
	_, err := service(fakeESI{err: errBoom}).EsiChangelog(context.Background(), server.EsiChangelogInput{})
	if !errors.Is(err, errBoom) {
		t.Fatalf("err = %v, want wrapping %v", err, errBoom)
	}
	if want := "get esi changelog: boom"; err.Error() != want {
		t.Errorf("err = %q, want %q", err, want)
	}
}

func TestEsiCompatibilityDates_MapsFields(t *testing.T) {
	c := fakeESI{dates: &esiapi.MetaCompatibilityDates{CompatibilityDates: []string{"2026-01-01", "2026-07-01"}}}

	out, err := service(c).EsiCompatibilityDates(context.Background(), server.EsiCompatibilityDatesInput{})
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	if got, want := jsonOf(t, out), `{"compatibilityDates":["2026-01-01","2026-07-01"]}`; got != want {
		t.Errorf("out = %s, want %s", got, want)
	}
}

func TestEsiCompatibilityDates_PropagatesError(t *testing.T) {
	_, err := service(fakeESI{err: errBoom}).EsiCompatibilityDates(context.Background(), server.EsiCompatibilityDatesInput{})
	if !errors.Is(err, errBoom) {
		t.Fatalf("err = %v, want wrapping %v", err, errBoom)
	}
	if want := "list esi compatibility dates: boom"; err.Error() != want {
		t.Errorf("err = %q, want %q", err, want)
	}
}

func TestEsiName_MapsFields(t *testing.T) {
	c := fakeESI{name: &esiapi.MetaName{Current: "ESI", History: []esiapi.MetaNameEntry{{Date: "2016-01-01", Name: "CREST"}}}}

	out, err := service(c).EsiName(context.Background(), server.EsiNameInput{})
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	if got, want := jsonOf(t, out), `{"current":"ESI","history":[{"date":"2016-01-01","name":"CREST"}]}`; got != want {
		t.Errorf("out = %s, want %s", got, want)
	}
}

func TestEsiName_PropagatesError(t *testing.T) {
	_, err := service(fakeESI{err: errBoom}).EsiName(context.Background(), server.EsiNameInput{})
	if !errors.Is(err, errBoom) {
		t.Fatalf("err = %v, want wrapping %v", err, errBoom)
	}
	if want := "get esi name: boom"; err.Error() != want {
		t.Errorf("err = %q, want %q", err, want)
	}
}

func TestEsiStatus_MapsFields(t *testing.T) {
	c := fakeESI{routes: &esiapi.MetaStatus{Routes: []esiapi.MetaStatusRoute{{Method: "GET", Path: "/characters/{character_id}/", Status: "green"}}}}

	out, err := service(c).EsiStatus(context.Background(), server.EsiStatusInput{})
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	if got, want := jsonOf(t, out), `{"routes":[{"method":"GET","path":"/characters/{character_id}/","status":"green"}]}`; got != want {
		t.Errorf("out = %s, want %s", got, want)
	}
}

func TestEsiStatus_PropagatesError(t *testing.T) {
	_, err := service(fakeESI{err: errBoom}).EsiStatus(context.Background(), server.EsiStatusInput{})
	if !errors.Is(err, errBoom) {
		t.Fatalf("err = %v, want wrapping %v", err, errBoom)
	}
	if want := "get esi status: boom"; err.Error() != want {
		t.Errorf("err = %q, want %q", err, want)
	}
}

func TestOperations_AreReadsOnThePublicClient(t *testing.T) {
	ops := service(fakeESI{}).Operations()
	got := map[string]bool{}
	for _, op := range ops {
		got[op.Name] = true
		if op.Kind != operation.Read {
			t.Errorf("%s kind = %v, want Read", op.Name, op.Kind)
		}
	}
	for _, name := range []string{"get_status", "get_esi_status", "get_esi_changelog", "get_esi_name", "list_esi_compatibility_dates"} {
		if !got[name] {
			t.Errorf("missing operation %s", name)
		}
	}
	if len(ops) != 5 {
		t.Errorf("%d operations, want 5", len(ops))
	}
}
