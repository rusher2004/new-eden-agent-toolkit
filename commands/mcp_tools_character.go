package commands

import (
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/rusher2004/new-eden-agent-toolkit/mcp"
)

// addCharacterInfoTools registers the CSPA cost tool. The other character
// lookups are operations of the character package (see Operations).
func addCharacterInfoTools(s *mcpsdk.Server, d toolDeps) {
	mcp.AddGetCharacterCSPACost(s, d.openESI, d.store)
}

// addMiningAndFacilityTools registers the mining ledger tools and the public
// industry facility list.
func addMiningAndFacilityTools(s *mcpsdk.Server, d toolDeps) {
	mcp.AddListCharacterMining(s, d.userAgent, d.openESI, d.store, d.sde)
	mcp.AddListCorporationMiningExtractions(s, d.userAgent, d.openESI, d.store, d.sde)
	mcp.AddListCorporationMiningObservers(s, d.openESI, d.store)
	mcp.AddGetCorporationMiningObserverDetail(s, d.userAgent, d.openESI, d.store, d.sde)
	mcp.AddListIndustryFacilities(s, d.userAgent, d.openPublicESI, d.sde)
}
