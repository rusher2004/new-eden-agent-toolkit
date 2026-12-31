package commands

import (
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/rusher2004/new-eden-agent-toolkit/mcp"
)

// addUniverseTools registers the universe tools.
func addUniverseTools(s *mcpsdk.Server, d toolDeps) {
	mcp.AddListUniverseStructures(s, d.openPublicESI)
}
