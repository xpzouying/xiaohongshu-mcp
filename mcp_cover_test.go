package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/require"
)

func TestCoverIsOptionalForVideoOnly(t *testing.T) {
	ctx := context.Background()
	clientTransport, serverTransport := mcp.NewInMemoryTransports()
	srv, err := InitMCPServer(&AppServer{}).Connect(ctx, serverTransport, nil)
	require.NoError(t, err)
	defer srv.Close()
	session, err := mcp.NewClient(&mcp.Implementation{Name: "local-schema", Version: "1"}, nil).Connect(ctx, clientTransport, nil)
	require.NoError(t, err)
	defer session.Close()
	tools, err := session.ListTools(ctx, nil)
	require.NoError(t, err)
	found := false
	for _, tool := range tools.Tools {
		var schema jsonschema.Schema
		b, err := json.Marshal(tool.InputSchema)
		require.NoError(t, err)
		require.NoError(t, json.Unmarshal(b, &schema))
		if tool.Name != "publish_with_video" {
			require.NotContains(t, schema.Properties, "cover")
			continue
		}
		found = true
		require.NotContains(t, schema.Required, "cover")
		require.Contains(t, schema.Required, "video")
		require.Contains(t, schema.Properties, "cover")
		require.Contains(t, schema.Properties["cover"].Description, "PNG")
	}
	require.True(t, found)
}

// 视频路径不存在。即使封面预检意外被跳过，测试也不会打开发布页。
func TestInvalidCoverStopsBeforeBrowser(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	video := filepath.Join(dir, "missing.mp4")
	app := &AppServer{xiaohongshuService: &XiaohongshuService{}}
	for _, value := range []any{"", filepath.Join(dir, "missing.png"), 123} {
		result := app.handlePublishVideo(ctx, map[string]interface{}{"cover": value, "video": video, "title": "test", "content": "test"})
		require.True(t, result.IsError)
		require.Contains(t, result.Content[0].Text, "未提交")
		require.NotContains(t, result.Content[0].Text, dir)
	}

	body, err := json.Marshal(map[string]string{"title": "test", "content": "test", "video": video, "cover": filepath.Join(dir, "missing.jpg")})
	require.NoError(t, err)
	response := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(response)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/publish_video", bytes.NewReader(body))
	app.publishVideoHandler(c)
	require.Contains(t, response.Body.String(), "封面检查失败")
	require.NotContains(t, response.Body.String(), dir)
}
