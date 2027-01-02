# CLI Plan 4: Cross-Process Safety Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Make several `neat` processes (parallel CLI calls, plus `neat mcp`) safe to run at once: a cross-process lock for config writes, safe token refresh, and an SDE freshness window so each command skips the network check.

**Architecture:** One small `filelock` package wraps an advisory OS file lock that works on Linux, macOS and Windows and is released by the OS when a process dies. `config`, `sso` and `sde` each take it around the work that must not interleave, beside the in-process mutexes they already have. The SDE gains a persisted "last checked" time and a retry delay for each source (the dump and each EVE Ref dataset).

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
2. **Lock API: `filelock.Acquire(ctx, path string, timeout time.Duration) (release func() error, err error)`.** It creates the parent directory (mode 0700) and the lock file (0600), retries until `ctx` ends or `timeout` passes, and returns an error wrapping `ErrTimeout` and naming the path on timeout. Lock files are never deleted (deleting races with waiters). Named `Acquire`, not `New`, so `ifaceaudit`'s `CONCRETE_CTOR` rule doesn't apply. A process's own second `Acquire` on a path it holds does not get through, so no code path may take a lock it already holds (rulings 4, 7 and 8).
3. **Config: one lock file, `~/.neat/config.lock`, for the whole config store, always taken before any per-file mutex.** `config.json` and the six YAML files are written in one `saveChanges`, so one lock around `Update`/`Save`/`SaveChanges` from load to save is the whole fix. The lock order is fixed: `config.lock` (in-process mutex, then the file lock), then `lockFile(config.json)` and the YAML files' `lockFile`s. `migrate`, `seedHubs`, `saveFile` and `yamlList.sync` already take the per-file mutexes and must never wait for `config.lock` while holding one.
4. **`Load` is split in two.** The internal `load` assumes `config.lock` is held whenever it has to write, and never acquires it; `Update` (which already holds the lock) calls `load`. The public `Load` reads without the lock, and only when a migration or hub seeding is due does it take `config.lock`, re-check under it, then call the same internal write steps. An up-to-date install never locks on `Load`, so read-only commands don't wait on a writer, and no call path acquires `config.lock` twice.
5. **What a failed lock means in `Load`.** Failing to get the lock for hub seeding keeps today's behavior: log a warning, return the built-in hubs from memory, try again next load ("loading must work even where neat can't write"). Failing to get it for a migration returns a wrapped error, as a failed migration write does today. `Update`, `Save` and `SaveChanges` always return a lock failure.
6. **Temp files become unique, and the rename tolerates Windows readers.** `config.json.tmp`, each YAML file's `.tmp` and `SavePlan`'s plain `WriteFile` use fixed names two processes would share. They use `os.CreateTemp` in the same directory and rename, as `sde` and `analytics` already do; `SavePlan` becomes atomic too. On Windows, Go opens files for reading without `FILE_SHARE_DELETE`, so a rename over a file another process is reading fails. Renames go through one helper in `config` that retries a bounded time (20 ms steps, up to 2 s) on a Windows sharing or access error and returns the last error after that; the non-Windows build renames once. Unlocked readers stay unlocked.
7. **Token refresh: one lock file per character, `~/.neat/locks/character-<id>.lock`.** The lock is for refreshes only: `persistingTokenSource` keeps the last access token it got, and `Token` returns it without the lock or a keychain read while it is valid (`esi.NewClient` calls `Token` through `GrantedScopes` for every authenticated operation, so locking there would make a stuck refresh fail calls that need none). When a refresh is needed, `Token` takes the lock, checks again whether another goroutine has just refreshed, then re-reads the keychain's refresh token. If the read fails (including `creds.ErrNotFound`, meaning another process removed the character), `Token` returns that error wrapped and neither refreshes nor saves. If the stored token differs from the one this source holds, another process rotated it, so restart the base source from the stored token instead of refreshing with a dead one. Then refresh and persist as today. FC's docs say refresh tokens are reusable, so today's risk is small; this closes it without relying on that.
8. **Token lock order and duration.** `RemoveCharacter` and `replaceCharacterRefreshToken` take the character's file lock first and `clientCacheMu` second, and no code waits for a file lock while holding `clientCacheMu`, so one character's refresh never stalls `AuthenticatedClient` for another. That includes waiting indirectly: `AuthenticatedClient` holds `clientCacheMu` while `matchesKeychain` takes the source's `mu`, so `Token` never holds `mu` while it waits for the file lock or sends the refresh request. It holds `mu` only to read or set its own fields and, as today, across saving a rotated token and updating `lastSaved`, so `matchesKeychain` can't mistake the rotation for another login. The refresh request gets its own 30-second HTTP timeout (today it has none), set on a client only the token source uses: `oauth2.NewClient` copies `Timeout` from its context's client, so setting it on the shared `userAgentClient` would limit every ESI call too. And the character lock's timeout is 45 seconds, so a stuck refresh makes waiters fail with an error wrapping `filelock.ErrTimeout` instead of hanging. `oauth2.TokenSource.Token()` takes no context, so the wait ignores cancellation: the first Ctrl-C only cancels the command's context (`cli/build.go` uses `signal.NotifyContext`) and takes effect once the wait and any refresh end, at most 75 seconds later; a second one kills the process, and the OS releases its lock.
9. **`sso` learns the lock directory through a parameter,** threaded from the composition root (`commands`) through `esi.NewClient`'s opener, rather than a package variable. The implementer picks the exact signature; the constraint is that `sso` never resolves `~/.neat` itself.
10. **SDE window: 6 hours, with a separate check time per source.** The dump's `checkedAt` lives in `meta.json`; each EVE Ref dataset's `checkedAt` lives with its values in `everef.json`. Each source follows the same rules:
    - A check that finishes (version unchanged, or the update downloaded and installed) stores `checkedAt = now`.
    - A check that fails (the version request, the download or the rename) stores `retryAfter = now + 15 minutes` and leaves `checkedAt`. The old cache keeps serving. Inside `checkedAt + 6h` or before `retryAfter`, the source is not checked, so a Windows rename refused by a running `neat mcp` costs one attempt per 15 minutes, not one 176 MB download per command, and a failed update is never reported as fresh.
    - A first run whose EVE Ref fetch fails leaves `Radius`, `AllianceID` and `SofDNA` empty until `retryAfter` passes; that is today's best-effort behavior with a delay added.
    - A schema bump (`schemaVersion`, or `supplementsVersion` for `everef.json`), a missing or unreadable file, or a missing or unusable database counts as outside the window, whatever `checkedAt` says.
    - `retryAfter` still applies to a `schemaVersion` bump while a usable database is open, so a refused rename after a neat upgrade doesn't download the dump again on every command. A failed update stores `retryAfter` but keeps the old `schemaVersion` and `dumpVersion`, so the update stays due. With no usable database the dump's `retryAfter` is ignored and the next command retries, as today.
11. **Inside the window the SDE still loads everything.** `syncSupplements` is also what loads `everef.json` into `typeRadii`, `raceAlliances` and `graphicSofDNA`. Inside the window it still reads the saved file and sets those fields; it skips only the index and archive requests.
12. **SDE sync lock: `<sde dir>/sync.lock`, taken only when a check is due, after the existing database is open.** `sync` reads `meta.json` and opens `eve.db` first, as it does today. If no source is due, it takes no lock. If one is due, it closes the database before waiting for the lock, because the holder may replace the file: an open handle would block the holder's rename on Windows, and elsewhere would keep reading the replaced file. Once it has the lock it opens `eve.db` again (or for the first time, if the holder just created it), re-reads `meta.json` and `everef.json` (another process may have just finished), and checks only what is still due. If it can't get the lock, it also reopens the database and loads the saved EVE Ref values before returning. The lock timeout is 20 minutes, above the longest legitimate holder (the dump and the two archives each have a 5-minute HTTP timeout, about 15 minutes in all), and the wait honors `ctx`. If the lock can't be had but the reopened database is usable, `sync` returns the wrapped error and the store keeps serving the open database and the saved EVE Ref values; `ensureSynced` already logs it, and this is the existing documented path where lookups answer from the cache on disk when a sync fails, so `CLAUDE.md` gets no new exception. With no usable database, the error is returned as today.
13. **Not in scope:** locking `analytics.json` (already atomic, and the CLI sends no analytics), network filesystems, and the `neat mcp` in-memory SDE overlay.

## Review Focus

- **A crashed holder.** A process killed while holding a lock must not wedge the next one (test: a helper process killed mid-hold, then `Acquire` succeeds).
- **A lock that is never free.** A timeout returns an error naming the lock path, not a hang (test with a short timeout).
- **`Update` on a fresh or legacy install.** `Update` on an empty `~/.neat` and on a legacy `config.json` that needs migration and hub seeding completes without waiting on its own lock, and no two goroutines or processes deadlock on `config.lock` and a per-file mutex.
- **Read-only or missing `~/.neat`.** `Load` on an unwritable directory still returns the built-in hubs with a warning; a held `config.lock` with hubs still to seed does the same; `Acquire` on an unwritable directory returns a wrapped error, and read-only commands that never write create no lock files.
- **Windows readers during a rename.** Helper processes call `Load` in a loop while another runs `Update`; no `Update` fails (runs on every OS, and is the point of Windows CI).
- **An unchanged remote inside the window.** No network request is made at all, and `Radius`, `AllianceID` and `SofDNA` are still returned.
- **Partly failed syncs.** Dump HEAD fails; HEAD succeeds but the download or rename fails; the dump is fine but EVE Ref fails: each leaves the old cache serving, advances no `checkedAt`, sets `retryAfter`, and is not retried by the next command within 15 minutes.
- **A database replaced while waiting.** A process that waited for `sync.lock` while another installed the dump answers lookups from the new file, on a first install and after a schema bump, and holds no open handle that could block the other's rename while it waits.
- **A usable SDE and a lock that can't be had.** A held or unwritable `sync.lock` leaves lookups answering from the existing database.
- **A corrupt or missing `meta.json` or `everef.json`.** Behaves as "never checked": checks and rewrites it.
- **A removed character during a refresh.** A refresh waiting on the lock while another process removes the character returns the keychain error and saves nothing.
- **A valid token needs no lock.** A held character lock doesn't delay a source whose access token is still valid.
- **A stuck token endpoint.** A second source waiting on the character lock gets an error wrapping `filelock.ErrTimeout`, and `AuthenticatedClient` for another character still returns promptly while `RemoveCharacter` waits, and while `AuthenticatedClient` is called again for the stuck character.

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
  - `TestUpdateOnFreshAndLegacyInstall`: `Update` on an empty directory and on a legacy `config.json` (old `characters` and `facilityProfiles` sections, no hubs yet) returns in well under the lock timeout and leaves migrated, seeded files.
  - `TestLoadSeedingFailureKeepsBuiltinHubs`: with `config.lock` held, and separately with an unwritable directory, `Load` returns the built-in hubs without an error; a pending migration under the same conditions returns a wrapped error.
  - `TestLoadDuringUpdateNeverFails`: helper processes loop `Load` while another loops `Update`; no call on either side fails.
- [ ] **Step 2: Run** and expect the first test to fail.
- [ ] **Step 3: Implement** rulings 3 to 6: `lockUpdates` returns a release that holds the in-process mutex and the file lock; split `Load` into `Load` and `load`; unique temp files and the rename helper in `writeFile`, `yamlList.write` and `SavePlan`.
- [ ] **Step 4: Run** `go test ./config ./commands` and expect PASS.
- [ ] **Step 5: Docs and commit:** change the `config/` row's "The lock is in-process only, so two `neat mcp` processes writing at once can still lose a change" to describe `config.lock`; `docs/README.md`; `VERSION` 0.38.0, CHANGELOG, `go generate ./...`; commit. Open PR A (tasks 1 and 2) against `main`.

### Task 3: safe token refresh across processes

**Files:**
- Modify: `sso/client.go`, `sso/client_test.go` or `client_internal_test.go`, `esi/` opener wiring, `commands/` composition root

**Interfaces:**
- Consumes: `filelock.Acquire`.
- Produces: `AuthenticatedClient`, `RemoveCharacter` and the login's token save take the lock directory (ruling 9); exact signatures are the implementer's, stated in the PR.

- [ ] **Step 1: Write the failing tests** (mock keychain via `keyring.MockInit()`, a fake token endpoint):
  - `TestRefreshUsesTokenRotatedByAnotherProcess`: the keychain holds a newer refresh token than the source loaded; `Token()` refreshes with the newer one (the fake endpoint rejects the old one).
  - `TestRefreshesOfOneCharacterAreSerialized`: two sources for one character refresh concurrently; the fake endpoint sees them one at a time.
  - `TestRemoveCharacterWaitsForRefresh`: a held character lock delays `RemoveCharacter` until released, and `AuthenticatedClient` for a different character returns promptly meanwhile.
  - `TestRefreshAfterRemovalFails`: the character's token is deleted while a refresh waits for the lock; `Token()` returns an error wrapping `creds.ErrNotFound`, the endpoint sees no request, and nothing is saved.
  - `TestStuckRefreshTimesOutWaiters`: a token endpoint that never answers; the first refresh fails at its 30-second timeout (lowered through a test hook), and a second source gets an error wrapping `filelock.ErrTimeout`. The client for ESI calls still has no timeout of its own.
  - `TestValidTokenNeedsNoLock`: the character's lock is held by the test; a source whose access token is still valid returns it at once, with no request to the endpoint.
  - `TestStuckRefreshDoesNotStallOtherCharacters`: while character A's refresh is stuck, `AuthenticatedClient` is called for A again and for B; both return promptly.
- [ ] **Step 2: Run** and expect failures.
- [ ] **Step 3: Implement** rulings 7 to 9 and thread the lock directory from `commands`.
- [ ] **Step 4: Run** `go test ./sso ./esi ./commands` and expect PASS.
- [ ] **Step 5: Docs and commit:** `sso/` row in `CLAUDE.md`, `docs/README.md`, `VERSION` 0.39.0, CHANGELOG; commit. Open PR B against PR A.

### Task 4: SDE check window and sync lock

**Files:**
- Modify: `sde/sync.go`, `sde/store.go` (`storeMeta`, constructor option), `sde/everef.go` (skip inside the window), `sde/sync_test.go`, `sde/everef_test.go`

**Interfaces:**
- Consumes: `filelock.Acquire`.
- Produces: `storeMeta.CheckedAt` and `storeMeta.RetryAfter` (`time.Time`, `json:"checkedAt"`/`json:"retryAfter"`), the same two fields on each dataset in `everef.json` (bumping `supplementsVersion`); option `sde.WithClock(func() time.Time)`; consts `checkWindow = 6 * time.Hour`, `retryDelay = 15 * time.Minute` and `syncLockTimeout = 20 * time.Minute`.

- [ ] **Step 1: Write the failing tests** in `sync_test.go`:
  - `TestSyncSkipsChecksInsideWindow`: after one sync, a second `Store` over the same directory 1 hour later makes zero requests to the fake dump, reference-data and esi-scrape servers, and still returns a type's `Radius`, a race's `AllianceID` and a graphic's `SofDNA`.
  - `TestSyncChecksAfterWindow`: 7 hours later it sends the version check, and `checkedAt` advances even when the ETag is unchanged.
  - `TestFailedChecksSetRetryAfter`: three cases (HEAD fails; HEAD succeeds but the download fails; the dump is fine but EVE Ref fails): each keeps the old cache, leaves `checkedAt`, sets `retryAfter` 15 minutes out, and a second `Store` 5 minutes later makes no request while one 16 minutes later retries. Two more cases: a schema bump whose download fails with a usable old database also waits for `retryAfter`, and a failed first download with no database is retried by the next `Store` at once.
  - `TestLockFailureKeepsUsableCache`: `sync.lock` held by the test and a check due; lookups still answer from the existing database and saved EVE Ref values, and the sync error wraps `filelock.ErrTimeout`.
  - `TestSchemaBumpIgnoresWindow`: a `meta.json` with an older `schemaVersion` re-downloads inside the window.
  - `TestCorruptMetaCountsAsNeverChecked`.
  - `TestConcurrentStoresDownloadOnce`: two helper processes open the same directory against a fake server that counts dump downloads; it sees one, and both processes then look up a type successfully. Run it from an empty directory and from an older `schemaVersion` whose `invTypes` lacks a column `Type` reads.
- [ ] **Step 2: Run** and expect failures.
- [ ] **Step 3: Implement** rulings 10 to 12. `sync` opens the existing database and reads `meta.json` and `everef.json` first; only when a source is due, it closes the database, takes the lock, reopens the database (also when the lock fails), re-reads both files, and checks only what is still due; supplements load `everef.json` into the store fields whether or not they are checked.
- [ ] **Step 4: Run** `go test ./sde ./commands` and expect PASS; `GOOS=windows go vet ./...`.
- [ ] **Step 5: Docs and commit:** `sde/` row in `CLAUDE.md` (one process-lifetime check becomes "at most once per window across processes"), `docs/README.md`, the spec's status line, `VERSION` 0.40.0, CHANGELOG; commit. Open PR C against PR B.
