# CLI Plan 4: Cross-Process Safety Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Make several `neat` processes (parallel CLI calls, plus `neat mcp`) safe to run at once: a cross-process lock for config writes, safe token refresh, and an SDE freshness window so each command skips the network check.

**Architecture:** One small `filelock` package wraps an advisory OS file lock that works on Linux, macOS and Windows and is released by the OS when a process dies. `config`, `sso` and `sde` each take it around the work that must not interleave, beside the in-process mutexes they already have. The SDE gains a persisted "last checked" time in `meta.json`.

**Tech Stack:** Go 1.26, `github.com/gofrs/flock` (new dependency; it wraps `flock(2)` and `LockFileEx`), standard library tests.

**Spec:** `docs/superpowers/specs/2026-11-25-cli-interface-design.md`, sections "Concurrent config writes", "Token refresh", "SDE freshness" and "Cross-process minimum". The spec leaves the lock mechanism and the freshness window to the builder; the choices below are that decision.

## Global Constraints

- The lock must work on Windows, which CI runs (spec, "Cross-process minimum").
- A sync does the same work as today; only the decision to check is new (spec, "SDE freshness": "without changing what a sync does").
- No behavior change for MCP clients, the golden `commands/testdata/tools.golden.json` (277 tools) stays unchanged and is never run with `-update`, and `docs/reference/tools.md` must not change.
- `--help` and usage errors touch nothing: no lock, no keychain, no network (spec, "Keychain and startup cost").
- Errors are wrapped with context; lower layers never log-and-continue (CLAUDE.md "Go standards"). No new fallbacks.
- Tests: standard library only, external packages, never the real keychain, `~/.neat` or the network; a test that sets `HOME` also sets `USERPROFILE`.
- Every PR bumps `VERSION` (trailing newline), adds a `claude_resources/neat/CHANGELOG.md` entry, runs `go generate ./...`, and carries its own doc updates (CLAUDE.md rows, `docs/README.md`). CI uses go1.26.1: run `GOTOOLCHAIN=go1.26.1 go fix ./...` before every push.

## Rulings

1. **Mechanism: `gofrs/flock`, wrapped once.** Hand-written `flock`/`LockFileEx` needs build-tagged code that only Windows CI would exercise. A wrapper package keeps the dependency in one place. `x/sys` is already indirect.
2. **Lock API: `filelock.Acquire(ctx, path string, timeout time.Duration) (release func() error, err error)`.** It creates the parent directory (mode 0700) and the lock file (0600), retries until `ctx` ends or `timeout` passes, and returns an error naming the path on timeout. Lock files are never deleted (deleting races with waiters). Named `Acquire`, not `New`, so `ifaceaudit`'s `CONCRETE_CTOR` rule doesn't apply.
3. **Config: one lock file, `~/.neat/config.lock`, for all of the config store.** `config.json` and the six YAML files are written in one `saveChanges`, so one lock around `Update`/`Save`/`SaveChanges` from load to save is the whole fix, and avoids lock-ordering between per-file locks. The in-process mutexes stay (a flock held twice by one process would not exclude, and waiting on the mutex first keeps goroutines from each opening the file).
4. **`Load` locks only when it must write.** `Load` migrates old `config.json` sections and seeds built-in hubs, which write. It reads without the lock and takes it only to do those writes, re-checking under the lock. An ordinary `Load` on an up-to-date install never locks, so read-only commands don't wait on a writer.
5. **Temp files become unique.** `config.json.tmp`, each YAML file's `.tmp` and `SavePlan`'s plain `WriteFile` use fixed names two processes would share. They use `os.CreateTemp` in the same directory and rename, as `sde` and `analytics` already do. `SavePlan` becomes atomic too.
6. **Token refresh: one lock file per character, `~/.neat/locks/character-<id>.lock`.** Inside `persistingTokenSource.Token`, under the lock, re-read the keychain's refresh token; if it differs from the one this source holds, another process rotated it, so restart the base source from the stored token instead of refreshing with a dead one. Then refresh and persist as today. `replaceCharacterRefreshToken` and `RemoveCharacter` take the same lock around their keychain write. FC's docs say refresh tokens are reusable, so today's risk is small; this closes it without relying on that.
7. **`sso` learns the lock directory through a parameter,** threaded from the composition root (`commands`) through `esi.NewClient`'s opener, rather than a package variable. The implementer picks the exact signature; the constraint is that `sso` never resolves `~/.neat` itself.
8. **SDE window: 6 hours, persisted as `checkedAt` in `meta.json`.** Within the window, with a matching `schemaVersion` and a database that opens, `sync` skips the dump version check and the EVE Ref index checks. A successful check, whether or not the version changed, stores the new time. A failed check stores nothing. The window is a constant in `sde/sync.go`; a `sde.WithClock` option on `OpenAt`/`Open`'s constructor (whichever exists) fakes time in tests.
9. **SDE sync lock: `<sde dir>/sync.lock`, held across `sync`.** Without it, two first-run processes each download 176 MB. The second waits (timeout 10 minutes, ctx-aware), then finds fresh meta and skips the work.
10. **Not in scope:** locking `analytics.json` (already atomic, and the CLI sends no analytics), network filesystems, and the `neat mcp` in-memory `SDE` overlay.

## Review Focus

- **A crashed holder.** A process killed while holding a lock must not wedge the next one (tests: a helper process killed mid-hold, then `Acquire` succeeds).
- **A lock that is never free.** A timeout returns an error naming the lock path, not a hang (test with a short timeout).
- **Waiting on a long SDE download.** The second process's wait honors `ctx` cancellation and reports why it waited.
- **Read-only or missing `~/.neat`.** `Acquire` on an unwritable directory returns a wrapped error, and read-only commands that never write don't create lock files.
- **Windows rename over an open file.** The YAML and `config.json` rename still works while another process holds the lock file open (CI's Windows run covers it).
- **An unchanged remote inside the window.** No network request is made at all (test with a fake server that counts requests).
- **A corrupt or missing `meta.json`.** Behaves as "never checked": checks and rewrites it.

---

### Task 1: `filelock` package

**Files:**
- Create: `filelock/filelock.go`, `filelock/filelock_test.go`
- Modify: `go.mod`, `go.sum`, `tools/archaudit` (only if the audit needs the package classed; it is a leaf helper importing no neat package)

**Interfaces:**
- Produces: `func Acquire(ctx context.Context, path string, timeout time.Duration) (release func() error, err error)`; `var ErrTimeout = errors.New("timed out waiting for lock")`, returned wrapped with the path.

- [ ] **Step 1: Write the failing tests** in `filelock_test.go` (package `filelock_test`):
  - `TestAcquireExcludesSecondHolder`: a second `Acquire` on the same path with a 100 ms timeout fails with `errors.Is(err, filelock.ErrTimeout)` while the first is held, and succeeds after `release()`.
  - `TestAcquireCreatesParentDirectory`: path under a not-yet-existing `t.TempDir()/a/b`.
  - `TestAcquireHonorsContext`: a cancelled ctx returns `context.Canceled`-wrapping error promptly.
  - `TestLockSurvivesHolderDeath`: re-run the test binary as a helper (`exec.Command(os.Args[0], "-test.run=^TestHelperHold$")` with env `FILELOCK_HELPER=<path>`); the helper acquires, prints `held`, then sleeps; the test waits for `held`, asserts a second `Acquire` times out, kills the helper, then asserts `Acquire` succeeds. `TestHelperHold` returns at once unless the env var is set.
- [ ] **Step 2: Run** `go test ./filelock` and expect a compile failure.
- [ ] **Step 3: Implement `Acquire`** with `flock.New(path).TryLockContext` under a context merged with `timeout`; wrap errors with the path; `release` returns the unlock error.
- [ ] **Step 4: Run** `go test ./filelock` and expect PASS. Also run `GOOS=windows go vet ./filelock`.
- [ ] **Step 5: Commit** `feat(filelock): cross-process advisory file lock`.

### Task 2: cross-process config writes

**Files:**
- Modify: `config/config.go`, `config/yamllist.go`, `config/store_test.go` (or the `config_test.go` matching each change), `docs`/`CLAUDE.md` rows for `config/`

**Interfaces:**
- Consumes: `filelock.Acquire`.
- Produces: no new exported API. `Update`, `Save`, `SaveChanges` and `SavePlan` keep their signatures. A lock failure surfaces as their returned error.

- [ ] **Step 1: Write the failing tests** (external package, `HOME` and `USERPROFILE` set):
  - `TestUpdateSerializesAcrossProcesses`: spawn N=4 helper processes (re-exec as in Task 1), each running `Update` 25 times that adds one distinct character; after all exit, `Load` holds all 100 characters. Fails today with lost updates.
  - `TestUpdateReportsLockTimeout`: hold `config.lock` from the test, call `Update` with the store's timeout lowered through an option `config.WithLockTimeout(d)` (add it; default 30 s); the error wraps `filelock.ErrTimeout` and names the path.
  - `TestLoadOnUpToDateInstallDoesNotLock`: hold `config.lock`, call `Load` on a saved store; it returns without waiting.
  - `TestSavePlanIsAtomic`: concurrent `SavePlan` of the same name from helpers leaves one complete file.
- [ ] **Step 2: Run** and expect the first test to fail.
- [ ] **Step 3: Implement** rulings 3 to 5: `lockUpdates` returns a release that holds the in-process mutex and the file lock; unique temp files in `writeFile`, `yamlList.write` and `SavePlan`; `Load` takes the lock only to write.
- [ ] **Step 4: Run** `go test ./config ./commands` and expect PASS.
- [ ] **Step 5: Docs and commit:** change the `config/` row's "The lock is in-process only, so two `neat mcp` processes writing at once can still lose a change" to describe `config.lock`; `docs/README.md`; `VERSION` 0.38.0, CHANGELOG, `go generate ./...`; commit. Open PR A (tasks 1 and 2) against `main`.

### Task 3: safe token refresh across processes

**Files:**
- Modify: `sso/client.go`, `sso/client_test.go` or `client_internal_test.go`, `esi/` opener wiring, `commands/` composition root

**Interfaces:**
- Consumes: `filelock.Acquire`.
- Produces: `AuthenticatedClient`, `RemoveCharacter` and the login's token save take the lock directory (ruling 7); exact signatures are the implementer's, stated in the PR.

- [ ] **Step 1: Write the failing tests** (mock keychain via `keyring.MockInit()`, a fake token endpoint):
  - `TestRefreshUsesTokenRotatedByAnotherProcess`: the keychain holds a newer refresh token than the source loaded; `Token()` refreshes with the newer one (the fake endpoint rejects the old one).
  - `TestRefreshesOfOneCharacterAreSerialized`: two sources for one character refresh concurrently; the fake endpoint sees them one at a time.
  - `TestRemoveCharacterWaitsForRefresh`: a held character lock delays `RemoveCharacter` until released.
- [ ] **Step 2: Run** and expect failures.
- [ ] **Step 3: Implement** ruling 6 and thread the lock directory from `commands`.
- [ ] **Step 4: Run** `go test ./sso ./esi ./commands` and expect PASS.
- [ ] **Step 5: Docs and commit:** `sso/` row in `CLAUDE.md`, `docs/README.md`, `VERSION` 0.39.0, CHANGELOG; commit. Open PR B against PR A.

### Task 4: SDE check window and sync lock

**Files:**
- Modify: `sde/sync.go`, `sde/store.go` (`storeMeta`, constructor option), `sde/everef.go` (skip inside the window), `sde/sync_test.go`, `sde/everef_test.go`

**Interfaces:**
- Consumes: `filelock.Acquire`.
- Produces: `storeMeta.CheckedAt time.Time` (`json:"checkedAt"`); option `sde.WithClock(func() time.Time)`; const `checkWindow = 6 * time.Hour`.

- [ ] **Step 1: Write the failing tests** in `sync_test.go`:
  - `TestSyncSkipsChecksInsideWindow`: after one sync, a second `Store` over the same directory 1 hour later makes zero requests to the fake dump, reference-data and esi-scrape servers.
  - `TestSyncChecksAfterWindow`: 7 hours later it sends the version check, and `checkedAt` advances even when the ETag is unchanged.
  - `TestFailedCheckDoesNotAdvanceCheckedAt`: a failing HEAD leaves `checkedAt` as it was.
  - `TestSchemaBumpIgnoresWindow`: a `meta.json` with an older `schemaVersion` re-downloads inside the window.
  - `TestCorruptMetaCountsAsNeverChecked`.
  - `TestConcurrentStoresDownloadOnce`: two helper processes open the same directory against a fake server that counts dump downloads; it sees one.
- [ ] **Step 2: Run** and expect failures.
- [ ] **Step 3: Implement** rulings 8 and 9. The version check and supplements run only outside the window; the lock wraps the whole `sync`; on acquiring it, re-read `meta.json` before deciding.
- [ ] **Step 4: Run** `go test ./sde ./commands` and expect PASS; `GOOS=windows go vet ./...`.
- [ ] **Step 5: Docs and commit:** `sde/` row in `CLAUDE.md` (one process-lifetime check becomes "at most once per window across processes"), `docs/README.md`, the spec's status line, `VERSION` 0.40.0, CHANGELOG; commit. Open PR C against PR B.
