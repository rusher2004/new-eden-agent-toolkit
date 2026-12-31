// Package planet answers questions about Planetary Interaction: a character's
// colonized planets and their layouts, a corporation's customs offices and
// the cycle time of a schematic. Its operations are exposed by the MCP server
// and the CLI through operation.Operation.
package planet

import (
	"context"
	"fmt"
	"time"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"

	"github.com/rusher2004/new-eden-agent-toolkit/character"
	"github.com/rusher2004/new-eden-agent-toolkit/config"
	"github.com/rusher2004/new-eden-agent-toolkit/operation"
)

// characterESI is the ESI calls Service makes as a logged-in character.
type characterESI interface {
	CharacterPlanets(ctx context.Context) ([]esiapi.CharactersCharacterIdPlanetsGetInner, error)
	CharacterPlanetDetail(ctx context.Context, planetID int64) (*esiapi.CharactersCharacterIdPlanetsPlanetIdGet, error)
	CorporationCustomsOffices(ctx context.Context, corporationID int64, page int32) ([]esiapi.CorporationsCorporationIdCustomsOfficesGetInner, int32, error)
}

// publicESI is the public ESI call Service makes.
type publicESI interface {
	PlanetarySchematic(ctx context.Context, schematicID int64) (*esiapi.UniverseSchematicsSchematicIdGet, error)
}

// loader is the config call the logged-in check makes. *config.Store
// satisfies it.
type loader interface {
	Load() (config.Config, error)
}

// typeNames resolves type IDs to names for the additive *TypeName fields.
type typeNames interface {
	TypeNames(ctx context.Context, ids []int64) map[int64]string
}

// placeNames resolves system and planet IDs to names for the additive *Name
// fields.
type placeNames interface {
	SystemNames(ctx context.Context, ids []int64) map[int64]string
	PlanetNames(ctx context.Context, ids []int64) map[int64]string
}

// Service holds the planetary interaction operations.
type Service struct {
	openCharacter func(ctx context.Context, characterID int32) (characterESI, error)
	openPublic    func() publicESI
	characters    loader
	types         typeNames
	names         placeNames
}

// New returns a Service. openCharacter builds a character's ESI client,
// openPublic a public one, characters is the logged-in character registry,
// types resolves type names and names system and planet names. It is generic
// so callers outside the package can pass concrete values without naming the
// unexported interfaces.
func New[C characterESI, P publicESI, L loader, T typeNames, N placeNames](
	openCharacter func(ctx context.Context, characterID int32) (C, error),
	openPublic func() P, characters L, types T, names N,
) *Service {
	return &Service{
		openCharacter: func(ctx context.Context, characterID int32) (characterESI, error) {
			c, err := openCharacter(ctx, characterID)
			if err != nil {
				// Untyped nil: a typed nil C inside characterESI would compare non-nil.
				return nil, err
			}
			return c, nil
		},
		openPublic: func() publicESI { return openPublic() },
		characters: characters,
		types:      types,
		names:      names,
	}
}

// Operations wraps each method as an operation.Operation.
func (s *Service) Operations() []operation.Operation {
	return []operation.Operation{
		operation.New("list_character_planets",
			"List a logged-in EVE Online character's colonized planets (Planetary Interaction).",
			operation.Read, s.List),
		operation.New("get_character_planet",
			"Get the full colony layout (links, pins, routes) of one of a character's planets.",
			operation.Read, s.Get),
		operation.New("list_corporation_customs_offices",
			"List a corporation's customs offices (POCOs), including tax rates and reinforcement schedule.",
			operation.Read, s.CustomsOffices),
		operation.New("get_planetary_schematic",
			"Get a Planetary Interaction schematic's cycle time and name.",
			operation.Read, s.Schematic),
	}
}

// --- list_character_planets (private) ---

type Planet struct {
	PlanetID        int64     `json:"planetId"`
	PlanetName      string    `json:"planetName,omitempty"`
	SolarSystemID   int64     `json:"solarSystemId"`
	SolarSystemName string    `json:"solarSystemName,omitempty"`
	PlanetType      string    `json:"planetType"`
	OwnerID         int64     `json:"ownerId"`
	UpgradeLevel    int64     `json:"upgradeLevel"`
	NumPins         int64     `json:"numPins"`
	LastUpdate      time.Time `json:"lastUpdate"`
}

type ListInput struct {
	CharacterID int32 `json:"characterId" jsonschema:"the character ID to check"`
}
type ListOutput struct {
	CharacterID int32    `json:"characterId"`
	Planets     []Planet `json:"planets"`
}

// List lists a logged-in character's colonized planets, naming each planet
// and its system. A name the SDE lacks stays empty rather than failing the
// call.
func (s *Service) List(ctx context.Context, in ListInput) (ListOutput, error) {
	const what = "list character planets"
	client, err := character.Open(ctx, s.characters, s.openCharacter, in.CharacterID, what)
	if err != nil {
		return ListOutput{}, err
	}
	raw, err := client.CharacterPlanets(ctx)
	if err != nil {
		return ListOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	planets := make([]Planet, len(raw))
	for i, p := range raw {
		planets[i] = Planet{
			PlanetID: p.PlanetId, SolarSystemID: p.SolarSystemId, PlanetType: p.PlanetType,
			OwnerID: p.OwnerId, UpgradeLevel: p.UpgradeLevel, NumPins: p.NumPins, LastUpdate: p.LastUpdate,
		}
	}

	systemIDs := make([]int64, len(planets))
	planetIDs := make([]int64, len(planets))
	for i, p := range planets {
		systemIDs[i] = p.SolarSystemID
		planetIDs[i] = p.PlanetID
	}
	systemNames := s.names.SystemNames(ctx, systemIDs)
	planetNames := s.names.PlanetNames(ctx, planetIDs)
	for i := range planets {
		planets[i].SolarSystemName = systemNames[planets[i].SolarSystemID]
		planets[i].PlanetName = planetNames[planets[i].PlanetID]
	}

	return ListOutput{CharacterID: in.CharacterID, Planets: planets}, nil
}

// --- get_character_planet (private) ---
//
// The colony-layout response is not recursive: ESI's own
// CharactersCharacterIdPlanetsPlanetIdGet has exactly 3 flat sibling slices --
// Links, Pins, Routes -- and PlanetLink/PlanetPin/PlanetRoute below mirror that
// shape exactly, one distinct type per real nesting level (PlanetPin's
// ExtractorDetails/FactoryDetails/Contents go one level deeper;
// PlanetExtractorDetails' Heads go one level deeper than that). Links and
// Routes reference pins purely by int64 ID (SourcePinID/DestinationPinID/
// Waypoints), never by embedding another PlanetLink/PlanetPin/PlanetRoute
// value, so none of these types is self-referential.

type PlanetLink struct {
	SourcePinID      int64 `json:"sourcePinId"`
	DestinationPinID int64 `json:"destinationPinId"`
	LinkLevel        int64 `json:"linkLevel"`
}

type PlanetPinContent struct {
	TypeID   int64  `json:"typeId"`
	TypeName string `json:"typeName,omitempty"`
	Amount   int64  `json:"amount"`
}

type PlanetExtractorHead struct {
	HeadID    int64   `json:"headId"`
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
}

type PlanetExtractorDetails struct {
	CycleTime       *int64                `json:"cycleTime,omitempty"`
	HeadRadius      *float64              `json:"headRadius,omitempty"`
	ProductTypeID   *int64                `json:"productTypeId,omitempty"`
	ProductTypeName string                `json:"productTypeName,omitempty"`
	QtyPerCycle     *int64                `json:"qtyPerCycle,omitempty"`
	Heads           []PlanetExtractorHead `json:"heads"`
}

type PlanetFactoryDetails struct {
	SchematicID int64 `json:"schematicId"`
}

type PlanetPin struct {
	PinID            int64                   `json:"pinId"`
	TypeID           int64                   `json:"typeId"`
	TypeName         string                  `json:"typeName,omitempty"`
	Latitude         float64                 `json:"latitude"`
	Longitude        float64                 `json:"longitude"`
	SchematicID      *int64                  `json:"schematicId,omitempty"`
	ExpiryTime       *time.Time              `json:"expiryTime,omitempty"`
	InstallTime      *time.Time              `json:"installTime,omitempty"`
	LastCycleStart   *time.Time              `json:"lastCycleStart,omitempty"`
	Contents         []PlanetPinContent      `json:"contents,omitempty"`
	ExtractorDetails *PlanetExtractorDetails `json:"extractorDetails,omitempty"`
	FactoryDetails   *PlanetFactoryDetails   `json:"factoryDetails,omitempty"`
}

type PlanetRoute struct {
	RouteID          int64   `json:"routeId"`
	SourcePinID      int64   `json:"sourcePinId"`
	DestinationPinID int64   `json:"destinationPinId"`
	ContentTypeID    int64   `json:"contentTypeId"`
	ContentTypeName  string  `json:"contentTypeName,omitempty"`
	Quantity         float64 `json:"quantity"`
	Waypoints        []int64 `json:"waypoints,omitempty"`
}

func toPlanetPins(pins []esiapi.CharactersCharacterIdPlanetsPlanetIdGetPinsInner) []PlanetPin {
	out := make([]PlanetPin, len(pins))
	for i, p := range pins {
		pin := PlanetPin{
			PinID: p.PinId, TypeID: p.TypeId, Latitude: p.Latitude, Longitude: p.Longitude,
			SchematicID: p.SchematicId, ExpiryTime: p.ExpiryTime, InstallTime: p.InstallTime,
			LastCycleStart: p.LastCycleStart,
		}
		if len(p.Contents) > 0 {
			contents := make([]PlanetPinContent, len(p.Contents))
			for j, c := range p.Contents {
				contents[j] = PlanetPinContent{TypeID: c.TypeId, Amount: c.Amount}
			}
			pin.Contents = contents
		}
		if p.ExtractorDetails != nil {
			heads := make([]PlanetExtractorHead, len(p.ExtractorDetails.Heads))
			for j, h := range p.ExtractorDetails.Heads {
				heads[j] = PlanetExtractorHead{HeadID: h.HeadId, Latitude: h.Latitude, Longitude: h.Longitude}
			}
			pin.ExtractorDetails = &PlanetExtractorDetails{
				CycleTime: p.ExtractorDetails.CycleTime, HeadRadius: p.ExtractorDetails.HeadRadius,
				ProductTypeID: p.ExtractorDetails.ProductTypeId, QtyPerCycle: p.ExtractorDetails.QtyPerCycle,
				Heads: heads,
			}
		}
		if p.FactoryDetails != nil {
			pin.FactoryDetails = &PlanetFactoryDetails{SchematicID: p.FactoryDetails.SchematicId}
		}
		out[i] = pin
	}
	return out
}

func toPlanetLinks(links []esiapi.CharactersCharacterIdPlanetsPlanetIdGetLinksInner) []PlanetLink {
	out := make([]PlanetLink, len(links))
	for i, l := range links {
		out[i] = PlanetLink{SourcePinID: l.SourcePinId, DestinationPinID: l.DestinationPinId, LinkLevel: l.LinkLevel}
	}
	return out
}

func toPlanetRoutes(routes []esiapi.CharactersCharacterIdPlanetsPlanetIdGetRoutesInner) []PlanetRoute {
	out := make([]PlanetRoute, len(routes))
	for i, r := range routes {
		out[i] = PlanetRoute{
			RouteID: r.RouteId, SourcePinID: r.SourcePinId, DestinationPinID: r.DestinationPinId,
			ContentTypeID: r.ContentTypeId, Quantity: r.Quantity, Waypoints: r.Waypoints,
		}
	}
	return out
}

type GetInput struct {
	CharacterID int32 `json:"characterId" jsonschema:"the character ID to check"`
	PlanetID    int64 `json:"planetId" jsonschema:"the planet ID, from {{op list_character_planets}}"`
}
type GetOutput struct {
	CharacterID int32         `json:"characterId"`
	PlanetID    int64         `json:"planetId"`
	Links       []PlanetLink  `json:"links"`
	Pins        []PlanetPin   `json:"pins"`
	Routes      []PlanetRoute `json:"routes"`
}

// Get returns the layout of one of a character's colonies, naming the types
// of its pins, their contents, extractor products and routes. A type the SDE
// lacks stays unnamed rather than failing the call.
func (s *Service) Get(ctx context.Context, in GetInput) (GetOutput, error) {
	const what = "get character planet"
	client, err := character.Open(ctx, s.characters, s.openCharacter, in.CharacterID, what)
	if err != nil {
		return GetOutput{}, err
	}
	detail, err := client.CharacterPlanetDetail(ctx, in.PlanetID)
	if err != nil {
		return GetOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	pins := toPlanetPins(detail.Pins)
	routes := toPlanetRoutes(detail.Routes)

	ids := make([]int64, 0, len(pins)+len(routes))
	for _, p := range pins {
		ids = append(ids, p.TypeID)
		for _, c := range p.Contents {
			ids = append(ids, c.TypeID)
		}
		if p.ExtractorDetails != nil && p.ExtractorDetails.ProductTypeID != nil {
			ids = append(ids, *p.ExtractorDetails.ProductTypeID)
		}
	}
	for _, r := range routes {
		ids = append(ids, r.ContentTypeID)
	}
	names := s.types.TypeNames(ctx, ids)
	for i := range pins {
		pins[i].TypeName = names[pins[i].TypeID]
		for j := range pins[i].Contents {
			pins[i].Contents[j].TypeName = names[pins[i].Contents[j].TypeID]
		}
		if pins[i].ExtractorDetails != nil && pins[i].ExtractorDetails.ProductTypeID != nil {
			pins[i].ExtractorDetails.ProductTypeName = names[*pins[i].ExtractorDetails.ProductTypeID]
		}
	}
	for i := range routes {
		routes[i].ContentTypeName = names[routes[i].ContentTypeID]
	}

	return GetOutput{
		CharacterID: in.CharacterID, PlanetID: in.PlanetID,
		Links: toPlanetLinks(detail.Links), Pins: pins, Routes: routes,
	}, nil
}

// --- list_corporation_customs_offices (private, corp-scoped, paginated) ---

type CustomsOffice struct {
	OfficeID                 int64    `json:"officeId"`
	SystemID                 int64    `json:"systemId"`
	SystemName               string   `json:"systemName,omitempty"`
	TypeID                   *int64   `json:"typeId,omitempty"`
	TypeName                 string   `json:"typeName,omitempty"`
	ReinforceExitStart       int64    `json:"reinforceExitStart"`
	ReinforceExitEnd         int64    `json:"reinforceExitEnd"`
	AllowAllianceAccess      bool     `json:"allowAllianceAccess"`
	AllowAccessWithStandings bool     `json:"allowAccessWithStandings"`
	StandingLevel            *string  `json:"standingLevel,omitempty"`
	AllianceTaxRate          *float64 `json:"allianceTaxRate,omitempty"`
	CorporationTaxRate       *float64 `json:"corporationTaxRate,omitempty"`
	ExcellentStandingTaxRate *float64 `json:"excellentStandingTaxRate,omitempty"`
	GoodStandingTaxRate      *float64 `json:"goodStandingTaxRate,omitempty"`
	NeutralStandingTaxRate   *float64 `json:"neutralStandingTaxRate,omitempty"`
	BadStandingTaxRate       *float64 `json:"badStandingTaxRate,omitempty"`
	TerribleStandingTaxRate  *float64 `json:"terribleStandingTaxRate,omitempty"`
}

type CustomsOfficesInput struct {
	CharacterID   int32 `json:"characterId" jsonschema:"the character ID to check"`
	CorporationID int64 `json:"corporationId" jsonschema:"the corporation ID to look up"`
	Page          int32 `json:"page,omitempty" jsonschema:"page number, 1-indexed; omit for page 1"`
}
type CustomsOfficesOutput struct {
	CharacterID   int32           `json:"characterId"`
	CorporationID int64           `json:"corporationId"`
	Page          int32           `json:"page"`
	TotalPages    int32           `json:"totalPages"`
	Offices       []CustomsOffice `json:"offices"`
}

// CustomsOffices lists a corporation's customs offices, naming each office's
// type and system. A name the SDE lacks stays empty rather than failing the
// call.
func (s *Service) CustomsOffices(ctx context.Context, in CustomsOfficesInput) (CustomsOfficesOutput, error) {
	const what = "list corporation customs offices"
	client, err := character.Open(ctx, s.characters, s.openCharacter, in.CharacterID, what)
	if err != nil {
		return CustomsOfficesOutput{}, err
	}
	offices, totalPages, err := client.CorporationCustomsOffices(ctx, in.CorporationID, in.Page)
	if err != nil {
		return CustomsOfficesOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	out := make([]CustomsOffice, len(offices))
	for i, o := range offices {
		out[i] = CustomsOffice{
			OfficeID: o.OfficeId, SystemID: o.SystemId, TypeID: o.TypeId,
			ReinforceExitStart: o.ReinforceExitStart, ReinforceExitEnd: o.ReinforceExitEnd,
			AllowAllianceAccess: o.AllowAllianceAccess, AllowAccessWithStandings: o.AllowAccessWithStandings,
			StandingLevel: o.StandingLevel, AllianceTaxRate: o.AllianceTaxRate,
			CorporationTaxRate: o.CorporationTaxRate, ExcellentStandingTaxRate: o.ExcellentStandingTaxRate,
			GoodStandingTaxRate: o.GoodStandingTaxRate, NeutralStandingTaxRate: o.NeutralStandingTaxRate,
			BadStandingTaxRate: o.BadStandingTaxRate, TerribleStandingTaxRate: o.TerribleStandingTaxRate,
		}
	}

	ids := make([]int64, 0, len(out))
	for _, o := range out {
		if o.TypeID != nil {
			ids = append(ids, *o.TypeID)
		}
	}
	names := s.types.TypeNames(ctx, ids)
	for i := range out {
		if out[i].TypeID != nil {
			out[i].TypeName = names[*out[i].TypeID]
		}
	}

	systemIDs := make([]int64, len(out))
	for i, o := range out {
		systemIDs[i] = o.SystemID
	}
	systemNames := s.names.SystemNames(ctx, systemIDs)
	for i := range out {
		out[i].SystemName = systemNames[out[i].SystemID]
	}

	return CustomsOfficesOutput{
		CharacterID: in.CharacterID, CorporationID: in.CorporationID, Page: pageShown(in.Page), TotalPages: totalPages, Offices: out,
	}, nil
}

// pageShown is the page number a result reports for the page asked for: ESI
// answers an omitted or non-positive page with page 1.
func pageShown(page int32) int32 { return max(page, 1) }

// --- get_planetary_schematic (public) ---

type SchematicInput struct {
	SchematicID int64 `json:"schematicId" jsonschema:"the PI schematic ID"`
}

type SchematicOutput struct {
	SchematicID   int64  `json:"schematicId"`
	SchematicName string `json:"schematicName"`
	CycleTime     int64  `json:"cycleTime"`
}

// Schematic returns a schematic's name and cycle time.
func (s *Service) Schematic(ctx context.Context, in SchematicInput) (SchematicOutput, error) {
	schematic, err := s.openPublic().PlanetarySchematic(ctx, in.SchematicID)
	if err != nil {
		return SchematicOutput{}, fmt.Errorf("get planetary schematic: %w", err)
	}
	return SchematicOutput{SchematicID: in.SchematicID, SchematicName: schematic.SchematicName, CycleTime: schematic.CycleTime}, nil
}
