package local

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/duy0611/dev-cli/internal/model"
	"github.com/duy0611/dev-cli/internal/provider"
)

// callSeparator marks the end of one recorded call in a stub's log.
const callSeparator = "--- call ---"

// fakeBin is a stub executable on a temp PATH that records its argv and prints
// stdout.
type fakeBin struct {
	dir string
}

func newFakePath(t *testing.T) *fakeBin {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv(platformEnv, "")
	f := &fakeBin{dir: dir}
	// up probes the engine's platform; without a stub it would reach a real
	// engine through the host's docker.
	f.install(t, dockerBin, "", 1)
	return f
}

// install writes a stub for name that prints stdout and exits with code.
func (f *fakeBin) install(t *testing.T, name, stdout string, code int) {
	t.Helper()
	log := filepath.Join(f.dir, name+".argv")
	// Appended, not truncated: one command can run the same binary twice.
	script := "#!/bin/sh\n" +
		"env > " + shellQuote(filepath.Join(f.dir, name+".env")) + "\n" +
		"for a in \"$@\"; do printf '%s\\n' \"$a\" >> " + shellQuote(log) + "; done\n" +
		"printf '%s\\n' " + shellQuote(callSeparator) + " >> " + shellQuote(log) + "\n"
	if stdout != "" {
		script += "printf '%s' " + shellQuote(stdout) + "\n"
	}
	script += "exit " + strconv.Itoa(code) + "\n"

	path := filepath.Join(f.dir, name)
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatalf("writing fake %s: %v", name, err)
	}
}

// argvAll returns every call the named stub recorded, in order.
func (f *fakeBin) argvAll(t *testing.T, name string) [][]string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(f.dir, name+".argv"))
	if err != nil {
		t.Fatalf("fake %s was never called: %v", name, err)
	}
	var out [][]string
	var cur []string
	for _, line := range strings.Split(string(b), "\n") {
		switch {
		case line == callSeparator:
			out, cur = append(out, cur), nil
		case line != "":
			cur = append(cur, line)
		}
	}
	if len(cur) > 0 {
		out = append(out, cur)
	}
	return out
}

// argv returns the arguments of the stub's first call.
func (f *fakeBin) argv(t *testing.T, name string) []string {
	t.Helper()
	calls := f.argvAll(t, name)
	if len(calls) == 0 {
		t.Fatalf("fake %s was never called", name)
	}
	return calls[0]
}

// env returns the value of key in the environment of the stub's latest call,
// and whether it was there.
func (f *fakeBin) env(t *testing.T, name, key string) (string, bool) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(f.dir, name+".env"))
	if err != nil {
		t.Fatalf("fake %s was never called: %v", name, err)
	}
	for _, line := range strings.Split(string(b), "\n") {
		if v, ok := strings.CutPrefix(line, key+"="); ok {
			return v, true
		}
	}
	return "", false
}

func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

func testContainer() model.Container {
	return model.Container{
		Name:          "demo",
		WorkspaceName: "ws",
		SourceKind:    model.SourceFolder,
		Source:        "/projects/demo",
		ConfigPath:    "/projects/demo/.devcontainer/devcontainer.json",
	}
}

// calledWith reports whether any of the stub's calls holds want as a
// consecutive run.
func (f *fakeBin) calledWith(t *testing.T, name string, want []string) bool {
	t.Helper()
	for _, argv := range f.argvAll(t, name) {
		if contains(argv, want) {
			return true
		}
	}
	return false
}

// contains reports whether argv holds want as a consecutive run.
func contains(argv, want []string) bool {
	for i := 0; i+len(want) <= len(argv); i++ {
		ok := true
		for j := range want {
			if argv[i+j] != want[j] {
				ok = false
				break
			}
		}
		if ok {
			return true
		}
	}
	return false
}

func TestUpPassesWorkspaceFolderAndIDLabels(t *testing.T) {
	f := newFakePath(t)
	f.install(t, devcontainerBin, "", 0)

	p := &Provider{}
	if err := p.Up(context.Background(), testContainer(), nil); err != nil {
		t.Fatalf("Up: %v", err)
	}

	argv := f.argv(t, devcontainerBin)
	if argv[0] != "up" {
		t.Errorf("argv[0] = %q, want %q", argv[0], "up")
	}
	for _, want := range [][]string{
		{"--workspace-folder", "/projects/demo"},
		{"--id-label", "dev.workspace=ws"},
		{"--id-label", "dev.container=demo"},
	} {
		if !contains(argv, want) {
			t.Errorf("argv %v is missing %v", argv, want)
		}
	}
	if contains(argv, []string{"--remove-existing-container"}) {
		t.Error("plain Up asked for a recreate")
	}
}

// A folderless container passes the same workspace-folder and id-labels as a
// folder one.
func TestUpPassesWorkspaceFolderAndIDLabelsForAFolderlessContainer(t *testing.T) {
	f := newFakePath(t)
	f.install(t, devcontainerBin, "", 0)

	c := folderlessContainer()
	p := &Provider{}
	if err := p.Up(context.Background(), c, nil); err != nil {
		t.Fatalf("Up: %v", err)
	}

	argv := f.argv(t, devcontainerBin)
	for _, want := range [][]string{
		{"--workspace-folder", c.Source},
		{"--id-label", "dev.workspace=ws"},
		{"--id-label", "dev.container=scratch"},
	} {
		if !contains(argv, want) {
			t.Errorf("argv %v is missing %v", argv, want)
		}
	}
}

// Up and exec must pass the same id-labels (invariant 1).
func TestUpAndExecAgreeOnIDLabels(t *testing.T) {
	f := newFakePath(t)
	f.install(t, devcontainerBin, "", 0)
	c := testContainer()
	p := &Provider{}

	if err := p.Up(context.Background(), c, nil); err != nil {
		t.Fatalf("Up: %v", err)
	}
	upLabels := extractLabels(f.argv(t, devcontainerBin))

	if err := p.Exec(context.Background(), c, []string{"true"}, provider.ExecOpts{}); err != nil {
		t.Fatalf("Exec: %v", err)
	}
	execLabels := extractLabels(f.argv(t, devcontainerBin))

	if len(upLabels) != 2 {
		t.Fatalf("up passed %d id labels, want 2: %v", len(upLabels), upLabels)
	}
	if strings.Join(upLabels, ",") != strings.Join(execLabels, ",") {
		t.Errorf("id labels differ between up (%v) and exec (%v)", upLabels, execLabels)
	}
}

func extractLabels(argv []string) []string {
	var out []string
	for i := 0; i < len(argv)-1; i++ {
		if argv[i] == "--id-label" {
			out = append(out, argv[i+1])
		}
	}
	return out
}

func TestRebuildAsksForRecreate(t *testing.T) {
	f := newFakePath(t)
	f.install(t, devcontainerBin, "", 0)

	p := &Provider{}
	if err := p.Rebuild(context.Background(), testContainer(), nil, provider.RebuildOpts{NoCache: true}); err != nil {
		t.Fatalf("Rebuild: %v", err)
	}

	argv := f.argv(t, devcontainerBin)
	if argv[0] != "up" {
		t.Errorf("Rebuild called %q; the CLI has no rebuild subcommand, it is flags on up", argv[0])
	}
	for _, want := range []string{"--remove-existing-container", "--build-no-cache"} {
		if !contains(argv, []string{want}) {
			t.Errorf("argv %v is missing %s", argv, want)
		}
	}
}

func TestRebuildWithoutNoCache(t *testing.T) {
	f := newFakePath(t)
	f.install(t, devcontainerBin, "", 0)

	p := &Provider{}
	if err := p.Rebuild(context.Background(), testContainer(), nil, provider.RebuildOpts{}); err != nil {
		t.Fatalf("Rebuild: %v", err)
	}
	if contains(f.argv(t, devcontainerBin), []string{"--build-no-cache"}) {
		t.Error("Rebuild(noCache=false) still passed --build-no-cache")
	}
}

// noValueInArgv fails the test if any recorded call of name carries value.
func noValueInArgv(t *testing.T, f *fakeBin, name, value string) {
	t.Helper()
	for _, argv := range f.argvAll(t, name) {
		if strings.Contains(strings.Join(argv, " "), value) {
			t.Errorf("%s argv carries a setting's value, which ps shows: %v", name, argv)
		}
	}
}

func TestExecPassesEnvThroughAFileAndTheCommandLast(t *testing.T) {
	f := newFakePath(t)
	stdin := filepath.Join(f.dir, "exec.stdin")
	f.installScripted(t, devcontainerBin, `[ "$1" = exec ] && cat >> `+shellQuote(stdin))

	p := &Provider{}
	err := p.Exec(context.Background(), testContainer(),
		[]string{"printenv", "GREETING"},
		provider.ExecOpts{
			Env:    []provider.EnvVar{{Key: "GREETING", Value: "hello"}},
			Stdout: io.Discard,
		})
	if err != nil {
		t.Fatalf("Exec: %v", err)
	}

	noValueInArgv(t, f, devcontainerBin, "hello")
	calls := f.argvAll(t, devcontainerBin)
	if len(calls) != 2 {
		t.Fatalf("devcontainer calls = %v, want a write then the command", calls)
	}
	if b, _ := os.ReadFile(stdin); string(b) != "GREETING='hello'\n" {
		t.Errorf("the write's stdin = %q", b)
	}
	path := calls[0][len(calls[0])-1]
	if !strings.HasPrefix(path, "/dev/shm/.dev-env-") || !contains(calls[1], []string{"sh", path}) {
		t.Errorf("the write %v and the command %v do not share one file", calls[0], calls[1])
	}
	// The command must come last, or the CLI reads it as a flag's argument.
	argv := calls[1]
	if got := argv[len(argv)-2:]; got[0] != "printenv" || got[1] != "GREETING" {
		t.Errorf("argv ends with %v, want the command last", got)
	}
}

func TestExecWithoutEnvIsOneCall(t *testing.T) {
	f := newFakePath(t)
	f.install(t, devcontainerBin, "", 0)

	if err := (&Provider{}).Exec(context.Background(), testContainer(), []string{"true"},
		provider.ExecOpts{Stdout: io.Discard}); err != nil {
		t.Fatalf("Exec: %v", err)
	}
	if calls := f.argvAll(t, devcontainerBin); len(calls) != 1 {
		t.Errorf("devcontainer calls = %v, want one", calls)
	}
}

func TestExecDirWrapsTheCommand(t *testing.T) {
	f := newFakePath(t)
	f.install(t, devcontainerBin, "", 0)

	dir := "/workspaces/wt/a b'$x;"
	if err := (&Provider{}).Exec(context.Background(), testContainer(), []string{"make", "test"},
		provider.ExecOpts{Dir: dir, Stdout: io.Discard}); err != nil {
		t.Fatalf("Exec: %v", err)
	}
	calls := f.argvAll(t, devcontainerBin)
	if len(calls) != 1 {
		t.Fatalf("devcontainer calls = %v, want one", calls)
	}
	want := []string{"sh", "-c", `cd "$1" && shift && exec "$@"`, "sh", dir, "make", "test"}
	got := calls[0]
	if len(got) < len(want) || !slices.Equal(got[len(got)-len(want):], want) {
		t.Errorf("argv = %q, want it to end with %q", got, want)
	}
}

func TestExecDirRelativeIsAnchored(t *testing.T) {
	f := newFakePath(t)
	f.install(t, devcontainerBin, "", 0)

	if err := (&Provider{}).Exec(context.Background(), testContainer(), []string{"make"},
		provider.ExecOpts{Dir: "-wt/a", Stdout: io.Discard}); err != nil {
		t.Fatalf("Exec: %v", err)
	}
	got := f.argvAll(t, devcontainerBin)[0]
	if dir := got[len(got)-2]; dir != "./-wt/a" {
		t.Errorf("dir element = %q, want ./-wt/a (argv %q)", dir, got)
	}
}

func TestExecDirWithEnvWrapsInsideTheEnvFile(t *testing.T) {
	f := newFakePath(t)
	f.install(t, devcontainerBin, "", 0)

	if err := (&Provider{}).Exec(context.Background(), testContainer(), []string{"make", "test"},
		provider.ExecOpts{
			Dir:    "/x",
			Env:    []provider.EnvVar{{Key: "GREETING", Value: "hello"}},
			Stdout: io.Discard,
		}); err != nil {
		t.Fatalf("Exec: %v", err)
	}
	calls := f.argvAll(t, devcontainerBin)
	if len(calls) != 2 {
		t.Fatalf("devcontainer calls = %v, want two", calls)
	}
	want := []string{"sh", "/x", "make", "test"}
	got := calls[1]
	if len(got) < len(want) || !slices.Equal(got[len(got)-len(want):], want) {
		t.Errorf("argv = %q, want it to end with %q", got, want)
	}
}

// secretsFileStub is a devcontainer that keeps a copy of every --secrets-file
// it is given, with its mode, since dev deletes the file once the call returns.
func secretsFileStub(t *testing.T, f *fakeBin) (copyOf, modeOf, pathOf string) {
	t.Helper()
	copyOf = filepath.Join(f.dir, "secrets.json")
	modeOf = filepath.Join(f.dir, "secrets.mode")
	pathOf = filepath.Join(f.dir, "secrets.path")
	f.installScripted(t, devcontainerBin, `prev=
for a in "$@"; do
  if [ "$prev" = --secrets-file ]; then
    cp "$a" `+shellQuote(copyOf)+`
    ls -l "$a" | cut -c1-10 > `+shellQuote(modeOf)+`
    printf '%s' "$a" > `+shellQuote(pathOf)+`
  fi
  prev=$a
done`)
	return copyOf, modeOf, pathOf
}

func TestUpPassesSettingsThroughAPrivateSecretsFile(t *testing.T) {
	f := newFakePath(t)
	copyOf, modeOf, pathOf := secretsFileStub(t, f)

	env := []provider.EnvVar{{Key: "TOKEN", Value: "sk-0123456789"}, {Key: "QUOTED", Value: `a "quoted" one`}}
	if err := (&Provider{}).Up(context.Background(), testContainer(), env); err != nil {
		t.Fatalf("Up: %v", err)
	}

	noValueInArgv(t, f, devcontainerBin, "sk-0123456789")
	var got map[string]string
	b, err := os.ReadFile(copyOf)
	if err != nil {
		t.Fatalf("up got no --secrets-file: %v", err)
	}
	if err := json.Unmarshal(b, &got); err != nil || got["TOKEN"] != "sk-0123456789" || got["QUOTED"] != `a "quoted" one` || len(got) != 2 {
		t.Errorf("secrets file = %s (%v)", b, err)
	}
	if mode, _ := os.ReadFile(modeOf); strings.TrimSpace(string(mode)) != "-rw-------" {
		t.Errorf("secrets file mode = %q, want -rw-------", mode)
	}
	path, _ := os.ReadFile(pathOf)
	if _, err := os.Stat(string(path)); !os.IsNotExist(err) {
		t.Errorf("the secrets file outlived up: %v", err)
	}
}

// The CLI masks every occurrence of a secret's value in its log, so a value
// like "1" would turn each digit of the build output into asterisks. A value
// that short is no secret worth hiding from ps.
func TestUpPassesAShortValueAsRemoteEnv(t *testing.T) {
	f := newFakePath(t)
	copyOf, _, _ := secretsFileStub(t, f)

	env := []provider.EnvVar{{Key: "TEAMS", Value: "1"}, {Key: "TOKEN", Value: "sk-0123456789"}}
	if err := (&Provider{}).Up(context.Background(), testContainer(), env); err != nil {
		t.Fatalf("Up: %v", err)
	}
	if !f.calledWith(t, devcontainerBin, []string{"--remote-env", "TEAMS=1"}) {
		t.Errorf("the short value is not a --remote-env: %v", f.argv(t, devcontainerBin))
	}
	var got map[string]string
	b, _ := os.ReadFile(copyOf)
	if err := json.Unmarshal(b, &got); err != nil || len(got) != 1 || got["TOKEN"] != "sk-0123456789" {
		t.Errorf("secrets file = %s (%v)", b, err)
	}
}

func TestUpWithOnlyShortValuesPassesNoSecretsFile(t *testing.T) {
	f := newFakePath(t)
	f.install(t, devcontainerBin, "", 0)

	if err := (&Provider{}).Up(context.Background(), testContainer(), []provider.EnvVar{{Key: "ON", Value: "true"}}); err != nil {
		t.Fatalf("Up: %v", err)
	}
	if f.calledWith(t, devcontainerBin, []string{"--secrets-file"}) {
		t.Errorf("up passed a secrets file for short values only: %v", f.argv(t, devcontainerBin))
	}
}

func TestUpWithoutSettingsPassesNoSecretsFile(t *testing.T) {
	f := newFakePath(t)
	f.install(t, devcontainerBin, "", 0)

	if err := (&Provider{}).Up(context.Background(), testContainer(), nil); err != nil {
		t.Fatalf("Up: %v", err)
	}
	if f.calledWith(t, devcontainerBin, []string{"--secrets-file"}) {
		t.Errorf("up passed a secrets file with no settings: %v", f.argv(t, devcontainerBin))
	}
}

func TestStatus(t *testing.T) {
	cases := map[string]model.Status{
		"running\n": model.StatusRunning,
		"exited\n":  model.StatusStopped,
		"created\n": model.StatusStopped,
		"":          model.StatusAbsent,
	}
	for out, want := range cases {
		f := newFakePath(t)
		f.install(t, dockerBin, out, 0)

		got, err := (&Provider{}).Status(context.Background(), testContainer())
		if err != nil {
			t.Fatalf("Status: %v", err)
		}
		if got != want {
			t.Errorf("docker said %q: Status = %q, want %q", out, got, want)
		}
	}
}

func TestStatusFiltersOnBothLabels(t *testing.T) {
	f := newFakePath(t)
	f.install(t, dockerBin, "running\n", 0)

	if _, err := (&Provider{}).Status(context.Background(), testContainer()); err != nil {
		t.Fatalf("Status: %v", err)
	}

	argv := f.argv(t, dockerBin)
	for _, want := range [][]string{
		{"--filter", "label=dev.workspace=ws"},
		{"--filter", "label=dev.container=demo"},
	} {
		if !contains(argv, want) {
			t.Errorf("argv %v is missing %v", argv, want)
		}
	}
	// Without -a a stopped container reads as absent, and up creates a second.
	if !contains(argv, []string{"-a"}) {
		t.Errorf("argv %v does not include stopped containers", argv)
	}
}

// TestMounts checks RW is mapped to ReadOnly, and that an absent container is
// not an error.
func TestMounts(t *testing.T) {
	f := newFakePath(t)
	// Every docker call gets this output: first() takes the id, and the JSON is
	// one line.
	f.install(t, dockerBin, `[{"Destination":"/workspaces/r","RW":true},{"Destination":"/workspaces/r/.githooks","RW":false}]`+"\n", 0)
	got, exists, err := (&Provider{}).Mounts(context.Background(), testContainer())
	if err != nil || !exists {
		t.Fatalf("Mounts: %v, exists %v", err, exists)
	}
	want := []provider.Mount{{Destination: "/workspaces/r"}, {Destination: "/workspaces/r/.githooks", ReadOnly: true}}
	if len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Errorf("Mounts = %+v, want %+v", got, want)
	}

	f.install(t, dockerBin, "", 0)
	if _, exists, err := (&Provider{}).Mounts(context.Background(), testContainer()); err != nil || exists {
		t.Errorf("absent container: exists %v, err %v", exists, err)
	}
}

func TestStopAndRemoveAreNoOpsWhenAbsent(t *testing.T) {
	f := newFakePath(t)
	f.install(t, dockerBin, "", 0) // no container id

	p := &Provider{}
	c := testContainer()
	if err := p.Stop(context.Background(), c); err != nil {
		t.Errorf("Stop on an absent container: %v", err)
	}
	if err := p.Remove(context.Background(), c, provider.RemoveOpts{}); err != nil {
		t.Errorf("Remove on an absent container: %v", err)
	}
}

func TestRemoveForcesWhenPresent(t *testing.T) {
	f := newFakePath(t)
	f.install(t, dockerBin, "abc123\n", 0)

	if err := (&Provider{}).Remove(context.Background(), testContainer(), provider.RemoveOpts{}); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	// The id lookup comes first, so the removal is a later call.
	if !f.calledWith(t, dockerBin, []string{"rm", "-f", "abc123"}) {
		t.Errorf("docker calls %v did not force-remove the container", f.argvAll(t, dockerBin))
	}
}

func TestMissingBinaryIsReportedByName(t *testing.T) {
	// An empty PATH: neither binary is reachable.
	t.Setenv("PATH", t.TempDir())

	err := (&Provider{}).Up(context.Background(), testContainer(), nil)
	if err == nil {
		t.Fatal("Up with no devcontainer CLI succeeded")
	}
	if !strings.Contains(err.Error(), devcontainerBin) {
		t.Errorf("error %q does not name the missing binary", err)
	}
}

// TestUpPassesTheConfigPath checks --config is passed explicitly.
func TestUpPassesTheConfigPath(t *testing.T) {
	f := newFakePath(t)
	f.install(t, devcontainerBin, "", 0)

	c := testContainer()
	if err := (&Provider{}).Up(context.Background(), c, nil); err != nil {
		t.Fatalf("Up: %v", err)
	}

	argv := f.argv(t, devcontainerBin)
	if !contains(argv, []string{"--config", c.ConfigPath}) {
		t.Errorf("up argv missing --config %s: %v", c.ConfigPath, argv)
	}
}

func TestExecPassesTheConfigPath(t *testing.T) {
	f := newFakePath(t)
	f.install(t, devcontainerBin, "", 0)

	c := testContainer()
	err := (&Provider{}).Exec(context.Background(), c, []string{"true"},
		provider.ExecOpts{Stdout: io.Discard, Stderr: io.Discard})
	if err != nil {
		t.Fatalf("Exec: %v", err)
	}

	argv := f.argv(t, devcontainerBin)
	if !contains(argv, []string{"--config", c.ConfigPath}) {
		t.Errorf("exec argv missing --config %s: %v", c.ConfigPath, argv)
	}
}

func folderlessContainer() model.Container {
	return model.Container{
		Name:          "scratch",
		WorkspaceName: "ws",
		SourceKind:    model.SourceNone,
		Source:        "/tmp/dev-config-x",
		ConfigPath:    "/tmp/dev-config-x/.devcontainer/devcontainer.json",
	}
}

// docker rm does not remove named volumes, so Remove must delete them itself.
func TestRemoveDeletesTheVolumeOfAFolderlessContainer(t *testing.T) {
	f := newFakePath(t)
	f.install(t, dockerBin, "abc123\n", 0)

	if err := (&Provider{}).Remove(context.Background(), folderlessContainer(), provider.RemoveOpts{}); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	if !f.calledWith(t, dockerBin, []string{"volume", "rm", "--force", "dev-ws-scratch"}) {
		t.Errorf("Remove did not delete the volume; docker calls were %v", f.argvAll(t, dockerBin))
	}
}

// TestRemoveDoesNotDeleteAVolumeForAFolderContainer checks no volume is touched
// for a folder container.
func TestRemoveDoesNotDeleteAVolumeForAFolderContainer(t *testing.T) {
	f := newFakePath(t)
	f.install(t, dockerBin, "abc123\n", 0)

	if err := (&Provider{}).Remove(context.Background(), testContainer(), provider.RemoveOpts{}); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	if contains(f.argv(t, dockerBin), []string{"volume"}) {
		t.Errorf("Remove touched a volume for a folder container: %v", f.argv(t, dockerBin))
	}
}

// stateContainer is a folder container that persists its agents' state.
func stateContainer() model.Container {
	c := testContainer()
	c.PersistState = true
	return c
}

// overrideContainer is a project-owned, state-persisting container whose merged
// configuration materialise has already written.
func overrideContainer() model.Container {
	c := stateContainer()
	c.ConfigPath = "/project/.devcontainer/devcontainer.json"
	c.OverrideConfigPath = "/tmp/dev-override-x/devcontainer.json"
	return c
}

// The merged document and the project's --config are both passed (see Up).
func TestUpPassesTheOverrideConfig(t *testing.T) {
	f := newFakePath(t)
	f.install(t, devcontainerBin, "", 0)

	c := overrideContainer()
	if err := (&Provider{}).Up(context.Background(), c, nil); err != nil {
		t.Fatalf("Up: %v", err)
	}

	argv := f.argv(t, devcontainerBin)
	if !contains(argv, []string{"--override-config", c.OverrideConfigPath}) {
		t.Errorf("argv %v is missing the override config", argv)
	}
	if !contains(argv, []string{"--config", c.ConfigPath}) {
		t.Errorf("argv %v dropped the project's own --config", argv)
	}
}

// Up and exec must pass the same merged document.
func TestUpAndExecAgreeOnTheOverrideConfig(t *testing.T) {
	f := newFakePath(t)
	f.install(t, devcontainerBin, "", 0)

	c := overrideContainer()
	if err := (&Provider{}).Up(context.Background(), c, nil); err != nil {
		t.Fatalf("Up: %v", err)
	}

	upArgs := f.argv(t, devcontainerBin)
	execArgs := (&Provider{}).execArgs(c, []string{"true"})

	want := []string{"--override-config", c.OverrideConfigPath}
	if !contains(upArgs, want) {
		t.Errorf("up argv %v is missing %v", upArgs, want)
	}
	if !contains(execArgs, want) {
		t.Errorf("exec argv %v is missing %v", execArgs, want)
	}
}

// --mount would duplicate the volume the merged document already names.
func TestUpNeverPassesMount(t *testing.T) {
	f := newFakePath(t)
	f.install(t, devcontainerBin, "", 0)

	if err := (&Provider{}).Up(context.Background(), overrideContainer(), nil); err != nil {
		t.Fatalf("Up: %v", err)
	}
	if contains(f.argv(t, devcontainerBin), []string{"--mount"}) {
		t.Errorf("up still passes --mount: %v", f.argv(t, devcontainerBin))
	}
}

// A generated document already names the volume, so no override is passed.
func TestUpPassesNoOverrideForAGeneratedContainer(t *testing.T) {
	f := newFakePath(t)
	f.install(t, devcontainerBin, "", 0)

	c := stateContainer()
	c.GeneratedConfig = `{"name":"demo","mounts":["source=dev-ws-demo-state,target=/var/dev-state,type=volume"]}`
	if err := (&Provider{}).Up(context.Background(), c, nil); err != nil {
		t.Fatalf("Up: %v", err)
	}

	argv := f.argv(t, devcontainerBin)
	for _, flag := range []string{"--override-config", "--mount"} {
		if contains(argv, []string{flag}) {
			t.Errorf("up passed %s for a generated container: %v", flag, argv)
		}
	}
}

// TestUpPassesNoOverrideWhenStateIsOff checks no override is passed without
// state.
func TestUpPassesNoOverrideWhenStateIsOff(t *testing.T) {
	f := newFakePath(t)
	f.install(t, devcontainerBin, "", 0)

	if err := (&Provider{}).Up(context.Background(), testContainer(), nil); err != nil {
		t.Fatalf("Up: %v", err)
	}
	if contains(f.argv(t, devcontainerBin), []string{"--override-config"}) {
		t.Errorf("Up passed an override for a container that persists no state: %v",
			f.argv(t, devcontainerBin))
	}
}

func TestExecNeverPassesMount(t *testing.T) {
	argv := (&Provider{}).execArgs(overrideContainer(), []string{"true"})
	if contains(argv, []string{"--mount"}) {
		t.Errorf("exec argv carries --mount: %v", argv)
	}
}

// The state volume outlives the container, so Remove must delete it.
func TestRemoveDeletesTheStateVolume(t *testing.T) {
	f := newFakePath(t)
	f.install(t, dockerBin, "abc123\n", 0)

	if err := (&Provider{}).Remove(context.Background(), stateContainer(), provider.RemoveOpts{}); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	want := []string{"volume", "rm", "--force", "dev-ws-demo-state"}
	if !f.calledWith(t, dockerBin, want) {
		t.Errorf("Remove did not delete the state volume; docker calls were %v",
			f.argvAll(t, dockerBin))
	}
}

func TestRemoveKeepStateLeavesOnlyTheStateVolume(t *testing.T) {
	f := newFakePath(t)
	f.install(t, dockerBin, "abc123\n", 0)

	c := stateContainer()
	c.SourceKind = model.SourceNone
	if err := (&Provider{}).Remove(context.Background(), c, provider.RemoveOpts{KeepState: true}); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	if !f.calledWith(t, dockerBin, []string{"volume", "rm", "--force", VolumeName("ws", "demo")}) {
		t.Errorf("the workspace volume was not removed: %v", f.argvAll(t, dockerBin))
	}
	for _, argv := range f.argvAll(t, dockerBin) {
		if slices.Contains(argv, StateVolumeName("ws", "demo")) {
			t.Errorf("KeepState touched the state volume: %v", argv)
		}
	}
}

// A project-owned container's state dir is claimed by up, with a follow-up
// exec.
func TestUpClaimsTheStateDirForAProjectOwnedContainer(t *testing.T) {
	f := newFakePath(t)
	f.install(t, devcontainerBin, "", 0)

	if err := (&Provider{}).Up(context.Background(), stateContainer(), nil); err != nil {
		t.Fatalf("Up: %v", err)
	}

	calls := f.argvAll(t, devcontainerBin)
	if len(calls) != 2 {
		t.Fatalf("devcontainer was called %d times, want up then the chown: %v", len(calls), calls)
	}
	last := strings.Join(calls[1], " ")
	for _, want := range []string{"exec", "chown", "/var/dev-state", "-w"} {
		if !strings.Contains(last, want) {
			t.Errorf("the follow-up call %q is missing %q", last, want)
		}
	}
}

// A generated container's state dir is chowned by its postCreateCommand, not
// here.
func TestUpDoesNotClaimTheStateDirForAGeneratedContainer(t *testing.T) {
	f := newFakePath(t)
	f.install(t, devcontainerBin, "", 0)

	c := stateContainer()
	c.GeneratedConfig = `{"name":"demo"}`
	if err := (&Provider{}).Up(context.Background(), c, nil); err != nil {
		t.Fatalf("Up: %v", err)
	}
	if calls := f.argvAll(t, devcontainerBin); len(calls) != 1 {
		t.Errorf("devcontainer was called %d times, want only up: %v", len(calls), calls)
	}
}

// TestLocalProviderOverridesConfig checks the local provider implements
// ConfigOverrider.
func TestLocalProviderOverridesConfig(t *testing.T) {
	if _, ok := any(&Provider{}).(provider.ConfigOverrider); !ok {
		t.Error("local provider does not implement provider.ConfigOverrider")
	}
}

// isolatedContainer is a container whose folder is copied into a volume.
func isolatedContainer(t *testing.T) model.Container {
	t.Helper()
	c := testContainer()
	c.Mode = model.ModeIsolated
	c.Source = t.TempDir()
	if err := os.WriteFile(filepath.Join(c.Source, "f.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	return c
}

// On first create, up skips the lifecycle hooks, seeds the folder, then runs
// them.
// The hooks a seeding up held back still see the settings, by the same file.
func TestRunUserCommandsPassesSettingsThroughASecretsFile(t *testing.T) {
	f := newFakePath(t)
	copyOf, _, _ := secretsFileStub(t, f)
	f.install(t, dockerBin, "", 0)

	env := []provider.EnvVar{{Key: "TOKEN", Value: "sk-0123456789"}}
	if err := (&Provider{}).Up(context.Background(), isolatedContainer(t), env); err != nil {
		t.Fatalf("Up: %v", err)
	}

	noValueInArgv(t, f, devcontainerBin, "sk-0123456789")
	if !f.calledWith(t, devcontainerBin, []string{"run-user-commands"}) {
		t.Fatal("no run-user-commands call")
	}
	for _, argv := range f.argvAll(t, devcontainerBin) {
		if argv[0] == "run-user-commands" && !contains(argv, []string{"--secrets-file"}) {
			t.Errorf("run-user-commands got no secrets file: %v", argv)
		}
	}
	if b, _ := os.ReadFile(copyOf); !strings.Contains(string(b), `"sk-0123456789"`) {
		t.Errorf("secrets file = %s", b)
	}
}

func TestUpSeedsAnIsolatedContainerBeforeItsLifecycleHooks(t *testing.T) {
	f := newFakePath(t)
	f.install(t, devcontainerBin, "", 0)
	// No container yet, so this up creates it.
	f.install(t, dockerBin, "", 0)

	c := isolatedContainer(t)
	if err := (&Provider{}).Up(context.Background(), c, nil); err != nil {
		t.Fatalf("Up: %v", err)
	}
	calls := f.argvAll(t, devcontainerBin)
	var verbs []string
	for _, argv := range calls {
		verbs = append(verbs, argv[0])
	}
	want := []string{"up", "exec", "exec", "exec", "run-user-commands"}
	if strings.Join(verbs, " ") != strings.Join(want, " ") {
		t.Fatalf("devcontainer calls = %v, want %v", verbs, want)
	}
	if !contains(calls[0], []string{"--skip-post-create"}) {
		t.Errorf("up did not skip the lifecycle hooks: %v", calls[0])
	}
	if !contains(calls[2], []string{"tar", "-x", "-p"}) {
		t.Errorf("the third call does not unpack the folder: %v", calls[2])
	}
	if !contains(calls[3], []string{"sh", "-c"}) {
		t.Errorf("the fourth call does not run the seed script: %v", calls[3])
	}
	for _, argv := range calls {
		for _, label := range [][]string{{"--id-label", "dev.workspace=ws"}, {"--id-label", "dev.container=demo"}} {
			if !contains(argv, label) {
				t.Errorf("%s is missing %v: invariant 1", argv[0], label)
			}
		}
	}
}

// An existing isolated container is never seeded again.
func TestUpDoesNotReseedAnExistingIsolatedContainer(t *testing.T) {
	f := newFakePath(t)
	f.install(t, devcontainerBin, "", 0)
	f.install(t, dockerBin, "abc123\n", 0)

	if err := (&Provider{}).Up(context.Background(), isolatedContainer(t), nil); err != nil {
		t.Fatalf("Up: %v", err)
	}
	for _, argv := range f.argvAll(t, devcontainerBin) {
		if argv[0] != "up" || contains(argv, []string{"--skip-post-create"}) {
			t.Errorf("an existing isolated container was seeded again: %v", argv)
		}
	}
}

// The isolated workspace volume is removed with its container.
func TestRemoveDeletesTheVolumeOfAnIsolatedContainer(t *testing.T) {
	f := newFakePath(t)
	f.install(t, dockerBin, "abc123\n", 0)

	if err := (&Provider{}).Remove(context.Background(), isolatedContainer(t), provider.RemoveOpts{}); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	if !f.calledWith(t, dockerBin, []string{"volume", "rm", "--force", "dev-ws-demo"}) {
		t.Errorf("Remove did not delete the volume; docker calls were %v", f.argvAll(t, dockerBin))
	}
}

// The workspace is claimed for the remote user before anything is unpacked into
// it.
func TestSeedClaimsTheWorkspaceBeforeUnpacking(t *testing.T) {
	f := newFakePath(t)
	f.install(t, devcontainerBin, "", 0)
	f.install(t, dockerBin, "", 0)

	if err := (&Provider{}).Up(context.Background(), isolatedContainer(t), nil); err != nil {
		t.Fatalf("Up: %v", err)
	}
	calls := f.argvAll(t, devcontainerBin)
	claim, unpack := -1, -1
	for i, argv := range calls {
		joined := strings.Join(argv, " ")
		if claim < 0 && strings.Contains(joined, "chown") && strings.Contains(joined, "/workspaces/demo") {
			claim = i
		}
		if unpack < 0 && contains(argv, []string{"tar", "-x", "-p"}) {
			unpack = i
		}
	}
	if claim < 0 || unpack < 0 || claim > unpack {
		t.Errorf("the workspace was not claimed before the unpack (claim at %d, unpack at %d): %v", claim, unpack, calls)
	}
}

// Each extra folder of an isolated container is seeded into its own path,
// after the primary.
func TestUpSeedsEveryFolderOfAnIsolatedContainer(t *testing.T) {
	f := newFakePath(t)
	f.install(t, devcontainerBin, "", 0)
	f.install(t, dockerBin, "", 0)

	c := isolatedContainer(t)
	c.WorkspacePath = "/workspaces/main"
	extra := t.TempDir()
	c.Folders = []model.Folder{{HostPath: extra, ContainerPath: "/workspaces/extra"}}
	if err := (&Provider{}).Up(context.Background(), c, nil); err != nil {
		t.Fatalf("Up: %v", err)
	}
	var unpacked []string
	for _, argv := range f.argvAll(t, devcontainerBin) {
		if i := slices.Index(argv, "-C"); i >= 0 && contains(argv, []string{"tar", "-x", "-p"}) {
			unpacked = append(unpacked, argv[i+1])
		}
	}
	if want := []string{"/workspaces/main", "/workspaces/extra"}; !slices.Equal(unpacked, want) {
		t.Errorf("unpacked into %v, want %v", unpacked, want)
	}
}

func TestRemoveDeletesEveryFolderVolume(t *testing.T) {
	f := newFakePath(t)
	f.install(t, dockerBin, "abc123\n", 0)

	c := isolatedContainer(t)
	c.Folders = []model.Folder{{HostPath: "/src/extra", ContainerPath: "/workspaces/extra"}}
	if err := (&Provider{}).Remove(context.Background(), c, provider.RemoveOpts{}); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	for _, v := range []string{"dev-ws-demo", FolderVolumeName("ws", "demo", "/src/extra")} {
		if !f.calledWith(t, dockerBin, []string{"volume", "rm", "--force", v}) {
			t.Errorf("Remove did not delete %s; docker calls were %v", v, f.argvAll(t, dockerBin))
		}
	}
}

func TestUpBuildsForTheEnginePlatform(t *testing.T) {
	f := newFakePath(t)
	f.install(t, devcontainerBin, "", 0)
	f.install(t, dockerBin, "linux/arm64\n", 0)

	if err := (&Provider{}).Up(context.Background(), testContainer(), nil); err != nil {
		t.Fatalf("Up: %v", err)
	}
	if !f.calledWith(t, dockerBin, []string{"version", "--format", "{{.Server.Os}}/{{.Server.Arch}}"}) {
		t.Errorf("docker was not asked for the engine platform: %v", f.argvAll(t, dockerBin))
	}
	if got, _ := f.env(t, devcontainerBin, platformEnv); got != "linux/arm64" {
		t.Errorf("up saw %s=%q, want linux/arm64", platformEnv, got)
	}
}

func TestRebuildBuildsForTheEnginePlatform(t *testing.T) {
	f := newFakePath(t)
	f.install(t, devcontainerBin, "", 0)
	f.install(t, dockerBin, "linux/amd64", 0)

	if err := (&Provider{}).Rebuild(context.Background(), testContainer(), nil, provider.RebuildOpts{}); err != nil {
		t.Fatalf("Rebuild: %v", err)
	}
	if got, _ := f.env(t, devcontainerBin, platformEnv); got != "linux/amd64" {
		t.Errorf("rebuild saw %s=%q, want linux/amd64", platformEnv, got)
	}
}

// An operator's own platform is deliberate, emulation included.
func TestUpKeepsTheOperatorsPlatform(t *testing.T) {
	f := newFakePath(t)
	f.install(t, devcontainerBin, "", 0)
	// No snapshot tag, and "linux/arm64" must not be reachable as an answer.
	f.installScripted(t, dockerBin, `[ "$1" = image ] && exit 1; printf 'linux/arm64\n'`)
	t.Setenv(platformEnv, "linux/amd64")

	if err := (&Provider{}).Up(context.Background(), testContainer(), nil); err != nil {
		t.Fatalf("Up: %v", err)
	}
	if got, _ := f.env(t, devcontainerBin, platformEnv); got != "linux/amd64" {
		t.Errorf("up saw %s=%q, want the operator's linux/amd64", platformEnv, got)
	}
	for _, a := range f.argvAll(t, dockerBin) {
		if !contains(a, []string{"image", "inspect"}) || a[len(a)-1] != SnapshotTag("ws", "demo") {
			t.Errorf("docker was called despite an operator platform: %v", a)
		}
	}
}

func TestUpRunsWithoutAPlatformWhenTheProbeFails(t *testing.T) {
	for name, stub := range map[string]struct {
		out  string
		code int
	}{
		"exit":       {"", 1},
		"garbage":    {"Cannot connect to the Docker daemon\n", 0},
		"empty arch": {"linux/\n", 0},
		"empty os":   {"/arm64\n", 0},
		"too many":   {"linux/arm/v7\n", 0},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFakePath(t)
			f.install(t, devcontainerBin, "", 0)
			f.install(t, dockerBin, stub.out, stub.code)

			if err := (&Provider{}).Up(context.Background(), testContainer(), nil); err != nil {
				t.Fatalf("Up: %v", err)
			}
			if f.argv(t, devcontainerBin)[0] != "up" {
				t.Fatalf("up did not run: %v", f.argvAll(t, devcontainerBin))
			}
			if got, ok := f.env(t, devcontainerBin, platformEnv); ok && got != "" {
				t.Errorf("up saw %s=%q after a failed probe", platformEnv, got)
			}
		})
	}
}

// installScripted replaces a stub with one that logs like install and then runs
// body, a shell fragment with the call's arguments in "$@".
func (f *fakeBin) installScripted(t *testing.T, name, body string) {
	t.Helper()
	log := filepath.Join(f.dir, name+".argv")
	script := "#!/bin/sh\n" +
		"for a in \"$@\"; do printf '%s\\n' \"$a\" >> " + shellQuote(log) + "; done\n" +
		"printf '%s\\n' " + shellQuote(callSeparator) + " >> " + shellQuote(log) + "\n" +
		body + "\nexit 0\n"
	if err := os.WriteFile(filepath.Join(f.dir, name), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
}

// noVolumes is a docker that has no volume and no container.
const noVolumes = `[ "$1" = volume ] && [ "$2" = inspect ] && exit 1`

func rebuildVerbs(f *fakeBin, t *testing.T) []string {
	var verbs []string
	for _, argv := range f.argvAll(t, devcontainerBin) {
		verbs = append(verbs, argv[0])
	}
	return verbs
}

func TestRebuildWithSeedSeedsBeforeTheLifecycleHooks(t *testing.T) {
	f := newFakePath(t)
	f.install(t, devcontainerBin, "", 0)
	f.installScripted(t, dockerBin, noVolumes)

	err := (&Provider{}).Rebuild(context.Background(), isolatedContainer(t), nil, provider.RebuildOpts{Seed: true})
	if err != nil {
		t.Fatalf("Rebuild: %v", err)
	}
	want := []string{"up", "exec", "exec", "exec", "run-user-commands"}
	if got := rebuildVerbs(f, t); !slices.Equal(got, want) {
		t.Fatalf("devcontainer calls = %v, want %v", got, want)
	}
	up := f.argvAll(t, devcontainerBin)[0]
	for _, w := range []string{"--remove-existing-container", "--skip-post-create"} {
		if !contains(up, []string{w}) {
			t.Errorf("up is missing %s: %v", w, up)
		}
	}
}

func TestRebuildWithoutSeedNeverSeeds(t *testing.T) {
	f := newFakePath(t)
	f.install(t, devcontainerBin, "", 0)
	f.installScripted(t, dockerBin, "")

	if err := (&Provider{}).Rebuild(context.Background(), isolatedContainer(t), nil, provider.RebuildOpts{}); err != nil {
		t.Fatalf("Rebuild: %v", err)
	}
	calls := f.argvAll(t, devcontainerBin)
	if len(calls) != 1 || calls[0][0] != "up" || contains(calls[0], []string{"--skip-post-create"}) {
		t.Errorf("a rebuild without Seed seeded: %v", calls)
	}
}

func TestRebuildWithSeedRefusesAnExistingVolume(t *testing.T) {
	f := newFakePath(t)
	f.install(t, devcontainerBin, "", 0)
	f.installScripted(t, dockerBin, "")

	err := (&Provider{}).Rebuild(context.Background(), isolatedContainer(t), nil, provider.RebuildOpts{Seed: true})
	if err == nil || !strings.Contains(err.Error(), VolumeName("ws", "demo")) {
		t.Fatalf("err = %v, want one naming %s", err, VolumeName("ws", "demo"))
	}
	if _, statErr := os.Stat(filepath.Join(f.dir, devcontainerBin+".argv")); statErr == nil {
		t.Errorf("devcontainer ran despite the refusal: %v", f.argvAll(t, devcontainerBin))
	}
}

func TestRebuildWithSeedCleansUpAFailedSeed(t *testing.T) {
	f := newFakePath(t)
	f.installScripted(t, devcontainerBin, `case "$*" in *tar*) exit 1;; esac`)
	f.installScripted(t, dockerBin, noVolumes+"\n"+`[ "$1" = ps ] && echo abc123`)

	c := isolatedContainer(t)
	c.PersistState = true
	err := (&Provider{}).Rebuild(context.Background(), c, nil, provider.RebuildOpts{Seed: true})
	if err == nil || !strings.Contains(err.Error(), "copying") {
		t.Fatalf("err = %v, want the seed's own error", err)
	}
	for _, want := range [][]string{
		{"rm", "--force", "abc123"},
		{"volume", "rm", "--force", "dev-ws-demo"},
	} {
		if !f.calledWith(t, dockerBin, want) {
			t.Errorf("docker was not called with %v: %v", want, f.argvAll(t, dockerBin))
		}
	}
	for _, argv := range f.argvAll(t, dockerBin) {
		if slices.Contains(argv, StateVolumeName("ws", "demo")) {
			t.Errorf("cleanup touched the state volume: %v", argv)
		}
	}
}

func TestRebuildWithSeedCleansUpAFailedUpWithNoContainer(t *testing.T) {
	f := newFakePath(t)
	f.installScripted(t, devcontainerBin, `exit 1`)
	f.installScripted(t, dockerBin, noVolumes)

	err := (&Provider{}).Rebuild(context.Background(), isolatedContainer(t), nil, provider.RebuildOpts{Seed: true})
	if err == nil || !strings.Contains(err.Error(), "starting container") {
		t.Fatalf("err = %v, want the up's own error", err)
	}
	for _, argv := range f.argvAll(t, dockerBin) {
		if argv[0] == "rm" {
			t.Errorf("docker rm ran with no container: %v", argv)
		}
	}
	if !f.calledWith(t, dockerBin, []string{"volume", "rm", "--force", "dev-ws-demo"}) {
		t.Errorf("the volume was not removed: %v", f.argvAll(t, dockerBin))
	}
}

func TestRebuildWithSeedReportsAFailedHookAsALifecycleError(t *testing.T) {
	f := newFakePath(t)
	f.installScripted(t, devcontainerBin, `[ "$1" = run-user-commands ] && exit 1`)
	f.installScripted(t, dockerBin, noVolumes)

	err := (&Provider{}).Rebuild(context.Background(), isolatedContainer(t), nil, provider.RebuildOpts{Seed: true})
	var le *provider.LifecycleError
	if !errors.As(err, &le) {
		t.Fatalf("err = %v, want a *provider.LifecycleError", err)
	}
	for _, argv := range f.argvAll(t, dockerBin) {
		if argv[0] == "rm" || (argv[0] == "volume" && argv[1] == "rm") {
			t.Errorf("a failed hook removed something: %v", argv)
		}
	}
}

func TestEngineArchAsksTheEngine(t *testing.T) {
	f := newFakePath(t)
	f.install(t, dockerBin, "linux/arm64\n", 0)
	t.Setenv(platformEnv, "")

	got, err := EngineArch(context.Background())
	if err != nil || got != "arm64" {
		t.Errorf("EngineArch = %q, %v; want arm64", got, err)
	}
}

func TestEngineArchHonoursTheOperatorsPlatform(t *testing.T) {
	f := newFakePath(t)
	f.install(t, dockerBin, "linux/arm64\n", 0)
	t.Setenv(platformEnv, "linux/amd64")

	got, err := EngineArch(context.Background())
	if err != nil || got != "amd64" {
		t.Errorf("EngineArch = %q, %v; want amd64", got, err)
	}
}

func TestEngineArchFailsWhenTheEngineAnswersNothing(t *testing.T) {
	f := newFakePath(t)
	f.install(t, dockerBin, "", 1)
	t.Setenv(platformEnv, "")

	if got, err := EngineArch(context.Background()); err == nil {
		t.Errorf("EngineArch = %q with no answer, want an error", got)
	}
}
