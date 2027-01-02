// Package logistics answers questions about moving things: what the user
// owns at one station or structure and how much volume it takes to move. Its
// operations are exposed by the MCP server and the CLI through
// operation.Operation.
package logistics

import (
	"context"
	"fmt"
	"slices"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"

	"github.com/rusher2004/new-eden-agent-toolkit/asset"
	"github.com/rusher2004/new-eden-agent-toolkit/cargo"
	"github.com/rusher2004/new-eden-agent-toolkit/character"
	"github.com/rusher2004/new-eden-agent-toolkit/config"
	"github.com/rusher2004/new-eden-agent-toolkit/operation"
	"github.com/rusher2004/new-eden-agent-toolkit/universe"
)

// assetsESI is the ESI calls Service makes as a logged-in character: its own
// assets and a corporation's.
type assetsESI interface {
	Assets(ctx context.Context, page int32) ([]esiapi.CharactersCharacterIdAssetsGetInner, int32, error)
	CorporationAssets(ctx context.Context, corporationID int64, page int32) ([]esiapi.CorporationsCorporationIdAssetsGetInner, int32, error)
}

// loader is the config call the logged-in check and the character names
// come from. *config.Store satisfies it.
type loader interface {
	Load() (config.Config, error)
}

// typeNames resolves type IDs to names for the inventory's item names.
type typeNames interface {
	TypeNames(ctx context.Context, ids []int64) map[int64]string
}

// typeVolumes resolves type IDs to volumes, groups and categories.
type typeVolumes interface {
	TypeVolumes(ctx context.Context, ids []int64) map[int64]universe.TypeVolume
}

// stationNames resolves station IDs to names for the additive LocationName
// field.
type stationNames interface {
	StationNames(ctx context.Context, ids []int64) map[int64]string
}

// Service holds the logistics operations.
type Service struct {
	open       func(ctx context.Context, characterID int32) (assetsESI, error)
	characters loader
	types      typeNames
	volumes    typeVolumes
	names      stationNames
}

// New returns a Service. open builds a character's ESI client, characters is
// the logged-in character registry, types, volumes and names resolve type
// names, type volumes and station names. It is generic so callers outside the
// package can pass concrete values without naming the unexported interfaces.
func New[C assetsESI, L loader, T typeNames, V typeVolumes, N stationNames](
	open func(ctx context.Context, characterID int32) (C, error),
	characters L, types T, volumes V, names N,
) *Service {
	return &Service{
		open: func(ctx context.Context, characterID int32) (assetsESI, error) {
			c, err := open(ctx, characterID)
			if err != nil {
				// Untyped nil: a typed nil C inside assetsESI would compare non-nil.
				return nil, err
			}
			return c, nil
		},
		characters: characters,
		types:      types,
		volumes:    volumes,
		names:      names,
	}
}

// Operations wraps each method as an operation.Operation.
func (s *Service) Operations() []operation.Operation {
	return []operation.Operation{
		operation.New("list_location_assets",
			"List everything the user owns at one NPC station or Upwell structure, across every logged-in character (and a corporation's hangars, through a character with the roles), in one call instead of paging {{op list_assets}}. Items are listed in tree order with what's inside each container and ship, and every volume comes worked out: each stack's volume as it is now, assembled ships' assembled and repackaged volumes, what comes out of each ship to repackage it, and the rigs that repackaging destroys. Totals give the volume to move with ships repackaged or carried assembled, overall and per owner in sources: items in one character's personal hangar can only be hauled by another pilot once its owner gives them over with an item exchange contract. Use it whenever a plan moves things out of a station or structure.",
			operation.Read, s.Inventory),
	}
}

// --- list_location_assets ---

// ListLocationAssetsInput is list_location_assets' input.
type ListLocationAssetsInput struct {
	LocationID             int64   `json:"locationId" jsonschema:"the NPC station or Upwell structure ID"`
	CharacterIDs           []int32 `json:"characterIds,omitempty" jsonschema:"whose assets to include; omit for every logged-in character"`
	CorporationID          int64   `json:"corporationId,omitempty" jsonschema:"also include this corporation's assets there"`
	CorporationCharacterID int32   `json:"corporationCharacterId,omitempty" jsonschema:"the logged-in character whose corporation roles read {{in list_location_assets.corporationId}}'s assets; required with {{in list_location_assets.corporationId}}"`
}

// AssetSource is one owner whose assets were read.
type AssetSource struct {
	Owner  string                `json:"owner"`
	Items  int                   `json:"items" jsonschema:"how many of the owner's items are at the location"`
	Totals cargo.InventoryTotals `json:"totals" jsonschema:"the owner's share of the totals: a character's personal hangar is theirs alone, so anything a different pilot hauls needs an item exchange contract from its owner first"`
}

// ListLocationAssetsOutput is list_location_assets' result.
type ListLocationAssetsOutput struct {
	LocationID   int64                 `json:"locationId"`
	LocationName string                `json:"locationName,omitempty"`
	Items        []cargo.InventoryLine `json:"items"`
	Totals       cargo.InventoryTotals `json:"totals"`
	Sources      []AssetSource         `json:"sources"`
	Warnings     []string              `json:"warnings,omitempty"`
}

// owned is one owner's assets, read in full.
type owned struct {
	owner  string
	assets []asset.AssetItem
}

// Inventory lists everything the user owns at one station or structure,
// across the logged-in characters and optionally a corporation, with the
// volume to move it.
func (s *Service) Inventory(ctx context.Context, in ListLocationAssetsInput) (ListLocationAssetsOutput, error) {
	const (
		op   = "list_location_assets"
		what = "list location assets"
	)
	if in.LocationID == 0 {
		return ListLocationAssetsOutput{}, operation.BadInput(fmt.Errorf("%s: locationId is required", what))
	}
	if (in.CorporationID == 0) != (in.CorporationCharacterID == 0) {
		// The message names two inputs, so it is worded for the adapter reporting it.
		return ListLocationAssetsOutput{}, operation.BadInput(fmt.Errorf("%s: %w", what, operation.NewWorded(func(n operation.Names) string {
			return fmt.Sprintf("%s and %s go together", n.Input(op, "corporationId"), n.Input(op, "corporationCharacterId"))
		})))
	}
	cfg, err := s.characters.Load()
	if err != nil {
		return ListLocationAssetsOutput{}, fmt.Errorf("load config: %w", err)
	}
	// A character listed twice would count its assets twice.
	var chars []int32
	for _, id := range in.CharacterIDs {
		if !slices.Contains(chars, id) {
			chars = append(chars, id)
		}
	}
	if len(chars) == 0 {
		for _, c := range cfg.Characters {
			chars = append(chars, c.ID)
		}
	}
	for _, id := range append(slices.Clone(chars), in.CorporationCharacterID) {
		if _, ok := cfg.Character(id); id != 0 && !ok {
			return ListLocationAssetsOutput{}, fmt.Errorf("%s for character %d: %w", what, id, character.ErrNotFound)
		}
	}

	names := operation.NamesFrom(ctx)
	var owners []owned
	var warnings []string
	for _, id := range chars {
		c, _ := cfg.Character(id)
		client, err := s.open(ctx, id)
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("couldn't read %s's assets: %s", c.Name, operation.ErrorText(err, names)))
			continue
		}
		assets, truncated, err := asset.AllPages(func(page int32) ([]asset.AssetItem, int32, error) {
			return asset.ListAssets(ctx, client, page)
		})
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("couldn't read %s's assets: %s", c.Name, operation.ErrorText(err, names)))
			continue
		}
		if truncated {
			warnings = append(warnings, asset.TruncatedWarning(c.Name))
		}
		owners = append(owners, owned{c.Name, assets})
	}
	if in.CorporationID != 0 {
		var assets []asset.AssetItem
		var truncated bool
		client, err := s.open(ctx, in.CorporationCharacterID)
		if err == nil {
			assets, truncated, err = asset.AllPages(func(page int32) ([]asset.AssetItem, int32, error) {
				return asset.ListCorporationAssets(ctx, client, in.CorporationID, page)
			})
		}
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("couldn't read corporation %d's assets: %s", in.CorporationID, operation.ErrorText(err, names)))
		} else {
			if truncated {
				warnings = append(warnings, asset.TruncatedWarning(fmt.Sprintf("corporation %d", in.CorporationID)))
			}
			owners = append(owners, owned{fmt.Sprintf("corporation %d", in.CorporationID), assets})
		}
	}
	// A cancelled read isn't an owner that couldn't be read: stop rather than
	// total up the owners read before it.
	if err := ctx.Err(); err != nil {
		return ListLocationAssetsOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	if len(owners) == 0 {
		return ListLocationAssetsOutput{}, fmt.Errorf("%s: no assets could be read: %v", what, warnings)
	}

	var items []cargo.Item
	out := ListLocationAssetsOutput{LocationID: in.LocationID, Warnings: warnings}
	unknown := map[int64]bool{}
	for _, o := range owners {
		volumes := s.enrich(ctx, o.assets)
		before := len(items)
		for _, a := range o.assets {
			v, ok := volumes[a.TypeID]
			if !ok {
				unknown[a.TypeID] = true
			}
			items = append(items, asset.CargoItem(a, v, o.owner))
		}
		lines, totals := cargo.Inventory(items[before:], in.LocationID)
		out.Sources = append(out.Sources, AssetSource{Owner: o.owner, Items: len(lines), Totals: totals})
	}
	out.Items, out.Totals = cargo.Inventory(items, in.LocationID)
	if out.Items == nil {
		out.Items = []cargo.InventoryLine{}
	}
	// A type the local SDE doesn't have has no volume, so it counts as
	// 0 m³; say so rather than under-report the totals silently.
	var missing []int64
	for _, l := range out.Items {
		if unknown[l.TypeID] {
			missing = append(missing, l.TypeID)
			delete(unknown, l.TypeID)
		}
	}
	if len(missing) > 0 {
		out.Warnings = append(out.Warnings, fmt.Sprintf("type IDs %v aren't in the local static data, so their volumes count as 0 m³ in these totals", missing))
	}
	if stations := s.names.StationNames(ctx, []int64{in.LocationID}); stations != nil {
		out.LocationName = stations[in.LocationID]
	}
	// The name and volume lookups drop their errors, so a cancelled one would
	// leave volumes at 0 m³.
	if err := ctx.Err(); err != nil {
		return ListLocationAssetsOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	return out, nil
}

// enrich names each asset's type and returns its volumes, leaving a name empty
// and a volume out for a type the SDE lacks.
func (s *Service) enrich(ctx context.Context, assets []asset.AssetItem) map[int64]universe.TypeVolume {
	ids := make([]int64, len(assets))
	for i, a := range assets {
		ids[i] = a.TypeID
	}
	names := s.types.TypeNames(ctx, ids)
	for i := range assets {
		assets[i].TypeName = names[assets[i].TypeID]
	}
	return s.volumes.TypeVolumes(ctx, ids)
}
