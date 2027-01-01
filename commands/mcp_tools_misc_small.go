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

// addRouteTools registers the route tool.
func addRouteTools(s *mcpsdk.Server, d toolDeps) {
	mcp.AddGetRoute(s, d.userAgent, d.openPublicESI, d.sde)
}
