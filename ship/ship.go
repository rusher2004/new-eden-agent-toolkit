// Package ship works out what a ship can carry and do: its fitted holds, warp
// speed and jump range for a pilot, and what lighting cynos with it takes. A
// ship is either one the user owns, read from its owner's assets, or a hull
// and modules given by name. The hold estimate and the fit helpers are also
// what the haul and route planners build on. Its operations are exposed by
// the MCP server and the CLI through operation.Operation.
package ship

import (
	"context"
	"fmt"
	"maps"
	"math"
	"strings"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"

	"github.com/rusher2004/new-eden-agent-toolkit/asset"
	"github.com/rusher2004/new-eden-agent-toolkit/cargo"
	"github.com/rusher2004/new-eden-agent-toolkit/character"
	"github.com/rusher2004/new-eden-agent-toolkit/config"
	"github.com/rusher2004/new-eden-agent-toolkit/dogma"
	"github.com/rusher2004/new-eden-agent-toolkit/nav"
	"github.com/rusher2004/new-eden-agent-toolkit/operation"
	"github.com/rusher2004/new-eden-agent-toolkit/sde"
	"github.com/rusher2004/new-eden-agent-toolkit/skill"
	"github.com/rusher2004/new-eden-agent-toolkit/universe"
)

// clientESI is the ESI calls Service makes as a logged-in character: its
// assets and their names, and its skills.
type clientESI interface {
	Assets(ctx context.Context, page int32) ([]esiapi.CharactersCharacterIdAssetsGetInner, int32, error)
	AssetNames(ctx context.Context, itemIDs []int64) ([]esiapi.CharactersCharacterIdAssetsNamesPostInner, error)
	CharacterSkills(ctx context.Context) (*esiapi.CharactersSkills, error)
}

// loader is the config call the logged-in check and the character names
// come from. *config.Store satisfies it.
type loader interface {
	Load() (config.Config, error)
}

// shipSDE is the SDE calls Service makes.
type shipSDE interface {
	fitSDE
	jumpDriveSDE
	TypesByName(ctx context.Context, userAgent string, names []string) (map[string]int64, error)
}

// Service holds the ship operations. It keeps no state between calls: what a
// call reads (type names, skills) is remembered for that call only.
type Service struct {
	open       func(ctx context.Context, characterID int32) (clientESI, error)
	characters loader
	sde        shipSDE
	userAgent  string
}

// New returns a Service. open builds a character's ESI client, characters is
// the logged-in character registry and sdeStore the static data. It is
// generic so callers outside the package can pass concrete values without
// naming the unexported interfaces.
func New[C clientESI, L loader, S shipSDE](
	open func(ctx context.Context, characterID int32) (C, error),
	characters L, sdeStore S, userAgent string,
) *Service {
	return &Service{
		open: func(ctx context.Context, characterID int32) (clientESI, error) {
			c, err := open(ctx, characterID)
			if err != nil {
				// Untyped nil: a typed nil C inside clientESI would compare non-nil.
				return nil, err
			}
			return c, nil
		},
		characters: characters,
		sde:        sdeStore,
		userAgent:  userAgent,
	}
}

// Operations wraps each method as an operation.Operation.
func (s *Service) Operations() []operation.Operation {
	return []operation.Operation{
		operation.New("estimate_ship_hold",
			"Work out a ship's fitted holds the way the game does, from its hull, fitted modules and rigs, and the pilot's skills: every hold before and after, what's already in the cargo hold and what's free, and its fitted warp speed, top speed, align time and jump range and fuel. Give an owned ship by shipItemId (its real fit and cargo are read from assets) or a hull and modules by name. Use it instead of asking the user for their cargo hold.",
			operation.Read, s.EstimateHold),
		operation.New("estimate_cyno",
			"Work out what lighting cynos with a ship takes, the way the game does: fuel per light and cycle length with the lighter's Cynosural Field Theory and the hull's bonuses, the fuel's volume, the fitted cargo hold, how many lights one load of fuel covers (fuel already aboard doesn't count against the hold), for an owned ship the fuel already aboard and the lights it covers, and for a number of lights the fuel needed and every load of fuel the lights take, in order: before which light and how many units to add, the fuel aboard burned first. Also says whether the generator fits the hull and which skills the lighter still needs.",
			operation.Read, s.EstimateCyno),
	}
}

// call is what one operation run reads, remembered for that run only.
type call struct {
	*Service
	basics map[int64]sde.TypeBasic
	skills map[int32]map[int64]int
}

func (s *Service) newCall() *call {
	return &call{Service: s, basics: map[int64]sde.TypeBasic{}, skills: map[int32]map[int64]int{}}
}

// typeBasics loads and remembers basic type data.
func (c *call) typeBasics(ctx context.Context, ids []int64) (map[int64]sde.TypeBasic, error) {
	// A set, not slices.Contains: a caller may pass one ID per asset, tens of
	// thousands with many repeats.
	var missing []int64
	seen := make(map[int64]bool)
	for _, id := range ids {
		if _, ok := c.basics[id]; !ok && !seen[id] {
			seen[id] = true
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

// requireCharacter fails unless the character is logged in to neat.
func (c *call) requireCharacter(id int32) error {
	found, err := character.Known(c.characters, id)
	if err != nil {
		return err
	}
	if !found {
		return fmt.Errorf("character %d: %w", id, character.ErrNotFound)
	}
	return nil
}

// characterSkills returns a character's active skill levels.
func (c *call) characterSkills(ctx context.Context, characterID int32) (map[int64]int, error) {
	if s, ok := c.skills[characterID]; ok {
		return s, nil
	}
	if err := c.requireCharacter(characterID); err != nil {
		return nil, err
	}
	client, err := c.open(ctx, characterID)
	if err != nil {
		// The opener's error already names the character.
		return nil, fmt.Errorf("read skills: %w", err)
	}
	raw, _, _, err := skill.ListCharacter(ctx, client)
	if err != nil {
		return nil, fmt.Errorf("skills of %d: %w", characterID, err)
	}
	m := make(map[int64]int, len(raw))
	for _, s := range raw {
		m[s.SkillID] = int(s.ActiveSkillLevel)
	}
	c.skills[characterID] = m
	return m, nil
}

// pilotSkills reads a pilot's skills, or nil for "untrained" when none is
// given.
func (c *call) pilotSkills(ctx context.Context, pilot int32) (map[int64]int, error) {
	if pilot == 0 {
		return nil, nil
	}
	return c.characterSkills(ctx, pilot)
}

func (c *call) characterName(id int32) string {
	cfg, err := c.characters.Load()
	if err == nil {
		for _, ch := range cfg.Characters {
			if ch.ID == id {
				return ch.Name
			}
		}
	}
	return fmt.Sprintf("character %d", id)
}

func (c *call) fit(ctx context.Context, hull int64, modules []int64, skills map[int64]int) (*dogma.Fit, error) {
	return fit(ctx, c.sde, c.userAgent, hull, modules, skills, c.typeBasics)
}

// Spec names a ship either as one the user owns (its item ID and the
// character who owns it, so its real fit and cargo are read from assets) or
// as a hull type with a list of modules.
type Spec struct {
	ShipItemID int64    `json:"shipItemId,omitempty" jsonschema:"an assembled ship the user owns, by item ID (from list_haul_ships, {{op list_location_assets}}, {{op list_assets}} or get_logistics_overview); its fit and cargo are read from the owner's assets"`
	OwnerID    int32    `json:"ownerId,omitempty" jsonschema:"the logged-in character who owns shipItemId; defaults to the pilot"`
	ShipType   string   `json:"shipType,omitempty" jsonschema:"a hull by name, for a fit the user describes rather than owns"`
	Modules    []string `json:"modules,omitempty" jsonschema:"with shipType: fitted modules and rigs by name, one entry per module (repeat a name for each copy)"`
}

// Resolved is a ship's hull, fitted modules and what's in its holds.
type Resolved struct {
	Hull        int64
	HullName    string
	ShipName    string
	Modules     []int64
	ModuleNames []string
	CargoM3     float64         // what already sits in the cargo hold
	CargoUnits  map[int64]int64 // units of each type in the cargo hold
	Owned       bool            // read from assets, so the cargo is real
}

// Resolve reads a ship from assets or builds it from names. A ship given by
// shipItemId is read from its owner's assets (the pilot when no owner is
// given); it wins over shipType and modules, which are then ignored.
func (s *Service) Resolve(ctx context.Context, spec Spec, pilot int32) (Resolved, error) {
	return s.newCall().resolve(ctx, spec, pilot)
}

func (c *call) resolve(ctx context.Context, spec Spec, pilot int32) (Resolved, error) {
	var out Resolved
	if spec.ShipItemID != 0 {
		owner := spec.OwnerID
		if owner == 0 {
			owner = pilot
		}
		if owner == 0 {
			return out, operation.BadInput(fmt.Errorf("shipItemId needs ownerId or a pilot: the logged-in character who owns it"))
		}
		if err := c.requireCharacter(owner); err != nil {
			return out, err
		}
		client, err := c.open(ctx, owner)
		if err != nil {
			return out, fmt.Errorf("read the owner's assets: %w", err)
		}
		assets, truncated, err := asset.AllPages(func(page int32) ([]asset.AssetItem, int32, error) { return asset.ListAssets(ctx, client, page) })
		if err != nil {
			return out, fmt.Errorf("read the owner's assets: %w", err)
		}
		var found bool
		var ids []int64
		for _, a := range assets {
			ids = append(ids, a.TypeID)
			if a.ItemID == spec.ShipItemID {
				found, out.Hull = true, a.TypeID
			}
		}
		if !found && truncated {
			return out, fmt.Errorf("character %d has more than %d pages of assets and item %d isn't in the first %d; give the ship as shipType and modules instead", owner, asset.MaxPages, spec.ShipItemID, asset.MaxPages)
		}
		if !found {
			return out, fmt.Errorf("character %d has no asset with item ID %d", owner, spec.ShipItemID)
		}
		basics, err := c.typeBasics(ctx, ids)
		if err != nil {
			return out, err
		}
		if basics[out.Hull].CategoryID != ShipCategoryID {
			return out, fmt.Errorf("item %d is a %s, not a ship", spec.ShipItemID, basics[out.Hull].Name)
		}
		// The ship's own name is additive: a ship nobody named, or a names
		// read ESI refuses, leaves it empty rather than failing the estimate.
		if names, err := asset.ReadNames(ctx, client, []int64{spec.ShipItemID}); err == nil && len(names) == 1 {
			out.ShipName = names[0].Name
		}
		for _, a := range assets {
			if a.LocationID != spec.ShipItemID {
				continue
			}
			switch {
			case IsFittedFlag(a.LocationFlag) && basics[a.TypeID].CategoryID != ChargeCategoryID:
				// A charge loaded in a module shares its slot flag; it isn't
				// a fitted module.
				out.Modules = append(out.Modules, a.TypeID)
				out.ModuleNames = append(out.ModuleNames, basics[a.TypeID].Name)
			case a.LocationFlag == "Cargo":
				b := basics[a.TypeID]
				out.CargoM3 += asset.CargoItem(a, universe.TypeVolume{PackagedVolume: b.Volume, AssembledVolume: b.AssembledVolume}, "").StackVolume()
				if out.CargoUnits == nil {
					out.CargoUnits = map[int64]int64{}
				}
				out.CargoUnits[a.TypeID] += a.Quantity
			}
		}
		out.HullName, out.Owned = basics[out.Hull].Name, true
		return out, nil
	}
	if spec.ShipType == "" {
		return out, operation.BadInput(fmt.Errorf("give shipItemId, or shipType with its modules"))
	}
	names := append([]string{spec.ShipType}, spec.Modules...)
	ids, err := c.sde.TypesByName(ctx, c.userAgent, names)
	if err != nil {
		return out, err
	}
	for _, n := range names {
		if ids[n] == 0 {
			return out, operation.BadInput(fmt.Errorf("unknown type %q", n))
		}
	}
	out.Hull, out.HullName = ids[spec.ShipType], spec.ShipType
	for _, m := range spec.Modules {
		out.Modules = append(out.Modules, ids[m])
		out.ModuleNames = append(out.ModuleNames, m)
	}
	return out, nil
}

// --- estimate_ship_hold ---

// EstimateShipHoldInput is estimate_ship_hold's input.
type EstimateShipHoldInput struct {
	Spec
	PilotID int32 `json:"pilotId,omitempty" jsonschema:"the character who'll fly it, whose skills apply; defaults to the owner, and omitting both gives untrained values"`
}

// HoldView is one hold, before and after skills, modules and rigs.
type HoldView struct {
	Hold     string  `json:"hold"`
	BaseM3   float64 `json:"baseM3"`
	FittedM3 float64 `json:"fittedM3"`
}

// EstimateShipHoldOutput is a ship's fitted holds and movement.
type EstimateShipHoldOutput struct {
	Ship          string     `json:"ship"`
	ShipName      string     `json:"shipName,omitempty"`
	Pilot         string     `json:"pilot,omitempty"`
	Modules       []string   `json:"modules"`
	Holds         []HoldView `json:"holds"`
	CargoUsedM3   float64    `json:"cargoUsedM3" jsonschema:"what's already in the cargo hold (owned ships only)"`
	CargoFreeM3   float64    `json:"cargoFreeM3"`
	WarpSpeedAU   float64    `json:"warpSpeedAuPerSecond"`
	MaxVelocity   float64    `json:"maxVelocityMPerSecond"`
	AlignSeconds  float64    `json:"alignSeconds"`
	JumpRangeLY   float64    `json:"jumpRangeLy,omitempty"`
	JumpFuelPerLY float64    `json:"jumpFuelPerLy,omitempty"`
}

// Hold works out a resolved ship's holds and movement for a pilot, and
// returns the dogma fit they came from.
func (s *Service) Hold(ctx context.Context, ship Resolved, pilot int32) (EstimateShipHoldOutput, *dogma.Fit, error) {
	return s.newCall().hold(ctx, ship, pilot)
}

func (c *call) hold(ctx context.Context, ship Resolved, pilot int32) (EstimateShipHoldOutput, *dogma.Fit, error) {
	skills, err := c.pilotSkills(ctx, pilot)
	if err != nil {
		return EstimateShipHoldOutput{}, nil, err
	}
	f, err := c.fit(ctx, ship.Hull, ship.Modules, skills)
	if err != nil {
		return EstimateShipHoldOutput{}, nil, err
	}
	out := EstimateShipHoldOutput{Ship: ship.HullName, ShipName: ship.ShipName, Modules: ship.ModuleNames, CargoUsedM3: ship.CargoM3, Holds: []HoldView{}}
	if out.Modules == nil {
		out.Modules = []string{}
	}
	if pilot != 0 {
		out.Pilot = c.characterName(pilot)
	}
	base := f.Ship.Attrs
	for _, h := range append([]struct {
		AttributeID int64
		Hold        string
	}{{sde.AttrCapacity, "cargo"}}, cargo.HoldAttributes...) {
		if base[h.AttributeID] <= 0 {
			continue
		}
		out.Holds = append(out.Holds, HoldView{Hold: h.Hold, BaseM3: base[h.AttributeID], FittedM3: f.ShipAttr(h.AttributeID)})
	}
	out.CargoFreeM3 = math.Max(f.ShipAttr(sde.AttrCapacity)-ship.CargoM3, 0)
	out.WarpSpeedAU = f.ShipAttr(nav.AttrBaseWarpSpeed) * f.ShipAttr(nav.AttrWarpSpeedMultiplier)
	out.MaxVelocity = f.ShipAttr(nav.AttrMaxVelocity)
	out.AlignSeconds = nav.AlignSeconds(f.ShipAttr(sde.AttrMass), f.ShipAttr(nav.AttrInertiaModifier))
	if base[nav.AttrCanJump] != 0 && base[nav.AttrJumpDriveRange] > 0 {
		// The same jump math plan_jump_route uses, which matches dotlan to
		// the unit, so a hold estimate and a route agree.
		drive, err := jumpDrive(ctx, c.sde, c.userAgent, ship.Hull, c.typeName)
		if err != nil {
			return EstimateShipHoldOutput{}, nil, err
		}
		js := nav.JumpSkills{JumpDriveCalibration: skills[SkillJumpDriveCalibration], JumpFuelConservation: skills[SkillJumpFuelConservation], JumpFreighters: skills[SkillJumpFreighters]}
		out.JumpRangeLY, out.JumpFuelPerLY = nav.JumpRange(drive, js), nav.FuelPerLY(drive, js)
	}
	return out, f, nil
}

// EstimateHold works out a ship's fitted holds and movement: an owned ship
// read from its owner's assets, or a hull and modules by name.
func (s *Service) EstimateHold(ctx context.Context, in EstimateShipHoldInput) (EstimateShipHoldOutput, error) {
	c := s.newCall()
	pilot := in.PilotID
	if pilot == 0 {
		pilot = in.OwnerID
	}
	ship, err := c.resolve(ctx, in.Spec, pilot)
	if err != nil {
		return EstimateShipHoldOutput{}, fmt.Errorf("estimate ship hold: %w", err)
	}
	out, _, err := c.hold(ctx, ship, pilot)
	if err != nil {
		return EstimateShipHoldOutput{}, err
	}
	return out, nil
}

// --- estimate_cyno ---

// EstimateCynoInput is estimate_cyno's input. Lights is an int64, not an int,
// so the CLI makes it a flag.
type EstimateCynoInput struct {
	Spec
	LighterID int32  `json:"lighterId" jsonschema:"the character who'll light it, whose skills apply"`
	Cyno      string `json:"cyno" jsonschema:"standard, industrial or covert"`
	Lights    int64  `json:"lights,omitempty" jsonschema:"how many cynos the plan needs this ship to light, such as one per jump leg"`
}

// EstimateCynoOutput is what lighting cynos with a ship takes.
type EstimateCynoOutput struct {
	Ship             string             `json:"ship"`
	Generator        string             `json:"generator"`
	Fuel             string             `json:"fuel"`
	FuelPerLight     float64            `json:"fuelPerLight" jsonschema:"units of fuel one cyno uses, with the lighter's skills and the hull's bonuses"`
	FuelM3PerLight   float64            `json:"fuelM3PerLight"`
	CycleSeconds     float64            `json:"cycleSeconds" jsonschema:"how long the cyno stays up"`
	CargoM3          float64            `json:"cargoM3" jsonschema:"free space in the fitted cargo hold, after what's already in it, fuel included (owned ships only)"`
	FuelSpaceM3      float64            `json:"fuelSpaceM3" jsonschema:"cargo space fuel can fill: the fitted hold less everything in it except the fuel itself"`
	LightsPerHold    int                `json:"lightsPerHold" jsonschema:"cynos one full load of fuel covers, with the hold's other cargo left where it is"`
	FuelAboard       int64              `json:"fuelAboard,omitempty" jsonschema:"units of this fuel already in the cargo hold (owned ships only)"`
	LightsAboard     int                `json:"lightsAboard,omitempty" jsonschema:"cynos the fuel already aboard covers (owned ships only)"`
	Lights           int                `json:"lights,omitempty"`
	FuelForLights    float64            `json:"fuelForLights,omitempty"`
	Fills            int                `json:"fills,omitempty" jsonschema:"how many loads of fuel lighting every cyno takes (the length of loads), the first one included: an owned ship counts from the fuel already aboard, so an empty hold's first load is one of them; a ship given by name is assumed to carry none"`
	Loads            []nav.CynoFuelLoad `json:"loads,omitempty" jsonschema:"each time the lighter adds fuel, in order: before which light, how many units to add to what's aboard then, and the lights it covers; the fuel already aboard is burned first (owned ships only; a ship given by name starts empty). Plan fuel trades and purchases from these, never by subtracting yourself"`
	FuelDoesntFit    bool               `json:"fuelDoesntFit,omitempty" jsonschema:"one light's fuel doesn't fit the space left in the cargo hold"`
	MissingSkills    []string           `json:"missingSkills,omitempty" jsonschema:"skills the lighter still needs for the generator"`
	GeneratorNotFits bool               `json:"generatorDoesntFit,omitempty" jsonschema:"the generator can't be fitted to this hull"`
}

// EstimateCyno works out what lighting cynos with a ship takes.
func (s *Service) EstimateCyno(ctx context.Context, in EstimateCynoInput) (EstimateCynoOutput, error) {
	gen, ok := CynoGenerators[strings.ToLower(strings.TrimSpace(in.Cyno))]
	if !ok {
		return EstimateCynoOutput{}, operation.BadInput(fmt.Errorf("estimate cyno: cyno must be standard, industrial or covert, not %q", in.Cyno))
	}
	if in.LighterID == 0 {
		return EstimateCynoOutput{}, operation.BadInput(fmt.Errorf("estimate cyno: lighterId is required"))
	}
	c := s.newCall()
	ship, err := c.resolve(ctx, in.Spec, in.LighterID)
	if err != nil {
		return EstimateCynoOutput{}, fmt.Errorf("estimate cyno: %w", err)
	}
	// Evaluate with the generator fitted, whether or not the ship has one.
	modules := ship.Modules
	has := false
	for _, m := range modules {
		has = has || m == gen
	}
	if !has {
		modules = append(append([]int64{}, modules...), gen)
	}
	skills, err := c.characterSkills(ctx, in.LighterID)
	if err != nil {
		return EstimateCynoOutput{}, err
	}
	f, err := c.fit(ctx, ship.Hull, modules, skills)
	if err != nil {
		return EstimateCynoOutput{}, err
	}
	gi := 0
	for i, m := range modules {
		if m == gen {
			gi = i
		}
	}
	genAttrs := f.Modules[gi].Attrs
	fuel := int64(genAttrs[attrCynoFuelType])
	basics, err := c.typeBasics(ctx, []int64{fuel, gen, ship.Hull})
	if err != nil {
		return EstimateCynoOutput{}, err
	}
	out := EstimateCynoOutput{Ship: ship.HullName, Generator: basics[gen].Name, Fuel: basics[fuel].Name,
		FuelPerLight: f.ModuleAttr(gi, attrCynoFuelPerCycle), CycleSeconds: f.ModuleAttr(gi, attrDuration) / 1000, Lights: int(in.Lights)}
	out.FuelM3PerLight = out.FuelPerLight * basics[fuel].Volume
	capacity := f.ShipAttr(sde.AttrCapacity)
	out.CargoM3 = math.Max(capacity-ship.CargoM3, 0)
	// The fuel already aboard is the cyno's own, not cargo in its way:
	// only the hold's other contents take space from it.
	out.FuelAboard = ship.CargoUnits[fuel]
	out.FuelSpaceM3 = math.Max(capacity-math.Max(ship.CargoM3-float64(out.FuelAboard)*basics[fuel].Volume, 0), 0)
	if out.FuelM3PerLight > 0 {
		out.LightsPerHold = int(math.Floor(out.FuelSpaceM3/out.FuelM3PerLight + 1e-9))
	}
	if out.FuelPerLight > 0 {
		out.LightsAboard = int(math.Floor(float64(out.FuelAboard)/out.FuelPerLight + 1e-9))
	}
	out.FuelDoesntFit = out.FuelM3PerLight > 0 && out.LightsPerHold == 0
	if in.Lights > 0 {
		out.FuelForLights = out.FuelPerLight * float64(in.Lights)
		// A ship given by name has no known contents, so it starts empty.
		var aboard int64
		if ship.Owned {
			aboard = out.FuelAboard
		}
		out.Loads = nav.CynoFuelLoads(out.FuelPerLight, aboard, out.LightsPerHold, int(in.Lights))
		out.Fills = len(out.Loads)
	}
	for _, r := range nav.Missing(skills, RequiredSkills(genAttrs)) {
		out.MissingSkills = append(out.MissingSkills, SkillLabel(c.typeName(ctx, r.SkillID), r))
	}
	rule, err := ReadFitRule(ctx, c.sde, c.userAgent, gen)
	if err != nil {
		return EstimateCynoOutput{}, err
	}
	out.GeneratorNotFits = !rule.Allows(ship.Hull, basics[ship.Hull].GroupID)
	return out, nil
}
