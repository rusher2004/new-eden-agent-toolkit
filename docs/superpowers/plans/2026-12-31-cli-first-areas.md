# CLI plan 3: the first 56 of the remaining areas — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Add the small error wrapper that makes bad input exit 2, clear the leftovers from plan 2, then move 56 tools from 16 areas (the 12 with no open question, plus `wallet`, `asset`, `clone` and `location`) out of `mcp/` so they run from both interfaces.

**Architecture:** Unchanged from plans 1 and 2: logic in domain packages, `operation` as the contract, `mcp/` and `cli/` as thin adapters, `commands/` as the composition root. `corporation/corporation.go` and `contract/contract.go` are the worked examples; "The recipe" below says what a move is.

**Tech Stack:** Go 1.26, `urfave/cli/v3`, `modelcontextprotocol/go-sdk` v1.8.0, `google/jsonschema-go`. No new dependencies.

**Spec:** `docs/superpowers/specs/2026-11-25-cli-interface-design.md`. **Paths and owner decisions:** `docs/superpowers/plans/2026-11-25-tool-package-assignment.md`, and the owner's answers to `2026-12-30-plan-3-open-questions.md` (all 15 accepted as recommended, recorded in Task 1). **Tracking issue:** #60.

## This plan's place in the whole

Plan 3 is the first of four batches that move the 233 tools still in `mcp/` (the open-questions file's "Suggested order": step 1 and 2 are this plan). After it, 100 of 277 tools run from the CLI. Plan 3b moves `universe`, `structure` (with `mercenaryden`) and `trade`; 3c `fleet`, `mail`, `calendar`, `game`, `server`, `faction-warfare`, `skinr`, `war`, `freelance-job`, `military-campaign`, `itemstats`; 3d the planners (`route`, `haul`, `ship`, `logistics`, `build`, `mining`) and `list_jump_clones`. Plan 4 makes several neat processes safe together, plan 5 switches docs, skills and plugin to the CLI. Until plan 5 the CLI is a preview: server instructions and skills don't change.

**Left out of this batch:** `list_jump_clones` (clone group, but it runs on the planner's readiness code, so it moves with plan 3d) and `list_location_assets` (`logistics`). `clone` therefore moves 2 of its 3 tools.

## Global Constraints

Everything in plans 1 and 2's "Global Constraints" still binds. The ones most at risk here:

- `TestMCPToolListMatchesGolden` stays green, without `-update`, through every task. Placeholders must render to exactly today's text for MCP clients, and runtime text (errors, warnings) stays word for word the same.
- No behavior changes in a move: same checks, same order, same error text, same enrichment. A bug found on the way gets its own issue or its own commit.
- Domain packages never import `mcp`, `cli`, `commands`, the MCP SDK, urfave/cli or `net/http`; `cli` imports only `operation` from this module. `archaudit` and `ifaceaudit` run in `go test ./...`.
- A domain package declares the small interfaces it needs and takes the ESI openers, the character registry and name resolvers through them (`loyalty.New` shape). It names no `esi.Client`, `sde.Store` or `config.Store`.
- Input and output types carry no ESI model (`commands/operations_test.go` checks every operation). MCP output can't be self-referential.
- Write tools (`contact add|update|remove`, `fitting create|delete`) keep `Kind: Write`, say in their description that they change state on EVE's server, and take no confirmation parameter.
- Run the slow packages in parallel: `go test ./mcp ./commands ./cli ./operation` and the rest of the module as separate commands.

## The recipe

Every area task is this move, with the specifics in its own task:

1. Read the area's `mcp/*.go` and its tests. List each tool's input and output types, enrichment (`resolve*Names`) and the plain functions other `mcp/` files call.
2. Create `<pkg>/<pkg>.go` (and `<pkg>_test.go`): `Service`, `New(openers..., characters, types, names)`, `Operations() []operation.Operation`. Move the logic and the types as they are. Tool descriptions and schema text that name another tool use `{{op name}}` and `{{in op.field}}`; text naming a tool that hasn't moved stays literal and goes on the allowlist from Task 3.
3. Move the tests with the code: same cases, `package <pkg>_test`, fakes in the test file, the opener asserting which character it was asked for.
4. Export, in the domain package, any plain function another `mcp/` file still calls (as `contract.ListPublic` is), and make `mcp/` import it. Delete the moved `Add...` functions, types and tests from `mcp/`.
5. Add the tool names to `Operations` in `commands/operations.go`, delete their `mcp.Add...` lines from `commands/mcp_tools_*.go`, add each to `cli/paths.go`'s `DefaultTable` with the path from the assignment table, and a `Groups` entry for a new group.
6. Add the area to `TestCLIAndMCPReturnTheSameJSON_EveryArea` (`commands/cli_test.go`): the same fakes, the same input through `mcp` and `cli`, byte-identical JSON. A merged command gets one case per variant.
7. Run `go generate ./...` (the tool docs change only if a description does, which it must not), `go vet`, `gofmt`, and `go test ./...` with the golden file unchanged.

A task is done when step 7 is clean and the reviewer finds no behavior change.

## Review Focus

Failure modes no task's happy path covers; each has a test in the named task.

- Bad input that only the operation can detect exits 1, not 2, or its MCP text changes (Task 2).
- `contact list --alliance 5` runs the corporation or character version, or `--corporation` and `--alliance` together silently picks one (Task 6).
- A public command (`alliance get`, `killmail get`, `sovereignty campaigns`, `incursion list`, `insurance prices`, `planet schematic`) needs a logged-in character or opens the keychain (Tasks 4, 5).
- `search find --strict` unset behaves differently from `--strict=false`, or the CLI sends a zero page, division or `--from` as if it were given (Tasks 5, 8, 9).
- `fitting create` loses its nested items on the command line, or `--json` and flags disagree (Task 7).
- A `contact add` with an unknown `--standing` writes before validating (Task 6).
- A moved operation's `*Name` enrichment differs between interfaces, or a failed name lookup fails the call (every area; Task 3's parity test).
- Help for a moved command still shows `{{...}}` or an MCP tool name (every area; Task 3's test).
- A planner that called a moved function (`listAssets`, `getUniverseStructure`) behaves differently after it moves (Tasks 9, 10).

## File Structure

- `operation/`: `BadInput(err)` (Task 2).
- `character/`: gains the generic acting-character `Open` helper; `contract`, `corporation` and `character` use it (Task 3).
- New domain packages: `alliance`, `planet`, `sovereignty`, `incursion`, `insurance`, `search`, `killmail`, `accesslist`, `contact`, `fitting`, `project`, `skill`, `clone`, `location`, `wallet`, `asset`, each one file plus its test.
- `universe/names.go`: grows the planet, region, constellation and group name resolvers the moved tools use (`mcp/enrich.go`'s loops move onto `universe.NameMap`).
- `mcp/`: loses the matching files; `planner` code imports `asset` and `skill` for the functions it calls.
- `cli/paths.go`, `commands/operations.go`, `commands/mcp_tools_*.go`, `commands/cli_test.go`: as in the recipe.

## Pull requests

Four stacked PRs, each with its own `VERSION` bump, `go generate ./...` and `CHANGELOG.md` entry.

| PR | Tasks | Version | Players see |
|---|---|---|---|
| A | 1–3 | 0.25.1 | nothing |
| B | 4–5 | 0.26.0 | `neat alliance`, `planet`, `sovereignty`, `incursion`, `insurance`, `search`, `killmail`, `access-list` (preview) |
| C | 6–8 | 0.27.0 | `neat contact`, `fitting`, `project`, `skill` (preview) |
| D | 9–11 | 0.28.0 | `neat clone`, `location`, `wallet`, `asset` (preview) |

PR A is a docs change plus small Go changes: it still bumps `VERSION`, because the versiongate counts Go source.

---

### Task 1: Record the owner's answers

**Files:**
- Modify: `docs/superpowers/plans/2026-12-30-plan-3-open-questions.md` (status line and a "Decided" line under each question), `docs/superpowers/plans/2026-11-25-tool-package-assignment.md` (open questions 2, 4–11, 13–15 marked decided; rows for 2, 4, 5, 9, 10 changed to the decided paths and packages; `NEEDS DECISION` rows become `decided`; the `list_jump_clones` row notes it moves in 3d)

**Interfaces:** none.

- [ ] **Step 1: Record the decisions.** On 2026-12-30 the owner accepted every recommendation: 2, 4, 5, 6, 7, 8, 9, 10, 11, 13, 14, 15, A, B and C. Rewrite the assignment table's rows to match: `faction-warfare faction-stats`, `structure public`, `skinr public-listings` (2); `get_route` → `route plan` in package `route` (4); singular get commands (5); `--campaign` an owner flag (6); `server esi ...` (11); `itemstats` for `neat dogma` (8); a `mining` package under `neat industry` (9); all four dens tools in `mercenaryden` as `mercenary-den list|get|operations|operation` (10); `--character` replaces `--corporation-character` on `list_haul_ships` and `list_location_assets` only (B); the verb-test rule dropped from the spec's rules (C, edit the spec's rule text and note it in the spec's status line). Question A's decision is built in Task 2.
- [ ] **Step 2: Run `go test ./tools/... ./commands`.** The table's tool list is checked against the golden file by a test; it must still pass.
- [ ] **Step 3: Commit** (`docs: record the owner's plan 3 decisions`).

### Task 2: `operation.BadInput`

**Files:**
- Modify: `operation/operation.go`, `operation/operation_test.go`, `character/info.go` or `character/login.go` (wherever `update_character_details` rejects an empty update), the CLI's exit mapping in `cli/build.go` only if it doesn't already use `errors.Is(err, operation.ErrInvalidInput)`; tests in `commands/cli_test.go`

**Interfaces:**
- Produces: `func BadInput(err error) error`: returns an error whose `Error()` is exactly `err.Error()`, for which `errors.Is(e, ErrInvalidInput)` is true and `errors.Is(e, err)` stays true; `BadInput(nil)` is nil. Later tasks wrap their own input checks in it.

- [ ] **Step 1: Write the failing tests** in `operation/operation_test.go`: `TestBadInput_KeepsText` (same string as the wrapped error), `TestBadInput_IsInvalidInput`, `TestBadInput_KeepsCause`, `TestBadInput_Nil`.
- [ ] **Step 2: Write the failing CLI test** `TestCLI_UpdateNothingToChangeExits2` in `commands/cli_test.go`: `neat character update --character 7` with no change exits 2, and the same call through MCP returns the error text it does today, byte for byte.
- [ ] **Step 3: Implement `BadInput`** with an unexported type that has `Error()` returning the inner text and `Is(target error) bool` matching `ErrInvalidInput`, plus `Unwrap`. Wrap the empty-update error in `character`.
- [ ] **Step 4: Run** `go test ./operation ./character ./commands ./cli ./mcp`. Expected: pass, golden unchanged.
- [ ] **Step 5: Commit** (`feat(operation): BadInput marks input errors without changing their text`).

### Task 3: Plan 2's leftovers

**Files:**
- Modify: `character/` (new `open.go` with the generic helper), `contract/contract.go`, `corporation/corporation.go`, `character/info.go` (use it), `character/info_test.go`, `cli/build.go`, `cli/variants.go`, `cli/variants_test.go`, `universe/names.go`, `sso/oauth.go` and its test, `commands/cli_test.go`

**Interfaces:**
- Produces: `func Open[C any](ctx context.Context, store loader, open func(ctx context.Context, characterID int32) (C, error), characterID int32) (C, error)` in `character`: the logged-in check (`Known`) then the opener, returning `ErrNotFound`-wrapped errors exactly as the three copies do today. A `names` interface stays per package.

- [ ] **Step 1: Hoist `open`.** Replace the identical helpers in `contract` and `corporation` and the similar one in `character` with `character.Open`. Their tests pass unchanged; add `character.Open`'s own tests (unknown character: `ErrNotFound`, nothing opened; opener error passes up wrapped).
- [ ] **Step 2: Widen `TestCLIHelpHasNoPlaceholdersOrToolNames`.** It checks every tool name from the full `listTools` output, not only `table.Commands`, against all CLI help. Names of tools not yet migrated that help still mentions go in `allowedUntilMigrated` (a map from tool name to the command whose help mentions it, each entry commented); every later task deletes the entries its area clears. A new mention not on the list fails.
- [ ] **Step 3: Minor fixes**, each with a test where it can fail: a merged int flag out of range names the flag, not `/properties/...` (`usageMessage`); an optional foreign owner flag is rejected or its help says so; an owner given as `0` counts as given, by flag and in `--json`; "see action" becomes "see execute" in `cli/build.go`; `universe.NameMap` gets its doc comment; the logged-in lookups' fake opener in `character/info_test.go` asserts the character ID, and the history and portrait tests assert the ID ESI got.
- [ ] **Step 4: Ctrl-C in `neat character add`** returns an error that names the characters already saved (`sso/oauth.go`, after `s.wait`), still exit 1. Test with a login that saves one character and is then cancelled.
- [ ] **Step 5: Bump** `VERSION` to 0.25.1, `go generate ./...`, add the changelog entry, run all tests, commit (`refactor: plan 3 groundwork`). Open PR A against `main`.

### Task 4: `alliance`, `planet`, `sovereignty`, `incursion`, `insurance`

**Files:**
- Create: `alliance/alliance.go`, `planet/planet.go`, `sovereignty/sovereignty.go`, `incursion/incursion.go`, `insurance/insurance.go`, each with `_test.go`
- Modify: `mcp/alliance.go`, `mcp/planetary_interaction.go`, `mcp/sovereignty.go`, `mcp/incursions.go`, `mcp/insurance.go` (delete the moved code), `universe/names.go`, and the recipe's shared files

**Interfaces:**
- Consumes: `character.Open` (Task 3); `universe.NewNamer`, `NewTypeNamer`.
- Produces: operations and paths:

| Tool | Command | Notes |
|---|---|---|
| `list_alliances`, `get_alliance`, `list_alliance_corporations`, `get_alliance_icons` | `alliance list`, `get`, `corporations`, `icons` | public client only; `--alliance` |
| `list_character_planets`, `get_character_planet`, `get_planetary_schematic`, `list_corporation_customs_offices` | `planet list`, `get`, `schematic`, `customs-offices` | schematic is public; customs offices need `--corporation` and the acting `--character`, and take `--page` |
| `list_sovereignty_campaigns`, `list_sovereignty_systems` | `sovereignty campaigns`, `systems` | public |
| `list_incursions` | `incursion list` | public |
| `list_insurance_prices` | `insurance prices` | public |

- [ ] **Steps 1–7: the recipe**, one package at a time, one commit each (five commits). Planet and system names the moved code resolves go through `universe` (add `PlanetNames` and the others `mcp/enrich.go` needs; move those loops of `enrich.go` onto `universe.NameMap`, delete what is no longer used).
- [ ] **Step 8: Public-command tests**: each public command above runs with an empty character registry and an opener that fails the test if called.

### Task 5: `killmail`, `search`, `access-list`

**Files:**
- Create: `killmail/killmail.go`, `search/search.go`, `accesslist/accesslist.go`, with tests
- Modify: `mcp/killmails.go`, `mcp/search.go`, `mcp/access_list.go`, recipe files

**Interfaces:**
- Produces:

| Tool | Command | Notes |
|---|---|---|
| `get_killmail` | `killmail get` | public: `--killmail`, `--killmail-hash` |
| `list_character_killmails_recent`, `list_corporation_killmails_recent` | `killmail list` | owner `--character` / `--corporation`; the corporation one takes the acting `--character` and `--page` |
| `search_character` | `search find` | `--character --search --categories --strict` |
| `list_access_lists`, `get_access_list` | `access-list list`, `get` | `--character`, `--access-list` |

- [ ] **Steps 1–7: the recipe.** Keep `KillmailItem` and `KillmailInnerItem` as two non-recursive types. `search find`'s `--strict` is an optional bool: absent means the same default MCP uses.
- [ ] **Step 8: Tests**: `killmail list` with both owners given is a usage error; `search find` without `--strict` sends exactly what the MCP call sends; `get_killmail` needs no logged-in character.
- [ ] **Step 9: Bump** `VERSION` to 0.26.0, generate, changelog, run all tests, open PR B (base: PR A's branch).

### Task 6: `contact`

**Files:**
- Create: `contact/contact.go`, `contact/contact_test.go`
- Modify: `mcp/contacts.go` (delete), `mcp/enrich.go` if it holds contact lookups, recipe files

**Interfaces:**
- Produces: nine operations, six of them merged behind owner flags:

| Command | Operations |
|---|---|
| `contact list` | `--character` → `list_character_contacts`; `--corporation` → `list_corporation_contacts`; `--alliance` → `list_alliance_contacts` |
| `contact labels` | the same three owners → `list_*_contact_labels` |
| `contact add` | `add_character_contacts`: `--character --contact-ids --standing --label-ids --watched` |
| `contact update` | `update_character_contacts`: same flags |
| `contact remove` | `remove_character_contacts`: `--character --contact-ids` |

- [ ] **Steps 1–7: the recipe.** The corporation and alliance variants also take the acting `--character` (`characterId`); the more specific owner wins, as in `contract list`. Wrap input the operation alone can detect (an unknown standing, empty `contactIds`) in `operation.BadInput`.
- [ ] **Step 8: Tests**: `--corporation` with `--alliance` is a usage error; no owner given is a usage error listing the owner flags; `contact add --standing 11` fails with exit 2 before any ESI call; `contact add --help` opens nothing; the MCP texts for the three writes are unchanged.

### Task 7: `fitting`, `project`

**Files:**
- Create: `fitting/fitting.go`, `project/project.go`, with tests
- Modify: `mcp/fittings.go`, `mcp/fitting.go` (only the moved tools; the dogma fit builder in `fitting.go` stays), `mcp/corporation_projects.go`, recipe files

**Interfaces:**
- Produces:

| Tool | Command | Notes |
|---|---|---|
| `list_character_fittings` | `fitting list` | `--character` |
| `create_character_fitting` | `fitting create` | write; `--name --description --ship-type`, items through `--json` |
| `delete_character_fitting` | `fitting delete` | write; `--fitting` |
| `list_corporation_projects`, `get_corporation_project_detail`, `list_corporation_project_contributors`, `get_corporation_project_contribution` | `project list`, `get`, `contributors`, `contribution` | `--corporation`, acting `--character`, `--project`, `--state --after --before --limit`, `--target-character` |

- [ ] **Steps 1–7: the recipe.** The package for the first three is named `fitting` and must not collide with `mcp/fitting.go`'s dogma builder, which stays in `mcp` for the planners.
- [ ] **Step 8: Tests**: `fitting create` through flags plus `--json` items gives the same ESI request as MCP; `fitting delete` without `--fitting` is a usage error naming `--fitting`.

### Task 8: `skill`

**Files:**
- Create: `skill/skill.go`, `skill/skill_test.go`
- Modify: `mcp/skills.go` (delete), `mcp/readiness.go`, `mcp/overview.go`, `mcp/industry_tools.go` and any other planner file that calls its skill-reading functions (import `skill`), recipe files, then bump `VERSION` to 0.27.0, generate, changelog, open PR C

**Interfaces:**
- Produces: `list_character_skills` → `skill list`, `get_character_attributes` → `skill attributes`, `list_character_skill_queue` → `skill queue`, all `--character`; plus exported plain functions for what the planners call (found by deleting `mcp/skills.go` and compiling).

- [ ] **Steps 1–7: the recipe.** Planner behavior must not change: the existing `readiness`, `overview` and `check_build_skills` tests pass unmodified.
- [ ] **Step 8: Tests**: `skill queue`'s output matches MCP's for the same fake.

### Task 9: `clone`, `location`

**Files:**
- Create: `clone/clone.go`, `location/location.go`, with tests
- Modify: `mcp/clones.go` (delete `get_character_clones`, `list_character_implants`; `list_jump_clones` stays), `mcp/location.go`, `mcp/character.go` (only `get_character_fatigue`), and the planner files that call their functions, recipe files

**Interfaces:**
- Produces: `get_character_clones` → `clone list`, `list_character_implants` → `clone implants`; `get_character_location` → `location get`, `get_character_online` → `location online`, `get_character_ship` → `location ship`, `get_character_fatigue` → `location fatigue`; all `--character`. Exported plain functions for what `overview.go` and `readiness.go` call (the six per-character reads run in parallel there and keep doing so).

- [ ] **Steps 1–7: the recipe.** `list_jump_clones`'s description may name `get_character_clones`: that text becomes a placeholder only when the tool moves in 3d, so the CLI allowlist notes the mention.
- [ ] **Step 8: Tests**: a character with no location (docked nowhere, ESI 404) returns the same result in both interfaces.

### Task 10: `wallet`

**Files:**
- Create: `wallet/wallet.go`, `wallet/wallet_test.go`
- Modify: `mcp/wallet.go` (delete), recipe files

**Interfaces:**
- Produces: three merged commands: `wallet balance` (`--character` → `get_wallet_balance`; `--corporation` → `list_corporation_wallets`), `wallet journal` (`list_character_wallet_journal` / `list_corporation_wallet_journal`, `--page`, corporation `--division`), `wallet transactions` (`list_character_wallet_transactions` / `list_corporation_wallet_transactions`, `--from`, corporation `--division`). The corporation variants take the acting `--character`. Output shapes differ per owner, as decided in question 13; the merged help shows each.

- [ ] **Steps 1–7: the recipe.** Transactions enrich `TypeName` through `universe.TypeNamer`.
- [ ] **Step 8: Tests**: `--division` with `--character` is a usage error naming the flag; `--from` omitted sends no `from_id`; a corporation with no wallet role returns MCP's error text.

### Task 11: `asset`

**Files:**
- Create: `asset/asset.go`, `asset/asset_test.go`
- Modify: `mcp/assets.go` (delete), `mcp/haul_ships.go`, `mcp/industry_tools.go`, `mcp/location_assets.go`, `mcp/ship_tools.go` (import `asset` for `ListAssets`, `AllPages` and `AssetItem`), recipe files, then bump `VERSION` to 0.28.0, generate, changelog, update `CLAUDE.md` (package table row for each new package, "So far" counts), `docs/README.md` and `README.md`'s CLI section, open PR D

**Interfaces:**
- Produces: `asset list` (`--character` → `list_assets`; `--corporation` → `list_corporation_assets`, `--page`), `asset locations lookup` (`get_asset_locations` / `get_corporation_asset_locations`, `--item-ids`), `asset names lookup` (`get_asset_names` / `get_corporation_asset_names`), `asset container-logs` (`list_corporation_container_logs`: `--corporation`, acting `--character`, `--page`). `asset.ListAssets` and `asset.AllPages` are exported for the planners.

- [ ] **Steps 1–7: the recipe.** `AssetItem` keeps its fields; `allAssetPages`'s truncation behavior is unchanged.
- [ ] **Step 8: Tests**: every planner test that fed assets (`haul_ships`, `ship_tools`, `industry_tools`, `location_assets`) passes unmodified; `asset names lookup` with more item IDs than ESI's limit behaves as MCP does.
- [ ] **Step 9: Final docs pass**: `CLAUDE.md`'s "Migration in progress" paragraph (100 of 277 tools), the assignment table's rows marked migrated, `docs/README.md`, and the open-questions file's "What is left" table, for the new count.
