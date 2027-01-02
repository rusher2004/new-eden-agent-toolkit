package commands_test

import (
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/rusher2004/new-eden-agent-toolkit/commands"
)

func TestOperations_ZeroDepsDoNotTouchSources(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	ops := commands.Catalog()

	var names []string
	for _, op := range ops {
		names = append(names, op.Name)
	}
	slices.Sort(names)
	want := []string{
		"add_character", "add_character_contacts", "calibrate_facility_profile", "check_build_skills", "check_material_stock", "compare_haul_hulls", "compare_trade_hubs", "create_character_fitting", "create_character_mail_label", "create_fleet_squad",
		"create_fleet_wing", "delete_character_fitting", "delete_character_mail", "delete_character_mail_label", "delete_facility_profile", "delete_fleet_squad",
		"delete_fleet_wing", "delete_haul_profile", "delete_hub_profile", "delete_route", "delete_structure", "describe_facility", "estimate_cyno", "estimate_invention", "estimate_job_cost", "estimate_reprocessing_yield", "estimate_research", "estimate_ship_hold", "find_owned_blueprints", "get_access_list", "get_alliance", "get_alliance_icons", "get_asset_locations", "get_asset_names",
		"get_calendar_event", "get_character", "get_character_affiliations", "get_character_attributes", "get_character_clones", "get_character_cspa_cost",
		"get_character_fatigue", "get_character_fleet", "get_character_freelance_job_participation", "get_character_fw_stats", "get_character_location",
		"get_character_mail", "get_character_mail_labels", "get_character_mercenary_den", "get_character_military_campaign_objective_participation",
		"get_character_online", "get_character_planet", "get_character_portrait", "get_character_roles", "get_character_ship", "get_corporation",
		"get_corporation_asset_locations", "get_corporation_asset_names", "get_corporation_divisions", "get_corporation_fw_stats", "get_corporation_icons",
		"get_corporation_members_limit", "get_corporation_mining_observer_detail", "get_corporation_project_contribution", "get_corporation_project_detail",
		"get_corporation_skyhook", "get_corporation_sovereignty_hub", "get_corporation_starbase", "get_dogma_attribute", "get_dogma_dynamic_item", "get_dogma_effect",
		"get_esi_changelog", "get_esi_name", "get_esi_status", "get_fleet", "get_freelance_job", "get_fw_character_leaderboards", "get_fw_corporation_leaderboards",
		"get_fw_leaderboards", "get_killmail", "get_logistics_overview", "get_market_group", "get_market_history", "get_mercenary_tactical_operation", "get_military_campaign",
		"get_military_campaign_objective", "get_planetary_schematic", "get_route", "get_skinr", "get_status", "get_universe_asteroid_belt", "get_universe_category",
		"get_universe_constellation", "get_universe_graphic", "get_universe_group", "get_universe_moon", "get_universe_planet", "get_universe_region",
		"get_universe_star", "get_universe_stargate", "get_universe_station", "get_universe_structure", "get_universe_system", "get_universe_type", "get_wallet_balance",
		"get_war", "invite_fleet_member", "kick_fleet_member", "list_access_lists", "list_alliance_contact_labels", "list_alliance_contacts",
		"list_alliance_corporations", "list_alliances", "list_assets", "list_calendar_event_attendees", "list_calendar_events", "list_character_agents_research",
		"list_character_blueprints", "list_character_capabilities", "list_character_contact_labels", "list_character_contacts", "list_character_contract_bids", "list_character_contract_items",
		"list_character_contracts", "list_character_corporation_history", "list_character_fittings", "list_character_freelance_jobs", "list_character_implants",
		"list_character_industry_jobs", "list_character_killmails_recent", "list_character_loyalty_points", "list_character_mail", "list_character_mail_lists",
		"list_character_market_order_history", "list_character_market_orders", "list_character_medals", "list_character_mercenary_dens",
		"list_character_military_campaign_objectives", "list_character_mining", "list_character_notification_contacts", "list_character_notifications",
		"list_character_paragon_hub_skinr_listings", "list_character_planets", "list_character_skill_queue", "list_character_skills",
		"list_character_skinr_component_licenses", "list_character_skinr_licenses", "list_character_standings", "list_character_titles", "list_character_wallet_journal",
		"list_character_wallet_transactions", "list_characters", "list_corporation_alliance_history", "list_corporation_assets", "list_corporation_blueprints",
		"list_corporation_contact_labels", "list_corporation_contacts", "list_corporation_container_logs", "list_corporation_contract_bids",
		"list_corporation_contract_items", "list_corporation_contracts", "list_corporation_customs_offices", "list_corporation_facilities",
		"list_corporation_freelance_job_participants", "list_corporation_freelance_jobs", "list_corporation_industry_jobs", "list_corporation_killmails_recent",
		"list_corporation_market_order_history", "list_corporation_market_orders", "list_corporation_medals", "list_corporation_medals_issued",
		"list_corporation_member_titles", "list_corporation_member_tracking", "list_corporation_members", "list_corporation_mining_extractions",
		"list_corporation_mining_observers", "list_corporation_project_contributors", "list_corporation_projects", "list_corporation_roles",
		"list_corporation_roles_history", "list_corporation_shareholders", "list_corporation_skyhooks", "list_corporation_sovereignty_hubs", "list_corporation_standings",
		"list_corporation_starbases", "list_corporation_structures", "list_corporation_titles", "list_corporation_wallet_journal", "list_corporation_wallet_transactions",
		"list_corporation_wallets", "list_dogma_attributes", "list_dogma_effects", "list_esi_compatibility_dates", "list_facility_profiles", "list_fleet_members",
		"list_fleet_wings", "list_freelance_jobs", "list_fw_stats", "list_fw_systems", "list_fw_wars", "list_haul_profiles", "list_haul_ships", "list_hub_profiles", "list_incursions", "list_industry_facilities",
		"list_industry_systems", "list_insurance_prices", "list_jump_clones", "list_location_assets", "list_loyalty_store_offers", "list_market_groups", "list_market_orders", "list_market_prices",
		"list_market_types", "list_mercenary_tactical_operations", "list_military_campaign_objectives", "list_military_campaigns", "list_npc_corporations",
		"list_paragon_hub_skinr_listings", "list_paragon_hub_skinr_listings_for_alliance", "list_paragon_hub_skinr_listings_for_character",
		"list_paragon_hub_skinr_listings_for_corporation", "list_public_contract_bids", "list_public_contract_items", "list_public_contracts", "list_raidable_skyhooks", "list_routes",
		"list_scope_groups", "list_sovereignty_campaigns", "list_sovereignty_systems", "list_structure_market_orders", "list_structures", "list_universe_ancestries",
		"list_universe_bloodlines", "list_universe_categories", "list_universe_constellations", "list_universe_factions", "list_universe_graphics",
		"list_universe_groups", "list_universe_races", "list_universe_regions", "list_universe_structures", "list_universe_system_jumps", "list_universe_system_kills",
		"list_universe_systems", "list_universe_types", "list_war_killmails", "list_wars", "move_fleet_member", "open_contract_window", "open_information_window",
		"open_market_details_window", "open_new_mail_window", "plan_build", "plan_haul", "plan_jump_route", "quote_market_purchase", "remove_character", "remove_character_contacts", "rename_fleet_squad",
		"rename_fleet_wing", "resolve_universe_ids", "resolve_universe_names", "respond_calendar_event", "save_facility_profile", "save_haul_profile", "save_hub_profile", "save_route", "save_structure", "search_character",
		"send_character_mail", "set_autopilot_waypoint", "solve_ore_mix", "update_character_contacts", "update_character_details", "update_character_mail", "update_fleet",
		"validate_trade_hub",
	}
	if !slices.Equal(names, want) {
		t.Errorf("operation names = %v, want %v", names, want)
	}
	entries, err := os.ReadDir(home)
	if err != nil {
		t.Fatalf("read HOME: %v", err)
	}
	if len(entries) != 0 {
		t.Errorf("building the operations created %d entries under HOME (first %q), want none", len(entries), entries[0].Name())
	}
}

// TestOperationTypesHaveNoESIModels keeps ESI's generated models out of every
// operation's input and output, so the contract adapters see never depends on
// goesi-openapi.
func TestOperationTypesHaveNoESIModels(t *testing.T) {
	for _, op := range commands.Catalog() {
		for _, rt := range []reflect.Type{op.InputType, op.OutputType} {
			if bad := esiModelIn(rt, map[reflect.Type]bool{}); bad != nil {
				t.Errorf("%s: %v contains ESI model %v (%s)", op.Name, rt, bad, bad.PkgPath())
			}
		}
	}
}

// esiModelIn returns the first type reachable from rt whose package is
// goesi-openapi, or nil.
func esiModelIn(rt reflect.Type, seen map[reflect.Type]bool) reflect.Type {
	if rt == nil || seen[rt] {
		return nil
	}
	seen[rt] = true
	if strings.Contains(rt.PkgPath(), "goesi-openapi") {
		return rt
	}
	switch rt.Kind() {
	case reflect.Pointer, reflect.Slice, reflect.Array:
		return esiModelIn(rt.Elem(), seen)
	case reflect.Map:
		if bad := esiModelIn(rt.Key(), seen); bad != nil {
			return bad
		}
		return esiModelIn(rt.Elem(), seen)
	case reflect.Struct:
		for field := range rt.Fields() {
			if bad := esiModelIn(field.Type, seen); bad != nil {
				return bad
			}
		}
	}
	return nil
}
