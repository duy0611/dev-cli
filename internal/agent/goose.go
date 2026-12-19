package agent

import (
	"bytes"
	"errors"
	"fmt"
	"slices"

	"github.com/duy0611/dev-cli/internal/agentcfg"
	"go.yaml.in/yaml/v3"
)

// gooseDir is goose's configuration directory. GOOSE_PATH_ROOT holds config,
// data and state side by side, so the config is one level below it, which no
// ${VAR:-default} form can say.
const gooseDir = `"$(if [ -n "$GOOSE_PATH_ROOT" ]; then printf %s "$GOOSE_PATH_ROOT/config"; ` +
	`else printf %s "$HOME/.config/goose"; fi)"`

// configureGoose merges MCP servers into config.yaml as extensions.
func configureGoose(v agentcfg.View) ([]Step, error) {
	var steps []Step
	if len(v.MCP) > 0 {
		// Converted now so that a server goose cannot express fails before any
		// step runs.
		if _, err := mergeGoose(nil, v.MCP); err != nil {
			return nil, err
		}
		steps = append(steps, Step{
			Desc: "goose: extensions in config.yaml",
			File: gooseDir + "/config.yaml",
			Edit: func(cur []byte) ([]byte, error) { return mergeGoose(cur, v.MCP) },
		})
	}
	return append(steps, skillSteps("goose", gooseDir+"/skills", v.Skills)...), nil
}

type gooseExtension struct {
	Enabled bool              `yaml:"enabled"`
	Type    string            `yaml:"type"`
	Name    string            `yaml:"name"`
	Cmd     string            `yaml:"cmd,omitempty"`
	Args    []string          `yaml:"args,omitempty"`
	URI     string            `yaml:"uri,omitempty"`
	Headers map[string]string `yaml:"headers,omitempty"`
	Envs    map[string]string `yaml:"envs,omitempty"`
	EnvKeys []string          `yaml:"env_keys,omitempty"`
}

// gooseExtensionFor converts one server. goose expands ${NAME} only in uri and
// headers, and only from the extension's own envs and env_keys; env_keys reads
// the process environment. So a referenced name becomes an env_keys entry, and
// a reference anywhere goose would pass through literally is refused.
func gooseExtensionFor(name string, s agentcfg.MCPServer) (gooseExtension, error) {
	refused := func(where string) error {
		return fmt.Errorf("mcp server %q: goose cannot resolve a ${NAME} in %s; "+
			"declare the server for goose under goose.mcp", name, where)
	}
	ext := gooseExtension{Enabled: true, Name: name}
	if s.Remote() {
		ext.Type, ext.URI, ext.Headers = "streamable_http", s.URL, s.Headers
		ext.EnvKeys = append(ext.EnvKeys, refNames(s.URL)...)
		for _, k := range sortedKeys(s.Headers) {
			ext.EnvKeys = append(ext.EnvKeys, refNames(s.Headers[k])...)
		}
	} else {
		ext.Type, ext.Cmd = "stdio", s.Command
		if len(refNames(s.Command)) > 0 {
			return ext, refused("its command")
		}
		for _, a := range s.Args {
			if len(refNames(a)) > 0 {
				return ext, refused("its args")
			}
		}
		for _, k := range sortedKeys(s.Env) {
			val := s.Env[k]
			switch {
			case val == "${"+k+"}":
				ext.EnvKeys = append(ext.EnvKeys, k)
			case len(refNames(val)) > 0:
				return ext, refused("env " + k + " unless the value is exactly ${" + k + "}")
			default:
				if ext.Envs == nil {
					ext.Envs = map[string]string{}
				}
				ext.Envs[k] = val
			}
		}
	}
	slices.Sort(ext.EnvKeys)
	ext.EnvKeys = slices.Compact(ext.EnvKeys)
	return ext, nil
}

func refNames(s string) []string {
	var out []string
	agentcfg.RewriteRefs(s, func(n string) string { out = append(out, n); return "" })
	return out
}

// mergeGoose sets declared servers under extensions by name, keeping the
// operator's comments and other keys.
func mergeGoose(current []byte, servers map[string]agentcfg.MCPServer) ([]byte, error) {
	var doc yaml.Node
	if len(bytes.TrimSpace(current)) > 0 {
		if err := yaml.Unmarshal(current, &doc); err != nil {
			return nil, fmt.Errorf("config.yaml does not parse: %w", err)
		}
	}
	if doc.Kind != yaml.DocumentNode || len(doc.Content) == 0 {
		doc = yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{{Kind: yaml.MappingNode, Tag: "!!map"}}}
	}
	root := doc.Content[0]
	if root.Kind != yaml.MappingNode {
		return nil, errors.New("config.yaml is not a mapping")
	}
	exts, err := mappingUnder(root, "extensions")
	if err != nil {
		return nil, err
	}
	for _, name := range sortedKeys(servers) {
		ext, err := gooseExtensionFor(name, servers[name])
		if err != nil {
			return nil, err
		}
		var val yaml.Node
		if err := val.Encode(ext); err != nil {
			return nil, err
		}
		if ext.Type == "stdio" && len(ext.Args) == 0 {
			// goose's schema requires args, and omitempty would drop it.
			val.Content = append(val.Content,
				&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "args"},
				&yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq", Style: yaml.FlowStyle})
		}
		setKey(exts, name, &val)
	}

	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(&doc); err != nil {
		return nil, err
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
