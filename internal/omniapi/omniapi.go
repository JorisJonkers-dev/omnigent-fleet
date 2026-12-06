// Package omniapi is the small part of the Omnigent server API this tool uses: list hosts,
// create a session on a host or in a managed sandbox, send it a message, read its state, and
// read registered agents for drift. Field names follow the server's documented API at the pinned
// version (docs/architecture.md, "Omnigent API").
package omniapi

import (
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
	if err := c.get(ctx, "/v1/hosts", &out); err != nil {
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

// AgentConfig reads a registered agent's configuration, as the server stores it.
func (c *Client) AgentConfig(ctx context.Context, id string) (json.RawMessage, error) {
	var out json.RawMessage
	return out, c.get(ctx, "/v1/agents/"+url.PathEscape(id)+"/config", &out)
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
		if err := c.get(ctx, path, &page); err != nil {
			return nil, err
		}
		agents = append(agents, page.Data...)
		if !page.HasMore || page.LastID == "" || page.LastID == after {
			return agents, nil
		}
		after = page.LastID
	}
}

// get reads path into out; an empty answer leaves out as it is.
func (c *Client) get(ctx context.Context, path string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimSuffix(c.BaseURL, "/")+path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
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
		return &StatusError{Method: http.MethodGet, Path: path, Code: resp.StatusCode, Body: string(data)}
	}
	if len(data) == 0 {
		return nil
	}
	return json.Unmarshal(data, out)
}
