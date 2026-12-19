// Package agentcfg reads and validates the agents.yaml a project declares its
// agents' skills, MCP servers and plugins in. Turning it into commands is
// internal/agent's job.
package agentcfg

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/duy0611/dev-cli/internal/xpath"
	"github.com/tailscale/hujson"
	"go.yaml.in/yaml/v3"
)

// FileName is where a project declares its agents, relative to its folder.
const FileName = ".devcontainer/agents.yaml"

// agents are the ids this file has a section for. codex is absent on purpose:
// a codex: section is an unknown key.
var agents = []string{"claude", "goose", "hermes", "omp", "opencode"}

// Skill is one SKILL.md directory to place in an agent's skills directory.
type Skill struct {
	// Name is the directory the skill is placed in.
	Name string
	// Git, Ref and Path locate a skill cloned inside the container. Path is "."
	// for the repository root.
	Git  string
	Ref  string
	Path string
	// Archive is a local skill as a tar, read on the host at load; nil for git.
	Archive []byte
}

// MCPServer is one MCP server: local (Command) or remote (URL), never both.
// Values may carry ${NAME} references; see RewriteRefs.
type MCPServer struct {
	Command string            `yaml:"command"`
	Args    []string          `yaml:"args"`
	Env     map[string]string `yaml:"env"`
	URL     string            `yaml:"url"`
	Headers map[string]string `yaml:"headers"`
}

// Remote reports whether this is a server reached over the network.
func (m MCPServer) Remote() bool { return m.URL != "" }

// View is what one agent receives: the shared layer plus its own section.
type View struct {
	Skills       []Skill
	MCP          map[string]MCPServer
	Plugins      []string
	Marketplaces map[string]string
	// Config is opencode's own config document, used as the base for its
	// opencode.json. Nil when no config_file was declared.
	Config []byte
}

// Spec is a loaded, validated agents.yaml.
type Spec struct {
	shared   section
	sections map[string]*section
}

type section struct {
	skills       []Skill
	mcp          map[string]MCPServer
	plugins      []string
	marketplaces map[string]string
	config       []byte
}

// The raw shapes. Load decodes with KnownFields, so a key an agent lacks (such
// as hermes.plugins) is an error rather than ignored.
type rawSkill struct {
	Git  string `yaml:"git"`
	Ref  string `yaml:"ref"`
	Path string `yaml:"path"`
	// Nil when absent, so an empty list is told apart from none given.
	Paths []string `yaml:"paths"`
}

type rawClaude struct {
	Marketplaces map[string]string    `yaml:"marketplaces"`
	Plugins      []string             `yaml:"plugins"`
	Skills       []rawSkill           `yaml:"skills"`
	MCP          map[string]MCPServer `yaml:"mcp"`
}

type rawOpencode struct {
	ConfigFile string               `yaml:"config_file"`
	Plugins    []string             `yaml:"plugins"`
	Skills     []rawSkill           `yaml:"skills"`
	MCP        map[string]MCPServer `yaml:"mcp"`
}

// rawPlain is the section of an agent with only skills and MCP servers.
type rawPlain struct {
	Skills []rawSkill           `yaml:"skills"`
	MCP    map[string]MCPServer `yaml:"mcp"`
}

type rawFile struct {
	// A pointer so that a missing version is told apart from version: 0.
	Version  *int                 `yaml:"version"`
	Skills   []rawSkill           `yaml:"skills"`
	MCP      map[string]MCPServer `yaml:"mcp"`
	Claude   *rawClaude           `yaml:"claude"`
	Opencode *rawOpencode         `yaml:"opencode"`
	Hermes   *rawPlain            `yaml:"hermes"`
	Goose    *rawPlain            `yaml:"goose"`
	Omp      *rawPlain            `yaml:"omp"`
}

// Load reads and validates an agents.yaml. Every error names the file.
func Load(file string) (*Spec, error) {
	b, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	dec := yaml.NewDecoder(bytes.NewReader(b))
	dec.KnownFields(true)
	var raw rawFile
	if err := dec.Decode(&raw); err != nil {
		if errors.Is(err, io.EOF) {
			return nil, fmt.Errorf("%s: empty; it needs at least \"version: 1\"", file)
		}
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	if raw.Version == nil {
		return nil, fmt.Errorf("%s: version is required (version: 1)", file)
	}
	if *raw.Version != 1 {
		return nil, fmt.Errorf("%s: version %d is not one this dev reads (version: 1)", file, *raw.Version)
	}

	// Local skill paths resolve against the file, not the working directory.
	base := filepath.Dir(file)
	s := &Spec{sections: map[string]*section{}}
	if s.shared, err = buildSection(file, base, "", raw.Skills, raw.MCP); err != nil {
		return nil, err
	}
	if c := raw.Claude; c != nil {
		sec, err := buildSection(file, base, "claude.", c.Skills, c.MCP)
		if err != nil {
			return nil, err
		}
		for name := range c.Marketplaces {
			if err := xpath.ValidateName(name); err != nil {
				return nil, fmt.Errorf("%s: claude.marketplaces: %w", file, err)
			}
		}
		sec.plugins, sec.marketplaces = c.Plugins, c.Marketplaces
		s.sections["claude"] = &sec
	}
	if o := raw.Opencode; o != nil {
		sec, err := buildSection(file, base, "opencode.", o.Skills, o.MCP)
		if err != nil {
			return nil, err
		}
		sec.plugins = o.Plugins
		if o.ConfigFile != "" {
			if sec.config, err = loadConfigFile(file, base, o.ConfigFile); err != nil {
				return nil, err
			}
		}
		s.sections["opencode"] = &sec
	}
	for _, p := range []struct {
		id  string
		raw *rawPlain
	}{{"goose", raw.Goose}, {"hermes", raw.Hermes}, {"omp", raw.Omp}} {
		if p.raw == nil {
			continue
		}
		id := p.id
		sec, err := buildSection(file, base, id+".", p.raw.Skills, p.raw.MCP)
		if err != nil {
			return nil, err
		}
		s.sections[id] = &sec
	}

	// Per agent, across both layers: they share one skills directory.
	for _, id := range agents {
		v, ok := s.View(id)
		if !ok {
			continue
		}
		seen := map[string]bool{}
		for _, sk := range v.Skills {
			if seen[sk.Name] {
				return nil, fmt.Errorf("%s: duplicate skill %q for %s", file, sk.Name, id)
			}
			seen[sk.Name] = true
		}
	}
	return s, nil
}

// loadConfigFile reads one agent's own config document. It is validated here,
// before anything is created, so a typo fails create rather than a later exec.
func loadConfigFile(file, base, written string) ([]byte, error) {
	p := written
	if !filepath.IsAbs(p) {
		p = filepath.Join(base, p)
	}
	resolved, err := xpath.ResolveFile(p)
	if err != nil {
		return nil, fmt.Errorf("%s: opencode.config_file: %s: %w", file, written, err)
	}
	b, err := os.ReadFile(resolved)
	if err != nil {
		return nil, fmt.Errorf("%s: opencode.config_file: %s: %w", file, written, err)
	}
	std, err := hujson.Standardize(b)
	if err != nil {
		return nil, fmt.Errorf("%s: opencode.config_file: %s does not parse: %w", file, written, err)
	}
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(std, &doc); err != nil {
		return nil, fmt.Errorf("%s: opencode.config_file: %s is not a JSON object: %w", file, written, err)
	}
	// JSON null unmarshals into a nil map without an error.
	if doc == nil {
		return nil, fmt.Errorf("%s: opencode.config_file: %s is not a JSON object", file, written)
	}
	return std, nil
}

func buildSection(file, base, prefix string, skills []rawSkill, mcp map[string]MCPServer) (section, error) {
	var sec section
	for i, r := range skills {
		sk, err := buildSkills(base, r)
		if err != nil {
			return section{}, fmt.Errorf("%s: %sskills[%d]: %w", file, prefix, i, err)
		}
		sec.skills = append(sec.skills, sk...)
	}
	for name, m := range mcp {
		if err := validateMCP(name, m); err != nil {
			return section{}, fmt.Errorf("%s: %smcp.%s: %w", file, prefix, name, err)
		}
	}
	sec.mcp = mcp
	return sec, nil
}

// buildSkills expands one entry into the skills it names: several for a git
// entry with paths, one otherwise.
func buildSkills(base string, r rawSkill) ([]Skill, error) {
	if r.Paths == nil {
		sk, err := buildSkill(base, r)
		if err != nil {
			return nil, err
		}
		return []Skill{sk}, nil
	}
	switch {
	case r.Git == "":
		return nil, errors.New("paths only applies to a git skill; give each local skill its own entry")
	case r.Path != "":
		return nil, errors.New("give path or paths, not both")
	case len(r.Paths) == 0:
		return nil, errors.New("paths is empty; give at least one subdirectory")
	}
	out := make([]Skill, 0, len(r.Paths))
	for _, p := range r.Paths {
		sk, err := gitSkill(r.Git, r.Ref, p)
		if err != nil {
			return nil, err
		}
		out = append(out, sk)
	}
	return out, nil
}

func buildSkill(base string, r rawSkill) (Skill, error) {
	switch {
	case r.Git != "":
		return gitSkill(r.Git, r.Ref, r.Path)

	case r.Path != "":
		if r.Ref != "" {
			return Skill{}, errors.New("ref only applies to a git skill")
		}
		p := r.Path
		if !filepath.IsAbs(p) {
			p = filepath.Join(base, p)
		}
		// From the path as written: a symlinked skills/foo is still "foo".
		name := filepath.Base(filepath.Clean(p))
		if err := validSkillName(name); err != nil {
			return Skill{}, err
		}
		dir, err := xpath.Resolve(p)
		if err != nil {
			return Skill{}, err
		}
		if _, err := os.Stat(filepath.Join(dir, "SKILL.md")); err != nil {
			return Skill{}, fmt.Errorf("%s has no SKILL.md", r.Path)
		}
		archive, err := tarDir(dir)
		if err != nil {
			return Skill{}, err
		}
		return Skill{Name: name, Archive: archive}, nil

	default:
		return Skill{}, errors.New("give git or path")
	}
}

// gitSkill is one skill at subdirectory p of a repository, the root when p
// is empty.
func gitSkill(git, ref, p string) (Skill, error) {
	written := p
	if p == "" {
		p = "."
	}
	// IsLocal refuses absolute paths and ".." escapes: the path is spliced into
	// the container's copy of the clone.
	if !filepath.IsLocal(p) {
		return Skill{}, fmt.Errorf("path %q must stay inside the repository", written)
	}
	p = filepath.ToSlash(filepath.Clean(p))
	name := path.Base(p)
	if p == "." {
		name = strings.TrimSuffix(path.Base(git), ".git")
	}
	if err := validSkillName(name); err != nil {
		return Skill{}, err
	}
	return Skill{Name: name, Git: git, Ref: ref, Path: p}, nil
}

// validSkillName is xpath.ValidateName minus "." and "..": as a directory dev
// deletes and replaces, those would be the skills directory or its parent.
func validSkillName(name string) error {
	if name == "." || name == ".." {
		return fmt.Errorf("skill name %q is not a directory name; give a path ending in one", name)
	}
	return xpath.ValidateName(name)
}

func validateMCP(name string, m MCPServer) error {
	if err := xpath.ValidateName(name); err != nil {
		return err
	}
	switch {
	case m.Command != "" && m.URL != "":
		return errors.New("give command or url, not both")
	case m.Command == "" && m.URL == "":
		return errors.New("give command (a local server) or url (a remote one)")
	case m.Command != "" && len(m.Headers) > 0:
		return errors.New("headers only apply to a remote server")
	case m.URL != "" && (len(m.Args) > 0 || len(m.Env) > 0):
		return errors.New("args and env only apply to a local server")
	}
	return nil
}

// View projects the file onto one agent. False when nothing in it reaches that
// agent.
func (s *Spec) View(agent string) (View, bool) {
	if !slices.Contains(agents, agent) {
		return View{}, false
	}
	sec := s.sections[agent]
	if sec == nil && len(s.shared.skills) == 0 && len(s.shared.mcp) == 0 {
		return View{}, false
	}
	v := View{MCP: map[string]MCPServer{}}
	v.Skills = append(v.Skills, s.shared.skills...)
	maps.Copy(v.MCP, s.shared.mcp)
	if sec != nil {
		v.Skills = append(v.Skills, sec.skills...)
		// Copied after the shared layer, so a per-agent server wins.
		maps.Copy(v.MCP, sec.mcp)
		v.Plugins = sec.plugins
		v.Marketplaces = sec.marketplaces
		v.Config = sec.config
	}
	return v, true
}

// refPattern matches ${NAME} only. No agent resolves $NAME or defaults such as
// ${A:-b}, so those are left alone.
var refPattern = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*)\}`)

// envRefPattern is opencode's own reference syntax, used in a config_file.
var envRefPattern = regexp.MustCompile(`\{env:([A-Za-z_][A-Za-z0-9_]*)\}`)

// Refs lists the variables the file's MCP servers and opencode's config
// document reference, for warning about ones no workspace setting defines.
func (s *Spec) Refs() []string {
	seen := map[string]bool{}
	collect := func(v string) {
		for _, m := range refPattern.FindAllStringSubmatch(v, -1) {
			seen[m[1]] = true
		}
	}
	all := []section{s.shared}
	for _, sec := range s.sections {
		all = append(all, *sec)
	}
	for _, sec := range all {
		for _, m := range sec.mcp {
			collect(m.URL)
			for _, a := range m.Args {
				collect(a)
			}
			for _, v := range m.Env {
				collect(v)
			}
			for _, v := range m.Headers {
				collect(v)
			}
		}
		for _, m := range envRefPattern.FindAllSubmatch(sec.config, -1) {
			seen[string(m[1])] = true
		}
	}
	return slices.Sorted(maps.Keys(seen))
}

// RewriteRefs replaces every ${NAME} in s with to(NAME). Values are never
// substituted: tokens must not reach the file, the database or the state
// volume.
func RewriteRefs(s string, to func(name string) string) string {
	return refPattern.ReplaceAllStringFunc(s, func(m string) string {
		return to(refPattern.FindStringSubmatch(m)[1])
	})
}
