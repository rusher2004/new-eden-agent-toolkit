package route_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"

	"github.com/rusher2004/new-eden-agent-toolkit/operation"
	"github.com/rusher2004/new-eden-agent-toolkit/route"
)

// fakeESI fakes get_route's one ESI call and records its arguments.
type fakeESI struct {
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
	return route.New(func() *fakeESI { return fake }, names)
}

// run calls the operation the way an adapter does: decode the JSON input,
// run, encode the output.
func run(t *testing.T, svc *route.Service, tool, input string) (string, error) {
	t.Helper()
	for _, op := range svc.Operations() {
		if op.Name != tool {
			continue
		}
		in, err := op.Decode([]byte(input))
		if err != nil {
			t.Fatalf("%s: decoding %s: %v", tool, input, err)
		}
		out, err := op.Run(context.Background(), in)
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
	ops := newService(&fakeESI{}, nil).Operations()
	if len(ops) != 1 || ops[0].Name != "get_route" || ops[0].Kind != operation.Read {
		t.Errorf("operations = %+v, want one Read get_route", ops)
	}
}

func TestGetRoute_PinsFullOutputAndPassesEveryInputToESI(t *testing.T) {
	fake := &fakeESI{route: []int64{30000142, 30000144, 30000145}}
	names := fakeNames{30000142: "Jita", 30000144: "Perimeter", 30000145: "Urlen"}
	got, err := run(t, newService(fake, names), "get_route", `{
		"originSystemId":30000142,"destinationSystemId":30000145,"avoidSystems":[30000200],
		"connections":[{"from":30000142,"to":30000144}],"preference":"secure","securityPenalty":1}`)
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
	if fake.gotPreference == nil || *fake.gotPreference != "secure" || fake.gotSecurityPenalty == nil || *fake.gotSecurityPenalty != 1 {
		t.Errorf("preference = %v, security penalty = %v, want secure and 1", fake.gotPreference, fake.gotSecurityPenalty)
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
