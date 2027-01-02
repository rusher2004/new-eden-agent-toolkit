// Package asset answers questions about what a character or corporation
// owns: the assets themselves, where in space an item sits, an item's custom
// name and a corporation's container access logs. Its operations are exposed
// by the MCP server and the CLI through operation.Operation, and other
// domain packages read assets through its exported functions.
package asset

import (
	"context"
	"fmt"
	"time"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"

	"github.com/rusher2004/new-eden-agent-toolkit/cargo"
	"github.com/rusher2004/new-eden-agent-toolkit/character"
	"github.com/rusher2004/new-eden-agent-toolkit/config"
	"github.com/rusher2004/new-eden-agent-toolkit/operation"
	"github.com/rusher2004/new-eden-agent-toolkit/universe"
)

// MaxPages caps how many pages of assets one owner's listing walks, so a
// planner stops at a bound, however many pages ESI reports.
const MaxPages = 50

// assetsESI is the ESI call ListAssets makes.
type assetsESI interface {
	Assets(ctx context.Context, page int32) ([]esiapi.CharactersCharacterIdAssetsGetInner, int32, error)
}

// assetLocationsESI is the ESI call Locations makes.
type assetLocationsESI interface {
	AssetLocations(ctx context.Context, itemIDs []int64) ([]esiapi.CharactersCharacterIdAssetsLocationsPostInner, error)
}

// assetNamesESI is the ESI call Names makes.
type assetNamesESI interface {
	AssetNames(ctx context.Context, itemIDs []int64) ([]esiapi.CharactersCharacterIdAssetsNamesPostInner, error)
}

// corporationAssetsESI is the ESI call ListCorporationAssets makes.
type corporationAssetsESI interface {
	CorporationAssets(ctx context.Context, corporationID int64, page int32) ([]esiapi.CorporationsCorporationIdAssetsGetInner, int32, error)
}

// corporationAssetLocationsESI is the ESI call CorporationLocations makes.
type corporationAssetLocationsESI interface {
	CorporationAssetLocations(ctx context.Context, corporationID int64, itemIDs []int64) ([]esiapi.CharactersCharacterIdAssetsLocationsPostInner, error)
}

// corporationAssetNamesESI is the ESI call CorporationNames makes.
type corporationAssetNamesESI interface {
	CorporationAssetNames(ctx context.Context, corporationID int64, itemIDs []int64) ([]esiapi.CharactersCharacterIdAssetsNamesPostInner, error)
}

// corporationContainerLogsESI is the ESI call ContainerLogs makes.
type corporationContainerLogsESI interface {
	CorporationContainerLogs(ctx context.Context, corporationID int64, page int32) ([]esiapi.CorporationsCorporationIdContainersLogsGetInner, int32, error)
}

// clientESI is the ESI calls Service makes as a logged-in character.
type clientESI interface {
	assetsESI
	assetLocationsESI
	assetNamesESI
	corporationAssetsESI
	corporationAssetLocationsESI
	corporationAssetNamesESI
	corporationContainerLogsESI
}

// loader is the config call the logged-in check makes. *config.Store
// satisfies it.
type loader interface {
	Load() (config.Config, error)
}

// typeNames resolves type IDs to names for the additive TypeName fields.
type typeNames interface {
	TypeNames(ctx context.Context, ids []int64) map[int64]string
}

// typeVolumes resolves type IDs to volumes for the additive VolumeM3 field.
type typeVolumes interface {
	TypeVolumes(ctx context.Context, ids []int64) map[int64]universe.TypeVolume
}

// Service holds the asset operations.
type Service struct {
	open       func(ctx context.Context, characterID int32) (clientESI, error)
	characters loader
	types      typeNames
	volumes    typeVolumes
}

// New returns a Service. open builds a character's ESI client, store is the
// logged-in character registry, types resolves type names and volumes
// resolves type volumes. It is generic so callers outside the package can pass
// concrete values without naming the unexported interfaces.
func New[C clientESI, L loader, T typeNames, V typeVolumes](
	open func(ctx context.Context, characterID int32) (C, error), store L, types T, volumes V,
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
		characters: store,
		types:      types,
		volumes:    volumes,
	}
}

// Operations wraps each method as an operation.Operation.
func (s *Service) Operations() []operation.Operation {
	return []operation.Operation{
		operation.New("list_assets",
			"List a logged-in EVE Online character's assets.",
			operation.Read, s.List),
		operation.New("get_asset_locations",
			"Resolve a set of a character's asset item IDs into their positions.",
			operation.Read, s.Locations),
		operation.New("get_asset_names",
			"Resolve a set of a character's asset item IDs into their player-assigned custom names.",
			operation.Read, s.Names),
		operation.New("list_corporation_assets",
			"List a corporation's assets, using a logged-in character's roles to authorize.",
			operation.Read, s.ListCorporation),
		operation.New("get_corporation_asset_locations",
			"Resolve a set of a corporation's asset item IDs into their positions.",
			operation.Read, s.CorporationLocations),
		operation.New("get_corporation_asset_names",
			"Resolve a set of a corporation's asset item IDs into their player-assigned custom names.",
			operation.Read, s.CorporationNames),
		operation.New("list_corporation_container_logs",
			"List a corporation's container access logs, using a logged-in character's roles to authorize.",
			operation.Read, s.ContainerLogs),
	}
}

// pageShown is the page number a result reports for the page asked for: ESI
// answers an omitted page with page 1.
func pageShown(page int32) int32 { return max(page, 1) }

// AssetItem is one asset entry, shared by character- and corporation-scoped listings.
type AssetItem struct {
	ItemID          int64  `json:"itemId"`
	TypeID          int64  `json:"typeId"`
	TypeName        string `json:"typeName,omitempty"`
	LocationID      int64  `json:"locationId"`
	LocationType    string `json:"locationType"`
	LocationFlag    string `json:"locationFlag"`
	Quantity        int64  `json:"quantity"`
	IsSingleton     bool   `json:"isSingleton"`
	IsBlueprintCopy *bool  `json:"isBlueprintCopy,omitempty"`
	// VolumeM3 is the stack's volume as it is now, from the SDE: assembled
	// for an assembled item (isSingleton), packaged otherwise.
	VolumeM3 float64 `json:"volumeM3,omitempty" jsonschema:"the whole stack's volume in m³ as it is now: assembled for an assembled item (isSingleton true), packaged otherwise"`
}

// enrich fills in each asset's type name and volume from the SDE, leaving
// either empty for a type the SDE lacks.
func (s *Service) enrich(ctx context.Context, assets []AssetItem) {
	ids := make([]int64, len(assets))
	for i, a := range assets {
		ids[i] = a.TypeID
	}
	names := s.types.TypeNames(ctx, ids)
	volumes := s.volumes.TypeVolumes(ctx, ids)
	for i := range assets {
		assets[i].TypeName = names[assets[i].TypeID]
		if v, ok := volumes[assets[i].TypeID]; ok {
			assets[i].VolumeM3 = CargoItem(assets[i], v, "").StackVolume()
		}
	}
}

// CargoItem pairs an asset with its type's SDE details for cargo/: the
// assembled volume falls back to the packaged one when the SDE has none. The
// planners and the location inventory build cargo items through it.
func CargoItem(a AssetItem, v universe.TypeVolume, owner string) cargo.Item {
	assembled := v.AssembledVolume
	if assembled == 0 {
		assembled = v.PackagedVolume
	}
	return cargo.Item{
		ItemID: a.ItemID, TypeID: a.TypeID, Name: a.TypeName, GroupID: v.GroupID, CategoryID: v.CategoryID,
		LocationID: a.LocationID, Flag: a.LocationFlag, Quantity: a.Quantity, Singleton: a.IsSingleton,
		Volume: assembled, PackagedVolume: v.PackagedVolume, Owner: owner,
	}
}

// TruncatedWarning says an owner's assets were cut off at MaxPages.
func TruncatedWarning(owner string) string {
	return fmt.Sprintf("%s has more than %d pages of assets, so only the first %d were read: items and totals here may be incomplete", owner, MaxPages, MaxPages)
}

// ListAssets reads one page of a character's assets. The planners read a
// character's assets through it too.
func ListAssets(ctx context.Context, client assetsESI, page int32) ([]AssetItem, int32, error) {
	assets, totalPages, err := client.Assets(ctx, page)
	if err != nil {
		return nil, 0, err
	}
	out := make([]AssetItem, len(assets))
	for i, a := range assets {
		out[i] = AssetItem{
			ItemID: a.ItemId, TypeID: a.TypeId, LocationID: a.LocationId,
			LocationType: a.LocationType, LocationFlag: a.LocationFlag,
			Quantity: a.Quantity, IsSingleton: a.IsSingleton, IsBlueprintCopy: a.IsBlueprintCopy,
		}
	}
	return out, totalPages, nil
}

// ListCorporationAssets reads one page of a corporation's assets. The
// planners read a corporation's assets through it too.
func ListCorporationAssets(ctx context.Context, client corporationAssetsESI, corporationID int64, page int32) ([]AssetItem, int32, error) {
	assets, totalPages, err := client.CorporationAssets(ctx, corporationID, page)
	if err != nil {
		return nil, 0, err
	}
	out := make([]AssetItem, len(assets))
	for i, a := range assets {
		out[i] = AssetItem{
			ItemID: a.ItemId, TypeID: a.TypeId, LocationID: a.LocationId,
			LocationType: a.LocationType, LocationFlag: a.LocationFlag,
			Quantity: a.Quantity, IsSingleton: a.IsSingleton, IsBlueprintCopy: a.IsBlueprintCopy,
		}
	}
	return out, totalPages, nil
}

// AllPages walks every page of an owner's assets, up to MaxPages. truncated
// reports that the owner has more pages than that, so the result is missing
// items.
func AllPages(fetch func(page int32) ([]AssetItem, int32, error)) (all []AssetItem, truncated bool, err error) {
	for page := int32(1); ; page++ {
		items, total, err := fetch(page)
		if err != nil {
			return nil, false, err
		}
		all = append(all, items...)
		if page >= total {
			return all, false, nil
		}
		if page >= MaxPages {
			return all, true, nil
		}
	}
}

// --- list_assets ---

// ListInput is list_assets's input.
type ListInput struct {
	CharacterID int32 `json:"characterId" jsonschema:"the character ID to check"`
	Page        int32 `json:"page,omitempty" jsonschema:"page number, 1-indexed; omit for page 1"`
}

// ListOutput is list_assets's result.
type ListOutput struct {
	CharacterID int32       `json:"characterId"`
	Page        int32       `json:"page"`
	TotalPages  int32       `json:"totalPages"`
	Assets      []AssetItem `json:"assets"`
}

// List lists one page of a character's assets.
func (s *Service) List(ctx context.Context, in ListInput) (ListOutput, error) {
	const what = "list assets"
	client, err := character.Open(ctx, s.characters, s.open, in.CharacterID, what)
	if err != nil {
		return ListOutput{}, err
	}
	assets, totalPages, err := ListAssets(ctx, client, in.Page)
	if err != nil {
		return ListOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	s.enrich(ctx, assets)
	return ListOutput{CharacterID: in.CharacterID, Page: pageShown(in.Page), TotalPages: totalPages, Assets: assets}, nil
}

// --- list_corporation_assets ---

// ListCorporationInput is list_corporation_assets's input.
type ListCorporationInput struct {
	CharacterID   int32 `json:"characterId" jsonschema:"the character ID to check"`
	CorporationID int64 `json:"corporationId" jsonschema:"the corporation ID to look up"`
	Page          int32 `json:"page,omitempty" jsonschema:"page number, 1-indexed; omit for page 1"`
}

// ListCorporationOutput is list_corporation_assets's result.
type ListCorporationOutput struct {
	CharacterID   int32       `json:"characterId"`
	CorporationID int64       `json:"corporationId"`
	Page          int32       `json:"page"`
	TotalPages    int32       `json:"totalPages"`
	Assets        []AssetItem `json:"assets"`
}

// ListCorporation lists one page of a corporation's assets.
func (s *Service) ListCorporation(ctx context.Context, in ListCorporationInput) (ListCorporationOutput, error) {
	const what = "list corporation assets"
	client, err := character.Open(ctx, s.characters, s.open, in.CharacterID, what)
	if err != nil {
		return ListCorporationOutput{}, err
	}
	assets, totalPages, err := ListCorporationAssets(ctx, client, in.CorporationID, in.Page)
	if err != nil {
		return ListCorporationOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	s.enrich(ctx, assets)
	return ListCorporationOutput{CharacterID: in.CharacterID, CorporationID: in.CorporationID, Page: pageShown(in.Page), TotalPages: totalPages, Assets: assets}, nil
}

// --- get_asset_locations, get_corporation_asset_locations ---

// AssetLocation is one resolved item's position.
type AssetLocation struct {
	ItemID int64   `json:"itemId"`
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Z      float64 `json:"z"`
}

func locationsFrom(locs []esiapi.CharactersCharacterIdAssetsLocationsPostInner) []AssetLocation {
	out := make([]AssetLocation, len(locs))
	for i, l := range locs {
		out[i] = AssetLocation{ItemID: l.ItemId, X: l.Position.X, Y: l.Position.Y, Z: l.Position.Z}
	}
	return out
}

// LocationsInput is get_asset_locations's input.
type LocationsInput struct {
	CharacterID int32   `json:"characterId" jsonschema:"the character ID to check"`
	ItemIDs     []int64 `json:"itemIds" jsonschema:"item IDs to resolve, from {{op list_assets}}"`
}

// LocationsOutput is get_asset_locations's result.
type LocationsOutput struct {
	CharacterID int32           `json:"characterId"`
	Locations   []AssetLocation `json:"locations"`
}

// Locations resolves a character's item IDs into positions.
func (s *Service) Locations(ctx context.Context, in LocationsInput) (LocationsOutput, error) {
	const what = "get asset locations"
	client, err := character.Open(ctx, s.characters, s.open, in.CharacterID, what)
	if err != nil {
		return LocationsOutput{}, err
	}
	locs, err := client.AssetLocations(ctx, in.ItemIDs)
	if err != nil {
		return LocationsOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	return LocationsOutput{CharacterID: in.CharacterID, Locations: locationsFrom(locs)}, nil
}

// CorporationLocationsInput is get_corporation_asset_locations's input.
type CorporationLocationsInput struct {
	CharacterID   int32   `json:"characterId" jsonschema:"the character ID to check"`
	CorporationID int64   `json:"corporationId" jsonschema:"the corporation ID to look up"`
	ItemIDs       []int64 `json:"itemIds" jsonschema:"item IDs to resolve, from {{op list_corporation_assets}}"`
}

// CorporationLocationsOutput is get_corporation_asset_locations's result.
type CorporationLocationsOutput struct {
	CharacterID   int32           `json:"characterId"`
	CorporationID int64           `json:"corporationId"`
	Locations     []AssetLocation `json:"locations"`
}

// CorporationLocations resolves a corporation's item IDs into positions.
func (s *Service) CorporationLocations(ctx context.Context, in CorporationLocationsInput) (CorporationLocationsOutput, error) {
	const what = "get corporation asset locations"
	client, err := character.Open(ctx, s.characters, s.open, in.CharacterID, what)
	if err != nil {
		return CorporationLocationsOutput{}, err
	}
	locs, err := client.CorporationAssetLocations(ctx, in.CorporationID, in.ItemIDs)
	if err != nil {
		return CorporationLocationsOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	return CorporationLocationsOutput{CharacterID: in.CharacterID, CorporationID: in.CorporationID, Locations: locationsFrom(locs)}, nil
}

// --- get_asset_names, get_corporation_asset_names ---

// AssetName is one item's player-assigned custom name.
type AssetName struct {
	ItemID int64  `json:"itemId"`
	Name   string `json:"name"`
}

func namesFrom(names []esiapi.CharactersCharacterIdAssetsNamesPostInner) []AssetName {
	out := make([]AssetName, len(names))
	for i, n := range names {
		out[i] = AssetName{ItemID: n.ItemId, Name: n.Name}
	}
	return out
}

// ReadNames reads the custom names of a character's items. The planners name
// a character's ships and containers through it too.
func ReadNames(ctx context.Context, client assetNamesESI, itemIDs []int64) ([]AssetName, error) {
	names, err := client.AssetNames(ctx, itemIDs)
	if err != nil {
		return nil, err
	}
	return namesFrom(names), nil
}

// ReadCorporationNames reads the custom names of a corporation's items. The
// planners name a corporation's containers through it too.
func ReadCorporationNames(ctx context.Context, client corporationAssetNamesESI, corporationID int64, itemIDs []int64) ([]AssetName, error) {
	names, err := client.CorporationAssetNames(ctx, corporationID, itemIDs)
	if err != nil {
		return nil, err
	}
	return namesFrom(names), nil
}

// NamesInput is get_asset_names's input.
type NamesInput struct {
	CharacterID int32   `json:"characterId" jsonschema:"the character ID to check"`
	ItemIDs     []int64 `json:"itemIds" jsonschema:"item IDs to resolve, from {{op list_assets}}"`
}

// NamesOutput is get_asset_names's result.
type NamesOutput struct {
	CharacterID int32       `json:"characterId"`
	Names       []AssetName `json:"names"`
}

// Names resolves a character's item IDs into custom names.
func (s *Service) Names(ctx context.Context, in NamesInput) (NamesOutput, error) {
	const what = "get asset names"
	client, err := character.Open(ctx, s.characters, s.open, in.CharacterID, what)
	if err != nil {
		return NamesOutput{}, err
	}
	names, err := ReadNames(ctx, client, in.ItemIDs)
	if err != nil {
		return NamesOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	return NamesOutput{CharacterID: in.CharacterID, Names: names}, nil
}

// CorporationNamesInput is get_corporation_asset_names's input.
type CorporationNamesInput struct {
	CharacterID   int32   `json:"characterId" jsonschema:"the character ID to check"`
	CorporationID int64   `json:"corporationId" jsonschema:"the corporation ID to look up"`
	ItemIDs       []int64 `json:"itemIds" jsonschema:"item IDs to resolve, from {{op list_corporation_assets}}"`
}

// CorporationNamesOutput is get_corporation_asset_names's result.
type CorporationNamesOutput struct {
	CharacterID   int32       `json:"characterId"`
	CorporationID int64       `json:"corporationId"`
	Names         []AssetName `json:"names"`
}

// CorporationNames resolves a corporation's item IDs into custom names.
func (s *Service) CorporationNames(ctx context.Context, in CorporationNamesInput) (CorporationNamesOutput, error) {
	const what = "get corporation asset names"
	client, err := character.Open(ctx, s.characters, s.open, in.CharacterID, what)
	if err != nil {
		return CorporationNamesOutput{}, err
	}
	names, err := ReadCorporationNames(ctx, client, in.CorporationID, in.ItemIDs)
	if err != nil {
		return CorporationNamesOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	return CorporationNamesOutput{CharacterID: in.CharacterID, CorporationID: in.CorporationID, Names: names}, nil
}

// --- list_corporation_container_logs ---

// ContainerLog is one entry of a corporation's container access log.
type ContainerLog struct {
	Action            string    `json:"action"`
	CharacterID       int64     `json:"characterId"`
	ContainerID       int64     `json:"containerId"`
	ContainerTypeID   int64     `json:"containerTypeId"`
	ContainerTypeName string    `json:"containerTypeName,omitempty"`
	LocationFlag      string    `json:"locationFlag"`
	LocationID        int64     `json:"locationId"`
	LoggedAt          time.Time `json:"loggedAt"`
	NewConfigBitmask  *int64    `json:"newConfigBitmask,omitempty"`
	OldConfigBitmask  *int64    `json:"oldConfigBitmask,omitempty"`
	PasswordType      *string   `json:"passwordType,omitempty"`
	Quantity          *int64    `json:"quantity,omitempty"`
	TypeID            *int64    `json:"typeId,omitempty"`
	TypeName          string    `json:"typeName,omitempty"`
}

// ContainerLogsInput is list_corporation_container_logs's input.
type ContainerLogsInput struct {
	CharacterID   int32 `json:"characterId" jsonschema:"the character ID to check"`
	CorporationID int64 `json:"corporationId" jsonschema:"the corporation ID to look up"`
	Page          int32 `json:"page,omitempty" jsonschema:"page number, 1-indexed; omit for page 1"`
}

// ContainerLogsOutput is list_corporation_container_logs's result.
type ContainerLogsOutput struct {
	CharacterID   int32          `json:"characterId"`
	CorporationID int64          `json:"corporationId"`
	Page          int32          `json:"page"`
	TotalPages    int32          `json:"totalPages"`
	Logs          []ContainerLog `json:"logs"`
}

// ContainerLogs lists one page of a corporation's container access logs.
func (s *Service) ContainerLogs(ctx context.Context, in ContainerLogsInput) (ContainerLogsOutput, error) {
	const what = "list corporation container logs"
	client, err := character.Open(ctx, s.characters, s.open, in.CharacterID, what)
	if err != nil {
		return ContainerLogsOutput{}, err
	}
	raw, totalPages, err := client.CorporationContainerLogs(ctx, in.CorporationID, in.Page)
	if err != nil {
		return ContainerLogsOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	logs := make([]ContainerLog, len(raw))
	var ids []int64
	for i, l := range raw {
		logs[i] = ContainerLog{
			Action: l.Action, CharacterID: l.CharacterId, ContainerID: l.ContainerId, ContainerTypeID: l.ContainerTypeId,
			LocationFlag: l.LocationFlag, LocationID: l.LocationId, LoggedAt: l.LoggedAt,
			NewConfigBitmask: l.NewConfigBitmask, OldConfigBitmask: l.OldConfigBitmask,
			PasswordType: l.PasswordType, Quantity: l.Quantity, TypeID: l.TypeId,
		}
		ids = append(ids, l.ContainerTypeId)
		if l.TypeId != nil {
			ids = append(ids, *l.TypeId)
		}
	}
	names := s.types.TypeNames(ctx, ids)
	for i := range logs {
		logs[i].ContainerTypeName = names[logs[i].ContainerTypeID]
		if logs[i].TypeID != nil {
			logs[i].TypeName = names[*logs[i].TypeID]
		}
	}
	return ContainerLogsOutput{CharacterID: in.CharacterID, CorporationID: in.CorporationID, Page: pageShown(in.Page), TotalPages: totalPages, Logs: logs}, nil
}
