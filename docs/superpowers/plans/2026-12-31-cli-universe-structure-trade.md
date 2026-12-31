# CLI plan 3b: universe, structure, mercenary-den and market — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Move 62 more tools out of `mcp/` so they run from both interfaces: `universe` (28), `structure` (13), `mercenaryden` (4) and `trade` (17, CLI group `market`). After it, 162 of 277 tools run from the CLI and 115 remain.

**Architecture:** Unchanged from plans 1 to 3: logic in domain packages, `operation` as the contract, `mcp/` and `cli/` as thin adapters, `commands/` as the composition root. `asset/asset.go`, `wallet/wallet.go` and `contract/contract.go` are the worked examples; plan 3's "The recipe" (`2026-12-31-cli-first-areas.md`) says what a move is and applies unchanged.

**Tech Stack:** Go 1.26, `urfave/cli/v3`, `modelcontextprotocol/go-sdk` v1.8.0, `google/jsonschema-go`. No new dependencies.

**Spec:** `docs/superpowers/specs/2026-11-25-cli-interface-design.md`. **Paths and owner decisions:** `docs/superpowers/plans/2026-11-25-tool-package-assignment.md` (all 15 questions decided). **Tracking issue:** #60. **Survey of the code this plan rests on:** the author's read of `mcp/universe.go`, `structures.go`, `activities.go`, `saved_structures.go`, `corporation.go`, `market.go`, `market_tools.go` and `hubs.go` at `ae6894d`; line numbers below are from it and drift, so grep before relying on one.

## This plan's place in the whole

Plan 3b is the second of four batches. Left after it: 3c (`fleet`, `mail`, `calendar`, `game`, `server`, `faction-warfare`, `skinr`, `war`, `freelance-job`, `military-campaign`, `itemstats`), 3d (the planners `route`, `haul`, `ship`, `logistics`, `build`, `mining`, plus `list_jump_clones` and `list_location_assets`), plan 4 (several neat processes at once) and plan 5 (docs, skills and plugin switch to the CLI). Until plan 5 the CLI is a preview: server instructions and skills don't change.

The planners (`plan_build`, `plan_haul`, `plan_jump_route`, `solve_ore_mix`, ...) stay in `mcp/` and call into the areas moved here (about 25 call sites for the hub and quote code). Each task exports what they call and rewires them; the planners' behavior must not change.

## Global Constraints

Everything in plans 1 to 3's "Global Constraints" still binds. The ones most at risk here:

- `TestMCPToolListMatchesGolden` stays green, without `-update`, through every task. Placeholders render to exactly today's text for MCP clients; runtime text (errors, warnings) stays word for word the same.
- No behavior changes in a move, and **no new validation** (plan 3's ruling): same checks, same order, same error text, same enrichment, same logging. A bug found on the way gets its own issue.
- Domain packages never import `mcp`, `cli`, `commands`, the MCP SDK, urfave/cli or `net/http`; `cli` imports only `operation` from this module. `archaudit` and `ifaceaudit` run in `go test ./...`.
- A domain package declares the small interfaces it needs and takes ESI openers, the SDE, the config store and the character registry through them. It names no `esi.Client`, `sde.Store` or `config.Store`. Importing `esi` for `*esi.MissingScopeError` or `esi.AllPages` is allowed (sources aren't barred; `contact` and `location` already do).
- Operation input and output types carry no ESI model (`commands/operations_test.go`). Plain helpers the planners call may not return one either once exported.
- A nil `*sde.Store` must keep working (`TestNewMCPServer_BuildsWithNilSDE`): add no nil check that breaks it.
- `store.Update` closures stay network-free: read first, merge inside.
- Write operations keep `Kind: Write`: `list_structures` (records clone bays), `save_structure`, `delete_structure`, `save_hub_profile`, `delete_hub_profile`, `validate_trade_hub`.
- Fakes live in the consumer's `_test.go`. The six fakes `mcp/planner_internal_test.go` still embeds (`fakeMarketPricesESI`, `fakeMarketOrdersESI`, `fakeStructureMarketOrdersESI`, `fakeUniverseStructureESI`, `fakeUniverseSystemKillsESI`, `fakeUniverseNamesESI`) move to `planner_internal_test.go` before their files are emptied.
- Run the slow packages in parallel: `go test ./mcp ./commands ./cli ./operation` and the rest of the module as separate commands. Run `GOTOOLCHAIN=go1.26.1 go fix ./...` before every push (the local toolchain misses diffs CI catches).

## Rulings this plan makes

Each is a plan decision the executor does not reopen; the first two are for the owner to confirm in review.

1. **One generic read-through, not 38 interfaces.** `mcp/universe.go` declares 17 `xxxCache` and 23 `universeXxxESI` interfaces. `universe` replaces them with one cache interface and one ESI interface (the 37 `sde.Store` and 28 `esi.Client` methods the tools use) plus generic `readThrough[T]` and `listIDs` helpers, keeping the four read-through shapes: record, whole-record list, paged ID list (groups, types: `page`, 1000 a page, `totalPages`) and **unpaged ID list** (categories, graphics, regions, constellations, systems: every ID at once, no `page` or `totalPages`; sending these through the paged helper would silently cut them to 1,000). Same SDE-first order, same write-back, same `slog` warning on a failed write-back, same "SDE error never falls back".
2. **`trade.Pricer` for the planners, with its own item type.** The hub, quote and item-resolution code (`hub`, `hubBooks`, `quote`, `resolveItems`, `ItemInput`, `QuoteLine`, `Multibuy`) is used by `industry_*.go` and `nav_tools.go`. `trade` must not import `industry` (CLAUDE.md: nothing about moving or buying depends on it; `archaudit` wouldn't catch it), and `resolveItems` and `quote` use `industry.TypeQty` today, so `trade` declares its own `trade.Item{TypeID, Quantity}` and the build planners convert to and from `industry.TypeQty`. The code moves into an exported per-call `trade.Pricer` that the mcp planner builds once per tool call (`marketCharacter` and `fallbackMarketCharacter` become its two settings, with its own `TypeBasics` cache) and delegates to. Alternative: export a dozen free functions; rejected because they would share per-call state through arguments.
3. **Four runtime errors name MCP tools or inputs**: `mcp/hubs.go:43` (`validate_trade_hub`, `characterId`), `mcp/hubs.go:164` (`characterId`), `mcp/saved_structures.go:56` (`characterId`) and `:121` (`cloneBay`). Each becomes an `operation.Worded` error (as `esi.MissingScopeError` is), so the CLI words it with its own flags and MCP text is unchanged. `Worded` only rewords a returned error, so every warning built from an error (`compare_trade_hubs` at `mcp/hubs.go:589`, and the ones `save_structure` and `save_hub_profile` build) is built with `operation.ErrorText(err, operation.NamesFrom(ctx))`.
4. **`list_universe_structures` and `get_universe_structure` move to `structure`** (as the table says), with `getUniverseStructure` exported as `structure.Get(ctx, client, structureID)` (the client is already opened for a character) returning `UniverseStructure`, which `hubs`, `save_structure` and the planner call.
5. **`UniverseType`'s dogma fields** (`DynamicItemAttribute`, `DynamicItemEffect`, declared in `mcp/dogma.go`) get same-JSON local types in `universe`. `mcp/dogma.go` keeps its own copies until `itemstats` moves in 3c.
6. **`structure public`, `faction-warfare faction-stats`, `skinr public-listings`** stay their own commands (decided 2026-12-30). `universe system jumps|kills` were "proposed" in the table and are confirmed here.
7. **`market orders --region`** is a third owner flag on `market orders` (character, corporation, region): `newVariant` (`cli/variants.go`) accepts any input field that has a flag as the owner, so `regionId` works. Task 5 still pins it with a test first.

## Review Focus

Failure modes no task's happy path covers; each has a test in the named task.

- A universe lookup that hits the SDE calls ESI anyway, misses without writing back, or falls back after an SDE error (Tasks 1, 2).
- `universe category list`, `graphic list`, `region list`, `constellation list` or `system list` returns at most 1,000 IDs (Tasks 1, 2: a test with more than 1,000).
- `universe type get` loses the dogma fields on an SDE miss, or `universe group list --page 2` returns the wrong slice or a negative `totalPages` (Task 1).
- `universe ids resolve` and `names resolve` accept an empty or oversized list and reach ESI instead of exiting 2 (Task 1).
- A public command (`universe ...`, `market prices|history|groups|group|types|orders --region`, `structure public`, `structure raidable-skyhooks`) needs a logged-in character or opens the keychain (every task; `TestCLI_PublicCommandsNeedNoCharacter`). `raidable-skyhooks` still requires `--character` (it runs on the public client but the tool takes the ID), and says so.
- `structure saved list` loses a clone-bay record written while the lookups ran, or two concurrent saves lose one (Task 4; the two concurrency tests move with it).
- `structure get` counts a missing scope as a docking refusal, or never stops after ten refusals (Task 4).
- `mercenary-den` and `structure` share one `PropagatesError` test that now covers neither (Task 3).
- `market hub validate` or `compare` with `--json` items disagreeing with the flags (Task 6), `market quote` on an NPC hub, a shortfall, an unknown item (today only three lines test it; Task 6 adds the tests before moving it).
- A structure hub read through a character that can't dock tries other characters blindly (Task 6; `hubCharacter`'s order is kept).
- A planner (`plan_build`, `plan_haul`, `solve_ore_mix`, `plan_jump_route`) prices or routes differently after its hub, quote, kills or structure read moved (Tasks 1, 4, 5, 6).
- Help for a moved command still shows `{{...}}` or an MCP tool name (every task; `TestCLIHelpHasNoPlaceholdersOrToolNames`).

## File Structure

- `universe/`: `universe.go` (the 26 static-data operations and the generic helpers), `live.go` (`system jumps|kills`, `ids resolve`, `names resolve`, exported `ListSystemKills` and `ResolveNames`), plus tests. `names.go` is unchanged.
- `structure/structure.go`: 13 operations and exported `structure.Get` (the structure read). `mercenaryden/mercenaryden.go`: 4 operations.
- `trade/trade.go`: the 11 market-data operations and the exported order and price functions; `trade/hubs.go`: the 6 hub and quote operations and `Pricer` (the two files share `Service`).
- `mcp/`: loses `universe.go`, `structures.go`, `activities.go`, `saved_structures.go`, `market.go`, `market_tools.go`, `hubs.go` and their tests; `corporation.go` keeps only blueprints; `planner.go` and the planners import the new packages.
- `cli/paths.go`, `commands/operations.go`, `commands/mcp_tools_*.go`, `commands/cli_test.go`, `commands/operations_test.go`: as in the recipe.

## Pull requests

Three stacked PRs, each with its own `VERSION` bump, `go generate ./...`, `CHANGELOG.md` entry and its own docs (`CLAUDE.md`'s package rows, `docs/README.md`, the assignment table's rows), as plan 3's PRs did.

| PR | Tasks | Version | Players see |
|---|---|---|---|
| A | 1–2 | 0.29.0 | `neat universe ...` (preview) |
| B | 3–4 | 0.30.0 | `neat structure ...`, `neat mercenary-den ...` (preview) |
| C | 5–7 | 0.31.0 | `neat market ...` (preview) |

Tasks 1 and 2 are one package and one file pair, so they run in sequence, as does everything else: no parallel implementers (shared registration and test files conflict).

---

### Task 1: `universe`, part A (16 tools)

**Files:**
- Create: `universe/universe.go`, `universe/live.go`, `universe/universe_test.go`, `universe/live_test.go`
- Modify: `mcp/universe.go`, `mcp/universe_internal_test.go`, `mcp/nav_tools.go` (`listUniverseSystemKills` call), `mcp/planner.go`, `mcp/saved_structures.go` (`resolveUniverseNames` call), `commands/operations.go`, `commands/mcp_tools_universe.go`, `commands/mcp_tools_shared_esi.go`, `cli/paths.go`, `commands/cli_test.go`, `commands/operations_test.go`, `mcp/planner_internal_test.go` (receives the two kills and names fakes)

**Interfaces:**
- Consumes: `universe.NewTypeNamer`/`Namer` (unchanged), `operation.New`, `operation.BadInput`.
- Produces: `universe.New(sde staticSDE, open func() publicESI, userAgent string) *Service` (names of the two interfaces are the author's; one cache interface of the SDE methods below, one ESI interface of the `Universe*` methods), `Service.Operations() []operation.Operation`, and exported plain functions `universe.ListSystemKills(ctx, client systemKillsESI) ([]SystemKills, error)` (the type `SystemKills` keeps its name; the function can't share it) and `universe.ResolveNames(ctx, client namesESI, ids []int64) ([]ResolvedName, error)` with their one-method interfaces, which `nav_tools.go`, `planner.go` and `saved_structures.go` call in place of the old functions. Types keep their JSON: `UniverseAncestry`, `Bloodline`, `Race`, `Faction`, `Category`, `Group`, `Type` (with local `DynamicItemAttribute`/`DynamicItemEffect`), `Graphic`, `SystemKills`, `IDNamePair`, `ResolvedName`, and `Position` (exported, used again by `structure`).

This task's 16: `list_universe_ancestries|bloodlines|races|factions|categories|groups|types|graphics`, `get_universe_category|group|type|graphic`, `list_universe_system_jumps|kills`, `resolve_universe_ids|names`. The SDE methods: `Ancestries`, `Bloodlines`, `Races`, `Factions`, `CategoryIDs`, `GroupIDs`, `TypeIDs`, `GraphicIDs`, `Category`, `Group`, `Type`, `Graphic` and their `Put...` write-backs for the four records.

- [ ] **Step 1: Move the fakes the planners still embed.** Move `fakeUniverseSystemKillsESI` and `fakeUniverseNamesESI` (and `fakeUniverseStructureESI`, for Task 4) from `universe_internal_test.go` to `mcp/planner_internal_test.go`. `go test ./mcp` is green before anything else changes.
- [ ] **Step 2: Write the generic helpers' tests in `universe/universe_test.go`** (`package universe_test`, through operations): for a record tool, one table of cases proving SDE hit makes no ESI call; miss calls ESI once and writes back; SDE error returns `read sde cache: ...` and never calls ESI; failed write-back logs a warning and still returns the record. Same for a whole-record list (empty SDE means ESI, no write-back) and a paged ID list (an unpaged ID list with more than 1,000 IDs returns all of them; `list_universe_groups --page 2` slices 1000 per page, past the end is `[]`, `totalPages` as today; a miss passes ESI's page and total through). Copy the case values from `universe_internal_test.go` (`_CacheHit_`, `_CacheMiss_FetchesFromESIAndWritesBack`, `_CacheError_`, group paging at :268/:295/:1367/:1382).
- [ ] **Step 3: Implement `universe.go`** per ruling 1. Faction `IsUnique`, station `Services` and region `Description` stay as today (set on a miss, nil on a hit); graphic `CollisionFile` is filled on a miss and not written back.
- [ ] **Step 4: Write and implement `live.go`** with its tests: `list_universe_system_jumps`/`kills` and `resolve_universe_ids`/`names` are ESI-direct and use no SDE. `BadInput` for `ids` empty or over 500 and `names` empty or over 1000, with MCP text unchanged (a test asserts exit 2 on the CLI and the same message through MCP).
- [ ] **Step 5: Move the tools.** Delete the 16 `Add...` functions, types and tests from `mcp/universe.go`; keep `paginateIDs` only if something else calls it (it doesn't; delete it). `mcp/` imports `universe.ListSystemKills`/`ResolveNames`. Register in `commands/operations.go`, delete the `mcp.Add...` lines, add `cli/paths.go` entries and `Groups` for `universe`, `universe category|group|type|graphic|ancestry|bloodline|race|faction|system|ids|names` (`universe system jumps|kills` share the `system` group with Task 2's get and list). Paths: `universe category list|get`, `universe group list|get`, `universe type list|get`, `universe graphic list|get`, `universe ancestry list`, `universe bloodline list`, `universe race list`, `universe faction list`, `universe system jumps|kills`, `universe ids resolve --names`, `universe names resolve --ids`.
- [ ] **Step 6: Parity tests.** Add a `universe` entry to `TestCLIAndMCPReturnTheSameJSON_EveryArea` (one case per operation, an SDE hit and a miss for the record tools) and the 16 names to `TestCLI_PublicCommandsNeedNoCharacter`.
- [ ] **Step 7: Verify and commit.** `go generate ./...` leaves `docs/reference/tools.md` unchanged, `go vet`, `gofmt`, `GOTOOLCHAIN=go1.26.1 go fix ./...` leave nothing, `go test ./...` passes and the golden file is untouched. Commit.

### Task 2: `universe`, part B (12 tools)

**Files:**
- Modify: `universe/universe.go`, `universe/universe_test.go`, `mcp/universe.go` (now empty except the two structure tools until Task 4), `mcp/universe_internal_test.go`, `commands/operations.go`, `commands/mcp_tools_universe.go`, `cli/paths.go`, `commands/cli_test.go`, `commands/operations_test.go`

**Interfaces:**
- Consumes: Task 1's helpers.
- Produces: operations for `list_universe_regions|constellations|systems`, `get_universe_region|constellation|system|asteroid_belt|moon|planet|stargate|star|station`; types `Region`, `Constellation`, `System` (with `SystemPlanet`), `AsteroidBelt`, `Moon`, `Planet`, `Stargate`, `Star`, `Station`. The SDE methods: `RegionIDs`, `ConstellationIDs`, `SystemIDs` and the nine records with their `Put...`.

- [ ] **Step 1: Write the tests** for the 12 from the existing cases (cache hit, miss with write-back; `_CacheError_` for the asteroid belt) in `universe/universe_test.go`, plus one per ID list.
- [ ] **Step 2: Implement** on Task 1's helpers; no new helper unless two records need the same conversion. `universe system get` keeps its planets list.
- [ ] **Step 3: Move and register** as Task 1 steps 5 and 6: `universe region|constellation|system|asteroid-belt|moon|planet|star|stargate|station get`, `universe region|constellation|system list` (`universe planet get` is the celestial planet; `planet get` stays the character's colony). Delete the moved code and tests from `mcp/`; `mcp/universe.go` keeps only the two structure tools and `Position`'s remaining use until Task 4.
- [ ] **Step 4: Verify and commit** as Task 1 step 7. `universe` is now 26 of the area's 28; the other two are Task 4's.

### Task 3: `mercenaryden` and structure's corporation reads (12 tools)

**Files:**
- Create: `mercenaryden/mercenaryden.go`, `mercenaryden/mercenaryden_test.go`, `structure/structure.go`, `structure/structure_test.go`
- Modify: `mcp/structures.go`, `mcp/activities.go`, `mcp/corporation.go` (keeps `list_corporation_blueprints` and `CorporationBlueprint`), their tests (`structures_internal_test.go`, `activities_internal_test.go`, `corporation_internal_test.go`), `commands/operations.go`, `commands/mcp_tools_corporation.go`, `commands/mcp_tools_fw_projects.go`, `commands/mcp_tools_misc_small.go`, `cli/paths.go`, `commands/cli_test.go`, `commands/operations_test.go`

**Interfaces:**
- Consumes: `character.Open` (acting character), `universe.Namer`/`TypeNamer`, `operation.BadInput`.
- Produces: `mercenaryden.New(open, characters, types, names)` with `list_character_mercenary_dens`, `get_character_mercenary_den`, `list_mercenary_tactical_operations`, `get_mercenary_tactical_operation`; `structure.New(...)` with `list_corporation_structures`, `list_corporation_starbases`, `get_corporation_starbase`, `list_corporation_skyhooks`, `get_corporation_skyhook`, `list_raidable_skyhooks`, `list_corporation_sovereignty_hubs`, `get_corporation_sovereignty_hub`. Types keep their JSON: `MercenaryDen`, `MercenaryDenDetail` (`Evolution`, `EvolutionStat`, `SkyhookRef`), `OperationSummary`, `OperationDetailResult`, `Structure` (`StructureService`), `Starbase`, `StarbaseDetail`, `StarbaseFuel`, `Skyhook`, `SkyhookDetail`, `SkyhookReagent`, `SkyhookSummary`, `StructureSovereigntyHub` and its detail types.

- [ ] **Step 1: Write the tests** from the existing ones (dens at `structures_internal_test.go` :105–:338, skyhooks :360–:598, sovereignty hubs :620–:1135, starbases and structures in `corporation_internal_test.go` :125–:418, operations and raidable skyhooks in `activities_internal_test.go`), each operation with its `*Name` enrichment: `list_corporation_structures` type, system; `list_corporation_starbases` type, system, moon; `get_corporation_starbase` type (fuel); `list_corporation_skyhooks` planet; `get_corporation_skyhook` type (reagents), planet; `list_raidable_skyhooks` system, planet; `list_corporation_sovereignty_hubs` system; `get_corporation_sovereignty_hub` type, system (`importSolarSystemNames` stays nil on a total miss); `list_character_mercenary_dens` planet; `get_character_mercenary_den` type, planet; `get_mercenary_tactical_operation` type (dungeon); the other three none and the opener asserted for the character it was asked for. **Split the two `PropagatesError` tests** (`TestStructureHandlers_PropagateOpenError`, `TestCorporationHandlers_PropagateOpenError`) so each package tests its own tools.
- [ ] **Step 2: Implement both packages.** The `list_mercenary_tactical_operations` `operationId` schema text becomes `{{op list_mercenary_tactical_operations}}`. `list_raidable_skyhooks` keeps requiring `characterId` but uses the public client.
- [ ] **Step 3: Move the tools.** Delete the moved code from `mcp/` (`structures.go` and `activities.go` empty out and are removed; `corporation.go` keeps blueprints, `CorporationBlueprint`, `listCorporationBlueprints` and the `corporationBlueprintsESI` the planner uses). Paths: `structure list --corporation` (the only operation there, so no owner column needed beyond the flag), `structure skyhooks|skyhook|raidable-skyhooks|sovereignty-hubs|sovereignty-hub|starbases|starbase`, `mercenary-den list|get|operations|operation`; `Groups` for `structure` and `mercenary-den`.
- [ ] **Step 4: Parity tests** for all 12, and `TestCLI_PublicCommandsNeedNoCharacter` cases only where a command is public (none here need a character except through the flags the tool takes; `raidable-skyhooks` takes `--character`).
- [ ] **Step 5: Verify and commit** as Task 1 step 7.

### Task 4: structure's public, get and saved operations (5 tools)

**Files:**
- Modify: `structure/structure.go`, `structure/structure_test.go`, `mcp/universe.go` (removed), `mcp/universe_internal_test.go` (removed), `mcp/saved_structures.go` (removed except `today`'s remaining use), `mcp/saved_structures_internal_test.go`, `mcp/hubs.go` (calls `structure.Get`), `mcp/planner.go`, `mcp/readiness.go` (only if it names the moved interface), `commands/operations.go`, `commands/mcp_tools_universe.go`, `commands/mcp_tools_shared_esi.go`, `commands/mcp_tools_planner.go`, `cli/paths.go`, `commands/cli_test.go`, `commands/operations_test.go`

**Interfaces:**
- Consumes: Task 1's `Position`, `universe.ResolveNames`, `clone.Read` (the clone domain package; `list_structures` already calls it), `config` store through a small interface (`Load`, `Update`) and a clock (`now func() time.Time`, replacing the `today` package variable).
- Produces: operations `list_universe_structures` (`structure public --filter`), `get_universe_structure` (`structure get --structure --character`), `list_structures` (`structure saved list --character-ids`), `save_structure` (`structure saved save`), `delete_structure` (`structure saved delete --id`); exported `structure.Get(ctx, client structureESI, structureID int64) (UniverseStructure, error)` replacing `getUniverseStructure` with the same parameters (`Structure` is Task 3's corporation structure, so this type keeps its `UniverseStructure` name); a local `DeletedOutput` copy (the shared mcp one stays for the other delete tools).

- [ ] **Step 1: Rewrite the saved-structure tests** (they use planner fakes) on local fakes in `structure/structure_test.go`, keeping every case: ten tests, `:59`–`:310`, and **both concurrency tests** (`KeepsWritesMadeDuringLookups`, `ConcurrentSavesKeepEveryStructure`) against a real `config.Store` in a temp `HOME`. Add: a missing scope does not count as a docking refusal; the lookup stops after `maxDockingRefusals` (10) refusals.
- [ ] **Step 2: Implement.** `save_structure` replaces `newPlanner` with its five calls (SDE `Station`, `TypeBasics`, `RoutingSystems`; authenticated `UniverseStructureDetail`; public `UniverseNamesByID`) and config `Load`/`Update`. This task **adds** the `BadInput` marking (none of these is marked today; text unchanged): public filter, save id 0, bad `cloneBay`, unknown facility profile, Upwell without `characterId` when not saved yet; the Upwell error and the `cloneBay` error are also `Worded` (ruling 3). An unknown character stays `ErrCharacterNotFound`, unmarked. `list_structures`' description keeps its `Sprintf` and renders `{{in list_structures.characterIds}}`; `save_structure` likewise for `cloneBay`. The text in `haul_ships.go:46` and `readiness.go:395` that names `save_structure` stays literal (they're in unmoved code) and goes on `allowedUntilMigrated` only if the help test needs it (it shouldn't: they aren't CLI help).
- [ ] **Step 3: Rewire `mcp/`.** `hubs.go`, `planner.go` and `saved_structures`' remaining callers use `structure.Get`; the `planner`'s `plannerClient` embeds the one-method `structure` interface. Delete `mcp/universe.go` and the saved-structure code. Paths: `structure public`, `structure get`, `structure saved list|save|delete`, `Groups` entry for `structure saved`.
- [ ] **Step 4: Parity tests** (a clone-bay record written through both interfaces, byte-identical output and identical `structures.yaml`) and the public-command test for `structure public`.
- [ ] **Step 5: Verify and commit** as Task 1 step 7. `universe` and `structure` are complete; check that `mcp/universe.go`, `structures.go`, `activities.go` and `saved_structures.go` no longer exist.

### Task 5: `trade`, market data (11 tools)

**Files:**
- Create: `trade/trade.go`, `trade/trade_test.go`
- Modify: `mcp/market.go` (removed), `mcp/market_internal_test.go`, `mcp/planner.go`, `mcp/industry_data.go` (the `listMarketPrices` call and its `TypeId`/`AdjustedPrice` field names), `mcp/hubs.go` (the `listMarketOrders` and `listStructureMarketOrders` calls), `commands/operations.go`, `commands/mcp_tools_market_contracts.go`, `commands/mcp_tools_shared_esi.go`, `cli/paths.go`, `commands/cli_test.go`, `commands/operations_test.go`, `mcp/planner_internal_test.go`

**Interfaces:**
- Consumes: `character.Open`, `universe.Namer`/`TypeNamer`, `esi.AllPages` (for paged owner calls).
- Produces: `trade.New(...)` with `list_character_market_orders`, `list_corporation_market_orders`, `list_market_orders`, `list_structure_market_orders`, `list_character_market_order_history`, `list_corporation_market_order_history`, `get_market_history`, `list_market_prices`, `list_market_groups`, `get_market_group`, `list_market_types`. Exported plain functions the planners call, returning local structs and **no ESI model**: one-page functions that keep returning the page count, as `contract.ListPublic` does: `trade.Orders(ctx, client, regionID int64, orderType string, typeID int64, page int32) ([]MarketOrderBookEntry, int32, error)`, `trade.StructureOrders(ctx, client, structureID int64, page int32) ([]MarketOrderBookEntry, int32, error)` and `trade.Prices(ctx, client) ([]MarketPrice, error)`, each with a one-method interface (callers walk pages with `esi.AllPages`; a caller reading only page 1 would misprice); `industry_data.go` reads `MarketPrice`'s fields instead of the ESI model's.

- [ ] **Step 1: Move the three planner fakes** (`fakeMarketPricesESI`, `fakeMarketOrdersESI`, `fakeStructureMarketOrdersESI`) to `planner_internal_test.go`.
- [ ] **Step 2: Tests first, `trade/trade_test.go`:** per operation `MapsFields`, unknown character, error propagation and name resolution (type and region for the owner order tools; type and system for `market orders --region` and `market structure`, where structure orders have `SystemID 0` so the name is empty; type for prices and types, with `typeNames` parallel to `typeIds` and `""` on a miss), copied from `market_internal_test.go` :18–:936 and :1105–:1122. Add the **variant test for ruling 7** first: `market orders --region 10000002` selects `list_market_orders`, `--character` the character one, `--corporation` the corporation one, two owners is a usage error, none lists the three flags.
- [ ] **Step 3: Implement.** `list_market_orders` still doesn't validate `orderType`; ESI does. `sellBooks` and `fetchSellOrders` stay in `planner.go` until Task 6 and call `trade.Orders`.
- [ ] **Step 4: Move and register.** Paths: `market orders` (merged: `--character`, `--corporation`, `--region`), `market order-history` (merged: `--character`, `--corporation`), `market structure`, `market history`, `market prices`, `market groups`, `market group`, `market types`; `Groups` entry for `market`. Public: `market prices|history|groups|group|types|orders --region`.
- [ ] **Step 5: Parity and public-command tests**, one case per variant.
- [ ] **Step 6: Verify and commit** as Task 1 step 7.

### Task 6: `trade`, hubs and quote (6 tools) and the `Pricer`

**Files:**
- Create: `trade/hubs.go`, `trade/hubs_test.go`
- Modify: `mcp/hubs.go` (removed), `mcp/market_tools.go` (removed), `mcp/hubs_internal_test.go`, `mcp/planner.go` (builds a `trade.Pricer` per call), `mcp/industry_plan.go`, `mcp/industry_tools.go`, `mcp/nav_tools.go`, `mcp/haul_ships.go`, `mcp/hulls.go`, `mcp/ship_tools.go` (`shipCategoryID`), `mcp/overview.go`, `mcp/readiness.go` (`now`), `mcp/route_checks_internal_test.go`, `commands/operations.go`, `commands/mcp_tools_planner.go`, `cli/paths.go`, `commands/cli_test.go`, `commands/operations_test.go`, `operation/` only if `Worded` needs a helper

**Interfaces:**
- Consumes: SDE methods `Station`, `TypesByName`, `TypeBasics`, `RoutingSystems` and `StargateConnections` through small interfaces (the system lookup and the route graph stay the planners' own: `trade` declares one-method interfaces `systemLookup` and `gateJumps`, and the mcp planner passes its own `system` and `routeGraph`, so there is no second copy to drift), Task 4's `structure.Get`, Task 5's `trade.Orders`/`StructureOrders`, `contract.ListPublic`/`PublicItems` (validate's contracts), `nav`'s `RouteGraph.GateJumps` through a small interface (compare), `market` (the pure package), `config` through a small interface (`Load`, `Update`), `character.Open`.
- Produces: operations `list_hub_profiles`, `save_hub_profile`, `delete_hub_profile`, `validate_trade_hub`, `compare_trade_hubs`, `quote_market_purchase`; exported `trade.Pricer` with `Hub`, `HubBooks`, `Quote`, `ResolveItems`, `SetMarketCharacter`, `SetFallbackMarketCharacter` (names the author's; the signatures are the moved functions' with the planner receiver removed), `ItemInput`, `QuoteLine`, `Multibuy`. `shipCategoryID` and `now` stay in `mcp/` for their callers there (copy, not shared).

- [ ] **Step 1: Pin quote's behavior before moving it.** In `mcp/hubs_internal_test.go` (still on the planner), add tests for `quote_market_purchase` that exist nowhere today: an NPC hub, a shortfall (not enough sell volume), an unknown item (BadInput text), and a structure hub with and without a docking character. They pass on the unmoved code; commit them alone.
- [ ] **Step 2: Rewrite the hub tests** (`hubs_internal_test.go`: list, validate with NPC basket and contracts, validate structure needs a character and remembers it, compare, save and delete) on local fakes in `trade/hubs_test.go`, plus Step 1's quote tests, same cases and values.
- [ ] **Step 3: Implement `trade/hubs.go`** by moving `hubCharacter` (order: `marketCharacter`, `hub.ReadVia`, `fallbackMarketCharacter`, else the error; never tries characters blindly), `hubBooks`, `hubFacts`, `contractCheck`, `allOrders`, `quote`, `resolveItems` onto `Pricer`, with `validate_trade_hub`'s dated record taking a clock (`now func() time.Time`, replacing `today()` at `mcp/hubs.go:359`). The `hubs.go:43` error becomes a `Worded` error (ruling 3): a test proves MCP text is unchanged and the CLI's names its own flags. The `hub` input schema (`{{op list_hub_profiles}}`) and `validate_trade_hub`'s **output** schema (`{{op validate_trade_hub}}`) use placeholders; `config/config.go:127`'s hubs.yaml header text stays. `compare_trade_hubs` still turns an unreadable hub into a warning. `HubView` embeds `config.HubProfile` and `HubComparison` embeds `market.HubRank`; `DeletedOutput` gets a local copy.
- [ ] **Step 4: Rewire the planners.** `planner.go` builds one `trade.Pricer` per call and delegates `hub`, `hubBooks`, `quote` and `resolveItems` to it (about 25 call sites in `industry_plan.go`, `industry_tools.go` and `nav_tools.go`); `sellBooks` and `fetchSellOrders` move into `trade` with `hubBooks` and keep their four-at-a-time reads and first-error-only behavior. `mcp/` keeps `resolveType` (no trade tool uses it). Every planner test passes unchanged except for the receiver.
- [ ] **Step 5: Move and register.** Paths: `market hub list|save|delete|validate|compare`, `market quote`; `Groups` entry for `market hub`. `--json` is required for `items` (`quote`, `compare`) only. `basket` stays optional: it defaults to the 24 everyday goods, so `neat market hub validate --hub Jita` works without `--json`. Their help names the element fields (plan 3's `cli` change). Mark with `BadInput` (text unchanged): save id 0, structure hub without `characterId`, delete with no hub, validate with no hub, compare with no items or no hubs, an unknown hub, an unknown item, an unknown system.
- [ ] **Step 6: Parity tests** for all 6 (`validate` and `save` through both interfaces leave identical `hubs.yaml`), including `--json` `items` (and `basket`) cases, a usage error for `quote` and `compare` without `items`, and a `validate` with no basket that uses the default.
- [ ] **Step 7: Verify and commit** as Task 1 step 7.

### Task 7: Final counts and audit

Each PR carries its own docs (see "Pull requests"); this task is only what needs all three.

- [ ] **Step 1: Counts.** Update the assignment table's counts and status line (162 migrated, 115 remain) and `CLAUDE.md`'s Migration paragraph.
- [ ] **Step 2: Audit.** `grep` the repo for `getUniverseStructure`, `listUniverseSystemKills`, `resolveUniverseNames`, `hubBooks` and each deleted `Add...` name: none remain. Confirm no deleted test lost coverage: every deleted test's case appears in a new test (list them in the commit message). `mcp/universe.go`, `structures.go`, `activities.go`, `saved_structures.go`, `market.go`, `market_tools.go` and `hubs.go` no longer exist.
- [ ] **Step 3: Verify and commit** as Task 1 step 7.

---

## Self-review

- **Coverage:** 62 tools = `universe` 28 + `structure` 13 + `mercenaryden` 4 + `trade` 17. Task 1 has 16 and Task 2 has 12 (the 28 `universe` rows); Task 3 has 12 (4 dens and operations, 8 structure reads); Task 4 has 5 (the other 5 `structure` rows, two of which, `list_universe_structures` and `get_universe_structure`, sit in `mcp/universe.go` today); Task 5 has 11 and Task 6 has 6 (the 17 `trade` rows). 16 + 12 + 12 + 5 + 11 + 6 = 62.
- **Types:** `Position` is declared in Task 1 and used in Task 4. `structure.Get` is declared in Task 4 and used in Task 6. `trade.Orders`/`StructureOrders` are declared in Task 5 and used in Task 6.
- **Known risk:** Task 6 is the riskiest (about 25 planner call sites and rewritten tests). If a reviewer finds a planner price differing, stop and split `Pricer` out as its own task before moving the hub tools.
