package universe

import (
	"context"

	"github.com/rusher2004/new-eden-agent-toolkit/sde"
)

// typeBasicsCache is the read-only view of the SDE that TypeVolumer needs.
type typeBasicsCache interface {
	TypeBasics(ctx context.Context, userAgent string, ids []int64) (map[int64]sde.TypeBasic, error)
}

// TypeVolume is a type's volume per unit.
type TypeVolume struct {
	// PackagedVolume is the packaged volume when the SDE has one, otherwise
	// the plain volume.
	PackagedVolume float64
	// AssembledVolume is the volume when assembled, which differs from
	// PackagedVolume for ships and containers.
	AssembledVolume float64
	// GroupID and CategoryID say what kind of thing the type is, which
	// cargo/ needs to tell ships and rigs from cargo; 0 when the SDE has no
	// group or category for it.
	GroupID, CategoryID int64
}

// TypeVolumer resolves type IDs to their volumes from the local SDE.
type TypeVolumer struct {
	cache     typeBasicsCache
	userAgent string
}

// NewTypeVolumer returns a TypeVolumer reading from cache. A nil cache yields
// a volumer that resolves nothing, as NewTypeNamer does.
func NewTypeVolumer[C typeBasicsCache](cache C, userAgent string) *TypeVolumer {
	v := &TypeVolumer{userAgent: userAgent}
	if any(cache) != nil {
		v.cache = cache
	}
	return v
}

// TypeVolumes looks up the volumes of a set of type IDs in one batch,
// deduplicated. It never calls ESI.
//
// Best-effort exception (CLAUDE.md, additive enrichment): a failed lookup
// returns nothing rather than an error, because enrichment is additive and
// must not fail a call over data ESI already returned. It returns nil for no
// IDs or no cache; an ID the SDE lacks is absent from the result.
func (v *TypeVolumer) TypeVolumes(ctx context.Context, ids []int64) map[int64]TypeVolume {
	if v == nil || v.cache == nil || len(ids) == 0 {
		return nil
	}
	seen := make(map[int64]bool, len(ids))
	uniq := make([]int64, 0, len(ids))
	for _, id := range ids {
		if !seen[id] {
			seen[id] = true
			uniq = append(uniq, id)
		}
	}
	basics, err := v.cache.TypeBasics(ctx, v.userAgent, uniq)
	if err != nil {
		return nil
	}
	out := make(map[int64]TypeVolume, len(basics))
	for id, b := range basics {
		out[id] = TypeVolume{PackagedVolume: b.Volume, AssembledVolume: b.AssembledVolume, GroupID: b.GroupID, CategoryID: b.CategoryID}
	}
	return out
}
