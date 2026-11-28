package cli

import (
	"bytes"
	"testing"

	"github.com/spf13/cobra"

	"github.com/duy0611/dev-cli/internal/provider/k8s"
)

// newFullRoot mirrors Execute's command registrations. The execute helper in
// args_test.go registers only provider, workspace and container, so it cannot
// prove the aliases of the other top-level commands.
func newFullRoot(a *app) *cobra.Command {
	root := newRootCmd("test")
	root.AddCommand(
		newProviderCmd(a),
		newWorkspaceCmd(a),
		newContainerCmd(a),
		newDiffCmd(a),
		newWorktreeCmd(a),
		newAuditCmd(a),
	)
	root.SilenceErrors = true
	root.SilenceUsage = true
	return root
}

// topLevelAliases is the approved set. workspace's ws predates this change.
var topLevelAliases = map[string]string{
	"p":  "provider",
	"ws": "workspace",
	"c":  "container",
	"d":  "diff",
	"wt": "worktree",
	"a":  "audit",
}

func TestTopLevelAliasesResolveToCanonicalCommands(t *testing.T) {
	a, _ := newTestApp(t)
	root := newFullRoot(a)

	for alias, canonical := range topLevelAliases {
		want, _, err := root.Find([]string{canonical})
		if err != nil {
			t.Fatalf("find %s: %v", canonical, err)
		}
		got, _, err := root.Find([]string{alias})
		if err != nil {
			t.Errorf("find alias %s: %v", alias, err)
			continue
		}
		if got != want {
			t.Errorf("dev %s resolves to %q, want %q", alias, got.Name(), want.Name())
		}
		if len(got.Aliases) != 1 || got.Aliases[0] != alias {
			t.Errorf("%s aliases = %v, want [%s]", got.Name(), got.Aliases, alias)
		}
	}
}

func TestAliasSubcommandsResolveToSameCommand(t *testing.T) {
	a, _ := newTestApp(t)
	root := newFullRoot(a)

	for _, argv := range [][]string{
		{"p", "list"},
		{"c", "list"},
		{"c", "create"},
		{"d", "edit"},
		{"wt", "list"},
	} {
		canonical := append([]string{topLevelAliases[argv[0]]}, argv[1:]...)
		want, _, err := root.Find(canonical)
		if err != nil {
			t.Fatalf("find %v: %v", canonical, err)
		}
		got, _, err := root.Find(argv)
		if err != nil {
			t.Errorf("find %v: %v", argv, err)
			continue
		}
		if got != want {
			t.Errorf("dev %v resolves to %q under %q, want %q under %q",
				argv, got.Name(), got.Parent().Name(), want.Name(), want.Parent().Name())
		}
	}
}

// Cobra resolves aliases silently, first match wins, so a collision would only
// show up as the wrong command running.
func TestAliasesDoNotCollide(t *testing.T) {
	a, _ := newTestApp(t)
	root := newFullRoot(a)

	canonical := make(map[string]bool, len(root.Commands()))
	for _, cmd := range root.Commands() {
		canonical[cmd.Name()] = true
	}

	owner := make(map[string]string)
	for _, cmd := range root.Commands() {
		for _, alias := range cmd.Aliases {
			if canonical[alias] {
				t.Errorf("alias %q on %s is also a canonical command name", alias, cmd.Name())
			}
			if prev, ok := owner[alias]; ok {
				t.Errorf("alias %q used by both %s and %s", alias, prev, cmd.Name())
			}
			owner[alias] = cmd.Name()
		}
	}
}

// The smoke run proves the alias reaches the same RunE, not just the same
// *cobra.Command: both spellings print the empty list and exit 0.
func TestAliasSmokeRunsTheSameCommand(t *testing.T) {
	a, _ := newTestApp(t)
	if err := runProviderConfigure(a, "p", "local", k8s.Config{}); err != nil {
		t.Fatal(err)
	}
	if err := runWorkspaceInit(a, "ws", "p", false); err != nil {
		t.Fatal(err)
	}

	run := func(argv ...string) (int, string) {
		var out bytes.Buffer
		a.out = &out
		root := newFullRoot(a)
		root.SetOut(&out)
		root.SetErr(&out)
		root.SetArgs(argv)
		return exitCodeOf(root.Execute()), out.String()
	}

	canonicalCode, canonicalOut := run("container", "list")
	aliasCode, aliasOut := run("c", "list")
	if canonicalCode != exitOK {
		t.Fatalf("dev container list exited %d: %s", canonicalCode, canonicalOut)
	}
	if aliasCode != canonicalCode || aliasOut != canonicalOut {
		t.Errorf("dev c list = (%d, %q), want (%d, %q)",
			aliasCode, aliasOut, canonicalCode, canonicalOut)
	}
}
