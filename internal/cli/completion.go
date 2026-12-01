package cli

import (
	"github.com/duy0611/dev-cli/internal/agent"
	"github.com/duy0611/dev-cli/internal/model"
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

// completeFromStore runs f against the existing database, which OpenExisting
// opens read-only and without migrating. Every failure becomes "no
// candidates": the shell can act on nothing else, and a provider must not
// print.
func completeFromStore(f func(*store.Store) ([]string, error)) ([]string, cobra.ShellCompDirective) {
	st, err := store.OpenExisting()
	if err != nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	defer func() { _ = st.Close() }()

	names, err := f(st)
	if err != nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	return names, cobra.ShellCompDirectiveNoFileComp
}

// completeScoped completes names of stored objects, scoped to the command's
// --workspace. useActive follows the command's own default: containers and
// worktrees fall back to the active workspace and then to every workspace, so
// TAB stays useful before `dev workspace use`; audit reads across every
// workspace unless --workspace is typed, so it must not be narrowed here.
func completeScoped[T any](cmd *cobra.Command, list func(*store.Store, string) ([]T, error),
	name func(T) string, useActive bool) ([]string, cobra.ShellCompDirective) {
	return completeFromStore(func(st *store.Store) ([]string, error) {
		workspace := completionWorkspace(cmd)
		if workspace == "" && useActive {
			workspace, _ = st.ActiveWorkspace()
		}
		items, err := list(st, workspace)
		if err != nil {
			return nil, err
		}
		return uniqueNames(items, name), nil
	})
}

// uniqueNames renders each item's name once: the same name can exist in two
// workspaces.
func uniqueNames[T any](items []T, name func(T) string) []string {
	seen := make(map[string]struct{}, len(items))
	names := make([]string, 0, len(items))
	for _, item := range items {
		n := name(item)
		if _, ok := seen[n]; ok {
			continue
		}
		seen[n] = struct{}{}
		names = append(names, n)
	}
	return names
}

// completeWorkspaces lists every workspace.
func completeWorkspaces(_ *cobra.Command, _ []string, _ string) ([]string, cobra.ShellCompDirective) {
	return completeFromStore(func(st *store.Store) ([]string, error) {
		list, err := st.ListWorkspaces()
		if err != nil {
			return nil, err
		}
		return uniqueNames(list, func(w model.Workspace) string { return w.Name }), nil
	})
}

// completeContainers lists the containers the command can act on, scoped the
// way that command scopes its own lookups.
func completeContainers(cmd *cobra.Command, _ []string, _ string) ([]string, cobra.ShellCompDirective) {
	return completeScoped(cmd, (*store.Store).ListContainers,
		func(c model.Container) string { return c.Name }, true)
}

// completeAuditContainers lists every workspace's containers unless
// --workspace was typed: audit is the view across everything and must not be
// narrowed by the active workspace.
func completeAuditContainers(cmd *cobra.Command, _ []string, _ string) ([]string, cobra.ShellCompDirective) {
	return completeScoped(cmd, (*store.Store).ListContainers,
		func(c model.Container) string { return c.Name }, false)
}

// completeWorktrees lists the worktrees the command can act on, scoped the way
// containers are.
func completeWorktrees(cmd *cobra.Command, _ []string, _ string) ([]string, cobra.ShellCompDirective) {
	return completeScoped(cmd, (*store.Store).ListWorktrees,
		func(w model.Worktree) string { return w.Name }, true)
}

// completeProviders lists every configured provider.
func completeProviders(_ *cobra.Command, _ []string, _ string) ([]string, cobra.ShellCompDirective) {
	return completeFromStore(func(st *store.Store) ([]string, error) {
		list, err := st.ListProviders()
		if err != nil {
			return nil, err
		}
		return uniqueNames(list, func(p model.Provider) string { return p.Name }), nil
	})
}

// completeAgents lists the coding agents this build knows.
func completeAgents(_ *cobra.Command, _ []string, _ string) ([]string, cobra.ShellCompDirective) {
	return agent.IDs(), cobra.ShellCompDirectiveNoFileComp
}

// completePromptAgents lists the agents that can start with a message, for
// `diff complete --agent`: the others would be refused after TAB.
func completePromptAgents(_ *cobra.Command, _ []string, _ string) ([]string, cobra.ShellCompDirective) {
	return agent.PromptIDs(), cobra.ShellCompDirectiveNoFileComp
}

// completeTeamTools lists the tools a team tier can be saved for.
func completeTeamTools(_ *cobra.Command, _ []string, _ string) ([]string, cobra.ShellCompDirective) {
	return teamTools, cobra.ShellCompDirectiveNoFileComp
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
