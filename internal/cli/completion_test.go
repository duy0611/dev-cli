package cli

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/duy0611/dev-cli/internal/model"
)

// completeProbe drives the real hidden `__complete` command, so registration,
// aliases and flag scoping are exercised together. It returns the candidates
// and the directive line the shell reads.
func completeProbe(t *testing.T, a *app, argv ...string) ([]string, string) {
	t.Helper()

	var out bytes.Buffer
	root := newRootCmd("test")
	root.AddCommand(
		newProviderCmd(a), newWorkspaceCmd(a), newContainerCmd(a),
		newWorktreeCmd(a), newDiffCmd(a), newAuditCmd(a),
	)
	root.SilenceErrors = true
	root.SilenceUsage = true
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetArgs(append([]string{"__complete"}, argv...))
	if err := root.Execute(); err != nil {
		t.Fatalf("__complete %s: %v", strings.Join(argv, " "), err)
	}

	// Cobra appends a debug line after the directive when stderr is the same
	// writer, so stop at the directive rather than reading to the end.
	var candidates []string
	directive := ""
	for _, line := range strings.Split(out.String(), "\n") {
		if strings.HasPrefix(line, ":") {
			directive = line
			break
		}
		if line != "" {
			candidates = append(candidates, line)
		}
	}
	if directive == "" {
		t.Fatalf("__complete %s: no directive line in %q", strings.Join(argv, " "), out.String())
	}
	return candidates, directive
}

// seedCompletions fills two workspaces with containers, and one with a
// worktree, so a probe can tell scoping apart from a list of everything.
func seedCompletions(t *testing.T, a *app) {
	t.Helper()
	seedWorkspace(t, a) // provider p, workspace ws, active
	if err := runWorkspaceInit(a, "prod", "p", false); err != nil {
		t.Fatalf("workspace init prod: %v", err)
	}

	st, err := a.store()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []model.Container{
		{Name: "api", WorkspaceName: "ws", SourceKind: model.SourceNone, Mode: model.ModeIsolated, PersistState: true},
		{Name: "web", WorkspaceName: "ws", SourceKind: model.SourceNone, Mode: model.ModeIsolated, PersistState: true},
		{Name: "billing", WorkspaceName: "prod", SourceKind: model.SourceNone, Mode: model.ModeIsolated, PersistState: true},
	} {
		if err := st.CreateContainer(c); err != nil {
			t.Fatalf("CreateContainer %s: %v", c.Name, err)
		}
	}
	if err := st.CreateWorktree(model.Worktree{
		WorkspaceName: "ws", Name: "feat", Repo: "/repo", Branch: "feat", Path: "/tmp/feat",
	}); err != nil {
		t.Fatalf("CreateWorktree: %v", err)
	}
}

func assertCandidates(t *testing.T, got []string, directive string, want ...string) {
	t.Helper()
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("candidates = %v, want %v", got, want)
	}
	if directive != ":4" {
		t.Errorf("directive = %q, want :4 (no file completion)", directive)
	}
}

func TestCompleteContainerNames(t *testing.T) {
	a, _ := newTestApp(t)
	seedCompletions(t, a)

	// The active workspace scopes the list.
	got, directive := completeProbe(t, a, "container", "start", "")
	assertCandidates(t, got, directive, "api", "web")

	// Aliases walk the same tree.
	got, directive = completeProbe(t, a, "c", "stop", "")
	assertCandidates(t, got, directive, "api", "web")

	// --workspace re-scopes it, even before the name is typed.
	got, directive = completeProbe(t, a, "container", "start", "--workspace", "prod", "")
	assertCandidates(t, got, directive, "billing")

	// Nothing is offered after the name, nor for the command that runs
	// inside it.
	got, directive = completeProbe(t, a, "container", "exec", "api", "--", "ls")
	assertCandidates(t, got, directive)
}

func TestCompleteContainerNamesWithoutActiveWorkspace(t *testing.T) {
	a, _ := newTestApp(t)
	seedCompletions(t, a)

	st, err := a.store()
	if err != nil {
		t.Fatal(err)
	}
	if err := st.ClearActiveWorkspace(); err != nil {
		t.Fatal(err)
	}

	// Every workspace's containers, once each: TAB stays useful before
	// `dev workspace use`.
	got, directive := completeProbe(t, a, "container", "logs", "")
	assertCandidates(t, got, directive, "billing", "api", "web")
}

func TestCompleteWorkspaceNames(t *testing.T) {
	a, _ := newTestApp(t)
	seedCompletions(t, a)

	got, directive := completeProbe(t, a, "workspace", "use", "")
	assertCandidates(t, got, directive, "prod", "ws")

	got, directive = completeProbe(t, a, "ws", "show", "")
	assertCandidates(t, got, directive, "prod", "ws")

	// The flag helper covers every command that carries --workspace.
	got, directive = completeProbe(t, a, "container", "list", "--workspace", "")
	assertCandidates(t, got, directive, "prod", "ws")
}

func TestCompleteWorktreeNames(t *testing.T) {
	a, _ := newTestApp(t)
	seedCompletions(t, a)

	got, directive := completeProbe(t, a, "worktree", "remove", "")
	assertCandidates(t, got, directive, "feat")

	// `container create NAME` uses the checkout of the worktree of that name,
	// so the worktree's name is the value worth offering.
	got, directive = completeProbe(t, a, "container", "create", "")
	assertCandidates(t, got, directive, "feat")
}

func TestCompleteFlagsNamingExistingObjects(t *testing.T) {
	a, _ := newTestApp(t)
	seedCompletions(t, a)

	got, directive := completeProbe(t, a, "container", "create", "--from", "")
	assertCandidates(t, got, directive, "api", "web")

	got, directive = completeProbe(t, a, "workspace", "init", "--from", "")
	assertCandidates(t, got, directive, "prod", "ws")

	got, directive = completeProbe(t, a, "workspace", "init", "--provider", "")
	assertCandidates(t, got, directive, "p")

	got, directive = completeProbe(t, a, "audit", "--container", "")
	assertCandidates(t, got, directive, "api", "web")
}

func TestCompleteSSHAgentStateThenWorkspace(t *testing.T) {
	a, _ := newTestApp(t)
	seedCompletions(t, a)

	got, directive := completeProbe(t, a, "workspace", "ssh-agent", "")
	assertCandidates(t, got, directive, "on", "off")

	got, directive = completeProbe(t, a, "workspace", "ssh-agent", "on", "")
	assertCandidates(t, got, directive, "prod", "ws")

	got, directive = completeProbe(t, a, "workspace", "ssh-agent", "on", "ws", "")
	assertCandidates(t, got, directive)
}

func TestCompletionCreatesNoState(t *testing.T) {
	a, _ := newTestApp(t)
	dir := os.Getenv("DEV_STATE")

	// A TAB on a fresh machine must not create the database or its directory.
	got, directive := completeProbe(t, a, "workspace", "use", "")
	assertCandidates(t, got, directive)

	if _, err := os.Stat(filepath.Join(dir, "dev.db")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("completion touched the database: %v", err)
	}
}
