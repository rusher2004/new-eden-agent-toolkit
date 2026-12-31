package mcp

import (
	"context"
	"fmt"
	"slices"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/rusher2004/new-eden-agent-toolkit/asset"
	"github.com/rusher2004/new-eden-agent-toolkit/cargo"
	"github.com/rusher2004/new-eden-agent-toolkit/sde"
)

// maxAssetPages caps how many pages of assets one owner's listing walks, so
// a very large corporation can't turn one call into hundreds of requests.
const maxAssetPages = asset.MaxPages

// assetsESI is the ESI call that reads a character's assets; the planner
// family reads them through it.
type assetsESI interface {
	Assets(ctx context.Context, page int32) ([]esiapi.CharactersCharacterIdAssetsGetInner, int32, error)
}

// corporationAssetsESI is the ESI call that reads a corporation's assets; the
// planner family reads them through it.
type corporationAssetsESI interface {
	CorporationAssets(ctx context.Context, corporationID int64, page int32) ([]esiapi.CorporationsCorporationIdAssetsGetInner, int32, error)
}

// cargoItem pairs an asset with its type's SDE details for cargo/.
func cargoItem(a asset.AssetItem, b sde.TypeBasic, owner string) cargo.Item {
	assembled := b.AssembledVolume
	if assembled == 0 {
		assembled = b.Volume
	}
	return cargo.Item{
		ItemID: a.ItemID, TypeID: a.TypeID, Name: a.TypeName, GroupID: b.GroupID, CategoryID: b.CategoryID,
		LocationID: a.LocationID, Flag: a.LocationFlag, Quantity: a.Quantity, Singleton: a.IsSingleton,
		Volume: assembled, PackagedVolume: b.Volume, Owner: owner,
	}
}

// assetEnrichCache is the SDE lookups enrichAssets makes: each type's name and
// volume.
type assetEnrichCache interface {
	typeNameCache
	typeBasicsCache
}

// enrichAssets fills in each asset's type name and volume from the SDE.
func enrichAssets(ctx context.Context, sdeStore assetEnrichCache, userAgent string, assets []asset.AssetItem) map[int64]sde.TypeBasic {
	ids := make([]int64, len(assets))
	for i, a := range assets {
		ids[i] = a.TypeID
	}
	names := resolveTypeNames(ctx, sdeStore, userAgent, ids)
	basics := resolveTypeBasics(ctx, sdeStore, userAgent, ids)
	for i := range assets {
		assets[i].TypeName = names[assets[i].TypeID]
		if b, ok := basics[assets[i].TypeID]; ok {
			assets[i].VolumeM3 = cargoItem(assets[i], b, "").StackVolume()
		}
	}
	return basics
}

// ListLocationAssetsInput is list_location_assets' input.
type ListLocationAssetsInput struct {
	LocationID             int64   `json:"locationId" jsonschema:"the NPC station or Upwell structure ID"`
	CharacterIDs           []int32 `json:"characterIds,omitempty" jsonschema:"whose assets to include; omit for every logged-in character"`
	CorporationID          int64   `json:"corporationId,omitempty" jsonschema:"also include this corporation's assets there"`
	CorporationCharacterID int32   `json:"corporationCharacterId,omitempty" jsonschema:"the logged-in character whose corporation roles read corporationId's assets; required with corporationId"`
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

// truncatedWarning says an owner's assets were cut off at maxAssetPages.
func truncatedWarning(owner string) string {
	return fmt.Sprintf("%s has more than %d pages of assets, so only the first %d were read: items and totals here may be incomplete", owner, maxAssetPages, maxAssetPages)
}

// locationAssetsESI is the ESI calls list_location_assets makes: a
// character's and a corporation's assets.
type locationAssetsESI interface {
	assetsESI
	corporationAssetsESI
}

// locationAssetsSDE is the SDE lookups list_location_assets makes: each
// asset's type and the station's name.
type locationAssetsSDE interface {
	assetEnrichCache
	stationNameCache
}

// AddListLocationAssets registers list_location_assets. open builds the ESI client; any client with
// the methods this tool calls will do.
func AddListLocationAssets[C locationAssetsESI](s *mcpsdk.Server, userAgent string, open func(ctx context.Context, characterID int32) (C, error), store configLoader, sdeStore locationAssetsSDE) {
	mcpsdk.AddTool(s, &mcpsdk.Tool{
		Name:        "list_location_assets",
		Description: "List everything the user owns at one NPC station or Upwell structure, across every logged-in character (and a corporation's hangars, through a character with the roles), in one call instead of paging list_assets. Items are listed in tree order with what's inside each container and ship, and every volume comes worked out: each stack's volume as it is now, assembled ships' assembled and repackaged volumes, what comes out of each ship to repackage it, and the rigs that repackaging destroys. Totals give the volume to move with ships repackaged or carried assembled, overall and per owner in sources: items in one character's personal hangar can only be hauled by another pilot once its owner gives them over with an item exchange contract. Use it whenever a plan moves things out of a station or structure.",
	}, listLocationAssetsHandler(userAgent, open, store, sdeStore))
}

func listLocationAssetsHandler[C locationAssetsESI](userAgent string, open func(ctx context.Context, characterID int32) (C, error), store configLoader, sdeStore locationAssetsSDE) mcpsdk.ToolHandlerFor[ListLocationAssetsInput, ListLocationAssetsOutput] {
	return func(ctx context.Context, _ *mcpsdk.CallToolRequest, in ListLocationAssetsInput) (*mcpsdk.CallToolResult, ListLocationAssetsOutput, error) {
		if in.LocationID == 0 {
			return nil, ListLocationAssetsOutput{}, fmt.Errorf("list location assets: locationId is required")
		}
		if (in.CorporationID == 0) != (in.CorporationCharacterID == 0) {
			return nil, ListLocationAssetsOutput{}, fmt.Errorf("list location assets: corporationId and corporationCharacterId go together")
		}
		cfg, err := store.Load()
		if err != nil {
			return nil, ListLocationAssetsOutput{}, fmt.Errorf("load config: %w", err)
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
		for _, id := range append(append([]int32(nil), chars...), in.CorporationCharacterID) {
			if _, ok := cfg.Character(id); id != 0 && !ok {
				return nil, ListLocationAssetsOutput{}, fmt.Errorf("list location assets for character %d: %w", id, ErrCharacterNotFound)
			}
		}
		ua := userAgent

		type owned struct {
			owner  string
			assets []asset.AssetItem
		}
		var owners []owned
		var warnings []string
		for _, id := range chars {
			c, _ := cfg.Character(id)
			client, err := open(ctx, id)
			if err != nil {
				warnings = append(warnings, fmt.Sprintf("couldn't read %s's assets: %v", c.Name, err))
				continue
			}
			assets, truncated, err := asset.AllPages(func(page int32) ([]asset.AssetItem, int32, error) {
				return asset.ListAssets(ctx, client, page)
			})
			if err != nil {
				warnings = append(warnings, fmt.Sprintf("couldn't read %s's assets: %v", c.Name, err))
				continue
			}
			if truncated {
				warnings = append(warnings, truncatedWarning(c.Name))
			}
			owners = append(owners, owned{c.Name, assets})
		}
		if in.CorporationID != 0 {
			var assets []asset.AssetItem
			var truncated bool
			client, err := open(ctx, in.CorporationCharacterID)
			if err == nil {
				assets, truncated, err = asset.AllPages(func(page int32) ([]asset.AssetItem, int32, error) {
					return asset.ListCorporationAssets(ctx, client, in.CorporationID, page)
				})
			}
			if err != nil {
				warnings = append(warnings, fmt.Sprintf("couldn't read corporation %d's assets: %v", in.CorporationID, err))
			} else {
				if truncated {
					warnings = append(warnings, truncatedWarning(fmt.Sprintf("corporation %d", in.CorporationID)))
				}
				owners = append(owners, owned{fmt.Sprintf("corporation %d", in.CorporationID), assets})
			}
		}
		if len(owners) == 0 {
			return nil, ListLocationAssetsOutput{}, fmt.Errorf("list location assets: no assets could be read: %v", warnings)
		}

		var items []cargo.Item
		out := ListLocationAssetsOutput{LocationID: in.LocationID, Warnings: warnings}
		unknown := map[int64]bool{}
		for _, o := range owners {
			basics := enrichAssets(ctx, sdeStore, ua, o.assets)
			before := len(items)
			for _, a := range o.assets {
				b, ok := basics[a.TypeID]
				if !ok {
					unknown[a.TypeID] = true
				}
				items = append(items, cargoItem(a, b, o.owner))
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
		if names := resolveStationNames(ctx, sdeStore, ua, []int64{in.LocationID}); names != nil {
			out.LocationName = names[in.LocationID]
		}
		return nil, out, nil
	}
}
