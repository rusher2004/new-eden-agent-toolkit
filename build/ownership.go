package build

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"

	"github.com/rusher2004/new-eden-agent-toolkit/asset"
	"github.com/rusher2004/new-eden-agent-toolkit/esi"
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

// loadOwnership reads the blueprints and active jobs, and with withAssets the
// assets, of a character, or of a corporation through one.
func (p *planner) loadOwnership(ctx context.Context, characterID int32, corporationID int64, withAssets bool) (ownership, error) {
	if err := p.requireCharacter(characterID); err != nil {
		return ownership{}, err
	}
	var own ownership
	active := map[int64]bool{}
	client, err := p.openCharacter(ctx, characterID)
	if corporationID != 0 {
		if err != nil {
			return own, fmt.Errorf("corporation blueprints: %w", err)
		}
		bps, err := esi.AllPages(ctx, func(ctx context.Context, page int32) ([]CorporationBlueprint, int32, error) {
			return ListCorporationBlueprints(ctx, client, corporationID, page)
		})
		if err != nil {
			return own, fmt.Errorf("corporation blueprints: %w", err)
		}
		for _, b := range bps {
			own.blueprints = append(own.blueprints, OwnedBlueprint{ItemID: b.ItemID, BlueprintTypeID: b.TypeID, ME: int(b.MaterialEfficiency), TE: int(b.TimeEfficiency), Runs: b.Runs, Original: b.Quantity != -2, LocationID: b.LocationID, LocationFlag: b.LocationFlag})
		}
		jobs, err := esi.AllPages(ctx, func(ctx context.Context, page int32) ([]IndustryJob, int32, error) {
			return ListCorporationIndustryJobs(ctx, client, corporationID, false, page)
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
		bps, err := esi.AllPages(ctx, func(ctx context.Context, page int32) ([]Blueprint, int32, error) {
			return ListCharacterBlueprints(ctx, client, page)
		})
		if err != nil {
			return own, fmt.Errorf("character blueprints: %w", err)
		}
		for _, b := range bps {
			own.blueprints = append(own.blueprints, OwnedBlueprint{ItemID: b.ItemID, BlueprintTypeID: b.TypeID, ME: int(b.MaterialEfficiency), TE: int(b.TimeEfficiency), Runs: b.Runs, Original: b.Quantity != -2, LocationID: b.LocationID, LocationFlag: b.LocationFlag})
		}
		jobs, err := ListCharacterIndustryJobs(ctx, client, false)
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

// indexAssets keys assets by item ID.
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
	client, err := p.openCharacter(ctx, characterID)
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

// --- find_owned_blueprints ---

// FindOwnedBlueprintsInput is find_owned_blueprints' input.
type FindOwnedBlueprintsInput struct {
	CharacterID   int32  `json:"characterId" jsonschema:"a logged-in character (for corporation blueprints, one with the roles to read them)"`
	CorporationID int64  `json:"corporationId,omitempty" jsonschema:"read this corporation's blueprints instead of the character's"`
	Product       string `json:"product,omitempty" jsonschema:"only blueprints that build this item, e.g. Minokawa"`
	Blueprint     string `json:"blueprint,omitempty" jsonschema:"only blueprints whose name contains this text"`
}

// BlueprintGroup is how many of one blueprint are owned, and the runs free to
// use.
type BlueprintGroup struct {
	BlueprintTypeID int64  `json:"blueprintTypeId"`
	BlueprintName   string `json:"blueprintName"`
	Copies          int    `json:"copies"`
	Originals       int    `json:"originals"`
	FreeRuns        int64  `json:"freeRuns" jsonschema:"runs on copies not tied up in active jobs"`
	InActiveJobs    int    `json:"inActiveJobs"`
}

// FindOwnedBlueprintsOutput is the blueprints found, with totals for each kind.
type FindOwnedBlueprintsOutput struct {
	Groups     []BlueprintGroup `json:"groups"`
	Blueprints []OwnedBlueprint `json:"blueprints"`
}

// FindBlueprints lists a character's or corporation's blueprints, with totals per blueprint.
func (s *Service) FindBlueprints(ctx context.Context, in FindOwnedBlueprintsInput) (FindOwnedBlueprintsOutput, error) {
	p := s.planner()
	own, err := p.loadOwnership(ctx, in.CharacterID, in.CorporationID, true)
	if err != nil {
		return FindOwnedBlueprintsOutput{}, err
	}
	var allow map[int64]bool
	if in.Product != "" {
		pid, err := p.resolveType(ctx, in.Product)
		if err != nil {
			return FindOwnedBlueprintsOutput{}, err
		}
		srcs, err := p.sde.BlueprintsForProduct(ctx, p.userAgent, pid)
		if err != nil {
			return FindOwnedBlueprintsOutput{}, err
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
	basics, err := p.typeBasics(ctx, ids)
	if err != nil {
		return FindOwnedBlueprintsOutput{}, err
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
	for _, id := range slices.Sorted(maps.Keys(groups)) {
		out.Groups = append(out.Groups, *groups[id])
	}
	sort.Slice(out.Groups, func(i, j int) bool { return out.Groups[i].BlueprintName < out.Groups[j].BlueprintName })
	return out, nil
}

// --- check_material_stock ---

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

// inFlag reports whether an item, or anything it is inside, is in a hangar flag.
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

// CheckMaterialStockInput is check_material_stock's input.
type CheckMaterialStockInput struct {
	CharacterID   int32             `json:"characterId"`
	CorporationID int64             `json:"corporationId,omitempty"`
	LocationID    int64             `json:"locationId" jsonschema:"station or structure ID the stock must be in"`
	Division      string            `json:"division,omitempty" jsonschema:"only this hangar flag, e.g. CorpSAG3 for corp hangar division 3"`
	Materials     []trade.ItemInput `json:"materials"`
}

// StockLine is one material: what is needed, held and still to get.
type StockLine struct {
	TypeID    int64   `json:"typeId"`
	Name      string  `json:"name"`
	Needed    int64   `json:"needed"`
	InStock   int64   `json:"inStock"`
	Remaining int64   `json:"remaining"`
	StockM3   float64 `json:"stockM3"`
}

// CheckMaterialStockOutput is one line per material asked for.
type CheckMaterialStockOutput struct {
	Lines []StockLine `json:"lines"`
}

// CheckStock nets a list of materials against what is held at one station or structure.
func (s *Service) CheckStock(ctx context.Context, in CheckMaterialStockInput) (CheckMaterialStockOutput, error) {
	p := s.planner()
	items, err := p.resolveItems(ctx, in.Materials)
	if err != nil {
		return CheckMaterialStockOutput{}, err
	}
	own, err := p.loadOwnership(ctx, in.CharacterID, in.CorporationID, true)
	if err != nil {
		return CheckMaterialStockOutput{}, err
	}
	stock := own.stockAt(in.LocationID, in.Division)
	var ids []int64
	for _, it := range items {
		ids = append(ids, it.TypeID)
	}
	basics, err := p.typeBasics(ctx, ids)
	if err != nil {
		return CheckMaterialStockOutput{}, err
	}
	var out CheckMaterialStockOutput
	for _, it := range items {
		have := min(stock[it.TypeID], it.Quantity)
		out.Lines = append(out.Lines, StockLine{TypeID: it.TypeID, Name: basics[it.TypeID].Name, Needed: it.Quantity, InStock: stock[it.TypeID], Remaining: it.Quantity - have, StockM3: float64(have) * basics[it.TypeID].Volume})
	}
	return out, nil
}
