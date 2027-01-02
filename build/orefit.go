package build

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"

	"github.com/rusher2004/new-eden-agent-toolkit/config"
	"github.com/rusher2004/new-eden-agent-toolkit/industry"
	"github.com/rusher2004/new-eden-agent-toolkit/market"
	"github.com/rusher2004/new-eden-agent-toolkit/trade"
)

// --- solve_ore_mix ---

// mineralGroupID is the SDE group of refined minerals.
const mineralGroupID int64 = 18

// SolveOreMixInput is solve_ore_mix's input.
type SolveOreMixInput struct {
	Minerals     []trade.ItemInput `json:"minerals" jsonschema:"minerals needed, by name and quantity"`
	RefinerID    int32             `json:"refinerId" jsonschema:"character who will reprocess"`
	Facility     string            `json:"facility" jsonschema:"facility profile where the ore will be reprocessed"`
	Hub          string            `json:"hub,omitempty"`
	FreightPerM3 float64           `json:"freightPerM3,omitempty" jsonschema:"ISK per m³ to haul; {{op plan_build}} derives this from the haul profile"`
	UseImplant   *bool             `json:"useImplant,omitempty"`
	IncludeMoon  bool              `json:"includeMoonOre,omitempty"`
}

// TypeName pairs a type ID with its name.
type TypeName struct {
	TypeID int64  `json:"typeId"`
	Name   string `json:"name"`
}

// SolveOreMixOutput is the cheapest mix, with the names of what it refines to.
// plan_build returns it too.
type SolveOreMixOutput struct {
	industry.OreMix
	Names    []TypeName `json:"names" jsonschema:"names for the type IDs in fromOre, surplus and byproducts"`
	Multibuy string     `json:"multibuy"`
	Yield    string     `json:"yieldBasis"`
}

// solveOreMix prices every compressed ore that yields a needed mineral, and the
// minerals themselves, and solves for the cheapest cover.
func (p *planner) solveOreMix(ctx context.Context, needs map[int64]int64, refiner int32, prof config.FacilityProfile, hub config.HubProfile, freight float64, useImplant, includeMoon bool) (SolveOreMixOutput, error) {
	yield, implant, tax, err := p.reprocessYield(ctx, refiner, prof, useImplant)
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
	books, err := p.prices.HubBooks(ctx, hub, typeIDs)
	if err != nil {
		return SolveOreMixOutput{}, err
	}
	for i := range opts {
		opts[i].Book = books[opts[i].TypeID]
	}
	basics, err := p.typeBasics(ctx, typeIDs)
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
	nb, err := p.typeBasics(ctx, outIDs)
	if err != nil {
		return SolveOreMixOutput{}, err
	}
	for _, id := range slices.Sorted(maps.Keys(nb)) {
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

// OreMix finds the cheapest compressed ore and refined minerals covering a mineral need.
func (s *Service) OreMix(ctx context.Context, in SolveOreMixInput) (SolveOreMixOutput, error) {
	p := s.planner()
	p.prices.SetFallbackMarketCharacter(in.RefinerID)
	items, err := p.resolveItems(ctx, in.Minerals)
	if err != nil {
		return SolveOreMixOutput{}, err
	}
	needs := map[int64]int64{}
	for _, it := range items {
		needs[it.TypeID] += it.Quantity
	}
	prof, err := p.facilityProfile(in.Facility)
	if err != nil {
		return SolveOreMixOutput{}, err
	}
	hub, err := p.prices.Hub(in.Hub)
	if err != nil {
		return SolveOreMixOutput{}, err
	}
	out, err := p.solveOreMix(ctx, needs, in.RefinerID, prof, hub, in.FreightPerM3, in.UseImplant == nil || *in.UseImplant, in.IncludeMoon)
	return out, err
}

// resolveItems looks up the type IDs of items given by name.
func (p *planner) resolveItems(ctx context.Context, items []trade.ItemInput) ([]industry.TypeQty, error) {
	list, err := p.prices.ResolveItems(ctx, items)
	if err != nil {
		return nil, err
	}
	out := make([]industry.TypeQty, len(list))
	for i, it := range list {
		out[i] = industry.TypeQty{TypeID: it.TypeID, Quantity: it.Quantity}
	}
	return out, nil
}
