package cli

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/spf13/cobra"

	"github.com/duy0611/dev-cli/internal/kubetoken"
	"github.com/duy0611/dev-cli/internal/model"
	"github.com/duy0611/dev-cli/internal/provider"
)

// stubBin writes an executable into dir.
func stubBin(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestChooseUsesFzf(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	offered := filepath.Join(dir, "offered")
	stubBin(t, dir, "fzf", "/bin/cat > '"+offered+"'\n/usr/bin/sed -n 2p '"+offered+"'")

	var out bytes.Buffer
	c := chooser{prompt: newPrompter(strings.NewReader(""), &out), out: &out}
	got, err := c.choose(context.Background(), "namespace", []string{"default", "team-a", "team-b"}, "team-b")
	if err != nil {
		t.Fatal(err)
	}
	if got != "default" {
		t.Errorf("choose = %q, want the second line fzf was given", got)
	}
	b, _ := os.ReadFile(offered)
	if string(b) != "team-b\ndefault\nteam-a\n" {
		t.Errorf("fzf offered %q", b)
	}
}

func TestChooseFzfCancelled(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	stubBin(t, dir, "fzf", "/bin/cat >/dev/null; exit 130")

	var out bytes.Buffer
	c := chooser{prompt: newPrompter(strings.NewReader(""), &out), out: &out}
	_, err := c.choose(context.Background(), "context", []string{"a"}, "")
	if !errors.Is(err, errPickCancelled) {
		t.Errorf("err = %v, want cancelled", err)
	}
}

func TestChooseWithoutFzf(t *testing.T) {
	t.Setenv("PATH", t.TempDir())

	var out bytes.Buffer
	c := chooser{prompt: newPrompter(strings.NewReader("\n"), &out), out: &out}
	got, err := c.choose(context.Background(), "context", []string{"kind-dev", "prod-eu"}, "prod-eu")
	if err != nil || got != "prod-eu" {
		t.Errorf("choose = %q, %v; want the default on return", got, err)
	}
	if !strings.Contains(out.String(), "kind-dev") {
		t.Errorf("choices not listed:\n%s", out.String())
	}
}

func TestChooseEmptyListIsFreeText(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	stubBin(t, dir, "fzf", "exit 1") // must not be run

	var out bytes.Buffer
	c := chooser{prompt: newPrompter(strings.NewReader("reader\n"), &out), out: &out}
	got, err := c.choose(context.Background(), "service account", nil, "")
	if err != nil || got != "reader" {
		t.Errorf("choose = %q, %v", got, err)
	}
}

func TestChooseEOFCancels(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	var out bytes.Buffer
	c := chooser{prompt: newPrompter(strings.NewReader(""), &out), out: &out}
	if _, err := c.choose(context.Background(), "context", nil, ""); !errors.Is(err, errPickCancelled) {
		t.Errorf("err = %v, want cancelled", err)
	}
}

func TestAskDuration(t *testing.T) {
	var out bytes.Buffer
	c := chooser{prompt: newPrompter(strings.NewReader("four hours\n4h\n"), &out), out: &out}
	got, err := c.askDuration()
	if err != nil || got != 4*time.Hour {
		t.Errorf("askDuration = %v, %v", got, err)
	}
	if !strings.Contains(out.String(), "kubectl's default") {
		t.Errorf("the prompt does not say what empty means:\n%s", out.String())
	}

	c = chooser{prompt: newPrompter(strings.NewReader("\n"), &out), out: &out}
	if got, err := c.askDuration(); err != nil || got != 0 {
		t.Errorf("empty = %v, %v; want zero, so kubectl's default applies", got, err)
	}
}

// noTerminal points stdin at /dev/null: go test may hand the binary a real
// terminal.
func noTerminal(t *testing.T) {
	t.Helper()
	f, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdin
	os.Stdin = f
	t.Cleanup(func() { os.Stdin = old; f.Close() })
}

func TestAskKubeTokenNeedsATerminal(t *testing.T) {
	noTerminal(t)
	_, err := askKubeToken(context.Background())
	if exitCodeOf(err) != exitUsage || !strings.Contains(err.Error(), "terminal") {
		t.Errorf("err = %v (exit %d)", err, exitCodeOf(err))
	}
}

// recordingProvider captures every Exec, so a test can see where a credential
// went.
type recordingProvider struct {
	provider.Provider
	mu           sync.Mutex
	execs        []recordedExec
	noKubectl    bool
	failExec     bool
	pgrepRunning bool
}

type recordedExec struct {
	cmd   []string
	env   []provider.EnvVar
	stdin string
	dir   string
}

// record is safe for the concurrent execs a follow makes.
func (p *recordingProvider) record(cmd []string, opts provider.ExecOpts) {
	r := recordedExec{cmd: cmd, env: opts.Env, dir: opts.Dir}
	if opts.Stdin != nil {
		b, _ := io.ReadAll(opts.Stdin)
		r.stdin = string(b)
	}
	p.mu.Lock()
	p.execs = append(p.execs, r)
	p.mu.Unlock()
}

func (p *recordingProvider) Exec(_ context.Context, _ model.Container, cmd []string, opts provider.ExecOpts) error {
	p.record(cmd, opts)
	if p.failExec && strings.Contains(strings.Join(cmd, " "), kubeconfigPath) {
		return errors.New("exec failed")
	}
	if p.noKubectl && strings.Contains(strings.Join(cmd, " "), "command -v kubectl") {
		return errors.New("exit status 1")
	}
	// pgrep succeeds only when the test says the agent is running; every other
	// exec succeeds, so the default is "not running".
	if strings.Contains(strings.Join(cmd, " "), "pgrep") && !p.pgrepRunning {
		return errors.New("exit status 1")
	}
	return nil
}

func jwt(exp time.Time) string {
	enc := base64.RawURLEncoding
	return enc.EncodeToString([]byte(`{}`)) + "." +
		enc.EncodeToString([]byte(`{"exp":`+strconv.FormatInt(exp.Unix(), 10)+`}`)) + ".sig"
}

func TestInjectKubeToken(t *testing.T) {
	a, _ := newTestApp(t)
	token := jwt(time.Now().Add(4 * time.Hour))
	p := &recordingProvider{}
	tg := &target{container: model.Container{Name: "api"}, provider: p}

	mint := func(context.Context, kubetoken.Request) (kubetoken.Token, error) {
		return kubetoken.Token{
			Kubeconfig: []byte("users:\n- user:\n    token: " + token + "\n"),
			Expiry:     time.Now().Add(4 * time.Hour),
		}, nil
	}
	kv, err := a.injectKubeTokenWith(context.Background(), tg, kubetoken.Request{
		Context: "prod-eu", Namespace: "team-a", ServiceAccount: "reader", Duration: 4 * time.Hour,
	}, mint)
	if err != nil {
		t.Fatal(err)
	}
	if kv.Key != "KUBECONFIG" || kv.Value != kubeconfigPath {
		t.Errorf("env = %v", kv)
	}

	if len(p.execs) == 0 {
		t.Fatal("nothing written")
	}
	write := p.execs[0]
	if !strings.Contains(write.stdin, token) {
		t.Error("the kubeconfig did not arrive on stdin")
	}
	for _, e := range p.execs {
		if strings.Contains(strings.Join(e.cmd, " "), token) {
			t.Errorf("token in an exec's arguments: %v", e.cmd)
		}
		for _, v := range e.env {
			if strings.Contains(v.Value, token) {
				t.Errorf("token in an exec's environment: %s", v.Key)
			}
		}
	}
	script := strings.Join(write.cmd, " ")
	for _, want := range []string{"umask 077", "mv "} {
		if !strings.Contains(script, want) {
			t.Errorf("write script lacks %q: %s", want, script)
		}
	}
}

func TestInjectKubeTokenWriteFails(t *testing.T) {
	a, _ := newTestApp(t)
	p := &recordingProvider{failExec: true}
	tg := &target{container: model.Container{Name: "api"}, provider: p}
	mint := func(context.Context, kubetoken.Request) (kubetoken.Token, error) {
		return kubetoken.Token{Kubeconfig: []byte("x")}, nil
	}
	if _, err := a.injectKubeTokenWith(context.Background(), tg, kubetoken.Request{}, mint); err == nil {
		t.Error("a failed write was not reported")
	}
}

func TestInjectKubeTokenNoKubectlInContainer(t *testing.T) {
	a, _ := newTestApp(t)
	p := &recordingProvider{noKubectl: true}
	tg := &target{container: model.Container{Name: "api"}, provider: p}
	mint := func(context.Context, kubetoken.Request) (kubetoken.Token, error) {
		return kubetoken.Token{Kubeconfig: []byte("x")}, nil
	}
	if _, err := a.injectKubeTokenWith(context.Background(), tg, kubetoken.Request{}, mint); err != nil {
		t.Errorf("err = %v", err)
	}
}

func TestWithKubeconfigIsLast(t *testing.T) {
	in := []provider.EnvVar{{Key: "KUBECONFIG", Value: "/elsewhere"}, {Key: "A", Value: "b"}}
	got := withEnv(in, provider.EnvVar{Key: "KUBECONFIG", Value: kubeconfigPath})
	if !slices.Equal(got, []provider.EnvVar{{Key: "A", Value: "b"}, {Key: "KUBECONFIG", Value: kubeconfigPath}}) {
		t.Errorf("env = %v", got)
	}
}

// fakeKind is registered only in this test binary, so commands run against a
// recording provider.
const fakeKind model.ProviderKind = "kubetoken-fake"

var fake *fakeProvider

func init() {
	provider.Register(fakeKind, func(model.Provider) (provider.Provider, error) { return fake, nil })
}

type fakeProvider struct {
	recordingProvider
	mu     sync.Mutex
	status model.Status
	log    []string
	upEnv  []provider.EnvVar
	// outputs answers an exec whose joined argv is a key, as the container's
	// own command would; anything else stays silent.
	outputs map[string]string
	// failCmd fails the execs a test names, before the recording provider's
	// own filters.
	failCmd func(cmd []string) error
	// failStatus, when set, may fail a Status call. The known status is
	// returned with the error so a caller that ignores it still sees it.
	failStatus func() error
	// execFn answers an exec itself, writing to the caller's streams and
	// blocking as a real command would. handled=false falls through to
	// outputs and the recording provider.
	execFn func(ctx context.Context, cmd []string, opts provider.ExecOpts) (handled bool, err error)
}

func (p *fakeProvider) logf(line string) {
	p.mu.Lock()
	p.log = append(p.log, line)
	p.mu.Unlock()
}

func (p *fakeProvider) Status(context.Context, model.Container) (model.Status, error) {
	p.logf("status")
	if p.failStatus != nil {
		if err := p.failStatus(); err != nil {
			return p.status, err
		}
	}
	return p.status, nil
}

func (p *fakeProvider) Up(_ context.Context, _ model.Container, env []provider.EnvVar) error {
	p.logf("up")
	p.upEnv = env
	p.status = model.StatusRunning
	return nil
}

func (p *fakeProvider) Exec(ctx context.Context, c model.Container, cmd []string, opts provider.ExecOpts) error {
	p.logf("exec " + strings.Join(cmd, " "))
	if p.failCmd != nil {
		if err := p.failCmd(cmd); err != nil {
			return err
		}
	}
	if p.execFn != nil {
		if handled, err := p.execFn(ctx, cmd, opts); handled {
			p.record(cmd, opts)
			return err
		}
	}
	if out, ok := p.outputs[strings.Join(cmd, " ")]; ok && opts.Stdout != nil {
		_, _ = io.WriteString(opts.Stdout, out)
	}
	return p.recordingProvider.Exec(ctx, c, cmd, opts)
}

func seedFake(t *testing.T, status model.Status) *app {
	t.Helper()
	a, _ := newTestApp(t)
	st, err := a.store()
	if err != nil {
		t.Fatal(err)
	}
	if err := st.PutProvider(model.Provider{Name: "f", Kind: fakeKind}); err != nil {
		t.Fatal(err)
	}
	if err := runWorkspaceInit(a, "ws", "f", false); err != nil {
		t.Fatal(err)
	}
	// Resolved as create stores it (invariant 2): macOS's TMPDIR is under the
	// /var symlink.
	source, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := st.CreateContainer(model.Container{
		Name: "api", WorkspaceName: "ws", SourceKind: model.SourceFolder, Source: source,
	}); err != nil {
		t.Fatal(err)
	}
	fake = &fakeProvider{status: status}
	return a
}

func envHas(env []provider.EnvVar, key string) bool {
	return slices.ContainsFunc(env, func(e provider.EnvVar) bool { return e.Key == key })
}

func TestExecWithoutKubeToken(t *testing.T) {
	a := seedFake(t, model.StatusRunning)
	if err := runContainerExec(t.Context(), a, "", "api", []string{"true"}, kubeFlags{}, nil, ""); err != nil {
		t.Fatal(err)
	}
	for _, e := range fake.execs {
		if e.stdin != "" || envHas(e.env, kubeconfigKey) {
			t.Errorf("exec touched the kubeconfig without the flag: %v", e.cmd)
		}
	}
}

func TestExecKubeTokenStoppedRefusesFirst(t *testing.T) {
	noTerminal(t)
	a := seedFake(t, model.StatusStopped)
	err := runContainerExec(t.Context(), a, "", "api", []string{"true"}, kubeFlags{token: true}, nil, "")
	if exitCodeOf(err) != exitNotFound {
		t.Errorf("err = %v (exit %d), want the not-running refusal", err, exitCodeOf(err))
	}
}

func TestExecKubeTokenNoTerminal(t *testing.T) {
	noTerminal(t)
	a := seedFake(t, model.StatusRunning)
	err := runContainerExec(t.Context(), a, "", "api", []string{"true"}, kubeFlags{token: true}, nil, "")
	if exitCodeOf(err) != exitUsage {
		t.Errorf("err = %v (exit %d)", err, exitCodeOf(err))
	}
	if len(fake.execs) != 0 {
		t.Errorf("ran %d execs after refusing", len(fake.execs))
	}
}

func TestStartAgentAsksBeforeUp(t *testing.T) {
	noTerminal(t)
	a := seedFake(t, model.StatusStopped)
	err := runContainerStartAgent(t.Context(), a, "", "api", "claude", "", nil, kubeFlags{token: true}, nil, "")
	if exitCodeOf(err) != exitUsage {
		t.Errorf("err = %v (exit %d)", err, exitCodeOf(err))
	}
	if slices.Contains(fake.log, "up") {
		t.Errorf("started the container before asking: %v", fake.log)
	}
}

func TestApplyKubeNothing(t *testing.T) {
	a := seedFake(t, model.StatusRunning)
	tg, err := a.resolve(t.Context(), "", "api")
	if err != nil {
		t.Fatal(err)
	}
	defer tg.release()

	in := []provider.EnvVar{{Key: "A", Value: "b"}}
	out, err := a.applyKube(t.Context(), tg, nil, in)
	if err != nil || !slices.Equal(out, in) || len(fake.execs) != 0 {
		t.Errorf("no request: env %v, %d execs, %v", out, len(fake.execs), err)
	}
}

// stubKubectlCopy puts a kubectl on a replaced PATH that answers Copy for
// prod-eu with a client certificate.
func stubKubectlCopy(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	stubBin(t, dir, "kubectl", `case "$*" in
"--context prod-eu config view --minify --flatten -o json") /bin/cat <<'JSON'
{"clusters":[{"name":"c","cluster":{"server":"https://prod:6443"}}],
"users":[{"name":"me","user":{"client-key-data":"SECRETKEY"}}],
"contexts":[{"name":"prod-eu","context":{"cluster":"c","user":"me"}}]}
JSON
;;
*) exit 9 ;;
esac`)
}

func named(ctxs ...string) kubeFlags { return kubeFlags{contexts: ctxs, contextSet: true} }

func TestExecKubeContextNamed(t *testing.T) {
	noTerminal(t)
	stubKubectlCopy(t)
	a := seedFake(t, model.StatusRunning)
	var errw bytes.Buffer
	a.errw = &errw
	if err := runContainerExec(t.Context(), a, "", "api", []string{"true"}, named("prod-eu"), nil, ""); err != nil {
		t.Fatal(err)
	}
	var wrote, ran bool
	for _, e := range fake.execs {
		if strings.Contains(e.stdin, "SECRETKEY") {
			wrote = true
		}
		if strings.Contains(strings.Join(e.cmd, " "), "SECRETKEY") {
			t.Errorf("credential in an exec's arguments: %v", e.cmd)
		}
		for _, v := range e.env {
			if strings.Contains(v.Value, "SECRETKEY") {
				t.Errorf("credential in an exec's environment: %s", v.Key)
			}
		}
		if slices.Equal(e.cmd, []string{"true"}) {
			ran = slices.Contains(e.env, provider.EnvVar{Key: kubeconfigKey, Value: kubeconfigPath})
		}
	}
	if !wrote || !ran {
		t.Errorf("wrote kubeconfig = %v, command had KUBECONFIG = %v", wrote, ran)
	}
	if strings.Contains(errw.String(), "SECRETKEY") {
		t.Error("credential on stderr")
	}
	if !strings.Contains(errw.String(), "dev container kube-clear api") {
		t.Errorf("no removal hint:\n%s", errw.String())
	}
}

func TestKubeBothFlags(t *testing.T) {
	a := seedFake(t, model.StatusRunning)
	f := named("prod-eu")
	f.token = true
	err := runContainerExec(t.Context(), a, "", "api", []string{"true"}, f, nil, "")
	if exitCodeOf(err) != exitUsage {
		t.Errorf("err = %v (exit %d)", err, exitCodeOf(err))
	}
	if len(fake.execs) != 0 {
		t.Errorf("ran %d execs after refusing", len(fake.execs))
	}
}

func TestKubeContextBareNoTerminal(t *testing.T) {
	noTerminal(t)
	a := seedFake(t, model.StatusRunning)
	err := runContainerExec(t.Context(), a, "", "api", []string{"true"}, named(askKubeContext), nil, "")
	if exitCodeOf(err) != exitUsage || !strings.Contains(err.Error(), "--kube-context=NAME") {
		t.Errorf("err = %v (exit %d)", err, exitCodeOf(err))
	}
}

func TestKubeContextFlagParsing(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want kubeFlags
	}{
		{nil, kubeFlags{}},
		{[]string{"--kube-context"}, named(askKubeContext)},
		{[]string{"--kube-context=prod-eu"}, named("prod-eu")},
		{[]string{"--kube-context="}, named("")},
		{[]string{"--kube-context=prod-eu,prod-us"}, named("prod-eu", "prod-us")},
		{[]string{"--kube-context=prod-eu", "--kube-context=prod-us"}, named("prod-eu", "prod-us")},
		{[]string{"--kube-context=prod-eu,"}, named("prod-eu", "")},
	} {
		var f kubeFlags
		cmd := &cobra.Command{Use: "x", RunE: func(*cobra.Command, []string) error { return nil }}
		addKubeFlags(cmd, &f)
		cmd.SetArgs(tc.args)
		if err := cmd.Execute(); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(f, tc.want) {
			t.Errorf("%v: flags = %+v, want %+v", tc.args, f, tc.want)
		}
	}
}

func TestKubeContextEmpty(t *testing.T) {
	a := seedFake(t, model.StatusRunning)
	err := runContainerExec(t.Context(), a, "", "api", []string{"true"}, named(""), nil, "")
	if exitCodeOf(err) != exitUsage {
		t.Errorf("err = %v (exit %d)", err, exitCodeOf(err))
	}
}

func TestStartAgentKubeContextAsksBeforeUp(t *testing.T) {
	noTerminal(t)
	a := seedFake(t, model.StatusStopped)
	err := runContainerStartAgent(t.Context(), a, "", "api", "claude", "", nil, named(askKubeContext), nil, "")
	if exitCodeOf(err) != exitUsage {
		t.Errorf("err = %v (exit %d)", err, exitCodeOf(err))
	}
	if slices.Contains(fake.log, "up") {
		t.Errorf("started the container before asking: %v", fake.log)
	}
}

func TestInjectKubeContextWarns(t *testing.T) {
	a, _ := newTestApp(t)
	var errw bytes.Buffer
	a.errw = &errw
	p := &recordingProvider{}
	tg := &target{container: model.Container{Name: "api"}, provider: p}
	cp := kubetoken.Copied{Kubeconfig: []byte("kind: Config\n"), Exec: "aws", HostPaths: []string{"tokenFile"}}
	if _, err := a.injectKubeContexts(context.Background(), tg, []string{"prod-eu"}, []kubetoken.Copied{cp}); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"aws", "tokenFile"} {
		if !strings.Contains(errw.String(), want) {
			t.Errorf("no warning naming %s:\n%s", want, errw.String())
		}
	}
	if len(p.execs) == 0 || !strings.Contains(p.execs[0].stdin, "kind") {
		t.Error("the kubeconfig was not written despite the warnings")
	}
}

func TestKubeClear(t *testing.T) {
	a := seedFake(t, model.StatusRunning)
	if err := runContainerKubeClear(t.Context(), a, "", "api"); err != nil {
		t.Fatal(err)
	}
	if len(fake.execs) != 1 || !slices.Equal(fake.execs[0].cmd, []string{"rm", "-rf", "/tmp/dev-kube"}) {
		t.Errorf("execs = %v", fake.execs)
	}
}

func TestKubeClearStopped(t *testing.T) {
	a := seedFake(t, model.StatusStopped)
	err := runContainerKubeClear(t.Context(), a, "", "api")
	if exitCodeOf(err) != exitNotFound {
		t.Errorf("err = %v (exit %d)", err, exitCodeOf(err))
	}
	if len(fake.execs) != 0 {
		t.Errorf("ran %d execs on a stopped container", len(fake.execs))
	}
}

func TestStartAgentKubeContextNamedFailsBeforeUp(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	stubBin(t, dir, "kubectl", `echo 'error: context "prdo-eu" does not exist' >&2; exit 1`)
	a := seedFake(t, model.StatusStopped)
	err := runContainerStartAgent(t.Context(), a, "", "api", "claude", "", nil, named("prdo-eu"), nil, "")
	if err == nil || !strings.Contains(err.Error(), "prdo-eu") {
		t.Errorf("err = %v; want the context named", err)
	}
	if slices.Contains(fake.log, "up") {
		t.Errorf("started the container before reading the context: %v", fake.log)
	}
}

func TestKubeContextSpaceFormRefused(t *testing.T) {
	for _, argv := range [][]string{
		{"container", "exec", "api", "--kube-context", "prod-eu", "--", "true"},
		{"container", "start-agent", "api", "--kube-context", "prod-eu"},
		{"container", "start-agent-team", "api", "--kube-context", "prod-eu", "--lead", "claude", "--workers", "claude", "--worker", "coder"},
		{"container", "shell", "api", "--kube-context", "prod-eu"},
	} {
		a := seedFake(t, model.StatusRunning)
		err := runIn(t, a, argv...)
		if exitCodeOf(err) != exitUsage || !strings.Contains(err.Error(), "--kube-context=prod-eu") {
			t.Errorf("%v: err = %v (exit %d); want a usage error suggesting --kube-context=prod-eu",
				argv[1], err, exitCodeOf(err))
		}
		if len(fake.execs) != 0 {
			t.Errorf("%v: ran %d execs", argv[1], len(fake.execs))
		}
	}
}

func TestKubeContextHelpHidesSentinel(t *testing.T) {
	var f kubeFlags
	cmd := &cobra.Command{Use: "x"}
	addKubeFlags(cmd, &f)
	if u := cmd.Flags().FlagUsages(); !strings.Contains(u, "--kube-context[=CONTEXT] ") || strings.Contains(u, `"`) {
		t.Errorf("usage:\n%s", u)
	}
}

func TestExecKubeContextSeveral(t *testing.T) {
	noTerminal(t)
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	stubBin(t, dir, "kubectl", `case "$*" in
"--context prod-eu config view --minify --flatten -o json") /bin/cat <<'JSON'
{"kind":"Config","clusters":[{"name":"c","cluster":{"server":"https://prod:6443"}}],
"users":[{"name":"me","user":{"client-key-data":"SECRETKEY"}}],
"contexts":[{"name":"prod-eu","context":{"cluster":"c","user":"me"}}]}
JSON
;;
"--context staging config view --minify --flatten -o json") /bin/cat <<'JSON'
{"kind":"Config","clusters":[{"name":"s","cluster":{"server":"https://staging:6443"}}],
"users":[{"name":"me-staging","user":{"client-key-data":"OTHERKEY"}}],
"contexts":[{"name":"staging","context":{"cluster":"s","user":"me-staging"}}]}
JSON
;;
*) exit 9 ;;
esac`)
	a := seedFake(t, model.StatusRunning)
	var errw bytes.Buffer
	a.errw = &errw
	if err := runContainerExec(t.Context(), a, "", "api", []string{"true"},
		named("prod-eu", "staging", "prod-eu"), nil, ""); err != nil {
		t.Fatal(err)
	}
	var writes []string
	for _, e := range fake.execs {
		if e.stdin != "" {
			writes = append(writes, e.stdin)
		}
	}
	if len(writes) != 1 {
		t.Fatalf("%d kubeconfig writes, want one file holding both", len(writes))
	}
	for _, want := range []string{"SECRETKEY", "OTHERKEY", "current-context: prod-eu"} {
		if !strings.Contains(writes[0], want) {
			t.Errorf("kubeconfig lacks %q:\n%s", want, writes[0])
		}
	}
	if n := strings.Count(writes[0], "name: prod-eu"); n != 1 {
		t.Errorf("prod-eu appears %d times; a repeated name is copied once", n)
	}
	if !strings.Contains(errw.String(), "prod-eu, staging") {
		t.Errorf("stderr does not name both contexts:\n%s", errw.String())
	}
}

func TestKubeContextBareWithNames(t *testing.T) {
	a := seedFake(t, model.StatusRunning)
	err := runContainerExec(t.Context(), a, "", "api", []string{"true"}, named(askKubeContext, "prod-eu"), nil, "")
	if exitCodeOf(err) != exitUsage {
		t.Errorf("err = %v (exit %d)", err, exitCodeOf(err))
	}
	if len(fake.execs) != 0 {
		t.Errorf("ran %d execs after refusing", len(fake.execs))
	}
}

func TestKubeContextEmptyInList(t *testing.T) {
	a := seedFake(t, model.StatusRunning)
	err := runContainerExec(t.Context(), a, "", "api", []string{"true"}, named("prod-eu", ""), nil, "")
	if exitCodeOf(err) != exitUsage {
		t.Errorf("err = %v (exit %d)", err, exitCodeOf(err))
	}
}

func TestChooseManyUsesFzfMulti(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	argv := filepath.Join(dir, "argv")
	stubBin(t, dir, "fzf", "echo \"$*\" > '"+argv+"'\n/bin/cat >/dev/null\nprintf 'staging\\nprod-eu\\n'")

	var out bytes.Buffer
	c := chooser{prompt: newPrompter(strings.NewReader(""), &out), out: &out}
	got, err := c.chooseMany(context.Background(), "context", []string{"prod-eu", "staging"}, "prod-eu")
	if err != nil || !slices.Equal(got, []string{"staging", "prod-eu"}) {
		t.Errorf("chooseMany = %q, %v", got, err)
	}
	if b, _ := os.ReadFile(argv); !strings.Contains(string(b), "--multi") {
		t.Errorf("fzf not run with --multi: %s", b)
	}
}

func TestChooseManyWithoutFzf(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	for _, tc := range []struct {
		in   string
		want []string
	}{
		{"staging, prod-eu\n", []string{"staging", "prod-eu"}},
		{"\n", []string{"prod-eu"}},
		{"staging,,\n", []string{"staging"}},
	} {
		var out bytes.Buffer
		c := chooser{prompt: newPrompter(strings.NewReader(tc.in), &out), out: &out}
		got, err := c.chooseMany(context.Background(), "context", []string{"prod-eu", "staging"}, "prod-eu")
		if err != nil || !slices.Equal(got, tc.want) {
			t.Errorf("%q: chooseMany = %q, %v; want %q", tc.in, got, err, tc.want)
		}
	}
}
