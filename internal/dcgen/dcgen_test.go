package dcgen

import (
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The catalog's shape is checked here, since a bad feature reference only fails
// at image build.
func TestCatalogEntriesAreWellFormed(t *testing.T) {
	for _, tool := range Catalog() {
		if tool.ID == "" || tool.Summary == "" {
			t.Errorf("%+v: every entry needs an id and a summary", tool)
		}
		set := 0
		for _, v := range []string{tool.Feature, tool.Apt, tool.Npm} {
			if v != "" {
				set++
			}
		}
		if set != 1 {
			t.Errorf("%s: exactly one of Feature, Apt and Npm must be set", tool.ID)
		}
		if (tool.Apt != "" || tool.Npm != "") && tool.Options != nil {
			t.Errorf("%s: a package tool has nowhere to put options", tool.ID)
		}
	}
}

func TestLookupFindsAndRejects(t *testing.T) {
	if _, ok := Lookup("node"); !ok {
		t.Error("Lookup(node) found nothing")
	}
	if _, ok := Lookup("nope"); ok {
		t.Error("Lookup(nope) found something")
	}
}

// Sorted, so listing is stable.
func TestCatalogIsSorted(t *testing.T) {
	got := Catalog()
	for i := 1; i < len(got); i++ {
		if got[i-1].ID >= got[i].ID {
			t.Fatalf("catalog is not sorted: %s before %s", got[i-1].ID, got[i].ID)
		}
	}
}

// opencode needs a node runtime, so its requirement must be declared.
func TestOpencodeDependsOnNode(t *testing.T) {
	tool, ok := Lookup("opencode")
	if !ok {
		t.Fatal("no opencode in the catalog")
	}
	if len(tool.Requires) != 1 || tool.Requires[0] != "node" {
		t.Errorf("opencode.Requires = %v, want [node]", tool.Requires)
	}
}

// The go feature's default also compiles gopls, staticcheck, dlv and others
// from source, which dominates the image build.
func TestGoSkipsTheFeaturesTools(t *testing.T) {
	got, err := Render("g", []string{"go"}, Mount{}, State{})
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	if !strings.Contains(got, `"ghcr.io/devcontainers/features/go:1": {
      "installGoTools": false
    }`) {
		t.Errorf("go feature does not switch its tools off:\n%s", got)
	}
}

// The stored string must be byte-stable.
func TestRenderIsExactAndStable(t *testing.T) {
	got, err := Render("demo", []string{"node", "yq"}, Mount{}, State{})
	if err != nil {
		t.Fatalf("Render: %v", err)
	}

	want := `{
  "features": {
    "ghcr.io/devcontainers-extra/features/apt-get-packages:1": {
      "packages": "yq"
    },
    "ghcr.io/devcontainers/features/node:2": {}
  },
  "image": "mcr.microsoft.com/devcontainers/base:1-ubuntu-24.04",
  "name": "demo",
  "remoteUser": "vscode"
}
`
	if got != want {
		t.Errorf("Render =\n%s\nwant\n%s", got, want)
	}

	again, err := Render("demo", []string{"yq", "node"}, Mount{}, State{})
	if err != nil {
		t.Fatalf("Render again: %v", err)
	}
	if again != got {
		t.Error("Render depends on the order of its input")
	}
}

// A bare Ubuntu container has no features key.
func TestRenderWithNoToolsOmitsFeatures(t *testing.T) {
	got, err := Render("bare", nil, Mount{}, State{})
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	if strings.Contains(got, "features") {
		t.Errorf("Render with no tools emitted a features key:\n%s", got)
	}
}

// kubectl and helm share one feature, so a second entry would overwrite the
// first.
func TestKubectlAndHelmShareOneFeature(t *testing.T) {
	both, err := Render("k", []string{"kubectl", "helm"}, Mount{}, State{})
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	if strings.Count(both, kubeFeature) != 1 {
		t.Errorf("the shared feature appears more than once:\n%s", both)
	}
	if strings.Contains(both, `"helm": "none"`) {
		t.Error("helm was asked for and disabled")
	}

	// The feature defaults all three on, so unselected ones are turned off
	// explicitly.
	only, err := Render("k", []string{"kubectl"}, Mount{}, State{})
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	if !strings.Contains(only, `"helm": "none"`) {
		t.Errorf("kubectl alone installed helm too:\n%s", only)
	}
	if !strings.Contains(only, `"minikube": "none"`) {
		t.Errorf("minikube is never asked for and must be off:\n%s", only)
	}
}

func TestRenderRejectsAnUnknownTool(t *testing.T) {
	if _, err := Render("x", []string{"node", "kubctl"}, Mount{}, State{}); err == nil {
		t.Fatal("Render accepted a misspelled tool")
	} else if !strings.Contains(err.Error(), "kubctl") {
		t.Errorf("error %q does not name the offending id", err)
	}
}

// Requirement chains are tested against their own catalog.
func TestResolveAddsRequirements(t *testing.T) {
	saved := catalog
	t.Cleanup(func() { catalog = saved })
	catalog = []Tool{
		{ID: "base", Summary: "base", Apt: "base"},
		{ID: "mid", Summary: "mid", Apt: "mid", Requires: []string{"base"}},
		{ID: "top", Summary: "top", Apt: "top", Requires: []string{"mid"}},
	}

	got, err := Resolve([]string{"top"})
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	want := []string{"base", "mid", "top"}
	if !slices.Equal(got, want) {
		t.Errorf("Resolve = %v, want %v", got, want)
	}
}

func TestResolveDeduplicates(t *testing.T) {
	got, err := Resolve([]string{"yq", "yq", "node"})
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if !slices.Equal(got, []string{"node", "yq"}) {
		t.Errorf("Resolve = %v, want [node yq]", got)
	}
}

// The tool set is derived from the stored document, so rebuild --tools must
// read it back.
func TestToolsOfRoundTrips(t *testing.T) {
	want := []string{"claude-code", "helm", "kubectl", "node", "opencode", "yq"}
	cfg, err := Render("demo", want, Mount{}, State{})
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	got, err := ToolsOf(cfg)
	if err != nil {
		t.Fatalf("ToolsOf: %v", err)
	}
	if !slices.Equal(got, want) {
		t.Errorf("ToolsOf = %v, want %v", got, want)
	}
}

// An unrecognised feature is ignored, not an error.
func TestToolsOfIgnoresUnknownFeatures(t *testing.T) {
	const cfg = `{
  "features": {
    "ghcr.io/someone/else:1": {},
    "ghcr.io/devcontainers/features/node:2": {}
  }
}`
	got, err := ToolsOf(cfg)
	if err != nil {
		t.Fatalf("ToolsOf: %v", err)
	}
	if !slices.Equal(got, []string{"node"}) {
		t.Errorf("ToolsOf = %v, want [node]", got)
	}
}

func TestToolsOfRejectsBrokenJSON(t *testing.T) {
	if _, err := ToolsOf("{not json"); err == nil {
		t.Fatal("ToolsOf accepted a document that is not JSON")
	}
}

// A folderless container names a volume and the path it appears at.
// workspaceFolder is required, otherwise the CLI derives it from the temporary
// directory and it changes every run.
func TestRenderWithAVolumeNamesBothFields(t *testing.T) {
	got, err := Render("scratch", nil, Mount{Volume: "dev-ws-scratch", Folder: "/workspaces/scratch"}, State{})
	if err != nil {
		t.Fatalf("Render: %v", err)
	}

	want := `{
  "image": "mcr.microsoft.com/devcontainers/base:1-ubuntu-24.04",
  "name": "scratch",
  "postCreateCommand": "sudo chown vscode:vscode /workspaces/scratch",
  "remoteUser": "vscode",
  "workspaceFolder": "/workspaces/scratch",
  "workspaceMount": "source=dev-ws-scratch,target=/workspaces/scratch,type=volume"
}
`
	if got != want {
		t.Errorf("Render =\n%s\nwant\n%s", got, want)
	}
}

// The zero Mount is a folder-backed container: emitting a field would override
// the CLI's bind.
func TestRenderWithoutAVolumeOmitsBothFields(t *testing.T) {
	got, err := Render("demo", nil, Mount{}, State{})
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	for _, key := range []string{"workspaceMount", "workspaceFolder", "postCreateCommand"} {
		if strings.Contains(got, key) {
			t.Errorf("a folder container's document carries %s:\n%s", key, got)
		}
	}
}

// A round trip that drops the mount would leave the next up with an empty
// workspace.
func TestToolsOfSurvivesAVolumeDocument(t *testing.T) {
	cfg, err := Render("scratch", []string{"yq"}, Mount{Volume: "dev-ws-scratch", Folder: "/workspaces/scratch"}, State{})
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	got, err := ToolsOf(cfg)
	if err != nil {
		t.Fatalf("ToolsOf: %v", err)
	}
	if !slices.Equal(got, []string{"yq"}) {
		t.Errorf("ToolsOf = %v, want [yq]", got)
	}
}

// A state-persisting container names the volume, points agents at it, and
// chowns it.
func TestRenderWithStateNamesMountAndEnv(t *testing.T) {
	got, err := Render("api", nil, Mount{}, State{Volume: "dev-ws-api-state"})
	if err != nil {
		t.Fatalf("Render: %v", err)
	}

	want := `{
  "containerEnv": {
    "CLAUDE_CONFIG_DIR": "/var/dev-state/claude",
    "CODEX_HOME": "/var/dev-state/codex",
    "GIT_CONFIG_GLOBAL": "/var/dev-state/gitconfig",
    "GOOSE_PATH_ROOT": "/var/dev-state/goose",
    "HERMES_HOME": "/var/dev-state/hermes",
    "OPENCODE_CONFIG_DIR": "/var/dev-state/opencode",
    "PI_CODING_AGENT_DIR": "/var/dev-state/omp"
  },
  "image": "mcr.microsoft.com/devcontainers/base:1-ubuntu-24.04",
  "mounts": [
    "source=dev-ws-api-state,target=/var/dev-state,type=volume"
  ],
  "name": "api",
  "postCreateCommand": "sudo chown vscode:vscode /var/dev-state",
  "remoteUser": "vscode"
}
`
	if got != want {
		t.Errorf("Render =\n%s\nwant\n%s", got, want)
	}
}

// The zero State creates no volume.
func TestRenderWithoutStateOmitsMountAndEnv(t *testing.T) {
	got, err := Render("demo", nil, Mount{}, State{})
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	for _, key := range []string{"mounts", "containerEnv", "dev-state"} {
		if strings.Contains(got, key) {
			t.Errorf("a container with no state carries %s:\n%s", key, got)
		}
	}
}

// Two chowns must both be kept, since postCreateCommand is a single string.
func TestRenderChownsBothVolumes(t *testing.T) {
	got, err := Render("scratch", nil,
		Mount{Volume: "dev-ws-scratch", Folder: "/workspaces/scratch"},
		State{Volume: "dev-ws-scratch-state"})
	if err != nil {
		t.Fatalf("Render: %v", err)
	}

	var doc struct {
		PostCreate string `json:"postCreateCommand"`
	}
	if err := json.Unmarshal([]byte(got), &doc); err != nil {
		t.Fatalf("unmarshalling the rendered document: %v", err)
	}
	for _, dir := range []string{"/workspaces/scratch", StateDir} {
		if !strings.Contains(doc.PostCreate, dir) {
			t.Errorf("postCreateCommand %q does not chown %s", doc.PostCreate, dir)
		}
	}
	// && so a failed chown stops the chain.
	if !strings.Contains(doc.PostCreate, " && ") {
		t.Errorf("postCreateCommand %q does not join its commands with &&", doc.PostCreate)
	}
}

// The reverse map must ignore the new keys.
func TestToolsOfSurvivesAStateDocument(t *testing.T) {
	cfg, err := Render("api", []string{"yq"}, Mount{}, State{Volume: "dev-ws-api-state"})
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	got, err := ToolsOf(cfg)
	if err != nil {
		t.Fatalf("ToolsOf: %v", err)
	}
	if !slices.Equal(got, []string{"yq"}) {
		t.Errorf("ToolsOf = %v, want [yq]", got)
	}
}

// A catalog entry must map back through ToolsOf or rebuild --tools drops it.
func TestCodexRoundTrips(t *testing.T) {
	cfg, err := Render("api", []string{"codex"}, Mount{}, State{})
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	got, err := ToolsOf(cfg)
	if err != nil {
		t.Fatalf("ToolsOf: %v", err)
	}
	if !slices.Equal(got, []string{"codex"}) {
		t.Errorf("ToolsOf = %v, want [codex]", got)
	}
}

// A worktree container mounts the checkout and the common directory at their
// host paths. Both must be identical: the .git file and the repository's
// backlink are absolute host paths.
func TestRenderWorktreeMounts(t *testing.T) {
	got, err := Render("feat", nil, Mount{
		Host: "/home/u/wt/feat",
		Bind: "/home/u/src/app/.git",
	}, State{})
	if err != nil {
		t.Fatalf("Render: %v", err)
	}

	var doc struct {
		WorkspaceFolder string   `json:"workspaceFolder"`
		WorkspaceMount  string   `json:"workspaceMount"`
		Mounts          []string `json:"mounts"`
	}
	if err := json.Unmarshal([]byte(got), &doc); err != nil {
		t.Fatalf("unmarshalling the rendered document: %v", err)
	}

	if doc.WorkspaceFolder != "/home/u/wt/feat" {
		t.Errorf("workspaceFolder = %q, want the checkout's host path", doc.WorkspaceFolder)
	}
	wantWS := "source=/home/u/wt/feat,target=/home/u/wt/feat,type=bind"
	if doc.WorkspaceMount != wantWS {
		t.Errorf("workspaceMount = %q, want %q", doc.WorkspaceMount, wantWS)
	}
	wantGit := "source=/home/u/src/app/.git,target=/home/u/src/app/.git,type=bind"
	if !slices.Contains(doc.Mounts, wantGit) {
		t.Errorf("mounts = %v, want it to hold %q", doc.Mounts, wantGit)
	}
}

// Both mounts are present, with no duplicate target.
func TestRenderWorktreeWithState(t *testing.T) {
	got, err := Render("feat", nil, Mount{
		Host: "/home/u/wt/feat",
		Bind: "/home/u/src/app/.git",
	}, State{Volume: "dev-ws-feat-state"})
	if err != nil {
		t.Fatalf("Render: %v", err)
	}

	var doc struct {
		Mounts            []string `json:"mounts"`
		PostCreateCommand string   `json:"postCreateCommand"`
	}
	if err := json.Unmarshal([]byte(got), &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Mounts) != 2 {
		t.Fatalf("mounts = %v, want two entries", doc.Mounts)
	}
	seen := map[string]bool{}
	for _, m := range doc.Mounts {
		_, target, _ := strings.Cut(m, "target=")
		target, _, _ = strings.Cut(target, ",")
		if seen[target] {
			t.Errorf("mounts repeat the target %q; docker refuses that run", target)
		}
		seen[target] = true
	}
	// Only the state volume is chowned: the CLI remaps bind mounts itself.
	if !strings.Contains(doc.PostCreateCommand, StateDir) {
		t.Errorf("postCreateCommand %q does not chown the state volume", doc.PostCreateCommand)
	}
	if strings.Contains(doc.PostCreateCommand, "/home/u/wt/feat") {
		t.Errorf("postCreateCommand %q chowns a bind mount", doc.PostCreateCommand)
	}
}

// A folderless container is unaffected by the worktree mounts.
func TestRenderFolderlessIsUnchanged(t *testing.T) {
	got, err := Render("scratch", nil,
		Mount{Volume: "dev-ws-scratch", Folder: "/workspaces/scratch"}, State{})
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	if !strings.Contains(got, "source=dev-ws-scratch,target=/workspaces/scratch,type=volume") {
		t.Errorf("rendered document lost the workspace volume:\n%s", got)
	}
}

// Output must be byte-stable, so rebuild --tools can tell a change from a
// re-render.
func TestRenderWorktreeIsStable(t *testing.T) {
	m := Mount{Host: "/home/u/wt/feat", Bind: "/home/u/src/app/.git"}
	first, err := Render("feat", []string{"yq"}, m, State{Volume: "v"})
	if err != nil {
		t.Fatal(err)
	}
	for range 5 {
		again, err := Render("feat", []string{"yq"}, m, State{Volume: "v"})
		if err != nil {
			t.Fatal(err)
		}
		if again != first {
			t.Fatal("Render is not byte-stable across calls")
		}
	}
}

// opencode owns the npm-package reference, so the ACP adapters go through
// npm-packages, which takes a list. Both must coexist with opencode.
func TestACPAdaptersShareOneNpmPackagesFeature(t *testing.T) {
	ids, err := Resolve([]string{"claude-agent-acp", "codex-acp", "opencode"})
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if !slices.Contains(ids, "node") {
		t.Errorf("Resolve = %v, want node pulled in", ids)
	}
	cfg, err := Render("acp", ids, Mount{}, State{})
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	var doc struct {
		Features map[string]map[string]any `json:"features"`
	}
	if err := json.Unmarshal([]byte(cfg), &doc); err != nil {
		t.Fatal(err)
	}
	pkgs, _ := doc.Features[npmPackagesFeature]["packages"].(string)
	if pkgs != "@agentclientprotocol/claude-agent-acp,@agentclientprotocol/codex-acp" {
		t.Errorf("packages = %q", pkgs)
	}
	if got := doc.Features[npmFeature]["package"]; got != "@opencode/cli" {
		t.Errorf("opencode package = %v", got)
	}
	back, err := ToolsOf(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(back, ids) {
		t.Errorf("ToolsOf = %v, want %v", back, ids)
	}
}

// npm-packages declares no installsAfter, so without an explicit order it runs
// before the node feature and fails installing node on its own.
func TestNpmPackagesInstallsAfterNode(t *testing.T) {
	cfg, err := Render("acp", []string{"claude-agent-acp"}, Mount{}, State{})
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	var doc struct {
		Order []string `json:"overrideFeatureInstallOrder"`
	}
	if err := json.Unmarshal([]byte(cfg), &doc); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(doc.Order, []string{"ghcr.io/devcontainers/features/node"}) {
		t.Errorf("overrideFeatureInstallOrder = %v, want [ghcr.io/devcontainers/features/node]", doc.Order)
	}
}

func TestACPAdaptersRequireNode(t *testing.T) {
	for _, id := range []string{"claude-agent-acp", "codex-acp"} {
		tool, ok := Lookup(id)
		if !ok {
			t.Fatalf("no %s in the catalog", id)
		}
		if !slices.Equal(tool.Requires, []string{"node"}) {
			t.Errorf("%s.Requires = %v, want [node]", id, tool.Requires)
		}
	}
}

// The vendor feature installs Node 18 when none is present, and npm then
// resolves an old Claude Code. Installing through npm-packages pulls in the
// node feature's lts first.
func TestClaudeCodeInstallsThroughNpmOnNode(t *testing.T) {
	ids, err := Resolve([]string{"claude-code"})
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if !slices.Contains(ids, "node") {
		t.Errorf("Resolve = %v, want node pulled in", ids)
	}
	cfg, err := Render("cc", ids, Mount{}, State{})
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	var doc struct {
		Features map[string]map[string]any `json:"features"`
	}
	if err := json.Unmarshal([]byte(cfg), &doc); err != nil {
		t.Fatal(err)
	}
	if pkgs, _ := doc.Features[npmPackagesFeature]["packages"].(string); pkgs != "@anthropic-ai/claude-code" {
		t.Errorf("packages = %q", pkgs)
	}
	for ref := range doc.Features {
		if strings.Contains(ref, "anthropics/devcontainer-features") {
			t.Errorf("vendor feature %s still present", ref)
		}
	}
	back, err := ToolsOf(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(back, ids) {
		t.Errorf("ToolsOf = %v, want %v", back, ids)
	}
}

func TestGooseAndOmpRender(t *testing.T) {
	ids, err := Resolve([]string{"goose", "omp"})
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	cfg, err := Render("agents", ids, Mount{}, State{})
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	var doc struct {
		Features map[string]map[string]any `json:"features"`
	}
	if err := json.Unmarshal([]byte(cfg), &doc); err != nil {
		t.Fatal(err)
	}
	goose := doc.Features[ghReleaseFeature]
	if goose["repo"] != "aaif-goose/goose" || goose["binaryNames"] != "goose" {
		t.Errorf("goose options = %v", goose)
	}
	if got := doc.Features[bunPackageFeature]["package"]; got != "@oh-my-pi/pi-coding-agent" {
		t.Errorf("omp package = %v", got)
	}
	if _, ok := doc.Features[bunFeature]; !ok {
		t.Errorf("features = %v, want bun pulled in for omp", doc.Features)
	}
	back, err := ToolsOf(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(back, []string{"bun", "goose", "omp"}) {
		t.Errorf("ToolsOf = %v", back)
	}
}

// goose publishes several Linux builds per architecture, and gh-release gives
// up when more than one survives its own filters. Names from goose v1.64.0.
func TestGooseAssetRegexPicksOneBuildPerArch(t *testing.T) {
	tool, _ := Lookup("goose")
	re := regexp.MustCompile(tool.Options["assetRegex"].(string))
	assets := []string{
		"goose-aarch64-unknown-linux-gnu-vulkan.tar.bz2",
		"goose-aarch64-unknown-linux-gnu.tar.bz2",
		"goose-aarch64-unknown-linux-gnu.tar.gz",
		"goose-aarch64-unknown-linux-musl.tar.bz2",
		"goose-aarch64-unknown-linux-musl.tar.gz",
		"goose-acp-aarch64-unknown-linux-gnu.tar.gz",
		"goose-acp-x86_64-unknown-linux-gnu.tar.gz",
		"goose-x86_64-unknown-linux-gnu-vulkan.tar.gz",
		"goose-x86_64-unknown-linux-gnu.tar.gz",
		"goose-x86_64-unknown-linux-musl.tar.bz2",
		"goose-x86_64-unknown-linux-musl.tar.gz",
	}
	for _, arch := range []string{"x86_64", "aarch64"} {
		var hits []string
		for _, a := range assets {
			if re.MatchString(a) && strings.Contains(a, arch) {
				hits = append(hits, a)
			}
		}
		if len(hits) != 1 {
			t.Errorf("%s: assetRegex matches %v, want exactly one", arch, hits)
		}
	}
}

// gh-release takes the natural-sort maximum of the recent release tags, which
// would be a prerelease: goose v2.0.0-rc-04-27-0 ships only desktop builds.
func TestGooseReleaseTagRegexSkipsPrereleases(t *testing.T) {
	tool, _ := Lookup("goose")
	pattern, _ := tool.Options["releaseTagRegex"].(string)
	if pattern == "" {
		t.Fatal("goose has no releaseTagRegex")
	}
	re := regexp.MustCompile(pattern)
	for tag, want := range map[string]bool{
		"v1.64.0":                            true,
		"v2.0.0":                             true,
		"v2.0.0-rc-04-27-0":                  false,
		"1.11.0-nightly.20251023.8d9c19f2c2": false,
		"stable":                             false,
	} {
		if re.MatchString(tag) != want {
			t.Errorf("%s: match = %v, want %v", tag, !want, want)
		}
	}
}
