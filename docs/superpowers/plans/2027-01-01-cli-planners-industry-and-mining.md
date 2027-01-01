# CLI plan 3d: mining, industry, route, haul, ship, logistics and jump clones — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Move the last 41 tools out of `mcp/` so they run from both interfaces: `mining` (4), `build` (the industry tools, 20), `route` (5), `haul` (6), `ship` (2), `logistics` (3: overview, capabilities, inventory) and `clone`'s `list_jump_clones` (1). After it, all 277 tools run from the CLI, `mcp/planner.go` and the last `mcp.Add...` calls are gone, and `mcp/` holds only the adapter (`register.go`, `server.go`, `instructions.go`).

**Architecture:** Unchanged from plans 1 to 3c: logic in domain packages, `operation` as the contract, `mcp/` and `cli/` as thin adapters, `commands/` as the composition root. The one new thing is that the planners share code, so this plan splits `mcp/planner.go`'s `planner` struct and `Routing` across packages (rulings 1 to 4). `trade/` (plan 3b, which already split the pricing half of `planner`) and `structure/` are the worked examples; plan 3's "The recipe" (`2026-12-31-cli-first-areas.md`) says what a move is and applies unchanged.

**Tech Stack:** Go 1.26, `urfave/cli/v3`, `modelcontextprotocol/go-sdk` v1.8.0, `google/jsonschema-go`, `gonum` (the ore-mix linear program stays in `industry/`). No new dependencies.

**Spec:** `docs/superpowers/specs/2026-11-25-cli-interface-design.md`. **Paths and owner decisions:** `docs/superpowers/plans/2026-11-25-tool-package-assignment.md` (all 15 questions decided; the rows are the paths). **Tracking issue:** #60. **Survey of the code this plan rests on:** the author's and a read-only survey agent's read of `mcp/{industry,industry_tools,industry_plan,industry_profiles,industry_data,nav_tools,ship_tools,fitting,hulls,haul_ships,readiness,overview,location_assets,routes,character,corporation,planner,enrich}.go` and `commands/mcp_tools_{character,misc_small,planner,shared_esi}.go` at `77b08b1`. Line numbers drift, so grep before relying on one.

## This plan's place in the whole

Plan 3d is the last migration batch. After it: plan 4 (several neat processes at once: config lock on Windows, token refresh, SDE check window) and plan 5 (docs, skills, server instructions and the plugin switch to CLI-first). Until plan 5 the CLI is a preview: server instructions and skills don't change, and `mcp/instructions.go` keeps naming MCP tools.

Unlike 3c this batch is coupled. Every planner reaches the per-call `planner` struct (`mcp/planner.go`: caches for recipes, type basics, skills, facility filters, cost indices; its ESI, config and SDE interfaces; `Routing`). The survey counts `planner.esi` in 23 tools, `typeBasics` in 22, `requireCharacter` in 18, `skills` in 15. Two calls cross the clusters: `plan_build` calls `haulPlan` (`industry_plan.go`, twice), and `resolvePrefs` and `namedRoute` read `Routing`'s systems directly. The task order below is the dependency order: a task only needs what earlier tasks moved, and until Task 9 the unmoved `mcp/` code keeps calling the moved code through exported, domain-typed functions, so `go test ./...` is green after every task.

## Global Constraints

Everything in plans 1 to 3c's "Global Constraints" still binds. The ones most at risk here:

- `TestMCPToolListMatchesGolden` stays green, without `-update`, through every task. Placeholders render to exactly today's text for MCP clients; runtime text (errors, warnings) stays word for word the same for MCP clients. Three texts tell the caller which tool to run next, so they are reworded for the CLI and byte-identical for MCP (`CLAUDE.md`: an error that tells the caller what to run next implements `Worded`; plan 3b's ruling 3 did the same): `nav_tools.go`'s "save it with save_route first" is an `operation.NewWorded` error (Task 6, where `save_haul_profile` lives), and `readiness.go`'s `save_structure` hint and `overview.go`'s `update_character_details` hint are output text, not errors, so they are built with `operation.NamesFrom(ctx)` (Task 7).
- No behavior changes in a move, and **no new validation**: same checks, same order, same error text, same enrichment. Only `operation.BadInput(err)` markings (text byte-identical) and `operation.Worded` rewording are added. A bug found on the way gets its own issue.
- Domain packages never import `mcp`, `cli`, `commands`, the MCP SDK, urfave/cli or `net/http`. `cli` imports only `operation`. `archaudit` and `ifaceaudit` run in `go test ./...`.
- A domain package declares the small interfaces it needs and takes ESI openers, the SDE, the config store and the character registry through them. It names no `esi.Client`, `sde.Store` or `config.Store`. Operation input and output types carry no ESI model (`commands/operations_test.go`); ESI models such as `esiapi.RouteConnection` stay inside the package.
- A nil `*sde.Store` keeps working (`TestNewMCPServer_BuildsWithNilSDE`); `sde.ErrUnavailable` from a planning read comes back with today's text.
- **Write operations keep `Kind: Write`** and their descriptions keep saying what they change: `save_/delete_haul_profile`, `save_/delete_route`, `save_/delete_/calibrate_facility_profile` (under `~/.neat`) and `plan_build` (saves `~/.neat/plans/`). No test writes to the real `~/.neat` or reaches ESI; every write is tested against a fake store or a temp directory.
- Tests are standard library only, in external packages, pin full output JSON, and never touch the real keychain, `~/.neat` or the network. A test that sets `HOME` also sets `USERPROFILE`.
- Run the slow packages in parallel: `go test ./mcp ./commands ./cli ./operation` and the rest of the module as separate commands. `commands`' tests must stay fast (plan 3c's timeout: shared help root, per-case MCP registration); run `go test ./commands` for timing in every task and report it if it passes 15 seconds locally. Run `GOTOOLCHAIN=go1.26.1 go fix ./...` before every push.
- Before deleting a `mcp/*_internal_test.go`, grep every helper and fake it defines for users in surviving tests; move the shared ones to `mcp/helpers_internal_test.go` (green) first. The survey's list of shared ones: `characterStore`; `industryTestEnv`, `fakeIndustryESI`, `sellBook`, `useFakeESI`, `testPilot`, `testCorp`; `readinessEnv`, `reconPilot`, `carrierPilot`, `requirementsOf`, `stubSkills`; the blueprint, industry-job, industry-system and asset fakes; `toESIAssets`; and `planner_internal_test.go`'s `fakeESI` and `open*` family. A moved package writes its own small fakes in its own `_test.go`; nothing is exported from `mcp` for tests.

## Rulings this plan makes

Each is a plan decision the executor does not reopen. 1 departs from a sentence in plans 3 to 3c; the owner confirmed it in review (2027-01-01) on one condition, stated in the ruling. The others are small.

1. **Domain packages may import a lower domain package for logic, one way, with no cycles.** Plans 1 to 3c said domain packages import only `character` and `universe`, but the planners genuinely build on each other: `plan_build` calls the haul planner, a haul plan calls route search and a ship's hold, and the overview reads clones. The layering is `ship` < `route` < `haul` < `build`, `trade` < `route` (route search prices fuel through `trade.Pricer`), and `clone` < `logistics` (which also imports `ship`); `location` and `character` are imported by `haul`, `clone` and `logistics` for the shared place and target helpers (Task 6); `mining` is a leaf. `trade` already imports `structure`, `contract` and `clone` this way and `archaudit` doesn't forbid it, so this follows existing practice. Each import is of exported, plain-data functions, never of a `Service`. **Owner's condition: the project stays flat.** Every domain package is a top-level directory; none is nested inside another (no `haul/route/`), so an import shows a dependency, not a parent. Cost if wrong: the alternative is a shared `planning` package holding ship, route and haul logic, which is a worse name for no fewer imports.
2. **`mcp.Routing` becomes `route.Routing`** (with `NewRouting`, its `System`, `SystemIDs`, `RouteGraph` and a `routingSDE` interface it declares). `resolvePrefs` and `namedRoute`, which read its systems directly, become its methods. `SystemIDs`' quirk (it loads system 30000142 even for an empty name list) is kept. `commands/operations.go` and `commands/cli_test.go` (`fakeRouting`) change in the same task as the move. `trade` and `structure` keep their own small interfaces over it.
3. **The small per-call memo helpers are copied, the logic is not.** `planner.typeBasics`, `skills`, `typeName`, `characterName` and `requireCharacter` are thin per-call memos over SDE and ESI reads. Before copying one, the executor checks `universe`, `skill`, `character` and `trade` for an existing function doing the same work and uses it; only the few-line memo wrapper is written once per package (`trade.Pricer` set the precedent). The memo is per call, never per `Service`: two `Run`s must not share it, and a test proves the fake is read twice.
4. **SQL fixtures move to `sde/sdetest/testdata/`** in Task 4 (`dogma`, `industry` and `readiness` fixtures, about 120 KB), since `ship`, `route`, `haul`, `logistics` and `build` tests all use them and none may import `mcp`'s test data. The old copies are deleted when their last user moves.
5. **Clock, sleep and files are injected through exported options, not package variables.** `readiness.go`'s `var now = time.Now` becomes `clone.WithClock` and `logistics.WithClock` (the overview also reads `now()` for the clone cooldown, jump fatigue and the age of an online conflict); `overview.go`'s `sleepCtx` (the recheck wait, up to 65 seconds) becomes `logistics.WithSleep`; `build.WithClock` arrives in Task 8 (`calibrate_facility_profile` stamps `Calibration.ObservedAt` with `time.Now()`) and `plan_build`'s plan-file write in Task 9 goes through a small `planFiles` interface plus the same clock. CLAUDE.md's rule applies: fix the API, not the test, so external tests use the options. The real wiring is in `commands/operations.go`.
6. **`save_haul_profile` keeps its SDE read inside the `store.Update` closure** (`namedRoute`, under the config lock) exactly as today; a test pins that one `Update` happens and no second load does. Moving it out of the lock would be a behavior change.
7. **Forward-named tool text.** `ShipSpec.shipItemId` (Task 4) names `list_haul_ships` and `get_logistics_overview` (Tasks 6 and 7), so until then it stays literal in CLI help. `commands/cli_test.go`'s `allowedUntilMigrated` allows a name on one command per tool, so Task 4 extends its value to a list of commands (both ship commands) and Tasks 6 and 7 turn those names into placeholders and empty the map again. It is empty at the end of PR B.
8. **`list_haul_ships`' and `list_location_assets`' acting character is `--character`**, by `Paths`' `Flags` rename (assignment table, question B). `--character-ids` stays the characters to include. Their "corporationId and corporationCharacterId go together" errors are `BadInput` and `Worded` for the CLI ("--corporation and --character go together"), MCP text unchanged.
9. **Owner variants and the multi-owner tools.** `industry jobs` and `industry blueprints` use plan 2's variant rule (`--character`, or `--corporation` with the acting `--character`). `find-blueprints`, `check-stock` and `plan-build` are single operations, not variants: `characterId` is required in their input schemas and `corporationId` is an optional addition read through that character, so the flags are `--character [--corporation]` and `--corporation` alone is exit 2. (The assignment table's rows for these three say "--character | --corporation"; Task 9 corrects them.)
10. **Omitted stays omitted**, with `maxGates` the sharp case: `RoutePrefs.MaxGates` is a `*int` where nil is no limit and `0` is no gates. It is a field of the nested `prefs` object, which has no flag (`cli/flags.go` makes flags only for scalar and scalar-list fields), so it is reachable only through `--json`: a test pins that `prefs` without `maxGates` reaches the operation as nil and `"maxGates": 0` as `0`. `Notes`, `Preference` and `SecurityPenalty` are not inside `prefs`: `preference` and `securityPenalty` are top-level pointer fields of `get_route`, so they are real flags (`route plan --preference --security-penalty`, tested in Task 3: leaving out `--security-penalty` keeps it nil instead of sending `0` to ESI), and `notes` is a top-level pointer on the save tools. Real flags get the unset-flag test: `--preference`, `--security-penalty`, `--notes`, and `--use-implant` on `estimate-reprocessing` and `plan-build` only (`solve_ore_mix` is `--json` only, ruling 11, so its `useImplant` is tested through `--json`: absent stays nil, `false` is `false`). `PilotCanFly` and `ActiveImplants` are outputs, not inputs: they are absent when unread or not asked for, never `false` or an empty list. The CLI builds input only from set flags (plan 3c's `TestCLI_UnsetFlagsAreAbsentFromTheInput` is the pattern).
11. **Four commands take their whole input through `--json`.** `save_haul_profile` (required `prefs`), `plan_haul` (required `items`), `check_material_stock` (required `materials`) and `solve_ore_mix` (required `minerals`) have a required object or list field with no flag, and `cli/build.go`'s `jsonInput` refuses `--json` together with any input flag. So `haul profile save`, `haul plan`, `industry check-stock` and `industry solve-ore-mix` are run as `--json '{...}'` (or `--json -`) and tested that way; the flag lists below name the fields the JSON carries. Plan 3b did the same for `market quote` and `market hub compare`. The same holds for an optional nested field on an otherwise flag-driven command: `route plan`'s `connections`, `route plan-jump`'s `prefs` and `industry plan-build`'s `decisions` work as flags only while that field is absent; giving it means the whole input goes through `--json`.

## Review Focus

Failure modes no task's happy path covers; each has a test in the named task.

- **`prefs` without `maxGates` behaves as `0`** (no gates) or `--use-implant` unset becomes `false`: route and haul inputs through `--json`, facility and estimate inputs with real flags (Tasks 5, 6, 8).
- **A saved profile or route loses a field or its capitalization/notes** in the move (`save_haul_profile`, `save_route`, `save_facility_profile`, `calibrate`), or two saves race past the config lock (Tasks 5, 6, 8).
- **Something is saved when input is bad.** `save_route` and `save_facility_profile` check before calling `Update`: the fake store's `Update` count is 0 and the CLI exits 2. Deleting an unknown profile or route (`deleteProfileHandler`) and `save_haul_profile` with an unknown pinned system find out inside the `Update` closure (ruling 6): `Update` is called once, the closure returns the error and the config is unchanged (Tasks 2, 5, 6, 8).
- **`plan_build` saves its plan outside the config directory**, fails the whole call when the file can't be written (today it is the warning "plan not saved: ..."), or reuses a name (Task 9).
- **A per-call cache leaks across calls** (recipes, type basics, skills, cost indices), so a second run reads stale data, or a cache that was per call stops deduplicating within one call (every planner task).
- **`logistics overview` waits in a test, ignores a cancelled context while waiting, or loses `unread`** when one of its six parallel reads is refused (Task 7).
- **An owner variant or acting-character pair misbehaves**: `--corporation` without `--character` on jobs, blueprints, `haul ships` or `logistics inventory` is exit 2 and opens nothing (Tasks 2, 3, 6).
- **Help text names an MCP tool or shows `{{`** for any of the 41 (`TestCLIHelpHasNoPlaceholdersOrToolNames`), and the forward-named text in ruling 7 is turned into placeholders exactly when its target moves (Tasks 4, 6, 7).
- **A large or nested input is unusable from the CLI**: `plan_haul` items, `solve_ore_mix` minerals, `plan_build` decisions, `check_material_stock` materials and `ShipSpec` (`--modules` repeatable; `--ship-item` wins over `--ship-type` and `modules`, which are ignored, exactly as `resolveShip` does today, and no error is added: a wanted error is a separate issue) work through flags or `--json` (Tasks 4, 6, 9).

## File Structure

- `mining/mining.go`; `build/` (`jobs.go`, `blueprints.go`, `facilities.go`, `profiles.go` and, from Task 8, `recipe.go`, `estimate.go`, `ownership.go`, `orefit.go`, `plan.go`; split by what the code in `mcp/industry*.go` is about, one `Service`); `route/route.go` (get_route, saved routes, `Routing`, route planning) and `route/prefs.go`; `haul/haul.go` (plan, profiles), `haul/ships.go`, `haul/hulls.go`; `ship/ship.go` (`estimate_ship_hold`, `estimate_cyno` and the exported `Fit`, `JumpDrive`, `FitList`, `FitRule`, `HullClassGroups`, `IsFittedFlag`, the category constants); `logistics/inventory.go`, `logistics/overview.go`, `logistics/capabilities.go`; `clone/jumpclones.go` (plus `clone.JumpFromHere` and the clone-location helpers the overview also uses), each with tests.
- `asset/` gains the exported `CargoItem`, `TruncatedWarning` and the shared cap (`asset.MaxPages` already exists) that `list_location_assets` uses.
- `mcp/`: loses `industry.go`, `industry_tools.go`, `industry_plan.go`, `industry_profiles.go`, `industry_data.go`, `nav_tools.go`, `ship_tools.go`, `fitting.go`, `hulls.go`, `haul_ships.go`, `readiness.go`, `overview.go`, `location_assets.go`, `routes.go`, `character.go`, `corporation.go`, `planner.go`, `enrich.go` and their tests; keeps `register.go`, `server.go`, `instructions.go` and their tests. `commands/mcp_tools*.go` are deleted (no `Add...` call is left); `NewMCPServer` registers only `mcp.Register(s, Operations(d))`.
- `cli/paths.go`, `commands/operations.go`, `commands/cli_test.go`, `commands/operations_test.go`, `sde/sdetest/testdata/`: as in the recipe.

## Pull requests

Three stacked PRs, each with its own `VERSION` bump, `go generate ./...`, `CHANGELOG.md` entry and its own docs (`CLAUDE.md`'s package rows and migration paragraph, `docs/README.md`, the assignment table's rows and status line), as plans 3 to 3c did. `docs/reference/tools.md` must not change.

| PR | Tasks | Tools | Version | Players see |
|---|---|---|---|---|
| A | 1–3 | 14 | 0.35.0 | `neat industry` (mining, jobs, blueprints, facilities, systems, profile list and delete), `route plan`, `logistics inventory` (preview) |
| B | 4–7 | 15 | 0.36.0 | `neat ship`, `route`, `haul`, `logistics overview` and `capabilities`, `clone jump-clones` (preview) |
| C | 8–9 | 12 | 0.37.0 | The rest of `neat industry` (profiles, estimates, ore mix, plan-build): every tool now on the CLI (preview) |

No parallel implementers: shared registration and test files conflict. Tasks 6, 8 and 9 are the big ones (`nav_tools.go` is 976 lines, `industry_tools.go` 1109, `industry_plan.go` 643); use the most capable implementer for them.

---

### Task 1: `mining` (4 tools)

**Files:**
- Create: `mining/mining.go`, `mining/mining_test.go`
- Modify: `mcp/industry.go` (the mining types and handlers leave; the rest of the file stays for Task 2), `mcp/enrich.go` (`resolveMoonNames` only `industry.go` used: delete it and its test), `mcp/industry_internal_test.go`, `commands/operations.go`, `commands/mcp_tools_character.go`, `cli/paths.go`, `commands/cli_test.go`, `commands/operations_test.go`
- Create first (Step 0): `mcp/helpers_internal_test.go` with `characterStore` (used by the corporation, industry and location-assets tests)

**Interfaces:**
- Consumes: `character.Open`, `universe.Namer` (moon, system and type names), `operation.BadInput` where a tool rejects its own input.
- Produces: `mining.New(openESI, characters, types, names)` with `list_character_mining`, `list_corporation_mining_extractions`, `list_corporation_mining_observers`, `get_corporation_mining_observer_detail`. Types keep their JSON: `MiningLedgerEntry`, `MiningExtraction`, `MiningObserver`, `MiningObserverEntry`.

Paths: `industry mining --character --page`, `industry mining-observers --corporation --character --page`, `industry mining-observer --corporation --character --observer --page`, `industry moon-extractions --corporation --character --page`. `Groups` entry for `industry` (later tasks add leaves to it). The `get_corporation_mining_observer_detail` schema text naming `list_corporation_mining_observers` becomes a placeholder (same task, so it exists).

- [ ] **Step 0: Keep the `mcp` tests compiling:** create `mcp/helpers_internal_test.go` with `characterStore`; `go test ./mcp` green before anything else changes.
- [ ] **Step 1: Tests first** from the existing cases: every field mapping pinned as full JSON, pagination (`page`, and the totals the outputs carry), moon-name enrichment with a miss dropped (additive rule), the corporation variants passing the acting character, an unknown character as `character.ErrNotFound`, ESI errors with today's text.
- [ ] **Step 2: Implement, move and register** (parity case per operation; the ESI calls recorded identically through both interfaces). `industry.go` keeps only what Task 2 moves.
- [ ] **Step 3: Verify and commit:** `go generate ./...` leaves `docs/reference/tools.md` unchanged; `go vet`, `gofmt`, `GOTOOLCHAIN=go1.26.1 go fix ./...` leave nothing; `go test ./...` passes; the golden file is untouched.

### Task 2: `build` reads: jobs, blueprints, facilities, systems and two profile tools (8 tools)

**Files:**
- Create: `build/jobs.go`, `build/blueprints.go`, `build/facilities.go`, `build/profiles.go` (list and delete only), their tests
- Modify: `mcp/industry.go` (jobs, facilities, systems leave; the file is deleted), `mcp/character.go` (blueprints leave; keeps `configLoader`, `ErrCharacterNotFound` and `characterExists`, which the planner still uses until Task 9), `mcp/corporation.go` (deleted), `mcp/industry_profiles.go` (list and delete leave), `mcp/industry_data.go` and `mcp/planner.go` (redeclare the small ESI interfaces they took from the deleted files), `commands/operations.go`, `commands/mcp_tools_shared_esi.go`, `commands/mcp_tools_character.go`, `commands/mcp_tools_planner.go`, `cli/paths.go`, `commands/cli_test.go`, `commands/operations_test.go`

**Interfaces:**
- Consumes: `character.Open`, `universe.Namer`/`TypeNamer`, `operation.BadInput`.
- Produces: `build.New(...)` with `list_character_industry_jobs`, `list_corporation_industry_jobs`, `list_character_blueprints`, `list_corporation_blueprints`, `list_industry_facilities`, `list_industry_systems`, `list_facility_profiles`, `delete_facility_profile`. Exported for the unmoved `planner` until Task 9, each returning domain types and no ESI model: `build.ListIndustrySystems` (what `planner.costIndex` calls), and the blueprint and job list functions `find_owned_blueprints` and `check_material_stock` call. Types keep their JSON: `IndustryJob`, `IndustryFacility`, `IndustrySystem`, `CostIndex`, `Blueprint`, `CorporationBlueprint`, `FacilityProfileView`.

Paths: `industry jobs` (`--character` | `--corporation` with the acting `--character`, `--include-completed`, `--page`), `industry blueprints` (same owners, `--page`), `industry facilities`, `industry systems`, `industry profile list`, `industry profile delete --name`.

- [ ] **Step 1: Variant and public tests first** (ruling 9), in `commands/cli_test.go`: each merged command selects the right operation per owner flag; `--character` and `--corporation` together run the corporation operation with the acting character (`cli/variants.go` lets `characterId` give way to any other owner); neither flag, or `--corporation` alone, is exit 2 and opens nothing; `facilities` and `systems` are public (`TestCLI_PublicCommandsNeedNoCharacter`).
- [ ] **Step 2: Domain tests** from the existing cases: job and blueprint field mapping and enrichment names (additive, miss dropped), `includeCompleted` forwarded, the character jobs call not paginated while the corporation's is, `delete` removing only the named profile and reporting a missing one with today's text (the closure returns the error and the config is unchanged), `list` in file order.
- [ ] **Step 3: Implement, move and register.** The unmoved code that called the deleted functions now calls the exported `build` ones; `go build ./...` proves none was missed.
- [ ] **Step 4: Verify and commit** as Task 1 step 3.

### Task 3: `route get_route` and `logistics list_location_assets` (2 tools)

**Files:**
- Create: `route/route.go` (`get_route` only for now), `route/route_test.go`, `logistics/inventory.go`, `logistics/inventory_test.go`
- Modify: `asset/` (export `CargoItem`, `TruncatedWarning`; `list_location_assets` moves with them), `mcp/routes.go` and `mcp/location_assets.go` (deleted) and their tests, `mcp/planner.go` (redeclare the asset interfaces the planner's client embeds), `commands/operations.go`, `commands/mcp_tools_misc_small.go` (deleted), `commands/mcp_tools_shared_esi.go` (deleted), `cli/paths.go`, `commands/cli_test.go`, `commands/operations_test.go`

**Interfaces:**
- Consumes: `character.Open`, `asset`'s page walker and `MaxPages`, `cargo.Inventory` (pure), `universe.Namer`/`TypeNamer`/`TypeVolumer`, `operation.BadInput` (ruling 8).
- Produces: `route.New(openPublic, sde)` with `get_route` (the `esiapi.RouteConnection` conversion stays inside `route`); `logistics.New(openESI, characters, ...)` with `list_location_assets`. Task 5 changes `route.New`'s signature (it takes the config store and more) and Task 7 extends `logistics.New`; later tasks update the call in `commands/operations.go`.

Paths: `route plan --origin-system --destination-system --preference --avoid-systems --security-penalty` (`connections` only through `--json`, which then carries the whole input: ruling 11), `logistics inventory --location --character-ids --corporation --character`. `Groups` for `route` and `logistics`. `list_location_assets`' description naming `list_assets` becomes a placeholder.

- [ ] **Step 1: Tests first:** `get_route` with and without avoided systems and connections, an unknown system with today's text, and `--preference` and `--security-penalty` left out reaching the operation as nil (ruling 10); `inventory` totals per owner in `sources`, the flat list with `parentItemId` and `depth`, the truncation warning at the page cap, `--corporation` without `--character` as exit 2 and `BadInput` with the CLI wording and identical MCP text (ruling 8).
- [ ] **Step 2: Implement, move and register,** parity per operation. `get_route` is public (`TestCLI_PublicCommandsNeedNoCharacter`).
- [ ] **Step 3: Verify and commit.** PR A is complete: 14 tools; open it.

### Task 4: `ship` (2 tools) and the fixture move

**Files:**
- Create: `ship/ship.go`, `ship/ship_test.go`, `sde/sdetest/testdata/` (move the three fixtures)
- Modify: `mcp/ship_tools.go` and `mcp/fitting.go` (deleted) and their tests, `mcp/planner.go` and the files that call `fit`, `jumpDrive`, `fitList`, `fitRule`, `hullClassGroups`, `isFittedFlag` and `shipCategoryID` (they call the exported `ship` functions; thin wrappers are deleted as their last caller moves), the test files that read the old fixture paths, `commands/operations.go`, `commands/mcp_tools_planner.go`, `cli/paths.go`, `commands/cli_test.go` (including `allowedUntilMigrated`, ruling 7), `commands/operations_test.go`

**Interfaces:**
- Consumes: `character.Open`, `skill`'s skill reads, `nav`, `cargo` and `dogma` (pure), the SDE through interfaces `ship` declares.
- Produces: `ship.New(...)` with `estimate_ship_hold` and `estimate_cyno`; the exported plain-data helpers the unmoved code and Tasks 5 to 7 build on: `ship.Fit`, `ship.JumpDrive`, `ship.FitList`, `ship.FitRule` (and its `allows`), `ship.HullClassGroups`, `ship.IsFittedFlag`, `ship.ShipCategoryID`, `ship.ChargeCategoryID`, `ship.CargoFuelBayAttr`, `ship.CynoGenerators`, `ship.SkillJumpDriveCalibration`, `ship.SkillJumpFuelConservation`, `ship.SkillJumpFreighters`, and `ship.Resolve` and `ship.Hold` (today's `resolveShip` and `shipHold`, which `save_haul_profile` in `mcp/nav_tools.go` calls until Task 6, since `ship_tools.go` is deleted here). **`requiredSkills` and `skillLabel` move from `mcp/readiness.go` to `ship` in this task** (`ship` needs them; `ship.RequiredSkills`, `ship.SkillLabel`), and `readiness.go` and `hulls.go` call the exported forms until they move. Types keep their JSON, including the embedded `ShipSpec`.

Paths: `ship estimate-hold --ship-item --owner --ship-type --modules --pilot`, `ship estimate-cyno --ship-item --owner --ship-type --modules --lighter --cyno --lights`. `Groups` for `ship`.

- [ ] **Step 0: Move the fixtures** (`mcp/testdata/{dogma,industry,readiness}_fixture.sql`) to `sde/sdetest/testdata/`, repoint every test that reads them, keep the old copies until their last user moves, and record in a comment that Windows CI once timed out on the `mcp` test package. `go test ./...` green first.
- [ ] **Step 1: Tests first** from `ship_tools_internal_test.go`: holds base and fitted, fitted warp, speed and align, jump range and fuel, the fuel aboard counted the way it is today (`loads`, `fills`, `fuelAboard`, `lightsAboard`), a ship read from assets by `--ship-item` versus a hull and modules by name (given with `--ship-type`, `--ship-item` wins and the others are ignored, as today; no error is added), a missing skill listed, embedded `ShipSpec` fields appearing as flags (`--modules` repeatable), a nil-SDE run returning `ErrUnavailable` text unchanged.
- [ ] **Step 2: Implement, move and register,** parity per operation. Text naming `list_haul_ships` and `get_logistics_overview` stays literal (ruling 7): extend `allowedUntilMigrated` and list both ship commands.
- [ ] **Step 3: Verify and commit** as Task 1 step 3.

### Task 5: `route` (4 tools) and `Routing`

**Files:**
- Create: `route/prefs.go`, `route/plan.go` (plus tests); extend `route/route.go`
- Modify: `mcp/nav_tools.go` (route tools, `routePrefs`, `badStandingAlliances`, `resolvePrefs`, `namedRoute`, `structurePlaces`, `planRoute`, `pinnedRoute` leave; the haul half stays until Task 6), `mcp/planner.go` (`Routing`, `NewRouting`, `routingSDE` removed; `planner` embeds `route.Routing`), `commands/operations.go` (line ~60, `route.NewRouting`), `commands/mcp_tools_planner.go`, `cli/paths.go`, `commands/cli_test.go` (`fakeRouting` over `route.NewRouting`), `commands/operations_test.go`

**Interfaces:**
- Consumes: `ship`'s exports (Task 4), `trade.Pricer` (`plan_jump_route` prices fuel through the hub and quote calls), `nav`, `character.Open` and `character.Affiliations`, `contact`'s list functions and `universe.ListSystemKills` and `skill` (for `routePrefs` and `badStandingAlliances`), the public sovereignty and incursion reads, and the config store through interfaces `route` declares (`configLoader`, `configUpdater`). The route checks read only the saved structures from the config, not `clone` or `location`.
- Produces: `route.Routing`, `route.NewRouting(userAgent, sde)` and its methods `System`, `SystemIDs`, `RouteGraph`, `ResolvePrefs`, `NamedRoute`; `route.New(...)` now with `get_route`, `plan_jump_route`, `list_routes`, `save_route`, `delete_route` (5 with Task 3's); exported for `haul`: `route.PlanRoute` (the body of `planRoute`), `route.StructurePlaces`, `route.BadStandingAlliances`, `route.PinnedRoute`. Types keep their JSON: `RoutePrefsInput`, `PlanJumpRouteInput`, `PlanJumpRouteOutput`, `RouteChecks`, `SaveRouteInput`, `SaveRouteOutput`, `ListRoutesOutput`.

Paths: `route plan-jump --from --to --haul-profile --route --waypoints` (`prefs` only through `--json`, which then carries the whole input: ruling 11), `route saved list`, `route saved save --name --systems --ship-class --notes`, `route saved delete --name`. `Groups` for `route saved`.

- [ ] **Step 1: Tests first** (ruling 10): through `--json`, `prefs` without `maxGates` reaches the operation as nil and `"maxGates": 0` as `0` (no gates), and a pinned route over a limit is flagged; every route leg's security and dotlan link; `checks` (landings against `structures.yaml`, fuel fit) on a fake config; `save_route` keeps an existing route's capitalization and notes, rejects an unknown system with today's text and calls `Update` zero times; `delete_route` of a missing route finds out inside the `Update` closure and saves nothing; `list_routes` in file order.
- [ ] **Step 2: Implement.** `Routing` moves with its tests (`routes_internal_test.go`, `route_checks_internal_test.go`, `routes_saved_internal_test.go`); in `commands`, `route.NewRouting` feeds `trade.New` as before.
- [ ] **Step 3: Move and register,** parity per operation and `route plan-jump` with the pinned `--route` against a fake. Help text names `save_route` and `list_routes` only by placeholder.
- [ ] **Step 4: Verify and commit** as Task 1 step 3.

### Task 6: `haul` (6 tools)

**Files:**
- Create: `haul/haul.go`, `haul/ships.go`, `haul/hulls.go` and tests
- Modify: `mcp/nav_tools.go` (deleted), `mcp/haul_ships.go` and `mcp/hulls.go` (deleted) and tests (`TestCompareHaulHulls_*` are in `overview_internal_test.go`: move them), `mcp/planner.go` and `mcp/industry_plan.go` (call `haul.Plan` for `haulPlan`/`haulPlanWith`), `commands/operations.go`, `commands/mcp_tools_planner.go`, `cli/paths.go`, `commands/cli_test.go` (ruling 7: `ship`'s text naming `list_haul_ships` becomes a placeholder), `commands/operations_test.go`

**Interfaces:**
- Consumes: `route` (Task 5: `PlanRoute`, `ResolvePrefs`, `NamedRoute`, `Routing`), `ship` (Task 4), `trade` (`Pricer`: hub books and quotes), `asset`, `cargo`, `nav`, `character.Open`, `operation.BadInput` (ruling 8).
- Also moves here, because `list_haul_ships` needs them and `haul` can't import `mcp`: **`character.Targets`** (today's `targetCharacters` in `mcp/readiness.go`; `clone`'s `list_jump_clones` also uses it and can't import `logistics` without a cycle, so it is settled: `character`), and **`location.PlaceName`** (today's `placeName` in `mcp/overview.go`; `location` is already imported by `clone` and `logistics` and `haul` may import it; the executor greps its dependencies first and, if it needs more than the names map, uses `universe` instead). `cloneLocation` stays with `clone` (Task 7) because only it and the overview use it.
- Produces: `haul.New(...)` with `plan_haul`, `list_haul_ships`, `compare_haul_hulls`, `save_haul_profile`, `list_haul_profiles`, `delete_haul_profile`; exported for `build` (Task 9) and the unmoved `mcp/industry_plan.go`: `haul.Plan` (today's `haulPlan` and `haulPlanWith`), `haul.PlanHaulOutput` and its parts, and `haul.PortionFor` (`portionFor`, which `plan_build` calls). Types keep their JSON: `PlanHaulInput`, `HaulItemInput`, `PlanHaulOutput`, `HullShare`, `HaulHullTrip`, `LoadView` (embeds `cargo.Load`), `SaveHaulProfileInput`, `ListHaulProfilesOutput`, `ListHaulShipsOutput`, `HaulHull`.

Paths: `haul plan --json` (fields `from`, `to`, `haulProfile`, `hub`, `with`, `items`: the required `items` has no flag, so the whole input is `--json`, ruling 11), `haul ships --character-ids --classes --corporation --character`, `haul compare-hulls --hulls --classes --pilot`, `haul profile list`, `haul profile save --json` (fields `name`, `ship`, `shipItemId`, `pilotId`, `holdM3`, ... and the required `prefs`: ruling 11), `haul profile delete --name`. `Groups` for `haul` and `haul profile`.

- [ ] **Step 1: Tests first** from `planner_internal_test.go` (hub reads through the hub's character or `read_via`, never trying characters blindly), `haul_ships_internal_test.go` and the overview test's hull cases: a multi-ship plan (`with`) validates every other ship on the same systems and merges fuel into the Multibuy, `sharedCynoTypes`, a load split between holds; `list_haul_ships` reports ships inside containers and ship bays with the carrying ship, a corporation's ships carry their modules, `--corporation` alone is `BadInput`; `compare_haul_hulls` without a pilot omits `pilotCanFly` (absent, not `false`: ruling 10); ruling 6's single `Update` for `save_haul_profile` with its SDE read inside the lock, and an unknown pinned system returned from inside the closure with nothing saved; the "save it with save_route first" error is an `operation.NewWorded` (MCP text byte-identical, the CLI naming `neat route saved save`).
- [ ] **Step 2: Implement, move and register,** parity per operation. `save_haul_profile`'s schema text naming `save_route` is a placeholder; `ship`'s forward-named text becomes a placeholder for `list_haul_ships` now (ruling 7).
- [ ] **Step 3: Verify and commit** as Task 1 step 3.

### Task 7: `logistics` overview and capabilities, and `clone list_jump_clones` (3 tools)

**Files:**
- Create: `logistics/overview.go`, `logistics/capabilities.go`, `clone/jumpclones.go` and tests
- Modify: `mcp/overview.go` and `mcp/readiness.go` (deleted) and tests, `mcp/planner.go` (the planner's `clone` reads), `commands/operations.go`, `commands/mcp_tools_planner.go`, `cli/paths.go`, `commands/cli_test.go` (empty `allowedUntilMigrated`, ruling 7), `commands/operations_test.go`

**Interfaces:**
- Consumes: `clone` (its existing `Read`, `ReadImplants`), `location` (`ReadLocation`, `ReadShip`, `ReadOnline`, `ReadFatigue`), `skill.ListCharacter`, `character.Affiliations`, `character.AccountWarnings`, `ship.HullClassGroups` and requirement helpers, `nav` (pure), the config store.
- Produces: `clone.New`'s `list_jump_clones`, with `clone.WithClock` (ruling 5), the exported `clone.JumpFromHere` and the clone-location helpers the overview also uses; `logistics.New` now with `get_logistics_overview` and `list_character_capabilities` too, `logistics.WithSleep` and `logistics.WithClock` (ruling 5). `character.Targets` and `location.PlaceName` already moved in Task 6; `clone` and `logistics` import them. Types keep their JSON, including `activeImplants` (`*[]string`, absent when unread) and `unread`.

Paths: `logistics overview --character-ids`, `logistics capabilities --character-ids --include-missing`, `clone jump-clones --character-ids`. The overview's schema text naming `list_jump_clones` and `list_character_capabilities` is a placeholder.

- [ ] **Step 1: Tests first** from `overview_internal_test.go` and `readiness_internal_test.go`: the overview's six parallel reads with `unread` naming each refused part; account groups and online conflicts, rechecked after a wait through `WithSleep` (fake sleep: the test never waits, and a cancelled context ends the wait with the context error); `jumpFromHere` yes/no/unknown/`not_docked` from `structures.yaml` and every character's clones; `cloneLocation` (nil-checks `names`) and `placeName` (checks `names[id] != ""`) keep their different behavior, a test per function; `readyNow` needs both `cooldownReady` and yes; `list_character_capabilities` per hull class and cyno, bridge and conduit with `--include-missing`; the `save_structure` hint in `list_jump_clones` and the `update_character_details` hint in the overview are built with `operation.NamesFrom(ctx)`: MCP text byte-identical, the CLI naming `neat structure saved save` and `neat character update`.
- [ ] **Step 2: Implement, move and register,** parity per operation (a pinned clock through `clone.WithClock` and `logistics.WithClock`).
- [ ] **Step 3: Verify and commit.** PR B is complete: 15 tools, `allowedUntilMigrated` empty; open it.

### Task 8: `build` profiles, skills and estimates (8 tools)

**Files:**
- Create: `build/recipe.go`, `build/estimate.go` (the `planner`'s recipe, facility, cost-index, filter and builder logic from `mcp/industry_data.go`), extend `build/profiles.go`; tests
- Modify: `mcp/industry_profiles.go`, `mcp/industry_data.go` (deleted), `mcp/industry_tools.go` (the estimate and skill tools leave; the file keeps ownership, `solveOreMix` and the rest for Task 9), `mcp/planner.go` (the recipe and facility caches now come from `build`), the `industry_*` internal tests, `commands/operations.go`, `commands/mcp_tools_planner.go`, `cli/paths.go`, `commands/cli_test.go`, `commands/operations_test.go`

**Interfaces:**
- Consumes: Tasks 1 to 7 (`build`'s Task 2 reads, `trade.Pricer` for `estimate_invention --hub`, `skill`, `universe`), `industry/` (pure) and the config store through `configLoader`/`configUpdater`.
- Produces: `build.New` now with `save_facility_profile`, `describe_facility`, `calibrate_facility_profile`, `check_build_skills`, `estimate_job_cost`, `estimate_research`, `estimate_invention`, `estimate_reprocessing_yield`, and `build.WithClock` (used by `calibrate` for `Calibration.ObservedAt`, and by `plan_build` in Task 9); the exported per-call `build` planner pieces that `find_owned_blueprints`, `check_material_stock`, `solve_ore_mix` and `plan_build` (still in `mcp/` until Task 9) call (`build.Recipes`, `build.Facility`, `build.CostIndex`, `build.Builders`, and the exported forms of `facilityProfile`, `adjustedPrices`, `multipliersFor`, `jobFee` and `reprocessYield`, each returning domain types). Types keep their JSON: `SaveFacilityProfileInput` (`Notes *string`), `FacilityView`, the estimate inputs and outputs.

Paths: `industry profile save --name --kind --system --rigs --services ...` (`--rigs` and `--services` are repeatable flags, since both are `[]string`), `industry profile describe --name --product-name`, `industry profile calibrate --name --job --character --corporation`, `industry check-skills --character-ids --product`, `industry estimate-job-cost --product --facility --runs --alpha`, `industry estimate-research --blueprint --facility --character --kind ...`, `industry estimate-invention --product --facility --character --hub`, `industry estimate-reprocessing --character --facility --use-implant`.

- [ ] **Step 1: Tests first** from `industry_internal_test.go` and `industry_planning_internal_test.go` (the structure bonuses come from the SDE fixture at use time, never from code): job fee versus a calibrated rate, research and invention chances, reprocessing yield with and without `--use-implant` (ruling 10: unset is absent), `save_facility_profile` keeping notes and capitalization on re-save, a profile with a missing kind as `BadInput` and `Update` count 0, `calibrate` writing the backed-out rate on the named profile only with `ObservedAt` from the pinned clock, per-call cache (ruling 3) proven by a fake read twice across two runs.
- [ ] **Step 2: Implement, move and register,** parity per operation against a pinned SDE fixture.
- [ ] **Step 3: Verify and commit** as Task 1 step 3.

### Task 9: `build` ownership, ore mix and `plan_build` (4 tools); `mcp/` reaches its end state

**Files:**
- Create: `build/ownership.go`, `build/orefit.go`, `build/plan.go` and tests
- Modify: `mcp/industry_tools.go`, `mcp/industry_plan.go`, `mcp/planner.go`, `mcp/enrich.go`, `mcp/character.go` (all deleted, with their tests), `commands/operations.go`, `commands/mcp_tools_planner.go` and the other `commands/mcp_tools*.go` (deleted: `NewMCPServer` registers only `mcp.Register(s, Operations(d))`), `commands/mcp_tools_test.go` (repointed), `cli/paths.go`, `commands/cli_test.go`, `commands/operations_test.go`, `CLAUDE.md` (the `mcp/` and `commands/` rows and the "Migration in progress" paragraph: all 277 tools are migrated, the CLI is still a preview until plan 5), `docs/README.md`, the assignment table (status line: 277 of 277)

**Interfaces:**
- Consumes: Tasks 1 to 8, `haul.Plan` (Task 6), `trade.Pricer`, `industry/` and `market/` (pure).
- Produces: `build.New` now with `find_owned_blueprints`, `check_material_stock`, `solve_ore_mix`, `plan_build`; the `planFiles` interface (ruling 5; `build.WithClock` came in Task 8). Types keep their JSON: `PlanBuildOutput` (embeds `*PlanHaulOutput` and `*SolveOreMixOutput`), `SolveOreMixOutput`, `BuildBuyView`, the ownership and stock types.

Paths: `industry find-blueprints --character [--corporation] --product --blueprint`, `industry check-stock --json` (fields `characterId`, `corporationId`, `locationId`, `division` and the required `materials`: ruling 11), `industry solve-ore-mix --json` (fields `refinerId`, `facility`, `hub`, `includeMoonOre` ... and the required `minerals`: ruling 11), `industry plan-build --product --quantity --facility --hub --character [--corporation] --builder-ids ...` (the flags work without `decisions`; giving `decisions` means the whole input goes through `--json`, ruling 11). The `solve_ore_mix` schema text naming `plan_build` is a placeholder. `--character` is always required and `--corporation` is the optional addition (ruling 9); `--corporation` alone is exit 2.

- [ ] **Step 1: Tests first:** ownership from blueprints, jobs and stock netting (containers named on a best-effort basis, a miss dropped); `check_material_stock` with a division; `solve_ore_mix` with compressed ore and moon ore, freight per m³; `plan_build`: build-versus-buy decisions, haul legs through `haul.Plan`, the plan saved under `<config dir>/plans/<UTC timestamp>-<name>.json` with directory mode `0o700` and file mode `0o600` through a temp-dir `planFiles`, a write failure as the warning "plan not saved: ..." with the plan still returned (Review Focus), and no write when the plan call itself fails.
- [ ] **Step 2: Implement, move and register,** parity per operation (a pinned clock; the saved file's bytes identical through both interfaces). Delete `mcp/planner.go`, `mcp/enrich.go`, `mcp/character.go` and the last `commands/mcp_tools*.go`; `go build ./...` and `TestNewMCPServer_BuildsWithNilSDE` prove nothing was missed, and `grep -rn "mcp\.Add"` finds nothing.
- [ ] **Step 3: Docs and final counts:** all of PR C's docs, the assignment table's rows for `find_owned_blueprints`, `check_material_stock` and `plan_build` corrected to `--character [--corporation]`, `mcp/` row in `CLAUDE.md` rewritten for the adapter-only package, `docs/reference/tools.md` unchanged.
- [ ] **Step 4: Verify and commit** as Task 1 step 3. PR C is complete: 12 tools, 277 of 277; open it.
