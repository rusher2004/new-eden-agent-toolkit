package commands

import (
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/rusher2004/new-eden-agent-toolkit/mcp"
)

// addCorporationTools registers the corporation container log, starbase and
// structure tools. The corporation's own lookups are operations of the
// corporation package (see Operations).
func addCorporationTools(s *mcpsdk.Server, d toolDeps) {
	mcp.AddListCorporationContainerLogs(s, d.userAgent, d.openESI, d.store, d.sde)
	mcp.AddListCorporationStarbases(s, d.userAgent, d.openESI, d.store, d.sde)
	mcp.AddGetCorporationStarbase(s, d.userAgent, d.openESI, d.store, d.sde)
	mcp.AddListCorporationStructures(s, d.userAgent, d.openESI, d.store, d.sde)
}
