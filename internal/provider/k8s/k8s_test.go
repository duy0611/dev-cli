package k8s

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/duy0611/dev-cli/internal/model"
	"github.com/duy0611/dev-cli/internal/provider"
)

// clusterStubs installs stand-ins for every binary the provider drives. The CLI
// stub's output shape is pinned against the real CLI in build_test.go.
//
// deployExists decides what `get deployment` reports.
func clusterStubs(t *testing.T, deployExists bool) *stubs {
	t.Helper()
	s := newStubs(t)

	exists := "false"
	if deployExists {
		exists = "true"
	}
	s.installKubectl(t, `case "$*" in
  *"get deployment"*"-o name"*)
    [ `+exists+` = true ] && echo deployment.apps/dev-x
    ;;
  *"get deployment"*"-o json"*)
    [ `+exists+` = true ] && echo '{"status":{"readyReplicas":1}}'
    ;;
esac`)

	s.installScript(t, devcontainerBin, `case "$1" in
  read-configuration)
    echo '{"mergedConfiguration":{"workspaceFolder":"/workspaces/api","remoteUser":"node","containerEnv":{},"remoteEnv":{},"onCreateCommands":[],"updateContentCommands":[],"postCreateCommands":[],"postStartCommands":[],"postAttachCommands":[]}}'
    ;;
esac`)
	withBuildx(t, s)
	return s
}

// kubectlCalls returns each kubectl invocation as one joined string.
func kubectlCalls(t *testing.T, s *stubs) []string {
	t.Helper()
	return s.calls(t, kubectlBin)
}

func devcontainerCalls(t *testing.T, s *stubs) []string {
	t.Helper()
	return s.calls(t, devcontainerBin)
}

// anyCallOf matches the subcommand only, so a temp path containing "build" is
// not a build.
func anyCallOf(calls []string, subcommand string) bool {
	for _, c := range calls {
		if c == subcommand || strings.HasPrefix(c, subcommand+" ") {
			return true
		}
	}
	return false
}

func anyCall(calls []string, substr string) bool {
	for _, c := range calls {
		if strings.Contains(c, substr) {
			return true
		}
	}
	return false
}

func testProvider() *Provider {
	cfg := Config{
		Context: "prod", Namespace: "sandboxes",
		Registry: "reg.example/dev", Platform: "linux/amd64", StorageSize: "20Gi",
	}
	return &Provider{cfg: cfg, kube: newKubectl(cfg)}
}

func k8sContainer(t *testing.T) model.Container {
	t.Helper()
	return model.Container{
		Name: "api", WorkspaceName: "ws",
		SourceKind: model.SourceFolder, Source: t.TempDir(),
	}
}

func TestUpBuildsOnlyWhenTheDeploymentIsAbsent(t *testing.T) {
	t.Run("create builds", func(t *testing.T) {
		s := clusterStubs(t, false)
		c := k8sContainer(t)

		if err := testProvider().Up(context.Background(), c, nil); err != nil {
			t.Fatalf("Up: %v", err)
		}
		calls := devcontainerCalls(t, s)
		if !anyCallOf(calls, "build") {
			t.Fatalf("no build among %v", calls)
		}
		if !anyCall(calls, "--platform linux/amd64") || !anyCall(calls, "--push") {
			t.Errorf("build is missing --platform or --push: %v", calls)
		}
	})

	t.Run("start does not build", func(t *testing.T) {
		s := clusterStubs(t, true)
		c := k8sContainer(t)

		if err := testProvider().Up(context.Background(), c, nil); err != nil {
			t.Fatalf("Up: %v", err)
		}
		if calls := devcontainerCalls(t, s); anyCallOf(calls, "build") {
			t.Fatalf("start rebuilt the image: %v", calls)
		}
	})
}

func TestUpAppliesAndWaits(t *testing.T) {
	s := clusterStubs(t, false)
	if err := testProvider().Up(context.Background(), k8sContainer(t), nil); err != nil {
		t.Fatalf("Up: %v", err)
	}

	calls := kubectlCalls(t, s)
	if !anyCall(calls, "apply --server-side") {
		t.Errorf("no apply in %v", calls)
	}
	// Without the wait, exec lands in a pod still pulling its image.
	if !anyCall(calls, "rollout status") {
		t.Errorf("Up did not wait for readiness: %v", calls)
	}
}

func TestRebuildAlwaysBuilds(t *testing.T) {
	s := clusterStubs(t, true) // already exists, so Up would not build
	if err := testProvider().Rebuild(context.Background(), k8sContainer(t), nil, provider.RebuildOpts{NoCache: true}); err != nil {
		t.Fatalf("Rebuild: %v", err)
	}

	calls := devcontainerCalls(t, s)
	if !anyCallOf(calls, "build") {
		t.Fatalf("Rebuild did not build: %v", calls)
	}
	if !anyCall(calls, "--no-cache") {
		t.Errorf("--no-cache was requested but not passed: %v", calls)
	}
}

func TestStopScalesToZero(t *testing.T) {
	s := clusterStubs(t, true)
	c := model.Container{Name: "api", WorkspaceName: "ws"}

	if err := testProvider().Stop(context.Background(), c); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	calls := kubectlCalls(t, s)
	if !anyCall(calls, "scale deployment/"+objectName(c)+" --replicas=0") {
		t.Errorf("Stop did not scale to zero: %v", calls)
	}
	// Deleting would take the PVC's data with it.
	if anyCall(calls, "delete") {
		t.Errorf("Stop deleted something: %v", calls)
	}
}

// kubectl scale returns before the pod is gone, so Stop must poll for it.
func TestStopWaitsForThePodToGo(t *testing.T) {
	s := newStubs(t)
	// Terminating on the first poll, gone on the second.
	counter := filepath.Join(t.TempDir(), "n")
	s.installKubectl(t, `case "$*" in
  *"get deployment"*"-o name"*) echo deployment.apps/dev-x ;;
  *"get pods"*)
    if [ -f '`+counter+`' ]; then exit 0; fi
    : > '`+counter+`'
    echo pod/dev-x-123
    ;;
esac`)

	c := model.Container{Name: "api", WorkspaceName: "ws"}
	if err := testProvider().Stop(context.Background(), c); err != nil {
		t.Fatalf("Stop: %v", err)
	}

	calls := kubectlCalls(t, s)
	var pollsAfterScale int
	scaled := false
	for _, call := range calls {
		if strings.Contains(call, "scale") {
			scaled = true
			continue
		}
		if scaled && strings.Contains(call, "get pods") {
			pollsAfterScale++
		}
	}
	if !scaled {
		t.Fatalf("Stop did not scale: %v", calls)
	}
	if pollsAfterScale < 2 {
		t.Errorf("Stop polled %d times after scaling; it returned before the pod was gone: %v",
			pollsAfterScale, calls)
	}
}

func TestStopOnAnAbsentDeploymentIsANoOp(t *testing.T) {
	s := clusterStubs(t, false)
	c := model.Container{Name: "api", WorkspaceName: "ws"}

	if err := testProvider().Stop(context.Background(), c); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	if anyCall(kubectlCalls(t, s), "scale") {
		t.Error("Stop scaled a deployment that does not exist")
	}
}

func TestRemoveRefusesKeepState(t *testing.T) {
	clusterStubs(t, true)
	c := model.Container{Name: "api", WorkspaceName: "ws"}

	if err := testProvider().Remove(context.Background(), c, provider.RemoveOpts{KeepState: true}); err == nil {
		t.Fatal("Remove accepted KeepState")
	}
}

func TestRemoveDeletesAllThreeObjects(t *testing.T) {
	s := clusterStubs(t, true)
	c := model.Container{Name: "api", WorkspaceName: "ws"}

	if err := testProvider().Remove(context.Background(), c, provider.RemoveOpts{}); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	calls := kubectlCalls(t, s)
	for _, want := range []string{
		"delete deployment " + objectName(c),
		"delete secret " + secretName(c),
		// An orphaned claim keeps billing for storage.
		"delete persistentvolumeclaim " + objectName(c),
	} {
		if !anyCall(calls, want) {
			t.Errorf("Remove did not run %q: %v", want, calls)
		}
	}
}

func TestStatus(t *testing.T) {
	c := model.Container{Name: "api", WorkspaceName: "ws"}

	t.Run("absent", func(t *testing.T) {
		clusterStubs(t, false)
		got, err := testProvider().Status(context.Background(), c)
		if err != nil {
			t.Fatalf("Status: %v", err)
		}
		if got != model.StatusAbsent {
			t.Errorf("Status = %q, want %q", got, model.StatusAbsent)
		}
	})

	t.Run("running", func(t *testing.T) {
		clusterStubs(t, true)
		got, err := testProvider().Status(context.Background(), c)
		if err != nil {
			t.Fatalf("Status: %v", err)
		}
		if got != model.StatusRunning {
			t.Errorf("Status = %q, want %q", got, model.StatusRunning)
		}
	})

	// Scaled to zero: the object exists but nothing can exec into it.
	t.Run("scaled to zero", func(t *testing.T) {
		s := newStubs(t)
		s.install(t, kubectlBin, `{"status":{}}`, 0)

		got, err := testProvider().Status(context.Background(), c)
		if err != nil {
			t.Fatalf("Status: %v", err)
		}
		if got != model.StatusStopped {
			t.Errorf("Status = %q, want %q", got, model.StatusStopped)
		}
	})
}

func TestExecTargetsTheDeploymentAndCarriesEnv(t *testing.T) {
	s := clusterStubs(t, true)
	c := k8sContainer(t)

	err := testProvider().Exec(context.Background(), c, []string{"printenv", "GREETING"},
		provider.ExecOpts{
			Env:    []provider.EnvVar{{Key: "GREETING", Value: "hello"}},
			Stdout: io.Discard,
		})
	if err != nil {
		t.Fatalf("Exec: %v", err)
	}

	var call string
	for _, c := range kubectlCalls(t, s) {
		if strings.Contains(c, "exec") {
			call = c
		}
	}
	if call == "" {
		t.Fatalf("no exec call: %v", kubectlCalls(t, s))
	}
	// Pod names change on restart, so target the deployment.
	if !strings.Contains(call, "deployment/"+objectName(c)) {
		t.Errorf("exec does not target the deployment: %q", call)
	}
	for _, c := range kubectlCalls(t, s) {
		// The exec's argv is on the host's process list and in the API server's
		// audit log.
		if strings.Contains(c, "hello") {
			t.Errorf("kubectl argv carries a setting's value: %q", c)
		}
	}
	// kubectl exec runs as the image's USER; su -p switches to remoteUser.
	if !strings.Contains(call, "su -p") {
		t.Errorf("exec does not honour remoteUser: %q", call)
	}
}

func TestExecDirJoinsTheWorkspaceFolder(t *testing.T) {
	// The command is quoted twice (su -c, then sh -c), so the directory's
	// quotes appear escaped.
	for _, tc := range []struct{ dir, want string }{
		{"wt/a", `cd '\''/workspaces/api/wt/a'\''`},
		{"/abs/d", `cd '\''/abs/d'\''`},
		{"", `cd '\''/workspaces/api'\''`},
	} {
		s := clusterStubs(t, true)
		err := testProvider().Exec(context.Background(), k8sContainer(t), []string{"true"},
			provider.ExecOpts{Dir: tc.dir, Stdout: io.Discard})
		if err != nil {
			t.Fatalf("Exec(Dir=%q): %v", tc.dir, err)
		}
		var call string
		for _, c := range kubectlCalls(t, s) {
			if strings.Contains(c, "exec") {
				call = c
			}
		}
		if !strings.Contains(call, tc.want) {
			t.Errorf("Dir=%q: exec call lacks %q: %q", tc.dir, tc.want, call)
		}
	}
}

// The value goes in on the write's stdin, and the command reads the same file.
func TestExecPassesEnvThroughAFile(t *testing.T) {
	s := clusterStubs(t, true)
	stdin := filepath.Join(s.dir, "exec.stdin")
	s.installScript(t, kubectlBin, `for a in "$@"; do [ "$a" = exec ] && /bin/cat >> '`+stdin+`' && break; done`)
	c := k8sContainer(t)

	err := testProvider().Exec(context.Background(), c, []string{"printenv", "GREETING"},
		provider.ExecOpts{
			Env:    []provider.EnvVar{{Key: "GREETING", Value: "hello"}},
			Stdout: io.Discard,
		})
	if err != nil {
		t.Fatalf("Exec: %v", err)
	}

	var execs []string
	for _, c := range kubectlCalls(t, s) {
		if strings.Contains(c, " exec ") || strings.HasPrefix(c, "exec ") {
			execs = append(execs, c)
		}
	}
	if len(execs) != 2 {
		t.Fatalf("exec calls = %q, want a write then the command", execs)
	}
	if b, _ := os.ReadFile(stdin); string(b) != "GREETING='hello'\n" {
		t.Errorf("the write's stdin = %q", b)
	}
	if !strings.Contains(execs[0], "/dev/shm/.dev-env-") || !strings.Contains(execs[1], "/dev/shm/.dev-env-") {
		t.Errorf("the write %q and the command %q do not share one file", execs[0], execs[1])
	}
}

func TestLogsTargetsTheDeployment(t *testing.T) {
	s := clusterStubs(t, true)
	c := model.Container{Name: "api", WorkspaceName: "ws"}

	if err := testProvider().Logs(context.Background(), c, true, io.Discard); err != nil {
		t.Fatalf("Logs: %v", err)
	}
	calls := kubectlCalls(t, s)
	if !anyCall(calls, "logs deployment/"+objectName(c)) || !anyCall(calls, "-f") {
		t.Errorf("Logs call is wrong: %v", calls)
	}
}

// Without a registry the failure only surfaces after a build.
func TestFactoryRejectsAConfigWithoutARegistry(t *testing.T) {
	_, err := provider.New(model.Provider{Name: "k", Kind: model.KindK8s, Config: "{}"})
	if err == nil {
		t.Fatal("the factory accepted a k8s provider with no registry")
	}
}

func TestFactoryBuildsAConfiguredProvider(t *testing.T) {
	p, err := provider.New(model.Provider{
		Name: "k", Kind: model.KindK8s,
		Config: `{"registry":"reg.example/dev","namespace":"sandboxes"}`,
	})
	if err != nil {
		t.Fatalf("provider.New: %v", err)
	}
	if p == nil {
		t.Fatal("provider.New returned nothing")
	}
}

// A folderless container has no host tree to sync on first create.
func TestUpSkipsTheFirstCreateSyncWithoutAFolder(t *testing.T) {
	s := clusterStubs(t, false)

	c := model.Container{Name: "scratch", WorkspaceName: "ws", SourceKind: model.SourceNone, Source: t.TempDir()}
	if err := testProvider().Up(context.Background(), c, nil); err != nil {
		t.Fatalf("Up: %v", err)
	}
	for _, call := range kubectlCalls(t, s) {
		if strings.Contains(call, "tar -x") {
			t.Errorf("Up synced a folderless container: %q", call)
		}
	}
}

func TestRebuildRefusesToSeed(t *testing.T) {
	err := testProvider().Rebuild(context.Background(), k8sContainer(t), nil, provider.RebuildOpts{Seed: true})
	if err == nil || !strings.Contains(err.Error(), "nothing to seed") {
		t.Errorf("err = %v, want a refusal to seed", err)
	}
}
