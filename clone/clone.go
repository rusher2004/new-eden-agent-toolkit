// Package clone answers questions about a logged-in character's clones: its
// jump clones and home location, and the implants plugged into its current
// clone, and when and where from it can clone jump. Its operations are exposed by the MCP server and the CLI through
// operation.Operation.
package clone

import (
	"context"
	"fmt"
	"time"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"

	"github.com/rusher2004/new-eden-agent-toolkit/character"
	"github.com/rusher2004/new-eden-agent-toolkit/config"
	"github.com/rusher2004/new-eden-agent-toolkit/operation"
	"github.com/rusher2004/new-eden-agent-toolkit/sde"
)

// characterESI is the ESI calls Service makes as a logged-in character.
type characterESI interface {
	characterClonesESI
	characterImplantsESI
	// CharacterSkills is what skill.ActiveLevels calls.
	CharacterSkills(ctx context.Context) (*esiapi.CharactersSkills, error)
	// CharacterLocation is what location.ReadLocation calls.
	CharacterLocation(ctx context.Context) (*esiapi.CharactersLocation, error)
}

// characterClonesESI is the ESI call List and Read make.
type characterClonesESI interface {
	CharacterClones(ctx context.Context) (*esiapi.CharactersCharacterIdClonesGet, error)
}

// characterImplantsESI is the ESI call Implants and ReadImplants make.
type characterImplantsESI interface {
	CharacterImplants(ctx context.Context) ([]int64, error)
}

// loader is the config call the logged-in check makes, which also gives
// list_jump_clones the characters and saved structures. *config.Store satisfies
// it.
type loader interface {
	Load() (config.Config, error)
}

// typeBasics is the SDE call that names implants for list_jump_clones.
type typeBasics interface {
	TypeBasics(ctx context.Context, userAgent string, ids []int64) (map[int64]sde.TypeBasic, error)
}

// Service holds the clone operations.
type Service struct {
	openCharacter func(ctx context.Context, characterID int32) (characterESI, error)
	characters    loader
	names         stationNames
	sde           typeBasics
	userAgent     string
	now           func() time.Time
}

// Option changes how a Service is built.
type Option func(*Service)

// WithClock replaces time.Now as the clock clone jump cooldowns are judged by.
func WithClock(now func() time.Time) Option { return func(s *Service) { s.now = now } }

// New returns a Service. openCharacter builds a character's ESI client, store
// is the logged-in character registry, names resolves station names and static
// is the SDE. It is generic so callers outside the package can pass concrete
// values without naming the unexported interfaces.
func New[C characterESI, L loader, N stationNames, S typeBasics](
	openCharacter func(ctx context.Context, characterID int32) (C, error), store L, names N, static S, userAgent string, opts ...Option,
) *Service {
	s := &Service{
		openCharacter: func(ctx context.Context, characterID int32) (characterESI, error) {
			c, err := openCharacter(ctx, characterID)
			if err != nil {
				// Untyped nil: a typed nil C inside characterESI would compare non-nil.
				return nil, err
			}
			return c, nil
		},
		characters: store,
		names:      names,
		sde:        static,
		userAgent:  userAgent,
		now:        time.Now,
	}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

// Operations wraps each method as an operation.Operation.
func (s *Service) Operations() []operation.Operation {
	return []operation.Operation{
		operation.New("get_character_clones",
			"Get a logged-in EVE Online character's jump clones and home location.",
			operation.Read, s.List),
		operation.New("list_character_implants",
			"List a logged-in EVE Online character's currently active implant type IDs.",
			operation.Read, s.Implants),
		operation.New("list_jump_clones",
			"For each logged-in character, their jump clones (where, and which implants each carries), the implants in the clone they're in now, their home station, when they can next clone jump, worked out from their last clone jump and Infomorph Synchronizing, and whether they can start one where they're docked now (jumpFromHere: yes, no, unknown or not_docked, from structures.yaml and every character's jump clones; readyNow needs both the cooldown and a known clone bay there), with how many jump clones their skills allow. Check it before planning gate travel to get a character somewhere: a clone jump is often faster.",
			operation.Read, s.ListJumpClones),
	}
}

// --- get_character_clones ---

// JumpClone is one of a character's jump clones.
type JumpClone struct {
	JumpCloneID  int64   `json:"jumpCloneId"`
	LocationID   int64   `json:"locationId"`
	LocationType string  `json:"locationType"`
	Name         *string `json:"name,omitempty"`
	Implants     []int64 `json:"implants"`
}

type ListInput struct {
	CharacterID int32 `json:"characterId" jsonschema:"the character ID to check"`
}

type ListOutput struct {
	CharacterID           int32       `json:"characterId"`
	HomeLocationID        *int64      `json:"homeLocationId,omitempty"`
	HomeLocationType      *string     `json:"homeLocationType,omitempty"`
	LastCloneJumpDate     *time.Time  `json:"lastCloneJumpDate,omitempty"`
	LastStationChangeDate *time.Time  `json:"lastStationChangeDate,omitempty"`
	JumpClones            []JumpClone `json:"jumpClones"`
}

// Read reads characterID's clones through their client. The planners read
// clones through it too.
func Read(ctx context.Context, client characterClonesESI, characterID int32) (ListOutput, error) {
	clones, err := client.CharacterClones(ctx)
	if err != nil {
		return ListOutput{}, err
	}
	out := ListOutput{
		CharacterID:           characterID,
		LastCloneJumpDate:     clones.LastCloneJumpDate,
		LastStationChangeDate: clones.LastStationChangeDate,
	}
	if clones.HomeLocation != nil {
		out.HomeLocationID = clones.HomeLocation.LocationId
		out.HomeLocationType = clones.HomeLocation.LocationType
	}
	out.JumpClones = make([]JumpClone, len(clones.JumpClones))
	for i, jc := range clones.JumpClones {
		out.JumpClones[i] = JumpClone{JumpCloneID: jc.JumpCloneId, LocationID: jc.LocationId, LocationType: jc.LocationType, Name: jc.Name, Implants: jc.Implants}
	}
	return out, nil
}

// List returns a character's jump clones and home location.
func (s *Service) List(ctx context.Context, in ListInput) (ListOutput, error) {
	const what = "get character clones"
	client, err := character.Open(ctx, s.characters, s.openCharacter, in.CharacterID, what)
	if err != nil {
		return ListOutput{}, err
	}
	out, err := Read(ctx, client, in.CharacterID)
	if err != nil {
		return ListOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	return out, nil
}

// --- list_character_implants ---

type ImplantsInput struct {
	CharacterID int32 `json:"characterId" jsonschema:"the character ID to check"`
}

type ImplantsOutput struct {
	CharacterID    int32   `json:"characterId"`
	ImplantTypeIDs []int64 `json:"implantTypeIds"`
}

// ReadImplants reads the implant type IDs in a character's current clone. The
// planners read implants through it too.
func ReadImplants(ctx context.Context, client characterImplantsESI) ([]int64, error) {
	return client.CharacterImplants(ctx)
}

// Implants lists the implants in a character's current clone.
func (s *Service) Implants(ctx context.Context, in ImplantsInput) (ImplantsOutput, error) {
	const what = "list character implants"
	client, err := character.Open(ctx, s.characters, s.openCharacter, in.CharacterID, what)
	if err != nil {
		return ImplantsOutput{}, err
	}
	ids, err := ReadImplants(ctx, client)
	if err != nil {
		return ImplantsOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	return ImplantsOutput{CharacterID: in.CharacterID, ImplantTypeIDs: ids}, nil
}
