package commands

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"time"

	"github.com/rusher2004/new-eden-agent-toolkit/accesslist"
	"github.com/rusher2004/new-eden-agent-toolkit/alliance"
	"github.com/rusher2004/new-eden-agent-toolkit/asset"
	"github.com/rusher2004/new-eden-agent-toolkit/build"
	"github.com/rusher2004/new-eden-agent-toolkit/calendar"
	"github.com/rusher2004/new-eden-agent-toolkit/character"
	"github.com/rusher2004/new-eden-agent-toolkit/clone"
	"github.com/rusher2004/new-eden-agent-toolkit/config"
	"github.com/rusher2004/new-eden-agent-toolkit/contact"
	"github.com/rusher2004/new-eden-agent-toolkit/contract"
	"github.com/rusher2004/new-eden-agent-toolkit/corporation"
	"github.com/rusher2004/new-eden-agent-toolkit/esi"
	"github.com/rusher2004/new-eden-agent-toolkit/factionwarfare"
	"github.com/rusher2004/new-eden-agent-toolkit/fitting"
	"github.com/rusher2004/new-eden-agent-toolkit/fleet"
	"github.com/rusher2004/new-eden-agent-toolkit/freelancejob"
	"github.com/rusher2004/new-eden-agent-toolkit/game"
	"github.com/rusher2004/new-eden-agent-toolkit/haul"
	"github.com/rusher2004/new-eden-agent-toolkit/incursion"
	"github.com/rusher2004/new-eden-agent-toolkit/insurance"
	"github.com/rusher2004/new-eden-agent-toolkit/itemstats"
	"github.com/rusher2004/new-eden-agent-toolkit/killmail"
	"github.com/rusher2004/new-eden-agent-toolkit/location"
	"github.com/rusher2004/new-eden-agent-toolkit/logistics"
	"github.com/rusher2004/new-eden-agent-toolkit/loyalty"
	"github.com/rusher2004/new-eden-agent-toolkit/mail"
	"github.com/rusher2004/new-eden-agent-toolkit/mercenaryden"
	"github.com/rusher2004/new-eden-agent-toolkit/militarycampaign"
	"github.com/rusher2004/new-eden-agent-toolkit/mining"
	"github.com/rusher2004/new-eden-agent-toolkit/operation"
	"github.com/rusher2004/new-eden-agent-toolkit/planet"
	"github.com/rusher2004/new-eden-agent-toolkit/project"
	"github.com/rusher2004/new-eden-agent-toolkit/route"
	"github.com/rusher2004/new-eden-agent-toolkit/sde"
	"github.com/rusher2004/new-eden-agent-toolkit/search"
	"github.com/rusher2004/new-eden-agent-toolkit/server"
	"github.com/rusher2004/new-eden-agent-toolkit/ship"
	"github.com/rusher2004/new-eden-agent-toolkit/skill"
	"github.com/rusher2004/new-eden-agent-toolkit/skinr"
	"github.com/rusher2004/new-eden-agent-toolkit/sovereignty"
	"github.com/rusher2004/new-eden-agent-toolkit/structure"
	"github.com/rusher2004/new-eden-agent-toolkit/trade"
	"github.com/rusher2004/new-eden-agent-toolkit/universe"
	"github.com/rusher2004/new-eden-agent-toolkit/wallet"
	"github.com/rusher2004/new-eden-agent-toolkit/war"
)

// toolDeps are the concrete producers this composition root builds once and
// hands to each domain service. The domain packages never name these types:
// each constructor takes only the small interfaces its package declares, and
// the values here satisfy them. A value with far more methods than the
// interface lists is the point, as with an *http.Client passed as a one-method
// doer.
type toolDeps struct {
	userAgent string
	store     *config.Store
	sde       *sde.Store
	clientID  string
	// lockDir holds the per-character lock files of token refreshes.
	lockDir string
}

// lockDir is where a config store's neat processes keep the lock files that
// aren't config's own: ~/.neat/locks for the default store.
func lockDir(store *config.Store) string {
	return filepath.Join(filepath.Dir(store.Path()), "locks")
}

// openESI builds an authenticated ESI client for a logged-in character.
func (d toolDeps) openESI(ctx context.Context, characterID int32) (*esi.Client, error) {
	c, err := esi.NewClient(ctx, d.clientID, characterID, d.userAgent, d.lockDir)
	if err != nil {
		return nil, fmt.Errorf("character %d: %w", characterID, err)
	}
	return c, nil
}

// openPublicESI builds an ESI client for endpoints that need no character.
func (d toolDeps) openPublicESI() *esi.Client { return esi.NewPublicClient(d.userAgent) }

// Operations builds every domain service over d's sources and returns their
// operations, which the MCP server registers with mcp.Register and the CLI
// builds commands from.
//
// It is safe with a zero toolDeps: constructors only store d's sources and
// closures over them, so nothing opens a file, the keychain or the network
// until an operation runs. A zero toolDeps gives operations whose metadata
// (name, description, kind, types, schemas) is complete but which must not be
// run.
func Operations(d toolDeps) []operation.Operation {
	types := universe.NewTypeNamer(d.sde, d.userAgent)
	names := universe.NewNamer(d.sde, d.userAgent)
	volumes := universe.NewTypeVolumer(d.sde, d.userAgent)
	routing := func() *route.Routing { return route.NewRouting(d.userAgent, d.sde) }
	login := ssoLogin{clientID: d.clientID, userAgent: d.userAgent, lockDir: d.lockDir}
	return slices.Concat(
		accesslist.New(d.openESI, d.store).Operations(),
		alliance.New(d.openPublicESI, names).Operations(),
		calendar.New(d.openESI, d.store).Operations(),
		character.NewAccounts(login, d.store, login.removeCredentials).Operations(),
		character.NewInfo(d.openESI, d.openPublicESI, d.store, types, names).Operations(),
		clone.New(d.openESI, d.store, names, d.sde, d.userAgent, clone.WithClock(time.Now)).Operations(),
		contact.New(d.openESI, d.store).Operations(),
		contract.New(d.openESI, d.openPublicESI, d.store, types).Operations(),
		corporation.New(d.openESI, d.openPublicESI, d.store, types, names).Operations(),
		factionwarfare.New(d.openESI, d.openPublicESI, d.store, names).Operations(),
		fleet.New(d.openESI, d.store, types, names).Operations(),
		fitting.New(d.openESI, d.store, types).Operations(),
		freelancejob.New(d.openESI, d.openPublicESI, d.store).Operations(),
		game.New(d.openESI, d.store).Operations(),
		haul.New(d.openESI, d.openPublicESI, d.store, names, d.sde, d.userAgent).Operations(),
		incursion.New(d.openPublicESI, names).Operations(),
		insurance.New(d.openPublicESI, types).Operations(),
		itemstats.New(d.openPublicESI, types).Operations(),
		killmail.New(d.openESI, d.openPublicESI, d.store, types, names).Operations(),
		location.New(d.openESI, d.store, types, names).Operations(),
		logistics.New(d.openESI, d.store, types, volumes, names, d.sde, routing, d.userAgent, logistics.WithClock(time.Now)).Operations(),
		loyalty.New(d.openESI, d.openPublicESI, d.store, types).Operations(),
		mail.New(d.openESI, d.store).Operations(),
		mining.New(d.openESI, d.store, types, names).Operations(),
		project.New(d.openESI, d.store, types, names).Operations(),
		route.New(d.openESI, d.openPublicESI, d.store, names, d.sde, d.userAgent).Operations(),
		search.New(d.openESI, d.store, types).Operations(),
		ship.New(d.openESI, d.store, d.sde, d.userAgent).Operations(),
		server.New(d.openPublicESI).Operations(),
		skill.New(d.openESI, d.store).Operations(),
		skinr.New(d.openESI, d.openPublicESI, d.store, types, d.sde, d.userAgent).Operations(),
		sovereignty.New(d.openPublicESI, names).Operations(),
		planet.New(d.openESI, d.openPublicESI, d.store, types, names).Operations(),
		wallet.New(d.openESI, d.store, types).Operations(),
		war.New(d.openPublicESI).Operations(),
		build.New(d.openESI, d.openPublicESI, d.store, types, names, d.sde, d.store, d.userAgent, build.WithClock(time.Now)).Operations(),
		asset.New(d.openESI, d.store, types, volumes).Operations(),
		mercenaryden.New(d.openESI, d.store, types, names).Operations(),
		militarycampaign.New(d.openESI, d.openPublicESI, d.store).Operations(),
		structure.New(d.openESI, d.openPublicESI, d.store, types, names, d.sde, d.userAgent, time.Now).Operations(),
		trade.New(d.openESI, d.openPublicESI, d.store, types, names, d.sde, routing, d.userAgent, time.Now).Operations(),
		universe.New(d.sde, d.openPublicESI, d.userAgent).Operations(),
	)
}

// Catalog returns the operations' metadata without any sources, for listing
// names, descriptions and schemas (documentation, CLI help). Its operations
// must not be run: they have no ESI client, config store or SDE behind them.
func Catalog() []operation.Operation { return Operations(toolDeps{}) }
