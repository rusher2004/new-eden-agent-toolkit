// Package corporation answers questions about EVE corporations: public details
// about any of them, and members, roles, titles, medals, standings, divisions,
// shareholders and facilities as a logged-in character's in-game roles allow.
// Its operations are exposed by the MCP server and the CLI through
// operation.Operation.
package corporation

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
	CorporationMembers(ctx context.Context, corporationID int64) ([]int64, error)
	CorporationMembersLimit(ctx context.Context, corporationID int64) (int64, error)
	CorporationMemberTitles(ctx context.Context, corporationID int64) ([]esiapi.CorporationsCorporationIdMembersTitlesGetInner, error)
	CorporationMemberTracking(ctx context.Context, corporationID int64) ([]esiapi.CorporationsCorporationIdMembertrackingGetInner, error)
	CorporationRoles(ctx context.Context, corporationID int64) ([]esiapi.CorporationsCorporationIdRolesGetInner, error)
	CorporationRolesHistory(ctx context.Context, corporationID int64, page int32) ([]esiapi.CorporationsCorporationIdRolesHistoryGetInner, int32, error)
	CorporationTitles(ctx context.Context, corporationID int64) ([]esiapi.CorporationsCorporationIdTitlesGetInner, error)
	CorporationDivisions(ctx context.Context, corporationID int64) (*esiapi.CorporationsCorporationIdDivisionsGet, error)
	CorporationShareholders(ctx context.Context, corporationID int64, page int32) ([]esiapi.CorporationsCorporationIdShareholdersGetInner, int32, error)
	CorporationStandings(ctx context.Context, corporationID int64, page int32) ([]esiapi.CharactersCharacterIdStandingsGetInner, int32, error)
	CorporationFacilities(ctx context.Context, corporationID int64) ([]esiapi.CorporationsCorporationIdFacilitiesGetInner, error)
	CorporationMedals(ctx context.Context, corporationID int64, page int32) ([]esiapi.CorporationsCorporationIdMedalsGetInner, int32, error)
	CorporationMedalsIssued(ctx context.Context, corporationID int64, page int32) ([]esiapi.CorporationsCorporationIdMedalsIssuedGetInner, int32, error)
}

// publicESI is the public ESI calls Service makes.
type publicESI interface {
	CorporationDetail(ctx context.Context, corporationID int64) (*esiapi.CorporationsDetail, error)
	CorporationAllianceHistory(ctx context.Context, corporationID int64) ([]esiapi.CorporationsCorporationIdAlliancehistoryGetInner, error)
	CorporationIcons(ctx context.Context, corporationID int64) (*esiapi.CorporationsCorporationIdIconsGet, error)
	NPCCorporations(ctx context.Context) ([]int64, error)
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

// placeNames resolves system, station and faction IDs to names for the
// additive *Name fields.
type placeNames interface {
	SystemNames(ctx context.Context, ids []int64) map[int64]string
	StationNames(ctx context.Context, ids []int64) map[int64]string
	FactionNames(ctx context.Context, ids []int64) map[int64]string
}

// Service holds the corporation operations.
type Service struct {
	openCharacter func(ctx context.Context, characterID int32) (characterESI, error)
	openPublic    func() publicESI
	characters    loader
	types         typeNames
	names         placeNames
}

// New returns a Service. openCharacter builds a character's ESI client,
// openPublic a public one, store is the logged-in character registry, types
// resolves type names, and names system, station and faction names. It is
// generic so callers outside the package can pass concrete values without
// naming the unexported interfaces.
func New[C characterESI, P publicESI, L loader, T typeNames, N placeNames](
	openCharacter func(ctx context.Context, characterID int32) (C, error),
	openPublic func() P, store L, types T, names N,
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
		names:      names,
	}
}

// Operations wraps each method as an operation.Operation.
func (s *Service) Operations() []operation.Operation {
	return []operation.Operation{
		operation.New("get_corporation",
			"Get a corporation's public info (public data, no character required).",
			operation.Read, s.Get),
		operation.New("list_corporation_members",
			"List a corporation's member character IDs, using a logged-in character's roles to authorize.",
			operation.Read, s.Members),
		operation.New("list_corporation_titles",
			"List a corporation's defined titles, using a logged-in character's roles to authorize.",
			operation.Read, s.Titles),
		operation.New("list_corporation_member_titles",
			"List a corporation's members' assigned title IDs, using a logged-in character's roles to authorize.",
			operation.Read, s.MemberTitles),
		operation.New("list_corporation_roles",
			"List a corporation's members' corp roles, using a logged-in character's roles to authorize.",
			operation.Read, s.Roles),
		operation.New("list_corporation_roles_history",
			"List a corporation's role-change history, using a logged-in character's roles to authorize.",
			operation.Read, s.RolesHistory),
		operation.New("list_corporation_standings",
			"List a corporation's standings toward NPC entities, using a logged-in character's roles to authorize.",
			operation.Read, s.Standings),
		operation.New("get_corporation_divisions",
			"Get a corporation's hangar and wallet division names, using a logged-in character's roles to authorize.",
			operation.Read, s.Divisions),
		operation.New("list_corporation_shareholders",
			"List a corporation's shareholders, using a logged-in character's roles to authorize.",
			operation.Read, s.Shareholders),
		operation.New("list_corporation_medals",
			"List a corporation's defined medals, using a logged-in character's roles to authorize.",
			operation.Read, s.Medals),
		operation.New("list_corporation_medals_issued",
			"List medals a corporation has issued to its members, using a logged-in character's roles to authorize.",
			operation.Read, s.MedalsIssued),
		operation.New("get_corporation_icons",
			"Get a corporation's icon URLs (public data, no character required).",
			operation.Read, s.Icons),
		operation.New("list_corporation_facilities",
			"List a corporation's facilities, using a logged-in character's roles to authorize.",
			operation.Read, s.Facilities),
		operation.New("list_corporation_member_tracking",
			"List a corporation's member login/location/ship tracking data, using a logged-in character's roles to authorize.",
			operation.Read, s.MemberTracking),
		operation.New("list_corporation_alliance_history",
			"List a corporation's alliance membership history (public data, no character required).",
			operation.Read, s.AllianceHistory),
		operation.New("list_npc_corporations",
			"List every NPC corporation ID in the game (public data, no character required).",
			operation.Read, s.NPCs),
		operation.New("get_corporation_members_limit",
			"Get a corporation's member limit, using a logged-in character's roles to authorize.",
			operation.Read, s.MembersLimit),
	}
}

// open returns the ESI client of the logged-in character a lookup acts as. An
// unknown character fails with character.ErrNotFound before any client is
// opened. what names the lookup in errors ("list corporation members"); a
// config load error is returned as character.Known words it, which already
// says what failed.
func (s *Service) open(ctx context.Context, characterID int32, what string) (characterESI, error) {
	found, err := character.Known(s.characters, characterID)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, fmt.Errorf("%s for character %d: %w", what, characterID, character.ErrNotFound)
	}
	client, err := s.openCharacter(ctx, characterID)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", what, err)
	}
	return client, nil
}

// pageShown is the page number a result reports for the page asked for: ESI
// answers an omitted page with page 1.
func pageShown(page int32) int32 { return max(page, 1) }

// --- get_corporation (public) ---

type GetInput struct {
	CorporationID int64 `json:"corporationId" jsonschema:"the corporation ID to look up"`
}

type GetOutput struct {
	CorporationID       int64      `json:"corporationId"`
	Name                string     `json:"name"`
	Ticker              string     `json:"ticker"`
	Description         string     `json:"description"`
	CeoID               *int64     `json:"ceoId,omitempty"`
	AllianceID          *int64     `json:"allianceId,omitempty"`
	CreatorID           *int64     `json:"creatorId,omitempty"`
	DateFounded         *time.Time `json:"dateFounded,omitempty"`
	FactionID           *int64     `json:"factionId,omitempty"`
	FactionName         string     `json:"factionName,omitempty"`
	HomeStationID       int64      `json:"homeStationId"`
	HomeStationName     string     `json:"homeStationName,omitempty"`
	MemberCount         int64      `json:"memberCount"`
	Shares              int64      `json:"shares"`
	TaxRateIsk          float64    `json:"taxRateIsk"`
	TaxRateLoyaltyPoint float64    `json:"taxRateLoyaltyPoint"`
	MainColor           string     `json:"mainColor,omitempty"`
	SecondaryColor      *string    `json:"secondaryColor,omitempty"`
	TertiaryColor       *string    `json:"tertiaryColor,omitempty"`
	URL                 *string    `json:"url,omitempty"`
	FriendlyFire        string     `json:"friendlyFire"`
	State               string     `json:"state"`
	Type                string     `json:"type"`
}

// Get returns any corporation's public details, naming its home station and
// faction. A name the SDE lacks stays empty rather than failing the call.
func (s *Service) Get(ctx context.Context, in GetInput) (GetOutput, error) {
	detail, err := s.openPublic().CorporationDetail(ctx, in.CorporationID)
	if err != nil {
		return GetOutput{}, fmt.Errorf("get corporation: %w", err)
	}
	out := GetOutput{
		CorporationID: in.CorporationID, Name: detail.Name, Ticker: detail.Ticker, Description: detail.Description,
		CeoID: detail.CeoId, AllianceID: detail.AllianceId, CreatorID: detail.CreatorId, DateFounded: detail.DateFounded,
		FactionID: detail.EnlistedFactionId, HomeStationID: detail.HomeStationId, MemberCount: detail.MemberCount,
		Shares: detail.Shares, TaxRateIsk: detail.TaxRates.Isk, TaxRateLoyaltyPoint: detail.TaxRates.LoyaltyPoint,
		URL: detail.Url, FriendlyFire: detail.FriendlyFire, State: detail.State, Type: detail.Type,
	}
	if detail.Palette != nil {
		out.MainColor = detail.Palette.MainColor
		out.SecondaryColor = detail.Palette.SecondaryColor
		out.TertiaryColor = detail.Palette.TertiaryColor
	}
	out.HomeStationName = s.names.StationNames(ctx, []int64{out.HomeStationID})[out.HomeStationID]
	if out.FactionID != nil {
		out.FactionName = s.names.FactionNames(ctx, []int64{*out.FactionID})[*out.FactionID]
	}
	return out, nil
}

// --- list_corporation_members (private) ---

type MembersInput struct {
	CharacterID   int32 `json:"characterId" jsonschema:"the character ID to check"`
	CorporationID int64 `json:"corporationId" jsonschema:"the corporation ID to look up"`
}

type MembersOutput struct {
	CharacterID   int32   `json:"characterId"`
	CorporationID int64   `json:"corporationId"`
	MemberIDs     []int64 `json:"memberIds"`
}

// Members lists the character IDs of a corporation's members.
func (s *Service) Members(ctx context.Context, in MembersInput) (MembersOutput, error) {
	const what = "list corporation members"
	client, err := s.open(ctx, in.CharacterID, what)
	if err != nil {
		return MembersOutput{}, err
	}
	ids, err := client.CorporationMembers(ctx, in.CorporationID)
	if err != nil {
		return MembersOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	return MembersOutput{CharacterID: in.CharacterID, CorporationID: in.CorporationID, MemberIDs: ids}, nil
}

// --- list_corporation_titles (private) ---

type Title struct {
	TitleID *int64  `json:"titleId,omitempty"`
	Name    *string `json:"name,omitempty"`
}

type TitlesInput struct {
	CharacterID   int32 `json:"characterId" jsonschema:"the character ID to check"`
	CorporationID int64 `json:"corporationId" jsonschema:"the corporation ID to look up"`
}

type TitlesOutput struct {
	CharacterID   int32   `json:"characterId"`
	CorporationID int64   `json:"corporationId"`
	Titles        []Title `json:"titles"`
}

// Titles lists the titles a corporation has defined.
func (s *Service) Titles(ctx context.Context, in TitlesInput) (TitlesOutput, error) {
	const what = "list corporation titles"
	client, err := s.open(ctx, in.CharacterID, what)
	if err != nil {
		return TitlesOutput{}, err
	}
	raw, err := client.CorporationTitles(ctx, in.CorporationID)
	if err != nil {
		return TitlesOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	titles := make([]Title, len(raw))
	for i, t := range raw {
		titles[i] = Title{TitleID: t.TitleId, Name: t.Name}
	}
	return TitlesOutput{CharacterID: in.CharacterID, CorporationID: in.CorporationID, Titles: titles}, nil
}

// --- list_corporation_member_titles (private) ---

type MemberTitles struct {
	CharacterID int64   `json:"characterId"`
	TitleIDs    []int64 `json:"titleIds"`
}

type MemberTitlesInput struct {
	CharacterID   int32 `json:"characterId" jsonschema:"the character ID to check"`
	CorporationID int64 `json:"corporationId" jsonschema:"the corporation ID to look up"`
}

type MemberTitlesOutput struct {
	CharacterID   int32          `json:"characterId"`
	CorporationID int64          `json:"corporationId"`
	MemberTitles  []MemberTitles `json:"memberTitles"`
}

// MemberTitles lists the title IDs each of a corporation's members holds.
func (s *Service) MemberTitles(ctx context.Context, in MemberTitlesInput) (MemberTitlesOutput, error) {
	const what = "list corporation member titles"
	client, err := s.open(ctx, in.CharacterID, what)
	if err != nil {
		return MemberTitlesOutput{}, err
	}
	raw, err := client.CorporationMemberTitles(ctx, in.CorporationID)
	if err != nil {
		return MemberTitlesOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	titles := make([]MemberTitles, len(raw))
	for i, t := range raw {
		titles[i] = MemberTitles{CharacterID: t.CharacterId, TitleIDs: t.Titles}
	}
	return MemberTitlesOutput{CharacterID: in.CharacterID, CorporationID: in.CorporationID, MemberTitles: titles}, nil
}

// --- list_corporation_roles (private) ---

type MemberRoles struct {
	CharacterID           int64    `json:"characterId"`
	Roles                 []string `json:"roles,omitempty"`
	RolesAtBase           []string `json:"rolesAtBase,omitempty"`
	RolesAtHq             []string `json:"rolesAtHq,omitempty"`
	RolesAtOther          []string `json:"rolesAtOther,omitempty"`
	GrantableRoles        []string `json:"grantableRoles,omitempty"`
	GrantableRolesAtBase  []string `json:"grantableRolesAtBase,omitempty"`
	GrantableRolesAtHq    []string `json:"grantableRolesAtHq,omitempty"`
	GrantableRolesAtOther []string `json:"grantableRolesAtOther,omitempty"`
}

type RolesInput struct {
	CharacterID   int32 `json:"characterId" jsonschema:"the character ID to check"`
	CorporationID int64 `json:"corporationId" jsonschema:"the corporation ID to look up"`
}

type RolesOutput struct {
	CharacterID   int32         `json:"characterId"`
	CorporationID int64         `json:"corporationId"`
	Roles         []MemberRoles `json:"roles"`
}

// Roles lists the roles each of a corporation's members has and can grant.
func (s *Service) Roles(ctx context.Context, in RolesInput) (RolesOutput, error) {
	const what = "list corporation roles"
	client, err := s.open(ctx, in.CharacterID, what)
	if err != nil {
		return RolesOutput{}, err
	}
	raw, err := client.CorporationRoles(ctx, in.CorporationID)
	if err != nil {
		return RolesOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	roles := make([]MemberRoles, len(raw))
	for i, r := range raw {
		roles[i] = MemberRoles{
			CharacterID: r.CharacterId, Roles: r.Roles, RolesAtBase: r.RolesAtBase, RolesAtHq: r.RolesAtHq, RolesAtOther: r.RolesAtOther,
			GrantableRoles: r.GrantableRoles, GrantableRolesAtBase: r.GrantableRolesAtBase, GrantableRolesAtHq: r.GrantableRolesAtHq, GrantableRolesAtOther: r.GrantableRolesAtOther,
		}
	}
	return RolesOutput{CharacterID: in.CharacterID, CorporationID: in.CorporationID, Roles: roles}, nil
}

// --- list_corporation_roles_history (private, paginated) ---

type RoleChange struct {
	CharacterID int64     `json:"characterId"`
	IssuerID    int64     `json:"issuerId"`
	ChangedAt   time.Time `json:"changedAt"`
	RoleType    string    `json:"roleType"`
	OldRoles    []string  `json:"oldRoles"`
	NewRoles    []string  `json:"newRoles"`
}

type RolesHistoryInput struct {
	CharacterID   int32 `json:"characterId" jsonschema:"the character ID to check"`
	CorporationID int64 `json:"corporationId" jsonschema:"the corporation ID to look up"`
	Page          int32 `json:"page,omitempty" jsonschema:"page number, 1-indexed; omit for page 1"`
}

type RolesHistoryOutput struct {
	CharacterID   int32        `json:"characterId"`
	CorporationID int64        `json:"corporationId"`
	Page          int32        `json:"page"`
	TotalPages    int32        `json:"totalPages"`
	History       []RoleChange `json:"history"`
}

// RolesHistory lists one page of the changes made to members' roles.
func (s *Service) RolesHistory(ctx context.Context, in RolesHistoryInput) (RolesHistoryOutput, error) {
	const what = "list corporation roles history"
	client, err := s.open(ctx, in.CharacterID, what)
	if err != nil {
		return RolesHistoryOutput{}, err
	}
	raw, totalPages, err := client.CorporationRolesHistory(ctx, in.CorporationID, in.Page)
	if err != nil {
		return RolesHistoryOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	history := make([]RoleChange, len(raw))
	for i, h := range raw {
		history[i] = RoleChange{CharacterID: h.CharacterId, IssuerID: h.IssuerId, ChangedAt: h.ChangedAt, RoleType: h.RoleType, OldRoles: h.OldRoles, NewRoles: h.NewRoles}
	}
	return RolesHistoryOutput{CharacterID: in.CharacterID, CorporationID: in.CorporationID, Page: pageShown(in.Page), TotalPages: totalPages, History: history}, nil
}

// --- list_corporation_standings (private, paginated) ---

// Standing has the same fields as character.Standing, declared here so the
// two packages' outputs don't depend on each other.
type Standing struct {
	FromID   int64   `json:"fromId"`
	FromType string  `json:"fromType"`
	Standing float64 `json:"standing"`
}

type StandingsInput struct {
	CharacterID   int32 `json:"characterId" jsonschema:"the character ID to check"`
	CorporationID int64 `json:"corporationId" jsonschema:"the corporation ID to look up"`
	Page          int32 `json:"page,omitempty" jsonschema:"page number, 1-indexed; omit for page 1"`
}

type StandingsOutput struct {
	CharacterID   int32      `json:"characterId"`
	CorporationID int64      `json:"corporationId"`
	Page          int32      `json:"page"`
	TotalPages    int32      `json:"totalPages"`
	Standings     []Standing `json:"standings"`
}

// Standings lists one page of a corporation's standings with agents, NPC
// corporations and factions.
func (s *Service) Standings(ctx context.Context, in StandingsInput) (StandingsOutput, error) {
	const what = "list corporation standings"
	client, err := s.open(ctx, in.CharacterID, what)
	if err != nil {
		return StandingsOutput{}, err
	}
	raw, totalPages, err := client.CorporationStandings(ctx, in.CorporationID, in.Page)
	if err != nil {
		return StandingsOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	standings := make([]Standing, len(raw))
	for i, st := range raw {
		standings[i] = Standing{FromID: st.FromId, FromType: st.FromType, Standing: st.Standing}
	}
	return StandingsOutput{CharacterID: in.CharacterID, CorporationID: in.CorporationID, Page: pageShown(in.Page), TotalPages: totalPages, Standings: standings}, nil
}

// --- get_corporation_divisions (private) ---

type Division struct {
	DivisionNumber *int64  `json:"divisionNumber,omitempty"`
	Name           *string `json:"name,omitempty"`
}

type DivisionsInput struct {
	CharacterID   int32 `json:"characterId" jsonschema:"the character ID to check"`
	CorporationID int64 `json:"corporationId" jsonschema:"the corporation ID to look up"`
}

type DivisionsOutput struct {
	CharacterID   int32      `json:"characterId"`
	CorporationID int64      `json:"corporationId"`
	Hangars       []Division `json:"hangars"`
	Wallets       []Division `json:"wallets"`
}

// Divisions returns the names of a corporation's hangar and wallet divisions.
func (s *Service) Divisions(ctx context.Context, in DivisionsInput) (DivisionsOutput, error) {
	const what = "get corporation divisions"
	client, err := s.open(ctx, in.CharacterID, what)
	if err != nil {
		return DivisionsOutput{}, err
	}
	divisions, err := client.CorporationDivisions(ctx, in.CorporationID)
	if err != nil {
		return DivisionsOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	hangars := make([]Division, len(divisions.Hangar))
	for i, h := range divisions.Hangar {
		hangars[i] = Division{DivisionNumber: h.Division, Name: h.Name}
	}
	wallets := make([]Division, len(divisions.Wallet))
	for i, w := range divisions.Wallet {
		wallets[i] = Division{DivisionNumber: w.Division, Name: w.Name}
	}
	return DivisionsOutput{CharacterID: in.CharacterID, CorporationID: in.CorporationID, Hangars: hangars, Wallets: wallets}, nil
}

// --- list_corporation_shareholders (private, paginated) ---

type Shareholder struct {
	ShareholderID   int64  `json:"shareholderId"`
	ShareholderType string `json:"shareholderType"`
	ShareCount      int64  `json:"shareCount"`
}

type ShareholdersInput struct {
	CharacterID   int32 `json:"characterId" jsonschema:"the character ID to check"`
	CorporationID int64 `json:"corporationId" jsonschema:"the corporation ID to look up"`
	Page          int32 `json:"page,omitempty" jsonschema:"page number, 1-indexed; omit for page 1"`
}

type ShareholdersOutput struct {
	CharacterID   int32         `json:"characterId"`
	CorporationID int64         `json:"corporationId"`
	Page          int32         `json:"page"`
	TotalPages    int32         `json:"totalPages"`
	Shareholders  []Shareholder `json:"shareholders"`
}

// Shareholders lists one page of a corporation's shareholders.
func (s *Service) Shareholders(ctx context.Context, in ShareholdersInput) (ShareholdersOutput, error) {
	const what = "list corporation shareholders"
	client, err := s.open(ctx, in.CharacterID, what)
	if err != nil {
		return ShareholdersOutput{}, err
	}
	raw, totalPages, err := client.CorporationShareholders(ctx, in.CorporationID, in.Page)
	if err != nil {
		return ShareholdersOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	shareholders := make([]Shareholder, len(raw))
	for i, h := range raw {
		shareholders[i] = Shareholder{ShareholderID: h.ShareholderId, ShareholderType: h.ShareholderType, ShareCount: h.ShareCount}
	}
	return ShareholdersOutput{CharacterID: in.CharacterID, CorporationID: in.CorporationID, Page: pageShown(in.Page), TotalPages: totalPages, Shareholders: shareholders}, nil
}

// --- list_corporation_medals (private, paginated) ---

type Medal struct {
	CreatedAt   time.Time `json:"createdAt"`
	CreatorID   int64     `json:"creatorId"`
	Description string    `json:"description"`
	MedalID     int64     `json:"medalId"`
	Title       string    `json:"title"`
}

type MedalsInput struct {
	CharacterID   int32 `json:"characterId" jsonschema:"the character ID to check"`
	CorporationID int64 `json:"corporationId" jsonschema:"the corporation ID to look up"`
	Page          int32 `json:"page,omitempty" jsonschema:"page number, 1-indexed; omit for page 1"`
}

type MedalsOutput struct {
	CharacterID   int32   `json:"characterId"`
	CorporationID int64   `json:"corporationId"`
	Page          int32   `json:"page"`
	TotalPages    int32   `json:"totalPages"`
	Medals        []Medal `json:"medals"`
}

// Medals lists one page of the medals a corporation has defined.
func (s *Service) Medals(ctx context.Context, in MedalsInput) (MedalsOutput, error) {
	const what = "list corporation medals"
	client, err := s.open(ctx, in.CharacterID, what)
	if err != nil {
		return MedalsOutput{}, err
	}
	raw, totalPages, err := client.CorporationMedals(ctx, in.CorporationID, in.Page)
	if err != nil {
		return MedalsOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	medals := make([]Medal, len(raw))
	for i, m := range raw {
		medals[i] = Medal{CreatedAt: m.CreatedAt, CreatorID: m.CreatorId, Description: m.Description, MedalID: m.MedalId, Title: m.Title}
	}
	return MedalsOutput{CharacterID: in.CharacterID, CorporationID: in.CorporationID, Page: pageShown(in.Page), TotalPages: totalPages, Medals: medals}, nil
}

// --- list_corporation_medals_issued (private, paginated) ---

type MedalIssued struct {
	CharacterID int64     `json:"characterId"`
	IssuedAt    time.Time `json:"issuedAt"`
	IssuerID    int64     `json:"issuerId"`
	MedalID     int64     `json:"medalId"`
	Reason      string    `json:"reason"`
	Status      string    `json:"status"`
}

type MedalsIssuedInput struct {
	CharacterID   int32 `json:"characterId" jsonschema:"the character ID to check"`
	CorporationID int64 `json:"corporationId" jsonschema:"the corporation ID to look up"`
	Page          int32 `json:"page,omitempty" jsonschema:"page number, 1-indexed; omit for page 1"`
}

type MedalsIssuedOutput struct {
	CharacterID   int32         `json:"characterId"`
	CorporationID int64         `json:"corporationId"`
	Page          int32         `json:"page"`
	TotalPages    int32         `json:"totalPages"`
	Issued        []MedalIssued `json:"issued"`
}

// MedalsIssued lists one page of the medals a corporation has given members.
func (s *Service) MedalsIssued(ctx context.Context, in MedalsIssuedInput) (MedalsIssuedOutput, error) {
	const what = "list corporation medals issued"
	client, err := s.open(ctx, in.CharacterID, what)
	if err != nil {
		return MedalsIssuedOutput{}, err
	}
	raw, totalPages, err := client.CorporationMedalsIssued(ctx, in.CorporationID, in.Page)
	if err != nil {
		return MedalsIssuedOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	issued := make([]MedalIssued, len(raw))
	for i, m := range raw {
		issued[i] = MedalIssued{CharacterID: m.CharacterId, IssuedAt: m.IssuedAt, IssuerID: m.IssuerId, MedalID: m.MedalId, Reason: m.Reason, Status: m.Status}
	}
	return MedalsIssuedOutput{CharacterID: in.CharacterID, CorporationID: in.CorporationID, Page: pageShown(in.Page), TotalPages: totalPages, Issued: issued}, nil
}

// --- get_corporation_icons (public) ---

type IconsInput struct {
	CorporationID int64 `json:"corporationId" jsonschema:"the corporation ID to look up"`
}

type IconsOutput struct {
	CorporationID int64   `json:"corporationId"`
	Px64x64       *string `json:"px64x64,omitempty"`
	Px128x128     *string `json:"px128x128,omitempty"`
	Px256x256     *string `json:"px256x256,omitempty"`
}

// Icons returns any corporation's logo URLs.
func (s *Service) Icons(ctx context.Context, in IconsInput) (IconsOutput, error) {
	icons, err := s.openPublic().CorporationIcons(ctx, in.CorporationID)
	if err != nil {
		return IconsOutput{}, fmt.Errorf("get corporation icons: %w", err)
	}
	return IconsOutput{CorporationID: in.CorporationID, Px64x64: icons.Px64x64, Px128x128: icons.Px128x128, Px256x256: icons.Px256x256}, nil
}

// --- list_corporation_facilities (private) ---

type Facility struct {
	FacilityID int64  `json:"facilityId"`
	SystemID   int64  `json:"systemId"`
	SystemName string `json:"systemName,omitempty"`
	TypeID     int64  `json:"typeId"`
	TypeName   string `json:"typeName,omitempty"`
}

type FacilitiesInput struct {
	CharacterID   int32 `json:"characterId" jsonschema:"the character ID to check"`
	CorporationID int64 `json:"corporationId" jsonschema:"the corporation ID to look up"`
}

type FacilitiesOutput struct {
	CharacterID   int32      `json:"characterId"`
	CorporationID int64      `json:"corporationId"`
	Facilities    []Facility `json:"facilities"`
}

// Facilities lists a corporation's industry facilities, naming each one's type
// and system.
func (s *Service) Facilities(ctx context.Context, in FacilitiesInput) (FacilitiesOutput, error) {
	const what = "list corporation facilities"
	client, err := s.open(ctx, in.CharacterID, what)
	if err != nil {
		return FacilitiesOutput{}, err
	}
	raw, err := client.CorporationFacilities(ctx, in.CorporationID)
	if err != nil {
		return FacilitiesOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	facilities := make([]Facility, len(raw))
	typeIDs := make([]int64, len(raw))
	systemIDs := make([]int64, len(raw))
	for i, f := range raw {
		facilities[i] = Facility{FacilityID: f.FacilityId, SystemID: f.SystemId, TypeID: f.TypeId}
		typeIDs[i] = f.TypeId
		systemIDs[i] = f.SystemId
	}
	types := s.types.TypeNames(ctx, typeIDs)
	systems := s.names.SystemNames(ctx, systemIDs)
	for i := range facilities {
		facilities[i].TypeName = types[facilities[i].TypeID]
		facilities[i].SystemName = systems[facilities[i].SystemID]
	}
	return FacilitiesOutput{CharacterID: in.CharacterID, CorporationID: in.CorporationID, Facilities: facilities}, nil
}

// --- list_corporation_member_tracking (private) ---

type MemberTracking struct {
	CharacterID  int64      `json:"characterId"`
	BaseID       *int64     `json:"baseId,omitempty"`
	LocationID   *int64     `json:"locationId,omitempty"`
	ShipTypeID   *int64     `json:"shipTypeId,omitempty"`
	ShipTypeName string     `json:"shipTypeName,omitempty"`
	LogonDate    *time.Time `json:"logonDate,omitempty"`
	LogoffDate   *time.Time `json:"logoffDate,omitempty"`
	StartDate    *time.Time `json:"startDate,omitempty"`
}

type MemberTrackingInput struct {
	CharacterID   int32 `json:"characterId" jsonschema:"the character ID to check"`
	CorporationID int64 `json:"corporationId" jsonschema:"the corporation ID to look up"`
}

type MemberTrackingOutput struct {
	CharacterID   int32            `json:"characterId"`
	CorporationID int64            `json:"corporationId"`
	Members       []MemberTracking `json:"members"`
}

// MemberTracking lists when each member last logged in and out, where they
// are and the ship they fly, naming the ship's type.
func (s *Service) MemberTracking(ctx context.Context, in MemberTrackingInput) (MemberTrackingOutput, error) {
	const what = "list corporation member tracking"
	client, err := s.open(ctx, in.CharacterID, what)
	if err != nil {
		return MemberTrackingOutput{}, err
	}
	raw, err := client.CorporationMemberTracking(ctx, in.CorporationID)
	if err != nil {
		return MemberTrackingOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	members := make([]MemberTracking, len(raw))
	var ids []int64
	for i, t := range raw {
		members[i] = MemberTracking{CharacterID: t.CharacterId, BaseID: t.BaseId, LocationID: t.LocationId, ShipTypeID: t.ShipTypeId, LogonDate: t.LogonDate, LogoffDate: t.LogoffDate, StartDate: t.StartDate}
		if t.ShipTypeId != nil {
			ids = append(ids, *t.ShipTypeId)
		}
	}
	names := s.types.TypeNames(ctx, ids)
	for i := range members {
		if members[i].ShipTypeID != nil {
			members[i].ShipTypeName = names[*members[i].ShipTypeID]
		}
	}
	return MemberTrackingOutput{CharacterID: in.CharacterID, CorporationID: in.CorporationID, Members: members}, nil
}

// --- list_corporation_alliance_history (public) ---

type AllianceHistoryEntry struct {
	AllianceID *int64    `json:"allianceId,omitempty"`
	RecordID   int64     `json:"recordId"`
	StartDate  time.Time `json:"startDate"`
	IsDeleted  *bool     `json:"isDeleted,omitempty"`
}

type AllianceHistoryInput struct {
	CorporationID int64 `json:"corporationId" jsonschema:"the corporation ID to look up"`
}

type AllianceHistoryOutput struct {
	CorporationID int64                  `json:"corporationId"`
	History       []AllianceHistoryEntry `json:"history"`
}

// AllianceHistory lists the alliances any corporation has been in.
func (s *Service) AllianceHistory(ctx context.Context, in AllianceHistoryInput) (AllianceHistoryOutput, error) {
	raw, err := s.openPublic().CorporationAllianceHistory(ctx, in.CorporationID)
	if err != nil {
		return AllianceHistoryOutput{}, fmt.Errorf("list corporation alliance history: %w", err)
	}
	history := make([]AllianceHistoryEntry, len(raw))
	for i, h := range raw {
		history[i] = AllianceHistoryEntry{AllianceID: h.AllianceId, RecordID: h.RecordId, StartDate: h.StartDate, IsDeleted: h.IsDeleted}
	}
	return AllianceHistoryOutput{CorporationID: in.CorporationID, History: history}, nil
}

// --- list_npc_corporations (public, no input) ---

type NPCsInput struct{}

type NPCsOutput struct {
	CorporationIDs []int64 `json:"corporationIds"`
}

// NPCs lists the ID of every NPC corporation in the game.
func (s *Service) NPCs(ctx context.Context, _ NPCsInput) (NPCsOutput, error) {
	ids, err := s.openPublic().NPCCorporations(ctx)
	if err != nil {
		return NPCsOutput{}, fmt.Errorf("list npc corporations: %w", err)
	}
	return NPCsOutput{CorporationIDs: ids}, nil
}

// --- get_corporation_members_limit (private) ---

type MembersLimitInput struct {
	CharacterID   int32 `json:"characterId" jsonschema:"the character ID to check"`
	CorporationID int64 `json:"corporationId" jsonschema:"the corporation ID to look up"`
}

type MembersLimitOutput struct {
	CharacterID   int32 `json:"characterId"`
	CorporationID int64 `json:"corporationId"`
	Limit         int64 `json:"limit"`
}

// MembersLimit returns how many members a corporation can have.
func (s *Service) MembersLimit(ctx context.Context, in MembersLimitInput) (MembersLimitOutput, error) {
	const what = "get corporation members limit"
	client, err := s.open(ctx, in.CharacterID, what)
	if err != nil {
		return MembersLimitOutput{}, err
	}
	limit, err := client.CorporationMembersLimit(ctx, in.CorporationID)
	if err != nil {
		return MembersLimitOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	return MembersLimitOutput{CharacterID: in.CharacterID, CorporationID: in.CorporationID, Limit: limit}, nil
}
