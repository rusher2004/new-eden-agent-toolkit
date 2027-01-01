// Package character answers questions about EVE characters: which ones neat has
// logged in (Known, the one check domain packages and the MCP tools share),
// and what ESI says about them. Info's operations are exposed by the MCP
// server and the CLI through operation.Operation.
package character

import (
	"errors"
	"fmt"

	"github.com/rusher2004/new-eden-agent-toolkit/config"
)

// ErrNotFound is returned (wrapped) when a character ID is not among the
// logged-in characters.
var ErrNotFound = errors.New("character not found")

// loader is the one config call Known makes. *config.Store satisfies it.
type loader interface {
	Load() (config.Config, error)
}

// Known reports whether characterID is a logged-in character in store. It is
// generic over the unexported loader so callers outside the package can pass a
// value without naming the interface.
func Known[L loader](store L, characterID int32) (bool, error) {
	cfg, err := store.Load()
	if err != nil {
		return false, fmt.Errorf("load config: %w", err)
	}
	for _, c := range cfg.Characters {
		if c.ID == characterID {
			return true, nil
		}
	}
	return false, nil
}

// Targets returns the characters an operation runs for: the ones asked for,
// each once and in that order, or every logged-in character when none is.
func Targets(cfg config.Config, ids []int32) ([]config.Character, error) {
	if len(ids) == 0 {
		return cfg.Characters, nil
	}
	out := make([]config.Character, 0, len(ids))
	seen := make(map[int32]bool, len(ids))
	for _, id := range ids {
		if seen[id] {
			continue
		}
		seen[id] = true
		c, ok := cfg.Character(id)
		if !ok {
			return nil, fmt.Errorf("character %d: %w", id, ErrNotFound)
		}
		out = append(out, c)
	}
	return out, nil
}
