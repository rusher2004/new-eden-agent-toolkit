// Package killmail answers questions about EVE killmails: the recent killmail
// references of a logged-in character or a corporation, and the full details
// of one killmail. Its operations are exposed by the MCP server and the CLI
// through operation.Operation.
package killmail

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
	CharacterKillmailsRecent(ctx context.Context, page int32) ([]esiapi.CharactersCharacterIdKillmailsRecentGetInner, int32, error)
	CorporationKillmailsRecent(ctx context.Context, corporationID int64, page int32) ([]esiapi.CharactersCharacterIdKillmailsRecentGetInner, int32, error)
}

// publicESI is the public ESI call Service makes.
type publicESI interface {
	KillmailDetail(ctx context.Context, killmailID int64, killmailHash string) (*esiapi.KillmailsKillmailIdKillmailHashGet, error)
}

// loader is the config call the logged-in check makes. *config.Store
// satisfies it.
type loader interface {
	Load() (config.Config, error)
}

// typeNames resolves type IDs to names for the additive *Name fields.
type typeNames interface {
	TypeNames(ctx context.Context, ids []int64) map[int64]string
}

// placeNames resolves system, moon and faction IDs to names for the additive
// *Name fields.
type placeNames interface {
	SystemNames(ctx context.Context, ids []int64) map[int64]string
	MoonNames(ctx context.Context, ids []int64) map[int64]string
	FactionNames(ctx context.Context, ids []int64) map[int64]string
}

// Service holds the killmail operations.
type Service struct {
	openCharacter func(ctx context.Context, characterID int32) (characterESI, error)
	openPublic    func() publicESI
	characters    loader
	types         typeNames
	places        placeNames
}

// New returns a Service. openCharacter builds a character's ESI client,
// openPublic a public one, store is the logged-in character registry, and
// types and places resolve names. It is generic so callers outside the
// package can pass concrete values without naming the unexported interfaces.
func New[C characterESI, P publicESI, L loader, T typeNames, N placeNames](
	openCharacter func(ctx context.Context, characterID int32) (C, error),
	openPublic func() P, store L, types T, places N,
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
		characters: store,
		types:      types,
		places:     places,
	}
}

// Operations wraps each method as an operation.Operation.
func (s *Service) Operations() []operation.Operation {
	return []operation.Operation{
		operation.New("list_character_killmails_recent",
			"List a logged-in EVE Online character's recent killmail references.",
			operation.Read, s.CharacterRecent),
		operation.New("list_corporation_killmails_recent",
			"List a corporation's recent killmail references, using a logged-in character's roles to authorize.",
			operation.Read, s.CorporationRecent),
		operation.New("get_killmail",
			"Get the full details of a killmail, given its ID and hash (public data, no character required).",
			operation.Read, s.Get),
	}
}

// KillmailRef is one killmail reference, shared by the character, corporation and war
// listings since all the endpoints return the exact same generated model.
type KillmailRef struct {
	KillmailID   int64  `json:"killmailId"`
	KillmailHash string `json:"killmailHash"`
}

// KillmailRefs maps ESI's killmail references.
func KillmailRefs(refs []esiapi.CharactersCharacterIdKillmailsRecentGetInner) []KillmailRef {
	out := make([]KillmailRef, len(refs))
	for i, r := range refs {
		out[i] = KillmailRef{KillmailID: r.KillmailId, KillmailHash: r.KillmailHash}
	}
	return out
}

// pageShown is the page number a result reports for the page asked for: ESI
// answers an omitted page with page 1.
func pageShown(page int32) int32 { return max(page, 1) }

// --- list_character_killmails_recent (private, paginated) ---

type CharacterRecentInput struct {
	CharacterID int32 `json:"characterId" jsonschema:"the character ID to check"`
	Page        int32 `json:"page,omitempty" jsonschema:"page number, 1-indexed; omit for page 1"`
}

type CharacterRecentOutput struct {
	CharacterID int32         `json:"characterId"`
	Page        int32         `json:"page"`
	TotalPages  int32         `json:"totalPages"`
	Killmails   []KillmailRef `json:"killmails"`
}

// CharacterRecent lists one page of a character's recent killmail references.
func (s *Service) CharacterRecent(ctx context.Context, in CharacterRecentInput) (CharacterRecentOutput, error) {
	const what = "list character killmails recent"
	client, err := character.Open(ctx, s.characters, s.openCharacter, in.CharacterID, what)
	if err != nil {
		return CharacterRecentOutput{}, err
	}
	refs, totalPages, err := client.CharacterKillmailsRecent(ctx, in.Page)
	if err != nil {
		return CharacterRecentOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	return CharacterRecentOutput{CharacterID: in.CharacterID, Page: pageShown(in.Page), TotalPages: totalPages, Killmails: KillmailRefs(refs)}, nil
}

// --- list_corporation_killmails_recent (private, corp-scoped, paginated) ---

type CorporationRecentInput struct {
	CharacterID   int32 `json:"characterId" jsonschema:"the character ID to check"`
	CorporationID int64 `json:"corporationId" jsonschema:"the corporation ID to look up"`
	Page          int32 `json:"page,omitempty" jsonschema:"page number, 1-indexed; omit for page 1"`
}

type CorporationRecentOutput struct {
	CharacterID   int32         `json:"characterId"`
	CorporationID int64         `json:"corporationId"`
	Page          int32         `json:"page"`
	TotalPages    int32         `json:"totalPages"`
	Killmails     []KillmailRef `json:"killmails"`
}

// CorporationRecent lists one page of a corporation's recent killmail
// references.
func (s *Service) CorporationRecent(ctx context.Context, in CorporationRecentInput) (CorporationRecentOutput, error) {
	const what = "list corporation killmails recent"
	client, err := character.Open(ctx, s.characters, s.openCharacter, in.CharacterID, what)
	if err != nil {
		return CorporationRecentOutput{}, err
	}
	refs, totalPages, err := client.CorporationKillmailsRecent(ctx, in.CorporationID, in.Page)
	if err != nil {
		return CorporationRecentOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	return CorporationRecentOutput{CharacterID: in.CharacterID, CorporationID: in.CorporationID, Page: pageShown(in.Page), TotalPages: totalPages, Killmails: KillmailRefs(refs)}, nil
}

// --- get_killmail (public) ---

type KillmailAttacker struct {
	AllianceID     *int64  `json:"allianceId,omitempty"`
	CharacterID    *int64  `json:"characterId,omitempty"`
	CorporationID  *int64  `json:"corporationId,omitempty"`
	DamageDone     int64   `json:"damageDone"`
	FactionID      *int64  `json:"factionId,omitempty"`
	FactionName    string  `json:"factionName,omitempty"`
	FinalBlow      bool    `json:"finalBlow"`
	SecurityStatus float64 `json:"securityStatus"`
	ShipTypeID     *int64  `json:"shipTypeId,omitempty"`
	ShipTypeName   string  `json:"shipTypeName,omitempty"`
	WeaponTypeID   *int64  `json:"weaponTypeId,omitempty"`
	WeaponTypeName string  `json:"weaponTypeName,omitempty"`
}

// KillmailInnerItem mirrors the innermost generated type (items destroyed inside a destroyed
// container), which has no further nested items field.
//
// NOTE: KillmailItem/KillmailInnerItem were originally designed as a single self-referential
// type, matching ESI's one-level-deep nesting with a recursive Go type. That shape compiles and
// vets cleanly but panics at server startup ("cycle detected") in the real go-sdk's output-schema
// generator, which cannot represent a self-referential struct as JSON Schema — go build/vet/gofmt
// don't catch this since it's a runtime failure in mcpsdk.AddTool's reflection-based schema
// walk, not a compile error. Two distinct, non-recursive types (this one plus KillmailItem below)
// avoid the cycle while still mirroring ESI's actual one-level-deep nesting exactly.
type KillmailInnerItem struct {
	Flag              int64  `json:"flag"`
	ItemTypeID        int64  `json:"itemTypeId"`
	ItemTypeName      string `json:"itemTypeName,omitempty"`
	Singleton         int64  `json:"singleton"`
	QuantityDestroyed *int64 `json:"quantityDestroyed,omitempty"`
	QuantityDropped   *int64 `json:"quantityDropped,omitempty"`
}

// KillmailItem is the outer container-item level; its Items field holds the innermost items
// (containers cannot themselves contain further nested containers per ESI's own schema).
type KillmailItem struct {
	Flag              int64               `json:"flag"`
	ItemTypeID        int64               `json:"itemTypeId"`
	ItemTypeName      string              `json:"itemTypeName,omitempty"`
	Singleton         int64               `json:"singleton"`
	QuantityDestroyed *int64              `json:"quantityDestroyed,omitempty"`
	QuantityDropped   *int64              `json:"quantityDropped,omitempty"`
	Items             []KillmailInnerItem `json:"items,omitempty"`
}

type KillmailPosition struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
	Z float64 `json:"z"`
}

type KillmailVictim struct {
	AllianceID    *int64            `json:"allianceId,omitempty"`
	CharacterID   *int64            `json:"characterId,omitempty"`
	CorporationID *int64            `json:"corporationId,omitempty"`
	DamageTaken   int64             `json:"damageTaken"`
	FactionID     *int64            `json:"factionId,omitempty"`
	FactionName   string            `json:"factionName,omitempty"`
	ShipTypeID    int64             `json:"shipTypeId"`
	ShipTypeName  string            `json:"shipTypeName,omitempty"`
	Items         []KillmailItem    `json:"items,omitempty"`
	Position      *KillmailPosition `json:"position,omitempty"`
}

func toKillmailInnerItems(items []esiapi.KillmailsKillmailIdKillmailHashGetVictimItemsInnerItemsInner) []KillmailInnerItem {
	out := make([]KillmailInnerItem, len(items))
	for i, it := range items {
		out[i] = KillmailInnerItem{
			Flag: it.Flag, ItemTypeID: it.ItemTypeId, Singleton: it.Singleton,
			QuantityDestroyed: it.QuantityDestroyed, QuantityDropped: it.QuantityDropped,
		}
	}
	return out
}

func toKillmailItems(items []esiapi.KillmailsKillmailIdKillmailHashGetVictimItemsInner) []KillmailItem {
	out := make([]KillmailItem, len(items))
	for i, it := range items {
		out[i] = KillmailItem{
			Flag: it.Flag, ItemTypeID: it.ItemTypeId, Singleton: it.Singleton,
			QuantityDestroyed: it.QuantityDestroyed, QuantityDropped: it.QuantityDropped,
			Items: toKillmailInnerItems(it.Items),
		}
	}
	return out
}

type GetInput struct {
	KillmailID   int64  `json:"killmailId" jsonschema:"the killmail ID"`
	KillmailHash string `json:"killmailHash" jsonschema:"the killmail hash, from a killmail listing"`
}

type GetOutput struct {
	KillmailID      int64              `json:"killmailId"`
	KillmailTime    time.Time          `json:"killmailTime"`
	SolarSystemID   int64              `json:"solarSystemId"`
	SolarSystemName string             `json:"solarSystemName,omitempty"`
	MoonID          *int64             `json:"moonId,omitempty"`
	MoonName        string             `json:"moonName,omitempty"`
	WarID           *int64             `json:"warId,omitempty"`
	Attackers       []KillmailAttacker `json:"attackers"`
	Victim          KillmailVictim     `json:"victim"`
}

// Get returns a killmail's full details, naming its ships, weapons, items,
// system, moon and factions.
func (s *Service) Get(ctx context.Context, in GetInput) (GetOutput, error) {
	detail, err := s.openPublic().KillmailDetail(ctx, in.KillmailID, in.KillmailHash)
	if err != nil {
		return GetOutput{}, fmt.Errorf("get killmail: %w", err)
	}
	attackers := make([]KillmailAttacker, len(detail.Attackers))
	for i, a := range detail.Attackers {
		attackers[i] = KillmailAttacker{
			AllianceID: a.AllianceId, CharacterID: a.CharacterId, CorporationID: a.CorporationId,
			DamageDone: a.DamageDone, FactionID: a.FactionId, FinalBlow: a.FinalBlow,
			SecurityStatus: a.SecurityStatus, ShipTypeID: a.ShipTypeId, WeaponTypeID: a.WeaponTypeId,
		}
	}
	var position *KillmailPosition
	if detail.Victim.Position != nil {
		position = &KillmailPosition{X: detail.Victim.Position.X, Y: detail.Victim.Position.Y, Z: detail.Victim.Position.Z}
	}
	victim := KillmailVictim{
		AllianceID: detail.Victim.AllianceId, CharacterID: detail.Victim.CharacterId,
		CorporationID: detail.Victim.CorporationId, DamageTaken: detail.Victim.DamageTaken,
		FactionID: detail.Victim.FactionId, ShipTypeID: detail.Victim.ShipTypeId,
		Items: toKillmailItems(detail.Victim.Items), Position: position,
	}

	ids := make([]int64, 0)
	for _, a := range attackers {
		if a.ShipTypeID != nil {
			ids = append(ids, *a.ShipTypeID)
		}
		if a.WeaponTypeID != nil {
			ids = append(ids, *a.WeaponTypeID)
		}
	}
	ids = append(ids, victim.ShipTypeID)
	for _, it := range victim.Items {
		ids = append(ids, it.ItemTypeID)
		for _, inner := range it.Items {
			ids = append(ids, inner.ItemTypeID)
		}
	}
	names := s.types.TypeNames(ctx, ids)
	for i := range attackers {
		if attackers[i].ShipTypeID != nil {
			attackers[i].ShipTypeName = names[*attackers[i].ShipTypeID]
		}
		if attackers[i].WeaponTypeID != nil {
			attackers[i].WeaponTypeName = names[*attackers[i].WeaponTypeID]
		}
	}
	victim.ShipTypeName = names[victim.ShipTypeID]
	for i := range victim.Items {
		victim.Items[i].ItemTypeName = names[victim.Items[i].ItemTypeID]
		for j := range victim.Items[i].Items {
			victim.Items[i].Items[j].ItemTypeName = names[victim.Items[i].Items[j].ItemTypeID]
		}
	}

	systemNames := s.places.SystemNames(ctx, []int64{detail.SolarSystemId})
	var moonName string
	if detail.MoonId != nil {
		moonName = s.places.MoonNames(ctx, []int64{*detail.MoonId})[*detail.MoonId]
	}

	var factionIDs []int64
	for _, a := range attackers {
		if a.FactionID != nil {
			factionIDs = append(factionIDs, *a.FactionID)
		}
	}
	if victim.FactionID != nil {
		factionIDs = append(factionIDs, *victim.FactionID)
	}
	factionNames := s.places.FactionNames(ctx, factionIDs)
	for i := range attackers {
		if attackers[i].FactionID != nil {
			attackers[i].FactionName = factionNames[*attackers[i].FactionID]
		}
	}
	if victim.FactionID != nil {
		victim.FactionName = factionNames[*victim.FactionID]
	}

	return GetOutput{
		KillmailID: detail.KillmailId, KillmailTime: detail.KillmailTime, SolarSystemID: detail.SolarSystemId,
		SolarSystemName: systemNames[detail.SolarSystemId],
		MoonID:          detail.MoonId, MoonName: moonName, WarID: detail.WarId, Attackers: attackers, Victim: victim,
	}, nil
}
