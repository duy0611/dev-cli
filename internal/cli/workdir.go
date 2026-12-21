package cli

import (
	"context"
	"errors"
	"path"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/duy0611/dev-cli/internal/gitwt"
	"github.com/duy0611/dev-cli/internal/model"
	"github.com/duy0611/dev-cli/internal/provider"
	"github.com/duy0611/dev-cli/internal/xpath"
)

// containerDir maps a host directory to the value for ExecOpts.Dir. It is
// absolute for the local provider; for k8s it is relative to the workspace
// folder, which only that provider knows.
func containerDir(c model.Container, kind model.ProviderKind, hostPath string) (string, error) {
	if c.SourceKind == model.SourceNone {
		return "", usageErrorf("container %s has no folder; --workdir needs one", c.Name)
	}
	resolved, err := xpath.Resolve(hostPath)
	if err != nil {
		return "", usageErrorf("--workdir: %w", err)
	}

	type entry struct{ extent, container string }
	container, extent := primaryPath(c)
	if kind == model.KindK8s {
		container, extent = "", c.Source
	}
	entries := []entry{{extent, container}}
	for _, f := range c.Folders {
		entries = append(entries, entry{f.HostPath, f.ContainerPath})
	}

	for _, e := range entries {
		rel, err := filepath.Rel(e.extent, resolved)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			continue
		}
		if kind == model.KindK8s {
			return filepath.ToSlash(rel), nil
		}
		return path.Join(e.container, filepath.ToSlash(rel)), nil
	}

	hosts := make([]string, len(entries))
	for i, e := range entries {
		hosts[i] = e.extent
	}
	return "", usageErrorf("--workdir %s is in none of %s's folders: %s", resolved, c.Name, strings.Join(hosts, ", "))
}

func addWorkdirFlag(cmd *cobra.Command, dir *string) {
	cmd.Flags().StringVar(dir, "workdir", "",
		"run in this host directory's place in the container (default: the workspace folder)")
	_ = cmd.RegisterFlagCompletionFunc("workdir", completeDirectories)
}

// workdirFor is the Dir of the command's own exec, "" without the flag.
func (a *app) workdirFor(t *target, flag string) (string, error) {
	if flag == "" {
		return "", nil
	}
	kind, err := a.providerKind(t.workspace.Name)
	if err != nil {
		return "", err
	}
	return containerDir(t.container, kind, flag)
}

// trustWorkdir trusts the checkout hostPath is in, which may be a worktree
// made after the container started. A directory outside any repository is
// left alone.
func trustWorkdir(ctx context.Context, p provider.Provider, c model.Container, kind model.ProviderKind, hostPath string) error {
	if hostPath == "" || kind == model.KindK8s || (c.Mode != model.ModeGuarded && c.Mode != model.ModeUnprotected) {
		return nil
	}
	resolved, err := xpath.Resolve(hostPath)
	if err != nil {
		return usageErrorf("--workdir: %w", err)
	}
	top, err := gitwt.Toplevel(ctx, resolved)
	if errors.Is(err, gitwt.ErrNotRepo) || errors.Is(err, gitwt.ErrNoWorkTree) {
		return nil
	}
	if err != nil {
		return err
	}
	// A checkout root above every folder has no place in the container to trust.
	dir, err := containerDir(c, kind, top)
	if err != nil {
		return nil
	}
	return trustDirs(ctx, p, c, []string{dir})
}

// trustWorkdir trusts flag's checkout in t's container, if flag is set.
func (a *app) trustWorkdir(ctx context.Context, t *target, flag string) error {
	if flag == "" {
		return nil
	}
	kind, err := a.providerKind(t.workspace.Name)
	if err != nil {
		return err
	}
	return trustWorkdir(ctx, t.provider, t.container, kind, flag)
}
