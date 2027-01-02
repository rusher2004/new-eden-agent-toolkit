package mcp

import "github.com/rusher2004/new-eden-agent-toolkit/character"

// ErrCharacterNotFound is returned (wrapped) when a tool is called with a
// character ID that isn't in the local config.
var ErrCharacterNotFound = character.ErrNotFound
