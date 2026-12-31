package commands

import (
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/rusher2004/new-eden-agent-toolkit/mcp"
)

// addFactionWarfareTools registers the faction warfare tools.
func addFactionWarfareTools(s *mcpsdk.Server, d toolDeps) {
	mcp.AddGetCharacterFwStats(s, d.userAgent, d.openESI, d.store, d.sde)
	mcp.AddGetCorporationFwStats(s, d.userAgent, d.openESI, d.store, d.sde)
	mcp.AddGetFwLeaderboards(s, d.userAgent, d.openPublicESI, d.sde)
	mcp.AddGetFwCharacterLeaderboards(s, d.openPublicESI)
	mcp.AddGetFwCorporationLeaderboards(s, d.openPublicESI)
	mcp.AddListFwStats(s, d.userAgent, d.openPublicESI, d.sde)
	mcp.AddListFwSystems(s, d.userAgent, d.openPublicESI, d.sde)
	mcp.AddListFwWars(s, d.userAgent, d.openPublicESI, d.sde)
}
