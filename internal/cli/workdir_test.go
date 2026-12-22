package cli

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/duy0611/dev-cli/internal/model"
	"github.com/duy0611/dev-cli/internal/provider/local"
)

func mkdirs(t *testing.T, parts ...string) string {
	t.Helper()
	p := filepath.Join(parts...)
	if err := os.MkdirAll(p, 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func realTemp(t *testing.T) string {
	t.Helper()
	d, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func wantDir(t *testing.T, c model.Container, kind model.ProviderKind, host, want string) {
	t.Helper()
	got, err := containerDir(c, kind, host)
	if err != nil {
		t.Fatalf("containerDir(%s): %v", host, err)
	}
	if got != want {
		t.Fatalf("containerDir(%s) = %q, want %q", host, got, want)
	}
}

func TestContainerDirPrimaryNestedDir(t *testing.T) {
	src := mkdirs(t, realTemp(t), "box")
	fix := mkdirs(t, src, "wt", "fix")
	c := model.Container{Name: "c", Mode: model.ModeGuarded, Source: src, SourceKind: model.SourceFolder}
	wantDir(t, c, model.KindLocal, fix, "/workspaces/box/wt/fix")
}

func TestContainerDirPrimaryItself(t *testing.T) {
	src := mkdirs(t, realTemp(t), "box")
	c := model.Container{Name: "c", Mode: model.ModeGuarded, Source: src, SourceKind: model.SourceFolder}
	wantDir(t, c, model.KindLocal, src, "/workspaces/box")
}

func TestContainerDirGuardedGitRoot(t *testing.T) {
	repo := initRepo(t)
	repo, err := filepath.EvalSymlinks(repo)
	if err != nil {
		t.Fatal(err)
	}
	sub := mkdirs(t, repo, "sub")
	other := mkdirs(t, repo, "other")
	c := model.Container{Name: "c", Mode: model.ModeGuarded, Source: sub, SourceKind: model.SourceFolder}
	wantDir(t, c, model.KindLocal, other, "/workspaces/"+filepath.Base(repo)+"/other")
}

func TestContainerDirWorktreePrimary(t *testing.T) {
	src := mkdirs(t, realTemp(t), "wt")
	inner := mkdirs(t, src, "a")
	c := model.Container{Name: "c", Mode: model.ModeGuarded, Source: src, SourceKind: model.SourceFolder, WorktreeRepo: "/some/repo/.git"}
	wantDir(t, c, model.KindLocal, inner, inner)
}

func TestContainerDirIsolatedPrimary(t *testing.T) {
	src := mkdirs(t, realTemp(t), "box")
	inner := mkdirs(t, src, "a")
	c := model.Container{Name: "c", Mode: model.ModeIsolated, Source: src, SourceKind: model.SourceFolder}
	wantDir(t, c, model.KindLocal, inner, local.WorkspaceFolderOf(c)+"/a")
}

func TestContainerDirExtraFolder(t *testing.T) {
	root := realTemp(t)
	src := mkdirs(t, root, "box")
	wts := mkdirs(t, root, "wts")
	fix := mkdirs(t, wts, "fix-header")
	c := model.Container{
		Name: "c", Mode: model.ModeGuarded, Source: src, SourceKind: model.SourceFolder,
		Folders: []model.Folder{{HostPath: wts, ContainerPath: "/workspaces/wts"}},
	}
	wantDir(t, c, model.KindLocal, fix, "/workspaces/wts/fix-header")
}

func TestContainerDirSiblingPrefixIsNotInside(t *testing.T) {
	root := realTemp(t)
	repo := mkdirs(t, root, "repo")
	sib := mkdirs(t, root, "repo-2")
	c := model.Container{
		Name: "c", Mode: model.ModeGuarded, Source: mkdirs(t, root, "box"), SourceKind: model.SourceFolder,
		Folders: []model.Folder{{HostPath: repo, ContainerPath: "/workspaces/repo"}},
	}
	if _, err := containerDir(c, model.KindLocal, sib); err == nil || exitCodeOf(err) != exitUsage {
		t.Fatalf("err = %v, want usage error", err)
	}
}

func TestContainerDirSymlinkedPath(t *testing.T) {
	src := mkdirs(t, realTemp(t), "box")
	target := mkdirs(t, src, "real")
	link := filepath.Join(realTemp(t), "link")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	c := model.Container{Name: "c", Mode: model.ModeGuarded, Source: src, SourceKind: model.SourceFolder}
	wantDir(t, c, model.KindLocal, link, "/workspaces/box/real")
}

func TestContainerDirRelativePath(t *testing.T) {
	src := mkdirs(t, realTemp(t), "box")
	mkdirs(t, src, "wt", "fix")
	t.Chdir(src)
	c := model.Container{Name: "c", Mode: model.ModeGuarded, Source: src, SourceKind: model.SourceFolder}
	wantDir(t, c, model.KindLocal, "wt/fix", "/workspaces/box/wt/fix")
}

func TestContainerDirK8sIsRelative(t *testing.T) {
	src := mkdirs(t, realTemp(t), "box")
	fix := mkdirs(t, src, "wt", "fix")
	c := model.Container{Name: "c", Mode: model.ModeIsolated, Source: src, SourceKind: model.SourceFolder}
	wantDir(t, c, model.KindK8s, fix, "wt/fix")
	wantDir(t, c, model.KindK8s, src, ".")
}

func TestContainerDirRefusals(t *testing.T) {
	root := realTemp(t)
	src := mkdirs(t, root, "box")
	wts := mkdirs(t, root, "wts")
	outside := mkdirs(t, root, "elsewhere")
	file := filepath.Join(src, "f")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	c := model.Container{
		Name: "c", Mode: model.ModeGuarded, Source: src, SourceKind: model.SourceFolder,
		Folders: []model.Folder{{HostPath: wts, ContainerPath: "/workspaces/wts"}},
	}
	missing := filepath.Join(src, "nope")

	tests := []struct {
		name string
		c    model.Container
		path string
		want []string
	}{
		{"missing", c, missing, []string{missing}},
		{"file", c, file, []string{file}},
		{"outside", c, outside, []string{"--workdir", outside, src, wts}},
		{"no folder", model.Container{Name: "bare", SourceKind: model.SourceNone}, src, []string{"has no folder"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := containerDir(tt.c, model.KindLocal, tt.path)
			if err == nil {
				t.Fatal("want error")
			}
			if exitCodeOf(err) != exitUsage {
				t.Fatalf("exit code = %d, want usage", exitCodeOf(err))
			}
			for _, w := range tt.want {
				if !strings.Contains(err.Error(), w) {
					t.Fatalf("error %q lacks %q", err, w)
				}
			}
		})
	}
}

// seedFakeWorkdir is seedFake with a directory under the container's folder,
// returning the app, its host path and the in-container path it maps to.
func seedFakeWorkdir(t *testing.T, status model.Status) (a *app, host, inside string) {
	t.Helper()
	a = seedFake(t, status)
	st, err := a.store()
	if err != nil {
		t.Fatal(err)
	}
	c, err := st.GetContainer("ws", "api")
	if err != nil {
		t.Fatal(err)
	}
	host = mkdirs(t, c.Source, "wt", "fix")
	return a, host, "/workspaces/" + filepath.Base(c.Source) + "/wt/fix"
}

func TestStartAgentWorkdirReachesOnlyTheAgentExec(t *testing.T) {
	a, host, inside := seedFakeWorkdir(t, model.StatusStopped)

	if err := runContainerStartAgent(t.Context(), a, "", "api", "claude", "", nil, kubeFlags{}, nil, host); err != nil {
		t.Fatal(err)
	}

	if len(fake.execs) < 2 {
		t.Fatalf("ran %d execs, want a presence check and the agent", len(fake.execs))
	}
	last := len(fake.execs) - 1
	if fake.execs[last].dir != inside {
		t.Errorf("agent dir = %q, want %q", fake.execs[last].dir, inside)
	}
	for _, e := range fake.execs[:last] {
		if e.dir != "" {
			t.Errorf("exec %v ran in %q, want the workspace folder", e.cmd, e.dir)
		}
	}
}

func TestStartAgentTeamWorkdir(t *testing.T) {
	a := seedFakeTeam(t)
	st, err := a.store()
	if err != nil {
		t.Fatal(err)
	}
	c, err := st.GetContainer("ws", "api")
	if err != nil {
		t.Fatal(err)
	}
	o := validTeamOpts()
	o.workdir = mkdirs(t, c.Source, "wt", "fix")
	inside := "/workspaces/" + filepath.Base(c.Source) + "/wt/fix"

	if err := runContainerStartAgentTeam(t.Context(), a, "", "api", o, nil, kubeFlags{}, nil); err != nil {
		t.Fatal(err)
	}

	last := len(fake.execs) - 1
	if fake.execs[last].dir != inside {
		t.Errorf("lead dir = %q, want %q", fake.execs[last].dir, inside)
	}
	for _, e := range fake.execs[:last] {
		if e.dir != "" {
			t.Errorf("exec %v ran in %q, want the workspace folder", e.cmd, e.dir)
		}
	}
}

func TestShellAndExecWorkdir(t *testing.T) {
	a, host, inside := seedFakeWorkdir(t, model.StatusRunning)
	fake.outputs = map[string]string{"sh -c command -v zsh || command -v bash || command -v sh": "/bin/sh\n"}

	if err := runContainerExec(t.Context(), a, "", "api", []string{"pwd"}, kubeFlags{}, nil, host); err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(fake.execs, func(e recordedExec) bool { return slices.Equal(e.cmd, []string{"pwd"}) })
	if i < 0 || fake.execs[i].dir != inside {
		t.Errorf("exec: %+v, want dir %q", fake.execs, inside)
	}

	if err := runContainerShell(t.Context(), a, "", "api", kubeFlags{}, nil, host); err != nil {
		t.Fatal(err)
	}
	last := fake.execs[len(fake.execs)-1]
	if last.dir != inside {
		t.Errorf("shell dir = %q, want %q (cmd %v)", last.dir, inside, last.cmd)
	}
}

func TestWorkdirRefusedBeforeAnythingRuns(t *testing.T) {
	a := seedFake(t, model.StatusStopped)
	outside := t.TempDir()

	err := runContainerStartAgent(t.Context(), a, "", "api", "claude", "", nil, kubeFlags{}, nil, outside)
	if exitCodeOf(err) != exitUsage {
		t.Fatalf("err = %v (exit %d), want a usage error", err, exitCodeOf(err))
	}
	if slices.Contains(fake.log, "up") {
		t.Errorf("started the container before refusing: %v", fake.log)
	}
	if len(fake.execs) != 0 {
		t.Errorf("ran %d execs after refusing", len(fake.execs))
	}
}

// trustExecs are the dirs the recorded execs were asked to trust, in order.
func trustExecs() []string {
	var out []string
	for _, e := range fake.execs {
		if len(e.cmd) == 5 && e.cmd[0] == "sh" && e.cmd[3] == "trust" {
			out = append(out, e.cmd[4])
		}
	}
	return out
}

// seedGuardedWorkdir is seedFake with a guarded container, and a worktree
// of another repository added at <source>/w after the seeding.
func seedGuardedWorkdir(t *testing.T, status model.Status) (a *app, source string) {
	t.Helper()
	requireGit(t)
	a = seedFake(t, status)
	st, err := a.store()
	if err != nil {
		t.Fatal(err)
	}
	c, err := st.GetContainer("ws", "api")
	if err != nil {
		t.Fatal(err)
	}
	c.Source, _ = filepath.EvalSymlinks(c.Source)
	c.Mode = model.ModeGuarded
	if err := st.SetContainerMode(c); err != nil {
		t.Fatal(err)
	}
	return a, c.Source
}

func TestStartAgentWorkdirTrustsTheWorktreeRoot(t *testing.T) {
	a, source := seedGuardedWorkdir(t, model.StatusRunning)
	repo := initRepo(t)
	gitIn(t, repo, "worktree", "add", "-q", "-b", "b1", filepath.Join(source, "w"))
	sub := mkdirs(t, source, "w", "sub")
	inside := "/workspaces/" + filepath.Base(source) + "/w"

	if err := runContainerStartAgent(t.Context(), a, "", "api", "claude", "", nil, kubeFlags{}, nil, sub); err != nil {
		t.Fatal(err)
	}

	last := len(fake.execs) - 1
	if fake.execs[last].dir != inside+"/sub" {
		t.Fatalf("last exec = %+v, want the agent in %s/sub", fake.execs[last], inside)
	}
	i := slices.IndexFunc(fake.execs, func(e recordedExec) bool {
		return len(e.cmd) == 5 && e.cmd[3] == "trust" && e.cmd[4] == inside
	})
	if i < 0 || i >= last {
		t.Errorf("trust exec for %s at %d, want one before the agent's at %d: %v", inside, i, last, trustExecs())
	}
}

func TestExecWorkdirOutsideARepoTrustsNothing(t *testing.T) {
	a, source := seedGuardedWorkdir(t, model.StatusRunning)
	plain := mkdirs(t, source, "plain")

	if err := runContainerExec(t.Context(), a, "", "api", []string{"true"}, kubeFlags{}, nil, plain); err != nil {
		t.Fatal(err)
	}
	if got := trustExecs(); len(got) != 0 {
		t.Errorf("trusted %v for a directory outside any repository", got)
	}
}

func TestShellAndExecWorkdirTrustTheWorktreeRoot(t *testing.T) {
	a, source := seedGuardedWorkdir(t, model.StatusRunning)
	fake.outputs = map[string]string{"sh -c command -v zsh || command -v bash || command -v sh": "/bin/sh\n"}
	repo := initRepo(t)
	gitIn(t, repo, "worktree", "add", "-q", "-b", "b1", filepath.Join(source, "w"))
	inside := "/workspaces/" + filepath.Base(source) + "/w"

	if err := runContainerExec(t.Context(), a, "", "api", []string{"true"}, kubeFlags{}, nil, filepath.Join(source, "w")); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(trustExecs(), inside) {
		t.Errorf("exec trusted %v, want %s", trustExecs(), inside)
	}
	fake.execs = nil
	if err := runContainerShell(t.Context(), a, "", "api", kubeFlags{}, nil, filepath.Join(source, "w")); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(trustExecs(), inside) {
		t.Errorf("shell trusted %v, want %s", trustExecs(), inside)
	}
}
