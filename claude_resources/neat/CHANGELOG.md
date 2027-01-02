# neat plugin — changelog

## 0.40.0
- neat checks for new static game data at most once every 6 hours, however many copies of it run, instead of every time one starts. Commands run one after another no longer each wait for that check. If a check or download fails, neat keeps using the copy it has and tries again after 15 minutes.
- Several copies of neat started at once now download the static game data once, not once each: the others wait for it. If that takes more than 20 minutes they carry on with the copy they have, or, on a first download, without one. Every copy must be this version or later, so restart Claude after updating.
- A damaged `~/.neat/sde/meta.json` no longer stops neat from using its static game data; neat downloads it again.
- The first time this version needs game data it downloads the details it takes from EVE Ref again (about 130 MB), once.

## 0.39.0
- Several copies of neat can now use the same character at once without getting in each other's way when its login needs renewing: they take turns, and a copy that finds another one already renewed the login, or removed the character, goes by that. Every copy must be this version or later, so restart Claude after updating.
- Fixed: a request to EVE's login server that never gets an answer now fails after 30 seconds. Before, it could hang for good, along with every later call for that character. Calls for your other characters carry on meanwhile.
- `remove_character` and logging a character in again wait for a renewal of that character's login to finish, and fail after 45 seconds with an error naming the lock file under `~/.neat/locks/` if it doesn't. Your other saves don't wait for it.

## 0.38.0
- Several copies of neat can now save at once without losing a change, such as commands run in parallel or a command run while Claude is using neat. The advice in earlier versions to run commands that save one at a time no longer applies. Every copy must be this version or later, so restart Claude after updating. A save that can't get its turn within 30 seconds fails with an error naming `~/.neat/config.lock`.
- Build plans saved under `~/.neat/plans/` are written whole or not at all.

## 0.37.0
- The command line preview now covers every one of neat's 277 tools. New in this version is the rest of `neat industry`, printing the same JSON as the matching tools, except that advice on what to run or pass next names the command or flag. `industry profile save` keeps a facility where you build, react or refine (an NPC station, Upwell structure or starbase, with its rigs, services and taxes), `industry profile describe` shows the bonuses it gives, and `industry profile calibrate` sets its job fee from a job you really paid for. `industry check-skills` shows who can build an item. `industry estimate-job-cost`, `industry estimate-research`, `industry estimate-invention` and `industry estimate-reprocessing` work out what a job, research or copying, and invention cost and what reprocessing yields. `industry find-blueprints` finds your blueprints or, with `--corporation` as well as `--character`, your corporation's; `industry check-stock` nets a list of materials against what is at a station or structure; `industry solve-ore-mix` finds the cheapest compressed ore and minerals for a mineral need; and `industry plan-build` plans a whole build and saves the full plan under `~/.neat/plans/`. `check-stock` and `solve-ore-mix` take their whole input in `--json`, as does `plan-build` when you choose what to build or buy yourself (`decisions`). Run `neat industry --help` for the list. The matching MCP tools keep their names, schemas and results; only the text for arguments that don't fit a tool's schema changes, to `invalid input: <tool>: validating arguments: ...`, as it did for the tools moved in earlier versions.
- Run `neat industry profile save`, `delete` and `calibrate` one at a time, and not while Claude or another neat is running: two copies of neat saving at once can lose one of the changes. A later version will lift this.
- Fixed: `plan_build` stops with an error when it can't read an item's static data while working out facility bonuses. Before, it could leave a rig or structure bonus out and plan too many materials without saying so.
- Fixed: errors about an item with no industry data, or a station or blueprint neat doesn't know, no longer end in `<nil>`.

## 0.36.0
- The command line preview gains `neat ship` and `neat haul`, and more of `neat route`, `neat logistics` and `neat clone`, printing the same JSON as the matching tools, except that advice on what to run next names the command instead of the tool. `neat ship estimate-hold` works out a fitted ship's holds, speed and jump range and `ship estimate-cyno` what a ship needs to light a cyno, for a ship you own (`--ship-item`) or one you describe (`--ship-type` and `--modules`). `neat route plan-jump` plans a jump route for a haul profile's ship and pilot (`--haul-profile`, `--from`, `--to`), and `route saved list`, `route saved save` and `route saved delete` keep the jump routes you use. `neat haul plan` packs cargo into loads and plans the round trip, `haul ships` finds your haulers, capitals and cyno ships, `haul compare-hulls` compares hulls for the job, and `haul profile list`, `haul profile save` and `haul profile delete` keep your haul profiles; `haul plan` and `haul profile save` take their whole input in `--json`. `neat logistics overview` shows where each of your characters is, in what ship, what they can light, open and fly, their clones and their jump fatigue (when two characters labelled as sharing an account look online at once after a recent login, it waits about a minute and checks again), and `logistics capabilities` lists what their skills let them use (`--include-missing` adds what they still need). `neat clone jump-clones` shows each character's jump clones and implants, and when and whether they can clone jump from where they are. These last three cover every logged-in character unless you give `--character-ids`. Run `neat --help` for the list. The matching MCP tools keep their names, schemas and results; only the text for arguments that don't fit a tool's schema changes, to `invalid input: <tool>: validating arguments: ...`, as it did for the tools moved in earlier versions.
- Run `neat route saved save` and `delete` and `neat haul profile save` and `delete` one at a time, and not while Claude or another neat is running: two copies of neat saving at once can lose one of the changes. A later version will lift this.
- Fixed: cancelling `plan_jump_route`, `plan_haul`, `list_haul_ships`, `get_logistics_overview`, `list_character_capabilities` or `list_jump_clones`, or pressing Ctrl-C during the matching commands, stops with an error. Before, it could return only what had been read so far as if it were everything.

## 0.35.0
- The command line preview gains more of `neat industry`, plus `neat route` and `neat logistics`, printing the same JSON as the matching tools. `neat industry` has `mining` for a character's mining ledger, `mining-observers` and `mining-observer` for a corporation's mining observers and what one recorded, and `moon-extractions` for its moon extractions, `jobs` and `blueprints` for a character's (`--character`) or a corporation's (`--corporation` plus the acting `--character`, whose in-game roles allow it), `facilities` and `systems` for every industry facility and every system's cost indices (no login), and `profile list` and `profile delete` for your saved facility profiles (`profile delete` changes `~/.neat` only). `neat route plan` computes the route ESI finds between two solar systems (`--origin-system`, `--destination-system`, and optionally `--avoid-systems`, `--preference` and `--security-penalty`; extra one-way connections go in `--json`, which then carries the whole input). `neat logistics inventory` lists everything you own at one station or structure with the volume to move it (`--location`, optionally `--character-ids` for whose assets to include, and `--corporation` plus the acting `--character` for a corporation's hangars; giving one of those two without the other fails with a usage error). Run `neat --help` for the list. The matching MCP tools keep their names, schemas and results; only the text for arguments that don't fit a tool's schema changes, to `invalid input: <tool>: validating arguments: ...`, as it did for the tools moved in earlier versions.
- Fixed: `get_route` names the route preferences ESI accepts, `Shorter`, `Safer` and `LessSecure`. It named ones ESI refuses before, so asking for a safer route failed.
- Fixed: cancelling `list_location_assets`, or pressing Ctrl-C during `neat logistics inventory`, stops with an error. Before, it could return only some owners' assets as if they were everything.

## 0.34.0
- The command line preview gains `neat fleet`, printing the same JSON as the matching tools. `fleet get` shows a character's own fleet (`--character` alone) or a fleet's settings (`--fleet` as well as `--character`, the fleet member to act as), `fleet update` sets the free-move flag and message of the day (leave one out to keep it), `fleet member list`, `add`, `remove` and `update` list, invite, kick and move members (`--wing` and `--squad` only when the role needs them), and `fleet wing list` (squads nested), `create`, `update` and `delete` and `fleet squad create`, `update` and `delete` manage the wings and squads. The writes change state on EVE's server, as the matching tools say, and need the fleet role ESI asks for; deleting a wing or squad that isn't empty fails with ESI's own error. Run `neat fleet --help` for the list. The matching MCP tools keep their names, schemas and results; only the text for arguments that don't fit a tool's schema changes, to `invalid input: <tool>: validating arguments: ...`, as it did for the tools moved in earlier versions.

## 0.33.0
- The command line preview gains four more groups, all printing the same JSON as the matching tools. `neat skinr` has `get` for one SKINR's design (no login), `licenses` and `component-licenses` for a character's, `public-listings` for the Paragon Hub board, `listings` for the ones targeted at a character, corporation or alliance (`--character`, or `--corporation` or `--alliance` plus `--character`) and `posted-listings` for the ones a character posted. `neat calendar` has `list`, `get` and `attendees` for a character's events and `respond` to accept, decline or tentatively accept an invite. `neat mail` has `list`, `get`, `send`, `update` and `delete` for mail (recipients of `send` go in `--json`), `label list`, `label create` and `label delete`, `mailing-lists` and `cspa-cost`. `neat game` has `waypoint` to set an autopilot waypoint (both `--add-to-beginning` and `--clear-other-waypoints` must be given, as `true` or `false`) and `open contract`, `open information`, `open market-details` and `open new-mail` to open a window on a character's live client. The writes change state on EVE's server, as the matching tools say. Run `neat --help` for the list. The matching MCP tools keep their names, schemas and results; only the text for arguments that don't fit a tool's schema changes, to `invalid input: <tool>: validating arguments: ...`, as it did for the tools moved in earlier versions.

## 0.32.0
- The command line preview gains six more groups, all printing the same JSON as the matching tools. `neat dogma` (`attribute` and `effect` with `list` and `get`, and `dynamic-item get` for one mutated item), `neat server` (`status` for whether the game server is up and how many pilots are online, and `esi status`, `esi changelog`, `esi name` and `esi compatibility-dates` for ESI itself) and `neat war` (`list`, `get` and `killmails`) need no login. `neat faction-warfare` has `stats` (`--character`, or `--corporation` plus `--character` for the member whose in-game roles allow it), `faction-stats` for every faction, `leaderboard factions`, `leaderboard characters` and `leaderboard corporations`, `systems` and `wars`. `neat military-campaign` has `list`, `get`, `objective` and `objectives` (`--campaign`, or `--character` for the ones you took part in) and `participation` for your contribution to one objective. `neat freelance-job` has `find` to browse the public board (`--corporation` there narrows the board, it is not you acting for a corporation), `get`, `list` (`--character`, or `--corporation` plus `--character`), `participation` and `participants`. Only the commands that read your own or a corporation's data need a logged-in character. Run `neat --help` for the list. The matching MCP tools keep their names, schemas and results; only the text for arguments that don't fit a tool's schema changes, to `invalid input: <tool>: validating arguments: ...`, as it did for the tools moved in earlier versions.

## 0.31.0
- The command line preview gains `neat market`, printing the same JSON as the matching tools: `orders` (`--character`, `--corporation` or `--region`), `order-history` (`--character` or `--corporation`), `structure` for a player structure's order book, `history` for a type's daily prices, `prices`, `types`, `groups` and `group`, `quote` for pricing a shopping list at a trade hub, and `hub list`, `hub save`, `hub delete`, `hub validate` and `hub compare` for the hubs you buy and sell at. A list of items goes in `--json`. Run `neat market --help` for the list. Apart from the fix below, the matching MCP tools keep their names, schemas and results; only the text for arguments that don't fit a tool's schema changes, to `invalid input: <tool>: validating arguments: ...`, as it did for the tools moved in earlier versions.
- Run `neat market hub save`, `delete` and `validate` one at a time, and not while Claude or another neat is running: two copies of neat saving at once can lose one of the changes. A later version will lift this.
- Fixed: cancelling `save_structure`, `list_structures`, `save_hub_profile` or `compare_trade_hubs`, or pressing Ctrl-C during the matching commands, stops with an error. Before, a cancelled save could still be written, and a cancelled comparison could return only some of the hubs.

## 0.30.0
- The command line preview gains `neat structure` and `neat mercenary-den`, printing the same JSON as the matching tools. `neat structure` has `list`, `starbases`, `starbase`, `skyhooks`, `skyhook`, `sovereignty-hubs` and `sovereignty-hub` for a corporation's structures (with `--corporation` plus `--character` for a member whose in-game roles allow it), `raidable-skyhooks`, `public` for every publicly-listed player structure ID (no login), `get` for one structure through a character with docking access, and `saved list`, `saved save` and `saved delete` for the stations and structures you work from (`saved list` records the clone bays your characters' jump clones prove). `neat mercenary-den` has `list` and `get` for a character's mercenary dens and `operations` and `operation` for their tactical operations. Run `neat structure --help` for the list. The matching MCP tools keep their names, schemas and results; only the text for arguments that don't fit a tool's schema changes, to `invalid input: <tool>: validating arguments: ...`, as it did for the tools moved in earlier versions.
- Run `neat structure saved save`, `delete` and `list` (which records clone bays) one at a time, and not while Claude or another neat is running: two copies of neat saving at once can lose one of the changes. A later version will lift this.

## 0.29.0
- The command line preview gains `neat universe`, printing the same JSON as the matching tools: `region`, `constellation` and `system` (`list` their IDs, `get` one), `get` for a `station`, `stargate`, `moon`, `planet` (a celestial body, not your colonies), `star` and `asteroid-belt`, `category`, `group`, `type` and `graphic` (`get` and `list`), `ancestry`, `bloodline`, `race` and `faction` (`list`), the live `system jumps` and `system kills`, and `ids resolve` and `names resolve` for turning names into IDs and back. None needs a logged-in character. Run `neat universe --help` for the list. The matching MCP tools keep their names, schemas and results; only the text for arguments that don't fit a tool's schema changes, to `invalid input: <tool>: validating arguments: ...`, as it did for the tools moved in earlier versions.

## 0.28.0
- The command line preview gains four more groups, all printing the same JSON as the matching tools: `neat clone` (`list` your jump clones, `implants` in your current clone), `neat location` (where a character is, whether it is `online`, its `ship` and its jump `fatigue`), `neat wallet` (`balance`, `journal` and `transactions` for your character, or a corporation's wallet divisions with `--corporation` and `--division` plus `--character` for the member whose in-game roles allow it) and `neat asset` (`list` assets, `locations lookup` and `names lookup` for item IDs, for your character or a corporation's with `--corporation` plus `--character`, and `container-logs` for a corporation). All need a logged-in character. Run `neat --help` for the list. The MCP tools are unchanged.

## 0.27.0
- The command line preview gains four more groups, all printing the same JSON as the matching tools: `neat contact` (`list` and `labels` for your character's contacts, or a corporation's with `--corporation` or an alliance's with `--alliance` plus `--character`; `add`, `update` and `remove` change your character's contacts on EVE's server), `neat fitting` (`list`, `create` and `delete` your saved ship fittings; `fitting create` takes its fitting's items only through `--json`), `neat project` (a corporation's projects, one project's details, its contributors and one character's contribution, as a member with the matching in-game roles) and `neat skill` (`list` trained skills, `attributes` and the training `queue` of a character). All need a logged-in character. Run `neat --help` for the list. Apart from the fixes below, the MCP tools are unchanged.
- Fixed: changing a contact's standing no longer clears its watched setting or labels. `update_character_contacts` and `neat contact update` keep whatever you leave out.
- Fixed: a route that avoids space held by alliances at bad standing now says so when your corporation's or alliance's contacts couldn't be read, instead of quietly ignoring them.

## 0.26.0
- The command line preview gains eight more groups, all printing the same JSON as the matching tools: `neat alliance` (every alliance, one alliance's details, its corporations and icons), `neat planet` (your Planetary Interaction colonies, a corporation's customs offices and PI schematics), `neat sovereignty` (active campaigns and every system's claim), `neat incursion` (the incursions now active), `neat insurance` (insurance prices), `neat killmail` (`list` shows a character's recent killmails with `--character`, or a corporation's with `--corporation` plus `--character`; `get` shows one killmail by `--killmail` and `--killmail-hash`), `neat search find` (look up characters, corporations, systems, items and more by name; add `--strict` for an exact match) and `neat access-list` (`list` and `get` a character's access lists). The rest of these work with no character logged in; your planets, customs offices, `killmail list`, `search` and `access-list` need one. Run `neat --help` for the list. The MCP tools are unchanged.

## 0.25.1
- Internal: bad input that only the operation can tell exits 2 in the command line preview, including an unknown scope group on `neat character add`, and Ctrl-C there names the characters already saved, one still being saved included. No tool changes.

## 0.25.0
- The command line preview gains `neat contract`: `list`, `items` and `bids` show a character's contracts with `--character`, or a corporation's with `--corporation` plus `--character` for the member whose in-game roles allow it. `neat contract public list --region`, and `items` and `bids` for one contract, do the same for public contracts, with no login. It only reads: nothing here creates, accepts or changes a contract. It prints the same JSON as the matching tools. Run `neat contract --help` for the list.

## 0.24.0
- The command line preview gains `neat corporation`: `get`, `icons`, `alliance-history` and `npc list` work for any corporation, and `members`, `members-limit`, `member-titles`, `member-tracking`, `roles`, `roles-history`, `titles`, `standings`, `divisions`, `shareholders`, `facilities`, `medals` and `medals-issued` read your own corporation as the character you name with `--character`, who needs the matching in-game roles. They print the same JSON as the matching tools. Run `neat corporation --help` for the list.

## 0.23.0
- The command line preview gains `neat character`: `list`, `add`, `update`, `remove` and `scope-groups` manage the characters logged in to neat, and `get`, `roles`, `titles`, `medals`, `standings`, `notifications`, `contact-notifications`, `portrait`, `corporation-history`, `agents-research` and `affiliations lookup` look things up about a character. They print the same JSON as the matching tools. Run `neat character --help` for the list.
- Run the commands that change saved characters (`add`, `update` and `remove`) one at a time, and not while Claude or another neat is running: two copies of neat saving at once can lose one of the changes. A later version will lift this.
- Access you grant or remove with `neat character add` or `remove` reaches a neat that is already running, such as Claude's, on its next call, with no restart.
- Adding a character now says where the login page is as soon as it's up, for when no browser tab opens. The command line prints it, and apps that show a tool's progress can too.

## 0.22.1
- No change for players. Internal: text that points at another tool is now worded for whoever reads it (tool names over MCP, commands and flags in the command line preview), and the command line can rename a flag and pick between operations that share a command by the owner flag given.

## 0.22.0
- A command line preview: `neat loyalty points --character <id>` and `neat loyalty store-offers --corporation <id>` print the same JSON as the `list_character_loyalty_points` and `list_loyalty_store_offers` tools. Output is compact JSON on stdout (`--pretty` to indent); errors and warnings are JSON on stderr, and bad input exits with code 2. The first command that needs EVE's static data says it is downloading it, and Ctrl-C stops it cleanly. More commands will follow; until then, keep using the MCP tools.

## 0.21.1
- No change for players. Internal: the loyalty tools now run on a shared operation layer, and a new check keeps the packages' import boundaries from drifting, and IDs pass through the operation layer intact: large ones without rounding, and whole numbers written as `7.0` or `7e0` are still accepted.

## 0.21.0
- No change for players. Internal groundwork for a command line interface: new `operation`, `character` and `universe` packages.

## 0.20.14
- No change for players. Internal refactor: the login, character list, character details and remove tools, and the rest of the server, now get their config, static data, ESI client and login flow from the command that starts the server, so no tool builds its own.

## 0.20.13
- The logistics overview now names any character it couldn't re-check for an account conflict, and `save_structure` no longer blames docking access when the real problem is a missing login. Internal: one public ESI client per trade hub scan, clearer error text, and review follow-ups from the ESI client refactor.

## 0.20.12
- No change for players. Internal refactor: the market, contract and asset tools get their ESI client from the command that starts the server instead of building it themselves.

## 0.20.11
- No change for players. Internal refactor: the character, contact, industry and mining tools get their ESI client from the command that starts the server instead of building it themselves.

## 0.20.10
- No change for players. A skills read that fails to open a character's ESI client no longer names the character twice in its error.

## 0.20.9
- No change for players. Internal refactor: the corporation, sovereignty, skill and universe tools get their ESI client from the command that starts the server instead of building it themselves.

## 0.20.8
- No change for players. Internal refactor: the planning tools (routes, hauling, industry, trade hubs, logistics overview) and the ESI helpers they share get their ESI clients from the command that starts the server instead of building them themselves.

## 0.20.7
- No change for players. Internal refactor: the faction warfare, corporation project and structure tools get their ESI client from the command that starts the server instead of building it themselves.

## 0.20.6
- No change for players. Internal refactor: the calendar, dogma, planetary interaction, alliance, killmail and other small tools get their ESI client from the command that starts the server instead of building it themselves.

## 0.20.5
- No change for players. Internal refactor: the wallet, freelance job, military campaign, paragon hub, war and cosmetics tools get their ESI client from the command that starts the server instead of building it themselves.

## 0.20.4
- No change for players. Internal refactor: the fleet, mail, fitting and user interface tools get their ESI client from the command that starts the server instead of building it themselves.

## 0.20.3
- No change for players. Internal refactor: the tool server now receives its config store, static data cache and ESI clients from the command that starts it, instead of building them itself.

## 0.20.2
- No change for players. Internal cleanup to meet the Go coding standards: errors from closing files and database rows are no longer dropped, and the code uses current Go idioms.

## 0.20.1
- No change for players. Developer tooling only: Go coding standards, a review checklist, CI hygiene checks and an interface audit tool were added to the repository.

## 0.20.0
- "No gates" now really means no gates. A routing preference of `maxGates: 0` used to mean no limit at all, and saving it on a haul profile dropped it, so a route could still take gates. Now 0 means none, leaving it out means no limit, and a saved 0 stays saved. A pinned route that takes more gates than the limit is flagged.
- `list_jump_clones` and `get_logistics_overview` now say whether each character can start a clone jump where they're docked (`jumpFromHere`: yes, no, unknown or not docked, with the reason). `readyNow` is true only when the cooldown has passed and a clone bay is known to be there, so a pilot docked at a structure you saved without a clone bay is no longer reported ready to jump from it. `cooldownReady` still tells you about the cooldown alone.
- `estimate_cyno` lists every load of fuel the lights take: before which light, and how many units to add to what's already aboard. Claude no longer works out the top-up itself.
- `list_location_assets` totals each owner's share, so a plan can see what each character has to contract to the pilot.
- The `haul-plan` skill puts an item exchange contract in the steps for anything the pilot doesn't own, loads only what you asked to move, checks the clone bay where a character is now before a clone jump, offers to save every station or structure the plan uses, and no longer sends a character in a valuable clone through lowsec gates in a pod.

## 0.19.0
- New `list_haul_ships` finds where your haulers, jump freighters, freighters, transports, Rorquals, Black Ops, carriers and other capitals are parked, and every ship with a cyno generator fitted, in one call: owner, class, name, the station, structure or system it's in with its security, and the ship carrying it if it's in a ship maintenance bay. Claude no longer pages through every character's full asset list to find them.
- `estimate_cyno` no longer counts a cyno ship's own Liquid Ozone as cargo in the way. A cyno Venture with a full load used to come back with no lights per hold; it now says the fuel aboard covers one light and how many lights a load covers. It now gives `fills` in place of `refills`: how many loads of fuel the chain takes, the first one included. A ship you own counts from the fuel already aboard, and a ship given by name from an empty hold, so two lights at one light per load come to two fills, not one.
- `list_haul_ships` no longer says a corporation ship is inside its corporation's office, and it warns you when the ships' names couldn't be read instead of leaving them blank without a word.
- Station and celestial names now come out as the game writes them, with the planet in Roman numerals ("Vlillirier VII - Moon 19 - FedMart Warehouse", not "Vlillirier 7 - ..."). The static data neat downloads writes them in Arabic numerals.
- `list_jump_clones` now includes the implants in the clone each character is in now, not only those in their jump clones.
- The `haul-plan` skill turns constraints you've already given ("JF it so nothing takes a gate") into routing preferences before planning, keeps choices that are yours, such as repackaging assembled ships, out of the steps until you make them, drops anything you say you'll handle yourself from the plan entirely, and prices a cyno alt's implants so you can see what their pod is worth.

## 0.18.0
- New `haul-plan` skill guides Claude through any move of cargo, ships or characters, for a PvP deployment, a staging move, a PvE relocation or a build: it starts from your characters' overview, takes stock of what's at the origin, asks what to do with assembled ships, picks ships and pilots, plans and checks the route with your routing preferences, picks cyno alts on other accounts and works out their Liquid Ozone, uses jump clones to get characters in place, and writes the steps in order. It replaces the `haul-route-setup` skill, whose route and preference steps it includes. Every number and rule comes from neat's tools, so Claude asks you only for the decisions that are yours.
- Claude in apps without skills, such as the Claude desktop app, gets the same planning order in neat's instructions.

## 0.17.0
- Jump routes now come with checks for the ship flying them: which cyno types it can jump to, where it can dock at each landing (NPC stations it's allowed in and your saved structures it fits, flagging any landing with nowhere to dock, such as a carrier landing next to only an Astrahus), how many gates one cyno alt has to travel between landings, and whether the route's fuel fits the fuel bay.
- Whether a ship can travel into highsec now comes from the game's own data for that hull.
- `plan_haul` can plan several ships flying together with `with`: their holds add up, each load is split between them, every ship is checked against the same route, and it tells you which cyno types they can all share, so one cyno serves the group.

## 0.16.0
- Claude no longer asks you for your cargo hold. New `estimate_ship_hold` works out every hold of a ship the way the game does, from its real fitted modules and rigs and the pilot's skills (an Ark with Amarr Freighter IV and two Expanded Cargohold IIs comes out at 263,351.25 m³), along with what's already in the hold, warp speed, align time and jump range. `save_haul_profile` does the same when given the ship.
- New `estimate_cyno` works out what lighting cynos takes: Liquid Ozone per light and cycle length with the lighter's Cynosural Field Theory and the hull's bonuses, how many lights a full hold covers, and for a whole jump chain the ozone needed and how many refills. It also says whether the generator fits the ship and what skills the lighter still needs.

## 0.15.0
- New `get_logistics_overview` is where Claude starts any move of ships, cargo or characters: for each of your characters in one call, their account, whether they're online, where they are, their ship, what cynos, bridges and conduits they can use, which haulers and capitals they can fly, when they can next clone jump, and their jump fatigue. It also groups your characters by account and points out a label the game contradicts, such as two characters you said share an account being online at once.
- New `compare_haul_hulls` compares ships for hauling from the game's own data: every hold, warp speed and align time, warp core strength, whether it can cloak or nullify bubbles, whether it can enter highsec, where it can dock (a carrier can't dock in an Astrahus; a supercarrier only in a Keepstar), its jump drive and which cynos it can use, and which bridges and conduits it can ride. Name a pilot to see which they can fly and their jump range and fuel.

## 0.14.0
- New `list_character_capabilities` shows what each of your characters can do in moving ships and cargo, worked out from their skills and the game's own data: which cynos they can light (standard, industrial, covert) and on which ships they can fly, which jump bridges and conduit jumps they can open, and which haulers, jump freighters and capitals they can fly. Claude uses it to pick pilots and cyno alts instead of guessing from skill lists.
- New `list_jump_clones` shows every character's jump clones and their implants, their home station, how many jump clones their skills allow, and when each can next clone jump.
- Setting up a haul profile now starts from these: Claude offers pilots and cyno alts who can actually fly the hull and light the cyno, and checks jump clones before planning gate travel to get a pilot into place.

## 0.13.0
- Trade hubs now live in `~/.neat/hubs.yaml`, which you can edit, and neat starts it with the five NPC hubs (Jita, Amarr, Dodixie, Hek, Rens), the two player markets in Perimeter and the Amamake Keepstar, the lowsec hub where capitals trade. Delete any you don't use and they stay deleted. Hubs you saved before come first, so your default doesn't change.
- New `validate_trade_hub` measures a hub on live data and records the result with its date: how many of 24 everyday goods it has for sale, its sell and buy order counts, and optionally its public contracts by value with the capital ships on offer. Hubs not checked in the last 30 days are marked stale.
- New `compare_trade_hubs` ranks your hubs for a shopping list: what each can supply in full, the total cost, and how many jumps each is from a system such as your staging system.
- Player structure markets now work everywhere neat prices things, including build plans and ore mixes. neat reads them through a character with docking access and remembers which one, so you only name it once. `delete_hub_profile` removes a hub.

## 0.12.0
- neat now keeps a list of the stations and structures you work from, in `~/.neat/structures.yaml`, with what the game won't tell it: what you use each for (manufacturing, reactions, market, staging...), its facility profile, whether it has a working clone bay, and your notes. New tools `list_structures`, `save_structure` and `delete_structure`. Names, systems and owners are filled in from the game.
- Clone bays: neat records one as confirmed whenever one of your characters has a jump clone there, and checks again each time it lists your structures. Anywhere else it stays unknown until you check in game and tell Claude, since the game only shows a structure's services to its owners. Claude asks rather than guessing either way.
- `list_structures` can also check, live, which of your characters can dock at each Upwell structure. Each refused check counts against ESI's error limit, so it stops after 10 refusals in one call and marks the rest as not checked.
- Saving a structure or listing your structures no longer undoes changes made while it was waiting on the game, such as a character you just logged in, another save, or your own edits to the YAML files.
- A clone bay confirmed by a jump clone now shows the date it was last confirmed, not the first. Re-saving a structure keeps its saved names if the game can't be reached, and a blank facility profile clears it.

## 0.11.0
- Your characters, facility profiles and haul profiles now live in YAML files in `~/.neat/` (`characters.yaml`, `facilities.yaml`, `haul_profiles.yaml`) that you can open and edit yourself: fix a value, add notes, or add your own comments and keys. neat keeps them up to date too, but only changes the fields it has a reason to, so your comments, notes and anything else you added stay put. If a file's YAML gets broken, neat tells you which line and won't touch it until it's fixed. Everything moves out of `config.json` automatically the first time this version runs.
- Jump routes can be saved by name with your notes on why they go the way they do, in `~/.neat/routes.yaml`. New tools `save_route`, `list_routes` and `delete_route`; `plan_jump_route` can cost a saved route by name, and haul profiles pin saved routes for their regular runs. Routes pinned on your existing haul profiles become saved routes named after the profile.
- Saving a facility or haul profile again no longer wipes the notes on it.
- `list_location_assets` now warns when an owner has more asset pages than it reads, instead of quietly coming up short, and counts a character listed twice only once. `plan_haul` says when a haul profile's pinned route is no longer saved, rather than quietly searching a new one.
- Changes made at the same time, such as sorting characters into accounts on the login page while another character's login is being saved, no longer overwrite each other.

## 0.10.0
- neat now knows which of your characters share an EVE account. Characters on one account can't be logged in at the same time, which matters when a plan needs two of them online together, such as a jump freighter pilot and their cyno alt. neat's login page groups your characters by account: pick one for each character or start a new one, and rename or delete groups. When you log in several characters in a row, neat suggests putting each in the same account as the one before, and saves it only when you confirm. EVE doesn't tell neat this, so Claude also asks you when an account is unknown.
- Claude can save notes about each character, such as what it's for or what it flies, with the new `update_character_details` tool, which also sets and renames account labels. `list_characters` now shows each character's account and notes.
- New `list_location_assets` lists everything you and your other characters (and your corporation, through a character with the roles) own at one station or structure, in one call, with everything inside each container and ship. It works out every volume for you: each stack as it is now, each assembled ship's assembled and repackaged size, what comes out of a ship to repackage it, and which rigs repackaging would destroy (strategic cruisers keep theirs), with totals for moving the lot.
- `list_assets` and `list_corporation_assets` now give each item's volume.
- Systems now come with their security as the game shows it (Aunenen is "0.4", not 0.448) and its in-game color, in `get_universe_system`, on every leg of a jump route, and in `describe_facility`. Claude quotes the displayed value and never guesses security from a system's name.

## 0.9.2
- Jump routes, hauling, trade hubs and purchase pricing are no longer filed under industry planning. They now have their own sections in neat's tool reference, because moving ships and buying supplies matter for PvP and PvE as much as for building. No tool was renamed and nothing about how they work has changed; this prepares for upcoming logistics features.

## 0.9.1
- Claude now always asks whether you want your corporation's data when you add characters, and suggests the `corporation`, `corporation_finance` and `corporation_industry` groups up front instead of waiting for a corporation tool to fail. It explains that these only show data for characters with the matching in-game roles, and that granting them to your other characters does no harm.
- `structures` is now suggested whenever you want to see your assets or plan industry, so Claude can look up the names of the player structures your items, ships and jobs are in instead of showing only a number.
- When a corporation tool is refused because a character lacks an in-game role, Claude tries one other character in the same corporation or asks you which one has it, rather than trying every character and using up ESI's error limit.
- The `add-character` skill explains how to give a new group to several characters in one login without losing the groups they already have.
- If no browser tab opens when you add a character, you can go to http://127.0.0.1:48211/ yourself. Claude now tells you this before the login starts, and the login now keeps waiting for you there even when neat can't start a browser at all.
- `neat setup` no longer looks stuck while your keychain waits to be unlocked: after 5 seconds it says it's waiting and what to look for. A failed keychain check now ends with a hint for your OS, including what to do on Linux when there's no usable default keyring.
- The README's Troubleshooting section covers a locked or missing Linux keyring, unlock prompts that open on another screen, `neat` missing from PATH in some terminals, and no browser tab opening at login.

## 0.9.0
- neat now sends anonymous usage statistics to Aptabase, so the project can show FC's partner program how many people use it each month and see which features get used. Each launch sends neat's version, which download you're running (for example macOS on `arm64`) and a random ID that's replaced every month. Each tool call sends the tool's name and whether it worked, with no ID that links it to you or your install. Neither includes your characters, your EVE account, what you ask, what a tool was given or returned, or anything about your computer. [PRIVACY.md](../../PRIVACY.md) has the details.
- New command `neat analytics off` turns it all off and deletes the monthly ID. `neat analytics on` and `neat analytics status` turn it back on and show whether it's on.
- Building from source: `app_config.json`'s `clientId` key is now `esiClientId`, and an optional `aptabaseAppKey` sits beside it. Builds without the key send nothing.

## 0.8.4
- Updated for EVE's developer rebranding as Fenris Creations (FC): neat's descriptions, instructions to Claude and documentation now use the new name. Nothing about how neat works has changed.
- The README, the privacy notice and neat's login page now carry the proprietary notice that EVE's Developer License Agreement asks third-party apps to keep.
- The README suggests a new thing to ask: help setting up a PI network with your characters.

## 0.8.3
- neat no longer downloads about 134 MB from EVE Ref every time it starts. It saves the few details it uses from EVE Ref's two archives in `~/.neat/sde/everef.json` and downloads an archive again only when EVE Ref publishes a new version, so the first question about items or systems in each session no longer waits on those downloads. If EVE Ref can't be reached, neat uses the saved copy.

## 0.8.2
- neat now gives every app it connects to a short set of instructions: how to help a new user log in their first character, what to do when a character is missing access, to check with you before tools that change things in EVE, and to leave industry numbers to neat's tools. This matters most in the Claude desktop app and other apps that don't load the plugin's skills.
- The `add-character` skill checks who's already logged in before starting a login, explains the two common login errors, and suggests a few first questions after you add your first character.
- New documentation: the README is rewritten for players (install, connecting to Claude Code or the Claude desktop app, choosing what neat can see, troubleshooting), and `docs/reference/tools.md` lists every tool by area. The plugin and marketplace descriptions no longer quote a stale tool count.

## 0.8.1
- No changes to neat itself. Building from source gains `make install`, which builds `neat` and installs it to `~/.local/bin`, removing the old binary first so macOS doesn't kill the new one on launch.

## 0.8.0
- **Action needed: change the callback URL on your ESI application** at developers.eveonline.com to `http://127.0.0.1:48211/callback`. Until you do, EVE's login page rejects `add_character` logins with an invalid redirect URI error. Existing characters keep working; refresh tokens don't depend on the callback URL.
- After you log in, the browser tab now lands on a neat page instead of being left on EVE's login page. The page lists your characters, marks the ones just added, and has **Add another character** and **I'm done** buttons. You can also just close the tab.
- `add_character` can add several characters in one call and returns them all: its output is now `{"characters": [{"characterId", "characterName"}, ...]}` instead of a single character. Each character is saved as soon as its login completes.
- The `eveauth-neat://` URL scheme, its macOS helper app, and the hidden `callback-handler` command are removed. `neat mcp` no longer registers anything with the OS or copies itself to `~/.neat/bin/neat` at startup. Leftovers from older versions are harmless and can be deleted by hand: `~/.neat/NeatURLHandler.app` and `~/.neat/bin/` on macOS, the `HKCU\Software\Classes\eveauth-neat` registry key on Windows, `~/.local/share/applications/neat-url-handler.desktop` on Linux.
- Login needs port 48211 on 127.0.0.1 to be free while it runs. If something else is using it, `add_character` fails with an error naming the port.
- **Logins now ask for only the access you need.** Requesting all 72 ESI scopes at once made EVE's login page fail with "HTTP Error 400. The size of the request headers is too long" after a couple of logins. Scopes now come in groups: `basic` (skills, location, ship, clones) is always granted, and you choose the others, such as `wallet`, `assets`, `industry`, `market`, `mail` or `corporation`. The new `list_scope_groups` tool lists them, and the new `add-character` skill has Claude ask what you'll use neat for and pick the groups.
- `add_character` takes `scopeGroups` and, to grant more access to a character later, `characterId`; a re-authorization keeps everything the character already granted. Its output now lists the scope groups each character granted, plus `warnings` when a re-authorization didn't go as asked: the user logged in as a different character, or the character's earlier scopes couldn't be read so only the requested groups were granted.
- A tool that needs a scope its character hasn't granted now fails before calling ESI, with an error naming the scope group and how to grant it, instead of an unexplained 403. Characters added before this version keep all their scopes; nothing changes for them.
- The ESI application at developers.eveonline.com still needs every scope enabled, so that any group can be requested.

## 0.7.1
- Prepares the repo for sharing: tests, fixtures, examples and design docs no longer reference specific players' characters, corporations, structures or home systems. The jump-route regression tests now use Jita → PF-QHK, checked against dotlan. The plugin README drops the private-repo install notes.

## 0.7.0
- Industry planning. A new pure `industry/` package does every calculation, and 22 new MCP tools expose it:
  - facility, haul and hub profiles, plus `describe_facility` and `calibrate_facility_profile`;
  - owned blueprints, build skills and stock checks;
  - order-book quotes with in-game Multibuy lists;
  - job fees, research, copying and invention estimates;
  - reprocessing yield and the cheapest compressed-ore mix;
  - jump and gate routes with dotlan links, and haul load packing;
  - `plan_build`, which plans a whole build end to end and saves it under `~/.neat/plans/`.
- Every facility kind (NPC station, Upwell structure, starbase) in every security band is supported. Structure and rig bonuses, which products each rig covers, refinery and implant bonuses, and jump drive attributes all come from the SDE.
- Three skills: `industry-build-plan`, `industry-profile-setup` and `haul-route-setup`. They cover discovery and decisions only; the tools do the math.

## 0.6.0
- **Fixes `get_universe_type` and every `TypeName`/`ShipTypeName` enrichment, both broken against the current SDE.** fuzzwork's dump dropped the `invTypes.radius` column, so every type lookup failed. `get_universe_type` errored outright, and the name fields across all type-enriched tools silently came back empty. `get_universe_type`'s `radius` now comes from EVE Ref's `reference-data` export, fetched once per process alongside the existing `esi-scrape` fetch (about 57 MB more on the first SDE lookup, with a brief memory spike while it's parsed). If that fetch fails, `radius` is absent on a cache hit and populated only when the type is fetched fresh from ESI.
- Adds 14 tools for three ESI tags new since the last sweep. Military Campaigns: `list_military_campaigns`, `get_military_campaign`, `list_military_campaign_objectives`, `get_military_campaign_objective`, `list_character_military_campaign_objectives`, `get_character_military_campaign_objective_participation`. Cosmetics: `list_character_skinr_licenses`, `list_character_skinr_component_licenses`, `get_skinr`. Paragon Hub: `list_paragon_hub_skinr_listings`, `list_character_paragon_hub_skinr_listings`, `list_paragon_hub_skinr_listings_for_alliance`, `list_paragon_hub_skinr_listings_for_corporation`, `list_paragon_hub_skinr_listings_for_character`. SKINR ship types, cosmetic slots, and components get SDE-resolved names.
- `add_character` now also requests `esi.activity.char:read` and `esi.cosmetic.char:read`, needed by the new character-scoped tools. Characters added before this version must be re-added to grant them; existing tools keep working without re-adding.
- `get_status`'s `vip` is now always present (ESI made it required); `players` widened to a 64-bit integer.
- When an ESI response can't be parsed, or an error carries no ESI error detail, the tool error now includes the start of the raw response (up to 512 bytes), so unexpected replies can be diagnosed.
- Targets ESI compatibility date 2026-08-18 (via `goesi-openapi` v0.0.42), up from 2026-07-21.

## 0.5.0
- `sde/` moves from a bbolt-backed cache seeded from FC's own SDE jsonl export to a directly
  SQL-queried SQLite dump published by fuzzwork.co.uk (`~/.neat/sde/eve.db`, replacing
  `~/.neat/sde/sde.db`, which is left in place and orphaned by this change). No tool-facing
  behavior change other than the three field regressions below — same 24 Universe tools remain
  SDE-backed via the same read-through cache.
- Three tool outputs now always come back absent (previously populated for at least some rows):
  `get_universe_region`'s `description`, `get_universe_station`'s `services`, and
  `list_universe_factions`' `isUnique`. None have a source column in the fuzzwork dump; a
  cache-miss ESI fallback still populates them fresh, only cache hits are affected.

## 0.4.0
- Adds SDE-resolved `*Name` fields (`RaceName`, `BloodlineName`, `FactionName`, `GroupName`)
  alongside the existing bare `*ID` fields across 8 non-Universe MCP files (alliance, character,
  corporation, corporation projects, faction warfare, incursions, killmails, sovereignty). Closes
  out the last of the ID kinds flagged in batch 1's own follow-up list. Names resolve from the
  local SDE cache only, same as batches 1-2's enrichment — no ESI calls are made on this path.
  Purely additive.

## 0.3.0
- Adds SDE-resolved location `*Name` fields (`SystemName`, `RegionName`, `ConstellationName`,
  `StationName`, `PlanetName`, `MoonName`, plus the index-aligned `*Names` list variants) alongside
  the existing bare `*ID` fields across 14 non-Universe MCP files (corporation, industry,
  killmails, market, planetary interaction, structures, sovereignty, fleets, and more). Names
  resolve from the local SDE cache only, same as batch 1's `type_id` enrichment — no ESI calls are
  made on this path. Purely additive.

## 0.2.0
- Adds SDE-resolved `*Name` fields (`TypeName`, `ShipTypeName`, etc.) alongside the existing bare
  `*ID` fields across 42 non-Universe MCP tools (assets, contracts, killmails, market, industry,
  planetary interaction, structures, and more). Names resolve from the local SDE cache only — no
  ESI calls are made on this path at all. Purely additive — no existing field was renamed, removed, or
  changed, and an unresolvable ID simply omits its `*Name` field rather than failing the call.

## 0.1.1
- No plugin-facing change; VERSION bump required by `versiongate` for CI/tooling fixes to
  `tools/versiongate` and `.github/workflows/version-gate.yml` (fail-closed on git errors,
  GITHUB_OUTPUT sanitization, wired the `go generate` no-diff guard into CI).

## 0.1.0
- Initial release: registers the `neat` MCP server (217 tools covering ESI + a local SDE cache) with Claude Code.
