package mcp

import (
	"context"
	"fmt"
	"math"
	"strings"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/rusher2004/new-eden-agent-toolkit/asset"
	"github.com/rusher2004/new-eden-agent-toolkit/cargo"
	"github.com/rusher2004/new-eden-agent-toolkit/dogma"
	"github.com/rusher2004/new-eden-agent-toolkit/nav"
	"github.com/rusher2004/new-eden-agent-toolkit/sde"
	"github.com/rusher2004/new-eden-agent-toolkit/universe"
)

// ShipSpec names a ship either as one the user owns (its item ID and the
// character who owns it, so its real fit and cargo are read from assets) or
// as a hull type with a list of modules.
type ShipSpec struct {
	ShipItemID int64    `json:"shipItemId,omitempty" jsonschema:"an assembled ship the user owns, by item ID (from list_haul_ships, list_location_assets, list_assets or get_logistics_overview); its fit and cargo are read from the owner's assets"`
	OwnerID    int32    `json:"ownerId,omitempty" jsonschema:"the logged-in character who owns shipItemId; defaults to the pilot"`
	ShipType   string   `json:"shipType,omitempty" jsonschema:"a hull by name, for a fit the user describes rather than owns"`
	Modules    []string `json:"modules,omitempty" jsonschema:"with shipType: fitted modules and rigs by name, one entry per module (repeat a name for each copy)"`
}

// resolvedShip is a ship's hull, fitted modules and what's in its holds.
type resolvedShip struct {
	hull        int64
	hullName    string
	shipName    string
	modules     []int64
	moduleNames []string
	cargoM3     float64         // what already sits in the cargo hold
	cargoUnits  map[int64]int64 // units of each type in the cargo hold
	owned       bool            // read from assets, so the cargo is real
}

// resolveShip reads a ship from assets or builds it from names.
func (p *planner) resolveShip(ctx context.Context, s ShipSpec, pilot int32) (resolvedShip, error) {
	var out resolvedShip
	if s.ShipItemID != 0 {
		owner := s.OwnerID
		if owner == 0 {
			owner = pilot
		}
		if owner == 0 {
			return out, fmt.Errorf("shipItemId needs ownerId or a pilot: the logged-in character who owns it")
		}
		if err := p.requireCharacter(owner); err != nil {
			return out, err
		}
		client, err := p.esi(ctx, owner)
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
			if a.ItemID == s.ShipItemID {
				found, out.hull = true, a.TypeID
			}
		}
		if !found && truncated {
			return out, fmt.Errorf("character %d has more than %d pages of assets and item %d isn't in the first %d; give the ship as shipType and modules instead", owner, asset.MaxPages, s.ShipItemID, asset.MaxPages)
		}
		if !found {
			return out, fmt.Errorf("character %d has no asset with item ID %d", owner, s.ShipItemID)
		}
		basics, err := p.typeBasics(ctx, ids)
		if err != nil {
			return out, err
		}
		if basics[out.hull].CategoryID != shipCategoryID {
			return out, fmt.Errorf("item %d is a %s, not a ship", s.ShipItemID, basics[out.hull].Name)
		}
		if names, err := asset.ReadNames(ctx, client, []int64{s.ShipItemID}); err == nil && len(names) == 1 {
			out.shipName = names[0].Name
		}
		for _, a := range assets {
			if a.LocationID != s.ShipItemID {
				continue
			}
			switch {
			case isFittedFlag(a.LocationFlag) && basics[a.TypeID].CategoryID != chargeCategoryID:
				// A charge loaded in a module shares its slot flag; it isn't
				// a fitted module.
				out.modules = append(out.modules, a.TypeID)
				out.moduleNames = append(out.moduleNames, basics[a.TypeID].Name)
			case a.LocationFlag == "Cargo":
				b := basics[a.TypeID]
				out.cargoM3 += asset.CargoItem(a, universe.TypeVolume{PackagedVolume: b.Volume, AssembledVolume: b.AssembledVolume}, "").StackVolume()
				if out.cargoUnits == nil {
					out.cargoUnits = map[int64]int64{}
				}
				out.cargoUnits[a.TypeID] += a.Quantity
			}
		}
		out.hullName, out.owned = basics[out.hull].Name, true
		return out, nil
	}
	if s.ShipType == "" {
		return out, fmt.Errorf("give shipItemId, or shipType with its modules")
	}
	names := append([]string{s.ShipType}, s.Modules...)
	ids, err := p.sde.TypesByName(ctx, p.ua(), names)
	if err != nil {
		return out, err
	}
	for _, n := range names {
		if ids[n] == 0 {
			return out, fmt.Errorf("unknown type %q", n)
		}
	}
	out.hull, out.hullName = ids[s.ShipType], s.ShipType
	for _, m := range s.Modules {
		out.modules = append(out.modules, ids[m])
		out.moduleNames = append(out.moduleNames, m)
	}
	return out, nil
}

// pilotSkills reads a pilot's skills, or nil for "untrained" when none is
// given.
func (p *planner) pilotSkills(ctx context.Context, pilot int32) (map[int64]int, error) {
	if pilot == 0 {
		return nil, nil
	}
	return p.skills(ctx, pilot)
}

// --- estimate_ship_hold ---

// EstimateShipHoldInput is estimate_ship_hold's input.
type EstimateShipHoldInput struct {
	ShipSpec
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

// shipHold works out a resolved ship's holds and movement for a pilot.
func (p *planner) shipHold(ctx context.Context, ship resolvedShip, pilot int32) (EstimateShipHoldOutput, *dogma.Fit, error) {
	skills, err := p.pilotSkills(ctx, pilot)
	if err != nil {
		return EstimateShipHoldOutput{}, nil, err
	}
	f, err := p.fit(ctx, ship.hull, ship.modules, skills)
	if err != nil {
		return EstimateShipHoldOutput{}, nil, err
	}
	out := EstimateShipHoldOutput{Ship: ship.hullName, ShipName: ship.shipName, Modules: ship.moduleNames, CargoUsedM3: ship.cargoM3, Holds: []HoldView{}}
	if out.Modules == nil {
		out.Modules = []string{}
	}
	if pilot != 0 {
		out.Pilot = p.characterName(pilot)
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
	out.CargoFreeM3 = math.Max(f.ShipAttr(sde.AttrCapacity)-ship.cargoM3, 0)
	out.WarpSpeedAU = f.ShipAttr(nav.AttrBaseWarpSpeed) * f.ShipAttr(nav.AttrWarpSpeedMultiplier)
	out.MaxVelocity = f.ShipAttr(nav.AttrMaxVelocity)
	out.AlignSeconds = nav.AlignSeconds(f.ShipAttr(sde.AttrMass), f.ShipAttr(nav.AttrInertiaModifier))
	if base[nav.AttrCanJump] != 0 && base[nav.AttrJumpDriveRange] > 0 {
		// The same jump math plan_jump_route uses, which matches dotlan to
		// the unit, so a hold estimate and a route agree.
		drive, err := p.jumpDrive(ctx, ship.hull)
		if err != nil {
			return EstimateShipHoldOutput{}, nil, err
		}
		js := nav.JumpSkills{JumpDriveCalibration: skills[skillJumpDriveCalibration], JumpFuelConservation: skills[skillJumpFuelConservation], JumpFreighters: skills[skillJumpFreighters]}
		out.JumpRangeLY, out.JumpFuelPerLY = nav.JumpRange(drive, js), nav.FuelPerLY(drive, js)
	}
	return out, f, nil
}

// AddEstimateShipHold registers estimate_ship_hold. openESI and openPublicESI build the ESI clients;
// any client with the methods the planner and this tool call will do.
func AddEstimateShipHold[C plannerClient, P plannerPublicClient](s *mcpsdk.Server, userAgent string, openESI func(ctx context.Context, characterID int32) (C, error), openPublicESI func() P, store plannerConfig, sdeStore plannerSDE) {
	mcpsdk.AddTool(s, &mcpsdk.Tool{
		Name:        "estimate_ship_hold",
		Description: "Work out a ship's fitted holds the way the game does, from its hull, fitted modules and rigs, and the pilot's skills: every hold before and after, what's already in the cargo hold and what's free, and its fitted warp speed, top speed, align time and jump range and fuel. Give an owned ship by shipItemId (its real fit and cargo are read from assets) or a hull and modules by name. Use it instead of asking the user for their cargo hold.",
	}, estimateShipHoldHandler(userAgent, openESI, openPublicESI, store, sdeStore))
}

func estimateShipHoldHandler[C plannerClient, P plannerPublicClient](userAgent string, openESI func(ctx context.Context, characterID int32) (C, error), openPublicESI func() P, store plannerConfig, sdeStore plannerSDE) mcpsdk.ToolHandlerFor[EstimateShipHoldInput, EstimateShipHoldOutput] {
	return func(ctx context.Context, _ *mcpsdk.CallToolRequest, in EstimateShipHoldInput) (*mcpsdk.CallToolResult, EstimateShipHoldOutput, error) {
		p := newPlanner(userAgent, plannerOpener(openESI), plannerPublicOpener(openPublicESI), store, sdeStore)
		pilot := in.PilotID
		if pilot == 0 {
			pilot = in.OwnerID
		}
		ship, err := p.resolveShip(ctx, in.ShipSpec, pilot)
		if err != nil {
			return nil, EstimateShipHoldOutput{}, fmt.Errorf("estimate ship hold: %w", err)
		}
		out, _, err := p.shipHold(ctx, ship, pilot)
		if err != nil {
			return nil, EstimateShipHoldOutput{}, err
		}
		return nil, out, nil
	}
}

// --- estimate_cyno ---

// Cyno generators by kind.
var cynoGenerators = map[string]int64{"standard": nav.StandardCynoGenerator, "industrial": nav.IndustrialCynoGenerator, "covert": nav.CovertCynoGenerator}

// attrCynoFuelType and attrCynoFuelPerCycle are a cyno generator's fuel type
// and fuel per cycle; attrDuration is its cycle in milliseconds.
const (
	attrDuration         int64 = 73
	attrCynoFuelType     int64 = 713
	attrCynoFuelPerCycle int64 = 714
)

// EstimateCynoInput is estimate_cyno's input.
type EstimateCynoInput struct {
	ShipSpec
	LighterID int32  `json:"lighterId" jsonschema:"the character who'll light it, whose skills apply"`
	Cyno      string `json:"cyno" jsonschema:"standard, industrial or covert"`
	Lights    int    `json:"lights,omitempty" jsonschema:"how many cynos the plan needs this ship to light, such as one per jump leg"`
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

// AddEstimateCyno registers estimate_cyno. openESI and openPublicESI build the ESI clients;
// any client with the methods the planner and this tool call will do.
func AddEstimateCyno[C plannerClient, P plannerPublicClient](s *mcpsdk.Server, userAgent string, openESI func(ctx context.Context, characterID int32) (C, error), openPublicESI func() P, store plannerConfig, sdeStore plannerSDE) {
	mcpsdk.AddTool(s, &mcpsdk.Tool{
		Name:        "estimate_cyno",
		Description: "Work out what lighting cynos with a ship takes, the way the game does: fuel per light and cycle length with the lighter's Cynosural Field Theory and the hull's bonuses, the fuel's volume, the fitted cargo hold, how many lights one load of fuel covers (fuel already aboard doesn't count against the hold), for an owned ship the fuel already aboard and the lights it covers, and for a number of lights the fuel needed and every load of fuel the lights take, in order: before which light and how many units to add, the fuel aboard burned first. Also says whether the generator fits the hull and which skills the lighter still needs.",
	}, estimateCynoHandler(userAgent, openESI, openPublicESI, store, sdeStore))
}

func estimateCynoHandler[C plannerClient, P plannerPublicClient](userAgent string, openESI func(ctx context.Context, characterID int32) (C, error), openPublicESI func() P, store plannerConfig, sdeStore plannerSDE) mcpsdk.ToolHandlerFor[EstimateCynoInput, EstimateCynoOutput] {
	return func(ctx context.Context, _ *mcpsdk.CallToolRequest, in EstimateCynoInput) (*mcpsdk.CallToolResult, EstimateCynoOutput, error) {
		gen, ok := cynoGenerators[strings.ToLower(strings.TrimSpace(in.Cyno))]
		if !ok {
			return nil, EstimateCynoOutput{}, fmt.Errorf("estimate cyno: cyno must be standard, industrial or covert, not %q", in.Cyno)
		}
		if in.LighterID == 0 {
			return nil, EstimateCynoOutput{}, fmt.Errorf("estimate cyno: lighterId is required")
		}
		p := newPlanner(userAgent, plannerOpener(openESI), plannerPublicOpener(openPublicESI), store, sdeStore)
		ship, err := p.resolveShip(ctx, in.ShipSpec, in.LighterID)
		if err != nil {
			return nil, EstimateCynoOutput{}, fmt.Errorf("estimate cyno: %w", err)
		}
		// Evaluate with the generator fitted, whether or not the ship has one.
		modules := ship.modules
		has := false
		for _, m := range modules {
			has = has || m == gen
		}
		if !has {
			modules = append(append([]int64{}, modules...), gen)
		}
		skills, err := p.skills(ctx, in.LighterID)
		if err != nil {
			return nil, EstimateCynoOutput{}, err
		}
		f, err := p.fit(ctx, ship.hull, modules, skills)
		if err != nil {
			return nil, EstimateCynoOutput{}, err
		}
		gi := 0
		for i, m := range modules {
			if m == gen {
				gi = i
			}
		}
		genAttrs := f.Modules[gi].Attrs
		fuel := int64(genAttrs[attrCynoFuelType])
		basics, err := p.typeBasics(ctx, []int64{fuel, gen, ship.hull})
		if err != nil {
			return nil, EstimateCynoOutput{}, err
		}
		out := EstimateCynoOutput{Ship: ship.hullName, Generator: basics[gen].Name, Fuel: basics[fuel].Name,
			FuelPerLight: f.ModuleAttr(gi, attrCynoFuelPerCycle), CycleSeconds: f.ModuleAttr(gi, attrDuration) / 1000, Lights: in.Lights}
		out.FuelM3PerLight = out.FuelPerLight * basics[fuel].Volume
		capacity := f.ShipAttr(sde.AttrCapacity)
		out.CargoM3 = math.Max(capacity-ship.cargoM3, 0)
		// The fuel already aboard is the cyno's own, not cargo in its way:
		// only the hold's other contents take space from it.
		out.FuelAboard = ship.cargoUnits[fuel]
		out.FuelSpaceM3 = math.Max(capacity-math.Max(ship.cargoM3-float64(out.FuelAboard)*basics[fuel].Volume, 0), 0)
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
			if ship.owned {
				aboard = out.FuelAboard
			}
			out.Loads = nav.CynoFuelLoads(out.FuelPerLight, aboard, out.LightsPerHold, in.Lights)
			out.Fills = len(out.Loads)
		}
		for _, r := range nav.Missing(skills, requiredSkills(genAttrs)) {
			out.MissingSkills = append(out.MissingSkills, p.skillLabel(ctx, r))
		}
		rule, err := p.fitRule(ctx, gen)
		if err != nil {
			return nil, EstimateCynoOutput{}, err
		}
		out.GeneratorNotFits = !rule.allows(ship.hull, basics[ship.hull].GroupID)
		return nil, out, nil
	}
}
