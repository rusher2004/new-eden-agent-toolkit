// Package build answers the industry questions that read what a player owns
// or what the game publishes: a character's or corporation's industry jobs and
// blueprints, every industry facility, every system's cost indices, and the
// facility profiles saved in neat's config. Its operations are exposed by the
// MCP server and the CLI through operation.Operation.
package build

import (
	"context"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"

	"github.com/rusher2004/new-eden-agent-toolkit/config"
	"github.com/rusher2004/new-eden-agent-toolkit/operation"
)

// characterESI is the ESI calls Service makes as a logged-in character.
type characterESI interface {
	characterJobsESI
	corporationJobsESI
	characterBlueprintsESI
	corporationBlueprintsESI
}

// publicESI is the public ESI calls Service makes.
type publicESI interface {
	IndustryFacilities(ctx context.Context) ([]esiapi.IndustryFacilitiesGetInner, error)
	industrySystemsESI
}

// configStore is the config calls Service makes: Load for the logged-in check
// and the profile list, Update to delete a profile under the store's lock.
// *config.Store satisfies it.
type configStore interface {
	Load() (config.Config, error)
	Update(change func(*config.Config) error) ([]config.Change, error)
}

// typeNames resolves type IDs to names for the additive *TypeName fields.
type typeNames interface {
	TypeNames(ctx context.Context, ids []int64) map[int64]string
}

// placeNames resolves region, system and station IDs to names for the
// additive *Name fields.
type placeNames interface {
	RegionNames(ctx context.Context, ids []int64) map[int64]string
	SystemNames(ctx context.Context, ids []int64) map[int64]string
	StationNames(ctx context.Context, ids []int64) map[int64]string
}

// Service holds the build operations that read.
type Service struct {
	openCharacter func(ctx context.Context, characterID int32) (characterESI, error)
	openPublic    func() publicESI
	store         configStore
	types         typeNames
	names         placeNames
}

// New returns a Service. openCharacter builds a character's ESI client and
// openPublic the public one, store is the config store (the logged-in
// character registry and the saved facility profiles), types resolves type
// names and names region, system and station names. It is generic so callers
// outside the package can pass concrete values without naming the unexported
// interfaces.
func New[C characterESI, P publicESI, S configStore, T typeNames, N placeNames](
	openCharacter func(ctx context.Context, characterID int32) (C, error),
	openPublic func() P,
	store S, types T, names N,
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
		store:      store,
		types:      types,
		names:      names,
	}
}

// Operations wraps each method as an operation.Operation.
func (s *Service) Operations() []operation.Operation {
	return []operation.Operation{
		operation.New("list_character_industry_jobs",
			"List a logged-in EVE Online character's industry jobs.",
			operation.Read, s.CharacterJobs),
		operation.New("list_corporation_industry_jobs",
			"List a corporation's industry jobs, using a logged-in character's roles to authorize.",
			operation.Read, s.CorporationJobs),
		operation.New("list_character_blueprints",
			"List a logged-in EVE Online character's blueprints.",
			operation.Read, s.CharacterBlueprints),
		operation.New("list_corporation_blueprints",
			"List a corporation's blueprints, using a logged-in character's roles to authorize.",
			operation.Read, s.CorporationBlueprints),
		operation.New("list_industry_facilities",
			"List every industry facility in the game (public data, no character required).",
			operation.Read, s.Facilities),
		operation.New("list_industry_systems",
			"List industry cost indices for every solar system (public data, no character required).",
			operation.Read, s.Systems),
		operation.New("list_facility_profiles",
			"List saved facility profiles.",
			operation.Read, s.ListProfiles),
		operation.New("delete_facility_profile",
			"Delete a saved facility profile from neat's local config.",
			operation.Write, s.DeleteProfile),
	}
}

// pageOrFirst is the page an output reports: page 1 when none was asked for.
func pageOrFirst(page int32) int32 {
	if page <= 0 {
		return 1
	}
	return page
}
