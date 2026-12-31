package operation_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"testing"

	"github.com/rusher2004/new-eden-agent-toolkit/operation"
)

type doubleIn struct {
	A int `json:"a"`
}

type doubleOut struct {
	B int `json:"b"`
}

func newDoubleOp() operation.Operation {
	return operation.New("double", "doubles a", operation.Read,
		func(_ context.Context, in doubleIn) (doubleOut, error) {
			return doubleOut{B: in.A * 2}, nil
		})
}

func TestNew_RunsTypedFunction(t *testing.T) {
	op := newDoubleOp()
	in, err := op.Decode([]byte(`{"a":2}`))
	if err != nil {
		t.Fatalf("Decode: %v", err)
	}
	got, err := op.Run(context.Background(), in)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	out, ok := got.(doubleOut)
	if !ok {
		t.Fatalf("Run returned %T, want doubleOut", got)
	}
	if out.B != 4 {
		t.Errorf("B = %d, want 4 (double of 2)", out.B)
	}
	if op.Name != "double" || op.Description != "doubles a" || op.Kind != operation.Read {
		t.Errorf("metadata = %q %q %v", op.Name, op.Description, op.Kind)
	}
}

func TestNew_EmptyInputDecodesAsEmptyObject(t *testing.T) {
	type optIn struct {
		A int `json:"a,omitempty"`
	}
	op := operation.New("opt", "", operation.Read,
		func(_ context.Context, in optIn) (doubleOut, error) { return doubleOut{B: in.A}, nil })
	for _, raw := range [][]byte{nil, {}} {
		in, err := op.Decode(raw)
		if err != nil {
			t.Fatalf("Decode(%q): %v", raw, err)
		}
		if _, err := op.Run(context.Background(), in); err != nil {
			t.Fatalf("Run: %v", err)
		}
	}
}

func TestDecode_RejectsInvalidInput(t *testing.T) {
	op := newDoubleOp()
	cases := map[string]string{
		"unknown field":  `{"a":1,"c":2}`,
		"wrong type":     `{"a":"two"}`,
		"missing field":  `{}`,
		"malformed JSON": `{"a":`,
		"not an object":  `[1]`,
	}
	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := op.Decode([]byte(raw))
			if !errors.Is(err, operation.ErrInvalidInput) {
				t.Fatalf("Decode(%s) error = %v, want ErrInvalidInput", raw, err)
			}
		})
	}
}

func TestSchemas_UseJSONAndJSONSchemaTags(t *testing.T) {
	type in struct {
		CharacterID int32  `json:"characterId" jsonschema:"the character"`
		Note        string `json:"note,omitempty"`
	}
	type out struct {
		Name string `json:"name"`
	}
	op := operation.New("tagged", "", operation.Write,
		func(context.Context, in) (out, error) { return out{}, nil })

	s := op.InputSchema()
	prop, ok := s.Properties["characterId"]
	if !ok {
		t.Fatalf("no characterId property in %v", s.Properties)
	}
	if prop.Description != "the character" {
		t.Errorf("description = %q, want %q", prop.Description, "the character")
	}
	if !slices.Contains(s.Required, "characterId") {
		t.Errorf("required = %v, want characterId in it", s.Required)
	}
	if slices.Contains(s.Required, "note") {
		t.Errorf("required = %v, omitempty note must not be required", s.Required)
	}
	if _, ok := op.OutputSchema().Properties["name"]; !ok {
		t.Errorf("output schema has no name property: %v", op.OutputSchema().Properties)
	}
}

func TestRun_WrongInputTypeIsError(t *testing.T) {
	op := newDoubleOp()
	for _, bad := range []any{nil, doubleIn{A: 1}, "x"} {
		if _, err := op.Run(context.Background(), bad); err == nil {
			t.Errorf("Run(%#v) returned no error", bad)
		}
	}
}

func TestProgress_ReachesSink(t *testing.T) {
	var got []string
	ctx := operation.WithProgress(context.Background(), func(msg string) { got = append(got, msg) })
	operation.Progress(ctx, "one")
	operation.Progress(ctx, "two")
	if !slices.Equal(got, []string{"one", "two"}) {
		t.Errorf("sink got %v, want [one two]", got)
	}
	// Without a sink, Progress is a no-op and must not panic.
	operation.Progress(context.Background(), "ignored")
}

func TestEncodeOutput_MarshalsOutput(t *testing.T) {
	op := newDoubleOp()
	got, err := op.EncodeOutput(doubleOut{B: 3})
	if err != nil {
		t.Fatalf("EncodeOutput: %v", err)
	}
	if string(got) != `{"b":3}` {
		t.Errorf("EncodeOutput = %s, want {\"b\":3}", got)
	}
}

func TestEncodeOutput_RejectsOutputNotMatchingSchema(t *testing.T) {
	op := newDoubleOp()
	// A value of the wrong type marshals to JSON the schema rejects (b missing).
	if _, err := op.EncodeOutput(struct {
		C int `json:"c"`
	}{C: 1}); err == nil {
		t.Fatal("EncodeOutput of a value lacking required b returned no error")
	}
}

func TestEncodeOutput_TypedNilPointerIsElementZero(t *testing.T) {
	op := operation.New("ptr", "", operation.Read,
		func(context.Context, doubleIn) (*doubleOut, error) { return nil, nil })
	got, err := op.EncodeOutput((*doubleOut)(nil))
	if err != nil {
		t.Fatalf("EncodeOutput: %v", err)
	}
	if string(got) != `{"b":0}` {
		t.Errorf("EncodeOutput(nil *doubleOut) = %s, want {\"b\":0}", got)
	}
}

func TestEncodeOutput_AnyOutHasNoSchema(t *testing.T) {
	op := operation.New("anyout", "", operation.Read,
		func(context.Context, doubleIn) (any, error) { return nil, nil })
	got, err := op.EncodeOutput([]int{1, 2})
	if err != nil {
		t.Fatalf("EncodeOutput: %v", err)
	}
	if string(got) != `[1,2]` {
		t.Errorf("EncodeOutput = %s, want [1,2]", got)
	}
	if got, err := op.EncodeOutput(nil); err != nil || got != nil {
		t.Errorf("EncodeOutput(nil) = %s, %v; want nil, nil", got, err)
	}
}

type bigIDIn struct {
	ID int64 `json:"id"`
}

type bigIDOut struct {
	ID int64 `json:"id"`
}

func TestDecodeAndEncodeOutput_KeepLargeIntegersExact(t *testing.T) {
	const big = int64(9007199254740993) // 2^53 + 1, not representable as float64
	op := operation.New("echo_id", "echoes an id", operation.Read,
		func(_ context.Context, in bigIDIn) (bigIDOut, error) {
			return bigIDOut{ID: in.ID}, nil
		})
	in, err := op.Decode([]byte(`{"id":9007199254740993}`))
	if err != nil {
		t.Fatalf("Decode: %v", err)
	}
	if got := in.(*bigIDIn).ID; got != big {
		t.Fatalf("decoded ID = %d, want %d", got, big)
	}
	out, err := op.EncodeOutput(bigIDOut{ID: big})
	if err != nil {
		t.Fatalf("EncodeOutput: %v", err)
	}
	if string(out) != `{"id":9007199254740993}` {
		t.Fatalf("encoded output = %s, want the ID unrounded", out)
	}
}

// JSON has one number type, so a caller may write a whole number as 7.0 or
// 7e0. The schema accepts those as integers, and so must the decode into In.
func TestDecode_AcceptsWholeNumbersInAnyNotation(t *testing.T) {
	type input struct {
		ID    int64   `json:"id"`
		IDs   []int32 `json:"ids,omitempty"`
		Ratio float64 `json:"ratio,omitempty"`
	}
	op := operation.New("demo", "Demo.", operation.Read, func(_ context.Context, in input) (input, error) { return in, nil })

	tests := []struct {
		name, raw string
		want      input
	}{
		{"trailing zero", `{"id":7.0}`, input{ID: 7}},
		{"zero exponent", `{"id":7e0}`, input{ID: 7}},
		{"positive exponent", `{"id":1.5E3}`, input{ID: 1500}},
		{"negative exponent", `{"id":-700e-2}`, input{ID: -7}},
		{"zero", `{"id":0.0}`, input{ID: 0}},
		{"underflow to zero", `{"id":1e-999999999}`, input{ID: 0}},
		{"above 2^53 stays exact", `{"id":9007199254740993.0}`, input{ID: 9007199254740993}},
		{"inside an array", `{"id":1,"ids":[2.0,3e1]}`, input{ID: 1, IDs: []int32{2, 30}}},
		{"fraction in a float field", `{"id":1,"ratio":0.25}`, input{ID: 1, Ratio: 0.25}},
		{"whole number in a float field", `{"id":1,"ratio":2.0}`, input{ID: 1, Ratio: 2}},
		{"large float", `{"id":1,"ratio":1e300}`, input{ID: 1, Ratio: 1e300}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in, err := op.Decode([]byte(tt.raw))
			if err != nil {
				t.Fatalf("Decode(%s): %v", tt.raw, err)
			}
			out, err := op.Run(t.Context(), in)
			if err != nil {
				t.Fatalf("Run: %v", err)
			}
			if !reflect.DeepEqual(out, tt.want) {
				t.Errorf("Decode(%s) = %+v, want %+v", tt.raw, out, tt.want)
			}
		})
	}

	if _, err := op.Decode([]byte(`{"id":7.5}`)); !errors.Is(err, operation.ErrInvalidInput) {
		t.Errorf("Decode of a fraction for an integer: got %v, want ErrInvalidInput", err)
	}
}

func TestBadInput_KeepsText(t *testing.T) {
	cause := errors.New("give account or notes")
	if got := operation.BadInput(cause).Error(); got != cause.Error() {
		t.Errorf("Error() = %q, want %q", got, cause.Error())
	}
}

func TestBadInput_IsInvalidInput(t *testing.T) {
	if !errors.Is(operation.BadInput(errors.New("x")), operation.ErrInvalidInput) {
		t.Error("errors.Is(BadInput(err), ErrInvalidInput) = false, want true")
	}
}

func TestBadInput_KeepsCause(t *testing.T) {
	cause := errors.New("x")
	wrapped := fmt.Errorf("outer: %w", operation.BadInput(cause))
	if !errors.Is(wrapped, cause) {
		t.Error("errors.Is(BadInput(err), err) = false, want true")
	}
	if !errors.Is(wrapped, operation.ErrInvalidInput) {
		t.Error("a wrapped BadInput is not ErrInvalidInput")
	}
}

func TestBadInput_Nil(t *testing.T) {
	if err := operation.BadInput(nil); err != nil {
		t.Errorf("BadInput(nil) = %v, want nil", err)
	}
}
