package build

import (
	"context"

	"github.com/rusher2004/new-eden-agent-toolkit/config"
	"github.com/rusher2004/new-eden-agent-toolkit/operation"
)

// ProfilesInput is list_facility_profiles' input: none.
type ProfilesInput struct{}

// ProfilesOutput is the saved facility profiles, in file order.
type ProfilesOutput struct {
	Profiles []config.FacilityProfile `json:"profiles"`
}

// ListProfiles returns the saved facility profiles.
func (s *Service) ListProfiles(_ context.Context, _ ProfilesInput) (ProfilesOutput, error) {
	cfg, err := s.store.Load()
	if err != nil {
		return ProfilesOutput{}, err
	}
	return ProfilesOutput{Profiles: cfg.FacilityProfiles}, nil
}

// ProfileNameInput is delete_facility_profile's input.
type ProfileNameInput struct {
	Name string `json:"name" jsonschema:"the profile's name"`
}

// DeletedOutput names what was deleted.
type DeletedOutput struct {
	Deleted string `json:"deleted"`
}

// DeleteProfile deletes a saved facility profile. It finds out whether the
// name exists inside the store's lock, so a missing one changes nothing.
func (s *Service) DeleteProfile(_ context.Context, in ProfileNameInput) (DeletedOutput, error) {
	if _, err := s.store.Update(func(cfg *config.Config) error {
		return operation.BadInput(cfg.DeleteFacilityProfile(in.Name))
	}); err != nil {
		return DeletedOutput{}, err
	}
	return DeletedOutput{Deleted: in.Name}, nil
}
