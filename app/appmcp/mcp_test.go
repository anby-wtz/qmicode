package appmcp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestGetMcpListConfigFromFileWithHeaders(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mcp.yaml")
	content := `remote:
  - name: example
    endpoint: https://example.com/mcp
    headers:
      Authorization: Bearer token123
      X-Custom-Header: custom-value
local:
  - name: mylocal
    cmd: ./mymcp
    args:
      - arg1
`
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}

	config, err := GetMcpListConfigFromFile(path)
	if err != nil {
		t.Fatalf("GetMcpListConfigFromFile: %v", err)
	}
	if len(config.Remote) != 1 {
		t.Fatalf("expected 1 remote config, got %d", len(config.Remote))
	}
	remote := config.Remote[0]
	if remote.Name != "example" || remote.Endpoint != "https://example.com/mcp" {
		t.Errorf("unexpected remote config: %+v", remote)
	}
	wantHeaders := map[string]string{
		"Authorization":   "Bearer token123",
		"X-Custom-Header": "custom-value",
	}
	if len(remote.Headers) != len(wantHeaders) {
		t.Fatalf("expected %d headers, got %d: %v", len(wantHeaders), len(remote.Headers), remote.Headers)
	}
	for name, want := range wantHeaders {
		if got := remote.Headers[name]; got != want {
			t.Errorf("header %q: expected %q, got %q", name, want, got)
		}
	}
}

func TestGetMcpListConfigFromFileWithoutHeaders(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mcp.yaml")
	content := `remote:
  - name: example
    endpoint: https://example.com/mcp
local:
`
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}

	config, err := GetMcpListConfigFromFile(path)
	if err != nil {
		t.Fatalf("GetMcpListConfigFromFile: %v", err)
	}
	if len(config.Remote) != 1 {
		t.Fatalf("expected 1 remote config, got %d", len(config.Remote))
	}
	if len(config.Remote[0].Headers) != 0 {
		t.Errorf("expected no headers, got %v", config.Remote[0].Headers)
	}
}

func TestNewMCPHTTPClientWithEmptyHeaders(t *testing.T) {
	if client := newMCPHTTPClient(nil); client != nil {
		t.Errorf("expected nil client for nil headers, got %v", client)
	}
	if client := newMCPHTTPClient(map[string]string{}); client != nil {
		t.Errorf("expected nil client for empty headers, got %v", client)
	}
}

func TestHeaderRoundTripperInjectsHeaders(t *testing.T) {
	var gotAuthorization, gotCustom, gotSessionID string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuthorization = r.Header.Get("Authorization")
		gotCustom = r.Header.Get("X-Custom-Header")
		gotSessionID = r.Header.Get("Mcp-Session-Id")
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	client := newMCPHTTPClient(map[string]string{
		"Authorization":   "Bearer token123",
		"X-Custom-Header": "custom-value",
		"Mcp-Session-Id":  "user-supplied-session",
	})
	if client == nil {
		t.Fatal("expected non-nil client for configured headers")
	}

	req, err := http.NewRequest(http.MethodPost, server.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	// The SDK sets this header before sending; user config must not overwrite it.
	req.Header.Set("Mcp-Session-Id", "sdk-session")

	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("client.Do: %v", err)
	}
	resp.Body.Close()

	if gotAuthorization != "Bearer token123" {
		t.Errorf("Authorization header: expected %q, got %q", "Bearer token123", gotAuthorization)
	}
	if gotCustom != "custom-value" {
		t.Errorf("X-Custom-Header: expected %q, got %q", "custom-value", gotCustom)
	}
	if gotSessionID != "sdk-session" {
		t.Errorf("Mcp-Session-Id must not be overwritten by user config: expected %q, got %q", "sdk-session", gotSessionID)
	}
	// The caller's request must remain untouched.
	if req.Header.Get("Authorization") != "" || req.Header.Get("X-Custom-Header") != "" {
		t.Errorf("original request was mutated: %v", req.Header)
	}
}

func TestHeaderRoundTripperIgnoresEmptyHeaderName(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("X-Valid"); got != "yes" {
			t.Errorf("X-Valid header: expected %q, got %q", "yes", got)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	client := newMCPHTTPClient(map[string]string{
		"":        "ignored",
		"X-Valid": "yes",
	})
	if client == nil {
		t.Fatal("expected non-nil client for configured headers")
	}

	resp, err := client.Get(server.URL)
	if err != nil {
		t.Fatalf("client.Get: %v", err)
	}
	resp.Body.Close()
}

// TestConnectRemoteMcpSendsHeadersToMCPEndpoint verifies end to end that
// headers configured for a remote MCP server reach the server on every HTTP
// request made through the SDK, including initialization, tool listing and
// tool calls. The server is stateless so no standalone SSE stream is opened
// and every observed request is deterministic.
func TestConnectRemoteMcpSendsHeadersToMCPEndpoint(t *testing.T) {
	type recordedRequest struct {
		method        string
		authorization string
		customHeader  string
	}
	var mu sync.Mutex
	var requests []recordedRequest

	server := mcp.NewServer(&mcp.Implementation{Name: "test-server", Version: "1.0.0"}, nil)
	server.AddTool(&mcp.Tool{
		Name:        "greet",
		Description: "Greets the caller.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{}}`),
	}, func(_ context.Context, _ *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return &mcp.CallToolResult{
			Content: []mcp.Content{&mcp.TextContent{Text: "hello"}},
		}, nil
	})

	handler := mcp.NewStreamableHTTPHandler(
		func(_ *http.Request) *mcp.Server { return server },
		&mcp.StreamableHTTPOptions{Stateless: true},
	)
	recordingHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		requests = append(requests, recordedRequest{
			method:        r.Method,
			authorization: r.Header.Get("Authorization"),
			customHeader:  r.Header.Get("X-Custom-Header"),
		})
		mu.Unlock()
		handler.ServeHTTP(w, r)
	})
	httpServer := httptest.NewServer(recordingHandler)
	defer httpServer.Close()

	ctx := context.Background()
	sess, err := ConnectRemoteMcp(ctx, "test", httpServer.URL, map[string]string{
		"Authorization":   "Bearer token123",
		"X-Custom-Header": "custom-value",
	})
	if err != nil {
		t.Fatalf("ConnectRemoteMcp: %v", err)
	}
	defer sess.Close()

	tools, err := GetToolsFromMcpSession(ctx, "test", sess)
	if err != nil {
		t.Fatalf("GetToolsFromMcpSession: %v", err)
	}
	if len(tools) != 1 || tools[0].Name != "greet" {
		t.Fatalf("expected one greet tool, got %+v", tools)
	}

	result, err := sess.CallTool(ctx, &mcp.CallToolParams{Name: "greet"})
	if err != nil {
		t.Fatalf("CallTool: %v", err)
	}
	if len(result.Content) != 1 {
		t.Fatalf("expected one content item, got %d", len(result.Content))
	}
	text, ok := result.Content[0].(*mcp.TextContent)
	if !ok || text.Text != "hello" {
		t.Fatalf("unexpected tool result: %+v", result.Content[0])
	}

	mu.Lock()
	defer mu.Unlock()
	// Initialization, tools/list and tools/call must each have been sent.
	if len(requests) < 3 {
		t.Fatalf("expected at least 3 HTTP requests, got %d: %+v", len(requests), requests)
	}
	for _, recorded := range requests {
		if recorded.authorization != "Bearer token123" {
			t.Errorf("%s request: Authorization header: expected %q, got %q", recorded.method, "Bearer token123", recorded.authorization)
		}
		if recorded.customHeader != "custom-value" {
			t.Errorf("%s request: X-Custom-Header: expected %q, got %q", recorded.method, "custom-value", recorded.customHeader)
		}
	}
}
