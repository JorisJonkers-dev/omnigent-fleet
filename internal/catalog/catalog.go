// Package catalog checks the policy's model ids against catalogs that others maintain: models.dev
// for the clients' own providers, and the gateway's model list for the gateway routes. A model a
// provider retired fails the check before a worker is sent to it.
package catalog

import (
	"encoding/json"
	"fmt"
	"slices"

	"github.com/JorisJonkers-dev/omnigent-fleet/internal/policy"
)

// modelsDev is the part of models.dev's api.json the check reads.
type modelsDev map[string]struct {
	Models map[string]struct {
		Status   string `json:"status"`
		ToolCall bool   `json:"tool_call"`
	} `json:"models"`
}

// gatewayList is an OpenAI-compatible GET /v1/models answer.
type gatewayList struct {
	Data []struct {
		ID string `json:"id"`
	} `json:"data"`
}

// Problem is one model id a catalog does not vouch for.
type Problem struct {
	Route string
	Model string
	Why   string
}

func (p Problem) String() string { return p.Route + ": " + p.Model + ": " + p.Why }

// Check returns every model of a route that is not disabled, and names models, which its catalog lacks, marks
// deprecated, or serves without tool calls. A native route is checked against models.dev under
// its client provider; a gateway route against the gateway's list, when one is given. A route
// with neither is not checked and is reported in skipped.
func Check(p policy.Policy, modelsDevJSON, gatewayJSON []byte) (problems []Problem, skipped []string, err error) {
	var dev modelsDev
	if err := json.Unmarshal(modelsDevJSON, &dev); err != nil {
		return nil, nil, fmt.Errorf("models.dev catalog: %w", err)
	}
	gw, err := GatewayIDs(gatewayJSON)
	if err != nil {
		return nil, nil, err
	}
	for _, r := range p.Routes.Routes {
		if r.Status == "disabled" || len(r.Models) == 0 {
			continue
		}
		switch {
		case r.Native != nil && r.Native.Provider != "":
			problems = append(problems, checkDev(r, dev)...)
		case r.Gateway != nil && gatewayJSON != nil:
			problems = append(problems, checkGateway(r, gw)...)
		default:
			skipped = append(skipped, r.ID)
		}
	}
	return problems, skipped, nil
}

func checkDev(r policy.Route, dev modelsDev) []Problem {
	var out []Problem
	provider := dev[r.Native.Provider].Models
	for _, m := range r.Models {
		entry, ok := provider[m]
		switch {
		case !ok:
			out = append(out, Problem{r.ID, m, "models.dev does not list it under " + r.Native.Provider})
		case entry.Status == "deprecated":
			out = append(out, Problem{r.ID, m, "models.dev marks it deprecated"})
		case !entry.ToolCall:
			out = append(out, Problem{r.ID, m, "models.dev says it has no tool calls"})
		}
	}
	return out
}

// GatewayIDs reads the model ids of a gateway's GET /v1/models answer, prefix and all; nil JSON
// means none was given, and nil is returned for it.
func GatewayIDs(gatewayJSON []byte) ([]string, error) {
	if gatewayJSON == nil {
		return nil, nil
	}
	var list gatewayList
	if err := json.Unmarshal(gatewayJSON, &list); err != nil {
		return nil, fmt.Errorf("gateway model list: %w", err)
	}
	ids := make([]string, 0, len(list.Data))
	for _, m := range list.Data {
		ids = append(ids, m.ID)
	}
	return ids, nil
}

func checkGateway(r policy.Route, gw []string) []Problem {
	var out []Problem
	for _, m := range r.Models {
		if !slices.Contains(gw, r.Gateway.ModelPrefix+m) {
			out = append(out, Problem{r.ID, r.Gateway.ModelPrefix + m, "the gateway does not list it"})
		}
	}
	return out
}

// Providers is every usable model id of each provider, by provider id: an id models.dev marks
// deprecated, or serves without tool calls, is left out. Dispatch picks a family's newest model
// from it, so no hand-kept model list can go stale.
func Providers(modelsDevJSON []byte) (map[string][]string, error) {
	var dev modelsDev
	if err := json.Unmarshal(modelsDevJSON, &dev); err != nil {
		return nil, fmt.Errorf("models.dev catalog: %w", err)
	}
	out := make(map[string][]string, len(dev))
	for provider, entries := range dev {
		ids := make([]string, 0, len(entries.Models))
		for id, entry := range entries.Models {
			if entry.Status == "deprecated" || !entry.ToolCall {
				continue
			}
			ids = append(ids, id)
		}
		out[provider] = ids
	}
	return out, nil
}
