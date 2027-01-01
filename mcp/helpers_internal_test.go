package mcp

import (
	"testing"

	"github.com/zalando/go-keyring"

	"github.com/rusher2004/new-eden-agent-toolkit/config"
)

// characterStore returns a config store in a temporary directory holding
// chars. Tests of every tool file use it.
func characterStore(t *testing.T, chars ...config.Character) *config.Store {
	t.Helper()
	keyring.MockInit()
	store := config.NewStoreAt(t.TempDir() + "/config.json")
	if err := store.Save(config.Config{Characters: chars}); err != nil {
		t.Fatalf("store.Save: %v", err)
	}
	return store
}
