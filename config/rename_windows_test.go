package config_test

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/rusher2004/new-eden-agent-toolkit/config"
)

// A program reading a file makes Windows refuse to replace it. Update waits
// for a brief reader and fails, leaving the file as it was, on one that
// stays.
func TestUpdateWaitsForWindowsReaders(t *testing.T) {
	dir := t.TempDir()
	store := config.NewStoreAt(filepath.Join(dir, "config.json"))
	addCharacter(t, store, 1)
	path := filepath.Join(dir, "characters.yaml")

	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	closed := make(chan error, 1)
	time.AfterFunc(300*time.Millisecond, func() { closed <- f.Close() })
	addCharacter(t, store, 2)
	if err := <-closed; err != nil {
		t.Fatal(err)
	}

	before := read(t, path)
	if f, err = os.Open(path); err != nil {
		t.Fatal(err)
	}
	_, err = store.Update(func(c *config.Config) error {
		c.UpsertCharacter(config.Character{ID: 3, Name: "Pilot 3"})
		return nil
	})
	if !errors.Is(err, syscall.ERROR_ACCESS_DENIED) && !errors.Is(err, syscall.Errno(32)) {
		t.Errorf("Update with a reader that stays = %v, want a sharing or access error", err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if got := read(t, path); got != before {
		t.Errorf("characters.yaml changed by the failed update:\n%s", got)
	}
	wantNoTempFiles(t, dir)
}
