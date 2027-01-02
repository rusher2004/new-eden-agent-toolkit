package haul

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/rusher2004/new-eden-agent-toolkit/asset"
	"github.com/rusher2004/new-eden-agent-toolkit/character"
	"github.com/rusher2004/new-eden-agent-toolkit/config"
	"github.com/rusher2004/new-eden-agent-toolkit/location"
	"github.com/rusher2004/new-eden-agent-toolkit/nav"
	"github.com/rusher2004/new-eden-agent-toolkit/operation"
	"github.com/rusher2004/new-eden-agent-toolkit/ship"
)

// cynoClass is the class list_haul_ships gives a ship that's in none of the
// hull classes but has a cyno generator fitted.
const cynoClass = "cyno ship"

// maxAssetNameIDs is how many item IDs one ESI asset names request takes.
const maxAssetNameIDs = 1000

// corpOfficeFlag is the location flag ESI gives a corporation's office in a
// station or structure; corporation hangar items sit inside it.
const corpOfficeFlag = "OfficeFolder"

// ListHaulShipsInput is list_haul_ships' input.
type ListHaulShipsInput struct {
	CharacterIDs           []int32  `json:"characterIds,omitempty" jsonschema:"whose ships to list; omit for every logged-in character"`
	Classes                []string `json:"classes,omitempty" jsonschema:"ship classes to list, such as Jump Freighter, Carrier or 'cyno ship' (a ship of any other class with a cyno generator fitted); omit for all of them"`
	CorporationID          int64    `json:"corporationId,omitempty" jsonschema:"also list this corporation's ships"`
	CorporationCharacterID int32    `json:"corporationCharacterId,omitempty" jsonschema:"the logged-in character whose corporation roles read {{in list_haul_ships.corporationId}}'s assets; required with {{in list_haul_ships.corporationId}}"`
}

// HaulShip is one assembled ship and where it is.
type HaulShip struct {
	OwnerID         int32    `json:"ownerId,omitempty" jsonschema:"the character who owns it; pass it as {{in estimate_ship_hold.ownerId}}, with itemId as {{in estimate_ship_hold.shipItemId}}, to {{op estimate_ship_hold}} or {{op estimate_cyno}}, or as shipOwnerId to {{op save_haul_profile}}. Absent for a corporation's ship"`
	Owner           string   `json:"owner"`
	ItemID          int64    `json:"itemId"`
	Type            string   `json:"type"`
	Class           string   `json:"class"`
	Name            string   `json:"name,omitempty"`
	LocationID      int64    `json:"locationId" jsonschema:"the station, structure or solar system it's in"`
	Location        string   `json:"location"`
	System          string   `json:"system,omitempty" jsonschema:"absent for a structure that isn't saved with {{op save_structure}}"`
	SecurityDisplay string   `json:"securityDisplay,omitempty"`
	SecurityColor   string   `json:"securityColor,omitempty"`
	InsideItemID    int64    `json:"insideItemId,omitempty" jsonschema:"the ship or container it's carried in, such as a carrier's ship maintenance bay"`
	Inside          string   `json:"inside,omitempty"`
	CynoGenerator   string   `json:"cynoGenerator,omitempty" jsonschema:"the cyno generator fitted to it"`
	Modules         []string `json:"modules,omitempty" jsonschema:"a corporation ship's fitted modules, to pass with its type to {{op estimate_ship_hold}}, since only a character's own ships can be read by itemId"`
}

// ListHaulShipsOutput is list_haul_ships' result.
type ListHaulShipsOutput struct {
	Ships    []HaulShip `json:"ships"`
	Warnings []string   `json:"warnings,omitempty"`
}

// haulShipOwner is one owner's assets, read for list_haul_ships.
type haulShipOwner struct {
	id     int32 // the character, or 0 for a corporation
	name   string
	assets []asset.AssetItem
}

// rootOf follows an item up through the items holding it to the station,
// structure or solar system they're all in. It returns that location's ID
// and kind and the item directly holding this one, if any. A corporation
// office is transparent: a ship in a corporation hangar has no holder.
func rootOf(byID map[int64]asset.AssetItem, a asset.AssetItem) (loc int64, kind string, holder int64) {
	cur := a
	for seen := 0; seen <= len(byID); seen++ {
		parent, ok := byID[cur.LocationID]
		if !ok {
			return cur.LocationID, cur.LocationType, holder
		}
		if holder == 0 && parent.LocationFlag != corpOfficeFlag {
			holder = parent.ItemID
		}
		cur = parent
	}
	return cur.LocationID, cur.LocationType, holder
}

// ListShips finds the hauling, jump-capable, capital and cyno ships the
// logged-in characters own, and a corporation's when asked. An owner whose
// assets can't be read is a warning; it fails only when none can.
func (s *Service) ListShips(ctx context.Context, in ListHaulShipsInput) (ListHaulShipsOutput, error) {
	if (in.CorporationID == 0) != (in.CorporationCharacterID == 0) {
		// The message names two inputs, so it is worded for the adapter reporting it.
		return ListHaulShipsOutput{}, operation.BadInput(fmt.Errorf("list haul ships: %w", operation.NewWorded(func(n operation.Names) string {
			return fmt.Sprintf("%s and %s go together", n.Input("list_haul_ships", "corporationId"), n.Input("list_haul_ships", "corporationCharacterId"))
		})))
	}
	cfg, err := s.store.Load()
	if err != nil {
		return ListHaulShipsOutput{}, fmt.Errorf("load config: %w", err)
	}
	chars, err := character.Targets(cfg, in.CharacterIDs)
	if err != nil {
		return ListHaulShipsOutput{}, err
	}
	if in.CorporationCharacterID != 0 {
		if _, ok := cfg.Character(in.CorporationCharacterID); !ok {
			return ListHaulShipsOutput{}, fmt.Errorf("list haul ships for character %d: %w", in.CorporationCharacterID, character.ErrNotFound)
		}
	}
	c := s.newCall()

	classTypes, err := s.sde.PublishedTypesInGroups(ctx, s.userAgent, ship.HullClassGroups)
	if err != nil {
		return ListHaulShipsOutput{}, fmt.Errorf("hull classes: %w", err)
	}
	className := map[int64]string{}
	for _, t := range classTypes {
		className[t.GroupID] = t.GroupName
	}
	want := map[string]bool{}
	for _, class := range in.Classes {
		class = strings.ToLower(strings.TrimSpace(class))
		known := class == cynoClass
		for _, n := range className {
			known = known || strings.ToLower(n) == class
		}
		if !known {
			var names []string
			for _, g := range ship.HullClassGroups {
				if n := className[g]; n != "" {
					names = append(names, n)
				}
			}
			return ListHaulShipsOutput{}, operation.BadInput(fmt.Errorf("list haul ships: unknown class %q; use one of %s or %q", class, strings.Join(names, ", "), cynoClass))
		}
		want[class] = true
	}
	generators := map[int64]bool{}
	for _, g := range ship.CynoGenerators {
		generators[g] = true
	}

	var owners []haulShipOwner
	var warnings []string
	for _, ch := range chars {
		client, err := c.open(ctx, ch.ID)
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("couldn't read %s's assets: %s", ch.Name, operation.ErrorText(err, operation.NamesFrom(ctx))))
			continue
		}
		assets, truncated, err := asset.AllPages(func(page int32) ([]asset.AssetItem, int32, error) { return asset.ListAssets(ctx, client, page) })
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("couldn't read %s's assets: %s", ch.Name, operation.ErrorText(err, operation.NamesFrom(ctx))))
			continue
		}
		if truncated {
			warnings = append(warnings, asset.TruncatedWarning(ch.Name))
		}
		owners = append(owners, haulShipOwner{ch.ID, ch.Name, assets})
	}
	if in.CorporationID != 0 {
		var assets []asset.AssetItem
		var truncated bool
		client, err := c.open(ctx, in.CorporationCharacterID)
		if err == nil {
			assets, truncated, err = asset.AllPages(func(page int32) ([]asset.AssetItem, int32, error) {
				return asset.ListCorporationAssets(ctx, client, in.CorporationID, page)
			})
		}
		corp := fmt.Sprintf("corporation %d", in.CorporationID)
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("couldn't read %s's assets: %s", corp, operation.ErrorText(err, operation.NamesFrom(ctx))))
		} else {
			if truncated {
				warnings = append(warnings, asset.TruncatedWarning(corp))
			}
			owners = append(owners, haulShipOwner{0, corp, assets})
		}
	}
	if err := ctx.Err(); err != nil {
		return ListHaulShipsOutput{}, fmt.Errorf("list haul ships: %w", err)
	}
	if len(owners) == 0 {
		return ListHaulShipsOutput{}, fmt.Errorf("list haul ships: no assets could be read: %v", warnings)
	}

	out := ListHaulShipsOutput{Ships: []HaulShip{}, Warnings: warnings}
	for _, o := range owners {
		ships, warning, err := c.haulShips(ctx, cfg, o, className, generators, want)
		if err != nil {
			return ListHaulShipsOutput{}, err
		}
		if warning != "" {
			out.Warnings = append(out.Warnings, warning)
		}
		out.Ships = append(out.Ships, ships...)
	}
	// A cancelled read isn't one the game refused: fail rather than return the rest
	// as if it were everything.
	if err := ctx.Err(); err != nil {
		return ListHaulShipsOutput{}, fmt.Errorf("list haul ships: %w", err)
	}
	return out, nil
}

// haulShips picks one owner's hauling, jump-capable, capital and cyno ships
// out of their assets and says where each is. warning is set when the names
// the user gave their ships couldn't be read.
func (c *call) haulShips(ctx context.Context, cfg config.Config, o haulShipOwner, className map[int64]string, generators map[int64]bool, want map[string]bool) (ships []HaulShip, warning string, err error) {
	byID := make(map[int64]asset.AssetItem, len(o.assets))
	ids := make([]int64, 0, len(o.assets))
	for _, a := range o.assets {
		byID[a.ItemID] = a
		ids = append(ids, a.TypeID)
	}
	basics, err := c.typeBasics(ctx, ids)
	if err != nil {
		return nil, "", err
	}
	fitted := map[int64][]int64{} // ship item ID -> fitted module types
	for _, a := range o.assets {
		if ship.IsFittedFlag(a.LocationFlag) && basics[a.TypeID].CategoryID != ship.ChargeCategoryID {
			fitted[a.LocationID] = append(fitted[a.LocationID], a.TypeID)
		}
	}

	for _, a := range o.assets {
		b := basics[a.TypeID]
		if !a.IsSingleton || b.CategoryID != ship.ShipCategoryID {
			continue
		}
		s := HaulShip{OwnerID: o.id, Owner: o.name, ItemID: a.ItemID, Type: b.Name, Class: className[b.GroupID]}
		for _, m := range fitted[a.ItemID] {
			if generators[m] {
				s.CynoGenerator = c.typeName(ctx, m)
			}
		}
		if s.Class == "" && s.CynoGenerator != "" {
			s.Class = cynoClass
		}
		if s.Class == "" || (len(want) > 0 && !want[strings.ToLower(s.Class)]) {
			continue
		}
		if o.id == 0 {
			for _, m := range fitted[a.ItemID] {
				s.Modules = append(s.Modules, c.typeName(ctx, m))
			}
		}
		loc, kind, holder := rootOf(byID, a)
		s.LocationID, s.InsideItemID = loc, holder
		if holder != 0 {
			s.Inside = basics[byID[holder].TypeID].Name
		}
		var system int64
		if kind == "solar_system" {
			system = loc
		} else {
			s.Location = location.PlaceName(ctx, c.names, cfg, loc)
			if st, ok := cfg.Structure(loc); ok && st.System != nil {
				system = st.System.ID
			} else if station, ok, err := c.sde.Station(ctx, c.userAgent, loc); err == nil && ok {
				system = station.SystemID
			}
		}
		if system != 0 {
			if sys, err := c.routing.System(ctx, system); err == nil {
				s.System = sys.Name
				s.SecurityDisplay, s.SecurityColor = nav.SecurityLabel(sys.Security), nav.SecurityColor(sys.Security)
				if kind == "solar_system" {
					s.Location = sys.Name + " (in space)"
				}
			}
		}
		if s.Location == "" {
			s.Location = fmt.Sprintf("solar system %d (in space)", loc)
		}
		ships = append(ships, s)
	}

	// Ships the user has named, read for characters only: a corporation's
	// asset names need roles this tool doesn't ask for.
	if o.id != 0 && len(ships) > 0 {
		names := map[int64]string{}
		client, err := c.open(ctx, o.id)
		if err != nil {
			warning = fmt.Sprintf("couldn't read the names of %s's ships, so they're left out: %s", o.name, operation.ErrorText(err, operation.NamesFrom(ctx)))
		}
		for chunk := range slices.Chunk(ships, maxAssetNameIDs) {
			if err != nil {
				break // no client to read names with
			}
			var shipIDs []int64
			for _, s := range chunk {
				shipIDs = append(shipIDs, s.ItemID)
			}
			got, err := asset.ReadNames(ctx, client, shipIDs)
			if err != nil {
				warning = fmt.Sprintf("couldn't read the names of %s's ships, so they're left out: %s", o.name, operation.ErrorText(err, operation.NamesFrom(ctx)))
				continue
			}
			for _, n := range got {
				names[n.ItemID] = n.Name
			}
		}
		for i := range ships {
			ships[i].Name = names[ships[i].ItemID]
		}
	}

	order := map[string]int{}
	for i, g := range ship.HullClassGroups {
		order[className[g]] = i
	}
	order[cynoClass] = len(ship.HullClassGroups)
	sort.SliceStable(ships, func(i, j int) bool {
		if order[ships[i].Class] != order[ships[j].Class] {
			return order[ships[i].Class] < order[ships[j].Class]
		}
		if ships[i].Type != ships[j].Type {
			return ships[i].Type < ships[j].Type
		}
		return ships[i].ItemID < ships[j].ItemID
	})
	return ships, warning, nil
}
