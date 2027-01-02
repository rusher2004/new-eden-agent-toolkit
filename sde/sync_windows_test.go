package sde

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Another neat reading meta.json or everef.json makes Windows refuse to
// replace it. A sync waits for a brief reader, so a new dump it installed is
// recorded and the next process doesn't download it again.
func TestSyncRecordsUpdateDespiteWindowsReaders(t *testing.T) {
	f, dbPath := syncedCache(t)
	f.set("dump-2")
	now := testStart.Add(checkWindow)

	closed := make(chan error, 2)
	for _, name := range []string{"meta.json", supplementsFile} {
		r, err := os.Open(filepath.Join(filepath.Dir(dbPath), name))
		if err != nil {
			t.Fatal(err)
		}
		time.AfterFunc(700*time.Millisecond, func() { closed <- r.Close() })
	}
	err := process(t, f, dbPath, now)
	for range 2 {
		if cerr := <-closed; cerr != nil {
			t.Error(cerr)
		}
	}
	if err != nil {
		t.Fatalf("sync with readers: %v", err)
	}
	f.wantRequests(t, "sync with readers", headDump, getDump, refIndex, scrapeIndex)
	wantState(t, "sync with readers", dbPath, checkedAll("dump-2", now))
}
