// Package skill answers questions about a logged-in character's skills: the
// skills it has trained, its neural attributes and remap history, and its
// skill training queue. Its operations are exposed by the MCP server and the
// CLI through operation.Operation.
package skill

import (
	"context"
	"fmt"
	"time"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"

	"github.com/rusher2004/new-eden-agent-toolkit/character"
	"github.com/rusher2004/new-eden-agent-toolkit/config"
	"github.com/rusher2004/new-eden-agent-toolkit/operation"
)

// characterESI is the ESI calls Service makes as a logged-in character.
type characterESI interface {
	characterSkillsESI
	CharacterAttributes(ctx context.Context) (*esiapi.CharactersCharacterIdAttributesGet, error)
	CharacterSkillQueue(ctx context.Context) ([]esiapi.CharactersSkillqueueSkill, error)
}

// characterSkillsESI is the ESI call ListCharacter makes.
type characterSkillsESI interface {
	CharacterSkills(ctx context.Context) (*esiapi.CharactersSkills, error)
}

// loader is the config call the logged-in check makes. *config.Store
// satisfies it.
type loader interface {
	Load() (config.Config, error)
}

// Service holds the skill operations.
type Service struct {
	openCharacter func(ctx context.Context, characterID int32) (characterESI, error)
	characters    loader
}

// New returns a Service. openCharacter builds a character's ESI client and
// store is the logged-in character registry. It is generic so callers outside
// the package can pass concrete values without naming the unexported
// interfaces.
func New[C characterESI, L loader](
	openCharacter func(ctx context.Context, characterID int32) (C, error), store L,
) *Service {
	return &Service{
		openCharacter: func(ctx context.Context, characterID int32) (characterESI, error) {
			c, err := openCharacter(ctx, characterID)
			if err != nil {
				// Untyped nil: a typed nil C inside characterESI would compare non-nil.
				return nil, err
			}
			return c, nil
		},
		characters: store,
	}
}

// Operations wraps each method as an operation.Operation.
func (s *Service) Operations() []operation.Operation {
	return []operation.Operation{
		operation.New("list_character_skills",
			"List a logged-in EVE Online character's trained skills, total skill points, and unallocated skill points.",
			operation.Read, s.List),
		operation.New("get_character_attributes",
			"Get a logged-in EVE Online character's neural attributes (Charisma, Intelligence, Memory, Perception, Willpower) and remap history.",
			operation.Read, s.Attributes),
		operation.New("list_character_skill_queue",
			"List a logged-in EVE Online character's current skill training queue.",
			operation.Read, s.Queue),
	}
}

// --- list_character_skills ---

type CharacterSkill struct {
	SkillID            int64 `json:"skillId"`
	ActiveSkillLevel   int64 `json:"activeSkillLevel"`
	TrainedSkillLevel  int64 `json:"trainedSkillLevel"`
	SkillpointsInSkill int64 `json:"skillpointsInSkill"`
}

// ListCharacter reads a character's trained skills, its total skill points
// and its unallocated skill points. The planners read skills through it too.
func ListCharacter(ctx context.Context, client characterSkillsESI) ([]CharacterSkill, int64, *int64, error) {
	skills, err := client.CharacterSkills(ctx)
	if err != nil {
		return nil, 0, nil, err
	}
	out := make([]CharacterSkill, len(skills.Skills))
	for i, s := range skills.Skills {
		out[i] = CharacterSkill{
			SkillID: s.SkillId, ActiveSkillLevel: s.ActiveSkillLevel,
			TrainedSkillLevel: s.TrainedSkillLevel, SkillpointsInSkill: s.SkillpointsInSkill,
		}
	}
	return out, skills.TotalSp, skills.UnallocatedSp, nil
}

// ActiveLevels returns a logged-in character's active skill levels by skill
// ID, for the planners, which work out what a pilot can do from them. An
// unknown character fails with character.ErrNotFound before open is called. It
// is generic, as New is, so callers pass their own store and client without
// naming the unexported interfaces.
func ActiveLevels[C characterSkillsESI, L loader](
	ctx context.Context, store L, open func(ctx context.Context, characterID int32) (C, error), characterID int32,
) (map[int64]int, error) {
	found, err := character.Known(store, characterID)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, fmt.Errorf("character %d: %w", characterID, character.ErrNotFound)
	}
	client, err := open(ctx, characterID)
	if err != nil {
		// The opener's error already names the character.
		return nil, fmt.Errorf("read skills: %w", err)
	}
	trained, _, _, err := ListCharacter(ctx, client)
	if err != nil {
		return nil, fmt.Errorf("skills of %d: %w", characterID, err)
	}
	levels := make(map[int64]int, len(trained))
	for _, s := range trained {
		levels[s.SkillID] = int(s.ActiveSkillLevel)
	}
	return levels, nil
}

type ListInput struct {
	CharacterID int32 `json:"characterId" jsonschema:"the character ID to check"`
}

type ListOutput struct {
	CharacterID   int32            `json:"characterId"`
	Skills        []CharacterSkill `json:"skills"`
	TotalSp       int64            `json:"totalSp"`
	UnallocatedSp *int64           `json:"unallocatedSp,omitempty"`
}

// List lists a character's trained skills.
func (s *Service) List(ctx context.Context, in ListInput) (ListOutput, error) {
	const what = "list character skills"
	client, err := character.Open(ctx, s.characters, s.openCharacter, in.CharacterID, what)
	if err != nil {
		return ListOutput{}, err
	}
	skills, totalSp, unallocatedSp, err := ListCharacter(ctx, client)
	if err != nil {
		return ListOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	return ListOutput{CharacterID: in.CharacterID, Skills: skills, TotalSp: totalSp, UnallocatedSp: unallocatedSp}, nil
}

// --- get_character_attributes ---

type AttributesInput struct {
	CharacterID int32 `json:"characterId" jsonschema:"the character ID to check"`
}

type AttributesOutput struct {
	CharacterID              int32      `json:"characterId"`
	Charisma                 int64      `json:"charisma"`
	Intelligence             int64      `json:"intelligence"`
	Memory                   int64      `json:"memory"`
	Perception               int64      `json:"perception"`
	Willpower                int64      `json:"willpower"`
	AccruedRemapCooldownDate *time.Time `json:"accruedRemapCooldownDate,omitempty"`
	BonusRemaps              *int64     `json:"bonusRemaps,omitempty"`
	LastRemapDate            *time.Time `json:"lastRemapDate,omitempty"`
}

// Attributes returns a character's neural attributes and remap history.
func (s *Service) Attributes(ctx context.Context, in AttributesInput) (AttributesOutput, error) {
	const what = "get character attributes"
	client, err := character.Open(ctx, s.characters, s.openCharacter, in.CharacterID, what)
	if err != nil {
		return AttributesOutput{}, err
	}
	attrs, err := client.CharacterAttributes(ctx)
	if err != nil {
		return AttributesOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	return AttributesOutput{
		CharacterID: in.CharacterID, Charisma: attrs.Charisma, Intelligence: attrs.Intelligence, Memory: attrs.Memory,
		Perception: attrs.Perception, Willpower: attrs.Willpower, AccruedRemapCooldownDate: attrs.AccruedRemapCooldownDate,
		BonusRemaps: attrs.BonusRemaps, LastRemapDate: attrs.LastRemapDate,
	}, nil
}

// --- list_character_skill_queue ---

type QueueEntry struct {
	SkillID         int64      `json:"skillId"`
	FinishedLevel   int64      `json:"finishedLevel"`
	QueuePosition   int64      `json:"queuePosition"`
	FinishDate      *time.Time `json:"finishDate,omitempty"`
	StartDate       *time.Time `json:"startDate,omitempty"`
	LevelStartSp    *int64     `json:"levelStartSp,omitempty"`
	LevelEndSp      *int64     `json:"levelEndSp,omitempty"`
	TrainingStartSp *int64     `json:"trainingStartSp,omitempty"`
}

type QueueInput struct {
	CharacterID int32 `json:"characterId" jsonschema:"the character ID to check"`
}

type QueueOutput struct {
	CharacterID int32        `json:"characterId"`
	Queue       []QueueEntry `json:"queue"`
}

// Queue lists a character's skill training queue.
func (s *Service) Queue(ctx context.Context, in QueueInput) (QueueOutput, error) {
	const what = "list character skill queue"
	client, err := character.Open(ctx, s.characters, s.openCharacter, in.CharacterID, what)
	if err != nil {
		return QueueOutput{}, err
	}
	queue, err := client.CharacterSkillQueue(ctx)
	if err != nil {
		return QueueOutput{}, fmt.Errorf("%s: %w", what, err)
	}
	out := make([]QueueEntry, len(queue))
	for i, q := range queue {
		out[i] = QueueEntry{
			SkillID: q.SkillId, FinishedLevel: q.FinishedLevel, QueuePosition: q.QueuePosition,
			FinishDate: q.FinishDate, StartDate: q.StartDate, LevelStartSp: q.LevelStartSp,
			LevelEndSp: q.LevelEndSp, TrainingStartSp: q.TrainingStartSp,
		}
	}
	return QueueOutput{CharacterID: in.CharacterID, Queue: out}, nil
}
