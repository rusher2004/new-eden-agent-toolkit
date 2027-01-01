package mcp

import (
	"github.com/rusher2004/new-eden-agent-toolkit/character"
	"github.com/rusher2004/new-eden-agent-toolkit/config"
)

// --- shared existence-check helper for the private tools below ---

// configLoader is the one config call most tools make: read the saved config,
// usually to check that a character is logged in. The tool files share it;
// ones that write declare their own interface.
type configLoader interface {
	Load() (config.Config, error)
}

// ErrCharacterNotFound is returned (wrapped) when a tool is called with a
// character ID that isn't in the local config.
var ErrCharacterNotFound = character.ErrNotFound

// characterExists reports whether characterID is a logged-in character in store. It delegates to
// character.Known, the one implementation shared with the domain packages.
func characterExists(store configLoader, characterID int32) (bool, error) {
	return character.Known(store, characterID)
}
