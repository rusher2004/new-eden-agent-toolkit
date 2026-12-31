package character

import (
	"context"
	"fmt"
)

// Open returns the client of the logged-in character a lookup acts as. An
// unknown character fails with ErrNotFound before open is called. what names
// the lookup in errors ("list character contracts"); a config load error is
// returned as Known words it, which already says what failed. It is generic
// over the unexported loader, as Known is, so callers pass their own store
// without naming it.
func Open[L loader, C any](ctx context.Context, store L, open func(ctx context.Context, characterID int32) (C, error), characterID int32, what string) (C, error) {
	var zero C
	found, err := Known(store, characterID)
	if err != nil {
		return zero, err
	}
	if !found {
		return zero, fmt.Errorf("%s for character %d: %w", what, characterID, ErrNotFound)
	}
	client, err := open(ctx, characterID)
	if err != nil {
		return zero, fmt.Errorf("%s: %w", what, err)
	}
	return client, nil
}
