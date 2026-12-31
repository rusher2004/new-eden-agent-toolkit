// Package cli is the command line adapter: it builds neat's urfave/cli
// command tree from operation.Operation values. Each operation is a leaf
// command at its table.Commands entry, or one of several that share a leaf
// and are selected by an owner flag (see Command.Owner); its flags come from its input struct, it writes
// its result as JSON on stdout, and it reports a failure as {"error": "..."}
// on stderr with exit code 1, or 2 for a usage error. Stdout holds nothing
// but the result; stderr holds progress lines, warnings as
// {"warning": "..."}, and the error. What the code below logs through slog
// goes there too: warnings and errors as warning lines, the rest as progress.
// Once an operation has succeeded its result is written and the exit code is
// 0: a failure to release the sources is a warning, and a progress or warning
// line that could not be written is dropped. SIGINT and SIGTERM cancel the
// running operation's context, so its cleanup runs. An unknown command under a
// group (or under the root, through HelpOrUnknown) is a usage error too.
//
// It imports only the standard library, urfave/cli and operation (enforced by
// tools/archaudit), so it knows nothing about any domain or data source.
package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/signal"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"

	urfave "github.com/urfave/cli/v3"

	"github.com/rusher2004/new-eden-agent-toolkit/operation"
)

// Exit codes a leaf returns.
const (
	exitFailure = 1
	exitUsage   = 2
)

// Source builds the working operations when a leaf runs, with a function that
// releases what it opened. Build never calls it while building or for help.
// warn reports something the caller should know that does not stop the run
// (a cache that could not open); the leaf writes it on stderr as
// {"warning": "..."}.
type Source = func(ctx context.Context, warn func(msg string)) (ops []operation.Operation, closeFn func() error, err error)

// Build returns the top-level group commands for describe, named by table, the operations
// whose names, descriptions and input types give the commands, help and
// flags. source is called only when a leaf runs; the leaf runs the operation
// of the same name from what it returns. Operations that share a path become
// one leaf, which runs the one its owner flags select (see variants.go).
//
// It fails when a described operation has no table.Commands entry or no description,
// when a path is both a leaf and a group, when a group has no table.Groups
// entry, when two input fields of one operation would take the same flag, or
// when operations that share a path have the same Command.Owner or can't be
// merged into one command (see checkVariants and mergeFlags).
func Build(table Table, describe []operation.Operation, source Source) ([]*urfave.Command, error) {
	var (
		errs   []error
		top    []*urfave.Command
		groups = map[string]*urfave.Command{}
		paths  []string                  // joined, in the order they first appear
		leaves = map[string][]leafSpec{} // joined path -> the operations that share it
	)
	names, flagErrs := newCommandNames(table, describe)
	errs = append(errs, checkReferences(describe)...)
	for _, op := range describe {
		if err, bad := flagErrs[op.Name]; bad {
			errs = append(errs, err)
			continue
		}
		command, ok := table.Commands[op.Name]
		path := command.Path
		if !ok {
			errs = append(errs, fmt.Errorf("operation %q has no command path in the cli table", op.Name))
			continue
		}
		if len(path) < 2 {
			errs = append(errs, fmt.Errorf("operation %q: command path %q needs a group and a leaf", op.Name, path))
			continue
		}
		if strings.TrimSpace(op.Description) == "" {
			errs = append(errs, fmt.Errorf("operation %q has no description", op.Name))
			continue
		}
		key := strings.Join(path, " ")
		if _, seen := leaves[key]; !seen {
			paths = append(paths, key)
		}
		leaves[key] = append(leaves[key], leafSpec{op: op, command: command})
	}
	for _, key := range paths {
		specs := leaves[key]
		path := specs[0].command.Path
		leaf, err := leafCommand(path[len(path)-1], specs, source, names)
		if err != nil {
			errs = append(errs, fmt.Errorf("command path %q: %w", key, err))
			continue
		}
		parent, err := group(table, path[:len(path)-1], groups, &top)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		parent.Commands = append(parent.Commands, leaf)
	}
	for _, key := range paths {
		if _, clash := groups[key]; clash {
			errs = append(errs, fmt.Errorf("operation %q: command path %q is also a group", leaves[key][0].op.Name, key))
		}
	}
	if err := errors.Join(errs...); err != nil {
		return nil, fmt.Errorf("build cli commands: %w", err)
	}
	sortCommands(top)
	return top, nil
}

// group returns the group command at path, creating it and its ancestors.
func group(table Table, path []string, groups map[string]*urfave.Command, top *[]*urfave.Command) (*urfave.Command, error) {
	var parent *urfave.Command
	for i := range path {
		key := strings.Join(path[:i+1], " ")
		g, ok := groups[key]
		if !ok {
			usage, ok := table.Groups[key]
			if !ok {
				return nil, fmt.Errorf("command group %q has no help in the cli table", key)
			}
			g = &urfave.Command{Name: path[i], Usage: usage, Action: HelpOrUnknown, OnUsageError: UsageError}
			groups[key] = g
			if parent == nil {
				*top = append(*top, g)
			} else {
				parent.Commands = append(parent.Commands, g)
			}
		}
		parent = g
	}
	return parent, nil
}

// HelpOrUnknown is the action of a command that only groups others: with no
// argument it shows the command's help, and with one (a command name that
// matched none of its subcommands) it fails as a usage error, writing
// {"error": "..."} on stderr and exiting 2. Build sets it on every group;
// the root command sets it itself.
func HelpOrUnknown(_ context.Context, cmd *urfave.Command) error {
	if !cmd.Args().Present() {
		show := urfave.ShowSubcommandHelp
		if cmd.Root() == cmd {
			show = urfave.ShowRootCommandHelp
		}
		if err := show(cmd); err != nil {
			return fmt.Errorf("show help for %q: %w", cmd.FullName(), err)
		}
		return nil
	}
	return fail(cmd, fmt.Errorf("unknown command %q for %q; run %q for the list", cmd.Args().First(), cmd.FullName(), cmd.FullName()+" --help"), exitUsage)
}

// UsageError is the OnUsageError of a command that only groups others (and of
// the root): a bad flag is a usage error, {"error": "..."} on stderr and exit
// 2, as it is for a leaf.
func UsageError(_ context.Context, cmd *urfave.Command, err error, _ bool) error {
	return fail(cmd, err, exitUsage)
}

func sortCommands(cmds []*urfave.Command) {
	slices.SortFunc(cmds, func(a, b *urfave.Command) int { return strings.Compare(a.Name, b.Name) })
	for _, c := range cmds {
		sortCommands(c.Commands)
	}
}

// leaf is one operation's command.
type leaf struct {
	op     operation.Operation
	flags  []inputFlag
	source Source
	// names words the command's help, flags and errors.
	names operation.Names
}

// leafSpec is a described operation and its place in the CLI.
type leafSpec struct {
	op      operation.Operation
	command Command
}

// leafCommand returns the command called name for the operations in specs,
// which share its path.
func leafCommand(name string, specs []leafSpec, source Source, names operation.Names) (*urfave.Command, error) {
	all := make([]variant, 0, len(specs))
	for _, spec := range specs {
		flags, err := inputFlags(spec.op, spec.command.Flags, names)
		if err != nil {
			return nil, err
		}
		v, err := newVariant(leaf{op: spec.op, flags: flags, source: source, names: names}, spec.command.Owner)
		if err != nil {
			return nil, err
		}
		all = append(all, v)
	}
	if len(all) > 1 {
		return variantsCommand(name, all)
	}
	l := all[0].leaf
	flags := make([]urfave.Flag, 0, len(l.flags))
	for _, f := range l.flags {
		flags = append(flags, f.urfaveFlag())
	}
	text := operation.Render(l.op.Description, names)
	return newCommand(name, firstSentence(text), text, l.op.Kind, flags, jsonOnly(all), l.choose), nil
}

// chooser reads a command's input and says which operation it is for. Every
// error is a usage error.
type chooser func(cmd *urfave.Command) (leaf, []byte, error)

// newCommand returns the command that runs what choose picks, with flags and
// the flags every leaf has. onlyJSON lists the inputs flags can't give.
func newCommand(name, usage, description string, kind operation.Kind, flags []urfave.Flag, onlyJSON []string, choose chooser) *urfave.Command {
	if kind == operation.Write {
		usage += " (changes state)"
		description += "\n\nThis command changes state."
	}
	jsonUsage := "the whole input as one JSON object, or - to read it from stdin; not combined with other input flags"
	if len(onlyJSON) > 0 {
		jsonUsage += "; the only way to give " + strings.Join(onlyJSON, ", ")
	}
	flags = append(flags,
		&urfave.StringFlag{Name: jsonFlag, Usage: jsonUsage},
		&urfave.BoolFlag{Name: prettyFlag, Usage: "indent the JSON output"},
	)
	return &urfave.Command{
		Name:        name,
		Usage:       usage,
		Description: description,
		Flags:       flags,
		// A list flag is repeated, never split: a value may hold a comma.
		DisableSliceFlagSeparator: true,
		// Flag parse errors (a bad number, an unknown flag) come here.
		OnUsageError: UsageError,
		Action:       action(choose),
	}
}

// action is every leaf's action: it picks the operation, runs it and reports
// its result or failure.
func action(choose chooser) urfave.ActionFunc {
	return func(ctx context.Context, cmd *urfave.Command) error {
		stderr := &stderrLines{w: cmd.Root().ErrWriter}
		defer routeLogs(stderr)()
		// By default Go kills a process that writes to a closed stdout or stderr
		// pipe. Receiving SIGPIPE makes the write return an error instead, so a
		// caller that stopped reading stderr doesn't cut an operation short.
		pipe := make(chan os.Signal, 1)
		signal.Notify(pipe, syscall.SIGPIPE)
		defer signal.Stop(pipe)

		if cmd.Args().Present() {
			return fail(cmd, fmt.Errorf("unexpected argument %q: input is given with flags or --json", cmd.Args().First()), exitUsage)
		}
		l, raw, err := choose(cmd)
		if err != nil {
			return fail(cmd, err, exitUsage)
		}
		return l.execute(ctx, cmd, raw, stderr)
	}
}

// execute runs the operation on raw and writes its result, or its failure.
func (l leaf) execute(ctx context.Context, cmd *urfave.Command, raw []byte, stderr *stderrLines) error {
	data, closeFn, code, err := l.run(ctx, raw, stderr)
	if err != nil {
		// The operation failed: a close failure joins its error, and the exit
		// code stays the one the failure chose.
		err = errors.Join(err, l.close(closeFn))
		// An error that words operations (esi.MissingScopeError) names this
		// adapter's commands and flags.
		err = l.usageMessage(cmd, err, code)
		return fail(cmd, errors.New(operation.ErrorText(err, l.names)), code)
	}
	if err := l.write(cmd, data); err != nil {
		return fail(cmd, errors.Join(err, l.close(closeFn)), exitFailure)
	}
	// The result is out, so a close failure no longer makes the run a
	// failure: it is reported as a warning and the exit code stays 0.
	if cerr := l.close(closeFn); cerr != nil {
		stderr.warning(cerr.Error())
	}
	// stderr.Err is deliberately not checked: the operation is done and its
	// result is out, so a lost progress or warning line must not make the
	// caller retry it, and stderr is the only place to report the loss.
	return nil
}

// write prints data, indented with --pretty, as one line on stdout.
func (l leaf) write(cmd *urfave.Command, data json.RawMessage) error {
	if cmd.Bool(prettyFlag) {
		var buf bytes.Buffer
		if err := json.Indent(&buf, data, "", "  "); err != nil {
			return fmt.Errorf("%s: indent output: %w", l.op.Name, err)
		}
		data = buf.Bytes()
	}
	if _, err := fmt.Fprintf(cmd.Root().Writer, "%s\n", data); err != nil {
		return fmt.Errorf("%s: write output: %w", l.op.Name, err)
	}
	return nil
}

// close calls closeFn, when there is one, and wraps its error.
func (l leaf) close(closeFn func() error) error {
	if closeFn == nil {
		return nil
	}
	if err := closeFn(); err != nil {
		return fmt.Errorf("%s: close sources: %w", l.op.Name, err)
	}
	return nil
}

// usageMessage names flags instead of JSON fields in an invalid-input error
// given with flags: a schema error such as missing properties: ["characterId"]
// becomes missing properties: [--character], so the caller is pointed at the
// flag to pass. The rest of the message is left as it is. Input given with
// --json keeps the field names, which are what the caller wrote.
func (l leaf) usageMessage(cmd *urfave.Command, err error, code int) error {
	if code != exitUsage || !errors.Is(err, operation.ErrInvalidInput) || cmd.IsSet(jsonFlag) {
		return err
	}
	msg := err.Error()
	for _, f := range l.flags {
		msg = strings.ReplaceAll(msg, strconv.Quote(f.jsonName), "--"+f.name)
		// A value the schema's bounds reject (a merged flag wider than the
		// selected operation's field) is reported at its schema path.
		msg = strings.ReplaceAll(msg, "/properties/"+f.jsonName+":", "--"+f.name+":")
	}
	// An input with no flag can only come from --json: say so where it is
	// missing.
	if schema := l.op.InputSchema(); schema != nil && strings.Contains(msg, "missing properties:") {
		for _, name := range slices.Sorted(maps.Keys(schema.Properties)) {
			if !slices.ContainsFunc(l.flags, func(f inputFlag) bool { return f.jsonName == name }) {
				msg = strings.ReplaceAll(msg, strconv.Quote(name), strconv.Quote(name)+" (no flag: give the whole input with --json instead of flags)")
			}
		}
	}
	if msg == err.Error() {
		return err
	}
	return errors.New(msg)
}

// run decodes raw, the input, builds the sources, runs the operation and
// encodes its output, returning the exit code that goes with an error and the
// function that closes the sources, which the caller calls once the result is
// written (or the failure known). closeFn is returned with an error too.
func (l leaf) run(ctx context.Context, raw []byte, stderr *stderrLines) (data json.RawMessage, closeFn func() error, code int, err error) {
	// Validate before building any source, so bad input touches nothing.
	if _, err := l.op.Decode(raw); err != nil {
		return nil, nil, exitUsage, err
	}

	// Only from here on: reading --json - above can't be cancelled, so Ctrl-C
	// must keep killing the process there. Once the first signal has cancelled
	// ctx, a second one kills the process as usual.
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	defer context.AfterFunc(ctx, stop)()

	ops, closeFn, err := l.source(ctx, stderr.warning)
	if err != nil {
		return nil, closeFn, exitFailure, fmt.Errorf("%s: open sources: %w", l.op.Name, err)
	}
	i := slices.IndexFunc(ops, func(o operation.Operation) bool { return o.Name == l.op.Name })
	if i < 0 {
		return nil, closeFn, exitFailure, fmt.Errorf("%s: the source provides no operation of that name", l.op.Name)
	}
	op := ops[i]
	in, err := op.Decode(raw)
	if err != nil {
		return nil, closeFn, exitUsage, err
	}

	out, err := op.Run(operation.WithProgress(operation.WithNames(ctx, l.names), stderr.progress), in)
	if err != nil {
		code := exitFailure
		if errors.Is(err, operation.ErrInvalidInput) {
			code = exitUsage
		}
		if serr := stderr.Err(); serr != nil {
			err = errors.Join(err, fmt.Errorf("%s: %w", op.Name, serr))
		}
		return nil, closeFn, code, err
	}
	// The operation succeeded, so a failed progress or warning write is not a
	// failure (see execute). The same encoding mcp.Register uses, so both adapters return the same
	// bytes for the same result.
	data, err = op.EncodeOutput(out)
	if err != nil {
		return nil, closeFn, exitFailure, err
	}
	if data == nil {
		data = json.RawMessage("null")
	}
	return data, closeFn, 0, nil
}

// stderrLines writes a leaf's progress and warning lines on stderr. An
// operation may report progress from several goroutines, so writes are
// serialized. The sinks can't return an error, so the first failed write is
// kept and later lines are dropped. The leaf joins it, read with Err, into the
// operation's error when the operation failed, and otherwise ignores it.
type stderrLines struct {
	mu  sync.Mutex
	w   io.Writer
	err error
}

// progress writes msg as a plain line.
func (s *stderrLines) progress(msg string) {
	s.writeLine([]byte(msg), "progress")
}

// warning writes msg as {"warning": "..."}.
func (s *stderrLines) warning(msg string) {
	line, err := json.Marshal(struct {
		Warning string `json:"warning"`
	}{Warning: msg})
	if err != nil {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.err == nil {
			s.err = fmt.Errorf("encode warning %q: %w", msg, err)
		}
		return
	}
	s.writeLine(line, "warning")
}

func (s *stderrLines) writeLine(line []byte, what string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err != nil {
		return
	}
	if _, err := fmt.Fprintf(s.w, "%s\n", line); err != nil {
		s.err = fmt.Errorf("write %s: %w", what, err)
	}
}

// Err is the first failed write, or nil.
func (s *stderrLines) Err() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.err
}

// choose is the chooser of a command with one operation.
func (l leaf) choose(cmd *urfave.Command) (leaf, []byte, error) {
	var (
		raw []byte
		err error
	)
	if cmd.IsSet(jsonFlag) {
		names := make([]string, 0, len(l.flags))
		for _, f := range l.flags {
			names = append(names, f.name)
		}
		raw, err = jsonInput(cmd, names)
	} else {
		raw, err = l.flagInput(cmd)
	}
	return l, raw, err
}

// flagInput builds the operation's input JSON from the input flags given.
func (l leaf) flagInput(cmd *urfave.Command) ([]byte, error) {
	obj := map[string]any{}
	for _, f := range l.flags {
		if cmd.IsSet(f.name) {
			obj[f.jsonName] = cmd.Value(f.name)
		}
	}
	raw, err := json.Marshal(obj)
	if err != nil {
		return nil, fmt.Errorf("%s: encode flags as input: %w", l.op.Name, err)
	}
	return raw, nil
}

// jsonInput reads the input given with --json, which none of the command's
// input flags, inputFlags, may be combined with.
func jsonInput(cmd *urfave.Command, inputFlags []string) ([]byte, error) {
	var set []string
	for _, name := range inputFlags {
		if cmd.IsSet(name) {
			set = append(set, "--"+name)
		}
	}
	if len(set) > 0 {
		return nil, fmt.Errorf("--json cannot be combined with %s", strings.Join(set, ", "))
	}
	raw := []byte(cmd.String(jsonFlag))
	source := "--json"
	if string(raw) == "-" {
		source = "stdin"
		r := cmd.Root().Reader
		if r == nil {
			return nil, errors.New("--json -: no stdin to read")
		}
		var err error
		if raw, err = io.ReadAll(r); err != nil {
			return nil, fmt.Errorf("--json -: read stdin: %w", err)
		}
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil, fmt.Errorf("--json: empty input from %s, want a JSON object", source)
	}
	return raw, nil
}

// fail writes err as {"error": "..."} on stderr and returns an exit error with
// no message, so nothing prints it again.
func fail(cmd *urfave.Command, err error, code int) error {
	line, merr := json.Marshal(struct {
		Error string `json:"error"`
	}{Error: err.Error()})
	if merr != nil {
		return urfave.Exit(fmt.Sprintf("%v (encoding the error as JSON failed: %v)", err, merr), code)
	}
	if _, werr := fmt.Fprintf(cmd.Root().ErrWriter, "%s\n", line); werr != nil {
		return urfave.Exit(fmt.Sprintf("%v (writing the error to stderr failed: %v)", err, werr), code)
	}
	return urfave.Exit("", code)
}

// firstSentence is description up to its first sentence end, without the
// period, for a command's one-line usage.
func firstSentence(description string) string {
	s := strings.TrimSpace(description)
	if i := strings.Index(s, ". "); i >= 0 {
		s = s[:i]
	}
	return strings.TrimSuffix(s, ".")
}

// commandNames words operations as the commands the table gives them, with the
// owner flag that selects the operation when several share the command, and
// inputs as the flags inputFlags derives. An operation the table lacks, or a
// field with no flag, keeps its plain name: the caller can still tell what
// to run, and the table gains the operation when its area migrates.
type commandNames struct {
	paths map[string]Command
	flags map[string]map[string]string // operation -> JSON field -> flag name
	// shared holds the joined paths that several described operations share.
	shared map[string]bool
}

// newCommandNames also returns, per operation whose flags can't be derived,
// the error that says why; Build reports it and skips that operation.
func newCommandNames(table Table, describe []operation.Operation) (commandNames, map[string]error) {
	n := commandNames{paths: table.Commands, flags: map[string]map[string]string{}, shared: map[string]bool{}}
	failed := map[string]error{}
	seen := map[string]bool{}
	for _, op := range describe {
		key := strings.Join(table.Commands[op.Name].Path, " ")
		n.shared[key] = seen[key]
		seen[key] = true
		// Placeholder text doesn't change a flag's name.
		flags, err := inputFlags(op, table.Commands[op.Name].Flags, plainNames{})
		if err != nil {
			failed[op.Name] = fmt.Errorf("operation %q: derive flag names: %w", op.Name, err)
			continue
		}
		m := make(map[string]string, len(flags))
		for _, f := range flags {
			m[f.jsonName] = f.name
		}
		n.flags[op.Name] = m
	}
	return n, failed
}

func (n commandNames) Op(name string) string {
	c, ok := n.paths[name]
	if !ok {
		return name
	}
	path := strings.Join(c.Path, " ")
	if flag, ok := n.flags[name][c.Owner]; ok && n.shared[path] {
		return "neat " + path + " --" + flag
	}
	return "neat " + path
}

func (n commandNames) Input(op, field string) string {
	if flag, ok := n.flags[op][field]; ok {
		return "--" + flag
	}
	return field
}

type plainNames struct{}

func (plainNames) Op(name string) string        { return name }
func (plainNames) Input(_, field string) string { return field }

// checkReferences fails for each operation whose text names an operation that
// isn't in the catalog, so an area can't land before the ones its text points
// at.
func checkReferences(describe []operation.Operation) []error {
	known := make(map[string]operation.Operation, len(describe))
	for _, op := range describe {
		known[op.Name] = op
	}
	var errs []error
	for _, op := range describe {
		for _, ref := range operation.References(op) {
			target, ok := known[ref.Op]
			if !ok {
				errs = append(errs, fmt.Errorf("operation %q: its text refers to operation %q, which is not in the catalog", op.Name, ref.Op))
				continue
			}
			if ref.Kind != operation.RefInput {
				continue
			}
			if schema := target.InputSchema(); schema == nil || schema.Properties[ref.Field] == nil {
				errs = append(errs, fmt.Errorf("operation %q: its text refers to input %q of operation %q, which has no such input", op.Name, ref.Field, ref.Op))
			}
		}
	}
	return errs
}
