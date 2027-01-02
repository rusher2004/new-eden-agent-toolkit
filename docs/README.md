# Developing neat

This is the guide for working on neat itself. For installing and using it, see the [main README](../README.md). `CLAUDE.md` at the repo root holds the full package-by-package detail, hard rules and conventions; it's written for Claude Code but is the most complete reference for humans too.

## How it fits together

neat is one Go binary. `neat mcp` runs an MCP server over stdio that an AI app (Claude Code, the Claude desktop app, or another MCP client) starts and talks to. Each tool call goes one of three ways:

- **Character and corporation data** goes to Fenris Creations' (FC's) ESI API, authenticated as a logged-in character.
- **Static game data** (items, systems, blueprints, dogma) is read from a local SQLite copy of FC's Static Data Export, downloaded from fuzzwork.co.uk on first use, checked for a new version at most once every 6 hours and refreshed when it changes. ESI is only a fallback for IDs newer than the dump.
- **Industry, hauling and routing plans** are computed locally by a pure calculation package, from SDE data, ESI data and profiles the user has saved.

Logins use EVE's SSO with OAuth2 PKCE, so the binary carries a public client ID and no secret. While `add_character` runs, neat serves the OAuth2 callback and a small character page on `http://127.0.0.1:48211`. Refresh tokens are stored in the OS keychain; everything else lives under `~/.neat/`.

## Packages

The packages sit flat at the repo root, one per responsibility, with no `internal/`:

- `cmd/`: the `main.go` entrypoint.
- `commands/`: the CLI (`neat version`, `neat setup`, `neat mcp`, `neat analytics on|off|status`, and the operation command groups) and the composition root: it builds the real sources, the domain services and their operation list (`operations.go`), and hands that list to the MCP server and the CLI (`cli.go`). A CLI command is built for every operation in the list, so each needs an entry in `cli/paths.go`.
- `analytics/`: anonymous usage statistics via Aptabase. `neat mcp` sends one `app_started` event per launch (version, `runtime.GOOS`/`runtime.GOARCH`, and a random ID that rotates each calendar month), and a `tool_called` event per tool call (tool name and `ok`/`error` only), recorded by SDK middleware, batched about once a minute, and sent under a separate session ID with no monthly ID. See `PRIVACY.md`.
- `operation/`: the contract between domain packages and adapters: an operation's name, description, read or write kind, input and output types and schemas, and its run function. Text that refers to another operation or input uses placeholders (`{{op name}}`, `{{in name.field}}`), which each adapter renders in its own terms: tool names for the MCP server, commands and flags for the CLI. No logic.
- Domain packages, named for game concepts, each holding neat's behavior for one concept and exposing it as operations: `accesslist/` (a character's access lists), `alliance/` (alliances, their corporations and icons), `calendar/` (a character's calendar events, their attendees and answering an invite), `fleet/` (a character's fleet: its settings, members, wings and squads, and inviting, moving and kicking members), `game/` (setting an autopilot waypoint and opening windows on a character's live EVE client), `mail/` (a character's mail, labels, mailing lists and CSPA charge), `skinr/` (SKINR licenses, one SKINR's design and the Paragon Hub listings), `asset/` (a character's or corporation's assets, item positions and custom names, and container access logs), `character/` (the logged-in character check, lookups about a character, and logging characters in, describing and removing them), `contact/` (a character's, corporation's and alliance's contacts and labels, and changing a character's contacts), `corporation/` (a corporation's details, members, roles, titles, medals, standings, divisions, shareholders and facilities), `contract/` (a character's, a corporation's and public contracts, their items and bids), `factionwarfare/` (faction warfare stats for a character, a corporation and every faction, the leaderboards, system occupation and wars), `fitting/` (a character's saved ship fittings), `freelancejob/` (the public freelance job board, one job's details, and a character's or corporation's jobs and participants), `project/` (a corporation's projects, their contributors and contributions), `universe/` (type, race, bloodline, faction, system, station, moon, planet, constellation, region and group names from the SDE, and the lookups of item categories, groups, types, graphics, ancestries, bloodlines, races and factions that read the SDE first and ESI on a miss, the places themselves (regions, constellations, systems, stations, stargates, moons, planets, stars and asteroid belts), plus system jumps and kills and resolving names and IDs), `loyalty/` (loyalty points and loyalty stores), `planet/` (Planetary Interaction colonies, customs offices and schematics), `sovereignty/` (sovereignty campaigns and claims), `incursion/` (active incursions), `insurance/` (ship insurance prices), `killmail/` (recent killmail references and one killmail's details), `search/` (finding entities by name), `clone/` (a character's jump clones and implants, and when and from where it can clone jump), `location/` (where a character is, its online status, ship and jump fatigue), `skill/` (a character's trained skills, attributes and skill queue), `wallet/` (a character's or corporation's ISK balance, journal and market transactions), `mercenaryden/` (a character's mercenary dens and their tactical operations), `structure/` (a corporation's structures, starbases, skyhooks and sovereignty hubs, the skyhooks open to raiding, public player structures, and the stations and structures the user works from), `itemstats/` (dogma attributes and effects, and one mutated item's stats), `militarycampaign/` (military campaigns, their objectives and a character's contribution), `server/` (the game server's status and ESI's own status, changelog, names and compatibility dates), `war/` (wars, one war's details and its killmails), `trade/` (market orders, price history, ESI's prices and market groups, the trade hubs the user buys and sells at, and pricing a shopping list; its `Pricer` also prices for the route, haul and build planners), `mining/` (a character's mining ledger and a corporation's mining observers and moon extractions), `route/` (ESI's routes, jump and gate routes for a haul profile's ship and pilot, and saved jump routes), `ship/` (a ship's fitted holds, speed and jump range, and what lighting a cyno takes), `haul/` (packing cargo into loads for a round trip, finding hauling and cyno ships, comparing hulls, and haul profiles), `logistics/` (where characters are and what they can use, and what is owned at one place) and `build/` (industry jobs, blueprints, facilities and cost indices, facility profiles, what jobs, research, invention and reprocessing cost and yield, owned blueprints and stock, ore mixes, and whole build plans, which it saves under `~/.neat/plans/`).
- `mcp/`: the MCP adapter. `Register` adds the operations as tools, and `NewServer` makes the server with its onboarding instructions (`instructions.go`). No tool has code here.
- `cli/`: the command line adapter: builds `neat <group> <command>` from the operations, with flags from each input's fields, JSON on stdout, and `{"error": ...}`, `{"warning": ...}` and plain progress lines on stderr. `paths.go`'s `Table.Commands` names every command and can rename a flag. An input that isn't a plain value or a list of them has no flag; `--json`'s help names it. Operations that share a command are selected by their owner flag (`--character`, `--corporation`, ...; `variants.go`): with another owner flag, `--character` is the acting character, and a missing or conflicting owner flag, like any usage error, exits 2 before anything is opened.
- `esi/`: a thin facade over [`goesi-openapi`](https://github.com/fnt-eve/goesi-openapi), one file per ESI tag. Every request is checked against a generated table of each endpoint's required scope before it is sent.
- `sso/`: the login flow, the loopback callback session and its page (`sso/web/`, which also groups characters by account), scope groups, the ESI User-Agent, and the cached, auto-refreshing HTTP client per character. Refreshing, replacing or deleting a character's login token holds `~/.neat/locks/character-<id>.lock`, so several neat processes never refresh one character at once; an access token that is still valid needs no lock. The lock is never held together with `config.lock`.
- `sde/`: the local Static Data Export: syncing, and SQL lookups for universe data, industry data and routing. Several neat processes share one cache: each source (the dump and the two EVE Ref datasets) is checked at most once every 6 hours between them, or 15 minutes after a check that failed, with the times saved in `meta.json` and `everef.json`. A process that finds one due takes `~/.neat/sde/sync.lock` first, so a new dump is downloaded once; if it can't get the lock, lookups answer from the copy on disk.
- `nav/`: pure calculations for moving ships and characters, for any activity: what a character's skills let them use (cynos, bridges, conduits, hulls) from SDE requirements, clone jump timing, hull movement facts (warp, align, docking, highsec entry, cyno types, which bridges a hull can ride), security bands, displayed security and its in-game color, jump fuel, range and fatigue, cyno fuel loads, and jump/gate route search with dotlan links.
- `cargo/`: pure calculations for what fits where: item volumes, everything at a station laid out with ship repackaging volumes and lost rigs, and packing cargo into loads.
- `market/`: pure buying calculations: walking order books, in-game Multibuy lists, scoring a trade hub on a basket of goods and its contracts, and ranking hubs for a shopping list.
- `dogma/`: a pure dogma evaluator: a ship's attributes after its fitted modules, rigs and pilot's skills, the way the game computes them (fitted holds, cyno fuel per light).
- `industry/`: pure industry calculations (facilities, jobs, research, invention, the blueprint tree, build-vs-buy, reprocessing, ore mixes, scheduling). It uses `nav/` and `market/`; neither uses it, nor does `cargo/`.
- `config/`: neat's saved state under `~/.neat/`: YAML files the user can also edit (`characters.yaml`, `facilities.yaml`, `haul_profiles.yaml`, `routes.yaml`, `structures.yaml`, `hubs.yaml`), written by patching only the fields that changed so comments and the user's own keys survive, and `config.json` for internal settings. Every write holds `~/.neat/config.lock` from load to save, so several neat processes can save at once without losing a change; reads take no lock unless an old install has to be moved to the YAML files or `hubs.yaml` has hubs to add.
- `filelock/`: a cross-process lock on a file, released by the OS if its holder dies.
- `sharedfile/`: renaming over and reading files other neat processes may be using, with a short retry where Windows refuses; used by `config/` and `sde/`.
- `creds/`: the OS keychain wrapper (service name `neat`).
- `tools/`: code generators and CI checks (`genscopes`, `gentooldocs`, `genversion`, `versiongate`, `ifaceaudit`, and `archaudit`, which fails the tests when a domain package imports an adapter, the MCP SDK, urfave/cli or `net/http`, or when `cli/` imports anything of neat's but `operation/`).

The pure packages (`nav/`, `cargo/`, `market/`, `industry/`) have no network, disk or clock access. Every number the SDE doesn't carry is a sourced constant in that package's `constants.go`.

Every tool's logic has moved out of `mcp/` into a domain package ([design](superpowers/specs/2026-11-25-cli-interface-design.md)), so the MCP server, the CLI and later a REST API are thin adapters over one operation list. The tool-to-package assignment is [`superpowers/plans/2026-11-25-tool-package-assignment.md`](superpowers/plans/2026-11-25-tool-package-assignment.md). The CLI covers every tool but is still a preview: the docs, the server's instructions and the plugin's skills keep pointing at the MCP tools until they are rewritten for it. The owner's decisions on command names and merges are recorded in [`superpowers/plans/2026-12-30-plan-3-open-questions.md`](superpowers/plans/2026-12-30-plan-3-open-questions.md).

## Building

You need Go (see `go.mod` for the version), `jq`, and an ESI application of your own from [developers.eveonline.com](https://developers.eveonline.com/):

- Callback URL: `http://127.0.0.1:48211/callback`, exactly. FC matches it exactly, which is why the port is fixed.
- Scopes: enable every scope, so a login can request any scope group.

Put its client ID in `app_config.json` at the repo root (git-ignored):

```json
{ "esiClientId": "your-esi-client-id", "aptabaseAppKey": "A-EU-..." }
```

`aptabaseAppKey` is optional: without it the build sends no usage statistics. Keys are `A-EU-*` or `A-US-*`, and the region picks the Aptabase host. `make build` and `make install` mark their events as debug (`-X main.analyticsDebug=true`), as does any build whose version is `dev`, so a developer's own use stays out of Aptabase's release numbers. Only GoReleaser builds send release data.

`make build` builds `bin/neat` with the version, client ID and Aptabase key injected through `-ldflags`. `make install` also installs it to `~/.local/bin` (override with `PREFIX=...`). It deletes the old binary before copying, because on macOS copying a new build over an existing binary in place makes the kernel kill it on launch (exit 137).

To try a local build in Claude Code with the plugin installed, `make install` and restart Claude Code; the plugin runs whichever `neat` is first on your PATH.

## Testing

```bash
go test ./...
```

CI runs `go build`, `go vet` and `go test -race` on Linux, macOS and Windows for every push and pull request. Tests never touch the real keychain (`keyring.MockInit()`), and tests that need SDE data build small fixture databases with `sde/sdetest`.

## Generated files

Run `go generate ./...` and commit the result after:

- **changing `VERSION`**, which updates the plugin manifest's version;
- **adding, renaming or redescribing an MCP tool**, which regenerates [`docs/reference/tools.md`](reference/tools.md). A test fails while that file is stale, and generation fails if a new tool matches no area in `tools/gentooldocs`;
- **bumping `goesi-openapi`**, which regenerates `esi/scopes_gen.go`. Tests fail if an endpoint's scope belongs to no scope group in `sso/scopes.go`.

## Releasing

`VERSION` is the single source of truth for the binary version, the plugin version and the git tag. Any pull request that changes Go code, `go.mod`, `.goreleaser.yaml` or `claude_resources/` must bump it; the `versiongate` check enforces this. Docs, tests and CI config are exempt. Add a user-facing entry to `claude_resources/neat/CHANGELOG.md` alongside the bump.

Merging to `main` tags `v<VERSION>` if the tag doesn't exist yet and runs GoReleaser, which publishes binaries for macOS, Linux and Windows on amd64 and arm64. It reads the repository variables `ESI_CLIENT_ID` and `APTABASE_APP_KEY`; if `APTABASE_APP_KEY` is unset, the release sends no usage statistics.

## Claude resources

[`claude_resources/`](../claude_resources/README.md) holds the Claude Code plugin: it registers the MCP server and ships the skills that guide Claude through logging in characters, setting up facility profiles, building industry plans, and planning any move of cargo, ships or characters (haul profiles and routes included). The MCP server's own instructions (`mcp/instructions.go`) carry the essentials for clients that don't load skills, such as the Claude desktop app.

## Reference and design docs

- [`reference/tools.md`](reference/tools.md): every MCP tool, grouped by area (generated).
- [`reference/esi-coverage-roadmap.md`](reference/esi-coverage-roadmap.md): ESI coverage by tag.
- [`superpowers/specs/`](superpowers/specs/): design specs, one per feature, dated. They record what was decided at the time and aren't rewritten later; a status line notes when the code has moved on.
- [`superpowers/plans/`](superpowers/plans/): the implementation plans that went with them.
