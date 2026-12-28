package main

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/require"
)

func TestCreateCollectionTool(t *testing.T) {
	ctx := context.Background()
	server := InitMCPServer(&AppServer{})
	ct, st := mcp.NewInMemoryTransports()
	ss, err := server.Connect(ctx, st, nil)
	require.NoError(t, err)
	defer ss.Close()
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	cs, err := client.Connect(ctx, ct, nil)
	require.NoError(t, err)
	defer cs.Close()
	tools, err := cs.ListTools(ctx, nil)
	require.NoError(t, err)
	var schema jsonschema.Schema
	for _, tool := range tools.Tools {
		if tool.Name == "create_collection" {
			raw, err := json.Marshal(tool.InputSchema)
			require.NoError(t, err)
			require.NoError(t, json.Unmarshal(raw, &schema))
		}
	}
	require.ElementsMatch(t, []string{"name", "note_id", "expected_title"}, schema.Required)
	require.Contains(t, schema.Properties, "confirm")
	require.Equal(t, "boolean", schema.Properties["confirm"].Type)
	result, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "create_collection", Arguments: map[string]any{
		"name": "示例", "note_id": "invalid", "expected_title": "示例标题",
	}})
	require.NoError(t, err)
	require.True(t, result.IsError)
	require.Contains(t, result.Content[0].(*mcp.TextContent).Text, "24 位")
}
