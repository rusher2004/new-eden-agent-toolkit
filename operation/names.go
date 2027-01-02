package operation

import (
	"context"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"
)

// Names is how an adapter refers to operations and their inputs: the MCP
// adapter uses tool names and JSON field names, the CLI its command paths and
// flags. It is an alias of an unnamed interface so a package can implement
// Worded without importing operation.
type Names = interface {
	// Op names an operation: "add_character" or "neat character add".
	Op(name string) string
	// Input names one of an operation's inputs: "characterId" or "--character".
	Input(op, field string) string
}

// RefKind says what a placeholder refers to.
type RefKind int

const (
	// RefOp is {{op <operation_name>}}.
	RefOp RefKind = iota
	// RefInput is {{in <operation_name>.<field>}}.
	RefInput
)

// Reference is one placeholder found in an operation's text. Field is empty
// for RefOp.
type Reference struct {
	Kind  RefKind
	Op    string
	Field string
}

// parsePlaceholders splits text at its placeholders. It returns the literal
// pieces and the references between them, so len(lits) == len(refs)+1, or an
// error naming the first malformed "{{".
func parsePlaceholders(text string) (lits []string, refs []Reference, err error) {
	for {
		i := strings.Index(text, "{{")
		if i < 0 {
			return append(lits, text), refs, nil
		}
		rest := text[i+2:]
		j := strings.Index(rest, "}}")
		if j < 0 {
			return nil, nil, fmt.Errorf("unclosed placeholder %q", text[i:])
		}
		ref, err := parseReference(rest[:j])
		if err != nil {
			return nil, nil, fmt.Errorf("placeholder %q: %w", text[i:i+2+j+2], err)
		}
		lits = append(lits, text[:i])
		refs = append(refs, ref)
		text = rest[j+2:]
	}
}

func parseReference(inner string) (Reference, error) {
	kind, arg, _ := strings.Cut(strings.TrimSpace(inner), " ")
	arg = strings.TrimSpace(arg)
	switch kind {
	case "op":
		if !isIdent(arg) {
			return Reference{}, fmt.Errorf("op needs an operation name, got %q", arg)
		}
		return Reference{Kind: RefOp, Op: arg}, nil
	case "in":
		op, field, ok := strings.Cut(arg, ".")
		if !ok || !isIdent(op) || !isIdent(field) {
			return Reference{}, fmt.Errorf("in needs <operation_name>.<field>, got %q", arg)
		}
		return Reference{Kind: RefInput, Op: op, Field: field}, nil
	default:
		return Reference{}, fmt.Errorf("unknown kind %q, want op or in", kind)
	}
}

func isIdent(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '_':
		default:
			return false
		}
	}
	return true
}

// Render replaces each {{op name}} and {{in op.field}} in text with n's words
// for it. New has already rejected malformed placeholders in every operation's
// description and schemas, so Render has no error; text it can't parse is
// returned as it is.
func Render(text string, n Names) string {
	lits, refs, err := parsePlaceholders(text)
	if err != nil {
		return text
	}
	var b strings.Builder
	for i, lit := range lits {
		b.WriteString(lit)
		if i < len(refs) {
			r := refs[i]
			if r.Kind == RefOp {
				b.WriteString(n.Op(r.Op))
			} else {
				b.WriteString(n.Input(r.Op, r.Field))
			}
		}
	}
	return b.String()
}

// RenderSchema returns a copy of s with every description rendered by n. s is
// not modified.
func RenderSchema(s *jsonschema.Schema, n Names) *jsonschema.Schema {
	c := s.CloneSchemas()
	walkSchema(c, func(x *jsonschema.Schema) { x.Description = Render(x.Description, n) })
	return c
}

// walkSchema calls f on s and every schema under it.
func walkSchema(s *jsonschema.Schema, f func(*jsonschema.Schema)) {
	if s == nil {
		return
	}
	f(s)
	v := reflect.ValueOf(s).Elem()
	for _, fv := range v.Fields() {
		if !fv.CanInterface() {
			continue
		}
		switch c := fv.Interface().(type) {
		case *jsonschema.Schema:
			walkSchema(c, f)
		case []*jsonschema.Schema:
			for _, e := range c {
				walkSchema(e, f)
			}
		case map[string]*jsonschema.Schema:
			for _, k := range slices.Sorted(maps.Keys(c)) {
				walkSchema(c[k], f)
			}
		}
	}
}

// descriptions lists the operation's description, then every description in
// its input and output schemas.
func descriptions(o Operation) []string {
	out := []string{o.Description}
	for _, s := range []*jsonschema.Schema{o.inputSchema, o.outputSchema} {
		walkSchema(s, func(x *jsonschema.Schema) {
			if x.Description != "" {
				out = append(out, x.Description)
			}
		})
	}
	return out
}

// References returns every placeholder in op's description and schemas, so an
// adapter can check that each operation and input it names exists.
func References(op Operation) []Reference {
	var all []Reference
	for _, d := range descriptions(op) {
		// New has checked the text; a parse error here has nothing to report.
		if _, refs, err := parsePlaceholders(d); err == nil {
			all = append(all, refs...)
		}
	}
	return all
}

// checkPlaceholders returns an error naming the first malformed placeholder in
// the operation's description or schemas.
func checkPlaceholders(o Operation) error {
	for _, d := range descriptions(o) {
		if _, _, err := parsePlaceholders(d); err != nil {
			return fmt.Errorf("description %q: %w", d, err)
		}
	}
	return nil
}

type plainNames struct{}

func (plainNames) Op(name string) string        { return name }
func (plainNames) Input(_, field string) string { return field }

type namesKey struct{}

// WithNames returns a context carrying n, the words of the adapter running an
// operation, for Run to word errors with.
func WithNames(ctx context.Context, n Names) context.Context {
	return context.WithValue(ctx, namesKey{}, n)
}

// NamesFrom returns the Names WithNames installed, or one giving operation and
// field names as they are when there is none.
func NamesFrom(ctx context.Context) Names {
	if n, ok := ctx.Value(namesKey{}).(Names); ok && n != nil {
		return n
	}
	return plainNames{}
}

// Worded is implemented by an error whose message tells the caller what to run
// next, and so has to name operations the way the calling adapter does.
type Worded interface {
	error
	// ErrorFor is the message as n would word it.
	ErrorFor(n Names) string
}

// worded is the Worded NewWorded returns.
type worded struct{ text func(n Names) string }

func (w worded) Error() string { return w.text(plainNames{}) }

func (w worded) ErrorFor(n Names) string { return w.text(n) }

// NewWorded returns an error whose message text builds from the names of the
// adapter reporting it. Its Error() uses operation and field names as they are,
// which is also how MCP words it.
func NewWorded(text func(n Names) string) Worded { return worded{text} }

// InputAnyForm names an input of op for an error that may be reported whichever
// way the input was given. An adapter with its own name for the field (the
// CLI's --character) also takes the whole input as JSON, where flags can't be
// added, so both names are given; one that uses the field name gives just that.
func InputAnyForm(n Names, op, field string) string {
	name := n.Input(op, field)
	if name == field {
		return name
	}
	return name + ", or " + field + " in the --json input"
}

// ErrorText is err's message with every Worded error in it reworded for n,
// including each of several joined ones. Context wrapped around them
// ("list members: ...") is kept. An error with no Worded in it gives
// err.Error().
func ErrorText(err error, n Names) string {
	if err == nil {
		return ""
	}
	full := err.Error()
	var b strings.Builder
	for _, w := range wordedIn(err) {
		// Each replaces one occurrence, after the one before it, so two with
		// the same text are both reworded and nothing is reworded twice.
		before, after, ok := strings.Cut(full, w.Error())
		if !ok || w.Error() == "" {
			continue
		}
		b.WriteString(before)
		b.WriteString(w.ErrorFor(n))
		full = after
	}
	return b.String() + full
}

// wordedIn lists the outermost Worded errors in err's tree, in the order their
// messages read.
func wordedIn(err error) []Worded {
	if w, ok := err.(Worded); ok {
		return []Worded{w}
	}
	switch e := err.(type) {
	case interface{ Unwrap() error }:
		return wordedIn(e.Unwrap())
	case interface{ Unwrap() []error }:
		var out []Worded
		for _, sub := range e.Unwrap() {
			out = append(out, wordedIn(sub)...)
		}
		return out
	}
	return nil
}
