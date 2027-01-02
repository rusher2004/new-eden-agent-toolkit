package route_test

import (
	"context"
	"errors"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"

	"github.com/rusher2004/new-eden-agent-toolkit/config"
	"github.com/rusher2004/new-eden-agent-toolkit/operation"
	"github.com/rusher2004/new-eden-agent-toolkit/route"
	"github.com/rusher2004/new-eden-agent-toolkit/sde"
	"github.com/rusher2004/new-eden-agent-toolkit/sde/sdetest"
)

// fakeESI fakes get_route's one ESI call and records its arguments. Any other
// public call panics on the nil embedded interface.
type fakeESI struct {
	*world
	route []int64
	err   error

	calls                     int
	gotOrigin, gotDestination int64
	gotAvoid                  []int64
	gotConnections            []esiapi.RouteConnection
	gotPreference             *string
	gotSecurityPenalty        *int64
}

func (f *fakeESI) Route(_ context.Context, originSystemID, destinationSystemID int64, avoidSystems []int64, connections []esiapi.RouteConnection, preference *string, securityPenalty *int64) ([]int64, error) {
	f.calls++
	f.gotOrigin, f.gotDestination = originSystemID, destinationSystemID
	f.gotAvoid, f.gotConnections, f.gotPreference, f.gotSecurityPenalty = avoidSystems, connections, preference, securityPenalty
	return f.route, f.err
}

// emptySDE is an SDE with nothing in it, for operations that read none.
type emptySDE struct{ *sde.Store }

// fixtureSDE is the shared fixture (Jita, Hakonen, NL6V-7 and PF-QHK, and the
// Nomad's and the Archon's data) with a stargate between Jita and Hakonen,
// counting the reads of the system list.
type fixtureSDE struct {
	*sde.Store
	systemReads int
}

func (f *fixtureSDE) RoutingSystems(ctx context.Context, ua string) ([]sde.RoutingSystem, error) {
	f.systemReads++
	return f.Store.RoutingSystems(ctx, ua)
}

func (f *fixtureSDE) StargateConnections(context.Context, string) ([][2]int64, error) {
	return [][2]int64{{jita, hakonen}, {hakonen, jita}}, nil
}

func newFixtureSDE(t *testing.T) *fixtureSDE {
	t.Helper()
	return &fixtureSDE{Store: sdetest.NewStore(t, sdetest.Fixture("industry"), sdetest.Fixture("readiness"))}
}

const (
	pilot   int32 = 90000001
	jita    int64 = 30000142
	hakonen int64 = 30001448
	nl6v7   int64 = 30000855
	pfqhk   int64 = 30001324
)

// savedConfig is a real config store in a temp directory, counting the
// Updates asked of it.
type savedConfig struct {
	*config.Store
	updates int
}

func (s *savedConfig) Update(change func(*config.Config) error) ([]config.Change, error) {
	s.updates++
	return s.Store.Update(change)
}

func newConfig(t *testing.T, cfg config.Config) *savedConfig {
	t.Helper()
	store := config.NewStoreAt(filepath.Join(t.TempDir(), "config.json"))
	if err := store.Save(cfg); err != nil {
		t.Fatal(err)
	}
	return &savedConfig{Store: store}
}

// fakeNames resolves the IDs it has a name for and drops the rest, as the SDE
// namers do.
type fakeNames map[int64]string

func (f fakeNames) SystemNames(_ context.Context, ids []int64) map[int64]string {
	out := map[int64]string{}
	for _, id := range ids {
		if n, ok := f[id]; ok {
			out[id] = n
		}
	}
	return out
}

func newService(fake *fakeESI, names fakeNames) *route.Service {
	return route.New(func(context.Context, int32) (*world, error) { return nil, errors.New("get_route needs no character") },
		func() *fakeESI { return fake }, &savedConfig{}, names, emptySDE{}, "test")
}

// run calls the operation the way an adapter does: decode the JSON input,
// run, encode the output.
func run(t *testing.T, svc *route.Service, tool, input string) (string, error) {
	t.Helper()
	return runWith(t, context.Background(), svc, tool, input)
}

func runWith(t *testing.T, ctx context.Context, svc *route.Service, tool, input string) (string, error) {
	t.Helper()
	for _, op := range svc.Operations() {
		if op.Name != tool {
			continue
		}
		in, err := op.Decode([]byte(input))
		if err != nil {
			t.Fatalf("%s: decoding %s: %v", tool, input, err)
		}
		out, err := op.Run(ctx, in)
		if err != nil {
			return "", err
		}
		raw, err := op.EncodeOutput(out)
		if err != nil {
			t.Fatalf("%s: encoding output: %v", tool, err)
		}
		return string(raw), nil
	}
	t.Fatalf("service has no operation %q", tool)
	return "", nil
}

func TestOperations_NamesAndKinds(t *testing.T) {
	got := map[string]operation.Kind{}
	for _, op := range newService(&fakeESI{}, nil).Operations() {
		got[op.Name] = op.Kind
	}
	want := map[string]operation.Kind{"get_route": operation.Read, "plan_jump_route": operation.Read, "list_routes": operation.Read,
		"save_route": operation.Write, "delete_route": operation.Write}
	if !maps.Equal(got, want) {
		t.Errorf("operations = %v, want %v", got, want)
	}
}

func TestGetRoute_PinsFullOutputAndPassesEveryInputToESI(t *testing.T) {
	fake := &fakeESI{route: []int64{30000142, 30000144, 30000145}}
	names := fakeNames{30000142: "Jita", 30000144: "Perimeter", 30000145: "Urlen"}
	got, err := run(t, newService(fake, names), "get_route", `{
		"originSystemId":30000142,"destinationSystemId":30000145,"avoidSystems":[30000200],
		"connections":[{"from":30000142,"to":30000144}],"preference":"Safer","securityPenalty":1}`)
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	want := `{"destinationSystemId":30000145,"destinationSystemName":"Urlen","originSystemId":30000142,"originSystemName":"Jita",` +
		`"route":[30000142,30000144,30000145],"routeNames":["Jita","Perimeter","Urlen"]}`
	if got != want {
		t.Errorf("result = %s, want %s", got, want)
	}
	if fake.gotOrigin != 30000142 || fake.gotDestination != 30000145 || !slices.Equal(fake.gotAvoid, []int64{30000200}) {
		t.Errorf("ESI got %d -> %d avoiding %v", fake.gotOrigin, fake.gotDestination, fake.gotAvoid)
	}
	if len(fake.gotConnections) != 1 || fake.gotConnections[0].From != 30000142 || fake.gotConnections[0].To != 30000144 {
		t.Errorf("connections = %+v, want one 30000142 -> 30000144", fake.gotConnections)
	}
	if fake.gotPreference == nil || *fake.gotPreference != "Safer" || fake.gotSecurityPenalty == nil || *fake.gotSecurityPenalty != 1 {
		t.Errorf("preference = %v, security penalty = %v, want Safer and 1", fake.gotPreference, fake.gotSecurityPenalty)
	}
}

// Omitted inputs reach ESI as omitted: no avoided systems, no connections, and
// a preference and security penalty that are nil, not "" or 0.
func TestGetRoute_OmittedInputsStayOmitted(t *testing.T) {
	fake := &fakeESI{route: []int64{30000142, 30000144}}
	got, err := run(t, newService(fake, fakeNames{30000142: "Jita"}), "get_route", `{"originSystemId":30000142,"destinationSystemId":30000144}`)
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	// A system the SDE has no name for keeps its place in routeNames, empty.
	want := `{"destinationSystemId":30000144,"originSystemId":30000142,"originSystemName":"Jita","route":[30000142,30000144],"routeNames":["Jita",""]}`
	if got != want {
		t.Errorf("result = %s, want %s", got, want)
	}
	if fake.gotPreference != nil || fake.gotSecurityPenalty != nil || len(fake.gotAvoid) != 0 || len(fake.gotConnections) != 0 {
		t.Errorf("ESI got preference %v, penalty %v, avoid %v, connections %v, want all omitted", fake.gotPreference, fake.gotSecurityPenalty, fake.gotAvoid, fake.gotConnections)
	}
}

func TestGetRoute_NoNamesResolvedOmitsRouteNames(t *testing.T) {
	fake := &fakeESI{route: []int64{999999997, 999999998, 999999999}}
	got, err := run(t, newService(fake, fakeNames{}), "get_route", `{"originSystemId":999999997,"destinationSystemId":999999999}`)
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	// A total miss must not serialize an all-empty list a consumer could read as
	// "confirmed unnamed".
	want := `{"destinationSystemId":999999999,"originSystemId":999999997,"route":[999999997,999999998,999999999]}`
	if got != want {
		t.Errorf("result = %s, want %s", got, want)
	}
}

func TestGetRoute_ESIErrorKeepsTodaysText(t *testing.T) {
	wantErr := errors.New("boom")
	_, err := run(t, newService(&fakeESI{err: wantErr}, nil), "get_route", `{"originSystemId":1,"destinationSystemId":2}`)
	if !errors.Is(err, wantErr) || !strings.HasPrefix(err.Error(), "get route: ") || err.Error() != "get route: boom" {
		t.Errorf("err = %v, want \"get route: boom\" wrapping the ESI error", err)
	}
}

// An unknown system is ESI's verdict, passed through with today's text.
func TestGetRoute_UnknownSystemIsESIsError(t *testing.T) {
	fake := &fakeESI{err: errors.New("ESI returned HTTP 404: Not Found")}
	_, err := run(t, newService(fake, nil), "get_route", `{"originSystemId":1,"destinationSystemId":2}`)
	if err == nil || err.Error() != "get route: ESI returned HTTP 404: Not Found" {
		t.Errorf("err = %v, want \"get route: ESI returned HTTP 404: Not Found\"", err)
	}
}

// saving returns a Service over a config store and the fixture SDE, for the
// saved-route operations, which open no ESI client.
func saving(t *testing.T, store *savedConfig) *route.Service {
	t.Helper()
	return route.New(func(context.Context, int32) (*world, error) {
		t.Error("a character's client was opened")
		return nil, errors.New("no client")
	}, func() *fakeESI {
		t.Error("a public client was opened")
		return nil
	}, store, fakeNames{}, newFixtureSDE(t), "test")
}

func TestSaveRoute_NamesSystemsAndKeepsWhatIsLeftOut(t *testing.T) {
	store := newConfig(t, config.Config{})
	svc := saving(t, store)
	got, err := run(t, svc, "save_route", `{"name":" Jita to PF ","systems":["jita"," Hakonen ","NL6V-7","PF-QHK"],"shipClass":"jump_freighter","notes":" Hakonen is quiet. "}`)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"changes":[{"entry":"jita to pf","file":"routes.yaml","new":"added"}],"route":{"name":"Jita to PF","notes":"Hakonen is quiet.","shipClass":"jump_freighter",` +
		`"waypoints":[{"id":30000142,"name":"Jita"},{"id":30001448,"name":"Hakonen"},{"id":30000855,"name":"NL6V-7"},{"id":30001324,"name":"PF-QHK"}]}}`
	if got != want {
		t.Errorf("first save = %s, want %s", got, want)
	}

	// Saved again in other letters with no notes or ship class: the name, the
	// notes and the class stay as they were.
	got, err = run(t, svc, "save_route", `{"name":"JITA TO pf","systems":["Jita","NL6V-7","PF-QHK"]}`)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(got, `"field":`) != 1 || !strings.Contains(got, `"field":"waypoints"`) ||
		!strings.Contains(got, `"route":{"name":"Jita to PF","notes":"Hakonen is quiet.","shipClass":"jump_freighter",`+
			`"waypoints":[{"id":30000142,"name":"Jita"},{"id":30000855,"name":"NL6V-7"},{"id":30001324,"name":"PF-QHK"}]}`) {
		t.Errorf("second save = %s, want only the waypoints changed", got)
	}

	// The same again changes nothing, and says so with an empty list.
	got, err = run(t, svc, "save_route", `{"name":"Jita to PF","systems":["Jita","NL6V-7","PF-QHK"]}`)
	if err != nil || !strings.HasPrefix(got, `{"changes":[],`) {
		t.Errorf("unchanged save = %s, %v, want no changes", got, err)
	}

	// Notes given as "" clear them; leaving them out is what keeps them.
	got, err = run(t, svc, "save_route", `{"name":"Jita to PF","systems":["Jita","NL6V-7","PF-QHK"],"notes":""}`)
	if err != nil || strings.Contains(got, `"notes":"`) {
		t.Errorf("save with empty notes = %s, %v, want the notes gone", got, err)
	}
	if store.updates != 4 {
		t.Errorf("Update ran %d times, want once per save", store.updates)
	}
}

// What is wrong with a route is found before the config is touched.
func TestSaveRoute_BadInputNeverUpdates(t *testing.T) {
	for _, tc := range []struct{ name, in, want string }{
		{"no name", `{"name":"  ","systems":["Jita","PF-QHK"]}`, "save route: name is required"},
		{"unknown system", `{"name":"X","systems":["Jita","Nowhere"]}`, `save route: unknown system "Nowhere"`},
		{"one system", `{"name":"X","systems":["Jita"]}`, `save route: route "X" needs at least two systems`},
		{"no systems", `{"name":"X","systems":[]}`, `save route: route "X" needs at least two systems`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := newConfig(t, config.Config{})
			_, err := run(t, saving(t, store), "save_route", tc.in)
			if err == nil || err.Error() != tc.want || !errors.Is(err, operation.ErrInvalidInput) {
				t.Errorf("err = %v, want bad input %q", err, tc.want)
			}
			if store.updates != 0 {
				t.Errorf("Update ran %d times, want none", store.updates)
			}
		})
	}
}

func TestListRoutes_FileOrderAndNeverNull(t *testing.T) {
	if got, err := run(t, saving(t, newConfig(t, config.Config{})), "list_routes", `{}`); err != nil || got != `{"routes":[]}` {
		t.Errorf("no routes = %s, %v, want an empty list", got, err)
	}
	store := newConfig(t, config.Config{Routes: []config.Route{
		{Name: "Zulu", ShipClass: "carrier", Waypoints: []config.RouteWaypoint{{ID: nl6v7, Name: "NL6V-7"}, {ID: pfqhk, Name: "PF-QHK"}}},
		{Name: "Alpha", Waypoints: []config.RouteWaypoint{{ID: pfqhk}, {ID: nl6v7}}, Notes: "quiet"},
	}})
	got, err := run(t, saving(t, store), "list_routes", `{}`)
	want := `{"routes":[{"name":"Zulu","shipClass":"carrier","waypoints":[{"id":30000855,"name":"NL6V-7"},{"id":30001324,"name":"PF-QHK"}]},` +
		`{"name":"Alpha","notes":"quiet","waypoints":[{"id":30001324},{"id":30000855}]}]}`
	if err != nil || got != want {
		t.Errorf("routes = %s, %v, want %s", got, err, want)
	}
}

// delete_route finds out that a route is missing inside the store's lock: one
// Update, which fails and saves nothing.
func TestDeleteRoute(t *testing.T) {
	store := newConfig(t, config.Config{Routes: []config.Route{{Name: "JF out", Waypoints: []config.RouteWaypoint{{ID: jita}, {ID: hakonen}}}}})
	svc := saving(t, store)
	_, err := run(t, svc, "delete_route", `{"name":"Nope"}`)
	if err == nil || err.Error() != `no saved route named "Nope"` || !errors.Is(err, operation.ErrInvalidInput) {
		t.Errorf("err = %v, want bad input naming the route", err)
	}
	if cfg, err := store.Load(); err != nil || len(cfg.Routes) != 1 || store.updates != 1 {
		t.Errorf("routes = %+v, %v after %d updates, want the one route and one update", cfg.Routes, err, store.updates)
	}
	got, err := run(t, svc, "delete_route", `{"name":"jf OUT"}`)
	if err != nil || got != `{"deleted":"jf OUT"}` {
		t.Errorf("delete = %s, %v", got, err)
	}
	if cfg, err := store.Load(); err != nil || len(cfg.Routes) != 0 {
		t.Errorf("routes = %+v, %v, want none", cfg.Routes, err)
	}
}

// SystemIDs reads the system list even for no names, and only once.
func TestRouting_ReadsTheSystemListOnce(t *testing.T) {
	static := newFixtureSDE(t)
	r := route.NewRouting("test", static)
	if ids, err := r.SystemIDs(context.Background(), nil); err != nil || len(ids) != 0 || static.systemReads != 1 {
		t.Errorf("no names = %v, %v after %d reads, want none after one", ids, err, static.systemReads)
	}
	ids, err := r.SystemIDs(context.Background(), []string{" pf-qhk ", "Jita"})
	if err != nil || !slices.Equal(ids, []int64{pfqhk, jita}) || static.systemReads != 1 {
		t.Errorf("ids = %v, %v after %d reads, want PF-QHK and Jita from the first read", ids, err, static.systemReads)
	}
	if s, err := r.System(context.Background(), hakonen); err != nil || s.Name != "Hakonen" {
		t.Errorf("system = %+v, %v", s, err)
	}
	if _, err := r.System(context.Background(), 1); err == nil || err.Error() != "unknown solar system 1" {
		t.Errorf("err = %v, want unknown solar system 1", err)
	}
	g, err := r.RouteGraph(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if again, err := r.RouteGraph(context.Background()); err != nil || again != g {
		t.Errorf("second graph = %p, %v, want the first, %p", again, err, g)
	}
}
