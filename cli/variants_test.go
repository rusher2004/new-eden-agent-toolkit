package cli_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	urfave "github.com/urfave/cli/v3"

	"github.com/rusher2004/new-eden-agent-toolkit/cli"
	"github.com/rusher2004/new-eden-agent-toolkit/operation"
)

type bidsCharacterIn struct {
	CharacterID int32 `json:"characterId" jsonschema:"the character whose bids to list"`
	ContractID  int32 `json:"contractId" jsonschema:"the contract"`
}

// bidsCorporationIn has an acting character, and a page only it takes. Its
// contract ID is wider than the character variant's.
type bidsCorporationIn struct {
	CorporationID int64 `json:"corporationId" jsonschema:"the corporation whose bids to list"`
	CharacterID   int32 `json:"characterId" jsonschema:"the character whose roles read the corporation"`
	ContractID    int64 `json:"contractId" jsonschema:"the contract"`
	Page          int32 `json:"page,omitempty" jsonschema:"the page to read"`
}

type bidsAllianceIn struct {
	AllianceID int32 `json:"allianceId" jsonschema:"the alliance whose bids to list"`
	ContractID int32 `json:"contractId,omitempty" jsonschema:"the contract"`
}

type bidsPublicIn struct {
	ContractID int32  `json:"contractId,omitempty" jsonschema:"the contract"`
	Region     string `json:"region,omitempty" jsonschema:"the region to search"`
}

// bidsOut says which operation ran, and with what.
type bidsOut struct {
	Ran       string `json:"ran"`
	Owner     int64  `json:"owner"`
	Character int32  `json:"character"`
	Contract  int64  `json:"contract"`
}

func bidsCharacter() operation.Operation {
	return operation.New("bids_character", "List a character's bids. Newest first.", operation.Read,
		func(_ context.Context, in bidsCharacterIn) (bidsOut, error) {
			return bidsOut{Ran: "character", Owner: int64(in.CharacterID), Contract: int64(in.ContractID)}, nil
		})
}

func bidsCorporation() operation.Operation {
	return operation.New("bids_corporation", "List a corporation's bids. Needs a director.", operation.Read,
		func(_ context.Context, in bidsCorporationIn) (bidsOut, error) {
			return bidsOut{Ran: "corporation", Owner: in.CorporationID, Character: in.CharacterID, Contract: in.ContractID}, nil
		})
}

func bidsAlliance() operation.Operation {
	return operation.New("bids_alliance", "List an alliance's bids. Rarely any.", operation.Read,
		func(_ context.Context, in bidsAllianceIn) (bidsOut, error) {
			return bidsOut{Ran: "alliance", Owner: int64(in.AllianceID), Contract: int64(in.ContractID)}, nil
		})
}

func bidsPublic() operation.Operation {
	return operation.New("bids_public", "List public bids. No login needed.", operation.Read,
		func(_ context.Context, in bidsPublicIn) (bidsOut, error) {
			return bidsOut{Ran: "public", Contract: int64(in.ContractID)}, nil
		})
}

// ownedOps are the variants that need an owner flag; bidsPublic is the one
// that runs without.
func ownedOps() []operation.Operation {
	return []operation.Operation{bidsCharacter(), bidsCorporation(), bidsAlliance()}
}

var bidsPath = []string{"demo", "bids"}

func bidsCommands() map[string]cli.Command {
	return map[string]cli.Command{
		"bids_character":   {Path: bidsPath, Owner: "characterId"},
		"bids_corporation": {Path: bidsPath, Owner: "corporationId"},
		"bids_alliance":    {Path: bidsPath, Owner: "allianceId"},
		"bids_public":      {Path: bidsPath},
	}
}

func bidsTable() cli.Table {
	return cli.Table{Commands: bidsCommands(), Groups: map[string]string{"demo": "demo commands"}}
}

// buildVariants builds ops with table, counting the calls to source.
func buildVariants(t *testing.T, table cli.Table, calls *int, ops ...operation.Operation) []*urfave.Command {
	t.Helper()
	cmds, err := cli.Build(table, ops, staticSource(calls, ops...))
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	return cmds
}

// variantCase is one run of "demo bids". A usage error (code 2) must name
// every string in names and none in lacks, print no result and open no source.
type variantCase struct {
	name   string
	public bool // the path also has the variant without an owner
	args   []string
	stdin  string
	stdout string
	names  []string
	lacks  []string
}

func (tc variantCase) check(t *testing.T) {
	t.Helper()
	ops := ownedOps()
	if tc.public {
		ops = append(ops, bidsPublic())
	}
	var calls int
	res := run(t, buildVariants(t, bidsTable(), &calls, ops...), tc.stdin, append(slices.Clone(bidsPath), tc.args...)...)
	if tc.stdout != "" {
		if res.code != 0 || res.stdout != tc.stdout+"\n" {
			t.Errorf("exit %d, stdout %q, stderr %q; want exit 0 and %q", res.code, res.stdout, res.stderr, tc.stdout)
		}
		if calls != 1 {
			t.Errorf("source called %d times, want 1", calls)
		}
		return
	}
	if res.code != 2 {
		t.Fatalf("exit %d, want 2 (stdout %q, stderr %q)", res.code, res.stdout, res.stderr)
	}
	if res.stdout != "" {
		t.Errorf("stdout = %q, want empty", res.stdout)
	}
	if calls != 0 {
		t.Errorf("source called %d times on a usage error, want 0", calls)
	}
	msg := errorLine(t, res.stderr)
	for _, want := range tc.names {
		if !strings.Contains(msg, want) {
			t.Errorf("error %q does not name %q", msg, want)
		}
	}
	for _, bad := range tc.lacks {
		if strings.Contains(msg, bad) {
			t.Errorf("error %q names %q", msg, bad)
		}
	}
}

// Results have sorted keys (see EncodeOutput).
const (
	ranCharacter   = `{"character":0,"contract":5,"owner":7,"ran":"character"}`
	ranCorporation = `{"character":7,"contract":5,"owner":9,"ran":"corporation"}`
	ranAlliance    = `{"character":0,"contract":0,"owner":3,"ran":"alliance"}`
	ranPublic      = `{"character":0,"contract":5,"owner":0,"ran":"public"}`
)

func TestVariants_Selection(t *testing.T) {
	for _, tc := range []variantCase{
		{name: "character alone", args: []string{"--character", "7", "--contract", "5"}, stdout: ranCharacter},
		{name: "corporation with its acting character", args: []string{"--corporation", "9", "--character", "7", "--contract", "5"}, stdout: ranCorporation},
		{name: "alliance alone", args: []string{"--alliance", "3"}, stdout: ranAlliance},
		{name: "corporation without its acting character", args: []string{"--corporation", "9", "--contract", "5"},
			names: []string{"bids_corporation", "--character"}, lacks: []string{"characterId", "--contract"}},
		{name: "corporation and alliance", args: []string{"--corporation", "9", "--alliance", "3"},
			names: []string{"--corporation", "--alliance"}, lacks: []string{"--character"}},
		{name: "corporation, alliance and character", args: []string{"--corporation", "9", "--alliance", "3", "--character", "7"},
			names: []string{"--corporation", "--alliance"}, lacks: []string{"--character"}},
		{name: "no owner", args: []string{"--contract", "5"}, names: []string{"--character", "--corporation", "--alliance"}},
		{name: "no owner, with a variant for it", public: true, args: []string{"--contract", "5"}, stdout: ranPublic},
		{name: "character, with a variant for no owner", public: true, args: []string{"--character", "7", "--contract", "5"}, stdout: ranCharacter},
		{name: "positional argument", args: []string{"--character", "7", "--contract", "5", "extra"}, names: []string{"extra"}},
	} {
		t.Run(tc.name, tc.check)
	}
}

func TestVariants_SelectionFromJSON(t *testing.T) {
	for _, tc := range []variantCase{
		{name: "character alone", stdin: `{"characterId":7,"contractId":5}`, stdout: ranCharacter},
		{name: "corporation with its acting character", stdin: `{"corporationId":9,"characterId":7,"contractId":5}`, stdout: ranCorporation},
		{name: "null owner is not given", stdin: `{"characterId":7,"corporationId":null,"contractId":5}`, stdout: ranCharacter},
		{name: "null owner among two", stdin: `{"allianceId":3,"corporationId":null}`, stdout: ranAlliance},
		{name: "only null owners", stdin: `{"characterId":null,"contractId":5}`, names: []string{`"characterId"`, `"corporationId"`, `"allianceId"`}},
		{name: "only null owners, with a variant for no owner", public: true, stdin: `{"characterId":null,"contractId":5}`, stdout: ranPublic},
		{name: "corporation without its acting character", stdin: `{"corporationId":9,"contractId":5}`, names: []string{`"characterId"`}},
		{name: "null acting character", stdin: `{"corporationId":9,"characterId":null,"contractId":5}`, names: []string{"bids_corporation", "characterId"}},
		{name: "corporation and alliance", stdin: `{"corporationId":9,"allianceId":3}`, names: []string{`"corporationId"`, `"allianceId"`}, lacks: []string{"characterId"}},
		{name: "no owner", stdin: `{}`, names: []string{`"characterId"`, `"corporationId"`, `"allianceId"`}},
		{name: "field of another variant", stdin: `{"characterId":7,"contractId":5,"page":2}`, names: []string{"page"}},
		{name: "array", public: true, stdin: `[7]`, names: []string{"object"}},
		{name: "null", public: true, stdin: `null`, names: []string{"object"}},
		{name: "number", public: true, stdin: `7`, names: []string{"object"}},
		{name: "malformed", public: true, stdin: `{"characterId":`, names: []string{"--json"}},
		{name: "blank", public: true, stdin: " \n", names: []string{"empty"}},
	} {
		t.Run("stdin/"+tc.name, func(t *testing.T) {
			tc.args = []string{"--json", "-"}
			tc.check(t)
		})
		t.Run("inline/"+tc.name, func(t *testing.T) {
			tc.args, tc.stdin = []string{"--json", tc.stdin}, ""
			tc.check(t)
		})
	}
}

// An owner given as zero is given: it selects its variant, which the schema
// then accepts or rejects, rather than falling through as if unset.
func TestVariants_ZeroOwnerCountsAsGiven(t *testing.T) {
	for _, tc := range []variantCase{
		{name: "flag", args: []string{"--alliance", "0"}, stdout: `{"character":0,"contract":0,"owner":0,"ran":"alliance"}`},
		{name: "flag over a variant for no owner", public: true, args: []string{"--alliance", "0"}, stdout: `{"character":0,"contract":0,"owner":0,"ran":"alliance"}`},
		{name: "json", args: []string{"--json", `{"allianceId":0}`}, stdout: `{"character":0,"contract":0,"owner":0,"ran":"alliance"}`},
		{name: "json over a variant for no owner", public: true, args: []string{"--json", `{"allianceId":0}`}, stdout: `{"character":0,"contract":0,"owner":0,"ran":"alliance"}`},
		{name: "zero and another owner conflict", args: []string{"--corporation", "0", "--alliance", "3"}, names: []string{"--corporation", "--alliance"}},
		{name: "json zero and another owner conflict", args: []string{"--json", `{"corporationId":0,"allianceId":3}`}, names: []string{`"corporationId"`, `"allianceId"`}},
	} {
		t.Run(tc.name, tc.check)
	}
}

func TestVariants_JSONKeepsLargeIntegers(t *testing.T) {
	// 2^53+1: a float64 would round it.
	variantCase{
		args:   []string{"--json", `{"corporationId":9007199254740993,"allianceId":null,"characterId":7,"contractId":5}`},
		stdout: `{"character":7,"contract":5,"owner":9007199254740993,"ran":"corporation"}`,
	}.check(t)
}

func TestVariants_UsageErrorRunsNothing(t *testing.T) {
	// check asserts that source is never called and stdout stays empty.
	for _, tc := range []variantCase{
		{name: "conflicting owners", args: []string{"--corporation", "9", "--alliance", "3"}},
		{name: "no owner", args: nil},
		{name: "flag of another variant", args: []string{"--character", "7", "--contract", "5", "--page", "2"}},
		{name: "missing input", args: []string{"--character", "7"}},
		{name: "json with an owner flag", args: []string{"--json", `{"contractId":5}`, "--character", "7"}, names: []string{"--json", "--character"}},
		{name: "bad number", args: []string{"--character", "x"}},
		{name: "unknown flag", args: []string{"--bogus", "1"}},
	} {
		t.Run(tc.name, tc.check)
	}
}

func TestVariants_FlagOfAnotherVariantIsUsageError(t *testing.T) {
	for _, tc := range []variantCase{
		{name: "page with character", args: []string{"--character", "7", "--contract", "5", "--page", "2"},
			names: []string{"--page", "with --character", "--corporation"}, lacks: []string{"--contract"}},
		{name: "acting character of a variant with none", args: []string{"--alliance", "3", "--character", "7"},
			names: []string{"--character", "with --alliance"}},
		{name: "page without an owner flag", public: true, args: []string{"--page", "2"},
			names: []string{"--page", "without an owner flag", "with --corporation"}},
		{name: "two at once", public: true, args: []string{"--character", "7", "--page", "2", "--region", "x"},
			names: []string{"--page", "--region", "with --character"}},
		{name: "set to its zero value", args: []string{"--character", "7", "--contract", "5", "--page", "0"},
			names: []string{"--page"}},
	} {
		t.Run(tc.name, tc.check)
	}
}

func TestVariants_IntegerWidthsMerge(t *testing.T) {
	// The merged --contract holds an int64, which the corporation variant takes.
	variantCase{
		args:   []string{"--corporation", "9", "--character", "7", "--contract", "99999999999"},
		stdout: `{"character":7,"contract":99999999999,"owner":9,"ran":"corporation"}`,
	}.check(t)
	// The character variant's int32 can't.
	variantCase{
		args:  []string{"--character", "7", "--contract", "99999999999"},
		names: []string{"--contract", "99999999999"},
		lacks: []string{"/properties", "contractId"},
	}.check(t)
	// The same by --json keeps the field name, which is what the caller wrote.
	variantCase{
		args:  []string{"--json", `{"characterId":7,"contractId":99999999999}`},
		names: []string{"contractId"},
	}.check(t)
}

func TestVariants_IntegerSliceWidthsMerge(t *testing.T) {
	type narrowIn struct {
		CharacterID int32   `json:"characterId"`
		Types       []int32 `json:"types,omitempty"`
	}
	type wideIn struct {
		CorporationID int32   `json:"corporationId"`
		Types         []int64 `json:"types,omitempty"`
	}
	type typesOut struct {
		Types []int64 `json:"types"`
	}
	narrow := operation.New("bids_character", "Narrow.", operation.Read, func(_ context.Context, in narrowIn) (typesOut, error) {
		out := typesOut{Types: []int64{}}
		for _, v := range in.Types {
			out.Types = append(out.Types, int64(v))
		}
		return out, nil
	})
	wide := operation.New("bids_corporation", "Wide.", operation.Read, func(_ context.Context, in wideIn) (typesOut, error) {
		return typesOut{Types: in.Types}, nil
	})
	const want = `{"types":[34,35]}`
	for _, owner := range []string{"--character", "--corporation"} {
		var calls int
		res := run(t, buildVariants(t, bidsTable(), &calls, narrow, wide), "", "demo", "bids", owner, "1", "--types", "34", "--types", "35")
		if res.code != 0 || res.stdout != want+"\n" {
			t.Errorf("%s: exit %d, stdout %q, stderr %q; want %q", owner, res.code, res.stdout, res.stderr, want)
		}
	}
}

type renamedActingIn struct {
	CorporationID          int32 `json:"corporationId"`
	CorporationCharacterID int32 `json:"corporationCharacterId" jsonschema:"the character whose roles read the corporation"`
}

func TestVariants_RenamedActingCharacter(t *testing.T) {
	op := operation.New("bids_corporation", "List a corporation's bids.", operation.Read,
		func(_ context.Context, in renamedActingIn) (bidsOut, error) {
			return bidsOut{Ran: "corporation", Owner: int64(in.CorporationID), Character: in.CorporationCharacterID}, nil
		})
	table := bidsTable()
	table.Commands["bids_corporation"] = cli.Command{Path: bidsPath, Owner: "corporationId",
		Flags: map[string]string{"corporationCharacterId": "character"}}
	// A command tree keeps its flags' values, so each run builds its own.
	runBids := func(args ...string) result {
		var calls int
		return run(t, buildVariants(t, table, &calls, bidsCharacter(), op), "", append(slices.Clone(bidsPath), args...)...)
	}
	want := `{"character":7,"contract":0,"owner":9,"ran":"corporation"}` + "\n"
	for _, args := range [][]string{
		{"--corporation", "9", "--character", "7"},
		{"--json", `{"corporationId":9,"corporationCharacterId":7}`},
	} {
		if res := runBids(args...); res.code != 0 || res.stdout != want {
			t.Errorf("%v: exit %d, stdout %q, stderr %q; want %q", args, res.code, res.stdout, res.stderr, want)
		}
	}
	res := runBids("--corporation", "9")
	if msg := errorLine(t, res.stderr); res.code != 2 || !strings.Contains(msg, "[--character]") || strings.Contains(msg, "corporationCharacterId") {
		t.Errorf("missing acting character: exit %d, error %q; want exit 2 naming --character only", res.code, msg)
	}
}

// oneSpace collapses runs of white space, so wrapped or aligned help compares
// as one line.
func oneSpace(s string) string { return strings.Join(strings.Fields(s), " ") }

func TestVariants_Help(t *testing.T) {
	ops := append(ownedOps(), bidsPublic())
	panicking := func(context.Context, func(string)) ([]operation.Operation, func() error, error) {
		panic("source called for help")
	}
	cmds, err := cli.Build(bidsTable(), ops, panicking)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	res := run(t, cmds, "", "demo", "bids", "--help")
	if res.code != 0 {
		t.Fatalf("exit %d, stderr %q", res.code, res.stderr)
	}
	help := oneSpace(res.stdout)
	for _, want := range []string{
		"With --character: List a character's bids. Newest first.",
		"With --corporation: List a corporation's bids. Needs a director.",
		"With --alliance: List an alliance's bids. Rarely any.",
		"Without an owner flag: List public bids. No login needed.",
		// The same text for every variant is shown once.
		"the contract (required with --character or --corporation)",
		"the page to read (only with --corporation)",
		"the region to search (only without an owner flag)",
		// An owner flag that another variant takes as its acting character.
		"with --character: the character whose bids to list; with --corporation: the character whose roles read the corporation (required with --corporation)",
	} {
		if !strings.Contains(help, want) {
			t.Errorf("help lacks %q:\n%s", want, res.stdout)
		}
	}
	if strings.Contains(help, "changes state") {
		t.Errorf("help of Read operations says it changes state:\n%s", res.stdout)
	}

	group := oneSpace(run(t, cmds, "", "demo", "--help").stdout)
	if want := "List a character's bids (also with --corporation, --alliance or without an owner flag)"; !strings.Contains(group, want) {
		t.Errorf("group help lacks %q:\n%s", want, group)
	}
}

func TestVariants_HelpRequirements(t *testing.T) {
	type characterIn struct {
		CharacterID int32  `json:"characterId"`
		Name        string `json:"name" jsonschema:"a name"`
	}
	type corporationIn struct {
		CorporationID int32  `json:"corporationId"`
		Name          string `json:"name" jsonschema:"a name"`
		Division      int32  `json:"division" jsonschema:"a division"`
	}
	character := operation.New("bids_character", "Character.", operation.Write,
		func(context.Context, characterIn) (bidsOut, error) { return bidsOut{}, nil })
	corporation := operation.New("bids_corporation", "Corporation.", operation.Write,
		func(context.Context, corporationIn) (bidsOut, error) { return bidsOut{}, nil })
	var calls int
	help := oneSpace(run(t, buildVariants(t, bidsTable(), &calls, character, corporation), "", "demo", "bids", "--help").stdout)
	for _, want := range []string{
		"a name (required)",
		"a division (only with --corporation; required)",
		"This command changes state.",
	} {
		if !strings.Contains(help, want) {
			t.Errorf("help lacks %q:\n%s", want, help)
		}
	}
}

// An owner flag that another variant takes, but doesn't need, says so.
func TestVariants_HelpOptionalActingCharacter(t *testing.T) {
	type corporationIn struct {
		CorporationID int32 `json:"corporationId"`
		CharacterID   int32 `json:"characterId,omitempty" jsonschema:"the character whose bids to list"`
	}
	op := operation.New("bids_corporation", "Corporation.", operation.Read,
		func(context.Context, corporationIn) (bidsOut, error) { return bidsOut{}, nil })
	var calls int
	help := oneSpace(run(t, buildVariants(t, bidsTable(), &calls, bidsCharacter(), op), "", "demo", "bids", "--help").stdout)
	if want := "the character whose bids to list (optional with --corporation)"; !strings.Contains(help, want) {
		t.Errorf("help lacks %q:\n%s", want, help)
	}
}

// The selected operation runs as a command of its own would: its failure is
// exit 1, and a close failure after a success is a warning.
func TestVariants_RunLikeSingleCommands(t *testing.T) {
	failing := operation.New("bids_alliance", "Fails.", operation.Read,
		func(ctx context.Context, _ bidsAllianceIn) (bidsOut, error) {
			operation.Progress(ctx, "asking")
			return bidsOut{}, errors.New("no bids for you")
		})
	ops := []operation.Operation{bidsCharacter(), failing}
	runBids := func(args ...string) (result, int) {
		closed := 0
		cmds, err := cli.Build(bidsTable(), ops, failingClose(&closed, ops...))
		if err != nil {
			t.Fatalf("Build: %v", err)
		}
		return run(t, cmds, "", append(slices.Clone(bidsPath), args...)...), closed
	}

	res, closed := runBids("--alliance", "3")
	msg := errorLine(t, res.stderr)
	if res.code != 1 || closed != 1 || !strings.HasPrefix(res.stderr, "asking\n") || !strings.Contains(msg, "no bids for you") || !strings.Contains(msg, "sde close failed") {
		t.Errorf("failure: exit %d, closed %d times, stderr %q; want exit 1, closed once, progress and both errors", res.code, closed, res.stderr)
	}
	res, closed = runBids("--character", "7", "--contract", "5")
	if res.code != 0 || closed != 1 || res.stdout != ranCharacter+"\n" {
		t.Errorf("success: exit %d, closed %d times, stdout %q; want exit 0, closed once and %q", res.code, closed, res.stdout, ranCharacter)
	}
	if msg := warningLine(t, strings.TrimSpace(res.stderr)); !strings.Contains(msg, "sde close failed") {
		t.Errorf("warning %q does not name the close failure", msg)
	}
}

// A reference to one of several operations on a path has to say which, or the
// command it names would not run.
func TestVariants_ReferenceKeepsOwnerFlag(t *testing.T) {
	const text = "See {{op bids_character}}, {{op bids_corporation}} and {{op bids_public}}."
	lookup := operation.New(demoName, text, operation.Read,
		func(context.Context, struct{}) (bidsOut, error) { return bidsOut{}, nil })
	table := bidsTable()
	table.Commands[demoName] = cli.Command{Path: []string{"demo", "lookup"}}
	table.Commands["bids_corporation"] = cli.Command{Path: bidsPath, Owner: "corporationId",
		Flags: map[string]string{"corporationId": "corp"}}
	for _, tc := range []struct {
		name string
		ops  []operation.Operation
		want string
	}{
		{"shared path", []operation.Operation{lookup, bidsCharacter(), bidsCorporation(), bidsPublic()},
			"See neat demo bids --character, neat demo bids --corp and neat demo bids."},
		{"alone on its path", []operation.Operation{bidsCorporation(),
			operation.New(demoName, "See {{op bids_corporation}}.", operation.Read,
				func(context.Context, struct{}) (bidsOut, error) { return bidsOut{}, nil })},
			"See neat demo bids."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls int
			res := run(t, buildVariants(t, table, &calls, tc.ops...), "", "demo", "lookup", "--help")
			if !strings.Contains(oneSpace(res.stdout), tc.want) {
				t.Errorf("help lacks %q:\n%s", tc.want, res.stdout)
			}
		})
	}
}

func TestVariants_BuildErrors(t *testing.T) {
	type stringContractIn struct {
		AllianceID int32  `json:"allianceId"`
		ContractID string `json:"contractId,omitempty"`
	}
	type nestedOwnerIn struct {
		AllianceID *demoNested `json:"allianceId,omitempty"`
	}
	type needsCorporationIn struct {
		AllianceID    int32 `json:"allianceId"`
		CorporationID int64 `json:"corporationId"`
	}
	type optionalCorporationIn struct {
		AllianceID    int32 `json:"allianceId"`
		CorporationID int64 `json:"corporationId,omitempty"`
	}
	alliance := func(kind operation.Kind) operation.Operation {
		return operation.New("bids_alliance", "List an alliance's bids.", kind,
			func(context.Context, bidsAllianceIn) (bidsOut, error) { return bidsOut{}, nil })
	}
	tests := []struct {
		name string
		ops  []operation.Operation
		edit func(map[string]cli.Command)
		want []string
	}{
		{name: "same owner twice", ops: []operation.Operation{bidsCharacter(), bidsCorporation()},
			edit: func(c map[string]cli.Command) {
				c["bids_corporation"] = cli.Command{Path: bidsPath, Owner: "characterId"}
			},
			want: []string{"bids_character", "bids_corporation", "characterId"}},
		{name: "no owner twice", ops: []operation.Operation{bidsAlliance(), bidsPublic()},
			edit: func(c map[string]cli.Command) { c["bids_alliance"] = cli.Command{Path: bidsPath} },
			want: []string{"bids_alliance", "bids_public", "Owner"}},
		{name: "owner is not an input", ops: []operation.Operation{bidsCharacter(), bidsAlliance()},
			edit: func(c map[string]cli.Command) {
				c["bids_alliance"] = cli.Command{Path: bidsPath, Owner: "corporationId"}
			},
			want: []string{"bids_alliance", "corporationId"}},
		{name: "owner is not an input, alone on its path", ops: []operation.Operation{bidsAlliance()},
			edit: func(c map[string]cli.Command) {
				c["bids_alliance"] = cli.Command{Path: bidsPath, Owner: "corporationId"}
			},
			want: []string{"bids_alliance", "corporationId"}},
		{name: "owner has no flag", ops: []operation.Operation{bidsCharacter(),
			operation.New("bids_alliance", "Nested owner.", operation.Read, func(context.Context, nestedOwnerIn) (bidsOut, error) { return bidsOut{}, nil })},
			want: []string{"bids_alliance", "allianceId"}},
		{name: "read and write", ops: []operation.Operation{bidsCharacter(), alliance(operation.Write)},
			want: []string{"bids_character", "bids_alliance", "read", "write"}},
		{name: "flag with two types", ops: []operation.Operation{bidsCharacter(),
			operation.New("bids_alliance", "Text contract.", operation.Read, func(context.Context, stringContractIn) (bidsOut, error) { return bidsOut{}, nil })},
			want: []string{"bids_character", "bids_alliance", "--contract", "string"}},
		{name: "two owners on one flag", ops: []operation.Operation{bidsCorporation(), bidsAlliance()},
			edit: func(c map[string]cli.Command) {
				c["bids_alliance"] = cli.Command{Path: bidsPath, Owner: "allianceId", Flags: map[string]string{"allianceId": "corporation"}}
			},
			want: []string{"bids_corporation", "bids_alliance", "--corporation"}},
		{name: "requires another variant's owner", ops: []operation.Operation{bidsCorporation(),
			operation.New("bids_alliance", "Needs both.", operation.Read, func(context.Context, needsCorporationIn) (bidsOut, error) { return bidsOut{}, nil })},
			want: []string{"bids_corporation", "bids_alliance", "--corporation"}},
		{name: "takes another variant's owner, optionally", ops: []operation.Operation{bidsCorporation(),
			operation.New("bids_alliance", "Takes both.", operation.Read, func(context.Context, optionalCorporationIn) (bidsOut, error) { return bidsOut{}, nil })},
			want: []string{"bids_corporation", "bids_alliance", "--corporation", "optional"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			table := bidsTable()
			if tt.edit != nil {
				tt.edit(table.Commands)
			}
			var calls int
			_, err := cli.Build(table, tt.ops, staticSource(&calls, tt.ops...))
			if err == nil {
				t.Fatal("Build succeeded, want an error")
			}
			for _, want := range append(tt.want, "demo bids") {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("Build error %q does not name %q", err, want)
				}
			}
		})
	}
}
