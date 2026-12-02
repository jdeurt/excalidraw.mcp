package tools

import (
	"context"
	_ "embed"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

//go:embed schema_cheat_sheet.md
var schemaCheatSheet string

func (s *Service) readMe(context.Context, *mcp.CallToolRequest, any) (*mcp.CallToolResult, any, error) {
	return &mcp.CallToolResult{
		Content: []mcp.Content{&mcp.TextContent{Text: schemaCheatSheet}},
	}, nil, nil
}
