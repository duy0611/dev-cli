package cli

import (
	"errors"
	"io"
	"strings"

	"github.com/duy0611/dev-cli/internal/buzzcli"
	"github.com/duy0611/dev-cli/internal/model"
	"github.com/duy0611/dev-cli/internal/store"
	"github.com/duy0611/dev-cli/internal/xpath"
	"github.com/spf13/cobra"
)

func newWorkspaceCmd(a *app) *cobra.Command {
	cmd := &cobra.Command{
		Use:     "workspace",
		Aliases: []string{"ws"},
		Short:   "Group containers and the settings they launch with",
		Args:    noArgs(),
		RunE:    groupRunE,
	}
	cmd.AddCommand(
		newWorkspaceInitCmd(a),
		newWorkspaceUseCmd(a),
		newWorkspaceListCmd(a),
		newWorkspaceSetCmd(a),
		newWorkspaceUnsetCmd(a),
		newWorkspaceShowCmd(a),
		newWorkspaceSSHAgentCmd(a),
		newWorkspaceBuzzCmd(a),
		newWorkspaceRemoveCmd(a),
	)
	return cmd
}

func newWorkspaceRemoveCmd(a *app) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "remove NAME",
		Short: "Remove an empty workspace",
		Long: "Remove a workspace and its settings.\n\n" +
			"Refused while it still holds containers, running or not. Removing the\n" +
			"records would leave their containers on the engine with nothing left\n" +
			"that knows their names — remove them first.",
		Args: exactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runWorkspaceRemove(a, args[0])
		},
	}
	addWorkspaceArg(cmd)
	return cmd
}

func runWorkspaceRemove(a *app, name string) error {
	st, err := a.store()
	if err != nil {
		return err
	}
	if _, err := st.GetWorkspace(name); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return notFoundErrorf("no such workspace: %s", name)
		}
		return err
	}

	containers, err := st.ListContainers(name)
	if err != nil {
		return err
	}
	if len(containers) > 0 {
		names := make([]string, 0, len(containers))
		for _, c := range containers {
			names = append(names, c.Name)
		}
		return usageErrorf("workspace %s still holds %d container(s): %s",
			name, len(names), strings.Join(names, ", "))
	}
	// Worktrees too: their checkouts would be left on disk with no record.
	worktrees, err := st.ListWorktrees(name)
	if err != nil {
		return err
	}
	if len(worktrees) > 0 {
		names := make([]string, 0, len(worktrees))
		for _, w := range worktrees {
			names = append(names, w.Name)
		}
		return usageErrorf("workspace %s still holds %d worktree(s): %s; remove them with dev worktree remove",
			name, len(names), strings.Join(names, ", "))
	}

	if err := st.DeleteWorkspace(name); err != nil {
		return err
	}

	// Cleared too, or the next command reports a name the operator never typed.
	active, err := st.ActiveWorkspace()
	if err != nil {
		return err
	}
	if active == name {
		if err := st.ClearActiveWorkspace(); err != nil {
			return err
		}
		a.printf("workspace %s removed; no active workspace now\n", name)
		return nil
	}
	a.printf("workspace %s removed\n", name)
	return nil
}

func newWorkspaceInitCmd(a *app) *cobra.Command {
	var provider, from string
	var sshForward bool

	cmd := &cobra.Command{
		Use:   "init NAME",
		Short: "Create a workspace",
		Long: "Create a workspace.\n\n" +
			"--from copies another workspace's provider, ssh agent forwarding and\n" +
			"settings, so --provider is no longer required. --provider and\n" +
			"--ssh-forward given alongside it override what is copied. Settings are\n" +
			"copied as specs and never resolved; containers are not copied.",
		Args: exactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if from != "" {
				// A pointer, so an absent flag inherits the source's choice.
				var ssh *bool
				if cmd.Flags().Changed("ssh-forward") {
					ssh = &sshForward
				}
				return runWorkspaceInitFrom(a, args[0], from, provider, ssh)
			}
			return runWorkspaceInit(a, args[0], provider, sshForward)
		},
	}
	cmd.Flags().StringVar(&provider, "provider", "", "provider this workspace runs on (required unless --from)")
	cmd.Flags().StringVar(&from, "from", "", "workspace to copy the provider and settings from")
	cmd.Flags().BoolVar(&sshForward, "ssh-forward", false,
		"reach the host's ssh agent from containers, for the length of each command")
	_ = cmd.RegisterFlagCompletionFunc("provider", completeProviders)
	_ = cmd.RegisterFlagCompletionFunc("from", completeWorkspaces)
	return cmd
}

func runWorkspaceInit(a *app, name, provider string, sshForward bool) error {
	if err := xpath.ValidateName(name); err != nil {
		return usageError(err)
	}
	if provider == "" {
		return usageErrorf("--provider or --from is required")
	}

	st, err := a.store()
	if err != nil {
		return err
	}
	if err := providerExists(st, provider); err != nil {
		return err
	}

	err = st.CreateWorkspace(model.Workspace{
		Name:         name,
		ProviderName: provider,
		SSHForward:   sshForward,
	})
	if errors.Is(err, store.ErrExists) {
		return usageErrorf("workspace %s already exists", name)
	}
	if err != nil {
		return err
	}
	a.printf("workspace %s (provider %s)\n", name, provider)
	if sshForward {
		a.printf("ssh agent forwarding is on\n")
	}
	return activateIfNone(a, st, name)
}

// runWorkspaceInitFrom creates a workspace on from's provider, carrying its
// settings. The provider is shared, not copied, so there is one record per
// cluster.
func runWorkspaceInitFrom(a *app, name, from, provider string, sshForward *bool) error {
	if err := xpath.ValidateName(name); err != nil {
		return usageError(err)
	}

	st, err := a.store()
	if err != nil {
		return err
	}
	src, err := st.GetWorkspace(from)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return notFoundErrorf("no such workspace: %s", from)
		}
		return err
	}
	if provider == "" {
		provider = src.ProviderName
	}
	if err := providerExists(st, provider); err != nil {
		return err
	}
	ws := model.Workspace{Name: name, ProviderName: provider, SSHForward: src.SSHForward}
	if sshForward != nil {
		ws.SSHForward = *sshForward
	}

	n, err := st.CloneWorkspace(from, ws)
	switch {
	case errors.Is(err, store.ErrExists):
		return usageErrorf("workspace %s already exists", name)
	case errors.Is(err, store.ErrNotFound):
		// Removed between the read above and the copy.
		return notFoundErrorf("no such workspace: %s", from)
	case err != nil:
		return err
	}
	a.printf("workspace %s (provider %s), %d setting(s) copied from %s\n", name, provider, n, from)
	if ws.SSHForward {
		a.printf("ssh agent forwarding is on\n")
	}
	return activateIfNone(a, st, name)
}

// activateIfNone makes name active when none is, so a fresh install needs no
// `workspace use`.
func activateIfNone(a *app, st *store.Store, name string) error {
	active, err := st.ActiveWorkspace()
	if err != nil {
		return err
	}
	if active == "" {
		if err := st.SetActiveWorkspace(name); err != nil {
			return err
		}
		a.printf("active workspace is now %s\n", name)
	}
	return nil
}

func newWorkspaceUseCmd(a *app) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "use NAME",
		Short: "Set the active workspace",
		Args:  exactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			st, err := a.store()
			if err != nil {
				return err
			}
			if err := st.SetActiveWorkspace(args[0]); err != nil {
				if errors.Is(err, store.ErrNotFound) {
					return notFoundErrorf("no such workspace: %s", args[0])
				}
				return err
			}
			a.printf("active workspace is now %s\n", args[0])
			return nil
		},
	}
	addWorkspaceArg(cmd)
	return cmd
}

func newWorkspaceListCmd(a *app) *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List workspaces",
		Args:  noArgs(),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runWorkspaceList(a)
		},
	}
}

func runWorkspaceList(a *app) error {
	st, err := a.store()
	if err != nil {
		return err
	}
	workspaces, err := st.ListWorkspaces()
	if err != nil {
		return err
	}
	if len(workspaces) == 0 {
		a.printf("no workspaces; run: dev workspace init NAME --provider PROVIDER\n")
		return nil
	}
	active, err := st.ActiveWorkspace()
	if err != nil {
		return err
	}

	return a.table(func(w io.Writer) {
		header(w, "", "NAME", "PROVIDER", "CONTAINERS")
		for _, ws := range workspaces {
			containers, err := st.ListContainers(ws.Name)
			count := "?"
			if err == nil {
				count = itoa(len(containers))
			}
			marker := " "
			if ws.Name == active {
				marker = "*"
			}
			row(w, marker, ws.Name, ws.ProviderName, count)
		}
	})
}

func newWorkspaceSetCmd(a *app) *cobra.Command {
	var workspace string

	cmd := &cobra.Command{
		Use:   "set KEY SPEC",
		Short: "Set one environment value for a workspace's containers",
		Long: "Set one environment value for a workspace's containers.\n\n" +
			"SPEC says where the value comes from, and is never the value itself:\n\n" +
			"  literal:https://example.invalid   used as written\n" +
			"  keychain:SERVICE                  read from the macOS Keychain\n" +
			"  keyring:SERVICE                   read from the freedesktop Secret Service\n" +
			"  keyring:K=V[,K=V...]              match several attributes\n" +
			"  op://vault/item/field             read with the 1Password CLI\n",
		Args: exactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runWorkspaceSet(a, workspace, args[0], args[1])
		},
	}
	addWorkspaceFlag(cmd, &workspace)
	return cmd
}

func runWorkspaceSet(a *app, workspace, key, spec string) error {
	if err := xpath.ValidateEnvKey(key); err != nil {
		return usageError(err)
	}
	if strings.TrimSpace(spec) == "" {
		return usageErrorf("empty spec for %s", key)
	}

	name, err := a.workspaceName(workspace)
	if err != nil {
		return err
	}
	st, err := a.store()
	if err != nil {
		return err
	}
	if err := st.SetSetting(name, key, spec); err != nil {
		return err
	}
	a.printf("%s set on workspace %s\n", key, name)
	return nil
}

func newWorkspaceUnsetCmd(a *app) *cobra.Command {
	var workspace string

	cmd := &cobra.Command{
		Use:   "unset KEY",
		Short: "Remove one setting from a workspace",
		Args:  exactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			name, err := a.workspaceName(workspace)
			if err != nil {
				return err
			}
			st, err := a.store()
			if err != nil {
				return err
			}
			if err := st.UnsetSetting(name, args[0]); err != nil {
				if errors.Is(err, store.ErrNotFound) {
					return notFoundErrorf("workspace %s has no setting %s", name, args[0])
				}
				return err
			}
			a.printf("%s removed from workspace %s\n", args[0], name)
			return nil
		},
	}
	addWorkspaceFlag(cmd, &workspace)
	return cmd
}

func newWorkspaceSSHAgentCmd(a *app) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "ssh-agent on|off NAME",
		Short: "Turn ssh agent forwarding on or off for a workspace",
		Long: "Turn ssh agent forwarding on or off for a workspace.\n\n" +
			"This sets the workspace's default for every command run in it.\n" +
			"A single command still overrides it with --ssh-agent or\n" +
			"--no-ssh-agent. Guarded containers are never forwarded an agent,\n" +
			"whatever the workspace says.",
		Args: exactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runWorkspaceSSHAgent(a, args[0], args[1])
		},
	}
	addSSHAgentArg(cmd)
	return cmd
}

func runWorkspaceSSHAgent(a *app, state, name string) error {
	var on bool
	switch state {
	case "on":
		on = true
	case "off":
		on = false
	default:
		return usageErrorf("ssh-agent expects on or off, got %q", state)
	}

	st, err := a.store()
	if err != nil {
		return err
	}
	if err := st.SetSSHForward(name, on); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return notFoundErrorf("no such workspace: %s", name)
		}
		return err
	}
	a.printf("ssh agent forwarding is %s for workspace %s\n", onOff(on), name)
	return nil
}

func newWorkspaceShowCmd(a *app) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "show NAME",
		Short: "Show a workspace's settings",
		Long: "Show a workspace's settings.\n\n" +
			"Names the workspace outright rather than defaulting to the active one:\n" +
			"this is the command an operator reads before trusting what a container\n" +
			"will launch with, and it should not depend on a pointer set elsewhere.\n\n" +
			"Prints the specs, never the resolved values: a secret that reaches a\n" +
			"terminal reaches the scrollback and the shell history with it.",
		Args: exactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runWorkspaceShow(a, args[0])
		},
	}
	addWorkspaceArg(cmd)
	return cmd
}

func runWorkspaceShow(a *app, name string) error {
	st, err := a.store()
	if err != nil {
		return err
	}
	ws, err := st.GetWorkspace(name)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return notFoundErrorf("no such workspace: %s", name)
		}
		return err
	}
	settings, err := st.ListSettings(name)
	if err != nil {
		return err
	}

	a.printf("workspace %s\n", ws.Name)
	a.printf("provider  %s\n", ws.ProviderName)
	// Printed unconditionally: this command says what a container launches
	// with.
	a.printf("ssh agent %s\n", onOff(ws.SSHForward))
	for _, arch := range buzzcli.Arches {
		if f := ws.BuzzBinary(arch); f != "" {
			a.printf("buzz %-5s %s\n", arch, f)
		}
	}
	if len(settings) == 0 {
		a.printf("settings  none\n")
		return nil
	}
	a.printf("settings\n")
	return a.table(func(w io.Writer) {
		for _, s := range settings {
			row(w, "  "+s.Key, s.Spec)
		}
	})
}

// addWorkspaceFlag installs the --workspace override on workspace- and
// container-scoped commands.
func addWorkspaceFlag(cmd *cobra.Command, target *string) {
	cmd.Flags().StringVar(target, "workspace", "", "workspace to act on (default: the active one)")
	_ = cmd.RegisterFlagCompletionFunc("workspace", completeWorkspaces)
}
