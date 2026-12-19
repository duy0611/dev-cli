package agent

import (
	"bytes"
	"encoding/json"
	"fmt"

	"github.com/duy0611/dev-cli/internal/agentcfg"
)

// ompDir is omp's agent directory.
const ompDir = "${PI_CODING_AGENT_DIR:-$HOME/.omp/agent}"

// configureOmp merges MCP servers into mcp.json.
func configureOmp(v agentcfg.View) ([]Step, error) {
	var steps []Step
	if len(v.MCP) > 0 {
		steps = append(steps, Step{
			Desc: "omp: mcpServers in mcp.json",
			File: ompDir + "/mcp.json",
			Edit: func(cur []byte) ([]byte, error) { return mergeOmp(cur, v.MCP) },
		})
	}
	return append(steps, skillSteps("omp", ompDir+"/skills", v.Skills)...), nil
}

// ompServer is one mcpServers entry. A remote one names its type: omp infers
// http from a bare url only during file discovery. ${NAME} passes through for
// omp to expand from its environment.
type ompServer struct {
	Type    string            `json:"type,omitempty"`
	Command string            `json:"command,omitempty"`
	Args    []string          `json:"args,omitempty"`
	Env     map[string]string `json:"env,omitempty"`
	URL     string            `json:"url,omitempty"`
	Headers map[string]string `json:"headers,omitempty"`
}

// mergeOmp sets declared servers under mcpServers by name; other keys and
// servers round-trip.
func mergeOmp(current []byte, servers map[string]agentcfg.MCPServer) ([]byte, error) {
	doc := map[string]json.RawMessage{}
	if len(bytes.TrimSpace(current)) > 0 {
		if err := json.Unmarshal(current, &doc); err != nil {
			return nil, fmt.Errorf("mcp.json is not a JSON object: %w", err)
		}
		if doc == nil {
			doc = map[string]json.RawMessage{}
		}
	}
	existing := map[string]json.RawMessage{}
	if raw, ok := doc["mcpServers"]; ok {
		if err := json.Unmarshal(raw, &existing); err != nil {
			return nil, fmt.Errorf("mcp.json: mcpServers is not an object: %w", err)
		}
		if existing == nil {
			existing = map[string]json.RawMessage{}
		}
	}
	for _, name := range sortedKeys(servers) {
		s := servers[name]
		entry := ompServer{Command: s.Command, Args: s.Args, Env: s.Env, URL: s.URL, Headers: s.Headers}
		if s.Remote() {
			entry.Type = "http"
		}
		b, err := ompJSON(entry, "")
		if err != nil {
			return nil, err
		}
		existing[name] = b
	}
	b, err := ompJSON(existing, "")
	if err != nil {
		return nil, err
	}
	doc["mcpServers"] = b
	return ompJSON(doc, "  ")
}

// ompJSON encodes without HTML escaping, which would write a URL's ampersand
// as an escape sequence in a file the operator reads.
func ompJSON(v any, indent string) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", indent)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n")), nil
}
