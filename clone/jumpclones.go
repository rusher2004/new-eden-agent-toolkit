package clone

import (
	"context"
	"fmt"
	"time"

	"github.com/rusher2004/new-eden-agent-toolkit/character"
	"github.com/rusher2004/new-eden-agent-toolkit/config"
	"github.com/rusher2004/new-eden-agent-toolkit/location"
	"github.com/rusher2004/new-eden-agent-toolkit/nav"
	"github.com/rusher2004/new-eden-agent-toolkit/operation"
	"github.com/rusher2004/new-eden-agent-toolkit/skill"
)

// --- list_jump_clones ---

// ListJumpClonesInput is list_jump_clones' input.
type ListJumpClonesInput struct {
	CharacterIDs []int32 `json:"characterIds,omitempty" jsonschema:"omit for every logged-in character"`
}

// CloneLocation is where a jump clone or home station is.
type CloneLocation struct {
	LocationID   int64    `json:"locationId"`
	LocationName string   `json:"locationName,omitempty"`
	LocationType string   `json:"locationType,omitempty" jsonschema:"station or structure"`
	Implants     []string `json:"implants,omitempty"`
}

// CharacterClones is one character's clone jump readiness.
type CharacterClones struct {
	CharacterID    int32           `json:"characterId"`
	CharacterName  string          `json:"characterName"`
	Account        string          `json:"account,omitempty"`
	CooldownHours  int             `json:"cooldownHours" jsonschema:"hours between clone jumps for their Infomorph Synchronizing"`
	LastCloneJump  *time.Time      `json:"lastCloneJump,omitempty"`
	NextCloneJump  *time.Time      `json:"nextCloneJump,omitempty" jsonschema:"when they can clone jump again; absent if they never have"`
	CooldownReady  bool            `json:"cooldownReady" jsonschema:"their clone jump cooldown has passed; whether they can jump from where they are is jumpFromHere"`
	ReadyNow       bool            `json:"readyNow" jsonschema:"true only when the cooldown has passed and they're docked where a clone bay is known to be (jumpFromHere yes)"`
	JumpFromHere   JumpFromHere    `json:"jumpFromHere" jsonschema:"whether they can start a clone jump where they are now"`
	Capacity       int             `json:"capacity" jsonschema:"how many jump clones their Infomorph Psychology skills allow"`
	Home           *CloneLocation  `json:"home,omitempty" jsonschema:"where they wake up after being podded"`
	ActiveImplants *[]string       `json:"activeImplants,omitempty" jsonschema:"implants in the clone they're in now, which they lose if podded; an empty list means none, and absent means they couldn't be read (see warnings), not that there are none"`
	JumpClones     []CloneLocation `json:"jumpClones"`
}

// Statuses for JumpFromHere.
const (
	JumpFromYes       = "yes"
	JumpFromNo        = "no"
	JumpFromUnknown   = "unknown"
	JumpFromNotDocked = "not_docked"
)

// JumpFromHere says whether a character can start a clone jump where they
// are now: a clone jump starts docked at a station or structure with a
// clone bay.
type JumpFromHere struct {
	Status       string `json:"status" jsonschema:"yes: a clone bay is known to be here; no: the user found none here; unknown: neat can't tell, so ask the user to check in game; not_docked: they're in space. A location that couldn't be read is unknown, with a warning"`
	LocationID   int64  `json:"locationId,omitempty" jsonschema:"the station or structure they're docked in"`
	LocationName string `json:"locationName,omitempty"`
	Reason       string `json:"reason"`
}

// ProvenBays is every place a logged-in character has a jump clone, which
// proves a clone bay there.
func ProvenBays(clones ...ListOutput) map[int64]bool {
	proven := map[int64]bool{}
	for _, c := range clones {
		for _, jc := range c.JumpClones {
			proven[jc.LocationID] = true
		}
	}
	return proven
}

// ReadOthers reads the jump clones of every logged-in character
// not in chars, since any character's jump clone proves a clone bay even
// when only some characters were asked about. A character whose clones
// can't be read is named in the returned warnings.
func ReadOthers[C characterClonesESI](ctx context.Context, open func(ctx context.Context, characterID int32) (C, error), cfg config.Config, chars []config.Character) ([]ListOutput, []string) {
	asked := make(map[int32]bool, len(chars))
	for _, c := range chars {
		asked[c.ID] = true
	}
	var clones []ListOutput
	var warnings []string
	for _, c := range cfg.Characters {
		if asked[c.ID] {
			continue
		}
		cl, err := readClones(ctx, open, c.ID)
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("couldn't read %s's jump clones, so clone bays they'd prove aren't counted: %s", c.Name, operation.ErrorText(err, operation.NamesFrom(ctx))))
			continue
		}
		clones = append(clones, cl)
	}
	return clones, warnings
}

// readClones opens a character's client and reads their clones.
func readClones[C characterClonesESI](ctx context.Context, open func(ctx context.Context, characterID int32) (C, error), characterID int32) (ListOutput, error) {
	client, err := open(ctx, characterID)
	if err != nil {
		return ListOutput{}, fmt.Errorf("open ESI client to read clones of character %d: %w", characterID, err)
	}
	return Read(ctx, client, characterID)
}

// stationNames resolves station IDs to names for where clones and characters
// are.
type stationNames interface {
	StationNames(ctx context.Context, ids []int64) map[int64]string
}

// CheckJumpFromHere says whether a clone jump can start at dockedAt (0 when in
// space), from a jump clone there (proven, which ProvenBays gives) or the clone
// bay saved in structures.yaml. It words the operation that saves the answer as
// the adapter in ctx does.
func CheckJumpFromHere(ctx context.Context, names stationNames, cfg config.Config, dockedAt int64, proven map[int64]bool) JumpFromHere {
	if dockedAt == 0 {
		return JumpFromHere{Status: JumpFromNotDocked, Reason: "not docked: a clone jump has to start docked where there's a clone bay"}
	}
	j := JumpFromHere{LocationID: dockedAt, LocationName: location.PlaceName(ctx, names, cfg, dockedAt)}
	saved, ok := cfg.Structure(dockedAt)
	switch {
	case proven[dockedAt]:
		j.Status, j.Reason = JumpFromYes, "a logged-in character has a jump clone here, so it has a clone bay"
	case ok && saved.CloneBayStatus() == config.CloneBayYes:
		j.Status, j.Reason = JumpFromYes, "saved in structures.yaml as having a clone bay"
		if saved.CloneBay.Checked != "" {
			j.Reason += ", checked " + saved.CloneBay.Checked
		}
	case ok && saved.CloneBayStatus() == config.CloneBayNo:
		j.Status, j.Reason = JumpFromNo, "saved in structures.yaml as having no clone bay, so they can't clone jump from here: they have to move to a station or structure with one first"
		if saved.CloneBay.Checked != "" {
			j.Reason += " (checked " + saved.CloneBay.Checked + ")"
		}
	default:
		j.Status, j.Reason = JumpFromUnknown, "neat doesn't know whether this has a clone bay: ask the user to check in game, and save the answer with "+operation.NamesFrom(ctx).Op("save_structure")
	}
	return j
}

// ListJumpClonesOutput is list_jump_clones' result.
type ListJumpClonesOutput struct {
	Characters []CharacterClones `json:"characters"`
	Warnings   []string          `json:"warnings,omitempty"`
}

// cloneLocation names a station from the SDE or a structure from
// structures.yaml; an unsaved structure keeps only its ID, where
// location.PlaceName would make a name of it.
func (c *jumpClonesCall) cloneLocation(ctx context.Context, cfg config.Config, id int64, kind string, implants []int64) CloneLocation {
	l := CloneLocation{LocationID: id, LocationType: kind}
	if s, ok := cfg.Structure(id); ok {
		l.LocationName = s.Name
	} else if names := c.names.StationNames(ctx, []int64{id}); names != nil {
		l.LocationName = names[id]
	}
	for _, imp := range implants {
		l.Implants = append(l.Implants, c.typeName(ctx, imp))
	}
	return l
}

// jumpClonesCall is one run of list_jump_clones, with the implant names it has
// read, remembered for that run only.
type jumpClonesCall struct {
	*Service
	types map[int64]string
}

// typeName names a type, or "type N" when the SDE can't.
func (c *jumpClonesCall) typeName(ctx context.Context, id int64) string {
	if n, ok := c.types[id]; ok {
		return n
	}
	b, err := c.sde.TypeBasics(ctx, c.userAgent, []int64{id})
	if err != nil || b[id].Name == "" {
		return fmt.Sprintf("type %d", id)
	}
	c.types[id] = b[id].Name
	return b[id].Name
}

// ListJumpClones returns each character's jump clones, implants and home, when
// they can next clone jump and whether they can start one where they are. A
// character that can't be read is a warning.
func (s *Service) ListJumpClones(ctx context.Context, in ListJumpClonesInput) (ListJumpClonesOutput, error) {
	cfg, err := s.characters.Load()
	if err != nil {
		return ListJumpClonesOutput{}, err
	}
	chars, err := character.Targets(cfg, in.CharacterIDs)
	if err != nil {
		return ListJumpClonesOutput{}, err
	}
	call := &jumpClonesCall{Service: s, types: map[int64]string{}}
	out := ListJumpClonesOutput{Characters: []CharacterClones{}}
	var allClones []ListOutput
	docked := map[int32]int64{} // character → where they're docked
	located := map[int32]bool{}
	for _, c := range chars {
		client, err := s.openCharacter(ctx, c.ID)
		if err != nil {
			out.Warnings = append(out.Warnings, fmt.Sprintf("couldn't read %s's clones: %s", c.Name, operation.ErrorText(err, operation.NamesFrom(ctx))))
			continue
		}
		clones, err := Read(ctx, client, c.ID)
		if err != nil {
			out.Warnings = append(out.Warnings, fmt.Sprintf("couldn't read %s's clones: %s", c.Name, operation.ErrorText(err, operation.NamesFrom(ctx))))
			continue
		}
		allClones = append(allClones, clones)
		if _, st, sr, err := location.ReadLocation(ctx, client); err != nil {
			out.Warnings = append(out.Warnings, fmt.Sprintf("couldn't read %s's location, so whether they can clone jump from there is unknown: %s", c.Name, operation.ErrorText(err, operation.NamesFrom(ctx))))
		} else {
			located[c.ID] = true
			if st != nil {
				docked[c.ID] = *st
			} else if sr != nil {
				docked[c.ID] = *sr
			}
		}
		skills, err := skill.ActiveLevels(ctx, s.characters, s.openCharacter, c.ID)
		if err != nil {
			out.Warnings = append(out.Warnings, fmt.Sprintf("couldn't read %s's skills, so their cooldown and clone capacity assume untrained skills: %s", c.Name, operation.ErrorText(err, operation.NamesFrom(ctx))))
			skills = map[int64]int{}
		}
		sync := skills[nav.SkillInfomorphSynchronizing]
		cc := CharacterClones{CharacterID: c.ID, CharacterName: c.Name, Account: c.Account, JumpClones: []CloneLocation{},
			CooldownHours: int(nav.CloneJumpCooldown(sync).Hours()),
			Capacity:      nav.JumpCloneCapacity(skills[nav.SkillInfomorphPsychology], skills[nav.SkillAdvancedInfomorphPsychology], skills[nav.SkillEliteInfomorphPsychology]),
			CooldownReady: true}
		if clones.LastCloneJumpDate != nil {
			last := *clones.LastCloneJumpDate
			next := nav.NextCloneJump(last, sync)
			cc.LastCloneJump, cc.NextCloneJump = &last, &next
			cc.CooldownReady = !s.now().Before(next)
		}
		if clones.HomeLocationID != nil {
			kind := ""
			if clones.HomeLocationType != nil {
				kind = *clones.HomeLocationType
			}
			home := call.cloneLocation(ctx, cfg, *clones.HomeLocationID, kind, nil)
			cc.Home = &home
		}
		for _, jc := range clones.JumpClones {
			cc.JumpClones = append(cc.JumpClones, call.cloneLocation(ctx, cfg, jc.LocationID, jc.LocationType, jc.Implants))
		}
		if implants, err := ReadImplants(ctx, client); err != nil {
			out.Warnings = append(out.Warnings, fmt.Sprintf("couldn't read the implants in %s's current clone, so they're unknown, not none: %s", c.Name, operation.ErrorText(err, operation.NamesFrom(ctx))))
		} else {
			names := []string{}
			for _, imp := range implants {
				names = append(names, call.typeName(ctx, imp))
			}
			cc.ActiveImplants = &names
		}
		out.Characters = append(out.Characters, cc)
	}
	// Every character's jump clones are read before any clone bay is
	// judged, since one character's clone proves a bay for all, including
	// characters that weren't asked about.
	others, warnings := ReadOthers(ctx, s.openCharacter, cfg, chars)
	out.Warnings = append(out.Warnings, warnings...)
	proven := ProvenBays(append(allClones, others...)...)
	for i := range out.Characters {
		cc := &out.Characters[i]
		if !located[cc.CharacterID] {
			cc.JumpFromHere = JumpFromHere{Status: JumpFromUnknown, Reason: "couldn't read their location (see warnings)"}
		} else {
			cc.JumpFromHere = CheckJumpFromHere(ctx, s.names, cfg, docked[cc.CharacterID], proven)
		}
		cc.ReadyNow = cc.CooldownReady && cc.JumpFromHere.Status == JumpFromYes
	}
	// A cancelled read isn't one the game refused: fail rather than return the rest
	// as if it were everything.
	if err := ctx.Err(); err != nil {
		return ListJumpClonesOutput{}, fmt.Errorf("list jump clones: %w", err)
	}
	return out, nil
}
