package cli

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/duy0611/dev-cli/internal/agent"
	"github.com/duy0611/dev-cli/internal/herdr"
	"github.com/duy0611/dev-cli/internal/model"
	"github.com/duy0611/dev-cli/internal/provider"
	"github.com/spf13/cobra"
	"golang.org/x/term"
)

func newContainerStartAgentCmd(a *app) *cobra.Command {
	var (
		workspace string
		agentID   string
		agentName string
		kube      kubeFlags
		sshAgent  sshAgentFlags
		workdir   string
	)

	cmd := &cobra.Command{
		Use:   "start-agent NAME [-- ARGS...]",
		Short: "Run a coding agent inside a container",
		Long: "Run a coding agent inside a container, starting it first if needed.\n\n" +
			"The agent has to be installed in the image already. This tool does not\n" +
			"edit a project's devcontainer.json, so installing one means adding it\n" +
			"there and rebuilding.",
		Args:                  nameArgs(&kube, true),
		DisableFlagsInUseLine: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			var extra []string
			if dash := cmd.ArgsLenAtDash(); dash >= 0 {
				extra = args[dash:]
			}
			sshOverride, err := sshAgent.override()
			if err != nil {
				return err
			}
			return runContainerStartAgent(cmd.Context(), a, workspace, args[0], agentID, agentName, extra, kube, sshOverride, workdir)
		},
	}
	addWorkspaceFlag(cmd, &workspace)
	addKubeFlags(cmd, &kube)
	addSSHAgentFlags(cmd, &sshAgent)
	addWorkdirFlag(cmd, &workdir)
	cmd.Flags().StringVar(&agentID, "agent", "claude",
		"which agent to run ("+strings.Join(agent.IDs(), ", ")+")")
	cmd.Flags().StringVar(&agentName, "agent-name", "",
		"the agent's name in Herdr (default: the container name)")
	addContainerArg(cmd)
	_ = cmd.RegisterFlagCompletionFunc("agent", completeAgents)
	return cmd
}

func runContainerStartAgent(ctx context.Context, a *app, workspace, name, agentID, agentName string,
	extra []string, kube kubeFlags, sshOverride *bool, workdir string) error {
	ag, err := agent.Lookup(agentID)
	if err != nil {
		return usageError(err)
	}
	herdrName, err := herdrAgentName(name, agentName)
	if err != nil {
		return err
	}

	t, err := a.resolve(ctx, workspace, name)
	if err != nil {
		return err
	}
	defer t.release()
	if err := t.requireOverride(a); err != nil {
		return err
	}
	dir, err := a.workdirFor(t, workdir)
	if err != nil {
		return err
	}

	return a.launchAgent(ctx, t, ag, ag.Command(extra), launchOpts{
		dir:         dir,
		workdirHost: workdir,
		herdrName:   herdrName,
		kube:        kube,
		sshOverride: sshOverride,
		event:       "start-agent",
	})
}

// launchOpts are what the commands that run an agent in a container pass to
// launchAgent.
type launchOpts struct {
	// dir is the agent's working directory, for its own exec only.
	dir string
	// workdirHost is the --workdir flag's value, whose checkout is trusted
	// just before the agent starts.
	workdirHost string
	herdrName   string
	kube        kubeFlags
	sshOverride *bool
	// env reaches the agent's own process and nothing else: not Up, not a
	// rebuild, not the container's config steps.
	env []provider.EnvVar
	// event is the audit event recorded around the run.
	event string
	// auditArgv replaces argv in the audit record when set; the exec still runs
	// argv. For an argument too large or too sensitive to keep in the log.
	auditArgv []string
	// onStart runs once every check has passed, immediately before the agent
	// starts; an error aborts the launch.
	onStart func() error
	// stdin and stdout, when set, replace the terminal: the agent runs without
	// a TTY and speaks over them.
	stdin  io.Reader
	stdout io.Writer
	// binary, when set, is the executable the presence check looks for instead
	// of the agent's own, and a missing one is an error with no rebuild offer.
	binary string
}

// launchAgent brings t's container up to the point of running argv as an
// agent: up, owed agent config, presence check, kube token, ssh relay, Herdr
// naming, guarded run, audit.
func (a *app) launchAgent(ctx context.Context, t *target, ag agent.Agent, argv []string, o launchOpts) error {
	environ, err := a.containerEnv(ctx, t.container)
	if err != nil {
		return err
	}

	// Asked before Up, so a host-side failure starts no container. Minted
	// later, so the token does not age through an image pull.
	access, err := askKube(ctx, o.kube)
	if err != nil {
		return err
	}

	status, err := t.provider.Status(ctx, t.container)
	if err != nil {
		return err
	}
	if status != model.StatusRunning {
		if err := requireFolders(t.container); err != nil {
			return err
		}
		// Up on an absent container creates it, which must carry the buzz CLI
		// the workspace names.
		if status == model.StatusAbsent {
			if err := t.gitGuard.requireBuzz(); err != nil {
				return err
			}
		}
		if err := t.provider.Up(ctx, t.container, environ); err != nil {
			return err
		}
	}

	if t.container.AgentConfigPending {
		spec, err := loadAgentConfig(t.container)
		if err != nil {
			return err
		}
		if err := a.applyAgentConfig(ctx, t.provider, t.container, environ, spec); err != nil {
			return err
		}
	}

	if o.binary != "" {
		if !binaryInstalled(ctx, t, o.binary) {
			return fmt.Errorf("%s is not installed in %s's image; add it to %s and rebuild",
				o.binary, t.container.Name, t.container.ConfigPath)
		}
	} else if err := a.ensureAgentPresent(ctx, t, ag, environ); err != nil {
		return err
	}

	// After ensureAgentPresent, which may rebuild and discard a written
	// kubeconfig.
	environ, err = a.applyKube(ctx, t, access, environ)
	if err != nil {
		return err
	}

	// After the container is up: the relay runs inside it, and a rebuild would
	// stop it.
	environ, stopAgent, err := a.forwardAgent(ctx, t, o.sshOverride, environ)
	if err != nil {
		return err
	}
	defer stopAgent()

	// Herdr reads the pane's process on the host and cannot see variables set
	// only in the container.
	if err := os.Setenv("HERDR_AGENT", ag.ID); err != nil {
		return err
	}
	defer herdr.NameAgent(ctx, o.herdrName)()

	if err := a.trustWorkdir(ctx, t, o.workdirHost); err != nil {
		return err
	}

	if o.onStart != nil {
		if err := o.onStart(); err != nil {
			return err
		}
	}

	started := time.Now()
	// Cloned: appending to environ here would write into the slice Up and the
	// config steps already hold.
	execEnv := make([]provider.EnvVar, 0, len(environ)+len(o.env))
	execEnv = append(execEnv, environ...)
	execEnv = append(execEnv, o.env...)
	err = a.guardedRun(ctx, t, func() error {
		opts := provider.ExecOpts{
			Env:    execEnv,
			TTY:    true,
			Stdin:  os.Stdin,
			Stdout: os.Stdout,
			Stderr: os.Stderr,
		}
		opts.Dir = o.dir
		if o.stdout != nil {
			opts.TTY, opts.Stdin, opts.Stdout = false, o.stdin, o.stdout
		}
		return t.provider.Exec(ctx, t.container, argv, opts)
	})
	recorded := argv
	if o.auditArgv != nil {
		recorded = o.auditArgv
	}
	fields := map[string]any{
		"agent":        ag.ID,
		"argv":         recorded,
		"ssh_agent":    agentForwarded(t, o.sshOverride),
		"kube_token":   access.tokenUsed(),
		"kube_context": access.contextUsed(),
	}
	if o.dir != "" {
		fields["workdir"] = o.dir
	}
	a.recordRun(o.event, t, started, fields, err)
	return err
}

// herdrAgentName is the name given with --agent-name, or one derived from the
// container. A derived name that cannot fit leaves the agent unnamed; a given
// one Herdr would refuse is an error.
func herdrAgentName(container, flag string) (string, error) {
	if flag == "" {
		return herdr.AgentName(container), nil
	}
	if !herdr.ValidAgentName(flag) {
		return "", usageErrorf("--agent-name %q: want a lowercase letter, then up to 31 of a-z, 0-9, _ and -", flag)
	}
	return flag, nil
}

// ensureAgentPresent checks the image actually has the agent, offering one
// rebuild if it does not.
func (a *app) ensureAgentPresent(ctx context.Context, t *target, ag agent.Agent, environ []provider.EnvVar) error {
	if agentInstalled(ctx, t, ag) {
		return nil
	}

	a.printf("agent %q is not installed in %s's image.\n", ag.ID, t.container.Name)
	if !confirm(os.Stdin, a.out, "rebuild the container and look again?") {
		// The fix lives in the project's devcontainer.json, not with this tool.
		return fmt.Errorf("add %s to %s and rebuild", ag.Binary, t.container.ConfigPath)
	}

	if err := t.provider.Rebuild(ctx, t.container, environ, provider.RebuildOpts{}); err != nil {
		return err
	}
	if err := trustMountedRepository(ctx, t.provider, t.container); err != nil {
		return err
	}
	trustGitHub(ctx, a, t.provider, t.container)
	if !agentInstalled(ctx, t, ag) {
		return fmt.Errorf("%s is still missing after the rebuild; add it to %s",
			ag.Binary, t.container.ConfigPath)
	}
	return nil
}

// agentInstalled reports whether the binary is on PATH inside the container.
// Uses `command -v`, since many images ship no which(1).
func agentInstalled(ctx context.Context, t *target, ag agent.Agent) bool {
	err := t.provider.Exec(ctx, t.container,
		[]string{"sh", "-c", "command -v " + ag.Binary},
		provider.ExecOpts{Stdout: io.Discard, Stderr: io.Discard})
	return err == nil
}

// binaryInstalled is agentInstalled for an arbitrary name, passed as an
// argument so a command given after -- cannot inject shell.
func binaryInstalled(ctx context.Context, t *target, binary string) bool {
	err := t.provider.Exec(ctx, t.container,
		[]string{"sh", "-c", `command -v "$1"`, "sh", binary},
		provider.ExecOpts{Stdout: io.Discard, Stderr: io.Discard})
	return err == nil
}

// confirm asks a yes/no question, and answers no without asking when stdin is
// not a terminal.
func confirm(in *os.File, out io.Writer, question string) bool {
	if !isTerminal(in) {
		return false
	}
	fmt.Fprintf(out, "%s [y/N] ", question)

	line, err := bufio.NewReader(in).ReadString('\n')
	if err != nil {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(line)) {
	case "y", "yes":
		return true
	default:
		return false
	}
}

// isTerminal reports whether f is an interactive terminal. It is not a
// ModeCharDevice check, since /dev/null is a character device too.
func isTerminal(f *os.File) bool {
	return term.IsTerminal(int(f.Fd()))
}
