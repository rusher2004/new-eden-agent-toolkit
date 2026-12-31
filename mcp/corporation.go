package mcp

import (
	"context"
	"fmt"
	"time"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// corporationStructureNameCache is the SDE reads list_corporation_structures
// names its types and systems with.
type corporationStructureNameCache interface {
	typeNameCache
	systemNameCache
}

// corporationStarbaseNameCache is the SDE reads list_corporation_starbases names
// its types, systems and moons with.
type corporationStarbaseNameCache interface {
	typeNameCache
	systemNameCache
	moonNameCache
}

// --- list_corporation_blueprints (private, paginated) ---

type CorporationBlueprint struct {
	ItemID             int64  `json:"itemId"`
	LocationFlag       string `json:"locationFlag"`
	LocationID         int64  `json:"locationId"`
	MaterialEfficiency int64  `json:"materialEfficiency"`
	Quantity           int64  `json:"quantity"`
	Runs               int64  `json:"runs"`
	TimeEfficiency     int64  `json:"timeEfficiency"`
	TypeID             int64  `json:"typeId"`
	TypeName           string `json:"typeName,omitempty"`
}

// corporationBlueprintsESI is the ESI call list_corporation_blueprints
// makes; the planner family reads blueprints through it too.
type corporationBlueprintsESI interface {
	CorporationBlueprints(ctx context.Context, corporationID int64, page int32) ([]esiapi.CorporationsCorporationIdBlueprintsGetInner, int32, error)
}

func listCorporationBlueprints(ctx context.Context, client corporationBlueprintsESI, corporationID int64, page int32) ([]CorporationBlueprint, int32, error) {
	bps, totalPages, err := client.CorporationBlueprints(ctx, corporationID, page)
	if err != nil {
		return nil, 0, err
	}
	out := make([]CorporationBlueprint, len(bps))
	for i, b := range bps {
		out[i] = CorporationBlueprint{
			ItemID: b.ItemId, LocationFlag: b.LocationFlag, LocationID: b.LocationId,
			MaterialEfficiency: b.MaterialEfficiency, Quantity: b.Quantity, Runs: b.Runs,
			TimeEfficiency: b.TimeEfficiency, TypeID: b.TypeId,
		}
	}
	return out, totalPages, nil
}

type ListCorporationBlueprintsInput struct {
	CharacterID   int32 `json:"characterId" jsonschema:"the character ID to check"`
	CorporationID int64 `json:"corporationId" jsonschema:"the corporation ID to look up"`
	Page          int32 `json:"page,omitempty" jsonschema:"page number, 1-indexed; omit for page 1"`
}
type ListCorporationBlueprintsOutput struct {
	CharacterID   int32                  `json:"characterId"`
	CorporationID int64                  `json:"corporationId"`
	Page          int32                  `json:"page"`
	TotalPages    int32                  `json:"totalPages"`
	Blueprints    []CorporationBlueprint `json:"blueprints"`
}

// AddListCorporationBlueprints registers list_corporation_blueprints. open builds the ESI client; any client with
// the methods this tool calls will do.
func AddListCorporationBlueprints[C corporationBlueprintsESI](s *mcpsdk.Server, userAgent string, open func(ctx context.Context, characterID int32) (C, error), store configLoader, sdeStore typeNameCache) {
	mcpsdk.AddTool(s, &mcpsdk.Tool{
		Name:        "list_corporation_blueprints",
		Description: "List a corporation's blueprints, using a logged-in character's roles to authorize.",
	}, listCorporationBlueprintsHandler(userAgent, open, store, sdeStore))
}

func listCorporationBlueprintsHandler[C corporationBlueprintsESI](userAgent string, open func(ctx context.Context, characterID int32) (C, error), store configLoader, sdeStore typeNameCache) mcpsdk.ToolHandlerFor[ListCorporationBlueprintsInput, ListCorporationBlueprintsOutput] {
	return func(ctx context.Context, _ *mcpsdk.CallToolRequest, in ListCorporationBlueprintsInput) (*mcpsdk.CallToolResult, ListCorporationBlueprintsOutput, error) {
		found, err := characterExists(store, in.CharacterID)
		if err != nil {
			return nil, ListCorporationBlueprintsOutput{}, err
		}
		if !found {
			return nil, ListCorporationBlueprintsOutput{}, fmt.Errorf("list corporation blueprints for character %d: %w", in.CharacterID, ErrCharacterNotFound)
		}
		client, err := open(ctx, in.CharacterID)
		if err != nil {
			return nil, ListCorporationBlueprintsOutput{}, fmt.Errorf("list corporation blueprints: %w", err)
		}
		bps, totalPages, err := listCorporationBlueprints(ctx, client, in.CorporationID, in.Page)
		if err != nil {
			return nil, ListCorporationBlueprintsOutput{}, fmt.Errorf("list corporation blueprints: %w", err)
		}
		ids := make([]int64, len(bps))
		for i := range bps {
			ids[i] = bps[i].TypeID
		}
		names := resolveTypeNames(ctx, sdeStore, userAgent, ids)
		for i := range bps {
			bps[i].TypeName = names[bps[i].TypeID]
		}
		page := in.Page
		if page <= 0 {
			page = 1
		}
		return nil, ListCorporationBlueprintsOutput{CharacterID: in.CharacterID, CorporationID: in.CorporationID, Page: page, TotalPages: totalPages, Blueprints: bps}, nil
	}
}

// --- list_corporation_container_logs (private, paginated) ---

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

// corporationContainerLogsESI is the ESI call list_corporation_container_logs makes.
type corporationContainerLogsESI interface {
	CorporationContainerLogs(ctx context.Context, corporationID int64, page int32) ([]esiapi.CorporationsCorporationIdContainersLogsGetInner, int32, error)
}

func listCorporationContainerLogs(ctx context.Context, client corporationContainerLogsESI, corporationID int64, page int32) ([]ContainerLog, int32, error) {
	logs, totalPages, err := client.CorporationContainerLogs(ctx, corporationID, page)
	if err != nil {
		return nil, 0, err
	}
	out := make([]ContainerLog, len(logs))
	for i, l := range logs {
		out[i] = ContainerLog{
			Action: l.Action, CharacterID: l.CharacterId, ContainerID: l.ContainerId, ContainerTypeID: l.ContainerTypeId,
			LocationFlag: l.LocationFlag, LocationID: l.LocationId, LoggedAt: l.LoggedAt,
			NewConfigBitmask: l.NewConfigBitmask, OldConfigBitmask: l.OldConfigBitmask,
			PasswordType: l.PasswordType, Quantity: l.Quantity, TypeID: l.TypeId,
		}
	}
	return out, totalPages, nil
}

type ListCorporationContainerLogsInput struct {
	CharacterID   int32 `json:"characterId" jsonschema:"the character ID to check"`
	CorporationID int64 `json:"corporationId" jsonschema:"the corporation ID to look up"`
	Page          int32 `json:"page,omitempty" jsonschema:"page number, 1-indexed; omit for page 1"`
}
type ListCorporationContainerLogsOutput struct {
	CharacterID   int32          `json:"characterId"`
	CorporationID int64          `json:"corporationId"`
	Page          int32          `json:"page"`
	TotalPages    int32          `json:"totalPages"`
	Logs          []ContainerLog `json:"logs"`
}

// AddListCorporationContainerLogs registers list_corporation_container_logs. open builds the ESI client; any client with
// the methods this tool calls will do.
func AddListCorporationContainerLogs[C corporationContainerLogsESI](s *mcpsdk.Server, userAgent string, open func(ctx context.Context, characterID int32) (C, error), store configLoader, sdeStore typeNameCache) {
	mcpsdk.AddTool(s, &mcpsdk.Tool{
		Name:        "list_corporation_container_logs",
		Description: "List a corporation's container access logs, using a logged-in character's roles to authorize.",
	}, listCorporationContainerLogsHandler(userAgent, open, store, sdeStore))
}

func listCorporationContainerLogsHandler[C corporationContainerLogsESI](userAgent string, open func(ctx context.Context, characterID int32) (C, error), store configLoader, sdeStore typeNameCache) mcpsdk.ToolHandlerFor[ListCorporationContainerLogsInput, ListCorporationContainerLogsOutput] {
	return func(ctx context.Context, _ *mcpsdk.CallToolRequest, in ListCorporationContainerLogsInput) (*mcpsdk.CallToolResult, ListCorporationContainerLogsOutput, error) {
		found, err := characterExists(store, in.CharacterID)
		if err != nil {
			return nil, ListCorporationContainerLogsOutput{}, err
		}
		if !found {
			return nil, ListCorporationContainerLogsOutput{}, fmt.Errorf("list corporation container logs for character %d: %w", in.CharacterID, ErrCharacterNotFound)
		}
		client, err := open(ctx, in.CharacterID)
		if err != nil {
			return nil, ListCorporationContainerLogsOutput{}, fmt.Errorf("list corporation container logs: %w", err)
		}
		logs, totalPages, err := listCorporationContainerLogs(ctx, client, in.CorporationID, in.Page)
		if err != nil {
			return nil, ListCorporationContainerLogsOutput{}, fmt.Errorf("list corporation container logs: %w", err)
		}
		var ids []int64
		for i := range logs {
			ids = append(ids, logs[i].ContainerTypeID)
			if logs[i].TypeID != nil {
				ids = append(ids, *logs[i].TypeID)
			}
		}
		names := resolveTypeNames(ctx, sdeStore, userAgent, ids)
		for i := range logs {
			logs[i].ContainerTypeName = names[logs[i].ContainerTypeID]
			if logs[i].TypeID != nil {
				logs[i].TypeName = names[*logs[i].TypeID]
			}
		}
		page := in.Page
		if page <= 0 {
			page = 1
		}
		return nil, ListCorporationContainerLogsOutput{CharacterID: in.CharacterID, CorporationID: in.CorporationID, Page: page, TotalPages: totalPages, Logs: logs}, nil
	}
}

// --- list_corporation_starbases (private, paginated) ---

type Starbase struct {
	MoonID          *int64     `json:"moonId,omitempty"`
	MoonName        string     `json:"moonName,omitempty"`
	OnlinedSince    *time.Time `json:"onlinedSince,omitempty"`
	ReinforcedUntil *time.Time `json:"reinforcedUntil,omitempty"`
	StarbaseID      int64      `json:"starbaseId"`
	State           *string    `json:"state,omitempty"`
	SystemID        int64      `json:"systemId"`
	SystemName      string     `json:"systemName,omitempty"`
	TypeID          int64      `json:"typeId"`
	TypeName        string     `json:"typeName,omitempty"`
	UnanchorAt      *time.Time `json:"unanchorAt,omitempty"`
}

// corporationStarbasesESI is the ESI call list_corporation_starbases makes.
type corporationStarbasesESI interface {
	CorporationStarbases(ctx context.Context, corporationID int64, page int32) ([]esiapi.CorporationsCorporationIdStarbasesGetInner, int32, error)
}

func listCorporationStarbases(ctx context.Context, client corporationStarbasesESI, corporationID int64, page int32) ([]Starbase, int32, error) {
	starbases, totalPages, err := client.CorporationStarbases(ctx, corporationID, page)
	if err != nil {
		return nil, 0, err
	}
	out := make([]Starbase, len(starbases))
	for i, s := range starbases {
		out[i] = Starbase{
			MoonID: s.MoonId, OnlinedSince: s.OnlinedSince, ReinforcedUntil: s.ReinforcedUntil,
			StarbaseID: s.StarbaseId, State: s.State, SystemID: s.SystemId, TypeID: s.TypeId, UnanchorAt: s.UnanchorAt,
		}
	}
	return out, totalPages, nil
}

type ListCorporationStarbasesInput struct {
	CharacterID   int32 `json:"characterId" jsonschema:"the character ID to check"`
	CorporationID int64 `json:"corporationId" jsonschema:"the corporation ID to look up"`
	Page          int32 `json:"page,omitempty" jsonschema:"page number, 1-indexed; omit for page 1"`
}
type ListCorporationStarbasesOutput struct {
	CharacterID   int32      `json:"characterId"`
	CorporationID int64      `json:"corporationId"`
	Page          int32      `json:"page"`
	TotalPages    int32      `json:"totalPages"`
	Starbases     []Starbase `json:"starbases"`
}

// AddListCorporationStarbases registers list_corporation_starbases. open builds the ESI client; any client with
// the methods this tool calls will do.
func AddListCorporationStarbases[C corporationStarbasesESI](s *mcpsdk.Server, userAgent string, open func(ctx context.Context, characterID int32) (C, error), store configLoader, sdeStore corporationStarbaseNameCache) {
	mcpsdk.AddTool(s, &mcpsdk.Tool{
		Name:        "list_corporation_starbases",
		Description: "List a corporation's starbases (POSes), using a logged-in character's roles to authorize.",
	}, listCorporationStarbasesHandler(userAgent, open, store, sdeStore))
}

func listCorporationStarbasesHandler[C corporationStarbasesESI](userAgent string, open func(ctx context.Context, characterID int32) (C, error), store configLoader, sdeStore corporationStarbaseNameCache) mcpsdk.ToolHandlerFor[ListCorporationStarbasesInput, ListCorporationStarbasesOutput] {
	return func(ctx context.Context, _ *mcpsdk.CallToolRequest, in ListCorporationStarbasesInput) (*mcpsdk.CallToolResult, ListCorporationStarbasesOutput, error) {
		found, err := characterExists(store, in.CharacterID)
		if err != nil {
			return nil, ListCorporationStarbasesOutput{}, err
		}
		if !found {
			return nil, ListCorporationStarbasesOutput{}, fmt.Errorf("list corporation starbases for character %d: %w", in.CharacterID, ErrCharacterNotFound)
		}
		client, err := open(ctx, in.CharacterID)
		if err != nil {
			return nil, ListCorporationStarbasesOutput{}, fmt.Errorf("list corporation starbases: %w", err)
		}
		starbases, totalPages, err := listCorporationStarbases(ctx, client, in.CorporationID, in.Page)
		if err != nil {
			return nil, ListCorporationStarbasesOutput{}, fmt.Errorf("list corporation starbases: %w", err)
		}
		ids := make([]int64, len(starbases))
		for i := range starbases {
			ids[i] = starbases[i].TypeID
		}
		names := resolveTypeNames(ctx, sdeStore, userAgent, ids)
		for i := range starbases {
			starbases[i].TypeName = names[starbases[i].TypeID]
		}
		systemIDs := make([]int64, len(starbases))
		var moonIDs []int64
		for i, s := range starbases {
			systemIDs[i] = s.SystemID
			if s.MoonID != nil {
				moonIDs = append(moonIDs, *s.MoonID)
			}
		}
		systemNames := resolveSystemNames(ctx, sdeStore, userAgent, systemIDs)
		moonNames := resolveMoonNames(ctx, sdeStore, userAgent, moonIDs)
		for i := range starbases {
			starbases[i].SystemName = systemNames[starbases[i].SystemID]
			if starbases[i].MoonID != nil {
				starbases[i].MoonName = moonNames[*starbases[i].MoonID]
			}
		}
		page := in.Page
		if page <= 0 {
			page = 1
		}
		return nil, ListCorporationStarbasesOutput{CharacterID: in.CharacterID, CorporationID: in.CorporationID, Page: page, TotalPages: totalPages, Starbases: starbases}, nil
	}
}

// --- get_corporation_starbase (private, not paginated; requires systemId) ---

type StarbaseFuel struct {
	Quantity int64  `json:"quantity"`
	TypeID   int64  `json:"typeId"`
	TypeName string `json:"typeName,omitempty"`
}

type StarbaseDetail struct {
	AllowAllianceMembers                bool           `json:"allowAllianceMembers"`
	AllowCorporationMembers             bool           `json:"allowCorporationMembers"`
	Anchor                              string         `json:"anchor"`
	AttackIfAtWar                       bool           `json:"attackIfAtWar"`
	AttackIfOtherSecurityStatusDropping bool           `json:"attackIfOtherSecurityStatusDropping"`
	AttackSecurityStatusThreshold       *float64       `json:"attackSecurityStatusThreshold,omitempty"`
	AttackStandingThreshold             *float64       `json:"attackStandingThreshold,omitempty"`
	FuelBayTake                         string         `json:"fuelBayTake"`
	FuelBayView                         string         `json:"fuelBayView"`
	Fuels                               []StarbaseFuel `json:"fuels,omitempty"`
	Offline                             string         `json:"offline"`
	Online                              string         `json:"online"`
	Unanchor                            string         `json:"unanchor"`
	UseAllianceStandings                bool           `json:"useAllianceStandings"`
}

// corporationStarbaseESI is the ESI call get_corporation_starbase makes.
type corporationStarbaseESI interface {
	CorporationStarbaseDetail(ctx context.Context, corporationID int64, starbaseID int64, systemID int64) (*esiapi.CorporationsCorporationIdStarbasesStarbaseIdGet, error)
}

func getCorporationStarbase(ctx context.Context, client corporationStarbaseESI, corporationID int64, starbaseID int64, systemID int64) (StarbaseDetail, error) {
	detail, err := client.CorporationStarbaseDetail(ctx, corporationID, starbaseID, systemID)
	if err != nil {
		return StarbaseDetail{}, err
	}
	fuels := make([]StarbaseFuel, len(detail.Fuels))
	for i, f := range detail.Fuels {
		fuels[i] = StarbaseFuel{Quantity: f.Quantity, TypeID: f.TypeId}
	}
	return StarbaseDetail{
		AllowAllianceMembers: detail.AllowAllianceMembers, AllowCorporationMembers: detail.AllowCorporationMembers,
		Anchor: detail.Anchor, AttackIfAtWar: detail.AttackIfAtWar, AttackIfOtherSecurityStatusDropping: detail.AttackIfOtherSecurityStatusDropping,
		AttackSecurityStatusThreshold: detail.AttackSecurityStatusThreshold, AttackStandingThreshold: detail.AttackStandingThreshold,
		FuelBayTake: detail.FuelBayTake, FuelBayView: detail.FuelBayView, Fuels: fuels,
		Offline: detail.Offline, Online: detail.Online, Unanchor: detail.Unanchor, UseAllianceStandings: detail.UseAllianceStandings,
	}, nil
}

type GetCorporationStarbaseInput struct {
	CharacterID   int32 `json:"characterId" jsonschema:"the character ID to check"`
	CorporationID int64 `json:"corporationId" jsonschema:"the corporation ID to look up"`
	StarbaseID    int64 `json:"starbaseId" jsonschema:"the starbase (POS) ID to look up"`
	SystemID      int64 `json:"systemId" jsonschema:"the solar system ID the starbase is in"`
}
type GetCorporationStarbaseOutput struct {
	CharacterID   int32          `json:"characterId"`
	CorporationID int64          `json:"corporationId"`
	StarbaseID    int64          `json:"starbaseId"`
	Detail        StarbaseDetail `json:"detail"`
}

// AddGetCorporationStarbase registers get_corporation_starbase. open builds the ESI client; any client with
// the methods this tool calls will do.
func AddGetCorporationStarbase[C corporationStarbaseESI](s *mcpsdk.Server, userAgent string, open func(ctx context.Context, characterID int32) (C, error), store configLoader, sdeStore typeNameCache) {
	mcpsdk.AddTool(s, &mcpsdk.Tool{
		Name:        "get_corporation_starbase",
		Description: "Get detail for one of a corporation's starbases (POSes), using a logged-in character's roles to authorize.",
	}, getCorporationStarbaseHandler(userAgent, open, store, sdeStore))
}

func getCorporationStarbaseHandler[C corporationStarbaseESI](userAgent string, open func(ctx context.Context, characterID int32) (C, error), store configLoader, sdeStore typeNameCache) mcpsdk.ToolHandlerFor[GetCorporationStarbaseInput, GetCorporationStarbaseOutput] {
	return func(ctx context.Context, _ *mcpsdk.CallToolRequest, in GetCorporationStarbaseInput) (*mcpsdk.CallToolResult, GetCorporationStarbaseOutput, error) {
		found, err := characterExists(store, in.CharacterID)
		if err != nil {
			return nil, GetCorporationStarbaseOutput{}, err
		}
		if !found {
			return nil, GetCorporationStarbaseOutput{}, fmt.Errorf("get corporation starbase for character %d: %w", in.CharacterID, ErrCharacterNotFound)
		}
		client, err := open(ctx, in.CharacterID)
		if err != nil {
			return nil, GetCorporationStarbaseOutput{}, fmt.Errorf("get corporation starbase: %w", err)
		}
		detail, err := getCorporationStarbase(ctx, client, in.CorporationID, in.StarbaseID, in.SystemID)
		if err != nil {
			return nil, GetCorporationStarbaseOutput{}, fmt.Errorf("get corporation starbase: %w", err)
		}
		ids := make([]int64, len(detail.Fuels))
		for i := range detail.Fuels {
			ids[i] = detail.Fuels[i].TypeID
		}
		names := resolveTypeNames(ctx, sdeStore, userAgent, ids)
		for i := range detail.Fuels {
			detail.Fuels[i].TypeName = names[detail.Fuels[i].TypeID]
		}
		return nil, GetCorporationStarbaseOutput{CharacterID: in.CharacterID, CorporationID: in.CorporationID, StarbaseID: in.StarbaseID, Detail: detail}, nil
	}
}

// --- list_corporation_structures (private, paginated) ---

type StructureService struct {
	Name  string `json:"name"`
	State string `json:"state"`
}

type Structure struct {
	CorporationID      int64              `json:"corporationId"`
	FuelExpires        *time.Time         `json:"fuelExpires,omitempty"`
	Name               *string            `json:"name,omitempty"`
	NextReinforceApply *time.Time         `json:"nextReinforceApply,omitempty"`
	NextReinforceHour  *int64             `json:"nextReinforceHour,omitempty"`
	ProfileID          int64              `json:"profileId"`
	ReinforceHour      *int64             `json:"reinforceHour,omitempty"`
	Services           []StructureService `json:"services,omitempty"`
	State              string             `json:"state"`
	StateTimerEnd      *time.Time         `json:"stateTimerEnd,omitempty"`
	StateTimerStart    *time.Time         `json:"stateTimerStart,omitempty"`
	StructureID        int64              `json:"structureId"`
	SystemID           int64              `json:"systemId"`
	SystemName         string             `json:"systemName,omitempty"`
	TypeID             int64              `json:"typeId"`
	TypeName           string             `json:"typeName,omitempty"`
	UnanchorsAt        *time.Time         `json:"unanchorsAt,omitempty"`
}

// corporationStructuresESI is the ESI call list_corporation_structures makes.
type corporationStructuresESI interface {
	CorporationStructures(ctx context.Context, corporationID int64, page int32) ([]esiapi.CorporationsCorporationIdStructuresGetInner, int32, error)
}

func listCorporationStructures(ctx context.Context, client corporationStructuresESI, corporationID int64, page int32) ([]Structure, int32, error) {
	structures, totalPages, err := client.CorporationStructures(ctx, corporationID, page)
	if err != nil {
		return nil, 0, err
	}
	out := make([]Structure, len(structures))
	for i, s := range structures {
		services := make([]StructureService, len(s.Services))
		for j, svc := range s.Services {
			services[j] = StructureService{Name: svc.Name, State: svc.State}
		}
		out[i] = Structure{
			CorporationID: s.CorporationId, FuelExpires: s.FuelExpires, Name: s.Name,
			NextReinforceApply: s.NextReinforceApply, NextReinforceHour: s.NextReinforceHour, ProfileID: s.ProfileId,
			ReinforceHour: s.ReinforceHour, Services: services, State: s.State,
			StateTimerEnd: s.StateTimerEnd, StateTimerStart: s.StateTimerStart, StructureID: s.StructureId,
			SystemID: s.SystemId, TypeID: s.TypeId, UnanchorsAt: s.UnanchorsAt,
		}
	}
	return out, totalPages, nil
}

type ListCorporationStructuresInput struct {
	CharacterID   int32 `json:"characterId" jsonschema:"the character ID to check"`
	CorporationID int64 `json:"corporationId" jsonschema:"the corporation ID to look up"`
	Page          int32 `json:"page,omitempty" jsonschema:"page number, 1-indexed; omit for page 1"`
}
type ListCorporationStructuresOutput struct {
	CharacterID   int32       `json:"characterId"`
	CorporationID int64       `json:"corporationId"`
	Page          int32       `json:"page"`
	TotalPages    int32       `json:"totalPages"`
	Structures    []Structure `json:"structures"`
}

// AddListCorporationStructures registers list_corporation_structures. open builds the ESI client; any client with
// the methods this tool calls will do.
func AddListCorporationStructures[C corporationStructuresESI](s *mcpsdk.Server, userAgent string, open func(ctx context.Context, characterID int32) (C, error), store configLoader, sdeStore corporationStructureNameCache) {
	mcpsdk.AddTool(s, &mcpsdk.Tool{
		Name:        "list_corporation_structures",
		Description: "List a corporation's structures, using a logged-in character's roles to authorize.",
	}, listCorporationStructuresHandler(userAgent, open, store, sdeStore))
}

func listCorporationStructuresHandler[C corporationStructuresESI](userAgent string, open func(ctx context.Context, characterID int32) (C, error), store configLoader, sdeStore corporationStructureNameCache) mcpsdk.ToolHandlerFor[ListCorporationStructuresInput, ListCorporationStructuresOutput] {
	return func(ctx context.Context, _ *mcpsdk.CallToolRequest, in ListCorporationStructuresInput) (*mcpsdk.CallToolResult, ListCorporationStructuresOutput, error) {
		found, err := characterExists(store, in.CharacterID)
		if err != nil {
			return nil, ListCorporationStructuresOutput{}, err
		}
		if !found {
			return nil, ListCorporationStructuresOutput{}, fmt.Errorf("list corporation structures for character %d: %w", in.CharacterID, ErrCharacterNotFound)
		}
		client, err := open(ctx, in.CharacterID)
		if err != nil {
			return nil, ListCorporationStructuresOutput{}, fmt.Errorf("list corporation structures: %w", err)
		}
		structures, totalPages, err := listCorporationStructures(ctx, client, in.CorporationID, in.Page)
		if err != nil {
			return nil, ListCorporationStructuresOutput{}, fmt.Errorf("list corporation structures: %w", err)
		}
		ids := make([]int64, len(structures))
		for i := range structures {
			ids[i] = structures[i].TypeID
		}
		names := resolveTypeNames(ctx, sdeStore, userAgent, ids)
		for i := range structures {
			structures[i].TypeName = names[structures[i].TypeID]
		}
		systemIDs := make([]int64, len(structures))
		for i := range structures {
			systemIDs[i] = structures[i].SystemID
		}
		systemNames := resolveSystemNames(ctx, sdeStore, userAgent, systemIDs)
		for i := range structures {
			structures[i].SystemName = systemNames[structures[i].SystemID]
		}
		page := in.Page
		if page <= 0 {
			page = 1
		}
		return nil, ListCorporationStructuresOutput{CharacterID: in.CharacterID, CorporationID: in.CorporationID, Page: page, TotalPages: totalPages, Structures: structures}, nil
	}
}
