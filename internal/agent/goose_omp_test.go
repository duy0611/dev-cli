package agent

import (
	"bytes"
	"encoding/json"
	"os/exec"
	"reflect"
	"strings"
	"testing"

	"github.com/duy0611/dev-cli/internal/agentcfg"
	"go.yaml.in/yaml/v3"
)

// goose expands references only in uri and headers, and only from envs and
// env_keys, so these are the shapes it can take.
var gooseServers = map[string]agentcfg.MCPServer{
	"ctx": {Command: "npx", Env: map[string]string{"K": "${K}", "H": "$HOME"}},
	"web": {URL: "https://x/${REGION}/mcp", Headers: map[string]string{"Authorization": "Bearer ${T}"}},
}

type gooseExt struct {
	Enabled bool              `yaml:"enabled"`
	Type    string            `yaml:"type"`
	Name    string            `yaml:"name"`
	Cmd     string            `yaml:"cmd"`
	Args    []string          `yaml:"args"`
	Envs    map[string]string `yaml:"envs"`
	EnvKeys []string          `yaml:"env_keys"`
	URI     string            `yaml:"uri"`
	Headers map[string]string `yaml:"headers"`
}

func TestMergeGoose(t *testing.T) {
	current := []byte("# mine\nGOOSE_PROVIDER: anthropic\nextensions:\n  developer:\n    enabled: true\n    type: builtin  # keep\n")
	out, err := mergeGoose(current, gooseServers)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"# mine", "GOOSE_PROVIDER: anthropic", "# keep", "developer:"} {
		if !strings.Contains(string(out), want) {
			t.Errorf("lost %q:\n%s", want, out)
		}
	}
	var doc struct {
		Extensions map[string]gooseExt `yaml:"extensions"`
	}
	if err := yaml.Unmarshal(out, &doc); err != nil {
		t.Fatal(err)
	}

	ctx := doc.Extensions["ctx"]
	if !ctx.Enabled || ctx.Type != "stdio" || ctx.Name != "ctx" || ctx.Cmd != "npx" {
		t.Errorf("ctx = %+v", ctx)
	}
	// args is required by goose's schema even when empty.
	if ctx.Args == nil || len(ctx.Args) != 0 {
		t.Errorf("ctx args = %#v, want an empty list", ctx.Args)
	}
	// A reference becomes an env_keys entry, read from the process; a plain
	// value stays literal.
	if !reflect.DeepEqual(ctx.EnvKeys, []string{"K"}) || !reflect.DeepEqual(ctx.Envs, map[string]string{"H": "$HOME"}) {
		t.Errorf("ctx envs = %v, env_keys = %v", ctx.Envs, ctx.EnvKeys)
	}

	web := doc.Extensions["web"]
	if !web.Enabled || web.Type != "streamable_http" || web.URI != "https://x/${REGION}/mcp" ||
		web.Headers["Authorization"] != "Bearer ${T}" {
		t.Errorf("web = %+v", web)
	}
	if !reflect.DeepEqual(web.EnvKeys, []string{"REGION", "T"}) {
		t.Errorf("web env_keys = %v, want every referenced name", web.EnvKeys)
	}
}

func TestMergeGooseRefusesWhatItCannotExpand(t *testing.T) {
	for name, srv := range map[string]agentcfg.MCPServer{
		"args":    {Command: "npx", Args: []string{"--key=${K}"}},
		"command": {Command: "${BIN}"},
		"renamed": {Command: "npx", Env: map[string]string{"API_KEY": "${K}"}},
		"partial": {Command: "npx", Env: map[string]string{"K": "x-${K}"}},
	} {
		_, err := mergeGoose(nil, map[string]agentcfg.MCPServer{name: srv})
		if err == nil {
			t.Errorf("%s: accepted %+v", name, srv)
			continue
		}
		if !strings.Contains(err.Error(), name) || !strings.Contains(err.Error(), "goose") {
			t.Errorf("%s: error %q does not name the server and goose", name, err)
		}
	}
}

func TestMergeOmp(t *testing.T) {
	current := []byte(`{"disabledServers": ["x"], "mcpServers": {"hand": {"command": "y"}}}`)
	out, err := mergeOmp(current, testServers)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Disabled []string                  `json:"disabledServers"`
		Servers  map[string]map[string]any `json:"mcpServers"`
	}
	if err := json.Unmarshal(out, &doc); err != nil {
		t.Fatalf("output is not JSON: %v\n%s", err, out)
	}
	if len(doc.Disabled) != 1 || doc.Servers["hand"] == nil {
		t.Errorf("unowned entries were lost: %s", out)
	}
	ctx := doc.Servers["ctx"]
	if ctx["command"] != "npx" || ctx["url"] != nil {
		t.Errorf("ctx = %v", ctx)
	}
	// omp expands ${NAME} itself, from its own environment.
	if args, _ := ctx["args"].([]any); len(args) != 3 || args[2] != "--key=${K}" {
		t.Errorf("ctx args = %v", ctx["args"])
	}
	web := doc.Servers["web"]
	if web["type"] != "http" || web["url"] != "https://x/${REGION}/mcp" || web["command"] != nil {
		t.Errorf("web = %v", web)
	}
}

func TestGooseAndOmpMergesAreIdempotent(t *testing.T) {
	g1, err := mergeGoose([]byte("x: 1\n"), gooseServers)
	if err != nil {
		t.Fatal(err)
	}
	g2, err := mergeGoose(g1, gooseServers)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(g1, g2) {
		t.Errorf("goose drifted:\n%s\n---\n%s", g1, g2)
	}
	o1, err := mergeOmp(nil, testServers)
	if err != nil {
		t.Fatal(err)
	}
	o2, err := mergeOmp(o1, testServers)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(o1, o2) {
		t.Errorf("omp drifted:\n%s\n---\n%s", o1, o2)
	}
}

func TestGooseAndOmpSteps(t *testing.T) {
	skills := []agentcfg.Skill{{Name: "s", Archive: []byte("t")}}

	g, err := configureGoose(agentcfg.View{MCP: gooseServers, Skills: skills})
	if err != nil {
		t.Fatal(err)
	}
	if len(g) != 2 || g[0].File != gooseDir+"/config.yaml" || !strings.Contains(g[1].Cmd[2], gooseDir+"/skills/s") {
		t.Errorf("goose steps = %+v", g)
	}

	o, err := configureOmp(agentcfg.View{MCP: testServers, Skills: skills})
	if err != nil {
		t.Fatal(err)
	}
	if len(o) != 2 || o[0].File != "${PI_CODING_AGENT_DIR:-$HOME/.omp/agent}/mcp.json" ||
		!strings.Contains(o[1].Cmd[2], "${PI_CODING_AGENT_DIR:-$HOME/.omp/agent}/skills/s") {
		t.Errorf("omp steps = %+v", o)
	}

	g, _ = configureGoose(agentcfg.View{})
	o, _ = configureOmp(agentcfg.View{})
	if len(g) != 0 || len(o) != 0 {
		t.Errorf("empty views produced steps: %+v %+v", g, o)
	}
}

// goose puts its config under $GOOSE_PATH_ROOT/config, not $GOOSE_PATH_ROOT,
// so the expression is checked in a real shell for both cases.
func TestGooseDirExpands(t *testing.T) {
	for _, tc := range []struct{ root, want string }{
		{"/var/dev-state/goose", "/var/dev-state/goose/config"},
		{"", "/home/u/.config/goose"},
	} {
		cmd := exec.Command("sh", "-c", `d=`+gooseDir+`; printf %s "$d"`)
		cmd.Env = []string{"HOME=/home/u", "GOOSE_PATH_ROOT=" + tc.root}
		b, err := cmd.Output()
		if err != nil {
			t.Fatal(err)
		}
		if out := string(b); out != tc.want {
			t.Errorf("GOOSE_PATH_ROOT=%q: dir = %q, want %q", tc.root, out, tc.want)
		}
	}
}

// A config file that holds only a null document is an empty one.
func TestMergeGooseAndHermesOverANullDocument(t *testing.T) {
	for _, cur := range []string{"---\n", "null\n", "~\n"} {
		if _, err := mergeGoose([]byte(cur), gooseServers); err != nil {
			t.Errorf("goose over %q: %v", cur, err)
		}
		if _, err := mergeHermes([]byte(cur), testServers); err != nil {
			t.Errorf("hermes over %q: %v", cur, err)
		}
	}
}

func TestMergeGooseKeepsArgs(t *testing.T) {
	out, err := mergeGoose(nil, map[string]agentcfg.MCPServer{"fs": {Command: "npx", Args: []string{"-y", "fs"}}})
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Extensions map[string]gooseExt `yaml:"extensions"`
	}
	if err := yaml.Unmarshal(out, &doc); err != nil {
		t.Fatal(err)
	}
	if got := doc.Extensions["fs"].Args; !reflect.DeepEqual(got, []string{"-y", "fs"}) {
		t.Errorf("args = %v\n%s", got, out)
	}
	if strings.Count(string(out), "args:") != 1 {
		t.Errorf("args written twice:\n%s", out)
	}
}

func TestMergeOmpLeavesURLsReadable(t *testing.T) {
	out, err := mergeOmp(nil, map[string]agentcfg.MCPServer{"w": {URL: "https://h/?a=1&b=2"}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), "https://h/?a=1&b=2") {
		t.Errorf("url escaped:\n%s", out)
	}
}

func TestMergeOmpRefusesOtherShapes(t *testing.T) {
	for _, cur := range []string{"[]", `{"mcpServers": []}`} {
		if _, err := mergeOmp([]byte(cur), testServers); err == nil {
			t.Errorf("accepted %s", cur)
		}
	}
	if _, err := mergeOmp([]byte(`{"mcpServers": null}`), testServers); err != nil {
		t.Errorf("null mcpServers: %v", err)
	}
}
