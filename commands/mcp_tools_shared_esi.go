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

// addBlueprintAndJobTools registers the blueprint and industry job tools.
func addBlueprintAndJobTools(s *mcpsdk.Server, d toolDeps) {
	mcp.AddListCharacterBlueprints(s, d.userAgent, d.openESI, d.store, d.sde)
	mcp.AddListCorporationBlueprints(s, d.userAgent, d.openESI, d.store, d.sde)
	mcp.AddListCharacterIndustryJobs(s, d.userAgent, d.openESI, d.store, d.sde)
	mcp.AddListCorporationIndustryJobs(s, d.userAgent, d.openESI, d.store, d.sde)
	mcp.AddListIndustrySystems(s, d.userAgent, d.openPublicESI, d.sde)
}

// addMarketDataTools registers the market and universe tools that other
// tools also read through shared functions.
func addMarketDataTools(s *mcpsdk.Server, d toolDeps) {
	mcp.AddListMarketPrices(s, d.userAgent, d.openPublicESI, d.sde)
	mcp.AddListMarketOrders(s, d.userAgent, d.openPublicESI, d.sde)
	mcp.AddListStructureMarketOrders(s, d.userAgent, d.openESI, d.store, d.sde)
	mcp.AddGetUniverseStructure(s, d.openESI, d.store)
	mcp.AddListUniverseSystemKills(s, d.openPublicESI)
	mcp.AddResolveUniverseNames(s, d.openPublicESI)
}
