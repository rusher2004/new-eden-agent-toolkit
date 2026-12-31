package commands

import (
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/rusher2004/new-eden-agent-toolkit/mcp"
)

// addCalendarTools registers the calendar tools.
func addCalendarTools(s *mcpsdk.Server, d toolDeps) {
	mcp.AddListCalendarEvents(s, d.openESI, d.store)
	mcp.AddGetCalendarEvent(s, d.openESI, d.store)
	mcp.AddListCalendarEventAttendees(s, d.openESI, d.store)
	mcp.AddRespondCalendarEvent(s, d.openESI, d.store)
}

// addDogmaTools registers the dogma tools.
func addDogmaTools(s *mcpsdk.Server, d toolDeps) {
	mcp.AddListDogmaAttributes(s, d.openPublicESI)
	mcp.AddGetDogmaAttribute(s, d.openPublicESI)
	mcp.AddGetDogmaDynamicItem(s, d.userAgent, d.openPublicESI, d.sde)
	mcp.AddListDogmaEffects(s, d.openPublicESI)
	mcp.AddGetDogmaEffect(s, d.openPublicESI)
}

// addMetaTools registers the ESI meta tools.
func addMetaTools(s *mcpsdk.Server, d toolDeps) {
	mcp.AddGetEsiChangelog(s, d.openPublicESI)
	mcp.AddListEsiCompatibilityDates(s, d.openPublicESI)
	mcp.AddGetEsiName(s, d.openPublicESI)
	mcp.AddGetEsiStatus(s, d.openPublicESI)
}

// addRouteTools registers the route tool.
func addRouteTools(s *mcpsdk.Server, d toolDeps) {
	mcp.AddGetRoute(s, d.userAgent, d.openPublicESI, d.sde)
}

// addStatusTools registers the server status tool.
func addStatusTools(s *mcpsdk.Server, d toolDeps) {
	mcp.AddGetStatus(s, d.openPublicESI)
}
