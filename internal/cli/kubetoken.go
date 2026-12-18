package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/duy0611/dev-cli/internal/kubetoken"
	"github.com/duy0611/dev-cli/internal/provider"
)

// kubeconfigKey is the variable kubectl reads for its kubeconfig.
const kubeconfigKey = "KUBECONFIG"

// kubeconfigPath is under /tmp: a token must not outlive the container's own
// filesystem.
const kubeconfigPath = "/tmp/dev-kube/config"

// writeKubeconfigCmd puts stdin at kubeconfigPath. Written then renamed, since
// kubectl rereads the file on each call and a rename is atomic.
var writeKubeconfigCmd = []string{"sh", "-c",
	"umask 077 && mkdir -p /tmp/dev-kube && cat > " + kubeconfigPath + ".tmp && " +
		"mv " + kubeconfigPath + ".tmp " + kubeconfigPath}

// kubeFlags are --kube-token and --kube-context as given on one command.
type kubeFlags struct {
	token bool
	// contexts are the names given, in order; askKubeContext for a bare flag.
	contexts   []string
	contextSet bool
}

// askKubeContext is what the bare --kube-context parses to. pflag prints it as
// the optional value in help, which is why it reads as a placeholder.
const askKubeContext = "CONTEXT"

// kubeContextValue records that --kube-context was given at all, so an empty
// =NAME is refused rather than read as unset.
type kubeContextValue struct{ f *kubeFlags }

func (v kubeContextValue) String() string { return strings.Join(v.f.contexts, ",") }

// Type is empty so help reads --kube-context[=CONTEXT], with no value name for
// a space form that would not parse.
func (v kubeContextValue) Type() string { return "" }
func (v kubeContextValue) Set(s string) error {
	v.f.contexts = append(v.f.contexts, strings.Split(s, ",")...)
	v.f.contextSet = true
	return nil
}

// addKubeFlags registers --kube-token and --kube-context on a command that
// launches a process in a container.
func addKubeFlags(cmd *cobra.Command, f *kubeFlags) {
	cmd.Flags().BoolVar(&f.token, "kube-token", false,
		"mint a short-lived service account token on the host and point KUBECONFIG at it")
	cmd.Flags().Var(kubeContextValue{f}, "kube-context",
		"copy contexts from the host kubeconfig, credentials included, and point KUBECONFIG at them; "+
			"=CONTEXT[,CONTEXT...] names them and skips the question, the first named is current; repeatable")
	cmd.Flags().Lookup("kube-context").NoOptDefVal = askKubeContext
	_ = cmd.RegisterFlagCompletionFunc("kube-context", completeKubeContexts)
}

func completeKubeContexts(cmd *cobra.Command, _ []string, _ string) ([]string, cobra.ShellCompDirective) {
	names, _, err := kubetoken.Contexts(cmd.Context())
	if err != nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	return names, cobra.ShellCompDirectiveNoFileComp
}

// kubeAccess is what one command asked for: a token to mint or contexts
// already copied. A nil *kubeAccess is neither.
type kubeAccess struct {
	token    *kubetoken.Request
	contexts []string
	copied   []kubetoken.Copied
}

// askKube asks only for what was wanted, and copies the contexts right away.
// Called before the container starts, so a host-side failure starts nothing.
func askKube(ctx context.Context, f kubeFlags) (*kubeAccess, error) {
	k, err := askKubeOnly(ctx, f)
	if err != nil || k == nil || k.token != nil {
		return k, err
	}
	for _, name := range k.contexts {
		c, err := kubetoken.Copy(ctx, name)
		if err != nil {
			return nil, err
		}
		k.copied = append(k.copied, c)
	}
	return k, nil
}

func askKubeOnly(ctx context.Context, f kubeFlags) (*kubeAccess, error) {
	switch {
	case f.token && f.contextSet:
		return nil, usageErrorf("--kube-token and --kube-context both write the container's kubeconfig; give one")
	case f.token:
		req, err := askKubeToken(ctx)
		if err != nil {
			return nil, err
		}
		return &kubeAccess{token: &req}, nil
	case !f.contextSet:
		return nil, nil
	case slices.Contains(f.contexts, ""):
		return nil, usageErrorf("--kube-context= names no context; give --kube-context=NAME, or --kube-context to pick")
	case !slices.Contains(f.contexts, askKubeContext):
		return &kubeAccess{contexts: unique(f.contexts)}, nil
	case len(f.contexts) > 1:
		return nil, usageErrorf("--kube-context with no value asks which contexts to copy; " +
			"give it alone, or name every context with --kube-context=NAME")
	}
	if !isTerminal(os.Stdin) {
		return nil, usageErrorf("--kube-context asks which contexts to copy and needs a terminal; " +
			"name them with --kube-context=NAME")
	}
	names, err := newChooser().askContexts(ctx)
	if errors.Is(err, errPickCancelled) {
		return nil, errors.New("cancelled")
	}
	if err != nil {
		return nil, err
	}
	return &kubeAccess{contexts: unique(names)}, nil
}

// unique keeps the first of each name, so the first named stays current.
func unique(names []string) []string {
	var out []string
	for _, n := range names {
		if !slices.Contains(out, n) {
			out = append(out, n)
		}
	}
	return out
}

// applyKube writes what was asked for. Without a request, environ is returned
// unchanged, so a plain shell never gets KUBECONFIG.
func (a *app) applyKube(ctx context.Context, t *target, k *kubeAccess,
	environ []provider.EnvVar) ([]provider.EnvVar, error) {
	if k == nil {
		return environ, nil
	}
	var kv provider.EnvVar
	var err error
	if k.token != nil {
		kv, err = a.injectKubeToken(ctx, t, *k.token)
	} else {
		kv, err = a.injectKubeContexts(ctx, t, k.contexts, k.copied)
	}
	if err != nil {
		return nil, err
	}
	return withEnv(environ, kv), nil
}

// tokenUsed and contextUsed are a run record's kube fields.
func (k *kubeAccess) tokenUsed() bool { return k != nil && k.token != nil }

func (k *kubeAccess) contextUsed() string {
	if k == nil {
		return ""
	}
	return strings.Join(k.contexts, ",")
}

// askKubeToken asks which token to mint. Called before the container starts, so
// a host-side failure starts nothing.
func askKubeToken(ctx context.Context) (kubetoken.Request, error) {
	// Refused rather than skipped: a silently missing token fails later with an
	// error that names nothing dev did.
	if !isTerminal(os.Stdin) {
		return kubetoken.Request{}, usageErrorf(
			"--kube-token asks which context, namespace and service account to use, and needs a terminal")
	}
	req, err := newChooser().ask(ctx)
	if errors.Is(err, errPickCancelled) {
		return kubetoken.Request{}, errors.New("cancelled")
	}
	return req, err
}

// chooser asks the four questions. Its streams are the prompter's, so the
// free-text half is testable.
type chooser struct {
	prompt *prompter
	out    io.Writer
}

// newChooser asks on stderr, so a question never lands in a captured stdout.
func newChooser() chooser {
	return chooser{prompt: newPrompter(os.Stdin, os.Stderr), out: os.Stderr}
}

// askContext picks one of the host kubeconfig's contexts, the current one
// first.
func (c chooser) askContext(ctx context.Context) (string, error) {
	contexts, current, err := kubetoken.Contexts(ctx)
	if err != nil {
		return "", err
	}
	if len(contexts) == 0 {
		return "", errors.New("the host kubeconfig has no contexts")
	}
	return c.choose(ctx, "context", contexts, current)
}

// askContexts picks one or more of the host kubeconfig's contexts, the current
// one first.
func (c chooser) askContexts(ctx context.Context) ([]string, error) {
	contexts, current, err := kubetoken.Contexts(ctx)
	if err != nil {
		return nil, err
	}
	if len(contexts) == 0 {
		return nil, errors.New("the host kubeconfig has no contexts")
	}
	return c.chooseMany(ctx, "context", contexts, current)
}

func (c chooser) ask(ctx context.Context) (kubetoken.Request, error) {
	kubeContext, err := c.askContext(ctx)
	if err != nil {
		return kubetoken.Request{}, err
	}

	namespaces, def, err := kubetoken.Namespaces(ctx, kubeContext)
	if err != nil {
		c.listFailed("namespaces", err)
	}
	namespace, err := c.choose(ctx, "namespace", namespaces, def)
	if err != nil {
		return kubetoken.Request{}, err
	}

	accounts, err := kubetoken.ServiceAccounts(ctx, kubeContext, namespace)
	if err != nil {
		c.listFailed("service accounts", err)
	}
	account, err := c.choose(ctx, "service account", accounts, "")
	if err != nil {
		return kubetoken.Request{}, err
	}

	duration, err := c.askDuration()
	if err != nil {
		return kubetoken.Request{}, err
	}
	return kubetoken.Request{
		Context: kubeContext, Namespace: namespace, ServiceAccount: account, Duration: duration,
	}, nil
}

// listFailed warns and falls back to free text. RBAC often forbids listing what
// one may still use by name.
func (c chooser) listFailed(what string, err error) {
	fmt.Fprintf(c.out, "dev: cannot list %s (%v); type the name instead\n", what, err)
}

// choose picks one of items, with def first: fzf when present, free text
// otherwise.
func (c chooser) choose(ctx context.Context, label string, items []string, def string) (string, error) {
	items = defaultFirst(items, def)
	if len(items) > 0 {
		if _, err := exec.LookPath("fzf"); err == nil {
			return fzf(ctx, label, items)
		}
		fmt.Fprintf(c.out, "%ss: %s\n", label, strings.Join(items, ", "))
	}
	answer, err := c.prompt.ask(label, def)
	if err != nil {
		return "", err
	}
	if answer == "" {
		// EOF with no default means the terminal went away, not an answer.
		return "", errPickCancelled
	}
	return answer, nil
}

// chooseMany is choose for several picks: tab marks them in fzf, and the
// plain prompt takes a comma-separated list.
func (c chooser) chooseMany(ctx context.Context, label string, items []string, def string) ([]string, error) {
	items = defaultFirst(items, def)
	if _, err := exec.LookPath("fzf"); err == nil {
		pick, err := fzf(ctx, label, items, "--multi")
		if err != nil {
			return nil, err
		}
		return strings.Split(pick, "\n"), nil
	}
	fmt.Fprintf(c.out, "%ss: %s\n", label, strings.Join(items, ", "))
	answer, err := c.prompt.ask(label+"s, comma-separated", def)
	if err != nil {
		return nil, err
	}
	var picks []string
	for _, p := range strings.Split(answer, ",") {
		if p = strings.TrimSpace(p); p != "" {
			picks = append(picks, p)
		}
	}
	if len(picks) == 0 {
		return nil, errPickCancelled
	}
	return picks, nil
}

// fzf takes the choices on stdin and returns the pick on stdout; it draws on
// /dev/tty itself.
func fzf(ctx context.Context, label string, items []string, extra ...string) (string, error) {
	var out bytes.Buffer
	args := append([]string{"--prompt", label + "> ", "--height", "40%", "--reverse"}, extra...)
	cmd := exec.CommandContext(ctx, "fzf", args...)
	cmd.Stdin = strings.NewReader(strings.Join(items, "\n") + "\n")
	cmd.Stdout = &out
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		var exit *exec.ExitError
		// 130 is Esc or ^C, 1 is no match. Both mean the operator walked away.
		if errors.As(err, &exit) && (exit.ExitCode() == 130 || exit.ExitCode() == 1) {
			return "", errPickCancelled
		}
		return "", fmt.Errorf("running fzf: %w", err)
	}
	pick := strings.TrimSpace(out.String())
	if pick == "" {
		return "", errPickCancelled
	}
	return pick, nil
}

// defaultFirst moves def to the front, so enter in fzf takes it.
func defaultFirst(items []string, def string) []string {
	if def == "" {
		return items
	}
	out := []string{def}
	for _, it := range items {
		if it != def {
			out = append(out, it)
		}
	}
	return out
}

// askDuration asks how long the token lives, until it parses.
func (c chooser) askDuration() (time.Duration, error) {
	label := "duration, empty for kubectl's default (1h)"
	for {
		answer, err := c.prompt.ask(label, "")
		if err != nil {
			return 0, err
		}
		if answer == "" {
			return 0, nil
		}
		d, err := time.ParseDuration(answer)
		if err == nil && d > 0 {
			return d, nil
		}
		fmt.Fprintf(c.out, "  %q is not a duration; use a form like 30m or 4h\n", answer)
	}
}

// injectKubeToken mints the token and writes it into the running container,
// returning the variable that points at it.
func (a *app) injectKubeToken(ctx context.Context, t *target, req kubetoken.Request) (provider.EnvVar, error) {
	return a.injectKubeTokenWith(ctx, t, req, kubetoken.Mint)
}

// injectKubeTokenWith takes the mint as an argument so the write can be tested
// without a cluster.
func (a *app) injectKubeTokenWith(ctx context.Context, t *target, req kubetoken.Request,
	mint func(context.Context, kubetoken.Request) (kubetoken.Token, error)) (provider.EnvVar, error) {
	tok, err := mint(ctx, req)
	if err != nil {
		return provider.EnvVar{}, err
	}
	reportExpiry(a, req, tok, time.Now())
	// Identity and expiry only, never the token.
	fields := map[string]any{
		"context":         req.Context,
		"namespace":       req.Namespace,
		"service_account": req.ServiceAccount,
	}
	if req.Duration > 0 {
		fields["requested"] = req.Duration.String()
	}
	if !tok.Expiry.IsZero() {
		fields["expires"] = tok.Expiry.UTC().Format(time.RFC3339)
	}
	a.record("kube-token", t.workspace.Name, t.container.Name, fields)

	if err := a.writeKubeconfig(ctx, t, tok.Kubeconfig); err != nil {
		return provider.EnvVar{}, err
	}
	return provider.EnvVar{Key: kubeconfigKey, Value: kubeconfigPath}, nil
}

// injectKubeContexts writes copied host contexts into the running container as
// one kubeconfig, returning the variable that points at it.
func (a *app) injectKubeContexts(ctx context.Context, t *target, names []string,
	copied []kubetoken.Copied) (provider.EnvVar, error) {
	for i, c := range copied {
		if c.Exec != "" {
			warnf(a, "context %s authenticates through %s; the container needs that command and a login for it",
				names[i], c.Exec)
		}
		if len(c.HostPaths) > 0 {
			warnf(a, "context %s's user names a host file in %s; that path means nothing in the container",
				names[i], strings.Join(c.HostPaths, ", "))
		}
	}
	doc, err := kubetoken.Merge(copied)
	if err != nil {
		return provider.EnvVar{}, err
	}
	a.record("kube-context", t.workspace.Name, t.container.Name,
		map[string]any{"context": strings.Join(names, ",")})
	if err := a.writeKubeconfig(ctx, t, doc); err != nil {
		return provider.EnvVar{}, err
	}
	what := "context " + names[0]
	if len(names) > 1 {
		what = "contexts " + strings.Join(names, ", ")
	}
	warnf(a, "copied %s into %s; remove it with: dev container kube-clear %s",
		what, t.container.Name, t.container.Name)
	return provider.EnvVar{Key: kubeconfigKey, Value: kubeconfigPath}, nil
}

// writeKubeconfig puts doc at kubeconfigPath in the running container and
// warns when nothing there can read it.
func (a *app) writeKubeconfig(ctx context.Context, t *target, doc []byte) error {
	// On stdin, never as an argument: arguments show in the host's process
	// list.
	var stderr bytes.Buffer
	if err := t.provider.Exec(ctx, t.container, writeKubeconfigCmd, provider.ExecOpts{
		Stdin: bytes.NewReader(doc), Stdout: io.Discard, Stderr: &stderr,
	}); err != nil {
		// Fail before the command runs, so the failure names what dev did.
		return fmt.Errorf("writing the kubeconfig into container %s: %w%s",
			t.container.Name, err, indentStderr(stderr.String()))
	}

	// A warning, not a failure: another client in the container may read the
	// file. dev does not install kubectl (invariant 9).
	if err := t.provider.Exec(ctx, t.container, []string{"sh", "-c", "command -v kubectl"},
		provider.ExecOpts{Stdout: io.Discard, Stderr: io.Discard}); err != nil {
		warnf(a, "container %s has no kubectl; the kubeconfig is written but nothing there can use it — "+
			"add kubectl to the project's devcontainer.json, or use --tools kubectl for a generated one",
			t.container.Name)
	}
	return nil
}

// reportExpiry says when the token stops working, and warns if the cluster
// issued less than asked. That is the only place the operator learns it before
// kubectl says Unauthorized.
func reportExpiry(a *app, req kubetoken.Request, tok kubetoken.Token, now time.Time) {
	who := fmt.Sprintf("%s/%s on %s", req.Namespace, req.ServiceAccount, req.Context)
	if tok.Expiry.IsZero() {
		warnf(a, "token for %s minted; could not read when it expires", who)
		return
	}
	left := tok.Expiry.Sub(now).Round(time.Minute)
	warnf(a, "token for %s expires at %s (%s)", who, tok.Expiry.Local().Format("15:04"), left)
	if tok.Shortened(req.Duration, now) {
		warnf(a, "asked for %s, the cluster issued %s; its maximum is lower", req.Duration, left)
	}
}

// withEnv replaces any earlier entry of the same key. Appended last, so this
// command's flag beats a workspace setting.
func withEnv(environ []provider.EnvVar, v provider.EnvVar) []provider.EnvVar {
	out := make([]provider.EnvVar, 0, len(environ)+1)
	for _, e := range environ {
		if e.Key != v.Key {
			out = append(out, e)
		}
	}
	return append(out, v)
}

func indentStderr(s string) string {
	if s = strings.TrimSpace(s); s == "" {
		return ""
	}
	return "\n  " + strings.ReplaceAll(s, "\n", "\n  ")
}

func newContainerKubeClearCmd(a *app) *cobra.Command {
	var workspace string
	cmd := &cobra.Command{
		Use:   "kube-clear NAME",
		Short: "Remove the kubeconfig --kube-token or --kube-context wrote",
		Long: "Remove the kubeconfig --kube-token or --kube-context wrote into a container.\n\n" +
			"Sessions started with either flag lose cluster access on their next\n" +
			"kubectl call. A copied context's credential stays valid at the cluster;\n" +
			"this removes only the container's copy of it.",
		Args: exactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runContainerKubeClear(cmd.Context(), a, workspace, args[0])
		},
	}
	addWorkspaceFlag(cmd, &workspace)
	addContainerArg(cmd)
	return cmd
}

func runContainerKubeClear(ctx context.Context, a *app, workspace, name string) error {
	t, err := a.resolve(ctx, workspace, name)
	if err != nil {
		return err
	}
	defer t.release()
	if err := a.requireRunning(ctx, t); err != nil {
		return err
	}
	var stderr bytes.Buffer
	if err := t.provider.Exec(ctx, t.container, []string{"rm", "-rf", path.Dir(kubeconfigPath)},
		provider.ExecOpts{Stdout: io.Discard, Stderr: &stderr}); err != nil {
		return fmt.Errorf("removing the kubeconfig from container %s: %w%s",
			t.container.Name, err, indentStderr(stderr.String()))
	}
	a.record("kube-clear", t.workspace.Name, t.container.Name, nil)
	a.printf("removed the kubeconfig from %s\n", t.container.Name)
	return nil
}
