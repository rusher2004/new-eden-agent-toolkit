package logistics

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/rusher2004/new-eden-agent-toolkit/character"
	"github.com/rusher2004/new-eden-agent-toolkit/clone"
	"github.com/rusher2004/new-eden-agent-toolkit/config"
	"github.com/rusher2004/new-eden-agent-toolkit/esi"
	"github.com/rusher2004/new-eden-agent-toolkit/location"
	"github.com/rusher2004/new-eden-agent-toolkit/nav"
	"github.com/rusher2004/new-eden-agent-toolkit/operation"
	"github.com/rusher2004/new-eden-agent-toolkit/ship"
	"github.com/rusher2004/new-eden-agent-toolkit/skill"
)

// --- get_logistics_overview ---

// GetLogisticsOverviewInput is get_logistics_overview's input.
type GetLogisticsOverviewInput struct {
	CharacterIDs []int32 `json:"characterIds,omitempty" jsonschema:"omit for every logged-in character"`
}

// OverviewLocation is where a character is.
type OverviewLocation struct {
	System          string `json:"system"`
	SecurityDisplay string `json:"securityDisplay"`
	SecurityColor   string `json:"securityColor"`
	DockedAt        string `json:"dockedAt,omitempty" jsonschema:"station or structure they're docked in; absent in space"`
	DockedAtID      int64  `json:"dockedAtId,omitempty"`
}

// OverviewShip is the ship a character is in.
type OverviewShip struct {
	Type   string `json:"type"`
	Name   string `json:"name"`
	ItemID int64  `json:"itemId"`
}

// OverviewClones is a character's clone jump readiness in brief.
type OverviewClones struct {
	CooldownReady bool                `json:"cooldownReady" jsonschema:"their clone jump cooldown has passed"`
	ReadyNow      bool                `json:"readyNow" jsonschema:"true only when the cooldown has passed and they're docked where a clone bay is known to be (jumpFromHere yes)"`
	JumpFromHere  *clone.JumpFromHere `json:"jumpFromHere,omitempty" jsonschema:"whether they can start a clone jump where they are now; absent when their location couldn't be read"`
	NextCloneJump *time.Time          `json:"nextCloneJump,omitempty"`
	JumpClonesAt  []string            `json:"jumpClonesAt" jsonschema:"where their jump clones are; {{op list_jump_clones}} has the implants"`
}

// OverviewFatigue is a character's jump fatigue.
type OverviewFatigue struct {
	Fatigued  bool       `json:"fatigued"`
	ExpiresAt *time.Time `json:"expiresAt,omitempty"`
	LastJump  *time.Time `json:"lastJump,omitempty"`
}

// OverviewCharacter is everything a logistics plan starts from, for one
// character. A part that couldn't be read is absent and named in Unread.
type OverviewCharacter struct {
	CharacterID   int32             `json:"characterId"`
	CharacterName string            `json:"characterName"`
	Account       string            `json:"account,omitempty" jsonschema:"the user's label for their EVE account; absent means unknown"`
	Online        *bool             `json:"online,omitempty"`
	Location      *OverviewLocation `json:"location,omitempty"`
	Ship          *OverviewShip     `json:"ship,omitempty"`
	Abilities     []string          `json:"abilities" jsonschema:"cynos, bridges and conduits they can use, with the hulls they can fly for each; {{op list_character_capabilities}} has the detail"`
	Hulls         []HullClass       `json:"hulls" jsonschema:"hauling, jump-capable and capital hulls they can fly"`
	Clones        *OverviewClones   `json:"clones,omitempty"`
	Fatigue       *OverviewFatigue  `json:"fatigue,omitempty"`
	Unread        []string          `json:"unread,omitempty" jsonschema:"parts ESI wouldn't give, and why; usually a scope group the character hasn't granted"`
}

// AccountGroup is the characters sharing one account label.
type AccountGroup struct {
	Account    string   `json:"account"`
	Characters []string `json:"characters"`
}

// GetLogisticsOverviewOutput is get_logistics_overview's result.
type GetLogisticsOverviewOutput struct {
	Characters []OverviewCharacter `json:"characters"`
	Accounts   []AccountGroup      `json:"accounts" jsonschema:"characters by account: characters in one account can't be online together"`
	Conflicts  []string            `json:"conflicts,omitempty" jsonschema:"account labels the game contradicts: two characters with the same label are online at once, so they can't share an account; a recent login is checked again after ESI's cache expires before it's flagged"`
	Warnings   []string            `json:"warnings,omitempty"`
}

// overviewReads is one character's ESI reads, fetched together.
type overviewReads struct {
	systemID, stationID, structureID int64
	locErr                           error
	openErr                          error // the client couldn't be opened, so no part was read
	shipItem                         int64
	shipName                         string
	shipType                         int64
	shipErr                          error
	online                           *esi.CharacterOnlineStatus
	onlineErr                        error
	clones                           clone.ListOutput
	clonesErr                        error
	fatigue                          location.FatigueOutput
	fatigueErr                       error
	skills                           []skill.CharacterSkill
	skillsErr                        error
}

// readOverview fetches one character's location, ship, online status,
// clones, fatigue and skills in parallel. These calls share no per-call state,
// so they're safe to run together. A client that can't be opened fails every
// read with the same error.
func (s *Service) readOverview(ctx context.Context, id int32) overviewReads {
	var r overviewReads
	client, err := s.open(ctx, id)
	if err != nil {
		r.openErr = err
		r.locErr, r.shipErr, r.onlineErr, r.clonesErr, r.fatigueErr, r.skillsErr = err, err, err, err, err, err
		return r
	}
	var wg sync.WaitGroup
	run := func(f func()) {
		wg.Go(f)
	}
	run(func() {
		var st, sr *int64
		r.systemID, st, sr, r.locErr = location.ReadLocation(ctx, client)
		if st != nil {
			r.stationID = *st
		}
		if sr != nil {
			r.structureID = *sr
		}
	})
	run(func() { r.shipItem, r.shipName, r.shipType, r.shipErr = location.ReadShip(ctx, client) })
	run(func() { r.online, r.onlineErr = location.ReadOnline(ctx, client) })
	run(func() { r.clones, r.clonesErr = clone.Read(ctx, client, id) })
	run(func() { r.fatigue, r.fatigueErr = location.ReadFatigue(ctx, client, id) })
	run(func() { r.skills, _, _, r.skillsErr = skill.ListCharacter(ctx, client) })
	wg.Wait()
	return r
}

// Overview returns what a logistics plan starts from, for each character: where
// they are and in what ship, what they can use and fly, their clones and their
// fatigue. A part ESI refuses is named in the character's Unread. When labels
// say two characters online at once share an account, it may wait for ESI's
// cache to expire and check them again.
func (s *Service) Overview(ctx context.Context, in GetLogisticsOverviewInput) (GetLogisticsOverviewOutput, error) {
	cfg, err := s.characters.Load()
	if err != nil {
		return GetLogisticsOverviewOutput{}, fmt.Errorf("load config: %w", err)
	}
	chars, err := character.Targets(cfg, in.CharacterIDs)
	if err != nil {
		return GetLogisticsOverviewOutput{}, err
	}
	call, systems := s.newCall(), s.openRouting()
	catalog, err := call.abilityCatalog(ctx)
	if err != nil {
		return GetLogisticsOverviewOutput{}, err
	}
	classTypes, err := s.sde.PublishedTypesInGroups(ctx, s.userAgent, ship.HullClassGroups)
	if err != nil {
		return GetLogisticsOverviewOutput{}, fmt.Errorf("hull classes: %w", err)
	}
	classHulls, err := call.hulls(ctx, classTypes)
	if err != nil {
		return GetLogisticsOverviewOutput{}, err
	}

	out := GetLogisticsOverviewOutput{Characters: []OverviewCharacter{}, Accounts: []AccountGroup{}, Warnings: character.AccountWarnings(ctx, cfg)}
	online := map[int32]*esi.CharacterOnlineStatus{} // characters reported online
	var allClones []clone.ListOutput
	for _, c := range chars {
		r := s.readOverview(ctx, c.ID)
		oc := OverviewCharacter{CharacterID: c.ID, CharacterName: c.Name, Account: c.Account, Abilities: []string{}, Hulls: []HullClass{}}
		if r.openErr != nil {
			oc.Unread = append(oc.Unread, fmt.Sprintf("everything (the ESI client couldn't be opened): %s", operation.ErrorText(r.openErr, operation.NamesFrom(ctx))))
		}
		unread := func(part string, err error) {
			if r.openErr != nil {
				return // already reported once above
			}
			oc.Unread = append(oc.Unread, fmt.Sprintf("%s: %s", part, operation.ErrorText(err, operation.NamesFrom(ctx))))
		}

		if r.onlineErr != nil {
			unread("online status", r.onlineErr)
		} else if r.online != nil {
			o := r.online.Online
			oc.Online = &o
			if o {
				online[c.ID] = r.online
			}
		}
		if r.locErr != nil {
			unread("location", r.locErr)
		} else {
			loc := &OverviewLocation{}
			if sys, err := systems.System(ctx, r.systemID); err != nil {
				loc.System = fmt.Sprintf("system %d", r.systemID)
				unread("location's system", err)
			} else {
				loc.System = sys.Name
				loc.SecurityDisplay, loc.SecurityColor = nav.SecurityLabel(sys.Security), nav.SecurityColor(sys.Security)
			}
			if id := max(r.stationID, r.structureID); id != 0 {
				loc.DockedAtID, loc.DockedAt = id, location.PlaceName(ctx, s.names, cfg, id)
			}
			oc.Location = loc
		}
		if r.shipErr != nil {
			unread("ship", r.shipErr)
		} else {
			oc.Ship = &OverviewShip{Type: call.typeName(ctx, r.shipType), Name: r.shipName, ItemID: r.shipItem}
		}
		skills := make(map[int64]int, len(r.skills))
		for _, sk := range r.skills {
			skills[sk.SkillID] = int(sk.ActiveSkillLevel)
		}
		if r.skillsErr != nil {
			unread("skills (so abilities and hulls are left out, and the clone cooldown assumes untrained Infomorph Synchronizing)", r.skillsErr)
		} else {
			for _, a := range nav.Abilities(skills, catalog) {
				if a.Can {
					oc.Abilities = append(oc.Abilities, fmt.Sprintf("%s %s: %s", a.Variant, a.Kind, strings.Join(a.Hulls, ", ")))
				}
			}
			oc.Hulls = flyableClasses(skills, classTypes, classHulls)
		}
		if r.clonesErr == nil {
			cl := &OverviewClones{CooldownReady: true, JumpClonesAt: []string{}}
			if r.clones.LastCloneJumpDate != nil {
				next := nav.NextCloneJump(*r.clones.LastCloneJumpDate, skills[nav.SkillInfomorphSynchronizing])
				cl.NextCloneJump, cl.CooldownReady = &next, !s.now().Before(next)
			}
			allClones = append(allClones, r.clones)
			for _, jc := range r.clones.JumpClones {
				cl.JumpClonesAt = append(cl.JumpClonesAt, location.PlaceName(ctx, s.names, cfg, jc.LocationID))
			}
			oc.Clones = cl
		}
		if r.clonesErr != nil {
			unread("clones", r.clonesErr)
		}
		if r.fatigueErr != nil {
			unread("jump fatigue", r.fatigueErr)
		} else {
			f := &OverviewFatigue{ExpiresAt: r.fatigue.JumpFatigueExpireDate, LastJump: r.fatigue.LastJumpDate}
			f.Fatigued = f.ExpiresAt != nil && s.now().Before(*f.ExpiresAt)
			oc.Fatigue = f
		}
		out.Characters = append(out.Characters, oc)
	}

	// Clone bays are judged once every character's jump clones are read,
	// since one character's clone proves a bay for all, including
	// characters that weren't asked about.
	others, warnings := clone.ReadOthers(ctx, s.open, cfg, chars)
	out.Warnings = append(out.Warnings, warnings...)
	proven := clone.ProvenBays(append(allClones, others...)...)
	for i := range out.Characters {
		oc := &out.Characters[i]
		if oc.Clones == nil || oc.Location == nil {
			continue
		}
		j := clone.CheckJumpFromHere(ctx, s.names, cfg, oc.Location.DockedAtID, proven)
		oc.Clones.JumpFromHere = &j
		oc.Clones.ReadyNow = oc.Clones.CooldownReady && j.Status == clone.JumpFromYes
	}

	// Accounts, and labels the game contradicts.
	byAccount := map[string][]config.Character{}
	var labels []string
	for _, c := range chars {
		if c.Account == "" {
			continue
		}
		if _, ok := byAccount[c.Account]; !ok {
			labels = append(labels, c.Account)
		}
		byAccount[c.Account] = append(byAccount[c.Account], c)
	}
	suspect := map[string][]config.Character{}
	for _, l := range labels {
		g := AccountGroup{Account: l}
		var on []config.Character
		for _, c := range byAccount[l] {
			g.Characters = append(g.Characters, c.Name)
			if online[c.ID] != nil {
				on = append(on, c)
			}
		}
		out.Accounts = append(out.Accounts, g)
		if len(on) > 1 {
			suspect[l] = on
		}
	}
	confirmed, recheckWarnings, err := s.confirmOnlineConflicts(ctx, suspect, online)
	if err != nil {
		return GetLogisticsOverviewOutput{}, err
	}
	out.Warnings = append(out.Warnings, recheckWarnings...)
	for _, l := range labels {
		if on := confirmed[l]; len(on) > 1 {
			sort.Strings(on)
			out.Conflicts = append(out.Conflicts, fmt.Sprintf("%s are all labelled %q but are online at the same time, so they aren't all on one account. Ask the user which account each is on and fix the labels with %s.", strings.Join(on, " and "), l, operation.NamesFrom(ctx).Op("update_character_details")))
		}
	}
	// A cancelled read isn't one the game refused: fail rather than return the rest
	// as if it were everything.
	if err := ctx.Err(); err != nil {
		return GetLogisticsOverviewOutput{}, fmt.Errorf("logistics overview: %w", err)
	}
	return out, nil
}

// onlineCacheWindow is how long ESI caches a character's online status
// (the Expires header on GET /characters/{id}/online is 60 seconds), plus
// a few seconds' margin. A character who logged off within it can still
// read as online, so two characters on one account can both look online
// right after a switch.
const onlineCacheWindow = 65 * time.Second

// wait waits for d, or until ctx is done, which is its error.
func wait(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// confirmOnlineConflicts returns, for each account label, the names of its
// characters that really are online together, leaving out labels with
// fewer than two. A suspected conflict whose newest login is older than
// onlineCacheWindow stands: every cached status was read after that login,
// so the characters were online at once. A newer one may be a character
// switch the cache hasn't caught up with, so it waits until the cache has
// expired and checks those characters again, keeping only the ones still
// online. A character whose re-check fails is left out, since a conflict it
// can't confirm isn't reported.
func (s *Service) confirmOnlineConflicts(ctx context.Context, suspect map[string][]config.Character, online map[int32]*esi.CharacterOnlineStatus) (map[string][]string, []string, error) {
	confirmed := map[string][]string{}
	var warnings []string
	recheck := map[string][]config.Character{}
	var longest time.Duration
	for l, chars := range suspect {
		var newest *time.Time
		for _, c := range chars {
			if ll := online[c.ID].LastLogin; ll == nil {
				newest = nil
				break
			} else if newest == nil || ll.After(*newest) {
				newest = ll
			}
		}
		if newest != nil && s.now().Sub(*newest) >= onlineCacheWindow {
			for _, c := range chars {
				confirmed[l] = append(confirmed[l], c.Name)
			}
			continue
		}
		recheck[l] = chars
		left := onlineCacheWindow // an unknown login time waits the full window
		if newest != nil {
			left -= max(s.now().Sub(*newest), 0)
		}
		longest = max(longest, left)
	}
	if len(recheck) == 0 {
		return confirmed, nil, nil
	}
	if err := s.sleep(ctx, longest); err != nil {
		return nil, nil, fmt.Errorf("wait to re-check online status: %w", err)
	}
	for l, chars := range recheck {
		for _, c := range chars {
			client, err := s.open(ctx, c.ID)
			if err != nil {
				warnings = append(warnings, fmt.Sprintf("couldn't re-check %s's online status, so an account conflict involving them may be missed: open ESI client: %s", c.Name, operation.ErrorText(err, operation.NamesFrom(ctx))))
				continue
			}
			st, err := location.ReadOnline(ctx, client)
			if err != nil || st == nil {
				warnings = append(warnings, fmt.Sprintf("couldn't re-check %s's online status, so an account conflict involving them may be missed: %s", c.Name, operation.ErrorText(err, operation.NamesFrom(ctx))))
				continue
			}
			if st.Online {
				confirmed[l] = append(confirmed[l], c.Name)
			}
		}
		if len(confirmed[l]) < 2 {
			delete(confirmed, l)
		}
	}
	return confirmed, warnings, nil
}
