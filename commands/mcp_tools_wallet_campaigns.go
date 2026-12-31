package commands

import (
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/rusher2004/new-eden-agent-toolkit/mcp"
)

// addCosmeticsTools registers the SKINR tools.
func addCosmeticsTools(s *mcpsdk.Server, d toolDeps) {
	mcp.AddListCharacterSkinrLicenses(s, d.openESI, d.store)
	mcp.AddListCharacterSkinrComponentLicenses(s, d.userAgent, d.openESI, d.store, d.sde)
	mcp.AddGetSkinr(s, d.userAgent, d.openPublicESI, d.sde)
}

// addParagonHubTools registers the Paragon Hub tools.
func addParagonHubTools(s *mcpsdk.Server, d toolDeps) {
	mcp.AddListParagonHubSkinrListings(s, d.openPublicESI)
	mcp.AddListCharacterParagonHubSkinrListings(s, d.openESI, d.store)
	mcp.AddListParagonHubSkinrListingsForAlliance(s, d.openESI, d.store)
	mcp.AddListParagonHubSkinrListingsForCorporation(s, d.openESI, d.store)
	mcp.AddListParagonHubSkinrListingsForCharacter(s, d.openESI, d.store)
}
