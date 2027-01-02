package mcp

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strings"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/rusher2004/new-eden-agent-toolkit/asset"
	"github.com/rusher2004/new-eden-agent-toolkit/build"
	"github.com/rusher2004/new-eden-agent-toolkit/config"
	"github.com/rusher2004/new-eden-agent-toolkit/esi"
	"github.com/rusher2004/new-eden-agent-toolkit/industry"
	"github.com/rusher2004/new-eden-agent-toolkit/market"
	"github.com/rusher2004/new-eden-agent-toolkit/trade"
)

// OwnedBlueprint is a blueprint a character or corporation owns.
type OwnedBlueprint struct {
	ItemID          int64  `json:"itemId"`
	BlueprintTypeID int64  `json:"blueprintTypeId"`
	BlueprintName   string `json:"blueprintName"`
	ME              int    `json:"me"`
	TE              int    `json:"te"`
	Runs            int64  `json:"runs"` // -1 for originals
	Original        bool   `json:"original"`
	InActiveJob     bool   `json:"inActiveJob"`
	LocationID      int64  `json:"locationId"`
	LocationFlag    string `json:"locationFlag"`
	RootLocationID  int64  `json:"rootLocationId" jsonschema:"the station or structure the blueprint is ultimately in"`
	Container       string `json:"container,omitempty" jsonschema:"named container holding it, if any"`
}

// ownership is a character's or corporation's blueprints and assets.
type ownership struct {
	blueprints []OwnedBlueprint
	assets     map[int64]asset.AssetItem
	names      map[int64]string
}

func (p *planner) loadOwnership(ctx context.Context, characterID int32, corporationID int64, withAssets bool) (ownership, error) {
	if err := p.RequireCharacter(characterID); err != nil {
		return ownership{}, err
	}
	var own ownership
	active := map[int64]bool{}
	client, err := p.esi(ctx, characterID)
	if corporationID != 0 {
		if err != nil {
			return own, fmt.Errorf("corporation blueprints: %w", err)
		}
		bps, err := esi.AllPages(ctx, func(ctx context.Context, page int32) ([]build.CorporationBlueprint, int32, error) {
			return build.ListCorporationBlueprints(ctx, client, corporationID, page)
		})
		if err != nil {
			return own, fmt.Errorf("corporation blueprints: %w", err)
		}
		for _, b := range bps {
			own.blueprints = append(own.blueprints, OwnedBlueprint{ItemID: b.ItemID, BlueprintTypeID: b.TypeID, ME: int(b.MaterialEfficiency), TE: int(b.TimeEfficiency), Runs: b.Runs, Original: b.Quantity != -2, LocationID: b.LocationID, LocationFlag: b.LocationFlag})
		}
		jobs, err := esi.AllPages(ctx, func(ctx context.Context, page int32) ([]build.IndustryJob, int32, error) {
			return build.ListCorporationIndustryJobs(ctx, client, corporationID, false, page)
		})
		if err != nil {
			return own, fmt.Errorf("corporation jobs: %w", err)
		}
		for _, j := range jobs {
			if j.Status == "active" || j.Status == "paused" || j.Status == "ready" {
				active[j.BlueprintID] = true
			}
		}
		if withAssets {
			assets, err := esi.AllPages(ctx, func(ctx context.Context, page int32) ([]asset.AssetItem, int32, error) {
				return asset.ListCorporationAssets(ctx, client, corporationID, page)
			})
			if err != nil {
				return own, fmt.Errorf("corporation assets: %w", err)
			}
			own.assets = indexAssets(assets)
		}
	} else {
		if err != nil {
			return own, fmt.Errorf("character blueprints: %w", err)
		}
		bps, err := esi.AllPages(ctx, func(ctx context.Context, page int32) ([]build.Blueprint, int32, error) {
			return build.ListCharacterBlueprints(ctx, client, page)
		})
		if err != nil {
			return own, fmt.Errorf("character blueprints: %w", err)
		}
		for _, b := range bps {
			own.blueprints = append(own.blueprints, OwnedBlueprint{ItemID: b.ItemID, BlueprintTypeID: b.TypeID, ME: int(b.MaterialEfficiency), TE: int(b.TimeEfficiency), Runs: b.Runs, Original: b.Quantity != -2, LocationID: b.LocationID, LocationFlag: b.LocationFlag})
		}
		jobs, err := build.ListCharacterIndustryJobs(ctx, client, false)
		if err != nil {
			return own, fmt.Errorf("character jobs: %w", err)
		}
		for _, j := range jobs {
			active[j.BlueprintID] = true
		}
		if withAssets {
			assets, err := esi.AllPages(ctx, func(ctx context.Context, page int32) ([]asset.AssetItem, int32, error) {
				return asset.ListAssets(ctx, client, page)
			})
			if err != nil {
				return own, fmt.Errorf("character assets: %w", err)
			}
			own.assets = indexAssets(assets)
		}
	}
	for i := range own.blueprints {
		own.blueprints[i].InActiveJob = active[own.blueprints[i].ItemID]
		if own.blueprints[i].Original {
			own.blueprints[i].Runs = -1
		}
	}
	return own, nil
}

func indexAssets(items []asset.AssetItem) map[int64]asset.AssetItem {
	m := make(map[int64]asset.AssetItem, len(items))
	for _, a := range items {
		m[a.ItemID] = a
	}
	return m
}

// root follows an item's location chain to the station or structure it's
// ultimately in, returning that ID and the top-level hangar flag.
func (o ownership) root(locationID int64, flag string) (int64, string) {
	for range 20 {
		a, ok := o.assets[locationID]
		if !ok {
			return locationID, flag
		}
		locationID, flag = a.LocationID, a.LocationFlag
	}
	return locationID, flag
}

// containerNames fetches custom names for container items holding the given
// blueprints.
func (p *planner) containerNames(ctx context.Context, own *ownership, characterID int32, corporationID int64) {
	var ids []int64
	for _, b := range own.blueprints {
		if a, ok := own.assets[b.LocationID]; ok && a.TypeID != 27 { // 27 = Office
			ids = append(ids, b.LocationID)
		}
	}
	slices.Sort(ids)
	ids = slices.Compact(ids)
	own.names = map[int64]string{}
	if len(ids) == 0 {
		return
	}
	client, err := p.esi(ctx, characterID)
	if err != nil {
		// Best-effort, like the additive name enrichment: names are a
		// convenience and the blueprints are listed without them.
		return
	}
	for start := 0; start < len(ids); start += 1000 {
		chunk := ids[start:min(start+1000, len(ids))]
		var names []asset.AssetName
		var err error
		if corporationID != 0 {
			names, err = asset.ReadCorporationNames(ctx, client, corporationID, chunk)
		} else {
			names, err = asset.ReadNames(ctx, client, chunk)
		}
		if err != nil {
			return // names are a convenience; missing ones stay blank
		}
		for _, n := range names {
			own.names[n.ItemID] = n.Name
		}
	}
}

type FindOwnedBlueprintsInput struct {
	CharacterID   int32  `json:"characterId" jsonschema:"a logged-in character (for corporation blueprints, one with the roles to read them)"`
	CorporationID int64  `json:"corporationId,omitempty" jsonschema:"read this corporation's blueprints instead of the character's"`
	Product       string `json:"product,omitempty" jsonschema:"only blueprints that build this item, e.g. Minokawa"`
	Blueprint     string `json:"blueprint,omitempty" jsonschema:"only blueprints whose name contains this text"`
}

type BlueprintGroup struct {
	BlueprintTypeID int64  `json:"blueprintTypeId"`
	BlueprintName   string `json:"blueprintName"`
	Copies          int    `json:"copies"`
	Originals       int    `json:"originals"`
	FreeRuns        int64  `json:"freeRuns" jsonschema:"runs on copies not tied up in active jobs"`
	InActiveJobs    int    `json:"inActiveJobs"`
}

type FindOwnedBlueprintsOutput struct {
	Groups     []BlueprintGroup `json:"groups"`
	Blueprints []OwnedBlueprint `json:"blueprints"`
}

// AddFindOwnedBlueprints registers find_owned_blueprints. openESI and openPublicESI build the ESI clients;
// any client with the methods the planner and this tool call will do.
func AddFindOwnedBlueprints[C plannerClient, P plannerPublicClient](s *mcpsdk.Server, userAgent string, openESI func(ctx context.Context, characterID int32) (C, error), openPublicESI func() P, store plannerConfig, sdeStore plannerSDE) {
	mcpsdk.AddTool(s, &mcpsdk.Tool{
		Name:        "find_owned_blueprints",
		Description: "Find a character's or corporation's blueprints by product or name, with ME, TE, runs, whether each is tied up in an active job, the station or structure it's in and any named container, plus per-blueprint totals.",
	}, findOwnedBlueprintsHandler(userAgent, openESI, openPublicESI, store, sdeStore))
}

func findOwnedBlueprintsHandler[C plannerClient, P plannerPublicClient](userAgent string, openESI func(ctx context.Context, characterID int32) (C, error), openPublicESI func() P, store plannerConfig, sdeStore plannerSDE) mcpsdk.ToolHandlerFor[FindOwnedBlueprintsInput, FindOwnedBlueprintsOutput] {
	return func(ctx context.Context, _ *mcpsdk.CallToolRequest, in FindOwnedBlueprintsInput) (*mcpsdk.CallToolResult, FindOwnedBlueprintsOutput, error) {
		p := newPlanner(userAgent, plannerOpener(openESI), plannerPublicOpener(openPublicESI), store, sdeStore)
		own, err := p.loadOwnership(ctx, in.CharacterID, in.CorporationID, true)
		if err != nil {
			return nil, FindOwnedBlueprintsOutput{}, err
		}
		var allow map[int64]bool
		if in.Product != "" {
			pid, err := p.ResolveType(ctx, in.Product)
			if err != nil {
				return nil, FindOwnedBlueprintsOutput{}, err
			}
			srcs, err := sdeStore.BlueprintsForProduct(ctx, p.userAgent, pid)
			if err != nil {
				return nil, FindOwnedBlueprintsOutput{}, err
			}
			allow = map[int64]bool{}
			for _, s := range srcs {
				allow[s.BlueprintTypeID] = true
			}
		}
		var ids []int64
		for _, b := range own.blueprints {
			ids = append(ids, b.BlueprintTypeID)
		}
		basics, err := p.TypeBasics(ctx, ids)
		if err != nil {
			return nil, FindOwnedBlueprintsOutput{}, err
		}
		var kept []OwnedBlueprint
		for _, b := range own.blueprints {
			b.BlueprintName = basics[b.BlueprintTypeID].Name
			if allow != nil && !allow[b.BlueprintTypeID] {
				continue
			}
			if in.Blueprint != "" && !strings.Contains(strings.ToLower(b.BlueprintName), strings.ToLower(in.Blueprint)) {
				continue
			}
			kept = append(kept, b)
		}
		own.blueprints = kept
		p.containerNames(ctx, &own, in.CharacterID, in.CorporationID)
		groups := map[int64]*BlueprintGroup{}
		for i := range own.blueprints {
			b := &own.blueprints[i]
			b.RootLocationID, _ = own.root(b.LocationID, b.LocationFlag)
			b.Container = own.names[b.LocationID]
			g := groups[b.BlueprintTypeID]
			if g == nil {
				g = &BlueprintGroup{BlueprintTypeID: b.BlueprintTypeID, BlueprintName: b.BlueprintName}
				groups[b.BlueprintTypeID] = g
			}
			if b.Original {
				g.Originals++
			} else {
				g.Copies++
			}
			if b.InActiveJob {
				g.InActiveJobs++
			} else if b.Runs > 0 {
				g.FreeRuns += b.Runs
			}
		}
		out := FindOwnedBlueprintsOutput{Blueprints: own.blueprints}
		for _, id := range sortedKeys(groups) {
			out.Groups = append(out.Groups, *groups[id])
		}
		sort.Slice(out.Groups, func(i, j int) bool { return out.Groups[i].BlueprintName < out.Groups[j].BlueprintName })
		return nil, out, nil
	}
}

// --- stock ---

// stockAt sums owned items whose root location is locationID, optionally only
// in one top-level hangar flag (e.g. CorpSAG3). Blueprints are excluded.
func (o ownership) stockAt(locationID int64, flag string) map[int64]int64 {
	out := map[int64]int64{}
	if locationID == 0 {
		return out
	}
	for _, a := range o.assets {
		if a.IsBlueprintCopy != nil {
			continue
		}
		r, f := o.root(a.LocationID, a.LocationFlag)
		if r != locationID {
			continue
		}
		if flag != "" && f != flag && a.LocationFlag != flag {
			// f is the flag of the item directly in the station or office;
			// for corp offices the division flag sits one level down.
			if !o.inFlag(a, flag) {
				continue
			}
		}
		out[a.TypeID] += a.Quantity
	}
	return out
}

func (o ownership) inFlag(a asset.AssetItem, flag string) bool {
	for range 20 {
		if a.LocationFlag == flag {
			return true
		}
		parent, ok := o.assets[a.LocationID]
		if !ok {
			return false
		}
		a = parent
	}
	return false
}

type CheckMaterialStockInput struct {
	CharacterID   int32             `json:"characterId"`
	CorporationID int64             `json:"corporationId,omitempty"`
	LocationID    int64             `json:"locationId" jsonschema:"station or structure ID the stock must be in"`
	Division      string            `json:"division,omitempty" jsonschema:"only this hangar flag, e.g. CorpSAG3 for corp hangar division 3"`
	Materials     []trade.ItemInput `json:"materials"`
}

type StockLine struct {
	TypeID    int64   `json:"typeId"`
	Name      string  `json:"name"`
	Needed    int64   `json:"needed"`
	InStock   int64   `json:"inStock"`
	Remaining int64   `json:"remaining"`
	StockM3   float64 `json:"stockM3"`
}

type CheckMaterialStockOutput struct {
	Lines []StockLine `json:"lines"`
}

// AddCheckMaterialStock registers check_material_stock. openESI and openPublicESI build the ESI clients;
// any client with the methods the planner and this tool call will do.
func AddCheckMaterialStock[C plannerClient, P plannerPublicClient](s *mcpsdk.Server, userAgent string, openESI func(ctx context.Context, characterID int32) (C, error), openPublicESI func() P, store plannerConfig, sdeStore plannerSDE) {
	mcpsdk.AddTool(s, &mcpsdk.Tool{
		Name:        "check_material_stock",
		Description: "Net a list of materials against what a character or corporation holds at a station or structure (optionally one hangar division), with the volume of stock used.",
	}, checkMaterialStockHandler(userAgent, openESI, openPublicESI, store, sdeStore))
}

func checkMaterialStockHandler[C plannerClient, P plannerPublicClient](userAgent string, openESI func(ctx context.Context, characterID int32) (C, error), openPublicESI func() P, store plannerConfig, sdeStore plannerSDE) mcpsdk.ToolHandlerFor[CheckMaterialStockInput, CheckMaterialStockOutput] {
	return func(ctx context.Context, _ *mcpsdk.CallToolRequest, in CheckMaterialStockInput) (*mcpsdk.CallToolResult, CheckMaterialStockOutput, error) {
		p := newPlanner(userAgent, plannerOpener(openESI), plannerPublicOpener(openPublicESI), store, sdeStore)
		items, err := p.resolveItems(ctx, in.Materials)
		if err != nil {
			return nil, CheckMaterialStockOutput{}, err
		}
		own, err := p.loadOwnership(ctx, in.CharacterID, in.CorporationID, true)
		if err != nil {
			return nil, CheckMaterialStockOutput{}, err
		}
		stock := own.stockAt(in.LocationID, in.Division)
		var ids []int64
		for _, it := range items {
			ids = append(ids, it.TypeID)
		}
		basics, err := p.TypeBasics(ctx, ids)
		if err != nil {
			return nil, CheckMaterialStockOutput{}, err
		}
		var out CheckMaterialStockOutput
		for _, it := range items {
			have := min(stock[it.TypeID], it.Quantity)
			out.Lines = append(out.Lines, StockLine{TypeID: it.TypeID, Name: basics[it.TypeID].Name, Needed: it.Quantity, InStock: stock[it.TypeID], Remaining: it.Quantity - have, StockM3: float64(have) * basics[it.TypeID].Volume})
		}
		return nil, out, nil
	}
}

// --- ore mix ---

// mineralGroupID is the SDE group of refined minerals.
const mineralGroupID int64 = 18

type SolveOreMixInput struct {
	Minerals     []trade.ItemInput `json:"minerals" jsonschema:"minerals needed, by name and quantity"`
	RefinerID    int32             `json:"refinerId" jsonschema:"character who will reprocess"`
	Facility     string            `json:"facility" jsonschema:"facility profile where the ore will be reprocessed"`
	Hub          string            `json:"hub,omitempty"`
	FreightPerM3 float64           `json:"freightPerM3,omitempty" jsonschema:"ISK per m³ to haul; plan_build derives this from the haul profile"`
	UseImplant   *bool             `json:"useImplant,omitempty"`
	IncludeMoon  bool              `json:"includeMoonOre,omitempty"`
}

// TypeName pairs a type ID with its name.
type TypeName struct {
	TypeID int64  `json:"typeId"`
	Name   string `json:"name"`
}

type SolveOreMixOutput struct {
	industry.OreMix
	Names    []TypeName `json:"names" jsonschema:"names for the type IDs in fromOre, surplus and byproducts"`
	Multibuy string     `json:"multibuy"`
	Yield    string     `json:"yieldBasis"`
}

func (p *planner) solveOreMix(ctx context.Context, needs map[int64]int64, refiner int32, prof config.FacilityProfile, hub config.HubProfile, freight float64, useImplant, includeMoon bool) (SolveOreMixOutput, error) {
	yield, implant, tax, err := p.ReprocessYield(ctx, refiner, prof, useImplant)
	if err != nil {
		return SolveOreMixOutput{}, err
	}
	ores, err := p.sde.CompressedOres(ctx, p.userAgent)
	if err != nil {
		return SolveOreMixOutput{}, err
	}
	var typeIDs []int64
	var opts []industry.OreOption
	for _, o := range ores {
		g := strings.ToLower(o.GroupName)
		if g == "ice" || (!includeMoon && strings.Contains(g, "moon")) {
			continue
		}
		useful := false
		for _, m := range o.Materials {
			if needs[m.TypeID] > 0 {
				useful = true
			}
		}
		if !useful {
			continue
		}
		pp := make([]industry.TypeQty, len(o.Materials))
		for i, m := range o.Materials {
			pp[i] = industry.TypeQty{TypeID: m.TypeID, Quantity: m.Quantity}
		}
		opts = append(opts, industry.OreOption{TypeID: o.TypeID, Name: o.Name, Portion: o.PortionSize, M3: o.Volume, PerPortion: pp, Yield: yield(o.SkillID) * (1 - tax)})
		typeIDs = append(typeIDs, o.TypeID)
	}
	var mins []industry.MineralOption
	for t := range needs {
		typeIDs = append(typeIDs, t)
	}
	books, err := p.Prices.HubBooks(ctx, hub, typeIDs)
	if err != nil {
		return SolveOreMixOutput{}, err
	}
	for i := range opts {
		opts[i].Book = books[opts[i].TypeID]
	}
	basics, err := p.TypeBasics(ctx, typeIDs)
	if err != nil {
		return SolveOreMixOutput{}, err
	}
	for t := range needs {
		mins = append(mins, industry.MineralOption{TypeID: t, Name: basics[t].Name, M3: basics[t].Volume, Book: books[t]})
	}
	sort.Slice(mins, func(i, j int) bool { return mins[i].TypeID < mins[j].TypeID })
	mix, err := industry.SolveOreMix(industry.OreMixRequest{Needs: needs, Ores: opts, Minerals: mins, FreightPerM3: freight, StationID: hub.StationID})
	if err != nil {
		return SolveOreMixOutput{}, err
	}
	out := SolveOreMixOutput{OreMix: mix}
	var ml []market.MultibuyLine
	for _, o := range mix.Ores {
		ml = append(ml, market.MultibuyLine{Name: o.Name, Quantity: o.Quantity})
	}
	for _, m := range mix.Minerals {
		ml = append(ml, market.MultibuyLine{Name: m.Name, Quantity: m.Quantity})
	}
	out.Multibuy = market.Multibuy(ml)
	var outIDs []int64
	for _, list := range [][]industry.TypeQty{mix.FromOre, mix.Surplus, mix.Byproducts} {
		for _, t := range list {
			outIDs = append(outIDs, t.TypeID)
		}
	}
	nb, err := p.TypeBasics(ctx, outIDs)
	if err != nil {
		return SolveOreMixOutput{}, err
	}
	for _, id := range sortedKeys(nb) {
		out.Names = append(out.Names, TypeName{TypeID: id, Name: nb[id].Name})
	}
	out.Yield = fmt.Sprintf("yields per ore at %s by character %d", prof.Name, refiner)
	if implant != "" {
		out.Yield += " with " + implant
	}
	if tax > 0 {
		out.Yield += fmt.Sprintf(", after %.2f%% reprocessing tax", tax*100)
	}
	return out, nil
}

// AddSolveOreMix registers solve_ore_mix. openESI and openPublicESI build the ESI clients;
// any client with the methods the planner and this tool call will do.
func AddSolveOreMix[C plannerClient, P plannerPublicClient](s *mcpsdk.Server, userAgent string, openESI func(ctx context.Context, characterID int32) (C, error), openPublicESI func() P, store plannerConfig, sdeStore plannerSDE) {
	mcpsdk.AddTool(s, &mcpsdk.Tool{
		Name:        "solve_ore_mix",
		Description: "Find the cheapest mix of compressed ore and refined minerals at a hub to cover a mineral need, counting the refiner's yield, freight per m³ and live order-book depth; returns purchases, refined output, surplus, byproducts and a Multibuy list.",
	}, solveOreMixHandler(userAgent, openESI, openPublicESI, store, sdeStore))
}

func solveOreMixHandler[C plannerClient, P plannerPublicClient](userAgent string, openESI func(ctx context.Context, characterID int32) (C, error), openPublicESI func() P, store plannerConfig, sdeStore plannerSDE) mcpsdk.ToolHandlerFor[SolveOreMixInput, SolveOreMixOutput] {
	return func(ctx context.Context, _ *mcpsdk.CallToolRequest, in SolveOreMixInput) (*mcpsdk.CallToolResult, SolveOreMixOutput, error) {
		p := newPlanner(userAgent, plannerOpener(openESI), plannerPublicOpener(openPublicESI), store, sdeStore)
		p.Prices.SetFallbackMarketCharacter(in.RefinerID)
		items, err := p.resolveItems(ctx, in.Minerals)
		if err != nil {
			return nil, SolveOreMixOutput{}, err
		}
		needs := map[int64]int64{}
		for _, it := range items {
			needs[it.TypeID] += it.Quantity
		}
		prof, err := p.FacilityProfile(in.Facility)
		if err != nil {
			return nil, SolveOreMixOutput{}, err
		}
		hub, err := p.Prices.Hub(in.Hub)
		if err != nil {
			return nil, SolveOreMixOutput{}, err
		}
		out, err := p.solveOreMix(ctx, needs, in.RefinerID, prof, hub, in.FreightPerM3, in.UseImplant == nil || *in.UseImplant, in.IncludeMoon)
		return nil, out, err
	}
}
