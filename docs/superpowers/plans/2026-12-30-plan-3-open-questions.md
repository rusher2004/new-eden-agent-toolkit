# Plan 3: what the owner needs to decide

Status: decided, 2026-12-30: the owner accepted every recommendation (2, 4, 5, 6, 7, 8, 9, 10, 11, 13, 14, 15, A, B and C). Written at the end of plan 2, before plan 3. Plan 3 moves the remaining areas out of `mcp/`, a few per plan. Question numbers are those of [`2026-11-25-tool-package-assignment.md`](2026-11-25-tool-package-assignment.md); A to C are new, from what plan 2 taught. Each has a recommendation, so "yes to all" is a complete answer.

MCP tool names, schemas and behavior don't change under any answer. These decide only where code lives and what the command is called. The CLI is still a preview, so a command name can change until the docs switch to it (plan 5).

## What is left (before the decisions)

44 of 277 tools had moved when this table was written; 233 remained, 42 of them marked NEEDS DECISION (all now decided). Plan 3 has since moved 56 more (`accesslist`, `alliance`, `asset`, `clone`, `contact`, `fitting`, `incursion`, `insurance`, `killmail`, `location`, `planet`, `project`, `search`, `skill`, `sovereignty` and `wallet`): 100 of 277 have moved and 177 remain. The table below is the state before that. The decisions changed the area sizes: build 20, mining 4 (new), structure 13, mercenaryden 4, route 5, universe 28.

| Area (package) | Tools left | Needing a decision | Questions |
|---|---:|---:|---|
| `universe` | 29 | 0 | 4 |
| `build` (`neat industry`) | 24 | 3 | 5, 7, 9, 14, A |
| `trade` (`neat market`) | 17 | 1 | 5, 7 |
| `structure` | 15 | 7 | 2, 5, 7, 10, 14, 15, A |
| `fleet` | 14 | 0 | 13, A |
| `mail` | 10 | 2 | 14, 15, C |
| `contact` | 9 | 0 | none |
| `factionwarfare` | 8 | 4 | 2, 13, 14 |
| `skinr` | 8 | 1 | 2, 14 |
| `asset` | 7 | 1 | 14 |
| `wallet` | 6 | 0 | 13 |
| `haul` | 6 | 0 | B |
| `militarycampaign` | 6 | 2 | 6 |
| `freelancejob` | 6 | 1 | 14 |
| `itemstats` (`neat dogma`) | 5 | 5 | 8 |
| `game` | 5 | 5 | 14, C |
| `server` | 5 | 4 | 11 |
| `location` | 4 | 1 | 14 |
| `route` | 4 | 0 | 4, A |
| `calendar` | 4 | 1 | A, C |
| `alliance`, `planet`, `project` | 4 each | 0 | none |
| `logistics` | 3 | 1 | 14, 15, B |
| `clone` | 3 | 0 | 15 |
| `war` | 3 | 1 | 14, 15 |
| `skill`, `fitting`, `killmail` | 3 each | 0 | none |
| `mercenaryden` | 2 | 2 | 10 |
| `ship`, `sovereignty`, `accesslist` | 2 each | 0 | none |
| `incursion`, `insurance`, `search` | 1 each | 0 | none |
| **Total** | **233** | **42** | |

Areas with no question (`contact`, `alliance`, `planet`, `project`, `skill`, `fitting`, `killmail`, `sovereignty`, `accesslist`, `incursion`, `insurance`, `search`: 37 tools) can start without waiting. `ship` has none of its own but moves with `haul`, because their texts name each other.

## Questions that change what players type

**2. Commands that also work with no owner.** Three public lists are still proposed as what runs when no owner flag is given: every faction's stats on `faction-warfare stats`, public structure IDs on `structure list`, and public SKINR listings on `skinr listings`. For contracts you chose separate commands, so forgetting `--corporation` is an error, not an answer to a different question.
*Recommendation:* the same rule everywhere: `faction-warfare faction-stats`, `structure public` and `skinr public-listings`.
*Decided 2026-12-30:* `faction-warfare faction-stats`, `structure public` and `skinr public-listings`.

**4. `route plan`.** The approved tree has `route plan`, but no tool fills it. `get_route` (a gate route between two systems) is at `universe route`.
*Recommendation:* move `get_route` to `route plan`, in package `route`, beside `route plan-jump`. Someone planning a trip looks under `route`. The cost is a change to the approved tree, and `universe route` goes away.
*Decided 2026-12-30:* `get_route` is `route plan` in package `route`; `universe route` goes away.

**5. Looking at one item of a list.** `market groups`, `structure skyhooks`, `structure starbases`, `structure sovereignty-hubs`, `structure mercenary-dens` and `industry mining-observers` list things, and each has a matching "get one" tool with nowhere to go.
*Recommendation:* a singular command beside the plural one (`market group`, `structure skyhook`). It keeps the approved names. The alternative, `structure skyhook list|get`, reads better but renames four commands of the approved tree.
*Decided 2026-12-30:* a singular command beside the plural one; the den pair is covered by 10.

**6. `--campaign` choosing what runs.** `military-campaign objectives` would list a campaign's objectives with `--campaign`, or the ones a character took part in with `--character`. The spec's list of owner flags doesn't include `--campaign`.
*Recommendation:* allow it. The CLI can already do this, and giving neither, or both, is a usage error. Keep `list_war_killmails` out of `killmail list`, so `--war` isn't added too.
*Decided 2026-12-30:* `--campaign` is an owner flag; `list_war_killmails` stays out of `killmail list`.

**11. Tools about ESI itself.** Four tools report ESI's status, changelog, name and compatibility dates. The spec says no interface should expose where data comes from, and also that every tool must be a command.
*Recommendation:* `server esi status|changelog|name|compatibility-dates`, as the one stated exception: ESI is what these tools are about.
*Decided 2026-12-30:* `server esi status|changelog|name|compatibility-dates`, as the one stated exception.

**14. Names for tools the tree has no place for.** `character` and `corporation` are settled. *Recommendation:* accept the rest as proposed:

| Command | What it does |
|---|---|
| `location fatigue` | a character's jump fatigue |
| `asset container-logs` | who opened a corporation's containers |
| `industry mining-observers`, `mining-observer`, `moon-extractions` | a corporation's moon mining |
| `structure raidable-skyhooks`, `mercenary-dens`, `mercenary-den` | see also 10 |
| `logistics inventory` | everything owned at one station, laid out for a move |
| `mail cspa-cost` | the charge for contacting a character |
| `war killmails` | kills in one war |
| `freelance-job find` | browse public jobs; there `--corporation` is a filter, not an owner |
| `skinr posted-listings` | listings a character posted |
| `faction-warfare leaderboard factions`, `characters`, `corporations` | the three leaderboards |
| `game open contract`, `information`, `market-details`, `new-mail` | open a window in the running game |
| `game waypoint` | set the autopilot |

*Decided 2026-12-30:* every name in the table is accepted; the den commands are `mercenary-den list|get|operations|operation` (10).

**B. Which flags to rename (follows 12, decided).** You allowed per-command flag renames but didn't say which. `list_haul_ships` and `list_location_assets` call the acting character `corporationCharacterId`, so its flag would be `--corporation-character`, where every other corporation command uses `--character`.
*Recommendation:* rename it to `--character` on those two, and nothing else. `--character-ids` stays the flag for the characters to include, and the two names don't clash. `--pilot`, `--owner` and `--lighter` say what they mean, so leave them.
*Decided 2026-12-30:* `--character` replaces `--corporation-character` on `list_haul_ships` and `list_location_assets` only.

**C. Verbs outside the spec's fixed set.** The spec says a test rejects any verb not on its list, but the approved tree uses plain nouns, so no such test was written. `mail send`, `calendar respond`, `game open`, `industry profile describe` and `industry profile calibrate` are outside it.
*Recommendation:* accept them and drop the verb-test rule from the spec. `mail create` and `calendar update` would hide what the command does.
*Decided 2026-12-30:* accepted; the verb-test rule is dropped from the spec (rules section and status line edited).

## Questions about where code lives

These don't change a command, except where noted.

**7. Lists that also save.** `list_structures` records any clone bay it finds in `structures.yaml`, so it counts as a write. `validate_trade_hub`, `calibrate_facility_profile` and `plan_build` save too.
*Recommendation:* keep all four as writes, which `--help` already says. Splitting the saving out would change behavior, which this migration doesn't do.
*Decided 2026-12-30:* all four stay writes.

**8. A package for item attributes.** The five dogma lookups can't live in `dogma/`, which is the pure calculator.
*Recommendation:* package `itemstats`, commands under `neat dogma`. Folding them into `universe` would add to what is already the largest area, and a mutated item's stats aren't static data.
*Decided 2026-12-30:* package `itemstats`, commands under `neat dogma`.

**9. Mining.** The mining ledger, moon mining observers and moon extractions are four tools that sit under `neat industry` in the tree, so they were assigned to `build`.
*Recommendation:* a separate `mining` package, with the commands staying under `neat industry`. Mining isn't building, and `build` is large without it (20 tools). The command table already allows a package and its commands to have different names.
*Decided 2026-12-30:* a separate `mining` package, commands still under `neat industry`.

**10. Mercenary dens.** Two tools describe dens and two describe the tactical operations run from them. The table splits them between `structure` and a new `mercenaryden`.
*Recommendation:* all four in `mercenaryden`, as `mercenary-den list|get|operations|operation`. One idea in one place, and `structure` loses two commands. This replaces `structure mercenary-dens` and `structure mercenary-den` in 5 and 14.
*Decided 2026-12-30:* all four in `mercenaryden` as `mercenary-den list|get|operations|operation`.

**13. One command, different output.** `wallet balance` returns one balance for a character and every division for a corporation; `fleet get` returns a character's membership or the fleet's settings; `faction-warfare stats` returns a character's or a corporation's record.
*Recommendation:* accept it. The spec allows it, and a merged command's help already describes each version under its owner flag.
*Decided 2026-12-30:* accepted.

**15. Tools that could sit in two packages.** *Recommendation:* leave each where the table puts it: `list_jump_clones` in `clone`, `get_character_cspa_cost` in `mail`, `get_universe_structure` and `list_universe_structures` in `structure`, `list_war_killmails` in `war`, `list_raidable_skyhooks` in `structure` (beside the other skyhook tools), `list_location_assets` in `logistics`. The two in this question from `character` and `corporation` have moved and are settled.
*Decided 2026-12-30:* each stays where the table puts it; `list_jump_clones` and `list_location_assets` move with the planners (plan 3d).

## A question about errors

**A. Exit code for bad input that only the command itself can detect.** The CLI promises exit 2 for bad input and exit 1 for a failure. Today `character update` with nothing to change exits 1: the check is inside the operation, and marking the error the simple way would change the text MCP clients see. At least six more tools reject input this way (`calendar respond`, `fleet member add` and `update`, `industry estimate-research`, `route plan-jump`, and the public structure list).
*Recommendation:* fix it once at the start of plan 3: a small error wrapper in `operation` that marks an error as bad input and leaves its text alone. The CLI already turns such an error into exit 2, so nothing else changes. Use it in `character update` and in each area as it moves.
*Decided 2026-12-30:* the error wrapper in `operation` is built first, in Task 2 of plan 3.

## Suggested order

1. The error wrapper (A) and the small leftovers listed in the assignment table.
2. The 12 areas with no question, plus `wallet`, `asset`, `clone` and `location`, which the planners also read from.
3. `universe`, `structure` and `trade`.
4. `fleet`, `mail`, `calendar`, `game` and the smaller areas.
5. The planning tools last: `route`, `haul`, `ship`, `logistics` and `build`. They share one planner in `mcp/` and their texts name each other.

Plan 4 (several neat processes running safely together) has to land before the docs point agents at the CLI, whatever the order here.

## Carried from the plan 2 final review

- Ctrl-C on `neat character add` returns only `context canceled` (exit 1), though each login that completed is already saved. Name the saved characters in the error (`sso/oauth.go`, after `s.wait`).
- `TestCLIHelpHasNoPlaceholdersOrToolNames` only checks names in `table.Commands`, so a mention of a not-yet-migrated tool passes. At the start of plan 3, check against the full `listTools` output.
- Errors placed inside OUTPUT (e.g. the overview's `unread`) are not worded for the CLI, because `ErrorText` covers only returned errors. Once those planners move, such text must use `operation.ErrorText(err, operation.NamesFrom(ctx))`.
- The `open` acting-character helper is identical in `contract` and `corporation` and similar in `character`. Hoist it into `character` as a generic function before adding more areas (keep the small names interfaces per package).
