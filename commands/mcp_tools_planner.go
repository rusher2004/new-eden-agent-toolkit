package commands

import (
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/rusher2004/new-eden-agent-toolkit/mcp"
)

// addIndustryPlanningTools registers the industry tools that plan around what
// a player owns. The facility profiles and the estimates are the build
// package's operations.
func addIndustryPlanningTools(s *mcpsdk.Server, d toolDeps) {
	mcp.AddFindOwnedBlueprints(s, d.userAgent, d.openESI, d.openPublicESI, d.store, d.sde)
	mcp.AddCheckMaterialStock(s, d.userAgent, d.openESI, d.openPublicESI, d.store, d.sde)
	mcp.AddSolveOreMix(s, d.userAgent, d.openESI, d.openPublicESI, d.store, d.sde)
	mcp.AddPlanBuild(s, d.userAgent, d.openESI, d.openPublicESI, d.store, d.sde)
}
