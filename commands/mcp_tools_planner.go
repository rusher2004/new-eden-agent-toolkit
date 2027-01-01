package commands

import (
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/rusher2004/new-eden-agent-toolkit/mcp"
)

// addIndustryPlanningTools registers the facility profile and industry
// calculation tools.
func addIndustryPlanningTools(s *mcpsdk.Server, d toolDeps) {
	mcp.AddSaveFacilityProfile(s, d.userAgent, d.openESI, d.openPublicESI, d.store, d.sde)
	mcp.AddDescribeFacility(s, d.userAgent, d.openESI, d.openPublicESI, d.store, d.sde)
	mcp.AddCalibrateFacilityProfile(s, d.userAgent, d.openESI, d.openPublicESI, d.store, d.sde)
	mcp.AddFindOwnedBlueprints(s, d.userAgent, d.openESI, d.openPublicESI, d.store, d.sde)
	mcp.AddCheckBuildSkills(s, d.userAgent, d.openESI, d.openPublicESI, d.store, d.sde)
	mcp.AddCheckMaterialStock(s, d.userAgent, d.openESI, d.openPublicESI, d.store, d.sde)
	mcp.AddEstimateJobCost(s, d.userAgent, d.openESI, d.openPublicESI, d.store, d.sde)
	mcp.AddEstimateResearch(s, d.userAgent, d.openESI, d.openPublicESI, d.store, d.sde)
	mcp.AddEstimateInvention(s, d.userAgent, d.openESI, d.openPublicESI, d.store, d.sde)
	mcp.AddEstimateReprocessingYield(s, d.userAgent, d.openESI, d.openPublicESI, d.store, d.sde)
	mcp.AddSolveOreMix(s, d.userAgent, d.openESI, d.openPublicESI, d.store, d.sde)
	mcp.AddPlanBuild(s, d.userAgent, d.openESI, d.openPublicESI, d.store, d.sde)
}
