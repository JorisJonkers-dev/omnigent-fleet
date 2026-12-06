// Package omniapi is the small part of the Omnigent server API this tool uses: list hosts,
// create a session on a host or in a managed sandbox, send it a message, read its state, and
// read registered agents for drift. Field names follow the server's documented API at the pinned
// version (docs/architecture.md, "Omnigent API").
package omniapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// Client talks to one Omnigent server.
type Client struct {
	BaseURL string
	// Token is sent as a bearer token. Empty sends none.
	Token string
	HTTP  *http.Client
}

// Host is one connected host.
type Host struct {
	ID     string `json:"host_id"`
	Name   string `json:"name"`
	Online *bool  `json:"online,omitempty"`
	// Status is the server's word for the connection, "online" or another state.
	Status string `json:"status,omitempty"`
}

// SessionRequest creates a session. Exactly one of HostID (a connected host, with an absolute
// workspace path on it) and HostType "managed" (a clone URL as the workspace) is set.
type SessionRequest struct {
	AgentID  string `json:"agent_id"`
	Title    string `json:"title"`
	HostID   string `json:"host_id,omitempty"`
	HostType string `json:"host_type,omitempty"`
	// Workspace is an absolute path on the host, or a clone URL for a managed session.
	Workspace string `json:"workspace"`
	// ModelOverride is the model this session runs. Empty leaves the bundle's model, and a bundle
	// pins none: dispatch chooses one per job, from the live catalogs.
	ModelOverride string `json:"model_override,omitempty"`
	// ReasoningEffort is how hard the chosen model may think; empty leaves the harness's default.
	ReasoningEffort string `json:"reasoning_effort,omitempty"`
}

// Session is a session's state.
type Session struct {
	ID           string `json:"id"`
	Status       string `json:"status"`
	RunnerOnline bool   `json:"runner_online"`
}

// Agent is one registered agent.
type Agent struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// StatusError is a response outside 2xx.
type StatusError struct {
	Method, Path string
	Code         int
	Body         string
}

func (e *StatusError) Error() string {
	return fmt.Sprintf("%s %s: %d %s", e.Method, e.Path, e.Code, strings.TrimSpace(e.Body))
}

// Hosts lists the connected hosts the server knows.
func (c *Client) Hosts(ctx context.Context) ([]Host, error) {
	var out struct {
		Hosts []Host `json:"hosts"`
	}
	if err := c.do(ctx, http.MethodGet, "/v1/hosts", nil, &out); err != nil {
		return nil, err
	}
	// Omnigent 0.24 reports the connection as status; Online is derived from it when absent.
	for i := range out.Hosts {
		if h := &out.Hosts[i]; h.Online == nil && h.Status != "" {
			online := h.Status == "online"
			h.Online = &online
		}
	}
	return out.Hosts, nil
}

// CreateSession creates a session and returns its id.
func (c *Client) CreateSession(ctx context.Context, req SessionRequest) (string, error) {
	var out struct {
		ID string `json:"id"`
	}
	return out.ID, c.do(ctx, http.MethodPost, "/v1/sessions", req, &out)
}

// SendMessage queues one user message on a session.
func (c *Client) SendMessage(ctx context.Context, sessionID, text string) error {
	body := map[string]any{
		"type": "message",
		"data": map[string]any{
			"role":    "user",
			"content": []map[string]string{{"type": "input_text", "text": text}},
		},
	}
	return c.do(ctx, http.MethodPost, "/v1/sessions/"+url.PathEscape(sessionID)+"/events", body, nil)
}

// Interrupt asks a session's runner to stop its current turn.
func (c *Client) Interrupt(ctx context.Context, sessionID string) error {
	return c.do(ctx, http.MethodPost, "/v1/sessions/"+url.PathEscape(sessionID)+"/events", map[string]string{"type": "interrupt"}, nil)
}

// Session reads a session's state.
func (c *Client) Session(ctx context.Context, id string) (Session, error) {
	var out Session
	return out, c.do(ctx, http.MethodGet, "/v1/sessions/"+url.PathEscape(id), nil, &out)
}

// AgentConfig reads a registered agent's configuration, as the server stores it.
func (c *Client) AgentConfig(ctx context.Context, id string) (json.RawMessage, error) {
	var out json.RawMessage
	return out, c.do(ctx, http.MethodGet, "/v1/agents/"+url.PathEscape(id)+"/config", nil, &out)
}

// Agents lists the caller's own agents, the ones `omnigent agent add` installs, page by page.
// The server's built-in agents are not in this scope.
func (c *Client) Agents(ctx context.Context) ([]Agent, error) {
	var agents []Agent
	after := ""
	for {
		path := "/v1/agents?scope=user&limit=100"
		if after != "" {
			path += "&after=" + url.QueryEscape(after)
		}
		var page struct {
			Data    []Agent `json:"data"`
			HasMore bool    `json:"has_more"`
			LastID  string  `json:"last_id"`
		}
		if err := c.do(ctx, http.MethodGet, path, nil, &page); err != nil {
			return nil, err
		}
		agents = append(agents, page.Data...)
		if !page.HasMore || page.LastID == "" || page.LastID == after {
			return agents, nil
		}
		after = page.LastID
	}
}

func (c *Client) do(ctx context.Context, method, path string, in, out any) error {
	var body io.Reader
	if in != nil {
		data, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimSuffix(c.BaseURL, "/")+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode/100 != 2 {
		return &StatusError{Method: method, Path: path, Code: resp.StatusCode, Body: string(data)}
	}
	if out == nil || len(data) == 0 {
		return nil
	}
	return json.Unmarshal(data, out)
}
