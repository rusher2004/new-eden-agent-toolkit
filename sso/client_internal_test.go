package sso

import (
	"context"
	"testing"
)

// TestRefreshContext_DetachesCancellation guards against a confirmed,
// reproduced bug: a token source keeps the context it's given at
// construction time and reuses it for every future refresh. If
// refreshContext didn't detach cancellation, cancelling the original
// (triggering-request) ctx would make every later refresh on the cached
// client fail with "context canceled" -- permanently, for the rest of the
// process's life, since the cache never rebuilds a client once created.
func TestRefreshContext_DetachesCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	refreshCtx := refreshContext(ctx, "test-agent")

	cancel()

	select {
	case <-refreshCtx.Done():
		t.Error("refreshCtx.Done() fired after cancelling the original ctx, want cancellation detached")
	default:
	}
}
