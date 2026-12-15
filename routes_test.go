package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestMCPStatelessSinglePost 固定「/mcp 接受不带 initialize 握手的单次 POST」这一契约。
//
// 契约由 routes.go 里一行 Stateless 支撑，丢掉它编译和其他单测都不会报错。
func TestMCPStatelessSinglePost(t *testing.T) {
	router := setupRoutes(NewAppServer(NewXiaohongshuService(), ""))
	server := httptest.NewServer(router)
	defer server.Close()

	post := func(t *testing.T, body string) *http.Response {
		t.Helper()
		req, err := http.NewRequest(http.MethodPost, server.URL+"/mcp", strings.NewReader(body))
		require.NoError(t, err)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")

		resp, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		return resp
	}

	// 只用 tools/list：它不碰浏览器，而契约丢失时它恰好就是失败点——
	// 有状态模式下无 session 调用 tools/list 会被回以「握手前不允许调用」。
	resp := post(t, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
	defer resp.Body.Close()
	require.Equal(t, http.StatusOK, resp.StatusCode)

	var result struct {
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
		Result struct {
			Tools []struct {
				Name string `json:"name"`
			} `json:"tools"`
		} `json:"result"`
	}
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&result))

	require.Nil(t, result.Error, "无握手的 tools/list 不应报错")
	assert.NotEmpty(t, result.Result.Tools, "应返回已注册的工具")
}

// TestNotificationToolsRegistered 固定通知相关工具已注册到 MCP。
//
// 三个工具的注册各是 registerTools 里一段独立代码，漏掉任何一个编译都不会报错，
// 只有真正调用时才会发现工具不存在。
func TestNotificationToolsRegistered(t *testing.T) {
	router := setupRoutes(NewAppServer(NewXiaohongshuService(), ""))
	server := httptest.NewServer(router)
	defer server.Close()

	req, err := http.NewRequest(http.MethodPost, server.URL+"/mcp",
		strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")

	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()

	var result struct {
		Result struct {
			Tools []struct {
				Name string `json:"name"`
			} `json:"tools"`
		} `json:"result"`
	}
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&result))

	names := make(map[string]bool, len(result.Result.Tools))
	for _, tool := range result.Result.Tools {
		names[tool.Name] = true
	}

	for _, want := range []string{"get_unread_count", "list_notifications", "reply_notification", "like_notification"} {
		assert.True(t, names[want], "工具 %s 应已注册", want)
	}
}

// TestNotificationRoutesRegistered 固定通知的 HTTP 路由存在。
//
// 读路由表而不是发请求：这些 handler 会真的起浏览器访问小红书，
// 单测里不能碰。
func TestNotificationRoutesRegistered(t *testing.T) {
	router := setupRoutes(NewAppServer(NewXiaohongshuService(), ""))

	registered := make(map[string]bool)
	for _, r := range router.Routes() {
		registered[r.Method+" "+r.Path] = true
	}

	// 列表接口两个参数都可选，GET 也要能进
	for _, want := range []string{
		"GET /api/v1/notifications/unread",
		"GET /api/v1/notifications/list",
		"POST /api/v1/notifications/list",
		"POST /api/v1/notifications/reply",
		"POST /api/v1/notifications/like",
	} {
		assert.True(t, registered[want], "路由 %s 应已注册", want)
	}
}

func TestProtectedRoutesRequireBearerToken(t *testing.T) {
	router := setupRoutes(NewAppServer(NewXiaohongshuService(), "secret-token"))

	tests := []struct {
		name       string
		method     string
		path       string
		wantStatus int
	}{
		{name: "health remains public", method: http.MethodGet, path: "/health", wantStatus: http.StatusOK},
		{name: "MCP requires token", method: http.MethodPost, path: "/mcp", wantStatus: http.StatusUnauthorized},
		{name: "MCP child path requires token", method: http.MethodPost, path: "/mcp/child", wantStatus: http.StatusUnauthorized},
		{name: "HTTP API requires token", method: http.MethodGet, path: "/api/v1/notifications/unread", wantStatus: http.StatusUnauthorized},
		{name: "CORS preflight remains public", method: http.MethodOptions, path: "/mcp", wantStatus: http.StatusNoContent},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			request := httptest.NewRequest(tt.method, tt.path, nil)

			router.ServeHTTP(recorder, request)

			assert.Equal(t, tt.wantStatus, recorder.Code)
		})
	}
}

func TestMCPAcceptsConfiguredBearerToken(t *testing.T) {
	router := setupRoutes(NewAppServer(NewXiaohongshuService(), "secret-token"))
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/mcp",
		strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
	request.Header.Set("Authorization", "Bearer secret-token")
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json, text/event-stream")

	router.ServeHTTP(recorder, request)

	assert.Equal(t, http.StatusOK, recorder.Code)
}

func TestMCPRequestBoundaries(t *testing.T) {
	router := setupRoutes(NewAppServer(NewXiaohongshuService(), ""))
	tests := []struct {
		name        string
		origin      string
		contentType string
		wantStatus  int
	}{
		{name: "native client", contentType: "application/json", wantStatus: http.StatusOK},
		{name: "same origin", origin: "http://localhost:18060", contentType: "application/json", wantStatus: http.StatusOK},
		{name: "JSON with charset", contentType: "application/json; charset=utf-8", wantStatus: http.StatusOK},
		{name: "cross-site JSON", origin: "https://untrusted.example", contentType: "application/json", wantStatus: http.StatusForbidden},
		{name: "cross-site simple request", origin: "https://untrusted.example", contentType: "text/plain", wantStatus: http.StatusForbidden},
		{name: "opaque origin", origin: "null", contentType: "application/json", wantStatus: http.StatusForbidden},
		{name: "non-JSON content", contentType: "text/plain", wantStatus: http.StatusUnsupportedMediaType},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodPost, "http://localhost:18060/mcp",
				strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
			request.Header.Set("Content-Type", tt.contentType)
			request.Header.Set("Accept", "application/json, text/event-stream")
			if tt.origin != "" {
				request.Header.Set("Origin", tt.origin)
			}
			recorder := httptest.NewRecorder()

			router.ServeHTTP(recorder, request)

			assert.Equal(t, tt.wantStatus, recorder.Code)
		})
	}
}

func TestMCPRejectsNullJSONKey(t *testing.T) {
	router := setupRoutes(NewAppServer(NewXiaohongshuService(), ""))
	// 尾随 NUL 的键不能覆盖真实 method 并触发另一个工具。
	request := httptest.NewRequest(http.MethodPost, "/mcp",
		strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"not-a-method","method\u0000":"tools/list"}`))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json, text/event-stream")
	recorder := httptest.NewRecorder()

	router.ServeHTTP(recorder, request)

	assert.Equal(t, http.StatusBadRequest, recorder.Code, "含 NUL 的 JSON 键应被拒绝")
}

// TestAPIRejectsCrossSiteRequests 固定「/api/v1 与 /mcp 一样拒绝跨站请求」这一契约。
// 被拒绝的请求在进入业务处理之前就返回，不会触发浏览器操作。
func TestAPIRejectsCrossSiteRequests(t *testing.T) {
	router := setupRoutes(NewAppServer(NewXiaohongshuService(), ""))
	tests := []struct {
		name      string
		method    string
		path      string
		origin    string
		fetchSite string
	}{
		{name: "cross-site GET", method: http.MethodGet, path: "/api/v1/notifications/unread", origin: "https://untrusted.example"},
		{name: "cross-site GET fetch metadata", method: http.MethodGet, path: "/api/v1/notifications/unread", fetchSite: "cross-site"},
		{name: "cross-site POST", method: http.MethodPost, path: "/api/v1/feeds/like", origin: "https://untrusted.example"},
		{name: "cross-site DELETE", method: http.MethodDelete, path: "/api/v1/login/cookies", origin: "https://untrusted.example"},
		{name: "opaque origin", method: http.MethodGet, path: "/api/v1/notifications/unread", origin: "null"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			request := httptest.NewRequest(tt.method, "http://localhost:18060"+tt.path, nil)
			if tt.origin != "" {
				request.Header.Set("Origin", tt.origin)
			}
			if tt.fetchSite != "" {
				request.Header.Set("Sec-Fetch-Site", tt.fetchSite)
			}
			recorder := httptest.NewRecorder()

			router.ServeHTTP(recorder, request)

			assert.Equal(t, http.StatusForbidden, recorder.Code)
		})
	}
}

// TestCrossOriginMiddlewareAllowsLocalClients 确认原生客户端（无 Origin）和同源请求不受影响。
func TestCrossOriginMiddlewareAllowsLocalClients(t *testing.T) {
	gin.SetMode(gin.ReleaseMode)
	router := gin.New()
	router.Use(crossOriginMiddleware())
	router.Any("/ok", func(c *gin.Context) { c.Status(http.StatusNoContent) })

	tests := []struct {
		name      string
		method    string
		origin    string
		fetchSite string
	}{
		{name: "native client GET", method: http.MethodGet},
		{name: "native client POST", method: http.MethodPost},
		{name: "same origin GET", method: http.MethodGet, origin: "http://localhost:18060"},
		{name: "same origin POST", method: http.MethodPost, origin: "http://localhost:18060"},
		{name: "same origin fetch metadata", method: http.MethodGet, fetchSite: "same-origin"},
		{name: "direct navigation", method: http.MethodGet, fetchSite: "none"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			request := httptest.NewRequest(tt.method, "http://localhost:18060/ok", nil)
			if tt.origin != "" {
				request.Header.Set("Origin", tt.origin)
			}
			if tt.fetchSite != "" {
				request.Header.Set("Sec-Fetch-Site", tt.fetchSite)
			}
			recorder := httptest.NewRecorder()

			router.ServeHTTP(recorder, request)

			assert.Equal(t, http.StatusNoContent, recorder.Code)
		})
	}
}
