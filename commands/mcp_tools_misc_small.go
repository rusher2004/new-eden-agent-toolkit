package commands

import (
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/rusher2004/new-eden-agent-toolkit/mcp"
)

// addRouteTools registers the route tool.
func addRouteTools(s *mcpsdk.Server, d toolDeps) {
	mcp.AddGetRoute(s, d.userAgent, d.openPublicESI, d.sde)
}
