package commands

import (
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/rusher2004/new-eden-agent-toolkit/mcp"
)

// addAssetTools registers the location asset tool; the asset package owns
// the rest of the asset tools (see Operations).
func addAssetTools(s *mcpsdk.Server, d toolDeps) {
	mcp.AddListLocationAssets(s, d.userAgent, d.openESI, d.store, d.sde)
}
