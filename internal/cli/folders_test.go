package cli

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/duy0611/dev-cli/internal/model"
	"github.com/duy0611/dev-cli/internal/provider/k8s"
	"github.com/duy0611/dev-cli/internal/provider/local"
	"github.com/duy0611/dev-cli/internal/xpath"
)

// twoRepos makes workspace/something/repo-1 and repo-2, each a repository,
// resolved.
func twoRepos(t *testing.T) (string, string) {
	t.Helper()
	requireGit(t)
	parent, _ := filepath.EvalSymlinks(t.TempDir())
	var out []string
	for _, name := range []string{"repo-1", "repo-2"} {
		dir := filepath.Join(parent, name)
		if err := os.Rename(initRepo(t), dir); err != nil {
			t.Fatal(err)
		}
		out = append(out, dir)
	}
	return out[0], out[1]
}

func TestCreateRecordsExtraFolders(t *testing.T) {
	a, out := newTestApp(t)
	seedWorkspace(t, a)
	repo1, repo2 := twoRepos(t)

	if err := runContainerCreate(t.Context(), a, "", "multi", repo1,
		createOpts{generate: true, tools: []string{"yq"}, noStart: true, extraFolders: []string{repo2}}); err != nil {
		t.Fatalf("create: %v", err)
	}
	c := containerRow(t, a, "multi")
	want := []model.Folder{{HostPath: repo2, ContainerPath: "/workspaces/repo-2"}}
	if c.Source != repo1 || !slices.Equal(c.Folders, want) {
		t.Errorf("source=%q folders=%v, want %q and %v", c.Source, c.Folders, repo1, want)
	}
	if !strings.Contains(out.String(), "these repositories") || !strings.Contains(out.String(), "repo-2") {
		t.Errorf("create did not name both guarded repositories:\n%s", out)
	}
}

func TestCreateWithRepeatedFolderFlag(t *testing.T) {
	a, _ := newTestApp(t)
	seedWorkspace(t, a)
	repo1, repo2 := twoRepos(t)
	if err := runIn(t, a, "container", "create", "multi", "--folder", repo1, "--folder", repo2,
		"--generate", "--tools", "yq", "--no-start"); err != nil {
		t.Fatalf("create: %v", err)
	}
	c := containerRow(t, a, "multi")
	if c.Source != repo1 || len(c.Folders) != 1 || c.Folders[0].HostPath != repo2 {
		t.Errorf("source=%q folders=%v", c.Source, c.Folders)
	}
}

func TestCreateRefusesBadFolderSets(t *testing.T) {
	requireGit(t)
	parent, _ := filepath.EvalSymlinks(t.TempDir())
	mk := func(rel string) string {
		p := filepath.Join(parent, rel)
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
		return p
	}
	repo := filepath.Join(parent, "repo")
	if err := os.Rename(initRepo(t), repo); err != nil {
		t.Fatal(err)
	}
	for label, tc := range map[string]struct {
		primary string
		extras  []string
		names   []string
	}{
		"a folder twice":                      {mk("a"), []string{mk("b"), mk("b")}, []string{"b"}},
		"the primary again":                   {mk("c"), []string{mk("c")}, []string{"c"}},
		"a folder inside the primary":         {mk("d"), []string{mk("d/e")}, []string{"d/e"}},
		"the primary inside a folder":         {mk("f/g"), []string{mk("f")}, []string{"f/g"}},
		"elsewhere in the primary repository": {mk("repo/svc"), []string{mk("repo/lib")}, []string{"repo/lib", "repo"}},
		"two folders with one name":           {mk("h"), []string{mk("x/api"), mk("y/api")}, []string{"x/api", "y/api"}},
		"a folder named like the primary":     {mk("p/same"), []string{mk("q/same")}, []string{"p/same", "q/same"}},
		"a missing folder":                    {mk("i"), []string{filepath.Join(parent, "nope")}, []string{"nope"}},
	} {
		t.Run(label, func(t *testing.T) {
			a, _ := newTestApp(t)
			seedWorkspace(t, a)
			err := runContainerCreate(t.Context(), a, "", "multi", tc.primary,
				createOpts{generate: true, tools: []string{"yq"}, noStart: true, extraFolders: tc.extras})
			if got := exitCodeOf(err); got != exitUsage {
				t.Fatalf("exit code = %d (%v), want %d", got, err, exitUsage)
			}
			for _, n := range tc.names {
				if !strings.Contains(err.Error(), n) {
					t.Errorf("error %q does not name %s", err, n)
				}
			}
			st, _ := a.store()
			if _, err := st.GetContainer("ws", "multi"); err == nil {
				t.Error("a refused create left a row")
			}
		})
	}
}

func TestCreateRefusesFoldersWithNoFolder(t *testing.T) {
	a, _ := newTestApp(t)
	seedWorkspace(t, a)
	err := runContainerCreate(t.Context(), a, "", "x", "",
		createOpts{noFolder: true, noStart: true, extraFolders: []string{t.TempDir()}})
	if got := exitCodeOf(err); got != exitUsage {
		t.Errorf("exit code = %d (%v), want %d", got, err, exitUsage)
	}
}

func TestK8sRefusesASecondFolder(t *testing.T) {
	a, _ := newTestApp(t)
	if err := runProviderConfigure(a, "kp", "k8s", k8s.Config{Context: "c", Registry: "r"}); err != nil {
		t.Fatal(err)
	}
	if err := runWorkspaceInit(a, "ws", "kp", false); err != nil {
		t.Fatal(err)
	}
	err := runContainerCreate(t.Context(), a, "", "api", projectWithConfig(t),
		createOpts{noStart: true, extraFolders: []string{t.TempDir()}})
	if got := exitCodeOf(err); got != exitUsage {
		t.Fatalf("exit code = %d (%v), want %d", got, err, exitUsage)
	}
	if !strings.Contains(err.Error(), "experimental") {
		t.Errorf("error %q does not name the provider as experimental", err)
	}
}

// Each repository's .git is read-only, after the folder's own mount.
func TestGuardedExtraFoldersAreMountedAndGuarded(t *testing.T) {
	a, _ := newTestApp(t)
	seedWorkspace(t, a)
	calls, captured := stubCapturingDevcontainer(t)
	stubEngineWithMounts(t, "")
	repo1, repo2 := twoRepos(t)
	plain, _ := filepath.EvalSymlinks(t.TempDir())
	wtRepo := initRepo(t)
	wt := filepath.Join(filepath.Dir(repo1), "wt")
	gitIn(t, wtRepo, "worktree", "add", "-q", "-b", "feat", wt)

	if err := runContainerCreate(t.Context(), a, "", "multi", repo1, createOpts{generate: true,
		tools: []string{"yq"}, extraFolders: []string{repo2, plain, wt}}); err != nil {
		t.Fatalf("create: %v", err)
	}
	mounts := mountsUsedForUp(t, calls, captured)
	at := func(target string) int {
		return slices.IndexFunc(mounts, func(m string) bool { return strings.Contains(m, ",target="+target+",") })
	}
	for target, readonly := range map[string]bool{
		"/workspaces/repo-1/.git":             true,
		"/workspaces/repo-2":                  false,
		"/workspaces/repo-2/.git":             true,
		"/workspaces/" + filepath.Base(plain): false,
		wt:                                    false,
	} {
		if !hasMount(mounts, target, readonly) {
			t.Errorf("no mount at %s (readonly %v):\n  %s", target, readonly, strings.Join(mounts, "\n  "))
		}
	}
	if at("/workspaces/repo-2/.git") < at("/workspaces/repo-2") {
		t.Errorf("repo-2's .git is mounted before repo-2:\n  %s", strings.Join(mounts, "\n  "))
	}
	c := containerRow(t, a, "multi")
	var wtFolder model.Folder
	for _, f := range c.Folders {
		if f.HostPath == wt {
			wtFolder = f
		}
	}
	if wtFolder.WorktreeRepo == "" || !hasMount(mounts, wtFolder.WorktreeRepo, true) {
		t.Errorf("the worktree's repository %q is not mounted read-only:\n  %s",
			wtFolder.WorktreeRepo, strings.Join(mounts, "\n  "))
	}
	if hasMountAt(mounts, "/workspaces/"+filepath.Base(plain)+"/.git") {
		t.Error("a plain folder got a .git mount")
	}

	log := callsIn(t, calls)
	for _, dir := range []string{"/workspaces/repo-1", "/workspaces/repo-2", wt, wtFolder.WorktreeRepo} {
		if !strings.Contains(log, "safe.directory' 'trust' '"+dir+"'") && !strings.Contains(log, "trust "+dir+"\n") {
			t.Errorf("%s was not marked safe inside the container:\n%s", dir, log)
		}
	}
}

// A project's own config gets every folder's mounts, after the workspace.
func TestGuardedProjectConfigGetsTheFolderMounts(t *testing.T) {
	a, _ := newTestApp(t)
	seedWorkspace(t, a)
	calls, captured := stubCapturingDevcontainer(t)
	stubEngineWithMounts(t, "")
	repo1 := gitRepoWithConfig(t, `{"image":"ubuntu","mounts":["source=cache,target=/cache,type=volume"]}`)
	_, repo2 := twoRepos(t)

	if err := runContainerCreate(t.Context(), a, "", "multi", repo1,
		createOpts{extraFolders: []string{repo2}}); err != nil {
		t.Fatalf("create: %v", err)
	}
	mounts := mountsUsedForUp(t, calls, captured)
	if len(mounts) == 0 || !strings.Contains(mounts[0], "/cache") {
		t.Errorf("the project's own mount is not first:\n  %s", strings.Join(mounts, "\n  "))
	}
	if !hasMount(mounts, "/workspaces/repo-2", false) || !hasMount(mounts, "/workspaces/repo-2/.git", true) {
		t.Errorf("repo-2 is not mounted and guarded:\n  %s", strings.Join(mounts, "\n  "))
	}
}

// repo-1's hooksPath can name a directory in repo-2.
func TestTreeSearchCrossesFolders(t *testing.T) {
	isolateGit(t)
	a, _ := newTestApp(t)
	seedWorkspace(t, a)
	calls, captured := stubCapturingDevcontainer(t)
	stubEngineWithMounts(t, "")
	repo1, repo2 := twoRepos(t)
	writeFile(t, filepath.Join(repo2, "hooks", "pre-commit"), "#!/bin/sh\n")
	gitIn(t, repo1, "config", "core.hooksPath", filepath.Join(repo2, "hooks"))

	if err := runContainerCreate(t.Context(), a, "", "multi", repo1,
		createOpts{generate: true, tools: []string{"yq"}, extraFolders: []string{repo2}}); err != nil {
		t.Fatalf("create: %v", err)
	}
	mounts := mountsUsedForUp(t, calls, captured)
	if !hasMount(mounts, "/workspaces/repo-2/hooks", true) {
		t.Errorf("repo-1's hooks in repo-2 are not held read-only:\n  %s", strings.Join(mounts, "\n  "))
	}
}

// A non-repository primary still guards its repository extras.
func TestGuardedPlainPrimaryStillGuardsItsFolders(t *testing.T) {
	a, _ := newTestApp(t)
	seedWorkspace(t, a)
	calls, captured := stubCapturingDevcontainer(t)
	stubEngineWithMounts(t, "")
	_, repo2 := twoRepos(t)
	primary, _ := filepath.EvalSymlinks(t.TempDir())

	if err := runContainerCreate(t.Context(), a, "", "multi", primary,
		createOpts{generate: true, tools: []string{"yq"}, extraFolders: []string{repo2}}); err != nil {
		t.Fatalf("create: %v", err)
	}
	if !hasMount(mountsUsedForUp(t, calls, captured), "/workspaces/repo-2/.git", true) {
		t.Error("repo-2's .git is not read-only under a plain primary")
	}
}

func TestStartRefusesAGoneFolder(t *testing.T) {
	a, _ := newTestApp(t)
	seedWorkspace(t, a)
	stubCapturingDevcontainer(t)
	stubEngineWithMounts(t, "")
	repo1, repo2 := twoRepos(t)
	if err := runContainerCreate(t.Context(), a, "", "multi", repo1,
		createOpts{generate: true, tools: []string{"yq"}, noStart: true, extraFolders: []string{repo2}}); err != nil {
		t.Fatalf("create: %v", err)
	}
	if err := os.RemoveAll(repo2); err != nil {
		t.Fatal(err)
	}
	err := runIn(t, a, "container", "start", "multi")
	if got := exitCodeOf(err); got != exitError {
		t.Fatalf("exit code = %d (%v), want %d", got, err, exitError)
	}
	if !strings.Contains(err.Error(), "--remove-folder "+repo2) {
		t.Errorf("error %q does not say how to drop the folder", err)
	}
}

func TestListShowsExtraFolders(t *testing.T) {
	a, out := newTestApp(t)
	seedWorkspace(t, a)
	st, _ := a.store()
	if err := st.CreateContainer(model.Container{Name: "m", WorkspaceName: "ws", SourceKind: model.SourceFolder,
		Source: "/src/m", Mode: model.ModeGuarded, Folders: []model.Folder{
			{HostPath: "/src/a", ContainerPath: "/workspaces/a"},
			{HostPath: "/src/b", ContainerPath: "/workspaces/b"},
		}}); err != nil {
		t.Fatal(err)
	}
	if err := runContainerList(t.Context(), a, "", false, time.Second); err != nil {
		t.Fatalf("list: %v", err)
	}
	if !strings.Contains(out.String(), "/src/m +2") {
		t.Errorf("list does not show the primary and +2:\n%s", out)
	}
}

func TestRebuildAddsAndRemovesFolders(t *testing.T) {
	a, _ := newTestApp(t)
	seedWorkspace(t, a)
	calls, captured := stubCapturingDevcontainer(t)
	stubEngineWithMounts(t, "")
	repo1, repo2 := twoRepos(t)
	third := filepath.Join(filepath.Dir(repo1), "repo-3")
	if err := os.Rename(initRepo(t), third); err != nil {
		t.Fatal(err)
	}
	if err := runContainerCreate(t.Context(), a, "", "multi", repo1,
		createOpts{generate: true, tools: []string{"yq"}, extraFolders: []string{repo2}}); err != nil {
		t.Fatalf("create: %v", err)
	}

	if err := runIn(t, a, "container", "rebuild", "multi", "--add-folder", third, "--remove-folder", repo2); err != nil {
		t.Fatalf("rebuild: %v", err)
	}
	mounts := mountsUsedForUp(t, calls, captured)
	if !hasMount(mounts, "/workspaces/repo-3/.git", true) {
		t.Errorf("the added folder's .git is not read-only in the rebuilt container:\n  %s", strings.Join(mounts, "\n  "))
	}
	if hasMountAt(mounts, "/workspaces/repo-2") {
		t.Errorf("the removed folder is still mounted:\n  %s", strings.Join(mounts, "\n  "))
	}
	c := containerRow(t, a, "multi")
	if len(c.Folders) != 1 || c.Folders[0].HostPath != third {
		t.Errorf("folders = %v, want only %s", c.Folders, third)
	}
}

// A folder gone from the host can still be removed by its stored path.
func TestRebuildRemovesAGoneFolder(t *testing.T) {
	a, _ := newTestApp(t)
	seedWorkspace(t, a)
	stubCapturingDevcontainer(t)
	stubEngineWithMounts(t, "")
	repo1, repo2 := twoRepos(t)
	if err := runContainerCreate(t.Context(), a, "", "multi", repo1,
		createOpts{generate: true, tools: []string{"yq"}, noStart: true, extraFolders: []string{repo2}}); err != nil {
		t.Fatalf("create: %v", err)
	}
	if err := os.RemoveAll(repo2); err != nil {
		t.Fatal(err)
	}
	if err := runIn(t, a, "container", "rebuild", "multi", "--remove-folder", repo2); err != nil {
		t.Fatalf("rebuild: %v", err)
	}
	if c := containerRow(t, a, "multi"); len(c.Folders) != 0 {
		t.Errorf("folders = %v, want none", c.Folders)
	}
}

func TestRebuildRefusesBadFolderChanges(t *testing.T) {
	a, _ := newTestApp(t)
	seedWorkspace(t, a)
	stubCapturingDevcontainer(t)
	stubEngineWithMounts(t, "")
	repo1, repo2 := twoRepos(t)
	if err := runContainerCreate(t.Context(), a, "", "g", repo1,
		createOpts{generate: true, tools: []string{"yq"}, noStart: true, extraFolders: []string{repo2}}); err != nil {
		t.Fatal(err)
	}
	isolatedOn(t, a, "iso", t.TempDir())
	if err := runContainerCreate(t.Context(), a, "", "old", t.TempDir(),
		createOpts{generate: true, tools: []string{"yq"}, noStart: true, legacy: true}); err != nil {
		t.Fatal(err)
	}
	other := t.TempDir()

	for label, tc := range map[string]struct {
		argv []string
		want string
	}{
		"remove the primary":     {[]string{"g", "--remove-folder", repo1}, "primary"},
		"add one already there":  {[]string{"g", "--add-folder", repo2}, "already"},
		"remove one not there":   {[]string{"g", "--remove-folder", other}, "not one of"},
		"add to isolated":        {[]string{"iso", "--add-folder", other}, "isolated; its folders are fixed"},
		"remove from isolated":   {[]string{"iso", "--remove-folder", other}, "isolated; its folders are fixed"},
		"add to legacy":          {[]string{"old", "--add-folder", other}, "legacy"},
		"add inside the primary": {[]string{"g", "--add-folder", filepath.Join(repo1, ".git")}, "inside"},
	} {
		t.Run(label, func(t *testing.T) {
			err := runIn(t, a, append([]string{"container", "rebuild"}, tc.argv...)...)
			if got := exitCodeOf(err); got != exitUsage {
				t.Fatalf("exit code = %d (%v), want %d", got, err, exitUsage)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error %q does not say %q", err, tc.want)
			}
		})
	}
	if c := containerRow(t, a, "g"); len(c.Folders) != 1 || c.Folders[0].HostPath != repo2 {
		t.Errorf("a refused rebuild changed the folders: %v", c.Folders)
	}
}

func TestIsolatedExtraFoldersGetVolumes(t *testing.T) {
	a, _ := newTestApp(t)
	seedWorkspace(t, a)
	calls, captured := stubCapturingDevcontainer(t)
	stubEngineWithMounts(t, "")
	repo1, repo2 := twoRepos(t)

	if err := runContainerCreate(t.Context(), a, "", "iso", repo1, createOpts{generate: true,
		tools: []string{"yq"}, mode: model.ModeIsolated, extraFolders: []string{repo2}}); err != nil {
		t.Fatalf("create: %v", err)
	}
	c := containerRow(t, a, "iso")
	if c.WorkspacePath != "/workspaces/repo-1" {
		t.Errorf("workspace_path = %q, want /workspaces/repo-1", c.WorkspacePath)
	}
	if !strings.Contains(c.GeneratedConfig, "source=dev-ws-iso,target=/workspaces/repo-1,type=volume") {
		t.Errorf("the primary's volume is not at /workspaces/repo-1:\n%s", c.GeneratedConfig)
	}
	vol := local.FolderVolumeName("ws", "iso", repo2)
	mounts := mountsUsedForUp(t, calls, captured)
	want := "source=" + vol + ",target=/workspaces/repo-2,type=volume"
	if !slices.Contains(mounts, want) {
		t.Errorf("no %s:\n  %s", want, strings.Join(mounts, "\n  "))
	}
	for _, m := range mounts {
		if strings.Contains(m, repo1) || strings.Contains(m, repo2) {
			t.Errorf("an isolated container mounts a host folder: %s", m)
		}
	}
}

// stubContainerFolders runs the container's commands on the host, with each
// container path mapped to a host directory.
func stubContainerFolders(t *testing.T, dirs map[string]string) {
	t.Helper()
	stubContainerRepo(t, "")
	inContainer = func(_ model.Container, dir string) string { return dirs[dir] }
}

func TestFetchAndRemoveLoopOverFolders(t *testing.T) {
	a, out := newTestApp(t)
	seedWorkspace(t, a)
	repo1, repo2 := twoRepos(t)
	if err := runContainerCreate(t.Context(), a, "", "iso", repo1, createOpts{generate: true,
		tools: []string{"yq"}, noStart: true, mode: model.ModeIsolated, extraFolders: []string{repo2}}); err != nil {
		t.Fatalf("create: %v", err)
	}
	inside := map[string]string{}
	for path, host := range map[string]string{"/workspaces/repo-1": repo1, "/workspaces/repo-2": repo2} {
		dir := t.TempDir()
		gitIn(t, dir, "clone", "-q", host, ".")
		gitIn(t, dir, "switch", "-q", "-c", "work-"+filepath.Base(host))
		gitIn(t, dir, "-c", "user.email=a@b", "-c", "user.name=a", "commit", "-q", "--allow-empty", "-m", "in "+filepath.Base(host))
		inside[path] = dir
	}
	stubContainerFolders(t, inside)

	err := runContainerRemove(t.Context(), a, "", "iso", false, false)
	if got := exitCodeOf(err); got != exitUsage {
		t.Fatalf("remove before fetch: exit code = %d (%v), want %d", got, err, exitUsage)
	}
	for _, r := range []string{"repo-1: branch work-repo-1", "repo-2: branch work-repo-2"} {
		if !strings.Contains(err.Error(), r) {
			t.Errorf("remove's refusal does not group %q by folder:\n%v", r, err)
		}
	}

	if err := runContainerFetch(t.Context(), a, "", "iso"); err != nil {
		t.Fatalf("fetch: %v", err)
	}
	for _, host := range []string{repo1, repo2} {
		ref := "refs/remotes/iso/work-" + filepath.Base(host)
		if got := gitOutput(t, host, "log", "--format=%s", "-1", ref); got != "in "+filepath.Base(host) {
			t.Errorf("%s in %s = %q", ref, host, got)
		}
		if !strings.Contains(out.String(), "iso/work-"+filepath.Base(host)) {
			t.Errorf("fetch output does not name %s's refs:\n%s", host, out)
		}
	}
	if n := strings.Count(out.String(), "fetched into"); n != 2 {
		t.Errorf("fetch printed %d lines, want one per folder:\n%s", n, out)
	}

	// Fetched but not merged: still refused, naming the folder.
	err = runContainerRemove(t.Context(), a, "", "iso", false, false)
	if exitCodeOf(err) != exitUsage || !strings.Contains(err.Error(), "repo-2: branch work-repo-2 is fetched") {
		t.Fatalf("remove after fetch = %v, want a refusal naming repo-2", err)
	}
	for _, host := range []string{repo1, repo2} {
		gitIn(t, host, "branch", "kept", "refs/remotes/iso/work-"+filepath.Base(host))
	}
	if err := runContainerRemove(t.Context(), a, "", "iso", false, false); err != nil {
		t.Fatalf("remove after merge: %v", err)
	}
	for _, host := range []string{repo1, repo2} {
		if refs := gitOutput(t, host, "for-each-ref", "refs/remotes/iso/"); refs != "" {
			t.Errorf("remove left the fetched refs in %s:\n%s", host, refs)
		}
	}
}

func TestFetchSkipsAFolderThatIsNotARepository(t *testing.T) {
	a, out := newTestApp(t)
	seedWorkspace(t, a)
	requireGit(t)
	repo := initRepo(t)
	plain, _ := filepath.EvalSymlinks(t.TempDir())
	if err := runContainerCreate(t.Context(), a, "", "iso", repo, createOpts{generate: true,
		tools: []string{"yq"}, noStart: true, mode: model.ModeIsolated, extraFolders: []string{plain}}); err != nil {
		t.Fatalf("create: %v", err)
	}
	inside := t.TempDir()
	gitIn(t, inside, "clone", "-q", repo, ".")
	resolved, _ := filepath.EvalSymlinks(repo)
	stubContainerFolders(t, map[string]string{"/workspaces/" + filepath.Base(resolved): inside})

	if err := runContainerFetch(t.Context(), a, "", "iso"); err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if !strings.Contains(out.String(), "skipping "+filepath.Base(plain)) && !strings.Contains(out.String(), "skipping") {
		t.Errorf("no line for the skipped folder:\n%s", out)
	}
}

// A failed rebuild leaves the record matching the container still running.
func TestFailedRebuildKeepsTheFolders(t *testing.T) {
	a, _ := newTestApp(t)
	seedWorkspace(t, a)
	stubEngineWithMounts(t, "")
	repo1, repo2 := twoRepos(t)
	stubCapturingDevcontainer(t)
	if err := runContainerCreate(t.Context(), a, "", "multi", repo1,
		createOpts{generate: true, tools: []string{"yq"}, noStart: true, extraFolders: []string{repo2}}); err != nil {
		t.Fatal(err)
	}
	stubDevcontainer(t, "--remove-existing-container")
	if err := runIn(t, a, "container", "rebuild", "multi", "--remove-folder", repo2); err == nil {
		t.Fatal("rebuild succeeded against a failing engine")
	}
	if c := containerRow(t, a, "multi"); len(c.Folders) != 1 {
		t.Errorf("folders = %v after a failed rebuild, want repo-2 kept", c.Folders)
	}
}

// stubDockerLog installs a docker that logs its argv, one call per line, and
// finds no container.
func stubDockerLog(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	log := filepath.Join(dir, "calls")
	stubBin(t, dir, "docker", `echo "$*" >> '`+log+`'`)
	return log
}

func createStateContainer(t *testing.T, a *app, persist bool) {
	t.Helper()
	opts := createOpts{noFolder: true, noStart: true, noPersistState: !persist}
	if err := runContainerCreate(t.Context(), a, "", "scratch", "", opts); err != nil {
		t.Fatalf("create: %v", err)
	}
}

func TestRemoveKeepStateLeavesTheStateVolume(t *testing.T) {
	a, out := newTestApp(t)
	seedWorkspace(t, a)
	createStateContainer(t, a, true)
	log := stubDockerLog(t)
	out.Reset()

	if err := runContainerRemove(t.Context(), a, "", "scratch", false, true); err != nil {
		t.Fatalf("remove: %v", err)
	}
	calls, _ := os.ReadFile(log)
	if !strings.Contains(string(calls), "volume rm --force dev-ws-scratch\n") {
		t.Errorf("the workspace volume was not removed:\n%s", calls)
	}
	if strings.Contains(string(calls), "-state") {
		t.Errorf("the state volume was touched:\n%s", calls)
	}
	if !strings.Contains(out.String(), "kept volume dev-ws-scratch-state") {
		t.Errorf("output %q does not name the kept volume", out)
	}
}

func TestRemoveWithoutKeepStateDeletesTheStateVolume(t *testing.T) {
	a, out := newTestApp(t)
	seedWorkspace(t, a)
	createStateContainer(t, a, true)
	log := stubDockerLog(t)
	out.Reset()

	if err := runContainerRemove(t.Context(), a, "", "scratch", false, false); err != nil {
		t.Fatalf("remove: %v", err)
	}
	calls, _ := os.ReadFile(log)
	if !strings.Contains(string(calls), "volume rm --force dev-ws-scratch-state\n") {
		t.Errorf("the state volume was not removed:\n%s", calls)
	}
	if strings.Contains(out.String(), "kept volume") {
		t.Errorf("output %q claims a kept volume", out)
	}
}

func TestRemoveKeepStateNotesAContainerWithoutState(t *testing.T) {
	a, out := newTestApp(t)
	seedWorkspace(t, a)
	createStateContainer(t, a, false)
	stubDockerLog(t)
	out.Reset()

	if err := runContainerRemove(t.Context(), a, "", "scratch", false, true); err != nil {
		t.Fatalf("remove: %v", err)
	}
	if strings.Contains(out.String(), "kept volume") {
		t.Errorf("output %q claims a kept volume", out)
	}
	if !strings.Contains(out.String(), "no state volume") {
		t.Errorf("output %q does not say there was nothing to keep", out)
	}
	if !strings.Contains(out.String(), "container scratch removed") {
		t.Errorf("the container was not removed: %q", out)
	}
}

func TestRemoveKeepStateRefusedOnK8sBeforeRemoving(t *testing.T) {
	a, _ := newTestApp(t)
	if err := runProviderConfigure(a, "kp", "k8s", k8s.Config{Context: "c", Registry: "r"}); err != nil {
		t.Fatal(err)
	}
	if err := runWorkspaceInit(a, "ws", "kp", false); err != nil {
		t.Fatal(err)
	}
	st, err := a.store()
	if err != nil {
		t.Fatal(err)
	}
	if err := st.CreateContainer(model.Container{
		Name: "web", WorkspaceName: "ws", SourceKind: model.SourceNone, PersistState: true,
	}); err != nil {
		t.Fatal(err)
	}
	log := stubDockerLog(t)

	err = runContainerRemove(t.Context(), a, "", "web", false, true)
	if got := exitCodeOf(err); got != exitUsage {
		t.Fatalf("exit code = %d (%v), want %d", got, err, exitUsage)
	}
	if !strings.Contains(err.Error(), "k8s") {
		t.Errorf("error %q does not name the provider", err)
	}
	if _, err := st.GetContainer("ws", "web"); err != nil {
		t.Errorf("the record was removed: %v", err)
	}
	if _, err := os.Stat(log); err == nil {
		t.Error("an engine call was made before the refusal")
	}
}

func TestDedupeMountsKeepsFirstOfIdentical(t *testing.T) {
	a := "source=/a,target=/x,type=bind"
	b := "source=/b,target=/y,type=bind"
	got, err := dedupeMounts([]string{a, b, a})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{a, b}; !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestDedupeMountsRefusesConflict(t *testing.T) {
	_, err := dedupeMounts([]string{
		"source=/c,target=/c,type=bind",
		"source=/c,target=/c,type=bind,readonly",
	})
	if err == nil || !strings.Contains(err.Error(), "/c") {
		t.Fatalf("err = %v, want one naming /c", err)
	}
	if got := exitCodeOf(err); got != 1 {
		t.Errorf("exit code = %d, want 1", got)
	}
}

func TestTwoWorktreeFoldersOfOneRepoMountItsCommonDirOnce(t *testing.T) {
	requireGit(t)
	count := func(t *testing.T, mounts []string, target string) int {
		t.Helper()
		n := 0
		for _, m := range mounts {
			if mountTarget(m) == target {
				n++
			}
		}
		return n
	}
	setup := func(t *testing.T, mode model.Mode, primaryWorktree bool) (model.Container, string) {
		t.Helper()
		repo, _ := filepath.EvalSymlinks(initRepo(t))
		parent, _ := filepath.EvalSymlinks(t.TempDir())
		wt1 := filepath.Join(parent, "wt1")
		wt2 := filepath.Join(parent, "wt2")
		gitIn(t, repo, "worktree", "add", "-q", "-b", "b1", wt1)
		gitIn(t, repo, "worktree", "add", "-q", "-b", "b2", wt2)
		common := filepath.Join(repo, ".git")
		c := model.Container{
			WorkspaceName: "ws", Name: "demo", Mode: mode,
			SourceKind: model.SourceFolder, Source: repo, GitGuard: true,
		}
		if primaryWorktree {
			c.Source = wt1
			c.WorktreeRepo = common
			c.Folders = []model.Folder{placeFolder(t.Context(), wt2, mode)}
		} else {
			c.Folders = []model.Folder{
				placeFolder(t.Context(), wt1, mode),
				placeFolder(t.Context(), wt2, mode),
			}
		}
		return c, common
	}
	for _, mode := range []model.Mode{model.ModeGuarded, model.ModeUnprotected} {
		for _, primaryWorktree := range []bool{false, true} {
			name := string(mode) + "/folders"
			if primaryWorktree {
				name = string(mode) + "/worktree primary"
			}
			t.Run(name, func(t *testing.T) {
				a, _ := newTestApp(t)
				c, common := setup(t, mode, primaryWorktree)
				plan, err := a.planGitGuard(t.Context(), c, c.WorktreeRepo, false, true)
				if err != nil {
					t.Fatal(err)
				}
				if n := count(t, plan.mounts, common); n != 1 {
					t.Errorf("%d mounts at %s, want 1: %v", n, common, plan.mounts)
				}
			})
		}
	}
}

// worktreeFolderSetup is a repository primary and a plain folder holding one
// worktree of it, both resolved.
func worktreeFolderSetup(t *testing.T, mode model.Mode) (c model.Container, common, folder string) {
	t.Helper()
	requireGit(t)
	repo, _ := filepath.EvalSymlinks(initRepo(t))
	folder, _ = filepath.EvalSymlinks(t.TempDir())
	gitIn(t, repo, "worktree", "add", "-q", "-b", "b1", filepath.Join(folder, "wt"))
	c = model.Container{
		WorkspaceName: "ws", Name: "demo", Mode: mode,
		SourceKind: model.SourceFolder, Source: repo, GitGuard: true,
		Folders: []model.Folder{placeFolder(t.Context(), folder, mode)},
	}
	return c, filepath.Join(repo, ".git"), folder
}

func targetsOf(mounts []string) []string {
	var out []string
	for _, m := range mounts {
		out = append(out, mountTarget(m))
	}
	return out
}

func TestWorktreeFolderGuarded(t *testing.T) {
	c, common, folder := worktreeFolderSetup(t, model.ModeGuarded)
	a, _ := newTestApp(t)
	plan, err := a.planGitGuard(t.Context(), c, "", false, true)
	if err != nil {
		t.Fatal(err)
	}
	want := "source=" + common + ",target=" + common + ",type=bind,readonly"
	if !slices.Contains(plan.mounts, want) {
		t.Errorf("mounts lack %q: %v", want, plan.mounts)
	}
	if slices.Contains(targetsOf(plan.mounts), folder) {
		t.Errorf("an entry targets the folder's host path %s: %v", folder, plan.mounts)
	}
}

func TestWorktreeFolderUnprotected(t *testing.T) {
	c, common, folder := worktreeFolderSetup(t, model.ModeUnprotected)
	a, _ := newTestApp(t)
	plan, err := a.planGitGuard(t.Context(), c, "", false, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{common, folder} {
		want := "source=" + p + ",target=" + p + ",type=bind"
		if !slices.Contains(plan.mounts, want) {
			t.Errorf("mounts lack %q: %v", want, plan.mounts)
		}
		if !slices.Contains(plan.ownTargets(), p) {
			t.Errorf("ownTargets lack %s: %v", p, plan.ownTargets())
		}
	}
}

func TestWorktreeFolderBareRepo(t *testing.T) {
	requireGit(t)
	bare, _ := filepath.EvalSymlinks(t.TempDir())
	gitIn(t, bare, "init", "-q", "--bare", ".")
	seed, _ := filepath.EvalSymlinks(initRepo(t))
	gitIn(t, seed, "commit", "-q", "--allow-empty", "-m", "x")
	gitIn(t, seed, "push", "-q", bare, "HEAD:refs/heads/main")
	parent, _ := filepath.EvalSymlinks(t.TempDir())
	wt := filepath.Join(parent, "wt")
	gitIn(t, bare, "worktree", "add", "-q", wt, "main")
	plain, _ := filepath.EvalSymlinks(t.TempDir())
	c := model.Container{
		WorkspaceName: "ws", Name: "demo", Mode: model.ModeGuarded,
		SourceKind: model.SourceFolder, Source: wt, WorktreeRepo: bare,
		Folders: []model.Folder{placeFolder(t.Context(), plain, model.ModeGuarded)},
	}
	mounts, _, err := worktreeFolderMounts(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	want := "source=" + bare + ",target=" + bare + ",type=bind,readonly"
	if !slices.Equal(mounts, []string{want}) {
		t.Errorf("mounts = %v, want [%s]", mounts, want)
	}
}

func TestWorktreeFolderEmptyFolderStillInScope(t *testing.T) {
	requireGit(t)
	repo, _ := filepath.EvalSymlinks(initRepo(t))
	empty, _ := filepath.EvalSymlinks(t.TempDir())
	c := model.Container{
		WorkspaceName: "ws", Name: "demo", Mode: model.ModeGuarded,
		SourceKind: model.SourceFolder, Source: repo, GitGuard: true,
		Folders: []model.Folder{placeFolder(t.Context(), empty, model.ModeGuarded)},
	}
	mounts, _, err := worktreeFolderMounts(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	common := filepath.Join(repo, ".git")
	if want := "source=" + common + ",target=" + common + ",type=bind,readonly"; !slices.Contains(mounts, want) {
		t.Errorf("mounts lack %q: %v", want, mounts)
	}
}

func TestNoNonRepoFolderPlanUnchanged(t *testing.T) {
	requireGit(t)
	repo, _ := filepath.EvalSymlinks(initRepo(t))
	other, _ := filepath.EvalSymlinks(initRepo(t))
	c := model.Container{
		WorkspaceName: "ws", Name: "demo", Mode: model.ModeGuarded,
		SourceKind: model.SourceFolder, Source: repo, GitGuard: true,
		Folders: []model.Folder{placeFolder(t.Context(), other, model.ModeGuarded)},
	}
	a, _ := newTestApp(t)
	plan, err := a.planGitGuard(t.Context(), c, "", false, true)
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(targetsOf(plan.mounts), filepath.Join(repo, ".git")) {
		t.Errorf("the primary's .git is mounted at its host path: %v", plan.mounts)
	}
}

func TestWorktreeFolderIsolatedUnchanged(t *testing.T) {
	c, _, _ := worktreeFolderSetup(t, model.ModeIsolated)
	mounts, targets, err := worktreeFolderMounts(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	if len(mounts) != 0 || len(targets) != 0 {
		t.Errorf("got %v, %v, want nothing", mounts, targets)
	}
}

func TestTrustCoversWorktreeFolders(t *testing.T) {
	for _, mode := range []model.Mode{model.ModeGuarded, model.ModeUnprotected} {
		t.Run(string(mode), func(t *testing.T) {
			c, common, folder := worktreeFolderSetup(t, mode)
			fake = &fakeProvider{status: model.StatusRunning}

			if err := trustMountedRepository(t.Context(), fake, c); err != nil {
				t.Fatal(err)
			}
			got := trustExecs()
			for _, want := range []string{common, c.Folders[0].ContainerPath + "/wt", filepath.Join(folder, "wt"),
				c.Folders[0].ContainerPath + "/*", folder + "/*"} {
				if !slices.Contains(got, want) {
					t.Errorf("trusted %v, lacks %s", got, want)
				}
			}
		})
	}
}

func TestWarnWorktreeFolders(t *testing.T) {
	requireGit(t)
	repo, _ := filepath.EvalSymlinks(initRepo(t))
	holder, _ := filepath.EvalSymlinks(t.TempDir())
	gitIn(t, repo, "worktree", "add", "-q", "-b", "b1", filepath.Join(holder, "wt"))
	empty, _ := filepath.EvalSymlinks(t.TempDir())
	repoFolder, _ := filepath.EvalSymlinks(initRepo(t))
	place := func(p string) model.Folder { return placeFolder(t.Context(), p, model.ModeGuarded) }
	warn := func(fs ...model.Folder) string {
		a, _ := newTestApp(t)
		return captureStderr(t, func() { warnWorktreeFolders(a, fs) })
	}

	if got := warn(place(holder)); !strings.Contains(got, "holds git worktrees") || !strings.Contains(got, "core.hooksPath") || !strings.Contains(got, xpath.Shorten(holder)) {
		t.Errorf("no warning naming %s:\n%s", holder, got)
	}
	if got := warn(place(empty)); got != "" {
		t.Errorf("warned about an empty folder:\n%s", got)
	}
	if got := warn(place(repoFolder)); got != "" {
		t.Errorf("warned about a repository folder:\n%s", got)
	}
}

func TestPlainGuardedRebuildWarnsOnceAboutWorktreeFolders(t *testing.T) {
	a, _ := newTestApp(t)
	seedWorkspace(t, a)
	stubCapturingDevcontainer(t)
	stubEngineWithMounts(t, "")
	repo := gitRepoWithConfig(t, `{"image":"ubuntu"}`)
	holder, _ := filepath.EvalSymlinks(t.TempDir())
	gitIn(t, repo, "worktree", "add", "-q", "-b", "b1", filepath.Join(holder, "wt"))
	if err := runContainerCreate(t.Context(), a, "", "api", repo,
		createOpts{extraFolders: []string{holder}}); err != nil {
		t.Fatalf("create: %v", err)
	}

	stderr := captureStderr(t, func() {
		if err := runIn(t, a, "container", "rebuild", "api"); err != nil {
			t.Fatalf("rebuild: %v", err)
		}
	})
	if n := strings.Count(stderr, "holds git worktrees"); n != 1 {
		t.Errorf("warned %d times, want once:\n%s", n, stderr)
	}
}

func TestTrustWithoutPlainFoldersAsksNothingOfGit(t *testing.T) {
	c, _, _ := worktreeFolderSetup(t, model.ModeGuarded)
	c.Folders = nil
	fake = &fakeProvider{status: model.StatusRunning}

	if err := trustMountedRepository(t.Context(), fake, c); err != nil {
		t.Fatal(err)
	}
	if got := trustExecs(); len(got) != 1 {
		t.Errorf("trusted %v, want only the primary's mount", got)
	}
}
