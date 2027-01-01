package mcp

import (
	"context"
	"errors"
	"testing"

	"github.com/zalando/go-keyring"

	"github.com/rusher2004/new-eden-agent-toolkit/config"
	"github.com/rusher2004/new-eden-agent-toolkit/sde"
)

// errBoom is the error the internal tests' fakes fail with.
var errBoom = errors.New("boom")

// noTypesSDE is a typeNameCache that knows no types: every lookup misses, so
// name enrichment adds nothing.
type noTypesSDE struct{}

func (noTypesSDE) Type(context.Context, string, int64) (sde.Type, bool, error) {
	return sde.Type{}, false, nil
}

// newTestStoreWithCharacter is a config store holding one logged-in character,
// 7 "Test Pilot", with the keychain mocked.
func newTestStoreWithCharacter(t *testing.T) *config.Store {
	t.Helper()
	keyring.MockInit()
	store := config.NewStoreAt(t.TempDir() + "/config.json")
	if err := store.Save(config.Config{Characters: []config.Character{{ID: 7, Name: "Test Pilot"}}}); err != nil {
		t.Fatalf("store.Save: %v", err)
	}
	return store
}
