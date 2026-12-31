# CLI plan 3c: fleet, mail, calendar, game, server, faction-warfare, skinr, war, freelance-job, military-campaign and itemstats — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Move 74 more tools out of `mcp/` so they run from both interfaces: `itemstats` (5), `server` (5), `war` (3), `factionwarfare` (8), `militarycampaign` (6), `freelancejob` (6), `skinr` (8), `calendar` (4), `mail` (10), `game` (5) and `fleet` (14). After it, 236 of 277 tools run from the CLI and 41 remain (the planners, industry and mining, `route`, `list_jump_clones` and `list_location_assets`: plan 3d).

**Architecture:** Unchanged from plans 1 to 3b: logic in domain packages, `operation` as the contract, `mcp/` and `cli/` as thin adapters, `commands/` as the composition root. `sovereignty/sovereignty.go` (public reads), `contact/` and `loyalty/` (owner variants) and `asset/` are the worked examples; plan 3's "The recipe" (`2026-12-31-cli-first-areas.md`) says what a move is and applies unchanged.

**Tech Stack:** Go 1.26, `urfave/cli/v3`, `modelcontextprotocol/go-sdk` v1.8.0, `google/jsonschema-go`. No new dependencies.

**Spec:** `docs/superpowers/specs/2026-11-25-cli-interface-design.md`. **Paths and owner decisions:** `docs/superpowers/plans/2026-11-25-tool-package-assignment.md` (all 15 questions decided; the rows are the paths). **Tracking issue:** #60. **Survey of the code this plan rests on:** the author's read of `mcp/{calendar,cosmetics,paragon_hub,dogma,faction_warfare,fleets,freelance_jobs,mail,meta,status,military_campaigns,user_interface,wars}.go`, `mcp/character.go` (the CSPA tool) and `commands/mcp_tools_{fleets_mail,fw_projects,misc_small,wallet_campaigns,character}.go` at `ba62858`. Line numbers drift, so grep before relying on one.

## This plan's place in the whole

Plan 3c is the third of four batches. Left after it: 3d (the planners `route`, `haul`, `ship`, `logistics`, `build`, `mining`, plus `list_jump_clones` and `list_location_assets`; `mcp.Routing` moves to a domain package), plan 4 (several neat processes at once: config lock on Windows, token refresh, SDE check window) and plan 5 (docs, skills and plugin switch to the CLI). Until plan 5 the CLI is a preview: server instructions and skills don't change.

Every area here is self-contained: a grep for each type and helper finds no caller outside its own file, apart from the shared test helpers (see "Shared test helpers" below) and `enrich.go`'s two SKINR name resolvers (which only `cosmetics.go` calls) and `get_character_cspa_cost`, which lives in `mcp/character.go` and moves with `mail`. No planner changes, so the risk is volume and the 10 + 5 + 5 + 1 write tools, not coupling.

## Global Constraints

Everything in plans 1 to 3b's "Global Constraints" still binds. The ones most at risk here:

- `TestMCPToolListMatchesGolden` stays green, without `-update`, through every task. Placeholders render to exactly today's text for MCP clients; runtime text (errors, warnings) stays word for word the same.
- No behavior changes in a move, and **no new validation** (plan 3's ruling): same checks, same order, same error text, same enrichment. The only additions are `operation.BadInput(err)` markings (text byte-identical) and `operation.Worded` rewording. A bug found on the way gets its own issue.
- Domain packages never import `mcp`, `cli`, `commands`, the MCP SDK, urfave/cli or `net/http`; `cli` imports only `operation` from this module. `archaudit` and `ifaceaudit` run in `go test ./...`.
- A domain package declares the small interfaces it needs and takes ESI openers, the SDE and the character registry through them. It names no `esi.Client`, `sde.Store` or `config.Store`. Domain packages don't import each other except `character` and `universe`'s `Namer`/`TypeNamer`, as the earlier areas do (so `war` does not import `killmail`: it keeps a local reference type with the same JSON).
- Operation input and output types carry no ESI model (`commands/operations_test.go`).
- A nil `*sde.Store` must keep working (`TestNewMCPServer_BuildsWithNilSDE`).
- **Write operations keep `Kind: Write`** and their descriptions keep saying they change state on EVE's server: the ten `fleet` writes, `mail send|update|delete|label create|label delete`, `calendar respond` and the five `game` tools. **No test reaches real ESI**: every write is tested on a fake that records its calls.
- Tests are standard library only, in external packages, pin full output JSON, and never touch the real keychain, `~/.neat` or the network. These areas read no config, so a test needs no `HOME`; if one ever does, it sets both `HOME` and `USERPROFILE` (Windows reads the latter; plan 3b's CI failure).
- Run the slow packages in parallel: `go test ./mcp ./commands ./cli ./operation` and the rest of the module as separate commands. Run `GOTOOLCHAIN=go1.26.1 go fix ./...` before every push (the local toolchain misses diffs CI catches).

## Rulings this plan makes

Each is a plan decision the executor does not reopen; 1 to 3 were confirmed by the owner in review (2026-12-31), and 7 is the owner's review comment settled here.

1. **Two copies of the dynamic-item types, for now.** `universe` already carries local `DynamicItemAttribute` and `DynamicItemEffect` (plan 3b, ruling 5). `itemstats` declares its own for `get_dogma_dynamic_item` rather than have `universe` import it. They are 3 and 4 fields of plain data, not logic; the cost is two small types written twice, and the alternative couples two domain packages for them. `mcp/dogma.go` and its types are deleted.
2. **One package per ESI-shaped area, not per tag.** `skinr` takes both `mcp/cosmetics.go` (licenses and `get_skinr`) and `mcp/paragon_hub.go` (listings), as the assignment table says; `server` takes `get_status` and the four ESI metadata tools. Each keeps its tools' output types unchanged.
3. **The two SKINR name resolvers move into `skinr`.** `resolveSkinrComponentNames` and `resolveSkinrSlotNames` (`mcp/enrich.go`) are SDE-only and only `cosmetics.go` calls them, so `skinr` declares a small interface for the two SDE lookups and the resolvers are deleted from `enrich.go` with their tests moved. The additive-enrichment rule stays: a miss is dropped, never an error.
4. **Role and response validation is `BadInput`.** `invite_fleet_member` and `move_fleet_member` ("invalid role ...") and `respond_calendar_event` ("invalid response ...") are caller mistakes the operation, not the schema, detects (assignment table, "bad input only the operation can detect"). Each is marked with `operation.BadInput`, text unchanged, so the CLI exits 2; the validation runs before any ESI call, as today, and a test proves the fake saw none. `open_new_mail_window` rejects its own input too ("toCorpOrAllianceId and toMailingListId are mutually exclusive, set at most one") and gets the same marking, plus ruling 7.
5. **Owner flags as the table says.** `fleet get` (`--character` alone, or `--fleet` with the acting `--character`), `faction-warfare stats`, `military-campaign objectives` (`--campaign` or `--character`), `freelance-job list` and `skinr listings` (three owners) use plan 2's variant rule: the owner flag present selects, `--character` alone selects the character variant, none is a usage error (exit 2). `freelance-job find` takes `--corporation` as a filter, not an owner, which is why it is its own command.
6. **Omitted stays omitted.** An optional input that is a pointer or a boolean (`approvedCost`, `wingId`, `squadId`, `read`, `isFreeMove`) must reach the operation as absent, not as `0` or `false`, from both interfaces. The CLI already builds the JSON object only from flags the user set; each task pins the cases that matter with a test, because a zero sent to ESI changes meaning (a `0` wing ID, a `false` mail read flag). `game waypoint`'s two booleans are not in this list: `addToBeginning` and `clearOtherWaypoints` have no `omitempty`, so the schema requires both (`commands/testdata/tools.golden.json`) and leaving one out is bad input before the operation runs, from both interfaces.
7. **The mutual-exclusion error is `Worded`.** The `open_new_mail_window` error names JSON fields, so it is `BadInput` and `Worded`: MCP text unchanged, and the CLI says "--to-corp-or-alliance and --to-mailing-list are mutually exclusive, set at most one". Cost if wrong: one message.

## Review Focus

Failure modes no task's happy path covers; each has a test in the named task.

- A write runs, or opens a client, when its input is bad: an invalid fleet role, an invalid calendar response, a missing required field. The fake's call count is 0 and the CLI exits 2 (Tasks 4, 6, 7).
- An optional field is sent as zero instead of absent: `mail send` without `--approved-cost`, `fleet member add` for a `fleet_commander` without `--wing`, `mail update` without `--read`, `fleet update` with only one of `--motd` and `--is-free-move` (Tasks 4, 6). `game waypoint` is the opposite case: a missing boolean is exit 2 and no ESI call, and `--add-to-beginning=false` sends `false` (Task 5).
- `fleet get --character X` returns the character's fleet but `fleet get --fleet F --character X` returns the fleet's settings, and `--fleet` without `--character` is a usage error, not a crash (Task 6).
- The three-owner `skinr listings` and the cursor-paged `freelance-job`, `military-campaign` and `skinr` commands drop `--after`, `--before` or `--limit`, or print a next-cursor field that is `null` instead of absent (Tasks 2, 3).
- A public command (`itemstats`, `server`, `war`, `faction-warfare faction-stats|leaderboard|systems|wars`, `military-campaign list|get|objectives --campaign|objective`, `freelance-job find|get`, `skinr get|public-listings`) needs a logged-in character or opens the keychain (every task; `TestCLI_PublicCommandsNeedNoCharacter`). Those marked "public data" in their descriptions are the list; check each description rather than trusting this one.
- `faction-warfare stats` returns the wrong variant's shape, and every faction's `faction-stats` loses entries (Task 2).
- `fleet member list` or `get_skinr` loses an enrichment name, or fails the whole call over one unresolved ID (the additive rule) (Tasks 3, 6).
- A mail's body or a recipient list is truncated or reordered by the move (`mail get`, `mail send` with several recipients through `--json`) (Task 4).
- Help for a moved command still shows `{{...}}` or an MCP tool name (every task; `TestCLIHelpHasNoPlaceholdersOrToolNames`). Thirteen of the tools that name another tool are `fleet` (assignment table), and `mail`'s, `calendar`'s and `skinr`'s each name one or two.

## Shared test helpers

Two `mcp/` test files define helpers that other areas' tests still use, so deleting a file in its own task would stop the `mcp` test package compiling: `storeWithCharacter` (`military_campaigns_internal_test.go`; used by `cosmetics`, `paragon_hub` and `freelance_jobs` tests) and `newTestStoreWithCharacter` (`mail_internal_test.go`; used by `user_interface` and `fleets` tests). Task 2 and Task 4 each start by moving their helper to `mcp/helpers_internal_test.go` (the first one creates it), green before anything else changes; the helper is deleted with its last user (`storeWithCharacter` in Task 3; `newTestStoreWithCharacter` in Task 7), and the executor greps each deleted test file for other helpers the survivors use.

## File Structure

- `itemstats/itemstats.go`, `server/server.go`, `war/war.go`, `factionwarfare/factionwarfare.go`, `militarycampaign/militarycampaign.go`, `freelancejob/freelancejob.go`: public (or nearly public) reads, one `Service` each, with tests.
- `skinr/skinr.go` (licenses, `get_skinr`, the name resolvers) and `skinr/listings.go` (the four listing tools and their cursor helpers; one `Service`); `calendar/calendar.go`; `mail/mail.go`; `game/game.go`; `fleet/fleet.go` (members, settings) and `fleet/structure.go` (wings and squads; one `Service`).
- `mcp/`: loses `calendar.go`, `cosmetics.go`, `paragon_hub.go`, `dogma.go`, `faction_warfare.go`, `fleets.go`, `freelance_jobs.go`, `mail.go`, `meta.go`, `military_campaigns.go`, `status.go`, `user_interface.go`, `wars.go` and their tests; `character.go` keeps blueprints only; `enrich.go` loses the two SKINR resolvers.
- `cli/paths.go`, `commands/operations.go`, `commands/mcp_tools_{fleets_mail,fw_projects,misc_small,wallet_campaigns,character}.go` (a file with no `Add` lines left is deleted; `mcp_tools_misc_small.go` keeps `GetRoute`), `commands/cli_test.go`, `commands/operations_test.go`: as in the recipe.

## Pull requests

Three stacked PRs, each with its own `VERSION` bump, `go generate ./...`, `CHANGELOG.md` entry and its own docs (`CLAUDE.md`'s package rows, `docs/README.md`, the assignment table's rows), as plans 3 and 3b did.

| PR | Tasks | Tools | Version | Players see |
|---|---|---|---|---|
| A | 1–2 | 33 | 0.32.0 | `neat dogma`, `server`, `war`, `faction-warfare`, `military-campaign`, `freelance-job` (preview) |
| B | 3–5 | 27 | 0.33.0 | `neat skinr`, `calendar`, `mail`, `game` (preview) |
| C | 6–7 | 14 | 0.34.0 | `neat fleet` (preview) |

No parallel implementers: shared registration and test files conflict.

---

### Task 1: `itemstats`, `server` and `war` (13 tools)

**Files:**
- Create: `itemstats/itemstats.go`, `itemstats/itemstats_test.go`, `server/server.go`, `server/server_test.go`, `war/war.go`, `war/war_test.go`
- Modify: `mcp/dogma.go`, `mcp/meta.go`, `mcp/status.go`, `mcp/wars.go` (all removed) and their `_internal_test.go` files, `commands/operations.go`, `commands/mcp_tools_misc_small.go`, `commands/mcp_tools_wallet_campaigns.go`, `cli/paths.go`, `commands/cli_test.go`, `commands/operations_test.go`

**Interfaces:**
- Consumes: `operation.New`, `operation.BadInput` (where a tool rejects its own input), `universe.Namer`/`TypeNamer` for the additive names the three tools carry today.
- Produces: `itemstats.New(openPublic, ...)` with `list_dogma_attributes`, `get_dogma_attribute`, `list_dogma_effects`, `get_dogma_effect`, `get_dogma_dynamic_item`; `server.New(openPublic)` with `get_status`, `get_esi_status`, `get_esi_changelog`, `get_esi_name`, `list_esi_compatibility_dates`; `war.New(openPublic, ...)` with `list_wars`, `get_war`, `list_war_killmails`. Types keep their JSON: `ListDogmaAttributesOutput`'s entries, `GetDogmaAttributeOutput`, `DynamicItemAttribute`, `DynamicItemEffect`, `EffectModifier`, `GetDogmaEffectOutput`, `ChangelogEntry`, `NameEntry`, `RouteStatus`, `GetStatusOutput`, `War`, `WarParty`, `WarAlly`, and a local killmail reference (ruling above).

Paths: `dogma attribute list|get --attribute`, `dogma effect list|get --effect`, `dogma dynamic-item get --type --item`, `server status`, `server esi status|changelog|name|compatibility-dates`, `war list --max-war`, `war get --war`, `war killmails --war --page`. `Groups` entries for `dogma`, `dogma attribute|effect|dynamic-item`, `server`, `server esi`, `war`.

- [ ] **Step 1: Write the tests** per operation in each package from the existing `_internal_test.go` cases (field mapping pinned as full JSON, unknown-ID and ESI-error propagation, and each name enrichment with the miss case). `get_dogma_dynamic_item`'s effect and attribute lists, `list_wars`' optional `maxWarId` (absent stays absent) and `list_war_killmails`' page and `totalPages` keep their cases.
- [ ] **Step 2: Implement** the three packages (ruling 1 for the dynamic-item types). The six read-only meta tools run on the public client, so no operation takes a character. Replace tool names in descriptions and schemas with `{{op ...}}` / `{{in ...}}` placeholders where the help test finds them.
- [ ] **Step 3: Move and register.** Delete the four `mcp/` files and their `Add...` lines, add the paths, parity cases in `TestCLIAndMCPReturnTheSameJSON_EveryArea` (one per operation) and the 13 names to `TestCLI_PublicCommandsNeedNoCharacter`.
- [ ] **Step 4: Verify and commit.** `go generate ./...` leaves `docs/reference/tools.md` unchanged, `go vet`, `gofmt`, `GOTOOLCHAIN=go1.26.1 go fix ./...` leave nothing, `go test ./...` passes and the golden file is untouched. Commit.

### Task 2: `factionwarfare`, `militarycampaign` and `freelancejob` (20 tools)

**Files:**
- Create: `factionwarfare/factionwarfare.go`, `militarycampaign/militarycampaign.go`, `freelancejob/freelancejob.go` and their `_test.go` files
- Modify: `mcp/faction_warfare.go`, `mcp/military_campaigns.go`, `mcp/freelance_jobs.go` (all removed) and tests, `commands/operations.go`, `commands/mcp_tools_fw_projects.go`, `commands/mcp_tools_wallet_campaigns.go`, `cli/paths.go`, `commands/cli_test.go`, `commands/operations_test.go`

**Interfaces:**
- Consumes: `character.Open`, the earlier tasks' conventions, `universe.Namer` (faction and system names for the fw systems tool; the `fwSystemsSDE` interface becomes the package's own).
- Produces: `factionwarfare.New(...)` with `get_character_fw_stats`, `get_corporation_fw_stats`, `list_fw_stats`, `get_fw_leaderboards`, `get_fw_character_leaderboards`, `get_fw_corporation_leaderboards`, `list_fw_systems`, `list_fw_wars`; `militarycampaign.New(...)` with `list_military_campaigns`, `get_military_campaign`, `list_military_campaign_objectives`, `list_character_military_campaign_objectives`, `get_military_campaign_objective`, `get_character_military_campaign_objective_participation`; `freelancejob.New(...)` with `list_freelance_jobs`, `list_character_freelance_jobs`, `list_corporation_freelance_jobs`, `get_freelance_job`, `get_character_freelance_job_participation`, `list_corporation_freelance_job_participants`. Types keep their JSON (`KillsOrPointsStats`, the leaderboard types, `MilitaryCampaign`, `CampaignObjective`, `CharacterCampaignObjective`, `FreelanceJobSummary`, `JobProgress`, `JobReward`).

Paths: `faction-warfare stats` (`--character` | `--corporation`), `faction-warfare faction-stats`, `faction-warfare leaderboard factions|characters|corporations`, `faction-warfare systems`, `faction-warfare wars`; `military-campaign list|get --campaign|objectives (--campaign | --character)|objective --campaign --objective|participation --character --objective`; `freelance-job find|list (--character | --corporation)|get --job|participation --character --job|participants --corporation --job`. Cursor flags `--after --before --limit` as the schemas say.

- [ ] **Step 0: Keep the `mcp` tests compiling.** Move `storeWithCharacter` to `mcp/helpers_internal_test.go` (see "Shared test helpers"); `go test ./mcp` is green before anything else changes.
- [ ] **Step 1: Variant tests first** (ruling 5), in `commands/cli_test.go`: each merged command selects the right operation for each owner flag, two owners is exit 2, none is exit 2 and lists the flags in its help; `faction-warfare stats` for a corporation passes the acting `--character`; `freelance-job find --corporation` does not become an owner.
- [ ] **Step 2: Write the domain tests** from the existing cases: each operation's field mapping, the `character`-not-found path, ESI errors, the cursor tools forwarding `after`, `before` and `limit` and omitting an absent next cursor, `list_fw_stats` returning every faction, and names resolved with misses dropped.
- [ ] **Step 3: Implement** the three packages. The public tools (descriptions say "public data") take no character; `list_character_*`, `get_character_*` and the corporation variants open the acting character.
- [ ] **Step 4: Move and register,** parity cases per operation and variant, the public ones in `TestCLI_PublicCommandsNeedNoCharacter`.
- [ ] **Step 5: Verify and commit** as Task 1 step 4. PR A is complete: 33 tools; open it.

### Task 3: `skinr` (8 tools)

**Files:**
- Create: `skinr/skinr.go`, `skinr/listings.go`, `skinr/skinr_test.go`, `skinr/listings_test.go`
- Modify: `mcp/cosmetics.go`, `mcp/paragon_hub.go` (removed) and tests, `mcp/enrich.go` and `mcp/enrich_internal_test.go` (the two SKINR resolvers and their tests move; ruling 3), `commands/operations.go`, `commands/mcp_tools_wallet_campaigns.go`, `cli/paths.go`, `commands/cli_test.go`, `commands/operations_test.go`

**Interfaces:**
- Consumes: `character.Open`, `universe.TypeNamer`, the two SDE lookups for component and slot names through an interface `skinr` declares.
- Produces: `skinr.New(...)` with the eight operations: `list_character_skinr_licenses`, `list_character_skinr_component_licenses`, `get_skinr`, `list_paragon_hub_skinr_listings`, `list_character_paragon_hub_skinr_listings`, `list_paragon_hub_skinr_listings_for_character`, `list_paragon_hub_skinr_listings_for_corporation` and `list_paragon_hub_skinr_listings_for_alliance`. Types keep their JSON: `SkinrLicense`, `SkinrComponentLicense`, `SkinrLayoutSlot`, `SkinrPatternConfiguration`, `Vector3`, `Vector4`, `SkinrListing`, `SkinrListingsPage`.

Paths: `skinr licenses`, `skinr component-licenses`, `skinr get --skinr`, `skinr public-listings`, `skinr posted-listings`, `skinr listings` (`--character` | `--corporation` | `--alliance`; the last two take the acting `--character`). `Groups` entry for `skinr`.

- [ ] **Step 1: Tests first** (existing cases): component and slot name enrichment on `get_skinr` and `component-licenses` including a miss, the `ShipTypeName`, pattern projection conversion, listing price handling (`setSkinrListingPrice`: ISK versus PLEX), `nextCursor` omitted when absent, and the three-owner variant test (ruling 5).
- [ ] **Step 2: Implement** and move the resolvers; delete them from `enrich.go` once nothing calls them (`grep` first).
- [ ] **Step 3: Move and register,** parity (a case per operation and owner), `skinr get` and `public-listings` in the public-command test.
- [ ] **Step 4: Verify and commit** as Task 1 step 4.

### Task 4: `calendar` and `mail` (14 tools)

**Files:**
- Create: `calendar/calendar.go`, `mail/mail.go` and their tests
- Modify: `mcp/calendar.go`, `mcp/mail.go` (removed) and tests, `mcp/character.go` (keeps blueprints; `get_character_cspa_cost` moves to `mail`) and `mcp/character_internal_test.go`, `commands/operations.go`, `commands/mcp_tools_misc_small.go`, `commands/mcp_tools_fleets_mail.go`, `commands/mcp_tools_character.go`, `cli/paths.go`, `commands/cli_test.go`, `commands/operations_test.go`

**Interfaces:**
- Consumes: `character.Open`, `operation.BadInput`.
- Produces: `calendar.New(...)` with `list_calendar_events`, `get_calendar_event`, `list_calendar_event_attendees`, `respond_calendar_event`; `mail.New(...)` with `list_character_mail`, `get_character_mail`, `send_character_mail`, `update_character_mail`, `delete_character_mail`, `get_character_mail_labels`, `create_character_mail_label`, `delete_character_mail_label`, `list_character_mail_lists`, `get_character_cspa_cost`. Types keep their JSON (`MailHeader`, `MailRecipient`, `MailRecipientInput`, `MailLabel`, `MailList`, `CalendarEventSummary`, `CalendarAttendee`). `send_character_mail`, `update_character_mail`, `delete_character_mail`, `create_character_mail_label`, `delete_character_mail_label` and `respond_calendar_event` are `Write`.

Paths: `calendar list|get --event|attendees --event|respond --event --response`; `mail list|get --mail|send|update --mail|delete --mail|label list|label create|label delete|mailing-lists|cspa-cost`. `mail send` takes recipients through `--json`, as the table says. `Groups` for `calendar`, `mail`, `mail label`.

- [ ] **Step 0: Keep the `mcp` tests compiling.** Move `newTestStoreWithCharacter` to `mcp/helpers_internal_test.go` (see "Shared test helpers"); `go test ./mcp` is green before anything else changes.
- [ ] **Step 1: Tests first** for the writes on recording fakes: `send` passes subject, body, every recipient in order and `approvedCost` only when given (nil versus `0`: ruling 6), `update` forwards `read` and `labels` independently (absent `read` is absent), `delete` and the label tools pass the right IDs; `respond` with an invalid response is `BadInput` and the fake saw no call; an unknown character is `ErrCharacterNotFound` on every operation. `list_character_mail` keeps `labels` and `lastMailId` paging and `minMailID`.
- [ ] **Step 2: Implement.** `calendar` and `mail` descriptions that name `get_character_cspa_cost` or another tool become placeholders. The CSPA tool moves from `mcp/character.go` and `mcp/character_internal_test.go`.
- [ ] **Step 3: Move and register,** parity (the same recording fake behind both interfaces, byte-identical output and identical recorded calls for each write), the `BadInput` exit-2 test for `calendar respond --response maybe`.
- [ ] **Step 4: Verify and commit** as Task 1 step 4.

### Task 5: `game` (5 tools)

**Files:**
- Create: `game/game.go`, `game/game_test.go`
- Modify: `mcp/user_interface.go` (removed) and test, `commands/operations.go`, `commands/mcp_tools_fleets_mail.go` (deleted if now empty), `cli/paths.go`, `commands/cli_test.go`, `commands/operations_test.go`

**Interfaces:**
- Consumes: `character.Open`.
- Produces: `game.New(...)` with `open_contract_window`, `open_information_window`, `open_market_details_window`, `open_new_mail_window`, `set_autopilot_waypoint`, all `Write`. Types keep their JSON.

Paths: `game open contract --character --contract`, `game open information --character --target`, `game open market-details --character --type`, `game open new-mail --character --subject --body --to-corp-or-alliance --to-mailing-list` (recipients through `--json`), `game waypoint --character --destination --add-to-beginning --clear-other-waypoints`. `Groups` for `game` and `game open`.

- [ ] **Step 1: Tests first** on a recording fake: each tool passes its IDs and flags to ESI; `waypoint` sends the two booleans as given: a missing `--add-to-beginning` or `--clear-other-waypoints` is exit 2 with no ESI call (the schema requires both), and `--add-to-beginning=false` reaches ESI as `false`; giving both `--to-corp-or-alliance` and `--to-mailing-list` to `new-mail` exits 2 with the CLI's wording, the MCP text is unchanged and no ESI call is made; `new-mail` passes recipients and the optional corporation/alliance and mailing-list IDs as absent when not given (ruling 6; each one alone is accepted); unknown character is `ErrCharacterNotFound`.
- [ ] **Step 2: Implement, move and register,** parity as Task 4 (identical recorded calls), and verify and commit as Task 1 step 4. PR B is complete: 27 tools; open it.

### Task 6: `fleet`, settings, members and tree (7 tools)

**Files:**
- Create: `fleet/fleet.go`, `fleet/fleet_test.go`
- Modify: `mcp/fleets.go` (shrinks), `mcp/fleets_internal_test.go`, `commands/operations.go`, `commands/mcp_tools_fleets_mail.go`, `cli/paths.go`, `commands/cli_test.go`, `commands/operations_test.go`

**Interfaces:**
- Consumes: `character.Open`, `universe.Namer`/`TypeNamer` for `list_fleet_members`' type, system and station names, `operation.BadInput`.
- Produces: operations `get_character_fleet`, `get_fleet`, `update_fleet`, `list_fleet_members`, `invite_fleet_member`, `kick_fleet_member`, `move_fleet_member`; the shared `validFleetRoles` check (error text unchanged, `BadInput`: ruling 4). Types keep their JSON: `GetCharacterFleetOutput`, `GetFleetOutput`, `FleetMember`.

Paths: `fleet get` (`--character` | `--fleet` with the acting `--character`), `fleet update --fleet --character --motd --is-free-move`, `fleet member list|add|remove|update`. `fleet member add` is `invite_fleet_member` (`--invite-character --role --wing --squad`), `remove` is `kick_fleet_member` (`--member`), `update` is `move_fleet_member`. `Groups` for `fleet` and `fleet member`.

- [ ] **Step 1: Tests first**, on a recording fake: `fleet get` variants (ruling 5; `--fleet` alone exits 2), `update` with only `--motd`, only `--is-free-move`, and both (absent stays absent), `invite` and `move` with each of the four roles (a missing `--wing` or `--squad` where the schema says one is required reaches ESI as absent and ESI's refusal comes back as the error, as today), an invalid role as `BadInput` with the fake's call count 0, `kick`, and `list` with its name enrichment including a miss. The 403 for a character that isn't the fleet's boss comes back as an ordinary error (exit 1).
- [ ] **Step 2: Implement.** `{{op ...}}` / `{{in ...}}` placeholders straight away for every description and schema that names another tool. These seven name only `get_character_fleet` and `list_fleet_members`, both moved in this task; `list_fleet_wings` is named only by Task 7's tools, which use placeholders too. No `allowedUntilMigrated` entry is needed (it is keyed by tool and allows one command, so it could not cover them).
- [ ] **Step 3: Move and register,** with parity cases per operation, and verify and commit as Task 1 step 4.

### Task 7: `fleet`, wings and squads (7 tools) and final counts

**Files:**
- Create: `fleet/structure.go`, `fleet/structure_test.go`
- Modify: `mcp/fleets.go` (removed) and test, `commands/operations.go`, `commands/mcp_tools_fleets_mail.go` (removed), `cli/paths.go`, `commands/cli_test.go`, `commands/operations_test.go`, `docs/superpowers/plans/2026-11-25-tool-package-assignment.md`, `CLAUDE.md`

**Interfaces:**
- Consumes: Task 6's `Service`.
- Produces: operations `list_fleet_wings`, `create_fleet_wing`, `rename_fleet_wing`, `delete_fleet_wing`, `create_fleet_squad`, `rename_fleet_squad`, `delete_fleet_squad`. Types keep their JSON; `list_fleet_wings` keeps its squads nested.

Paths: `fleet wing list|create|update --wing --name|delete --wing`, `fleet squad create --wing|update --squad --name|delete --squad`. `Groups` for `fleet wing` and `fleet squad`.

- [ ] **Step 1: Tests first**, on the recording fake: each write passes the fleet, wing or squad ID and name; a delete of a non-empty wing or squad returns ESI's error unchanged (exit 1); `wing list` nests squads.
- [ ] **Step 2: Implement, move and register,** parity cases: help for all 14 fleet commands has no placeholder and no MCP name.
- [ ] **Step 3: Counts and audit.** Update the assignment table's status line (236 migrated, 41 remain) and the rows, `CLAUDE.md`'s Migration paragraph and package rows. `grep` the repo for each deleted `Add...` name and type: none remain. Confirm no deleted test lost coverage (list the mapping in the commit message). The 13 `mcp/` files above no longer exist.
- [ ] **Step 4: Verify and commit** as Task 1 step 4. PR C is complete; open it.

---

## Self-review

- **Coverage:** 74 = itemstats 5 + server 5 + war 3 (Task 1: 13) + factionwarfare 8 + militarycampaign 6 + freelancejob 6 (Task 2: 20) + skinr 8 (Task 3) + calendar 4 + mail 10 (Task 4: 14) + game 5 (Task 5) + fleet 7 + 7 (Tasks 6 and 7: 14). 13 + 20 + 8 + 14 + 5 + 14 = 74; 162 + 74 = 236 migrated, 115 − 74 = 41 left.
- **Types:** the `fleet` `Service` is declared in Task 6 and extended in Task 7; nothing else crosses a task. `skinr`'s resolvers are declared in Task 3 and deleted from `enrich.go` in the same task.
- **Known risks:** The fleet writes cannot be exercised against a live fleet, so the recording fakes are the only proof; the call-for-call parity tests carry that weight. Ruling 6 depends on `cli` building the input from set flags only: Task 4's first test proves it before the others lean on it.
