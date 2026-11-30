package cli

import (
	"github.com/duy0611/dev-cli/internal/agent"
	"github.com/duy0611/dev-cli/internal/store"
	"github.com/spf13/cobra"
)

// Completion answers the shell's `dev __complete ...` probes, which run on
// every TAB. The providers therefore read the database directly and read-only,
// never through app.store — that would create the state directory and migrate —
// and never through the resolvers, which build providers and write
// configuration. They return names and a directive and print nothing: a
// warning on stdout is read as a candidate.

// completeArgAt answers for the positional at index only. The shell passes the
// arguments already typed, so a second name is completed with one argument
// present, and nothing is offered past the last named argument (not even the
// contents of the current directory).
func completeArgAt(index int, f cobra.CompletionFunc) cobra.CompletionFunc {
	return func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
		if len(args) != index {
			return nil, cobra.ShellCompDirectiveNoFileComp
		}
		return f(cmd, args, toComplete)
	}
}

// addWorkspaceArg completes a command's first positional with workspace names.
func addWorkspaceArg(cmd *cobra.Command) {
	cmd.ValidArgsFunction = completeArgAt(0, completeWorkspaces)
}

// addContainerArg completes a command's first positional with container names.
func addContainerArg(cmd *cobra.Command) {
	cmd.ValidArgsFunction = completeArgAt(0, completeContainers)
}

// addWorktreeArg completes a command's first positional with worktree names.
func addWorktreeArg(cmd *cobra.Command) {
	cmd.ValidArgsFunction = completeArgAt(0, completeWorktrees)
}

// addProviderArg completes a command's first positional with provider names.
func addProviderArg(cmd *cobra.Command) {
	cmd.ValidArgsFunction = completeArgAt(0, completeProviders)
}

// completeWorkspaces lists every workspace.
func completeWorkspaces(_ *cobra.Command, _ []string, _ string) ([]string, cobra.ShellCompDirective) {
	st, err := completionStore()
	if err != nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	defer closeCompletionStore(st)

	list, err := st.ListWorkspaces()
	if err != nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	names := make([]string, 0, len(list))
	for _, w := range list {
		names = append(names, w.Name)
	}
	return names, cobra.ShellCompDirectiveNoFileComp
}

// completeContainers lists the containers the command can act on: those in its
// --workspace, else those in the active workspace, else every workspace's. The
// last fallback keeps TAB useful before `dev workspace use`, where the command
// itself would refuse to guess.
func completeContainers(cmd *cobra.Command, _ []string, _ string) ([]string, cobra.ShellCompDirective) {
	st, err := completionStore()
	if err != nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	defer closeCompletionStore(st)

	workspace := completionWorkspace(cmd)
	if workspace == "" {
		if active, err := st.ActiveWorkspace(); err == nil {
			workspace = active
		}
	}
	list, err := st.ListContainers(workspace)
	if err != nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	seen := make(map[string]bool, len(list))
	names := make([]string, 0, len(list))
	for _, c := range list {
		if seen[c.Name] {
			continue
		}
		seen[c.Name] = true
		names = append(names, c.Name)
	}
	return names, cobra.ShellCompDirectiveNoFileComp
}

// completeWorktrees lists the worktrees the command can act on, scoped the way
// containers are.
func completeWorktrees(cmd *cobra.Command, _ []string, _ string) ([]string, cobra.ShellCompDirective) {
	st, err := completionStore()
	if err != nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	defer closeCompletionStore(st)

	workspace := completionWorkspace(cmd)
	if workspace == "" {
		if active, err := st.ActiveWorkspace(); err == nil {
			workspace = active
		}
	}
	list, err := st.ListWorktrees(workspace)
	if err != nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	seen := make(map[string]bool, len(list))
	names := make([]string, 0, len(list))
	for _, w := range list {
		if seen[w.Name] {
			continue
		}
		seen[w.Name] = true
		names = append(names, w.Name)
	}
	return names, cobra.ShellCompDirectiveNoFileComp
}

// completeProviders lists every configured provider.
func completeProviders(_ *cobra.Command, _ []string, _ string) ([]string, cobra.ShellCompDirective) {
	st, err := completionStore()
	if err != nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	defer closeCompletionStore(st)

	list, err := st.ListProviders()
	if err != nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	names := make([]string, 0, len(list))
	for _, p := range list {
		names = append(names, p.Name)
	}
	return names, cobra.ShellCompDirectiveNoFileComp
}

// completeAgents lists the coding agents this build knows.
func completeAgents(_ *cobra.Command, _ []string, _ string) ([]string, cobra.ShellCompDirective) {
	return agent.IDs(), cobra.ShellCompDirectiveNoFileComp
}

// completeTeamTools lists the tools a team tier can be saved for.
func completeTeamTools(_ *cobra.Command, _ []string, _ string) ([]string, cobra.ShellCompDirective) {
	return append([]string(nil), teamTools...), cobra.ShellCompDirectiveNoFileComp
}

// completeDirectories leaves directory names to the shell, for a flag that
// names a host folder.
func completeDirectories(_ *cobra.Command, _ []string, _ string) ([]string, cobra.ShellCompDirective) {
	return nil, cobra.ShellCompDirectiveFilterDirs
}

// addSSHAgentArg completes `workspace ssh-agent on|off NAME`: the state first,
// then the workspace.
func addSSHAgentArg(cmd *cobra.Command) {
	cmd.ValidArgsFunction = func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
		switch len(args) {
		case 0:
			return []string{"on", "off"}, cobra.ShellCompDirectiveNoFileComp
		case 1:
			return completeWorkspaces(cmd, nil, toComplete)
		default:
			return nil, cobra.ShellCompDirectiveNoFileComp
		}
	}
}

// completionWorkspace is the workspace the command's --workspace flag names, or
// "" when it was not given or the command has no such flag.
func completionWorkspace(cmd *cobra.Command) string {
	if cmd.Flags().Lookup("workspace") == nil {
		return ""
	}
	workspace, err := cmd.Flags().GetString("workspace")
	if err != nil {
		return ""
	}
	return workspace
}

// completionStore opens the database only when it already exists: TAB on a
// fresh machine must not leave ~/.local/state/dev behind.
func completionStore() (*store.Store, error) {
	return store.OpenExisting()
}

// closeCompletionStore ends the read. Its error has nothing the shell can act
// on, and a provider must not print.
func closeCompletionStore(st *store.Store) {
	_ = st.Close()
}
