package operation_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/google/jsonschema-go/jsonschema"

	"github.com/rusher2004/new-eden-agent-toolkit/operation"
)

type fakeNames struct{}

func (fakeNames) Op(name string) string         { return "<" + name + ">" }
func (fakeNames) Input(op, field string) string { return "[" + op + "." + field + "]" }

type wordedErr struct{}

func (wordedErr) Error() string { return "run add_character first" }
func (wordedErr) ErrorFor(n operation.Names) string {
	return "run " + n.Op("add_character") + " first"
}

func TestRender_ReplacesPlaceholders(t *testing.T) {
	got := operation.Render("use {{op list_characters}} then {{in add_character.characterId}} and {{op b}}", fakeNames{})
	want := "use <list_characters> then [add_character.characterId] and <b>"
	if got != want {
		t.Errorf("Render = %q, want %q", got, want)
	}
	const plain = "nothing to change { here } }}"
	if got := operation.Render(plain, fakeNames{}); got != plain {
		t.Errorf("Render(plain) = %q, want it unchanged", got)
	}
}

type tagUnknownKindIn struct {
	A string `json:"a" jsonschema:"{{tool x}}"`
}

type tagMissingNameIn struct {
	A string `json:"a" jsonschema:"{{op }}"`
}

type tagInNoFieldIn struct {
	A string `json:"a" jsonschema:"{{in add_character}}"`
}

func newWithTagIn[In any]() {
	operation.New("bad_op", "fine", operation.Read,
		func(_ context.Context, _ In) (okIn, error) { return okIn{}, nil })
}

type okIn struct {
	A string `json:"a" jsonschema:"see {{op other_op}}"`
}

func TestNew_PanicsOnMalformedPlaceholder(t *testing.T) {
	run := func(_ context.Context, _ okIn) (okIn, error) { return okIn{}, nil }
	cases := map[string]func(){
		"unknown kind in description":    func() { operation.New("bad_op", "see {{tool x}}", operation.Read, run) },
		"missing name":                   func() { operation.New("bad_op", "see {{op }}", operation.Read, run) },
		"in without field":               func() { operation.New("bad_op", "see {{in add_character}}", operation.Read, run) },
		"unclosed":                       func() { operation.New("bad_op", "see {{op x", operation.Read, run) },
		"unknown kind in struct tag":     newWithTagIn[tagUnknownKindIn],
		"missing name in struct tag":     newWithTagIn[tagMissingNameIn],
		"in without field in struct tag": newWithTagIn[tagInNoFieldIn],
	}
	for name, f := range cases {
		t.Run(name, func(t *testing.T) {
			defer func() {
				r := recover()
				if r == nil {
					t.Fatal("New did not panic")
				}
				msg := fmt.Sprint(r)
				if !strings.Contains(msg, "bad_op") {
					t.Errorf("panic %q does not name the operation", msg)
				}
				if !strings.Contains(msg, "placeholder") {
					t.Errorf("panic %q is not from the placeholder check", msg)
				}
			}()
			f()
		})
	}
}

func TestNew_AcceptsValidPlaceholders(t *testing.T) {
	op := operation.New("good", "see {{op other_op}} and {{in other_op.characterId}}", operation.Read,
		func(_ context.Context, _ okIn) (okIn, error) { return okIn{}, nil })
	refs := operation.References(op)
	want := []operation.Reference{
		{Kind: operation.RefOp, Op: "other_op"},
		{Kind: operation.RefInput, Op: "other_op", Field: "characterId"},
		{Kind: operation.RefOp, Op: "other_op"}, // input schema field description
		{Kind: operation.RefOp, Op: "other_op"}, // output schema field description
	}
	if !slices.Equal(refs, want) {
		t.Errorf("References = %v, want %v", refs, want)
	}
}

func TestRenderSchema_CopiesAndRendersNested(t *testing.T) {
	orig := &jsonschema.Schema{
		Type:        "object",
		Description: "top {{op a}}",
		Properties: map[string]*jsonschema.Schema{
			"p": {Description: "prop {{op b}}"},
			"list": {
				Type:  "array",
				Items: &jsonschema.Schema{Description: "item {{op c}}"},
			},
			"obj": {
				Type: "object",
				Properties: map[string]*jsonschema.Schema{
					"deep": {Description: "deep {{in d.f}}"},
				},
			},
		},
	}
	got := operation.RenderSchema(orig, fakeNames{})
	if got.Description != "top <a>" ||
		got.Properties["p"].Description != "prop <b>" ||
		got.Properties["list"].Items.Description != "item <c>" ||
		got.Properties["obj"].Properties["deep"].Description != "deep [d.f]" {
		t.Errorf("rendered schema = %v", got)
	}
	if orig.Description != "top {{op a}}" ||
		orig.Properties["p"].Description != "prop {{op b}}" ||
		orig.Properties["list"].Items.Description != "item {{op c}}" ||
		orig.Properties["obj"].Properties["deep"].Description != "deep {{in d.f}}" {
		t.Error("RenderSchema modified the original")
	}
	if operation.RenderSchema(nil, fakeNames{}) != nil {
		t.Error("RenderSchema(nil) != nil")
	}
}

func TestNamesFrom_DefaultsToPlainNames(t *testing.T) {
	n := operation.NamesFrom(context.Background())
	if got := n.Op("add_character"); got != "add_character" {
		t.Errorf("Op = %q, want add_character", got)
	}
	if got := n.Input("add_character", "characterId"); got != "characterId" {
		t.Errorf("Input = %q, want characterId", got)
	}
	ctx := operation.WithNames(context.Background(), fakeNames{})
	if got := operation.NamesFrom(ctx).Op("x"); got != "<x>" {
		t.Errorf("installed Op = %q, want <x>", got)
	}
}

func TestErrorText_RewordsWrappedError(t *testing.T) {
	n := fakeNames{}
	w := wordedErr{}
	if got, want := operation.ErrorText(w, n), "run <add_character> first"; got != want {
		t.Errorf("bare = %q, want %q", got, want)
	}
	wrapped := fmt.Errorf("list members: %w", w)
	if got, want := operation.ErrorText(wrapped, n), "list members: run <add_character> first"; got != want {
		t.Errorf("wrapped = %q, want %q", got, want)
	}
	joined := errors.Join(errors.New("other"), fmt.Errorf("ctx: %w", w))
	if got, want := operation.ErrorText(joined, n), "other\nctx: run <add_character> first"; got != want {
		t.Errorf("joined = %q, want %q", got, want)
	}
	twice := fmt.Errorf("lists: %w", errors.Join(fmt.Errorf("corp: %w", w), fmt.Errorf("alliance: %w", operation.NewWorded(func(n operation.Names) string { return "or " + n.Op("search") }))))
	if got, want := operation.ErrorText(twice, n), "lists: corp: run <add_character> first\nalliance: or <search>"; got != want {
		t.Errorf("two joined = %q, want %q", got, want)
	}
	same := errors.Join(w, w)
	if got, want := operation.ErrorText(same, n), "run <add_character> first\nrun <add_character> first"; got != want {
		t.Errorf("the same one twice = %q, want %q", got, want)
	}
	if got := operation.ErrorText(nil, n); got != "" {
		t.Errorf("nil = %q, want empty", got)
	}
	plain := errors.New("boom")
	if got := operation.ErrorText(plain, n); got != "boom" {
		t.Errorf("plain = %q, want boom", got)
	}
}

// flagNames words an input as the CLI does, with a flag.
type flagNames struct{ fakeNames }

func (flagNames) Input(_, _ string) string { return "--character" }

func TestNewWorded_WordsForEachAdapter(t *testing.T) {
	w := operation.NewWorded(func(n operation.Names) string { return "run " + n.Op("add_character") + " first" })
	if got, want := w.Error(), "run add_character first"; got != want {
		t.Errorf("Error() = %q, want %q", got, want)
	}
	// BadInput and wrapping keep it rewordable.
	err := fmt.Errorf("save: %w", operation.BadInput(w))
	if got, want := err.Error(), "save: run add_character first"; got != want {
		t.Errorf("wrapped Error() = %q, want %q", got, want)
	}
	if got, want := operation.ErrorText(err, fakeNames{}), "save: run <add_character> first"; got != want {
		t.Errorf("ErrorText = %q, want %q", got, want)
	}
	if !errors.Is(err, operation.ErrInvalidInput) {
		t.Error("the bad input mark is lost")
	}
}

func TestInputAnyForm(t *testing.T) {
	if got, want := operation.InputAnyForm(operation.NamesFrom(context.Background()), "save", "characterId"), "characterId"; got != want {
		t.Errorf("field name = %q, want %q", got, want)
	}
	if got, want := operation.InputAnyForm(flagNames{}, "save", "characterId"), "--character, or characterId in the --json input"; got != want {
		t.Errorf("flag = %q, want %q", got, want)
	}
}
