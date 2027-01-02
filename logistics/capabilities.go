package logistics

import (
	"context"
	"fmt"
	"maps"

	"github.com/rusher2004/new-eden-agent-toolkit/character"
	"github.com/rusher2004/new-eden-agent-toolkit/nav"
	"github.com/rusher2004/new-eden-agent-toolkit/operation"
	"github.com/rusher2004/new-eden-agent-toolkit/sde"
	"github.com/rusher2004/new-eden-agent-toolkit/ship"
	"github.com/rusher2004/new-eden-agent-toolkit/skill"
)

// call is what one planning read has read about types, remembered for that run
// only.
type call struct {
	*Service
	basics map[int64]sde.TypeBasic
}

func (s *Service) newCall() *call { return &call{Service: s, basics: map[int64]sde.TypeBasic{}} }

// typeBasics loads and remembers basic type data.
func (c *call) typeBasics(ctx context.Context, ids []int64) (map[int64]sde.TypeBasic, error) {
	var missing []int64
	for _, id := range ids {
		if _, ok := c.basics[id]; !ok {
			missing = append(missing, id)
		}
	}
	if len(missing) > 0 {
		got, err := c.sde.TypeBasics(ctx, c.userAgent, missing)
		if err != nil {
			return nil, err
		}
		maps.Copy(c.basics, got)
	}
	out := make(map[int64]sde.TypeBasic, len(ids))
	for _, id := range ids {
		if b, ok := c.basics[id]; ok {
			out[id] = b
		}
	}
	return out, nil
}

// typeName names a type, or "type N" when the SDE can't.
func (c *call) typeName(ctx context.Context, id int64) string {
	b, err := c.typeBasics(ctx, []int64{id})
	if err != nil || b[id].Name == "" {
		return fmt.Sprintf("type %d", id)
	}
	return b[id].Name
}

// hulls turns SDE types into hulls with their required skills.
func (c *call) hulls(ctx context.Context, types []sde.TypeBasic) ([]nav.Hull, error) {
	out := make([]nav.Hull, 0, len(types))
	for _, t := range types {
		attrs, err := c.sde.TypeAttributes(ctx, c.userAgent, t.TypeID)
		if err != nil {
			return nil, fmt.Errorf("attributes of %s: %w", t.Name, err)
		}
		out = append(out, nav.Hull{TypeID: t.TypeID, Name: t.Name, GroupID: t.GroupID, Requires: ship.RequiredSkills(attrs)})
	}
	return out, nil
}

// moduleAbility builds an ability from a module's own skill requirements
// and the ship groups and types it can be fitted to, all from the SDE.
func (c *call) moduleAbility(ctx context.Context, kind, variant string, moduleID int64) (nav.Ability, error) {
	attrs, err := c.sde.TypeAttributes(ctx, c.userAgent, moduleID)
	if err != nil {
		return nav.Ability{}, fmt.Errorf("attributes of module %d: %w", moduleID, err)
	}
	groups, types := ship.FitList(attrs)
	inGroups, err := c.sde.PublishedTypesInGroups(ctx, c.userAgent, groups)
	if err != nil {
		return nav.Ability{}, fmt.Errorf("hulls that module %d fits by group: %w", moduleID, err)
	}
	extra, err := c.typeBasics(ctx, types)
	if err != nil {
		return nav.Ability{}, fmt.Errorf("hulls that module %d fits by type: %w", moduleID, err)
	}
	seen := make(map[int64]bool, len(inGroups))
	for _, b := range inGroups {
		seen[b.TypeID] = true
	}
	for _, id := range types {
		if b, ok := extra[id]; ok && b.Published && !seen[id] {
			seen[id] = true
			inGroups = append(inGroups, b)
		}
	}
	hulls, err := c.hulls(ctx, inGroups)
	if err != nil {
		return nav.Ability{}, fmt.Errorf("hulls for module %d: %w", moduleID, err)
	}
	return nav.Ability{Kind: kind, Variant: variant, Module: c.typeName(ctx, moduleID), Requires: ship.RequiredSkills(attrs), Hulls: hulls}, nil
}

// abilityCatalog lists every cyno, bridge and conduit ability, built from
// the SDE.
func (c *call) abilityCatalog(ctx context.Context) ([]nav.Ability, error) {
	specs := []struct {
		kind, variant string
		module        int64
	}{
		{"cyno", "standard", nav.StandardCynoGenerator},
		{"cyno", "industrial", nav.IndustrialCynoGenerator},
		{"cyno", "covert", nav.CovertCynoGenerator},
		{"bridge", "covert", nav.CovertPortalGenerator},
		{"bridge", "industrial", nav.IndustrialPortalGen},
		{"bridge", "titan", nav.TitanPortalGenerator},
		{"conduit", "covert", nav.CovertPortalGenerator},
		{"conduit", "industrial", nav.IndustrialPortalGen},
	}
	var out []nav.Ability
	for _, s := range specs {
		a, err := c.moduleAbility(ctx, s.kind, s.variant, s.module)
		if err != nil {
			return nil, fmt.Errorf("%s %s ability: %w", s.variant, s.kind, err)
		}
		out = append(out, a)
	}
	carriers, err := c.sde.PublishedTypesWithEffect(ctx, c.userAgent, nav.CapitalConduitEffect)
	if err != nil {
		return nil, fmt.Errorf("carrier conduit hulls: %w", err)
	}
	hulls, err := c.hulls(ctx, carriers)
	if err != nil {
		return nil, fmt.Errorf("carrier conduit hulls: %w", err)
	}
	out = append(out, nav.Ability{Kind: "conduit", Variant: "carrier", Module: "built into the hull", Requires: []nav.SkillReq{{SkillID: nav.SkillCapitalJumpPortalGeneration, Level: 1}}, Hulls: hulls})
	return out, nil
}

// --- list_character_capabilities ---

// ListCharacterCapabilitiesInput is list_character_capabilities' input.
type ListCharacterCapabilitiesInput struct {
	CharacterIDs   []int32 `json:"characterIds,omitempty" jsonschema:"omit for every logged-in character"`
	IncludeMissing bool    `json:"includeMissing,omitempty" jsonschema:"also list abilities a character doesn't have yet, with the module skills they still need"`
}

// AbilityView is one cyno, bridge or conduit ability for a character.
type AbilityView struct {
	Kind          string   `json:"kind" jsonschema:"cyno, bridge or conduit"`
	Variant       string   `json:"variant" jsonschema:"standard, industrial, covert, titan or carrier"`
	Module        string   `json:"module"`
	Can           bool     `json:"can"`
	Hulls         []string `json:"hulls,omitempty" jsonschema:"hulls they can fly that this works on"`
	MissingSkills []string `json:"missingSkills,omitempty" jsonschema:"module skills still needed"`
}

// HullClass is the hulls of one ship group a character can fly.
type HullClass struct {
	Class string   `json:"class"`
	Hulls []string `json:"hulls"`
}

// CharacterCapabilities is what one character can do.
type CharacterCapabilities struct {
	CharacterID   int32         `json:"characterId"`
	CharacterName string        `json:"characterName"`
	Account       string        `json:"account,omitempty"`
	Abilities     []AbilityView `json:"abilities"`
	Hulls         []HullClass   `json:"hulls" jsonschema:"hauling, jump-capable and capital hulls they can fly, by class"`
}

// ListCharacterCapabilitiesOutput is list_character_capabilities' result.
type ListCharacterCapabilitiesOutput struct {
	Characters []CharacterCapabilities `json:"characters"`
	Warnings   []string                `json:"warnings,omitempty"`
}

// flyableClasses lists the hulls a character with these skills can fly, by
// class in ship.HullClassGroups' order. types and hulls are the same hulls, as
// the SDE lists them and with the skills they require.
func flyableClasses(skills map[int64]int, types []sde.TypeBasic, hulls []nav.Hull) []HullClass {
	groupName := map[int64]string{}
	for _, t := range types {
		groupName[t.GroupID] = t.GroupName
	}
	byGroup := map[int64][]string{}
	for _, h := range nav.FlyableHulls(skills, hulls) {
		byGroup[h.GroupID] = append(byGroup[h.GroupID], h.Name)
	}
	out := []HullClass{}
	for _, g := range ship.HullClassGroups {
		if len(byGroup[g]) > 0 {
			out = append(out, HullClass{Class: groupName[g], Hulls: byGroup[g]})
		}
	}
	return out
}

// ListCapabilities returns what each character's skills let them do in moving
// ships and cargo. A character whose skills can't be read is a warning.
func (s *Service) ListCapabilities(ctx context.Context, in ListCharacterCapabilitiesInput) (ListCharacterCapabilitiesOutput, error) {
	cfg, err := s.characters.Load()
	if err != nil {
		return ListCharacterCapabilitiesOutput{}, err
	}
	chars, err := character.Targets(cfg, in.CharacterIDs)
	if err != nil {
		return ListCharacterCapabilitiesOutput{}, err
	}
	call := s.newCall()
	catalog, err := call.abilityCatalog(ctx)
	if err != nil {
		return ListCharacterCapabilitiesOutput{}, fmt.Errorf("ability catalog: %w", err)
	}
	classTypes, err := s.sde.PublishedTypesInGroups(ctx, s.userAgent, ship.HullClassGroups)
	if err != nil {
		return ListCharacterCapabilitiesOutput{}, fmt.Errorf("hull classes: %w", err)
	}
	classHulls, err := call.hulls(ctx, classTypes)
	if err != nil {
		return ListCharacterCapabilitiesOutput{}, fmt.Errorf("hull class requirements: %w", err)
	}

	out := ListCharacterCapabilitiesOutput{Characters: []CharacterCapabilities{}}
	for _, c := range chars {
		skills, err := skill.ActiveLevels(ctx, s.characters, s.open, c.ID)
		if err != nil {
			out.Warnings = append(out.Warnings, fmt.Sprintf("couldn't read %s's skills: %s", c.Name, operation.ErrorText(err, operation.NamesFrom(ctx))))
			continue
		}
		cc := CharacterCapabilities{CharacterID: c.ID, CharacterName: c.Name, Account: c.Account, Abilities: []AbilityView{}, Hulls: flyableClasses(skills, classTypes, classHulls)}
		for _, r := range nav.Abilities(skills, catalog) {
			if !r.Can && !in.IncludeMissing {
				continue
			}
			v := AbilityView{Kind: r.Kind, Variant: r.Variant, Module: r.Module, Can: r.Can, Hulls: r.Hulls}
			for _, m := range r.Missing {
				v.MissingSkills = append(v.MissingSkills, ship.SkillLabel(call.typeName(ctx, m.SkillID), m))
			}
			cc.Abilities = append(cc.Abilities, v)
		}
		out.Characters = append(out.Characters, cc)
	}
	// A cancelled read isn't one the game refused: fail rather than return the rest
	// as if it were everything.
	if err := ctx.Err(); err != nil {
		return ListCharacterCapabilitiesOutput{}, fmt.Errorf("list character capabilities: %w", err)
	}
	return out, nil
}
