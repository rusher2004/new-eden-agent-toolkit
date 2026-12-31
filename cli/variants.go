package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"

	urfave "github.com/urfave/cli/v3"

	"github.com/rusher2004/new-eden-agent-toolkit/operation"
)

// actingField is the owner input that gives way to any other: with a
// corporation given too, characterId is the character whose roles read it.
const actingField = "characterId"

// variant is one of the operations that share a command path, selected by the
// flag of its owner field.
type variant struct {
	leaf
	owner     string // Command.Owner; empty for the variant run without an owner
	ownerFlag string // the owner field's flag, without dashes
}

// label is how help and errors say when v runs.
func (v variant) label() string {
	if v.owner == "" {
		return "without an owner flag"
	}
	return "with --" + v.ownerFlag
}

// flag returns v's flag called name.
func (v variant) flag(name string) (inputFlag, bool) {
	i := slices.IndexFunc(v.flags, func(f inputFlag) bool { return f.name == name })
	if i < 0 {
		return inputFlag{}, false
	}
	return v.flags[i], true
}

// newVariant pairs l with its owner field, which must be an input with a flag.
func newVariant(l leaf, owner string) (variant, error) {
	v := variant{leaf: l, owner: owner}
	if owner == "" {
		return v, nil
	}
	i := slices.IndexFunc(l.flags, func(f inputFlag) bool { return f.jsonName == owner })
	if i < 0 {
		return variant{}, fmt.Errorf("operation %q: Owner %q is not an input field with a flag", l.op.Name, owner)
	}
	v.ownerFlag = l.flags[i].name
	return v, nil
}

// variants is a command that several operations share.
type variants struct {
	all   []variant
	flags []mergedFlag
}

// mergedFlag is one flag of a shared command, with the variants that take it.
type mergedFlag struct {
	name   string
	typ    reflect.Type // wide enough for every taker
	takers []variant
	shared bool // every variant takes it
}

// variantsCommand returns the one command that runs whichever of all the owner
// flags select. It fails when the variants can't be told apart or can't share
// their flags.
func variantsCommand(name string, all []variant) (*urfave.Command, error) {
	if err := checkVariants(all); err != nil {
		return nil, err
	}
	merged, err := mergeFlags(all)
	if err != nil {
		return nil, err
	}
	vs := variants{all: all, flags: merged}
	flags := make([]urfave.Flag, 0, len(merged))
	for _, m := range merged {
		flags = append(flags, flagFor(m.name, m.usage(), m.typ))
	}
	usage, description := vs.help()
	return newCommand(name, usage, description, all[0].op.Kind, flags, jsonOnly(all), vs.choose), nil
}

// checkVariants fails when two variants have the same owner, or owners on the
// same flag, when they mix reads and writes, or when one takes another's
// owner flag, which no one could ever give it.
func checkVariants(all []variant) error {
	var errs []error
	for i, b := range all {
		for _, a := range all[:i] {
			switch {
			case a.owner == b.owner && a.owner == "":
				errs = append(errs, fmt.Errorf("operations %q and %q both have no Owner: only one can run without an owner flag", a.op.Name, b.op.Name))
			case a.owner == b.owner:
				errs = append(errs, fmt.Errorf("operations %q and %q both have Owner %q", a.op.Name, b.op.Name, a.owner))
			case a.owner != "" && a.ownerFlag == b.ownerFlag:
				errs = append(errs, fmt.Errorf("operations %q and %q are both selected by --%s", a.op.Name, b.op.Name, a.ownerFlag))
			}
			if a.op.Kind != b.op.Kind {
				errs = append(errs, fmt.Errorf("operations %q (%s) and %q (%s) mix reading and changing state", a.op.Name, kindWord(a.op.Kind), b.op.Name, kindWord(b.op.Kind)))
			}
		}
		for _, other := range all {
			if other.owner == "" || other.op.Name == b.op.Name || other.ownerFlag == b.ownerFlag {
				continue
			}
			if other.owner == actingField && b.owner != "" {
				continue
			}
			f, ok := b.flag(other.ownerFlag)
			switch {
			case ok && f.required:
				errs = append(errs, fmt.Errorf("operation %q can never be selected: it requires --%s, which selects %q", b.op.Name, f.name, other.op.Name))
			case ok:
				// Giving the flag selects the other variant, so b could never
				// be run with it.
				errs = append(errs, fmt.Errorf("operation %q takes --%s optionally, which can never be given to it: the flag selects %q", b.op.Name, f.name, other.op.Name))
			}
		}
	}
	return errors.Join(errs...)
}

func kindWord(k operation.Kind) string {
	if k == operation.Write {
		return "write"
	}
	return "read"
}

// mergeFlags lists the variants' flags, each once, in the order they first
// appear.
func mergeFlags(all []variant) ([]mergedFlag, error) {
	var merged []mergedFlag
	for _, v := range all {
		for _, f := range v.flags {
			i := slices.IndexFunc(merged, func(m mergedFlag) bool { return m.name == f.name })
			if i < 0 {
				merged = append(merged, mergedFlag{name: f.name, typ: f.typ, takers: []variant{v}})
				continue
			}
			typ, ok := mergeTypes(merged[i].typ, f.typ)
			if !ok {
				return nil, fmt.Errorf("operations %q and %q give --%s different types (%s and %s)", merged[i].takers[0].op.Name, v.op.Name, f.name, merged[i].typ, f.typ)
			}
			merged[i].typ = typ
			merged[i].takers = append(merged[i].takers, v)
		}
	}
	for i := range merged {
		merged[i].shared = len(merged[i].takers) == len(all)
	}
	return merged, nil
}

// mergeTypes returns a type whose flag holds the values of both a and b: the
// one they share, or int64 for int32 and int64, alone or in slices. Decode
// rejects a value the selected operation's own field can't hold.
func mergeTypes(a, b reflect.Type) (reflect.Type, bool) {
	if a.Kind() == reflect.Slice && b.Kind() == reflect.Slice {
		elem, ok := mergeTypes(a.Elem(), b.Elem())
		if !ok {
			return nil, false
		}
		return reflect.SliceOf(elem), true
	}
	isInt := func(t reflect.Type) bool { return t.Kind() == reflect.Int32 || t.Kind() == reflect.Int64 }
	switch {
	case a.Kind() == b.Kind():
		return a, true
	case isInt(a) && isInt(b):
		return reflect.TypeFor[int64](), true
	}
	return nil, false
}

// usage is the flag's help: its text, once when every variant that takes it
// words it alike and per variant otherwise, then which variants take and
// require it.
func (m mergedFlag) usage() string {
	var texts, perVariant []string
	var required, optional []variant
	owner := false
	for _, v := range m.takers {
		f, _ := v.flag(m.name)
		if f.usage != "" {
			perVariant = append(perVariant, v.label()+": "+f.usage)
			if !slices.Contains(texts, f.usage) {
				texts = append(texts, f.usage)
			}
		}
		switch {
		case v.ownerFlag == m.name:
			// Giving the flag is what selects v, so saying v needs it adds
			// nothing.
			owner = true
		case f.required:
			required = append(required, v)
		default:
			optional = append(optional, v)
		}
	}
	text := strings.Join(texts, "")
	if len(texts) > 1 {
		text = strings.Join(perVariant, "; ")
	}

	var notes []string
	if !m.shared && !owner {
		notes = append(notes, "only "+labels(m.takers))
	}
	switch {
	case len(required) == 0:
	case len(optional) == 0 && !owner:
		notes = append(notes, "required")
	default:
		notes = append(notes, "required "+labels(required))
	}
	if owner && len(optional) > 0 {
		notes = append(notes, "optional "+labels(optional))
	}
	if len(notes) > 0 {
		text = strings.TrimSpace(text + " (" + strings.Join(notes, "; ") + ")")
	}
	return text
}

// labels joins the variants' labels: "with --character, --corporation or
// without an owner flag".
func labels(vs []variant) string {
	var parts []string
	for _, v := range vs {
		if v.owner != "" {
			parts = append(parts, "--"+v.ownerFlag)
		}
	}
	if len(parts) > 0 {
		parts[0] = "with " + parts[0]
	}
	for _, v := range vs {
		if v.owner == "" {
			parts = append(parts, v.label())
		}
	}
	return joinOr(parts)
}

// joinOr joins parts as "a, b or c".
func joinOr(parts []string) string {
	if len(parts) < 2 {
		return strings.Join(parts, "")
	}
	last := len(parts) - 1
	return strings.Join(parts[:last], ", ") + " or " + parts[last]
}

// help returns the command's one-line usage, which is the first variant's with
// the owner flags of the rest, and its description, which gives each variant's
// under its owner flag.
func (vs variants) help() (usage, description string) {
	first := vs.all[0]
	usage = fmt.Sprintf("%s (also %s)", firstSentence(operation.Render(first.op.Description, first.names)), labels(vs.all[1:]))
	intro := "The owner flag selects what runs."
	if flag := vs.actingFlag(); flag != "" {
		intro += fmt.Sprintf(" --%s given with another owner flag is the acting character.", flag)
	}
	paragraphs := []string{intro}
	for _, v := range vs.all {
		label := v.label()
		paragraphs = append(paragraphs, strings.ToUpper(label[:1])+label[1:]+": "+operation.Render(v.op.Description, v.names))
	}
	return usage, strings.Join(paragraphs, "\n\n")
}

// actingFlag is the flag that selects the character variant and that another
// owner's variant takes too, as its acting character; "" when there is none.
func (vs variants) actingFlag() string {
	i := slices.IndexFunc(vs.all, func(v variant) bool { return v.owner == actingField })
	if i < 0 {
		return ""
	}
	name := vs.all[i].ownerFlag
	for _, v := range vs.all {
		if _, ok := v.flag(name); ok && v.owner != "" && v.owner != actingField {
			return name
		}
	}
	return ""
}

// choose picks the variant the given input selects and returns it with that
// input. Every error is a usage error.
func (vs variants) choose(cmd *urfave.Command) (leaf, []byte, error) {
	names := make([]string, 0, len(vs.flags))
	for _, m := range vs.flags {
		names = append(names, m.name)
	}
	if cmd.IsSet(jsonFlag) {
		raw, err := jsonInput(cmd, names)
		if err != nil {
			return leaf{}, nil, err
		}
		return vs.chooseJSON(raw)
	}
	v, err := vs.pick(
		func(v variant) bool { return cmd.IsSet(v.ownerFlag) },
		func(v variant) string { return "--" + v.ownerFlag },
	)
	if err != nil {
		return leaf{}, nil, err
	}
	var foreign []string
	for _, m := range vs.flags {
		if _, ok := v.flag(m.name); !ok && cmd.IsSet(m.name) {
			msg := fmt.Sprintf("--%s cannot be used %s", m.name, v.label())
			if !slices.ContainsFunc(m.takers, func(t variant) bool { return t.ownerFlag == m.name }) {
				msg += ", only " + labels(m.takers)
			}
			foreign = append(foreign, msg)
		}
	}
	if len(foreign) > 0 {
		return leaf{}, nil, errors.New(strings.Join(foreign, "; "))
	}
	raw, err := v.flagInput(cmd)
	if err != nil {
		return leaf{}, nil, err
	}
	return v.leaf, raw, nil
}

// chooseJSON is choose for input given with --json. An owner field that is
// null counts as not given, so it is left out of the input of a variant that
// has no such field, which would otherwise reject it.
func (vs variants) chooseJSON(raw []byte) (leaf, []byte, error) {
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err != nil {
		return leaf{}, nil, fmt.Errorf("--json: want a JSON object: %w", err)
	}
	if obj == nil {
		return leaf{}, nil, errors.New("--json: want a JSON object, got null")
	}
	given := func(field string) bool {
		value, ok := obj[field]
		return ok && string(value) != "null"
	}
	v, err := vs.pick(
		func(v variant) bool { return given(v.owner) },
		func(v variant) string { return strconv.Quote(v.owner) },
	)
	if err != nil {
		return leaf{}, nil, fmt.Errorf("--json: %w", err)
	}
	dropped := false
	for _, other := range vs.all {
		_, present := obj[other.owner]
		if !present || given(other.owner) || v.hasField(other.owner) {
			continue
		}
		delete(obj, other.owner)
		dropped = true
	}
	if dropped {
		if raw, err = json.Marshal(obj); err != nil {
			return leaf{}, nil, fmt.Errorf("%s: encode input: %w", v.op.Name, err)
		}
	}
	return v.leaf, raw, nil
}

// hasField reports whether v's input has the field.
func (v variant) hasField(field string) bool {
	schema := v.op.InputSchema()
	return schema != nil && schema.Properties[field] != nil
}

// pick applies the selection rule: of the variants whose owner is given,
// actingField's gives way to any other; one left runs, more are a conflict,
// and none runs the variant without an owner, if there is one. name is how an
// error names a variant's owner, in the caller's own terms.
func (vs variants) pick(given func(variant) bool, name func(variant) string) (variant, error) {
	var selected, owned []variant
	var unowned *variant
	for i, v := range vs.all {
		if v.owner == "" {
			unowned = &vs.all[i]
			continue
		}
		owned = append(owned, v)
		if given(v) {
			selected = append(selected, v)
		}
	}
	if len(selected) > 1 {
		selected = slices.DeleteFunc(selected, func(v variant) bool { return v.owner == actingField })
	}
	namesOf := func(list []variant) []string {
		out := make([]string, 0, len(list))
		for _, v := range list {
			out = append(out, name(v))
		}
		return out
	}
	switch {
	case len(selected) == 1:
		return selected[0], nil
	case len(selected) > 1:
		return variant{}, fmt.Errorf("%s cannot be combined: each selects a different owner", strings.Join(namesOf(selected), " and "))
	case unowned != nil:
		return *unowned, nil
	}
	return variant{}, fmt.Errorf("no owner given: pass %s", joinOr(namesOf(owned)))
}
