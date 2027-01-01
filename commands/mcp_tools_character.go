package commands

import (
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/rusher2004/new-eden-agent-toolkit/mcp"
)

// addFacilityTools registers the public industry facility list.
func addFacilityTools(s *mcpsdk.Server, d toolDeps) {
	mcp.AddListIndustryFacilities(s, d.userAgent, d.openPublicESI, d.sde)
}
