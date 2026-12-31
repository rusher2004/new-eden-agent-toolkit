package cli

// Command is one operation's place in the CLI.
type Command struct {
	// Path is one or more groups, then the leaf.
	Path []string
	// Owner is the input field (its JSON name) that selects this operation
	// when several share Path; at most one of them leaves it empty and runs
	// when no owner is given. characterId gives way to any other owner given
	// with it, being then the acting character.
	Owner string
	// Flags renames flags, field (its JSON name) to flag name (kebab-case,
	// without dashes), where the derived name isn't wanted. Help, errors and
	// text placeholders all show the renamed flag; --json keeps the field
	// names.
	Flags map[string]string
}

// Table names the CLI's commands: each operation's command path and each
// group's help. Build takes one, so tests can build their own without
// touching the real table.
type Table struct {
	// Commands links each operation name to its command. Build fails for a
	// described operation with no entry here, or when two operations share a
	// path and an Owner.
	Commands map[string]Command
	// Groups is each group's one-line help, keyed by its path joined with
	// spaces ("loyalty", or "market hub" for a nested group). Build fails for
	// a group in a Command's Path with no entry here.
	Groups map[string]string
}

// DefaultTable returns the CLI's real command table, the only place command
// naming lives. Each call returns fresh maps.
func DefaultTable() Table {
	return Table{
		Commands: map[string]Command{
			"get_access_list":   {Path: []string{"access-list", "get"}},
			"list_access_lists": {Path: []string{"access-list", "list"}},

			"get_alliance":               {Path: []string{"alliance", "get"}},
			"get_alliance_icons":         {Path: []string{"alliance", "icons"}},
			"list_alliance_corporations": {Path: []string{"alliance", "corporations"}},
			"list_alliances":             {Path: []string{"alliance", "list"}},

			"add_character":                        {Path: []string{"character", "add"}},
			"get_character":                        {Path: []string{"character", "get"}},
			"get_character_affiliations":           {Path: []string{"character", "affiliations", "lookup"}},
			"get_character_portrait":               {Path: []string{"character", "portrait"}},
			"get_character_roles":                  {Path: []string{"character", "roles"}},
			"list_character_agents_research":       {Path: []string{"character", "agents-research"}},
			"list_character_corporation_history":   {Path: []string{"character", "corporation-history"}},
			"list_character_medals":                {Path: []string{"character", "medals"}},
			"list_character_notification_contacts": {Path: []string{"character", "contact-notifications"}},
			"list_character_notifications":         {Path: []string{"character", "notifications"}},
			"list_character_standings":             {Path: []string{"character", "standings"}},
			"list_character_titles":                {Path: []string{"character", "titles"}},
			"list_characters":                      {Path: []string{"character", "list"}},
			"list_scope_groups":                    {Path: []string{"character", "scope-groups"}},
			"remove_character":                     {Path: []string{"character", "remove"}},
			"update_character_details":             {Path: []string{"character", "update"}},

			"list_character_contract_bids":    {Path: []string{"contract", "bids"}, Owner: "characterId"},
			"list_character_contract_items":   {Path: []string{"contract", "items"}, Owner: "characterId"},
			"list_character_contracts":        {Path: []string{"contract", "list"}, Owner: "characterId"},
			"list_corporation_contract_bids":  {Path: []string{"contract", "bids"}, Owner: "corporationId"},
			"list_corporation_contract_items": {Path: []string{"contract", "items"}, Owner: "corporationId"},
			"list_corporation_contracts":      {Path: []string{"contract", "list"}, Owner: "corporationId"},
			"list_public_contract_bids":       {Path: []string{"contract", "public", "bids"}},
			"list_public_contract_items":      {Path: []string{"contract", "public", "items"}},
			"list_public_contracts":           {Path: []string{"contract", "public", "list"}},

			"get_corporation":                   {Path: []string{"corporation", "get"}},
			"get_corporation_divisions":         {Path: []string{"corporation", "divisions"}},
			"get_corporation_icons":             {Path: []string{"corporation", "icons"}},
			"get_corporation_members_limit":     {Path: []string{"corporation", "members-limit"}},
			"list_corporation_alliance_history": {Path: []string{"corporation", "alliance-history"}},
			"list_corporation_facilities":       {Path: []string{"corporation", "facilities"}},
			"list_corporation_medals":           {Path: []string{"corporation", "medals"}},
			"list_corporation_medals_issued":    {Path: []string{"corporation", "medals-issued"}},
			"list_corporation_member_titles":    {Path: []string{"corporation", "member-titles"}},
			"list_corporation_member_tracking":  {Path: []string{"corporation", "member-tracking"}},
			"list_corporation_members":          {Path: []string{"corporation", "members"}},
			"list_corporation_roles":            {Path: []string{"corporation", "roles"}},
			"list_corporation_roles_history":    {Path: []string{"corporation", "roles-history"}},
			"list_corporation_shareholders":     {Path: []string{"corporation", "shareholders"}},
			"list_corporation_standings":        {Path: []string{"corporation", "standings"}},
			"list_corporation_titles":           {Path: []string{"corporation", "titles"}},
			"list_npc_corporations":             {Path: []string{"corporation", "npc", "list"}},

			"list_character_contacts":         {Path: []string{"contact", "list"}, Owner: "characterId"},
			"list_corporation_contacts":       {Path: []string{"contact", "list"}, Owner: "corporationId"},
			"list_alliance_contacts":          {Path: []string{"contact", "list"}, Owner: "allianceId"},
			"list_character_contact_labels":   {Path: []string{"contact", "labels"}, Owner: "characterId"},
			"list_corporation_contact_labels": {Path: []string{"contact", "labels"}, Owner: "corporationId"},
			"list_alliance_contact_labels":    {Path: []string{"contact", "labels"}, Owner: "allianceId"},
			"add_character_contacts":          {Path: []string{"contact", "add"}},
			"update_character_contacts":       {Path: []string{"contact", "update"}},
			"remove_character_contacts":       {Path: []string{"contact", "remove"}},

			"list_character_fittings":  {Path: []string{"fitting", "list"}},
			"create_character_fitting": {Path: []string{"fitting", "create"}},
			"delete_character_fitting": {Path: []string{"fitting", "delete"}},

			"list_incursions": {Path: []string{"incursion", "list"}},

			"list_insurance_prices": {Path: []string{"insurance", "prices"}},

			"get_killmail":                      {Path: []string{"killmail", "get"}},
			"list_character_killmails_recent":   {Path: []string{"killmail", "list"}, Owner: "characterId"},
			"list_corporation_killmails_recent": {Path: []string{"killmail", "list"}, Owner: "corporationId"},

			"list_character_market_orders":          {Path: []string{"market", "orders"}, Owner: "characterId"},
			"list_corporation_market_orders":        {Path: []string{"market", "orders"}, Owner: "corporationId"},
			"list_market_orders":                    {Path: []string{"market", "orders"}, Owner: "regionId"},
			"list_character_market_order_history":   {Path: []string{"market", "order-history"}, Owner: "characterId"},
			"list_corporation_market_order_history": {Path: []string{"market", "order-history"}, Owner: "corporationId"},
			"list_structure_market_orders":          {Path: []string{"market", "structure"}},
			"get_market_history":                    {Path: []string{"market", "history"}},
			"list_market_prices":                    {Path: []string{"market", "prices"}},
			"list_market_groups":                    {Path: []string{"market", "groups"}},
			"get_market_group":                      {Path: []string{"market", "group"}},
			"list_market_types":                     {Path: []string{"market", "types"}},
			"quote_market_purchase":                 {Path: []string{"market", "quote"}},
			"compare_trade_hubs":                    {Path: []string{"market", "hub", "compare"}},
			"delete_hub_profile":                    {Path: []string{"market", "hub", "delete"}},
			"list_hub_profiles":                     {Path: []string{"market", "hub", "list"}},
			"save_hub_profile":                      {Path: []string{"market", "hub", "save"}},
			"validate_trade_hub":                    {Path: []string{"market", "hub", "validate"}},
			"list_character_loyalty_points":         {Path: []string{"loyalty", "points"}},
			"list_loyalty_store_offers":             {Path: []string{"loyalty", "store-offers"}},

			"get_character_mercenary_den":        {Path: []string{"mercenary-den", "get"}},
			"get_mercenary_tactical_operation":   {Path: []string{"mercenary-den", "operation"}},
			"list_character_mercenary_dens":      {Path: []string{"mercenary-den", "list"}},
			"list_mercenary_tactical_operations": {Path: []string{"mercenary-den", "operations"}},

			"get_corporation_skyhook":           {Path: []string{"structure", "skyhook"}},
			"get_corporation_sovereignty_hub":   {Path: []string{"structure", "sovereignty-hub"}},
			"get_corporation_starbase":          {Path: []string{"structure", "starbase"}},
			"list_corporation_skyhooks":         {Path: []string{"structure", "skyhooks"}},
			"list_corporation_sovereignty_hubs": {Path: []string{"structure", "sovereignty-hubs"}},
			"list_corporation_starbases":        {Path: []string{"structure", "starbases"}},
			"list_corporation_structures":       {Path: []string{"structure", "list"}},
			"list_raidable_skyhooks":            {Path: []string{"structure", "raidable-skyhooks"}},
			"get_universe_structure":            {Path: []string{"structure", "get"}},
			"list_universe_structures":          {Path: []string{"structure", "public"}},
			"delete_structure":                  {Path: []string{"structure", "saved", "delete"}},
			"list_structures":                   {Path: []string{"structure", "saved", "list"}},
			"save_structure":                    {Path: []string{"structure", "saved", "save"}},

			"get_character_planet":             {Path: []string{"planet", "get"}},
			"get_planetary_schematic":          {Path: []string{"planet", "schematic"}},
			"list_character_planets":           {Path: []string{"planet", "list"}},
			"list_corporation_customs_offices": {Path: []string{"planet", "customs-offices"}},

			"get_corporation_project_contribution":  {Path: []string{"project", "contribution"}},
			"get_corporation_project_detail":        {Path: []string{"project", "get"}},
			"list_corporation_project_contributors": {Path: []string{"project", "contributors"}},
			"list_corporation_projects":             {Path: []string{"project", "list"}},

			"search_character": {Path: []string{"search", "find"}},

			"get_character_clones":    {Path: []string{"clone", "list"}},
			"list_character_implants": {Path: []string{"clone", "implants"}},

			"get_character_fatigue":  {Path: []string{"location", "fatigue"}},
			"get_character_location": {Path: []string{"location", "get"}},
			"get_character_online":   {Path: []string{"location", "online"}},
			"get_character_ship":     {Path: []string{"location", "ship"}},

			"get_wallet_balance":                   {Path: []string{"wallet", "balance"}, Owner: "characterId"},
			"list_character_wallet_journal":        {Path: []string{"wallet", "journal"}, Owner: "characterId"},
			"list_character_wallet_transactions":   {Path: []string{"wallet", "transactions"}, Owner: "characterId"},
			"list_corporation_wallet_journal":      {Path: []string{"wallet", "journal"}, Owner: "corporationId"},
			"list_corporation_wallet_transactions": {Path: []string{"wallet", "transactions"}, Owner: "corporationId"},
			"list_corporation_wallets":             {Path: []string{"wallet", "balance"}, Owner: "corporationId"},

			"list_assets":                     {Path: []string{"asset", "list"}, Owner: "characterId"},
			"list_corporation_assets":         {Path: []string{"asset", "list"}, Owner: "corporationId"},
			"get_asset_locations":             {Path: []string{"asset", "locations", "lookup"}, Owner: "characterId"},
			"get_corporation_asset_locations": {Path: []string{"asset", "locations", "lookup"}, Owner: "corporationId"},
			"get_asset_names":                 {Path: []string{"asset", "names", "lookup"}, Owner: "characterId"},
			"get_corporation_asset_names":     {Path: []string{"asset", "names", "lookup"}, Owner: "corporationId"},
			"list_corporation_container_logs": {Path: []string{"asset", "container-logs"}},

			"get_character_attributes":   {Path: []string{"skill", "attributes"}},
			"list_character_skill_queue": {Path: []string{"skill", "queue"}},
			"list_character_skills":      {Path: []string{"skill", "list"}},

			"list_dogma_attributes":  {Path: []string{"dogma", "attribute", "list"}},
			"get_dogma_attribute":    {Path: []string{"dogma", "attribute", "get"}},
			"list_dogma_effects":     {Path: []string{"dogma", "effect", "list"}},
			"get_dogma_effect":       {Path: []string{"dogma", "effect", "get"}},
			"get_dogma_dynamic_item": {Path: []string{"dogma", "dynamic-item", "get"}},

			"get_status":                   {Path: []string{"server", "status"}},
			"get_esi_status":               {Path: []string{"server", "esi", "status"}},
			"get_esi_changelog":            {Path: []string{"server", "esi", "changelog"}},
			"get_esi_name":                 {Path: []string{"server", "esi", "name"}},
			"list_esi_compatibility_dates": {Path: []string{"server", "esi", "compatibility-dates"}},

			"list_wars":          {Path: []string{"war", "list"}},
			"get_war":            {Path: []string{"war", "get"}},
			"list_war_killmails": {Path: []string{"war", "killmails"}},

			"get_character_fw_stats":          {Path: []string{"faction-warfare", "stats"}, Owner: "characterId"},
			"get_corporation_fw_stats":        {Path: []string{"faction-warfare", "stats"}, Owner: "corporationId"},
			"list_fw_stats":                   {Path: []string{"faction-warfare", "faction-stats"}},
			"get_fw_leaderboards":             {Path: []string{"faction-warfare", "leaderboard", "factions"}},
			"get_fw_character_leaderboards":   {Path: []string{"faction-warfare", "leaderboard", "characters"}},
			"get_fw_corporation_leaderboards": {Path: []string{"faction-warfare", "leaderboard", "corporations"}},
			"list_fw_systems":                 {Path: []string{"faction-warfare", "systems"}},
			"list_fw_wars":                    {Path: []string{"faction-warfare", "wars"}},

			"list_military_campaigns":                                 {Path: []string{"military-campaign", "list"}},
			"get_military_campaign":                                   {Path: []string{"military-campaign", "get"}},
			"list_military_campaign_objectives":                       {Path: []string{"military-campaign", "objectives"}, Owner: "campaignId"},
			"list_character_military_campaign_objectives":             {Path: []string{"military-campaign", "objectives"}, Owner: "characterId"},
			"get_military_campaign_objective":                         {Path: []string{"military-campaign", "objective"}},
			"get_character_military_campaign_objective_participation": {Path: []string{"military-campaign", "participation"}},

			"list_freelance_jobs":                         {Path: []string{"freelance-job", "find"}},
			"list_character_freelance_jobs":               {Path: []string{"freelance-job", "list"}, Owner: "characterId"},
			"list_corporation_freelance_jobs":             {Path: []string{"freelance-job", "list"}, Owner: "corporationId"},
			"get_freelance_job":                           {Path: []string{"freelance-job", "get"}},
			"get_character_freelance_job_participation":   {Path: []string{"freelance-job", "participation"}},
			"list_corporation_freelance_job_participants": {Path: []string{"freelance-job", "participants"}},

			"list_character_skinr_licenses":           {Path: []string{"skinr", "licenses"}},
			"list_character_skinr_component_licenses": {Path: []string{"skinr", "component-licenses"}},
			"get_skinr":                                       {Path: []string{"skinr", "get"}},
			"list_paragon_hub_skinr_listings":                 {Path: []string{"skinr", "public-listings"}},
			"list_character_paragon_hub_skinr_listings":       {Path: []string{"skinr", "posted-listings"}},
			"list_paragon_hub_skinr_listings_for_character":   {Path: []string{"skinr", "listings"}, Owner: "characterId"},
			"list_paragon_hub_skinr_listings_for_corporation": {Path: []string{"skinr", "listings"}, Owner: "corporationId"},
			"list_paragon_hub_skinr_listings_for_alliance":    {Path: []string{"skinr", "listings"}, Owner: "allianceId"},

			"list_sovereignty_campaigns": {Path: []string{"sovereignty", "campaigns"}},
			"list_sovereignty_systems":   {Path: []string{"sovereignty", "systems"}},

			"get_universe_asteroid_belt":   {Path: []string{"universe", "asteroid-belt", "get"}},
			"get_universe_constellation":   {Path: []string{"universe", "constellation", "get"}},
			"get_universe_moon":            {Path: []string{"universe", "moon", "get"}},
			"get_universe_planet":          {Path: []string{"universe", "planet", "get"}},
			"get_universe_region":          {Path: []string{"universe", "region", "get"}},
			"get_universe_stargate":        {Path: []string{"universe", "stargate", "get"}},
			"get_universe_star":            {Path: []string{"universe", "star", "get"}},
			"get_universe_station":         {Path: []string{"universe", "station", "get"}},
			"get_universe_system":          {Path: []string{"universe", "system", "get"}},
			"list_universe_constellations": {Path: []string{"universe", "constellation", "list"}},
			"list_universe_regions":        {Path: []string{"universe", "region", "list"}},
			"list_universe_systems":        {Path: []string{"universe", "system", "list"}},
			"get_universe_category":        {Path: []string{"universe", "category", "get"}},
			"get_universe_graphic":         {Path: []string{"universe", "graphic", "get"}},
			"get_universe_group":           {Path: []string{"universe", "group", "get"}},
			"get_universe_type":            {Path: []string{"universe", "type", "get"}},
			"list_universe_ancestries":     {Path: []string{"universe", "ancestry", "list"}},
			"list_universe_bloodlines":     {Path: []string{"universe", "bloodline", "list"}},
			"list_universe_categories":     {Path: []string{"universe", "category", "list"}},
			"list_universe_factions":       {Path: []string{"universe", "faction", "list"}},
			"list_universe_graphics":       {Path: []string{"universe", "graphic", "list"}},
			"list_universe_groups":         {Path: []string{"universe", "group", "list"}},
			"list_universe_races":          {Path: []string{"universe", "race", "list"}},
			"list_universe_system_jumps":   {Path: []string{"universe", "system", "jumps"}},
			"list_universe_system_kills":   {Path: []string{"universe", "system", "kills"}},
			"list_universe_types":          {Path: []string{"universe", "type", "list"}},
			"resolve_universe_ids":         {Path: []string{"universe", "ids", "resolve"}},
			"resolve_universe_names":       {Path: []string{"universe", "names", "resolve"}},
		},
		Groups: map[string]string{
			"access-list":                 "a character's access lists and who each one lets in",
			"alliance":                    "every alliance, one alliance's details, its corporations and its icons",
			"asset":                       "a character's or corporation's assets, where items sit, their custom names and container access logs",
			"asset locations":             "where in space items are",
			"asset names":                 "the custom names players gave their items",
			"character":                   "log characters in and out; their details, roles, titles, medals, standings and notifications",
			"character affiliations":      "which corporation, alliance and faction characters are in",
			"clone":                       "a character's jump clones and the implants in its current clone",
			"contact":                     "a character's, corporation's or alliance's contacts and labels, and changing a character's contacts",
			"contract":                    "a character's or corporation's contracts, their items and bids, and public contracts",
			"contract public":             "the public contracts in a region, their items and bids",
			"corporation":                 "a corporation's details, members, roles, titles, medals, standings, divisions, shareholders and facilities",
			"corporation npc":             "NPC corporations",
			"dogma":                       "the dogma attributes and effects that define what items do, and one mutated item's stats",
			"dogma attribute":             "dogma attributes",
			"dogma dynamic-item":          "mutated (abyssal) items",
			"dogma effect":                "dogma effects",
			"faction-warfare":             "faction warfare: a character's or corporation's stats, every faction's stats, the leaderboards, system occupation and wars",
			"faction-warfare leaderboard": "the top factions, pilots and corporations by kills and victory points",
			"fitting":                     "a character's saved ship fittings, saving a new one and deleting one",
			"freelance-job":               "freelance jobs: browsing the public board, one job's details, a character's or corporation's jobs and who took part",
			"incursion":                   "the incursions currently active",
			"insurance":                   "insurance prices for every insurable ship",
			"killmail":                    "recent killmails of a character or corporation, and one killmail's details",
			"location":                    "where a character is, whether it is online, its ship and its jump fatigue",
			"loyalty":                     "loyalty point balances and loyalty stores",
			"military-campaign":           "military campaigns, their objectives and one character's contribution to each",
			"market":                      "live market orders of a region or a structure, a character's or corporation's own orders, price history, ESI's price list, the market groups, pricing a shopping list and the trade hubs you use",
			"market hub":                  "the trade hubs you buy and sell at: saving and deleting them, measuring how well stocked one is, and ranking them for a shopping list",
			"mercenary-den":               "a character's mercenary dens and their tactical operations",
			"planet":                      "a character's Planetary Interaction colonies, a corporation's customs offices and PI schematics",
			"project":                     "a corporation's projects, their details, contributors and one character's contribution",
			"search":                      "find characters, corporations, systems, items and more by name",
			"server":                      "whether the game server is up and how many pilots are online, and ESI's own status, changelog, names and compatibility dates",
			"server esi":                  "ESI's own status, changelog, names and compatibility dates",
			"skinr":                       "SKINRs (ship skins): a character's licenses, one SKINR's design and the Paragon Hub listings",
			"skill":                       "a character's trained skills, neural attributes and skill training queue",
			"sovereignty":                 "active sovereignty campaigns and every system's sovereignty claim",
			"structure":                   "a corporation's structures, starbases, skyhooks and sovereignty hubs, the skyhooks open to raiding, public player structures, and the stations and structures you work from",
			"structure saved":             "the stations and structures you work from: what you use them for, their clone bays and who can dock",
			"universe":                    "lookups over New Eden's static data: regions, constellations, systems, stations, stargates, moons, planets, stars and asteroid belts; item categories, groups and types, graphics, ancestries, bloodlines, races and factions; system activity; and resolving names and IDs",
			"universe asteroid-belt":      "asteroid belts",
			"universe constellation":      "constellations",
			"universe moon":               "moons",
			"universe planet":             "planets (celestial bodies, not a character's colonies)",
			"universe region":             "regions",
			"universe stargate":           "stargates",
			"universe star":               "stars",
			"universe station":            "NPC stations",
			"universe ancestry":           "character ancestries",
			"universe bloodline":          "character bloodlines",
			"universe category":           "item categories",
			"universe faction":            "NPC factions",
			"universe graphic":            "graphics",
			"universe group":              "item groups",
			"universe ids":                "resolve names to IDs",
			"universe names":              "resolve IDs to names",
			"universe race":               "character races",
			"universe system":             "solar systems, and ship jump and kill activity per system over the last hour",
			"universe type":               "item types",
			"war":                         "wars: their IDs, one war's parties and dates, and its killmails",
			"wallet":                      "a character's or corporation's wallet balance, journal and market transactions",
		},
	}
}
