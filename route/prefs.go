package route

import (
	"context"
	"errors"
	"fmt"
	"strings"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"

	"github.com/rusher2004/new-eden-agent-toolkit/character"
	"github.com/rusher2004/new-eden-agent-toolkit/config"
	"github.com/rusher2004/new-eden-agent-toolkit/contact"
	"github.com/rusher2004/new-eden-agent-toolkit/esi"
	"github.com/rusher2004/new-eden-agent-toolkit/nav"
	"github.com/rusher2004/new-eden-agent-toolkit/operation"
	"github.com/rusher2004/new-eden-agent-toolkit/universe"
)

// RoutePrefsInput is a pilot's routing preferences as a caller gives them:
// systems, constellations and regions by name.
type RoutePrefsInput struct {
	AvoidSystems         []string `json:"avoidSystems,omitempty" jsonschema:"system names to never stop in or pass through"`
	AvoidConstellations  []string `json:"avoidConstellations,omitempty"`
	AvoidRegions         []string `json:"avoidRegions,omitempty"`
	AvoidAlliances       []int64  `json:"avoidAlliances,omitempty" jsonschema:"alliance IDs whose sovereignty to avoid"`
	AvoidBadStanding     bool     `json:"avoidBadStanding,omitempty" jsonschema:"avoid sovereignty of alliances the pilot, corp or alliance set below zero"`
	PreferAlliances      []int64  `json:"preferAlliances,omitempty" jsonschema:"alliance IDs whose sovereignty to prefer"`
	Midpoints            []string `json:"midpoints,omitempty" jsonschema:"systems where the pilot has docking, a cyno alt or a friendly POS"`
	MidpointsRequired    bool     `json:"midpointsRequired,omitempty" jsonschema:"only land on these midpoints"`
	PreferStationSystems bool     `json:"preferStationSystems,omitempty"`
	AvoidIncursions      bool     `json:"avoidIncursions,omitempty"`
	Optimize             string   `json:"optimize,omitempty" jsonschema:"fuel (default), jumps or fatigue"`
	MaxGates             *int     `json:"maxGates,omitempty" jsonschema:"the most gates the route may take: 0 means no gates at all; omit for no limit"`
	MaxRecentKills       int      `json:"maxRecentKills,omitempty" jsonschema:"skip gate systems with more ship and pod kills than this in the last hour"`
}

// ResolvePrefs turns the preferences a caller gives by name into the IDs they
// are saved and planned with.
func (r *Routing) ResolvePrefs(ctx context.Context, in RoutePrefsInput) (config.RoutePrefs, error) {
	out := config.RoutePrefs{AvoidAlliances: in.AvoidAlliances, AvoidBadStanding: in.AvoidBadStanding, PreferAlliances: in.PreferAlliances,
		MidpointsRequired: in.MidpointsRequired, PreferStationSystems: in.PreferStationSystems, AvoidIncursions: in.AvoidIncursions,
		Optimize: in.Optimize, MaxGates: in.MaxGates, MaxRecentKills: in.MaxRecentKills}
	switch in.Optimize {
	case "", nav.OptimizeFuel, nav.OptimizeJumps, nav.OptimizeFatigue:
	default:
		return out, operation.BadInput(fmt.Errorf("optimize must be fuel, jumps or fatigue, not %q", in.Optimize))
	}
	if in.MaxGates != nil && *in.MaxGates < 0 {
		return out, operation.BadInput(fmt.Errorf("maxGates must be 0 (no gates) or more, or omitted for no limit, not %d", *in.MaxGates))
	}
	var err error
	if out.AvoidSystems, err = r.SystemIDs(ctx, in.AvoidSystems); err != nil {
		return out, err
	}
	if out.Midpoints, err = r.SystemIDs(ctx, in.Midpoints); err != nil {
		return out, err
	}
	cons, regs := map[string]int64{}, map[string]int64{}
	for _, s := range r.systems {
		cons[strings.ToLower(s.ConstellationName)] = s.ConstellationID
		regs[strings.ToLower(s.RegionName)] = s.RegionID
	}
	for _, n := range in.AvoidConstellations {
		id, ok := cons[strings.ToLower(n)]
		if !ok {
			return out, operation.BadInput(fmt.Errorf("unknown constellation %q", n))
		}
		out.AvoidConstellations = append(out.AvoidConstellations, id)
	}
	for _, n := range in.AvoidRegions {
		id, ok := regs[strings.ToLower(n)]
		if !ok {
			return out, operation.BadInput(fmt.Errorf("unknown region %q", n))
		}
		out.AvoidRegions = append(out.AvoidRegions, id)
	}
	return out, nil
}

// routePrefs resolves saved preferences into system sets, fetching
// sovereignty, contacts, incursions and recent kills only when needed.
func routePrefs(ctx context.Context, src Sources, pilotID int32, prefs config.RoutePrefs) (nav.RoutePrefs, []string, error) {
	set := func(ids []int64) map[int64]bool {
		m := map[int64]bool{}
		for _, id := range ids {
			m[id] = true
		}
		return m
	}
	out := nav.RoutePrefs{
		AvoidSystems: set(prefs.AvoidSystems), AvoidConstellations: set(prefs.AvoidConstellations), AvoidRegions: set(prefs.AvoidRegions),
		Midpoints: set(prefs.Midpoints), MidpointsRequired: prefs.MidpointsRequired, PreferStationSystems: prefs.PreferStationSystems,
		AvoidIncursions: prefs.AvoidIncursions, Optimize: prefs.Optimize, MaxGates: prefs.MaxGates, MaxRecentKills: prefs.MaxRecentKills,
		AvoidSovSystems: map[int64]bool{}, PreferSovSystems: map[int64]bool{},
	}
	var notes []string
	avoidAlliances := set(prefs.AvoidAlliances)
	preferAlliances := set(prefs.PreferAlliances)
	if prefs.AvoidBadStanding {
		hostile, err := src.BadStanding(ctx, pilotID)
		if err != nil {
			notes = append(notes, "couldn't read every contact list, so some bad-standing sovereignty may not be avoided: "+operation.ErrorText(err, operation.NamesFrom(ctx)))
		}
		for id := range hostile {
			avoidAlliances[id] = true
		}
	}
	if len(avoidAlliances) > 0 || len(preferAlliances) > 0 {
		sov, err := src.Public.SovereigntySystems(ctx)
		if err != nil {
			return out, notes, fmt.Errorf("sovereignty map: %w", err)
		}
		for _, s := range sov {
			if s.Claim.Alliance == nil || s.Claim.Alliance.Alliance == nil {
				continue
			}
			a := s.Claim.Alliance.Alliance.AllianceId
			if avoidAlliances[a] {
				out.AvoidSovSystems[s.SolarSystemId] = true
			}
			if preferAlliances[a] {
				out.PreferSovSystems[s.SolarSystemId] = true
			}
		}
	}
	if prefs.AvoidIncursions {
		inc, err := src.Public.Incursions(ctx)
		if err != nil {
			return out, notes, fmt.Errorf("incursions: %w", err)
		}
		out.IncursionSystems = map[int64]bool{}
		for _, i := range inc {
			for _, s := range i.InfestedSolarSystems {
				out.IncursionSystems[s] = true
			}
		}
	}
	kills, err := universe.ListSystemKills(ctx, src.Public)
	if err != nil {
		notes = append(notes, "recent kills unavailable: "+err.Error())
	} else {
		out.RecentKills = map[int64]int{}
		for _, k := range kills {
			out.RecentKills[k.SystemID] = int(k.ShipKills + k.PodKills)
		}
	}
	return out, notes, nil
}

// contactsESI is the ESI calls BadStandingAlliances reads a pilot's, their
// corporation's and their alliance's contacts with.
type contactsESI interface {
	CharacterContacts(ctx context.Context, page int32) ([]esiapi.CharactersCharacterIdContactsGetInner, int32, error)
	CorporationContacts(ctx context.Context, corporationID int64, page int32) ([]esiapi.CorporationsCorporationIdContactsGetInner, int32, error)
	AllianceContacts(ctx context.Context, allianceID int64, page int32) ([]esiapi.AlliancesAllianceIdContactsGetInner, int32, error)
}

// affiliationsESI is the public ESI call BadStandingAlliances finds the
// pilot's corporation and alliance with.
type affiliationsESI interface {
	CharacterAffiliations(ctx context.Context, characterIDs []int64) ([]esiapi.CharactersAffiliationPostInner, error)
}

// BadStandingAlliances returns alliances the pilot, their corporation or
// their alliance have set below zero standing. With an error it still returns
// those from the lists it could read.
func BadStandingAlliances[C contactsESI, P affiliationsESI](ctx context.Context, open func(ctx context.Context, characterID int32) (C, error), public P, pilotID int32) (map[int64]bool, error) {
	out := map[int64]bool{}
	add := func(cs []contact.Contact) {
		for _, c := range cs {
			if c.ContactType == "alliance" && c.Standing < 0 {
				out[c.ContactID] = true
			}
		}
	}
	client, err := open(ctx, pilotID)
	if err != nil {
		return out, fmt.Errorf("character contacts: %w", err)
	}
	mine, err := esi.AllPages(ctx, func(ctx context.Context, page int32) ([]contact.Contact, int32, error) {
		return contact.ListCharacter(ctx, client, page)
	})
	if err != nil {
		return out, fmt.Errorf("character contacts: %w", err)
	}
	add(mine)
	aff, err := character.Affiliations(ctx, public, []int64{int64(pilotID)})
	if err != nil {
		return out, fmt.Errorf("corporation and alliance contacts: %w", err)
	}
	if len(aff) == 0 {
		return out, fmt.Errorf("corporation and alliance contacts: ESI returned no affiliation for character %d", pilotID)
	}
	var errs []error
	corp, err := esi.AllPages(ctx, func(ctx context.Context, page int32) ([]contact.Contact, int32, error) {
		return contact.ListCorporation(ctx, client, aff[0].CorporationID, page)
	})
	if err != nil {
		errs = append(errs, fmt.Errorf("corporation contacts: %w", err))
	}
	add(corp)
	if aff[0].AllianceID != nil {
		al, err := esi.AllPages(ctx, func(ctx context.Context, page int32) ([]contact.Contact, int32, error) {
			return contact.ListAlliance(ctx, client, *aff[0].AllianceID, page)
		})
		if err != nil {
			errs = append(errs, fmt.Errorf("alliance contacts: %w", err))
		}
		add(al)
	}
	return out, errors.Join(errs...)
}
