//go:generate go run ../tools/gentooldocs -out ../docs/reference/tools.md

// Package mcp is the MCP adapter: Register exposes operation.Operation values
// as tools, and NewServer makes the server they go on, with the instructions
// every client gets. The tools' logic is in the domain packages, whose
// operations the composition root (commands.Operations) collects; nothing here
// knows what any of them does.
package mcp

import (
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// NewServer returns an MCP server that carries neat's instructions and no
// tools. The composition root (commands.NewMCPServer) registers every operation
// on it with Register.
func NewServer(version string) *mcpsdk.Server {
	return mcpsdk.NewServer(&mcpsdk.Implementation{Name: "neat", Version: version}, &mcpsdk.ServerOptions{Instructions: Instructions})
}
