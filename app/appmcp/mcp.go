package appmcp

import (
	"context"
	"encoding/json"
	"net/http"
	"os/exec"
	"qmicode-go/codelib/agent"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func ConnectLocalMcp(ctx context.Context, name string, cmd string, args []string, workdir string) (*mcp.ClientSession, error) {
	client := mcp.NewClient(
		&mcp.Implementation{
			Name: name,
		},
		nil,
	)
	c := exec.Command(cmd, args...)
	c.Dir = workdir
	session, err := client.Connect(
		ctx,
		&mcp.CommandTransport{
			Command: c,
		},
		nil,
	)
	if err != nil {
		return nil, err
	}

	return session, err
}

func ConnectRemoteMcp(ctx context.Context, name string, endpoint string, headers map[string]string) (*mcp.ClientSession, error) {
	client := mcp.NewClient(
		&mcp.Implementation{
			Name: name,
		},
		nil,
	)

	session, err := client.Connect(
		ctx,
		&mcp.StreamableClientTransport{
			Endpoint:   endpoint,
			HTTPClient: newMCPHTTPClient(headers),
		},
		nil,
	)
	if err != nil {
		return nil, err
	}

	return session, err
}

// reservedMCPHeaders lists headers managed by the MCP SDK itself. User
// configured headers must not overwrite them, as doing so would break the
// protocol version negotiation and session routing.
var reservedMCPHeaders = map[string]bool{
	"Mcp-Protocol-Version": true,
	"Mcp-Session-Id":       true,
	"Content-Type":         true,
	"Accept":               true,
}

// newMCPHTTPClient returns a client that injects the given headers into
// every request. It returns nil when no headers are configured, so the SDK
// falls back to http.DefaultClient and existing behavior is preserved.
func newMCPHTTPClient(headers map[string]string) *http.Client {
	if len(headers) == 0 {
		return nil
	}
	return &http.Client{
		Transport: &headerRoundTripper{headers: headers, base: http.DefaultTransport},
	}
}

// headerRoundTripper injects user configured headers into outgoing
// requests. It clones the request before mutating it, so the caller's
// request is never modified.
type headerRoundTripper struct {
	headers map[string]string
	base    http.RoundTripper
}

func (t *headerRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	cloned := req.Clone(req.Context())
	for name, value := range t.headers {
		if strings.TrimSpace(name) == "" || reservedMCPHeaders[http.CanonicalHeaderKey(name)] {
			continue
		}
		cloned.Header.Set(name, value)
	}
	return t.base.RoundTrip(cloned)
}

func GetToolsFromMcpSession(ctx context.Context, name string, sess *mcp.ClientSession) ([]*McpTool, error) {
	res := make([]*McpTool, 0)
	for tool, err := range sess.Tools(
		ctx,
		&mcp.ListToolsParams{},
	) {
		if err != nil {
			return nil, err
		}

		data, err := json.Marshal(tool.InputSchema)
		if err != nil {
			return nil, err
		}

		var schema map[string]any

		err = json.Unmarshal(data, &schema)
		if err != nil {
			return nil, err
		}

		res = append(res, &McpTool{
			Name:        tool.Name,
			Description: tool.Description,
			Parameters:  schema,

			McpName:    name,
			McpSession: sess,
		})

	}

	return res, nil
}

type RemoteMcpConfig struct {
	Name     string
	Endpoint string
	Headers  map[string]string
}

type LocalMcpConfig struct {
	Name    string
	Command string
	Args    []string
	Workdir string
}

type McpType int

const (
	McpTypeRemote McpType = iota
	McpTypeLocal
)

func ConfigAllMcp(ctx context.Context, remote []*RemoteMcpConfig, local []*LocalMcpConfig, ag agent.Agent, connectCallBack func(tp McpType, name string)) error {
	for _, r := range remote {
		if connectCallBack != nil {
			connectCallBack(McpTypeRemote, r.Name)
		}
		sess, err := ConnectRemoteMcp(ctx, r.Name, r.Endpoint, r.Headers)
		if err != nil {
			return err
		}
		tools, err := GetToolsFromMcpSession(ctx, r.Name, sess)
		if err != nil {
			return err
		}
		err = LoadToolToAgent(tools, ag)
		if err != nil {
			return err
		}
	}

	for _, l := range local {
		if connectCallBack != nil {
			connectCallBack(McpTypeLocal, l.Name)
		}
		sess, err := ConnectLocalMcp(ctx, l.Name, l.Command, l.Args, l.Workdir)
		if err != nil {
			return err
		}
		tools, err := GetToolsFromMcpSession(ctx, l.Name, sess)
		if err != nil {
			return err
		}
		err = LoadToolToAgent(tools, ag)
		if err != nil {
			return err
		}
	}

	return nil
}
