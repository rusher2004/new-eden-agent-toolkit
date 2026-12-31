package cli_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"testing"

	urfave "github.com/urfave/cli/v3"

	"github.com/rusher2004/new-eden-agent-toolkit/cli"
	"github.com/rusher2004/new-eden-agent-toolkit/operation"
)

type demoNested struct {
	Note string `json:"note"`
}

type demoIn struct {
	CharacterID   int32       `json:"characterId" jsonschema:"the character to look up"`
	CorporationID int64       `json:"corporationId,omitempty"`
	Types         []int64     `json:"types,omitempty"`
	Nested        *demoNested `json:"nested,omitempty"`
}

type demoOut struct {
	CharacterID   int32   `json:"characterId"`
	CorporationID int64   `json:"corporationId"`
	Types         []int64 `json:"types"`
	Note          string  `json:"note,omitempty"`
}

const (
	demoName        = "demo_lookup"
	demoDescription = "Look up a demo character. Returns its corporation and types."
	demoFailingID   = 13
)

func demoOp() operation.Operation {
	return operation.New(demoName, demoDescription, operation.Read,
		func(ctx context.Context, in demoIn) (demoOut, error) {
			operation.Progress(ctx, "looking up the demo character")
			if in.CharacterID == demoFailingID {
				return demoOut{}, errors.New("demo failed")
			}
			out := demoOut{CharacterID: in.CharacterID, CorporationID: in.CorporationID, Types: in.Types}
			if out.Types == nil {
				out.Types = []int64{}
			}
			if in.Nested != nil {
				out.Note = in.Nested.Note
			}
			return out, nil
		})
}

// demoTable maps the demo operation to "demo lookup".
func demoTable() cli.Table {
	return cli.Table{
		Commands: map[string]cli.Command{demoName: {Path: []string{"demo", "lookup"}}},
		Groups:   map[string]string{"demo": "demo commands"},
	}
}

// staticSource returns ops as the run-time operations, counting calls.
func staticSource(calls *int, ops ...operation.Operation) cli.Source {
	return func(context.Context, func(string)) ([]operation.Operation, func() error, error) {
		*calls++
		return ops, func() error { return nil }, nil
	}
}

type result struct {
	stdout, stderr string
	code           int
}

// run builds the commands under a root whose exit handler does nothing, so
// the returned error carries the exit code instead of exiting the test.
func run(t *testing.T, cmds []*urfave.Command, stdin string, args ...string) result {
	t.Helper()
	var stdout, stderr bytes.Buffer
	root := &urfave.Command{
		Name:           "neat",
		Commands:       cmds,
		Writer:         &stdout,
		ErrWriter:      &stderr,
		Reader:         strings.NewReader(stdin),
		ExitErrHandler: func(context.Context, *urfave.Command, error) {},
	}
	err := root.Run(context.Background(), append([]string{"neat"}, args...))
	code := 0
	if err != nil {
		var ec urfave.ExitCoder
		if !errors.As(err, &ec) {
			t.Fatalf("Run returned %v, which carries no exit code", err)
		}
		if err.Error() != "" {
			t.Errorf("exit error has message %q; the leaf must print its error itself", err.Error())
		}
		code = ec.ExitCode()
	}
	return result{stdout: stdout.String(), stderr: stderr.String(), code: code}
}

func build(t *testing.T, ops ...operation.Operation) []*urfave.Command {
	t.Helper()
	var calls int
	cmds, err := cli.Build(demoTable(), ops, staticSource(&calls, ops...))
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	return cmds
}

// errorLine decodes stderr's last line as {"error": "..."}.
func errorLine(t *testing.T, stderr string) string {
	t.Helper()
	lines := strings.Split(strings.TrimRight(stderr, "\n"), "\n")
	last := lines[len(lines)-1]
	var e struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal([]byte(last), &e); err != nil || e.Error == "" {
		t.Fatalf("stderr's last line %q is not {\"error\": ...} (%v)", last, err)
	}
	if !strings.HasSuffix(stderr, "\n") {
		t.Errorf("stderr %q is not newline-terminated", stderr)
	}
	return e.Error
}

func TestBuild_RunsOperationWithFlags(t *testing.T) {
	res := run(t, build(t, demoOp()), "", "demo", "lookup", "--character", "7", "--corporation", "1000167")
	if res.code != 0 {
		t.Fatalf("exit %d, stderr %q", res.code, res.stderr)
	}
	want := `{"characterId":7,"corporationId":1000167,"types":[]}` + "\n"
	if res.stdout != want {
		t.Errorf("stdout = %q, want %q", res.stdout, want)
	}
}

func TestBuild_FlagNames(t *testing.T) {
	cmds := build(t, demoOp())
	leaf := cmds[0].Command("lookup")
	if leaf == nil {
		t.Fatal("no lookup command under demo")
	}
	var names []string
	for _, f := range leaf.Flags {
		names = append(names, f.Names()...)
	}
	for _, want := range []string{"character", "corporation", "types", "json", "pretty"} {
		if !slices.Contains(names, want) {
			t.Errorf("flags %v lack --%s", names, want)
		}
	}
	for _, bad := range []string{"nested", "note", "character-id", "characterId"} {
		if slices.Contains(names, bad) {
			t.Errorf("flags %v include --%s", names, bad)
		}
	}
}

func TestBuild_FlagNamingRule(t *testing.T) {
	type namingIn struct {
		AccessListID  int64    `json:"accessListId"`
		MarketGroupID int32    `json:"marketGroupID,omitempty"`
		TypeIDs       []int64  `json:"typeIds,omitempty"`
		IsBuyOrder    bool     `json:"isBuyOrder,omitempty"`
		Price         *float64 `json:"price,omitempty"`
		Names         []string `json:"names,omitempty"`
		Count         int      `json:"count,omitempty"` // int: no flag, --json only
		Skipped       string   `json:"-"`
	}
	op := operation.New(demoName, demoDescription, operation.Read,
		func(context.Context, namingIn) (demoOut, error) { return demoOut{}, nil })
	leaf := build(t, op)[0].Command("lookup")
	var got []string
	for _, f := range leaf.Flags {
		got = append(got, f.Names()...)
	}
	want := []string{"access-list", "market-group", "type-ids", "is-buy-order", "price", "names", "json", "pretty"}
	if !slices.Equal(got, want) {
		t.Errorf("flags = %v, want %v", got, want)
	}
}

func TestBuild_RepeatableSliceFlag(t *testing.T) {
	res := run(t, build(t, demoOp()), "", "demo", "lookup", "--character", "7", "--types", "34", "--types", "35")
	if res.code != 0 {
		t.Fatalf("exit %d, stderr %q", res.code, res.stderr)
	}
	want := `{"characterId":7,"corporationId":0,"types":[34,35]}` + "\n"
	if res.stdout != want {
		t.Errorf("stdout = %q, want %q", res.stdout, want)
	}
}

func TestBuild_JSONFromStdin(t *testing.T) {
	res := run(t, build(t, demoOp()), `{"characterId":7,"nested":{"note":"hi"}}`, "demo", "lookup", "--json", "-")
	if res.code != 0 {
		t.Fatalf("exit %d, stderr %q", res.code, res.stderr)
	}
	// Keys are sorted: EncodeOutput re-marshals the output after applying the
	// schema's defaults, as the MCP adapter does.
	want := `{"characterId":7,"corporationId":0,"note":"hi","types":[]}` + "\n"
	if res.stdout != want {
		t.Errorf("stdout = %q, want %q", res.stdout, want)
	}
}

func TestBuild_JSONInline(t *testing.T) {
	res := run(t, build(t, demoOp()), "", "demo", "lookup", "--json", `{"characterId":8}`)
	if res.code != 0 {
		t.Fatalf("exit %d, stderr %q", res.code, res.stderr)
	}
	if want := `{"characterId":8,"corporationId":0,"types":[]}` + "\n"; res.stdout != want {
		t.Errorf("stdout = %q, want %q", res.stdout, want)
	}
}

func TestBuild_EmptyOrMalformedStdinIsUsageError(t *testing.T) {
	for name, stdin := range map[string]string{"empty": "", "blank": " \n", "malformed": `{"characterId":`, "not an object": `[7]`} {
		t.Run(name, func(t *testing.T) {
			var calls int
			ops := []operation.Operation{demoOp()}
			cmds, err := cli.Build(demoTable(), ops, staticSource(&calls, ops...))
			if err != nil {
				t.Fatalf("Build: %v", err)
			}
			res := run(t, cmds, stdin, "demo", "lookup", "--json", "-")
			if res.code != 2 {
				t.Errorf("exit %d, want 2 (stderr %q)", res.code, res.stderr)
			}
			errorLine(t, res.stderr)
			if res.stdout != "" {
				t.Errorf("stdout = %q, want empty", res.stdout)
			}
			if calls != 0 {
				t.Errorf("source called %d times for bad input, want 0", calls)
			}
		})
	}
}

func TestBuild_NonNumericAndOutOfRangeIDIsUsageError(t *testing.T) {
	for _, v := range []string{"abc", "99999999999"} {
		t.Run(v, func(t *testing.T) {
			res := run(t, build(t, demoOp()), "", "demo", "lookup", "--character", v)
			if res.code != 2 {
				t.Errorf("exit %d, want 2 (stderr %q)", res.code, res.stderr)
			}
			if msg := errorLine(t, res.stderr); !strings.Contains(msg, v) {
				t.Errorf("error %q does not name the bad value %q", msg, v)
			}
			if res.stdout != "" {
				t.Errorf("stdout = %q, want empty", res.stdout)
			}
		})
	}
}

func TestBuild_UnknownFlagIsUsageError(t *testing.T) {
	res := run(t, build(t, demoOp()), "", "demo", "lookup", "--character", "7", "--bogus", "1")
	if res.code != 2 {
		t.Errorf("exit %d, want 2 (stderr %q)", res.code, res.stderr)
	}
	errorLine(t, res.stderr)
}

func TestBuild_PositionalArgumentIsUsageError(t *testing.T) {
	res := run(t, build(t, demoOp()), "", "demo", "lookup", "--character", "7", "extra")
	if res.code != 2 {
		t.Errorf("exit %d, want 2 (stderr %q)", res.code, res.stderr)
	}
	if msg := errorLine(t, res.stderr); !strings.Contains(msg, "extra") {
		t.Errorf("error %q does not name the argument", msg)
	}
}

func TestBuild_JSONWithFlagsIsUsageError(t *testing.T) {
	res := run(t, build(t, demoOp()), "", "demo", "lookup", "--json", `{"characterId":7}`, "--corporation", "1")
	if res.code != 2 {
		t.Errorf("exit %d, want 2 (stderr %q)", res.code, res.stderr)
	}
	if msg := errorLine(t, res.stderr); !strings.Contains(msg, "--corporation") {
		t.Errorf("error %q does not name the conflicting flag", msg)
	}
}

func TestBuild_MissingRequiredIsUsageError(t *testing.T) {
	res := run(t, build(t, demoOp()), "", "demo", "lookup", "--corporation", "1")
	if res.code != 2 {
		t.Errorf("exit %d, want 2 (stderr %q)", res.code, res.stderr)
	}
	// Given with flags, the message names the flag to pass, not the field.
	msg := errorLine(t, res.stderr)
	if !strings.Contains(msg, "--character") || strings.Contains(msg, "characterId") {
		t.Errorf("error %q should name --character and not characterId", msg)
	}
}

func TestBuild_MissingRequiredWithJSONNamesTheField(t *testing.T) {
	res := run(t, build(t, demoOp()), "", "demo", "lookup", "--json", `{"corporationId":1}`)
	if res.code != 2 {
		t.Errorf("exit %d, want 2 (stderr %q)", res.code, res.stderr)
	}
	if msg := errorLine(t, res.stderr); !strings.Contains(msg, `"characterId"`) {
		t.Errorf("error %q does not name the missing field as written in --json", msg)
	}
}

func TestBuild_OperationErrorIsExit1(t *testing.T) {
	res := run(t, build(t, demoOp()), "", "demo", "lookup", "--character", "13")
	if res.code != 1 {
		t.Errorf("exit %d, want 1 (stderr %q)", res.code, res.stderr)
	}
	if msg := errorLine(t, res.stderr); msg != "demo failed" {
		t.Errorf("error = %q, want %q", msg, "demo failed")
	}
	if res.stdout != "" {
		t.Errorf("stdout = %q, want empty", res.stdout)
	}
}

func TestBuild_InvalidInputFromRunIsExit2(t *testing.T) {
	op := operation.New(demoName, demoDescription, operation.Read,
		func(context.Context, demoIn) (demoOut, error) {
			return demoOut{}, errors.Join(operation.ErrInvalidInput, errors.New("no such corporation"))
		})
	res := run(t, build(t, op), "", "demo", "lookup", "--character", "7")
	if res.code != 2 {
		t.Errorf("exit %d, want 2 (stderr %q)", res.code, res.stderr)
	}
}

func TestBuild_SourceErrorIsExit1(t *testing.T) {
	ops := []operation.Operation{demoOp()}
	cmds, err := cli.Build(demoTable(), ops, func(context.Context, func(string)) ([]operation.Operation, func() error, error) {
		return nil, nil, errors.New("config unreadable")
	})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	res := run(t, cmds, "", "demo", "lookup", "--character", "7")
	if res.code != 1 || !strings.Contains(errorLine(t, res.stderr), "config unreadable") {
		t.Errorf("source error: exit %d, stderr %q; want exit 1 naming it", res.code, res.stderr)
	}
}

// failingClose is a source whose close fails, counting the closes.
func failingClose(closed *int, ops ...operation.Operation) cli.Source {
	return func(context.Context, func(string)) ([]operation.Operation, func() error, error) {
		return ops, func() error { *closed++; return errors.New("sde close failed") }, nil
	}
}

// warningLine decodes line as {"warning": "..."}.
func warningLine(t *testing.T, line string) string {
	t.Helper()
	var w struct {
		Warning string `json:"warning"`
	}
	if err := json.Unmarshal([]byte(line), &w); err != nil || w.Warning == "" {
		t.Fatalf("line %q is not {\"warning\": ...} (%v)", line, err)
	}
	return w.Warning
}

func TestBuild_CloseErrorAfterSuccessIsWarning(t *testing.T) {
	closed := 0
	cmds, err := cli.Build(demoTable(), []operation.Operation{demoOp()}, failingClose(&closed, demoOp()))
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	res := run(t, cmds, "", "demo", "lookup", "--character", "7")
	if closed != 1 {
		t.Errorf("close called %d times, want 1", closed)
	}
	if res.code != 0 {
		t.Errorf("exit %d, want 0 (stderr %q)", res.code, res.stderr)
	}
	if want := `{"characterId":7,"corporationId":0,"types":[]}` + "\n"; res.stdout != want {
		t.Errorf("stdout = %q, want the result %q", res.stdout, want)
	}
	lines := strings.Split(strings.TrimRight(res.stderr, "\n"), "\n")
	if len(lines) != 2 || lines[0] != "looking up the demo character" {
		t.Fatalf("stderr = %q, want the progress line then one warning line", res.stderr)
	}
	if msg := warningLine(t, lines[1]); !strings.Contains(msg, "sde close failed") {
		t.Errorf("warning %q does not name the close failure", msg)
	}
}

func TestBuild_CloseErrorAfterFailureJoinsAndKeepsExitCode(t *testing.T) {
	for name, tc := range map[string]struct {
		op   operation.Operation
		code int
		want string
	}{
		"operation error": {op: demoOp(), code: 1, want: "demo failed"},
		"invalid input from Run": {op: operation.New(demoName, demoDescription, operation.Read,
			func(context.Context, demoIn) (demoOut, error) {
				return demoOut{}, errors.Join(operation.ErrInvalidInput, errors.New("no such corporation"))
			}), code: 2, want: "no such corporation"},
	} {
		t.Run(name, func(t *testing.T) {
			closed := 0
			cmds, err := cli.Build(demoTable(), []operation.Operation{tc.op}, failingClose(&closed, tc.op))
			if err != nil {
				t.Fatalf("Build: %v", err)
			}
			res := run(t, cmds, "", "demo", "lookup", "--character", "13")
			if closed != 1 {
				t.Errorf("close called %d times, want 1", closed)
			}
			if res.code != tc.code {
				t.Errorf("exit %d, want %d (stderr %q)", res.code, tc.code, res.stderr)
			}
			msg := errorLine(t, res.stderr)
			for _, want := range []string{tc.want, "sde close failed"} {
				if !strings.Contains(msg, want) {
					t.Errorf("error %q does not name %q", msg, want)
				}
			}
			if res.stdout != "" {
				t.Errorf("stdout = %q, want empty", res.stdout)
			}
		})
	}
}

func TestBuild_SourceWarningIsJSONLine(t *testing.T) {
	ops := []operation.Operation{demoOp()}
	cmds, err := cli.Build(demoTable(), ops, func(_ context.Context, warn func(string)) ([]operation.Operation, func() error, error) {
		warn(`cache "x" unavailable`)
		return ops, nil, nil
	})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	res := run(t, cmds, "", "demo", "lookup", "--character", "7")
	if res.code != 0 {
		t.Fatalf("exit %d, stderr %q", res.code, res.stderr)
	}
	first, _, _ := strings.Cut(res.stderr, "\n")
	if msg := warningLine(t, first); msg != `cache "x" unavailable` {
		t.Errorf("warning = %q, want the source's message", msg)
	}
}

func TestBuild_ProgressFromManyGoroutines(t *testing.T) {
	const workers, each = 8, 50
	op := operation.New(demoName, demoDescription, operation.Read,
		func(ctx context.Context, in demoIn) (demoOut, error) {
			var wg sync.WaitGroup
			for range workers {
				wg.Go(func() {
					for range each {
						operation.Progress(ctx, "step")
					}
				})
			}
			wg.Wait()
			return demoOut{CharacterID: in.CharacterID, Types: []int64{}}, nil
		})
	res := run(t, build(t, op), "", "demo", "lookup", "--character", "7")
	if res.code != 0 {
		t.Fatalf("exit %d, stderr %q", res.code, res.stderr)
	}
	if want := strings.Repeat("step\n", workers*each); res.stderr != want {
		t.Errorf("stderr has %d bytes, want %d whole step lines", len(res.stderr), workers*each)
	}
}

func TestBuild_ZeroFieldInput(t *testing.T) {
	type emptyIn struct{}
	op := operation.New(demoName, demoDescription, operation.Read,
		func(context.Context, emptyIn) (demoOut, error) { return demoOut{CharacterID: 1, Types: []int64{}}, nil })
	cmds := build(t, op)
	leaf := cmds[0].Command("lookup")
	var names []string
	for _, f := range leaf.Flags {
		names = append(names, f.Names()...)
	}
	if want := []string{"json", "pretty"}; !slices.Equal(names, want) {
		t.Errorf("flags = %v, want only %v", names, want)
	}
	want := `{"characterId":1,"corporationId":0,"types":[]}` + "\n"
	for _, args := range [][]string{{"demo", "lookup"}, {"demo", "lookup", "--json", "{}"}} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			res := run(t, cmds, "", args...)
			if res.code != 0 {
				t.Fatalf("exit %d, stderr %q", res.code, res.stderr)
			}
			if res.stdout != want {
				t.Errorf("stdout = %q, want %q", res.stdout, want)
			}
		})
	}
}

func TestBuild_UnknownCommandUnderGroupIsUsageError(t *testing.T) {
	res := run(t, build(t, demoOp()), "", "demo", "bogus")
	if res.code != 2 {
		t.Errorf("exit %d, want 2 (stderr %q)", res.code, res.stderr)
	}
	if msg := errorLine(t, res.stderr); !strings.Contains(msg, "bogus") {
		t.Errorf("error %q does not name the unknown command", msg)
	}
	if strings.Count(res.stderr, "\n") != 1 {
		t.Errorf("stderr = %q, want only the error line", res.stderr)
	}
	if res.stdout != "" {
		t.Errorf("stdout = %q, want empty", res.stdout)
	}
}

func TestBuild_PrettyFlag(t *testing.T) {
	res := run(t, build(t, demoOp()), "", "demo", "lookup", "--character", "7", "--pretty")
	if res.code != 0 {
		t.Fatalf("exit %d, stderr %q", res.code, res.stderr)
	}
	want := "{\n  \"characterId\": 7,\n  \"corporationId\": 0,\n  \"types\": []\n}\n"
	if res.stdout != want {
		t.Errorf("stdout = %q, want %q", res.stdout, want)
	}
}

func TestBuild_StdoutHoldsOnlyResult(t *testing.T) {
	res := run(t, build(t, demoOp()), "", "demo", "lookup", "--character", "7")
	if res.code != 0 {
		t.Fatalf("exit %d, stderr %q", res.code, res.stderr)
	}
	var v map[string]any
	if err := json.Unmarshal([]byte(res.stdout), &v); err != nil {
		t.Errorf("stdout %q is not one JSON value: %v", res.stdout, err)
	}
	if res.stderr != "looking up the demo character\n" {
		t.Errorf("stderr = %q, want the progress line", res.stderr)
	}
}

func TestBuild_HelpDoesNotCallSource(t *testing.T) {
	ops := []operation.Operation{demoOp()}
	panicking := func(context.Context, func(string)) ([]operation.Operation, func() error, error) {
		panic("source called for help")
	}
	for _, args := range [][]string{{"--help"}, {"demo", "--help"}, {"demo", "lookup", "--help"}, {"demo"}} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			cmds, err := cli.Build(demoTable(), ops, panicking)
			if err != nil {
				t.Fatalf("Build: %v", err)
			}
			res := run(t, cmds, "", args...)
			if res.code != 0 {
				t.Fatalf("exit %d, stderr %q", res.code, res.stderr)
			}
			if res.stdout == "" {
				t.Error("help printed nothing")
			}
		})
	}
	cmds, err := cli.Build(demoTable(), ops, panicking)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	res := run(t, cmds, "", "demo", "lookup", "--help")
	for _, want := range []string{"Look up a demo character", demoDescription, "--character", "the character to look up"} {
		if !strings.Contains(res.stdout, want) {
			t.Errorf("leaf help lacks %q:\n%s", want, res.stdout)
		}
	}
	if strings.Contains(res.stdout, "changes state") {
		t.Errorf("help of a Read operation says it changes state:\n%s", res.stdout)
	}
}

func TestBuild_WriteOperationHelpSaysChangesState(t *testing.T) {
	op := operation.New(demoName, demoDescription, operation.Write,
		func(context.Context, demoIn) (demoOut, error) { return demoOut{}, nil })
	cmds := build(t, op)
	res := run(t, cmds, "", "demo", "lookup", "--help")
	if !strings.Contains(res.stdout, "changes state") {
		t.Errorf("help of a Write operation does not say it changes state:\n%s", res.stdout)
	}
}

func TestBuild_OperationWithoutPathIsError(t *testing.T) {
	op := operation.New("unmapped_demo", "Not in the table.", operation.Read,
		func(context.Context, demoIn) (demoOut, error) { return demoOut{}, nil })
	var calls int
	_, err := cli.Build(demoTable(), []operation.Operation{op}, staticSource(&calls, op))
	if err == nil || !strings.Contains(err.Error(), "unmapped_demo") {
		t.Fatalf("Build error = %v, want one naming unmapped_demo", err)
	}
}

func TestBuild_SharedPathIsError(t *testing.T) {
	other := operation.New("demo_other", "Another demo.", operation.Read,
		func(context.Context, demoIn) (demoOut, error) { return demoOut{}, nil })
	table := cli.Table{
		Commands: map[string]cli.Command{demoName: {Path: []string{"demo", "lookup"}}, "demo_other": {Path: []string{"demo", "lookup"}}},
		Groups:   map[string]string{"demo": "demo commands"},
	}
	var calls int
	_, err := cli.Build(table, []operation.Operation{demoOp(), other}, staticSource(&calls))
	if err == nil || !strings.Contains(err.Error(), "demo lookup") {
		t.Fatalf("Build error = %v, want one naming the shared path", err)
	}
}

func TestBuild_DuplicateFlagNameIsError(t *testing.T) {
	type clashIn struct {
		CharacterID int32 `json:"characterId"`
		Character   int32 `json:"character,omitempty"`
	}
	op := operation.New(demoName, demoDescription, operation.Read,
		func(context.Context, clashIn) (demoOut, error) { return demoOut{}, nil })
	var calls int
	_, err := cli.Build(demoTable(), []operation.Operation{op}, staticSource(&calls))
	if err == nil || !strings.Contains(err.Error(), "--character") {
		t.Fatalf("Build error = %v, want one naming --character", err)
	}
}

func TestBuild_GroupWithoutUsageIsError(t *testing.T) {
	table := cli.Table{Commands: map[string]cli.Command{demoName: {Path: []string{"nogroup", "lookup"}}}}
	var calls int
	_, err := cli.Build(table, []operation.Operation{demoOp()}, staticSource(&calls))
	if err == nil || !strings.Contains(err.Error(), "nogroup") {
		t.Fatalf("Build error = %v, want one naming the group", err)
	}
}

type listIn struct {
	Names []string `json:"names"`
}

type listOut struct {
	Names []string `json:"names"`
}

func TestBuild_SliceFlagKeepsCommas(t *testing.T) {
	op := operation.New(demoName, demoDescription, operation.Read,
		func(_ context.Context, in listIn) (listOut, error) { return listOut(in), nil })
	res := run(t, build(t, op), "", "demo", "lookup", "--names", "cheap minerals, close to staging", "--names", "b")
	if res.code != 0 {
		t.Fatalf("exit %d, stderr %q", res.code, res.stderr)
	}
	if want := `{"names":["cheap minerals, close to staging","b"]}` + "\n"; res.stdout != want {
		t.Errorf("stdout = %q, want %q", res.stdout, want)
	}
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, errors.New("stderr is closed") }

func TestBuild_LostStderrLineKeepsSuccess(t *testing.T) {
	ops := []operation.Operation{demoOp()} // reports progress
	cmds, err := cli.Build(demoTable(), ops, func(_ context.Context, warn func(string)) ([]operation.Operation, func() error, error) {
		warn("a warning")
		return ops, func() error { return errors.New("close failed") }, nil
	})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	var stdout bytes.Buffer
	root := &urfave.Command{Name: "neat", Commands: cmds, Writer: &stdout, ErrWriter: failingWriter{},
		ExitErrHandler: func(context.Context, *urfave.Command, error) {}}
	if err := root.Run(t.Context(), []string{"neat", "demo", "lookup", "--character", "7"}); err != nil {
		t.Errorf("Run = %v, want success: the operation succeeded", err)
	}
	if want := `{"characterId":7,"corporationId":0,"types":[]}` + "\n"; stdout.String() != want {
		t.Errorf("stdout = %q, want the result %q", stdout.String(), want)
	}
}

const helperEnv = "NEAT_CLI_TEST_HELPER"

// TestHelperProcess is not a test: TestBuild_ClosedStderrPipeKeepsResult runs
// it as a child process, whose real stderr can be a closed pipe.
func TestHelperProcess(t *testing.T) {
	if os.Getenv(helperEnv) == "" {
		t.Skip("run by TestBuild_ClosedStderrPipeKeepsResult")
	}
	root := &urfave.Command{Name: "neat", Commands: build(t, demoOp()), Writer: os.Stdout, ErrWriter: os.Stderr}
	if err := root.Run(t.Context(), []string{"neat", "demo", "lookup", "--character", "7"}); err != nil {
		os.Exit(1)
	}
	os.Exit(0)
}

func TestBuild_ClosedStderrPipeKeepsResult(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	if err := r.Close(); err != nil {
		t.Fatalf("close read end: %v", err)
	}
	var stdout bytes.Buffer
	child := exec.Command(os.Args[0], "-test.run=^TestHelperProcess$")
	child.Env = append(os.Environ(), helperEnv+"=1")
	child.Stdout, child.Stderr = &stdout, w
	runErr := child.Run()
	if err := w.Close(); err != nil {
		t.Errorf("close write end: %v", err)
	}
	if runErr != nil {
		t.Errorf("child: %v, want exit 0", runErr)
	}
	if want := `{"characterId":7,"corporationId":0,"types":[]}` + "\n"; stdout.String() != want {
		t.Errorf("stdout = %q, want the result %q", stdout.String(), want)
	}
}

type refIn struct {
	CharacterID int32 `json:"characterId" jsonschema:"the character, see {{in demo_lookup.characterId}}"`
}

type refOut struct {
	Text string `json:"text"`
}

func refOp(description string, run func(context.Context, refIn) (refOut, error)) operation.Operation {
	return operation.New(demoName, description, operation.Read, run)
}

func okRef(context.Context, refIn) (refOut, error) { return refOut{}, nil }

func TestBuild_RendersPlaceholdersAsCommands(t *testing.T) {
	op := refOp("Look up a character. Same as {{op demo_lookup}} with {{in demo_lookup.characterId}}.", okRef)
	res := run(t, build(t, op), "", "demo", "lookup", "--help")
	for _, want := range []string{"Same as neat demo lookup with --character.", "the character, see --character"} {
		if !strings.Contains(res.stdout, want) {
			t.Errorf("help lacks %q:\n%s", want, res.stdout)
		}
	}
	if strings.Contains(res.stdout, "{{") {
		t.Errorf("help still holds a placeholder:\n%s", res.stdout)
	}
}

func TestBuild_ReferenceToUnknownOperationFails(t *testing.T) {
	op := refOp("Look up a character. Use {{op demo_missing}} first.", okRef)
	var calls int
	_, err := cli.Build(demoTable(), []operation.Operation{op}, staticSource(&calls, op))
	if err == nil || !strings.Contains(err.Error(), demoName) || !strings.Contains(err.Error(), "demo_missing") {
		t.Fatalf("Build error = %v, want one naming %s and demo_missing", err, demoName)
	}
}

type wordedRunErr struct{}

func (wordedRunErr) Error() string { return "run add_character" }
func (wordedRunErr) ErrorFor(n operation.Names) string {
	return "run " + n.Op(demoName) + " with " + n.Input(demoName, "characterId")
}

func TestBuild_ErrorNamesCommand(t *testing.T) {
	op := refOp("Look up a character.", func(context.Context, refIn) (refOut, error) {
		return refOut{}, fmt.Errorf("lookup: %w", wordedRunErr{})
	})
	res := run(t, build(t, op), "", "demo", "lookup", "--character", "7")
	if res.code != 1 {
		t.Fatalf("exit %d, want 1", res.code)
	}
	if msg, want := errorLine(t, res.stderr), "lookup: run neat demo lookup with --character"; msg != want {
		t.Errorf("error = %q, want %q", msg, want)
	}
}

func TestBuild_MissingFromTableRendersPlainName(t *testing.T) {
	op := refOp("Look up a character.", func(context.Context, refIn) (refOut, error) {
		return refOut{}, wordedElsewhere{}
	})
	res := run(t, build(t, op), "", "demo", "lookup", "--character", "7")
	if msg, want := errorLine(t, res.stderr), "run add_character with characterId"; msg != want {
		t.Errorf("error = %q, want %q", msg, want)
	}
}

type wordedElsewhere struct{}

func (wordedElsewhere) Error() string { return "unused" }
func (wordedElsewhere) ErrorFor(n operation.Names) string {
	return "run " + n.Op("add_character") + " with " + n.Input("add_character", "characterId")
}

func TestBuild_OutputIsNotRendered(t *testing.T) {
	const literal = "see {{op demo_lookup}}"
	op := refOp("Look up a character.", func(context.Context, refIn) (refOut, error) { return refOut{Text: literal}, nil })
	res := run(t, build(t, op), "", "demo", "lookup", "--character", "7")
	if !strings.Contains(res.stdout, literal) {
		t.Errorf("stdout %q does not keep %q", res.stdout, literal)
	}
}

func TestBuild_ReferenceToUnknownInputFails(t *testing.T) {
	op := refOp("Look up a character. Pass {{in demo_lookup.characterID}}.", okRef)
	var calls int
	_, err := cli.Build(demoTable(), []operation.Operation{op}, staticSource(&calls, op))
	if err == nil || !strings.Contains(err.Error(), demoName) || !strings.Contains(err.Error(), "characterID") {
		t.Fatalf("Build error = %v, want one naming %s and characterID", err, demoName)
	}
}

type renameIn struct {
	CorporationCharacterID int32 `json:"corporationCharacterId" jsonschema:"the character whose roles read the corporation"`
	Other                  int32 `json:"other,omitempty"`
}

func renameOp() operation.Operation {
	return operation.New(demoName, demoDescription, operation.Read,
		func(_ context.Context, in renameIn) (demoOut, error) {
			return demoOut{CharacterID: in.CorporationCharacterID, Types: []int64{}}, nil
		})
}

func renameTable(flags map[string]string) cli.Table {
	t := demoTable()
	t.Commands = map[string]cli.Command{demoName: {Path: []string{"demo", "lookup"}, Flags: flags}}
	return t
}

func buildRenamed(flags map[string]string) ([]*urfave.Command, error) {
	op := renameOp()
	var calls int
	return cli.Build(renameTable(flags), []operation.Operation{op}, staticSource(&calls, op))
}

func TestBuild_RenamedFlag(t *testing.T) {
	cmds, err := buildRenamed(map[string]string{"corporationCharacterId": "character"})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	res := run(t, cmds, "", "demo", "lookup", "--character", "7")
	if res.code != 0 || res.stdout != `{"characterId":7,"corporationId":0,"types":[]}`+"\n" {
		t.Errorf("renamed flag: exit %d, stdout %q, stderr %q", res.code, res.stdout, res.stderr)
	}
	res = run(t, cmds, "", "demo", "lookup", "--corporation-character", "7")
	if res.code != 2 {
		t.Errorf("derived name: exit %d, want 2 (stderr %q)", res.code, res.stderr)
	}
}

func TestBuild_RenamedFlagInMissingInputError(t *testing.T) {
	cmds, err := buildRenamed(map[string]string{"corporationCharacterId": "character"})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	res := run(t, cmds, "", "demo", "lookup", "--other", "1")
	if res.code != 2 {
		t.Errorf("exit %d, want 2 (stderr %q)", res.code, res.stderr)
	}
	msg := errorLine(t, res.stderr)
	if !strings.Contains(msg, "--character") || strings.Contains(msg, "corporation-character") || strings.Contains(msg, "corporationCharacterId") {
		t.Errorf("error %q should name --character only", msg)
	}
}

func TestBuild_RenameProblemsFailBuild(t *testing.T) {
	tests := []struct {
		name  string
		flags map[string]string
		want  string
	}{
		{"unknown field", map[string]string{"nope": "x"}, "nope"},
		{"reserved json", map[string]string{"corporationCharacterId": "json"}, "reserved"},
		{"reserved pretty", map[string]string{"corporationCharacterId": "pretty"}, "reserved"},
		{"reserved help", map[string]string{"corporationCharacterId": "help"}, "reserved"},
		{"reserved h", map[string]string{"corporationCharacterId": "h"}, "reserved"},
		{"clash", map[string]string{"corporationCharacterId": "other"}, "--other"},
		{"upper case", map[string]string{"corporationCharacterId": "Character"}, "kebab"},
		{"underscore", map[string]string{"corporationCharacterId": "my_char"}, "kebab"},
		{"double hyphen", map[string]string{"corporationCharacterId": "a--b"}, "kebab"},
		{"leading hyphen", map[string]string{"corporationCharacterId": "-a"}, "kebab"},
		{"empty", map[string]string{"corporationCharacterId": ""}, "kebab"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := buildRenamed(tt.flags)
			if err == nil || !strings.Contains(err.Error(), demoName) || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("Build error = %v, want one naming %q and %q", err, demoName, tt.want)
			}
		})
	}
}

func TestBuild_JSONKeepsFieldNames(t *testing.T) {
	cmds, err := buildRenamed(map[string]string{"corporationCharacterId": "character"})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	res := run(t, cmds, "", "demo", "lookup", "--json", `{"corporationCharacterId":9}`)
	if res.code != 0 || !strings.Contains(res.stdout, `"characterId":9`) {
		t.Errorf("--json: exit %d, stdout %q, stderr %q", res.code, res.stdout, res.stderr)
	}
}

func TestBuild_RenamedFlagInHelpAndPlaceholders(t *testing.T) {
	op := operation.New(demoName, "Look up a character. Pass {{in demo_lookup.corporationCharacterId}}.", operation.Read,
		func(context.Context, renameIn) (demoOut, error) { return demoOut{}, nil })
	var calls int
	cmds, err := cli.Build(renameTable(map[string]string{"corporationCharacterId": "character"}), []operation.Operation{op}, staticSource(&calls, op))
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	res := run(t, cmds, "", "demo", "lookup", "--help")
	for _, want := range []string{"Pass --character.", "--character int", "the character whose roles read the corporation (required)"} {
		if !strings.Contains(res.stdout, want) {
			t.Errorf("help lacks %q:\n%s", want, res.stdout)
		}
	}
	if strings.Contains(res.stdout, "corporation-character") || strings.Contains(res.stdout, "corporationCharacterId") {
		t.Errorf("help shows the name the rename replaced:\n%s", res.stdout)
	}
}

type nestedOnlyIn struct {
	AllianceID int32       `json:"allianceId"`
	Nested     *demoNested `json:"nested,omitempty"`
}

// An input with no flag is reachable only through --json, so that flag's help
// names it, with the fields of the object it takes, once however many of the
// operations sharing the command have it.
func TestBuild_JSONHelpNamesInputsWithoutFlag(t *testing.T) {
	const want = "the only way to give nested {note}"
	other := operation.New("demo_other", "Look up another.", operation.Read,
		func(context.Context, nestedOnlyIn) (demoOut, error) { return demoOut{}, nil })
	shared := demoTable()
	shared.Commands = map[string]cli.Command{
		demoName:     {Path: []string{"demo", "lookup"}, Owner: "characterId"},
		"demo_other": {Path: []string{"demo", "lookup"}, Owner: "allianceId"},
	}
	for name, tt := range map[string]struct {
		table cli.Table
		ops   []operation.Operation
	}{
		"one operation":         {demoTable(), []operation.Operation{demoOp()}},
		"operations sharing it": {shared, []operation.Operation{demoOp(), other}},
	} {
		t.Run(name, func(t *testing.T) {
			var calls int
			cmds, err := cli.Build(tt.table, tt.ops, staticSource(&calls, tt.ops...))
			if err != nil {
				t.Fatalf("Build: %v", err)
			}
			if help := run(t, cmds, "", "demo", "lookup", "--help").stdout; strings.Count(help, want) != 1 {
				t.Errorf("help should say %q once:\n%s", want, help)
			}
		})
	}

	flat := operation.New(demoName, demoDescription, operation.Read,
		func(context.Context, struct {
			CharacterID int32 `json:"characterId"`
		}) (demoOut, error) {
			return demoOut{}, nil
		})
	if help := run(t, build(t, flat), "", "demo", "lookup", "--help").stdout; strings.Contains(help, "the only way") {
		t.Errorf("every input has a flag, but the help says otherwise:\n%s", help)
	}
}

// A required list of objects has no flag. The help names what each element
// takes, and the usage error for leaving it out says --json is the way to give
// it; given through --json the error keeps the plain field names.
func TestBuild_MissingInputWithoutFlagPointsAtJSON(t *testing.T) {
	type item struct {
		Flag     string `json:"flag"`
		Quantity int64  `json:"quantity"`
	}
	op := operation.New(demoName, demoDescription, operation.Read,
		func(context.Context, struct {
			CharacterID int32  `json:"characterId"`
			Items       []item `json:"items"`
		}) (demoOut, error) {
			return demoOut{}, nil
		})
	cmds := build(t, op)

	help := run(t, cmds, "", "demo", "lookup", "--help").stdout
	if want := "the only way to give items {flag, quantity}"; !strings.Contains(help, want) {
		t.Errorf("help lacks %q:\n%s", want, help)
	}
	res := run(t, cmds, "", "demo", "lookup", "--character", "7")
	if res.code != 2 || !strings.Contains(errorLine(t, res.stderr), `"items" (no flag: give the whole input with --json instead of flags)`) {
		t.Errorf("exit %d, stderr %q, want a usage error pointing at --json", res.code, res.stderr)
	}
	res = run(t, cmds, "", "demo", "lookup", "--json", `{"characterId":7}`)
	if res.code != 2 || strings.Contains(res.stderr, "no flag") {
		t.Errorf("exit %d, stderr %q, want the plain error under --json", res.code, res.stderr)
	}
}
