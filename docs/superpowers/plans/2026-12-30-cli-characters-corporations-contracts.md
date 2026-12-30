# CLI plan 2: owner flags, adapter wording, and the character, corporation and contract areas — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Give the CLI the three features the large areas need (one command serving several owners, flag renames, and text that names tools or commands depending on the interface), then move the 42 character, corporation and contract tools out of `mcp/` so they run from both interfaces.

**Architecture:** Unchanged from plan 1: logic in domain packages, `operation` as the contract, `mcp/` and `cli/` as thin adapters, `commands/` as the composition root. `loyalty/loyalty.go` is the worked example for a domain package. New here: the operation contract learns how an adapter names operations and inputs, and the `cli/` table maps one path to several operations.

**Tech Stack:** Go 1.26, `urfave/cli/v3`, `modelcontextprotocol/go-sdk` v1.8.0, `google/jsonschema-go`. No new dependencies.

**Spec:** `docs/superpowers/specs/2026-11-25-cli-interface-design.md`. **Paths and owner decisions:** `docs/superpowers/plans/2026-11-25-tool-package-assignment.md`. **Tracking issue:** #60.

## This plan's place in the whole

Plan 2 of 5 (the list is in `2026-11-25-cli-foundation.md`). After it, 44 of 277 tools run from the CLI, as 41 commands: `contract list`, `contract items` and `contract bids` each serve two. Plan 3 moves the remaining areas, plan 4 makes several neat processes safe together, plan 5 switches the docs, skills and plugin to the CLI. The CLI stays a preview until then: server instructions and plugin skills don't change here.

## Global Constraints

Everything in plan 1's "Global Constraints" still binds. The ones most at risk here:

- `TestMCPToolListMatchesGolden` stays green, without `-update`, through every task. Placeholders must render to exactly today's text for MCP clients.
- Runtime text (errors and `warnings`) that MCP clients see also stays word for word the same. The golden file doesn't cover it, so the moved tests must.
- No behavior changes in a move: same checks, same order, same error text, same enrichment. A bug found on the way gets its own issue or its own commit, never a silent fix inside a move.
- Domain packages never import `mcp`, `cli`, `commands`, the MCP SDK, urfave/cli or `net/http`; `cli` imports only `operation` from this module. `archaudit` and `ifaceaudit` run in `go test ./...`.
- Run the slow packages in parallel, not one after another, when checking a task: `go test ./mcp ./commands ./cli ./operation` and the rest of the module as separate commands.

## Decisions made in this plan

- **Tool names appear in more than descriptions.** The spec's `{{op name}}` placeholder covers descriptions. A scan of the golden file found other tools named in 7 descriptions and in 53 tools' schema text, and the moved code also names them in warnings and errors. So static text (descriptions, schema text) uses placeholders, and runtime text asks the context.
- **Output is never scanned for placeholders.** Results carry text players wrote (contract titles, notes, notifications). Rewriting `{{...}}` in output would alter their data, so runtime text is worded when it is built.
- **Input names are worded too.** `add_character`'s description says "pass characterId", which on the command line is `--character`. The same mechanism renders input names.
- **Owners are named by input field, not by flag** (`corporationId`, not `--corporation`), so the same rule picks the operation for flags and for `--json`.

## Review Focus

Failure modes no task's happy path covers; each has a test in the named task.

- An MCP client sees `{{op ...}}` or a `neat ...` command anywhere in `tools/list`, a warning or an error (Tasks 1, 2, 7).
- A contract title or character note containing `{{op add_character}}` comes back changed (Task 2).
- `contract items --contract 5` with no owner makes any ESI call, public or private (Task 4).
- `--corporation` and `--alliance` together silently picks one (Task 4).
- A flag the selected operation doesn't take (`contract bids --character 7 --contract 5 --page 2`: only the corporation version has pages) is silently dropped (Task 4).
- A required flag missing from a merged or renamed command is reported by its JSON name instead of its flag (Tasks 3, 4).
- `neat character remove` deletes stored credentials but fails to save the config, or the reverse (Task 7).
- `neat character add` leaves port 48211 bound after Ctrl-C (Task 7).

## File Structure

- `operation/names.go`: how an adapter names operations and inputs; placeholders; runtime wording.
- `cli/paths.go`: `Table` maps an operation to a `Command` (path, owner, flag renames).
- `cli/variants.go`: one leaf over several operations: merged flags, help, selection.
- `universe/names.go`: grows race, bloodline, faction, system, station and moon names.
- `character/`: `character.go` (the logged-in check, as now), `info.go` (the 11 lookups), `login.go` (add, list, update, remove, scope groups).
- `corporation/corporation.go`: 17 operations. `contract/contract.go`: 9 operations.
- `mcp/`: loses `add_character.go`, `list_characters.go`, `remove_character.go`, `update_character_details.go`, `contracts.go` and most of `character.go` and `corporation.go`.
- `commands/operations.go`: builds the new services; `commands/mcp_tools_*.go` lose the matching lines; `commands/login.go` holds `ssoLogin` (moved from `mcp_tools_admin.go`).

## Pull requests

Four stacked PRs, each with its own `VERSION` bump, `go generate ./...` and `CHANGELOG.md` entry.

| PR | Tasks | Version | Players see |
|---|---|---|---|
| A | 1–4 | 0.22.1 | nothing |
| B | 5–7 | 0.23.0 | `neat character ...` (preview) |
| C | 8 | 0.24.0 | `neat corporation ...` (preview) |
| D | 9–10 | 0.25.0 | `neat contract ...` (preview) |

---

### Task 1: Adapter wording in `operation`

**Files:**
- Create: `operation/names.go`, `operation/names_test.go`
- Modify: `operation/operation.go` (`New` checks placeholders)

**Interfaces:**
- Produces:
  ```go
  // Names is how an adapter refers to operations and their inputs.
  // An alias of an unnamed interface, so a package can implement Worded
  // without importing operation.
  type Names = interface {
      Op(name string) string           // "add_character" or "neat character add"
      Input(op, field string) string   // "characterId" or "--character"
  }
  func Render(text string, n Names) string                            // {{op list_characters}}, {{in add_character.characterId}}
  func RenderSchema(s *jsonschema.Schema, n Names) *jsonschema.Schema // a copy with every description rendered
  func References(op Operation) []Reference                           // every placeholder in op's description and schemas
  func WithNames(ctx context.Context, n Names) context.Context
  func NamesFrom(ctx context.Context) Names                           // operation and field names as they are when none is installed
  // Worded is implemented by an error whose message tells the caller what to run next.
  type Worded interface{ error; ErrorFor(n Names) string }
  func ErrorText(err error, n Names) string
  ```

- [ ] **Step 1: Write failing tests:**
  - `TestRender_ReplacesPlaceholders`: both kinds, several in one string, with a fake `Names`; text without placeholders is returned unchanged.
  - `TestNew_PanicsOnMalformedPlaceholder`: an unknown kind (`{{tool x}}`), a missing name and an `in` without a field each panic with the operation's name, in the description and in a struct tag. Checking here means `Render` can't fail later.
  - `TestRenderSchema_CopiesAndRendersNested`: a description on a property, on an array's items and on a nested object; the original schema is unchanged.
  - `TestNamesFrom_DefaultsToPlainNames`.
  - `TestErrorText_RewordsWrappedError`: `fmt.Errorf("list members: %w", worded)` keeps the outer text and rewords only the inner message; the same inside `errors.Join`; an error with no `Worded` in it gives `err.Error()`.
- [ ] **Step 2: Run, expect FAIL** (`go test ./operation`).
- [ ] **Step 3: Implement.** `ErrorText` finds the `Worded` error with `errors.As` and replaces its `Error()` text inside the full message, so wrapping context survives.
- [ ] **Step 4: Run, expect PASS.**
- [ ] **Step 5: Commit** (`feat(operation): let each adapter word operation and input names`).

### Task 2: Both adapters use it

**Files:**
- Modify: `mcp/register.go`, `mcp/register_test.go`, `cli/build.go`, `cli/build_test.go`, `esi/scopes.go` and its test

**Interfaces:**
- Consumes: Task 1.
- Produces: `ErrorFor` on `*esi.MissingScopeError`, whose parameter is the same unnamed interface type written out in `esi`, so `esi` doesn't import `operation`. This only works because `operation.Names` is an alias: Go requires identical parameter types, and a separately declared named interface doesn't satisfy `Worded` (checked with a small program on 2026-12-30).

- [ ] **Step 1: Write failing tests:**
  - `TestRegister_RendersPlaceholdersAsToolNames`: description, input schema and output schema.
  - `TestRegister_ErrorsKeepToolNames`: a wrapped `Worded` error gives the same text as `err.Error()`.
  - `TestBuild_RendersPlaceholdersAsCommands`: help text and flag usage say `neat demo lookup` and `--character`.
  - `TestBuild_ReferenceToUnknownOperationFails`: `Build` names the operation holding the reference and the missing one. This is what stops an area from landing before the ones its text points at.
  - `TestBuild_ErrorNamesCommand`: the stderr error names `neat demo lookup`.
  - `TestBuild_OutputIsNotRendered`: an output string holding `{{op demo_lookup}}` is printed unchanged; the same for `Register`.
  - `TestMissingScopeError_ErrorFor`: with plain names, exactly today's `Error()` text; with command names, `neat character add`, `--character` and `--scope-groups`.
- [ ] **Step 2: Run, expect FAIL.**
- [ ] **Step 3: Implement.** Each adapter has one small `Names` implementation, installs it with `WithNames` before `Run`, and passes errors through `ErrorText`. At run time an operation the CLI table doesn't have renders as its plain name: until PR B adds `add_character`, a missing scope on `neat loyalty points` still names the tool.
- [ ] **Step 4: Run `go test ./mcp ./cli ./esi ./operation ./commands`, expect PASS**, the golden included.
- [ ] **Step 5: Commit** (`feat: adapters word tool and command names in help, schemas and errors`).

### Task 3: Command table entries and flag renames

**Files:**
- Modify: `cli/paths.go`, `cli/build.go`, `cli/flags.go`, `cli/build_test.go`, `commands/cli_test.go`

**Interfaces:**
- Produces:
  ```go
  type Command struct {
      Path  []string
      Owner string            // input field that selects this operation when Path is shared (Task 4)
      Flags map[string]string // input field -> flag name, where the derived name isn't wanted
  }
  type Table struct {
      Commands map[string]Command // replaces Paths
      Groups   map[string]string
  }
  ```

- [ ] **Step 1: Write failing tests:**
  - `TestBuild_RenamedFlag`: `corporationCharacterId` renamed to `character` is accepted as `--character` and reaches the operation; the derived `--corporation-character` is an unknown flag.
  - `TestBuild_RenamedFlagInMissingInputError`: leaving it out reports `--character`.
  - `TestBuild_RenameProblemsFailBuild`: a rename for a field the input doesn't have, to a reserved flag (`json`, `pretty`, `help`, `h`), to a flag another field has, and to a name that isn't kebab-case.
  - `TestBuild_JSONKeepsFieldNames`: `--json` still takes `corporationCharacterId`.
- [ ] **Step 2: Run, expect FAIL.**
- [ ] **Step 3: Implement**, moving the two loyalty entries to `Commands`. No current tool needs a rename: the feature lands now because the owner decided it with the rest of the table's shape, and plan 3's hauling area uses it.
- [ ] **Step 4: Run `go test ./cli ./commands`, expect PASS.**
- [ ] **Step 5: Commit** (`feat(cli): command table entries with flag renames`).

### Task 4: One command, several owners

**Files:**
- Create: `cli/variants.go`, `cli/variants_test.go`
- Modify: `cli/build.go`

**Interfaces:**
- Consumes: Task 3's `Command.Owner`.
- Produces: `Build` accepts operations that share a path when each has a different `Owner`.

The rule, as the owner decided it:

1. Of the variants whose owner field is given, ignore `characterId` if any other owner is given: it is then the acting character.
2. Exactly one left: run it. More than one: usage error naming the flags that conflict.
3. None: run the variant with an empty `Owner` if the path has one, otherwise a usage error listing the owner flags.

- [ ] **Step 1: Write failing tests**, over demo operations for a character, a corporation, an alliance and no owner:
  - `TestVariants_Selection`, a table: character alone; corporation with character; corporation alone (selected, then fails because its acting character is missing, naming `--character`); corporation with alliance (usage error); no owner with and without an empty-owner variant.
  - `TestVariants_SelectionFromJSON`: the same rule over `--json` and `--json -`; a `null` owner counts as not given; input that isn't an object is a usage error.
  - `TestVariants_UsageErrorRunsNothing`: `source` is never called.
  - `TestVariants_FlagOfAnotherVariantIsUsageError`: the message names the flag and the selected owner flag.
  - `TestVariants_Help`: each variant's description under its owner flag; a flag required by only some variants says which; a flag only some take says which.
  - `TestVariants_BuildErrors`: two variants with the same owner; an `Owner` the input has no field for; variants mixing `Read` and `Write`; one flag name with different value types across variants; a shared path where a variant has no `Owner` set by mistake (two empty ones).
- [ ] **Step 2: Run, expect FAIL.**
- [ ] **Step 3: Implement.** An integer flag that is `int32` in one variant and `int64` in another becomes an `int64` flag; `Decode` then rejects a value the chosen operation can't hold (exit 2). Everything after selection reuses the existing leaf code, so warnings, signals and exit codes stay in one place.
- [ ] **Step 4: Run `go test ./cli ./commands`, expect PASS.**
- [ ] **Step 5: Commit** (`feat(cli): commands that pick their operation by owner flag`).
- [ ] **Step 6: Docs, `VERSION` 0.22.1, changelog; open PR A.** Update the `operation/` and `cli/` rows in `CLAUDE.md`.

### Task 5: Name lookups in `universe`

**Files:**
- Modify: `universe/names.go`, `universe/names_test.go`, `mcp/enrich.go`

**Interfaces:**
- Produces: `universe.NewNamer(cache, userAgent)` with `RaceNames`, `BloodlineNames`, `FactionNames`, `SystemNames`, `StationNames` and `MoonNames`, each `(ctx, ids []int64) map[int64]string`, following `TypeNames`' contract: deduplicate, drop a miss or an error, never call ESI, nil for a nil cache. `TypeNamer` stays as it is.

- [ ] **Step 1: Write failing tests:** the four existing `TypeNames` tests as one table over the new methods.
- [ ] **Step 2: Run, expect FAIL.**
- [ ] **Step 3: Implement** by moving the six bodies from `mcp/enrich.go`, sharing one generic loop. `mcp/enrich.go`'s variables keep their signatures and delegate, as `resolveTypeNames` already does, so unmigrated tools and their tests don't change.
- [ ] **Step 4: Run `go test ./universe ./mcp`, expect PASS.**
- [ ] **Step 5: Commit** (`refactor: universe owns race, bloodline, faction, system, station and moon names`).

### Task 6: Character lookups

**Files:**
- Create: `character/info.go`, `character/info_test.go`
- Modify: `mcp/character.go`, `mcp/character_internal_test.go`, `mcp/nav_tools.go`, `mcp/planner.go`, `commands/operations.go`, `commands/mcp_tools_character.go`, `commands/mcp_tools_shared_esi.go` (registers `get_character_affiliations`), `cli/paths.go`

**Operations (11):** `get_character`, `get_character_roles`, `list_character_titles`, `list_character_medals`, `list_character_standings`, `get_character_portrait`, `list_character_notifications`, `list_character_notification_contacts`, `get_character_affiliations`, `list_character_corporation_history`, `list_character_agents_research`. All `Read`.

**Staying in `mcp/character.go`:** `list_character_blueprints`, `get_character_fatigue` and `get_character_cspa_cost` (packages `build`, `location` and `mail`).

**Interfaces:**
- Produces: `character.NewInfo(openCharacter, openPublic, store, types, names) *Info` with `Operations()`, and `character.Affiliations(ctx, client, ids)`, a generic function over its unexported interface like `Known`, because `mcp/nav_tools.go` calls today's `getCharacterAffiliations`.

- [ ] **Step 1: Port the tests** for these 11 from `mcp/character_internal_test.go` to external tests with fakes in the file. Keep every case, including the ones asserting that an unknown character opens no ESI client. List in the PR any case that couldn't be ported and why.
- [ ] **Step 2: Run, expect FAIL.**
- [ ] **Step 3: Implement** by moving the code. Input and output types keep their field names, tags and order.
- [ ] **Step 4: Switch over:** add the service to `Operations`, delete the moved code and registrations from `mcp/` and `commands/`, point `nav_tools.go` and `planner.go` at `character.Affiliations`, add the table entries and the `character` and `character affiliations` groups.
- [ ] **Step 5: Run `go test ./...` in parallel parts, expect PASS.**
- [ ] **Step 6: Commit** (`refactor: character lookups move out of mcp; neat character`).

### Task 7: Logging characters in and describing them

**Files:**
- Create: `character/login.go`, `character/login_test.go`, `commands/login.go`
- Modify: `sso/oauth.go` and its test, `mcp/overview.go`, `mcp/server_test.go`, `commands/operations.go`, `cli/paths.go`
- Delete: `mcp/add_character.go`, `mcp/list_characters.go`, `mcp/remove_character.go`, `mcp/update_character_details.go`, their tests, `commands/mcp_tools_admin.go`

**Operations (5):** `list_characters` and `list_scope_groups` (`Read`); `add_character`, `update_character_details` and `remove_character` (`Write`).

**Interfaces:**
- Produces: `character.NewAccounts(login, store, removeCreds) *Accounts` with `Operations()`; the login types (`LoginCharacter`, `AccountEdits`, `LoginOptions`, `ScopeGroupInfo`) in `character`; `character.AccountWarnings(ctx, cfg)`, which `mcp/overview.go` also uses; `sso.AddOptions.OnReady func(url string)`, called once the login page is being served.
- `configLoader` (declared in `mcp/list_characters.go`) has many other users in `mcp/`: move the declaration to a file that uses it, so `ifaceaudit` reports no `IFACE_AWAY`. `configUpdater` is already in `mcp/planner.go` and stays. `union` is used only by `add_character`, so it moves with it.

- [ ] **Step 1: Port the tests** of the four files, then add:
  - `TestAccountWarnings_Wording`: with no `Names` in the context, exactly today's text; with command names, `neat character update`.
  - `TestAdd_WarningsWording`: the three re-authorization warnings, both ways.
  - `TestAdd_ReportsLoginPage`: the progress sink receives the login page's address before the login finishes.
  - `TestRemove_CredentialFailureKeepsCharacter` and `TestRemove_SaveFailureSaysCredentialsAreGone`: today's behavior, asserted.
  - In `sso`: `TestAddCharacters_OnReadyRunsAfterListening` and `TestAddCharacters_CancelReleasesPort`: after the context is cancelled the callback address can be bound again.
- [ ] **Step 2: Run, expect FAIL.**
- [ ] **Step 3: Implement.** Move the code; put placeholders in the four descriptions and the two input descriptions that name tools or inputs (`list_scope_groups`, `list_characters`); build runtime warnings with `operation.NamesFrom(ctx)`. `list_characters` and `list_scope_groups` take `any` as input today, which must stay `any`: an empty struct would change their schema. Register through `Operations`.
- [ ] **Step 4: Report the login page** with `operation.Progress` from `OnReady`: the browser is opening, and the address to open by hand if it doesn't. On the CLI it goes to stderr. MCP clients get it as a new progress or log notification; the result is unchanged. This covers most of #17: check that issue and say in the PR what is left of it.
- [ ] **Step 5: Add the table entries.** `renameAccount` is an object, so it is reachable only through `--json`; say so in the flag help.
- [ ] **Step 6: Run `go test ./...` in parallel parts and `go test -race ./character ./sso ./cli`, expect PASS.**
- [ ] **Step 7: Try it by hand** with a development build: `neat character list`, `neat character scope-groups`, and `neat character add` interrupted with Ctrl-C. Don't complete a login or change saved characters without the owner's agreement: it is their real `~/.neat/`.
- [ ] **Step 8: Commit** (`refactor: character login and details move out of mcp`).
- [ ] **Step 9: Docs, `VERSION` 0.23.0, changelog; open PR B.** The changelog and the README's preview note say that commands changing saved characters shouldn't run at the same time as each other or as another neat: the config lock doesn't cover several processes until plan 4.

### Task 8: The `corporation` package

**Files:**
- Create: `corporation/corporation.go`, `corporation/corporation_test.go`
- Modify: `mcp/corporation.go`, `mcp/corporation_internal_test.go`, `commands/operations.go`, `commands/mcp_tools_corporation.go`, `cli/paths.go`

**Operations (17):** `get_corporation`, `list_corporation_members`, `list_corporation_titles`, `list_corporation_member_titles`, `list_corporation_roles`, `list_corporation_roles_history`, `list_corporation_standings`, `get_corporation_divisions`, `list_corporation_shareholders`, `list_corporation_medals`, `list_corporation_medals_issued`, `get_corporation_icons`, `list_corporation_facilities`, `list_corporation_member_tracking`, `list_corporation_alliance_history`, `list_npc_corporations`, `get_corporation_members_limit`. All `Read`.

**Staying in `mcp/corporation.go`:** `list_corporation_blueprints` (`build`), `list_corporation_container_logs` (`asset`), `list_corporation_starbases`, `get_corporation_starbase` and `list_corporation_structures` (`structure`).

**Interfaces:**
- Produces: `corporation.New(openCharacter, openPublic, store, types, names) *Service` with `Operations()`.
- Every private operation here checks the acting character, opens its client, calls ESI and maps the result. Write the check once as an unexported helper in this package; its error text must stay what each tool returns today.

- [ ] **Step 1: Port the tests** for these 17, as in Task 6.
- [ ] **Step 2: Run, expect FAIL.**
- [ ] **Step 3: Implement** by moving the code. The corporation standings tool shares the `Standing` type with the character one, which Task 6 moved: give `corporation` its own type with the same fields and tags, so the two packages don't depend on each other. The golden test proves the schema didn't change.
- [ ] **Step 4: Switch over**, with the `corporation` and `corporation npc` groups.
- [ ] **Step 5: Run `go test ./...` in parallel parts, expect PASS.**
- [ ] **Step 6: Commit** (`refactor: corporation tools move out of mcp; neat corporation`).
- [ ] **Step 7: Docs, `VERSION` 0.24.0, changelog; open PR C.**

### Task 9: The `contract` package

**Files:**
- Create: `contract/contract.go`, `contract/contract_test.go`
- Modify: `mcp/hubs.go`, `mcp/planner.go`, `commands/operations.go`, `commands/mcp_tools_market_contracts.go`, `cli/paths.go`
- Delete: `mcp/contracts.go`, `mcp/contracts_internal_test.go`

**Operations (9), all `Read`:**

| Command | Owner field | Operation |
|---|---|---|
| `contract list` | `characterId` / `corporationId` | `list_character_contracts` / `list_corporation_contracts` |
| `contract items` | `characterId` / `corporationId` | `list_character_contract_items` / `list_corporation_contract_items` |
| `contract bids` | `characterId` / `corporationId` | `list_character_contract_bids` / `list_corporation_contract_bids` |
| `contract public list` | | `list_public_contracts` |
| `contract public items` | | `list_public_contract_items` |
| `contract public bids` | | `list_public_contract_bids` |

**Interfaces:**
- Produces: `contract.New(openCharacter, openPublic, store, types) *Service` with `Operations()`, plus `contract.ListPublic` and `contract.PublicItems` as generic functions over their unexported interfaces, because trade hub validation (`mcp/hubs.go`) calls today's `listPublicContracts` and `listPublicContractItems`.

- [ ] **Step 1: Port the tests**, then add in `commands/cli_test.go`:
  - `TestCLI_ContractItemsWithoutOwnerIsUsageError`: exit 2, naming `--character` and `--corporation`, with no ESI request.
  - `TestCLI_ContractOwnerSelection`: each of the three shared commands runs the right operation for `--character` and for `--corporation` with `--character`.
- [ ] **Step 2: Run, expect FAIL.**
- [ ] **Step 3: Implement** by moving the code. The six item and bid inputs name the tool a contract ID comes from (`list_character_contracts`, ...): turn those into placeholders.
- [ ] **Step 4: Switch over**, with the `contract` and `contract public` groups.
- [ ] **Step 5: Run `go test ./...` in parallel parts, expect PASS.**
- [ ] **Step 6: Commit** (`refactor: contract tools move out of mcp; neat contract`).

### Task 10: Parity check, docs and the next plan's input

**Files:**
- Modify: `commands/cli_test.go`, `CLAUDE.md`, `docs/README.md`, `README.md`, `VERSION`, `claude_resources/neat/CHANGELOG.md`, `docs/superpowers/plans/2026-11-25-tool-package-assignment.md`

- [ ] **Step 1: Extend the adapter parity test:** one operation from each new package, run through `mcp.Register` and the CLI over the same fakes, returns the same JSON; one `contract` command does so through owner selection.
- [ ] **Step 2: Test the whole catalog's wording:** no rendered MCP description or schema contains `{{` or `neat character`, and no rendered CLI help contains `{{` or the name of an operation in the table.
- [ ] **Step 3: Update docs:** package rows for `character`, `corporation`, `contract`, `universe`, `mcp`, `cli` and `commands` in `CLAUDE.md`; the list in `docs/README.md`; the README's preview note with the three new groups. Leave the server instructions and plugin skills alone.
- [ ] **Step 4: Update the assignment table:** mark the 44 migrated tools, and add anything these moves taught that changes a later row.
- [ ] **Step 5: Run everything:** `go vet ./...`, `gofmt -l .`, `go mod tidy`, `go fix ./...` and `go generate ./...` with no diff, and the full test suite.
- [ ] **Step 6: `VERSION` 0.25.0, changelog, commit, open PR D,** and tick plan 2 in #60.
- [ ] **Step 7: Stop and ask the owner** the open questions plan 3's areas need, before writing plan 3.

---

## Self-review notes

- **Coverage:** plan 1 gave plan 2 owner-flag groups (Task 4), placeholders (Tasks 1, 2) and the three areas (Tasks 6–9). The owner's four decisions of 2026-12-30 are Tasks 3, 4 and 9, and the five accepted names are in Tasks 6 and 8. Tool counts: 11 + 5 + 17 + 9 = 42.
- **Not here:** the cross-process config lock, token refresh and SDE check window (plan 4), so preview commands keep rechecking the SDE and can lose a concurrent config change; `docs/reference/cli.md` and the instructions and skills (plan 5); read-only annotations.
- **Biggest risk:** the wording work touches text MCP clients read. The golden test covers `tools/list`; runtime text is covered only by the ported and added tests, so review those first in PRs A and B.
