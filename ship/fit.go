package ship

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/rusher2004/new-eden-agent-toolkit/dogma"
	"github.com/rusher2004/new-eden-agent-toolkit/nav"
	"github.com/rusher2004/new-eden-agent-toolkit/sde"
)

// Inventory categories the ship tools tell apart.
const (
	// ShipCategoryID is the SDE category of ships.
	ShipCategoryID = 6
	// ChargeCategoryID is the category of charges; one loaded in a module
	// shares the module's slot flag without being a fitted module.
	ChargeCategoryID    = 8
	subsystemCategoryID = 32
)

// CargoFuelBayAttr is a hull's fuel bay capacity (specialFuelBayCapacity).
const CargoFuelBayAttr int64 = 1549

// Jump skill type IDs (verified against the SDE 2026-11-18).
const (
	SkillJumpDriveCalibration int64 = 21611
	SkillJumpFuelConservation int64 = 21610
	SkillJumpFreighters       int64 = 29029
)

// CynoGenerators are the cyno generator type IDs by kind.
var CynoGenerators = map[string]int64{"standard": nav.StandardCynoGenerator, "industrial": nav.IndustrialCynoGenerator, "covert": nav.CovertCynoGenerator}

// A cyno generator's fuel type and fuel per cycle attributes, and its cycle
// in milliseconds.
const (
	attrDuration         int64 = 73
	attrCynoFuelType     int64 = 713
	attrCynoFuelPerCycle int64 = 714
)

// HullClassGroups are the ship groups list_character_capabilities and
// get_logistics_overview report flyable hulls for, and compare_haul_hulls
// compares by default: the ones that matter when moving cargo, capitals and
// fleets. This picks what to show, not a game rule.
var HullClassGroups = []int64{
	28,   // Hauler
	902,  // Jump Freighter
	513,  // Freighter
	380,  // Deep Space Transport
	1202, // Blockade Runner
	941,  // Industrial Command Ship
	4902, // Expedition Command Ship
	883,  // Capital Industrial Ship
	898,  // Black Ops
	547,  // Carrier
	5120, // Command Carrier
	485,  // Dreadnought
	4594, // Lancer Dreadnought
	1538, // Force Auxiliary
	659,  // Supercarrier
	30,   // Titan
}

// IsFittedFlag reports whether an asset's location flag puts it in one of
// a ship's fitting slots rather than a hold.
func IsFittedFlag(flag string) bool {
	for _, p := range []string{"HiSlot", "MedSlot", "LoSlot", "RigSlot", "SubSystemSlot"} {
		if strings.HasPrefix(flag, p) {
			return true
		}
	}
	return false
}

// RequiredSkills reads a type's required skills from its dogma attributes.
func RequiredSkills(attrs map[int64]float64) []nav.SkillReq {
	var out []nav.SkillReq
	for _, pair := range sde.AttrRequiredSkills {
		if id := int64(attrs[pair[0]]); id != 0 {
			out = append(out, nav.SkillReq{SkillID: id, Level: int(attrs[pair[1]])})
		}
	}
	return out
}

// SkillLabel names a skill requirement from its skill's name, such as
// "Cynosural Field Theory V".
func SkillLabel(skillName string, r nav.SkillReq) string {
	return fmt.Sprintf("%s %s", skillName, romanLevel(r.Level))
}

func romanLevel(l int) string {
	if l >= 1 && l <= 5 {
		return []string{"I", "II", "III", "IV", "V"}[l-1]
	}
	return fmt.Sprint(l)
}

// FitList reads a module's fitting restrictions: the ship groups and types
// it can be fitted to.
func FitList(attrs map[int64]float64) (groups, types []int64) {
	for _, a := range sde.AttrCanFitShipGroups {
		if g := int64(attrs[a]); g != 0 {
			groups = append(groups, g)
		}
	}
	for _, a := range sde.AttrCanFitShipTypes {
		if t := int64(attrs[a]); t != 0 {
			types = append(types, t)
		}
	}
	return groups, types
}

// FitRule is a module's fitting restrictions: the ship groups and types it
// can be fitted to.
type FitRule struct{ groups, types []int64 }

// NewFitRule returns the rule for a module's dogma attributes.
func NewFitRule(attrs map[int64]float64) FitRule {
	g, t := FitList(attrs)
	return FitRule{g, t}
}

// Allows reports whether the rule lets a hull, by type and group, carry the
// module.
func (f FitRule) Allows(typeID, groupID int64) bool {
	return slices.Contains(f.groups, groupID) || slices.Contains(f.types, typeID)
}

// attributesSDE is the SDE call a module's or hull's attributes are read with.
type attributesSDE interface {
	TypeAttributes(ctx context.Context, userAgent string, typeID int64) (map[int64]float64, error)
}

// ReadFitRule reads a module's fitting restrictions from the SDE.
func ReadFitRule[S attributesSDE](ctx context.Context, store S, userAgent string, moduleID int64) (FitRule, error) {
	attrs, err := store.TypeAttributes(ctx, userAgent, moduleID)
	if err != nil {
		return FitRule{}, fmt.Errorf("attributes of module %d: %w", moduleID, err)
	}
	return NewFitRule(attrs), nil
}

// jumpDriveSDE is the SDE calls JumpDrive makes.
type jumpDriveSDE interface {
	attributesSDE
	typeBasicsSDE
}

// typeBasicsSDE is the SDE call type names and categories are read with.
type typeBasicsSDE interface {
	TypeBasics(ctx context.Context, userAgent string, ids []int64) (map[int64]sde.TypeBasic, error)
}

// JumpDrive reads a hull's jump drive from SDE dogma.
func JumpDrive[S jumpDriveSDE](ctx context.Context, store S, userAgent string, shipTypeID int64) (nav.JumpDrive, error) {
	return jumpDrive(ctx, store, userAgent, shipTypeID, func(ctx context.Context, id int64) string { return typeName(ctx, store, userAgent, id) })
}

// jumpDrive is JumpDrive with the hull's name looked up by name, so a caller
// with its own memo of type names spares the read.
func jumpDrive(ctx context.Context, store attributesSDE, userAgent string, shipTypeID int64, name func(ctx context.Context, id int64) string) (nav.JumpDrive, error) {
	attrs, err := store.TypeAttributes(ctx, userAgent, shipTypeID)
	if err != nil {
		return nav.JumpDrive{}, err
	}
	return nav.JumpDrive{
		ShipTypeID: shipTypeID, ShipName: name(ctx, shipTypeID),
		BaseRangeLY: attrs[sde.AttrJumpDriveRange], FuelPerLY: attrs[sde.AttrJumpDriveConsumption],
		FuelTypeID: int64(attrs[sde.AttrJumpDriveConsumptionType]), SkillBonusPerLevel: attrs[sde.AttrJumpFreighterFuelBonus],
		FatigueMultiplier: attrs[sde.AttrJumpFatigueMultiplier],
	}, nil
}

// typeName names a type, or "type N" when the SDE can't (a name is additive,
// so a failed lookup never fails the call).
func typeName(ctx context.Context, store typeBasicsSDE, userAgent string, id int64) string {
	b, err := store.TypeBasics(ctx, userAgent, []int64{id})
	if err != nil || b[id].Name == "" {
		return fmt.Sprintf("type %d", id)
	}
	return b[id].Name
}

// fitSDE is the SDE calls Fit makes.
type fitSDE interface {
	typeBasicsSDE
	DogmaTypes(ctx context.Context, userAgent string, ids []int64) (map[int64]sde.DogmaType, error)
	AttributeInfos(ctx context.Context, userAgent string) (map[int64]sde.AttributeInfo, error)
}

// Fit builds a dogma fit for a hull, its modules and a pilot's skills
// (skill ID to level; nil for an untrained pilot), from the SDE.
func Fit[S fitSDE](ctx context.Context, store S, userAgent string, hull int64, modules []int64, skills map[int64]int) (*dogma.Fit, error) {
	return fit(ctx, store, userAgent, hull, modules, skills, func(ctx context.Context, ids []int64) (map[int64]sde.TypeBasic, error) {
		return store.TypeBasics(ctx, userAgent, ids)
	})
}

// fit is Fit with the modules' type basics read through basics, so a caller
// with its own memo of them spares the read.
func fit(ctx context.Context, store fitSDE, userAgent string, hull int64, modules []int64, skills map[int64]int, basics func(ctx context.Context, ids []int64) (map[int64]sde.TypeBasic, error)) (*dogma.Fit, error) {
	ids := append([]int64{hull}, modules...)
	for id, lvl := range skills {
		if lvl > 0 {
			ids = append(ids, id)
		}
	}
	types, err := store.DogmaTypes(ctx, userAgent, ids)
	if err != nil {
		return nil, err
	}
	h, ok := types[hull]
	if !ok {
		return nil, fmt.Errorf("unknown hull type %d", hull)
	}
	info, err := store.AttributeInfos(ctx, userAgent)
	if err != nil {
		return nil, err
	}
	f := &dogma.Fit{Ship: dogmaItem(dogma.Ship, h), Attrs: map[int64]dogma.AttrInfo{}}
	for id, a := range info {
		f.Attrs[id] = dogma.AttrInfo{Default: a.Default, Stackable: a.Stackable}
	}
	moduleBasics, err := basics(ctx, modules)
	if err != nil {
		return nil, err
	}
	for _, m := range modules {
		t, ok := types[m]
		if !ok {
			return nil, fmt.Errorf("unknown module type %d", m)
		}
		it := dogmaItem(dogma.Module, t)
		// The game exempts subsystems from stacking penalties.
		it.Unpenalized = moduleBasics[m].CategoryID == subsystemCategoryID
		f.Modules = append(f.Modules, it)
	}
	for id, lvl := range skills {
		if t, ok := types[id]; ok && lvl > 0 {
			s := dogmaItem(dogma.Skill, t)
			f.Skills = append(f.Skills, dogma.NewSkill(s.TypeID, lvl, s.Attrs, s.Effects))
		}
	}
	return f, nil
}

func dogmaItem(kind dogma.Kind, t sde.DogmaType) dogma.Item {
	it := dogma.Item{Kind: kind, TypeID: t.TypeID, GroupID: t.GroupID, Attrs: t.Attrs}
	for _, r := range RequiredSkills(t.Attrs) {
		it.RequiredSkills = append(it.RequiredSkills, r.SkillID)
	}
	for _, e := range t.Effects {
		de := dogma.Effect{Name: e.Name, Category: e.Category}
		for _, m := range e.Modifiers {
			de.Modifiers = append(de.Modifiers, dogma.Modifier{Domain: m.Domain, Func: m.Func, ModifiedAttr: m.ModifiedAttr, ModifyingAttr: m.ModifyingAttr,
				Operation: m.Operation, SkillTypeID: m.SkillTypeID, GroupID: m.GroupID})
		}
		it.Effects = append(it.Effects, de)
	}
	return it
}
