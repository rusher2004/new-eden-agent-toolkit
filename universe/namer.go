package universe

import (
	"context"

	"github.com/rusher2004/new-eden-agent-toolkit/sde"
)

// namerCache is the read-only view of the SDE that Namer needs.
type namerCache interface {
	Race(ctx context.Context, userAgent string, id int64) (sde.Race, bool, error)
	Bloodline(ctx context.Context, userAgent string, id int64) (sde.Bloodline, bool, error)
	Faction(ctx context.Context, userAgent string, id int64) (sde.Faction, bool, error)
	System(ctx context.Context, userAgent string, id int64) (sde.System, bool, error)
	Station(ctx context.Context, userAgent string, id int64) (sde.Station, bool, error)
	Moon(ctx context.Context, userAgent string, id int64) (sde.Moon, bool, error)
	Planet(ctx context.Context, userAgent string, id int64) (sde.Planet, bool, error)
	Constellation(ctx context.Context, userAgent string, id int64) (sde.Constellation, bool, error)
	Region(ctx context.Context, userAgent string, id int64) (sde.Region, bool, error)
	Group(ctx context.Context, userAgent string, id int64) (sde.Group, bool, error)
}

// Namer resolves race, bloodline, faction, system, station, moon, planet,
// constellation, region and group IDs to names from the local SDE. Each method follows TypeNamer.TypeNames's
// contract: deduplicate, drop a miss or an error, never call ESI, and return
// nil for no IDs or no cache.
type Namer struct {
	cache     namerCache
	userAgent string
}

// NewNamer returns a Namer reading from cache. A nil cache yields a namer
// that resolves nothing; see NewTypeNamer for the typed-nil case.
func NewNamer[C namerCache](cache C, userAgent string) *Namer {
	n := &Namer{userAgent: userAgent}
	if any(cache) != nil {
		n.cache = cache
	}
	return n
}

// RaceNames looks up race names.
func (n *Namer) RaceNames(ctx context.Context, ids []int64) map[int64]string {
	if n == nil || n.cache == nil {
		return nil
	}
	return NameMap(ctx, ids, func(ctx context.Context, id int64) (sde.Race, bool, error) {
		return n.cache.Race(ctx, n.userAgent, id)
	}, func(v sde.Race) string { return v.Name })
}

// BloodlineNames looks up bloodline names.
func (n *Namer) BloodlineNames(ctx context.Context, ids []int64) map[int64]string {
	if n == nil || n.cache == nil {
		return nil
	}
	return NameMap(ctx, ids, func(ctx context.Context, id int64) (sde.Bloodline, bool, error) {
		return n.cache.Bloodline(ctx, n.userAgent, id)
	}, func(v sde.Bloodline) string { return v.Name })
}

// FactionNames looks up faction names.
func (n *Namer) FactionNames(ctx context.Context, ids []int64) map[int64]string {
	if n == nil || n.cache == nil {
		return nil
	}
	return NameMap(ctx, ids, func(ctx context.Context, id int64) (sde.Faction, bool, error) {
		return n.cache.Faction(ctx, n.userAgent, id)
	}, func(v sde.Faction) string { return v.Name })
}

// SystemNames looks up solar system names.
func (n *Namer) SystemNames(ctx context.Context, ids []int64) map[int64]string {
	if n == nil || n.cache == nil {
		return nil
	}
	return NameMap(ctx, ids, func(ctx context.Context, id int64) (sde.System, bool, error) {
		return n.cache.System(ctx, n.userAgent, id)
	}, func(v sde.System) string { return v.Name })
}

// StationNames looks up NPC station names.
func (n *Namer) StationNames(ctx context.Context, ids []int64) map[int64]string {
	if n == nil || n.cache == nil {
		return nil
	}
	return NameMap(ctx, ids, func(ctx context.Context, id int64) (sde.Station, bool, error) {
		return n.cache.Station(ctx, n.userAgent, id)
	}, func(v sde.Station) string { return v.Name })
}

// MoonNames looks up moon names.
func (n *Namer) MoonNames(ctx context.Context, ids []int64) map[int64]string {
	if n == nil || n.cache == nil {
		return nil
	}
	return NameMap(ctx, ids, func(ctx context.Context, id int64) (sde.Moon, bool, error) {
		return n.cache.Moon(ctx, n.userAgent, id)
	}, func(v sde.Moon) string { return v.Name })
}

// PlanetNames looks up planet names.
func (n *Namer) PlanetNames(ctx context.Context, ids []int64) map[int64]string {
	if n == nil || n.cache == nil {
		return nil
	}
	return NameMap(ctx, ids, func(ctx context.Context, id int64) (sde.Planet, bool, error) {
		return n.cache.Planet(ctx, n.userAgent, id)
	}, func(v sde.Planet) string { return v.Name })
}

// ConstellationNames looks up constellation names.
func (n *Namer) ConstellationNames(ctx context.Context, ids []int64) map[int64]string {
	if n == nil || n.cache == nil {
		return nil
	}
	return NameMap(ctx, ids, func(ctx context.Context, id int64) (sde.Constellation, bool, error) {
		return n.cache.Constellation(ctx, n.userAgent, id)
	}, func(v sde.Constellation) string { return v.Name })
}

// RegionNames looks up region names.
func (n *Namer) RegionNames(ctx context.Context, ids []int64) map[int64]string {
	if n == nil || n.cache == nil {
		return nil
	}
	return NameMap(ctx, ids, func(ctx context.Context, id int64) (sde.Region, bool, error) {
		return n.cache.Region(ctx, n.userAgent, id)
	}, func(v sde.Region) string { return v.Name })
}

// GroupNames looks up inventory group names.
func (n *Namer) GroupNames(ctx context.Context, ids []int64) map[int64]string {
	if n == nil || n.cache == nil {
		return nil
	}
	return NameMap(ctx, ids, func(ctx context.Context, id int64) (sde.Group, bool, error) {
		return n.cache.Group(ctx, n.userAgent, id)
	}, func(v sde.Group) string { return v.Name })
}
