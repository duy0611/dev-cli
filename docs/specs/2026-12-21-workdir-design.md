# Working directory for agents, shells and exec

Status: accepted

## Problem

`start-agent`, `shell` and `exec` always run in the container's workspace
folder, the primary. One container can hold several worktrees — as extra
`--folder`s — and an agent per worktree is the point of that setup: one
container per worktree pays a cold start for each. Today every agent starts in
the primary, and the operator has to tell it to `cd`, which not every agent
honours and `exec` cannot.

## Goal

`--workdir PATH` on `start-agent`, `start-agent-team`, `shell` and `exec` runs
the command in the directory inside the container that corresponds to PATH on
the host. Without the flag, nothing changes.

```
dev container start-agent box --workdir ~/wt/fix-header
dev container exec box --workdir ~/wt/fix-header -- make test
```

Non-goals: a default taken from the current directory (a named-container
command does not depend on where it is run); in-container paths as input;
changing Herdr's default agent name (`--agent-name` already covers several
agents in one container).

## Approaches

| Approach | Verdict |
|---|---|
| Wrap the command: `sh -c 'cd "$1" && shift && exec "$@"' sh DIR ARGV…` through the existing exec path | **chosen** |
| `docker exec -w` instead of `devcontainer exec` | loses `remoteUser`, `remoteEnv` and the user-env probe; no docker on k8s |
| Override `workspaceFolder` per run | changes how the devcontainer CLI identifies the container |
| Ask the agent to `cd` | agent-specific, and no help to `exec` |

The devcontainer CLI's `exec` has no working-directory flag, hence the wrap. DIR
is an argument, not shell text, so no path can inject shell; `exec` replaces the
shell, so signals and the TTY reach the command as they do today. The k8s
provider already runs `cd <dir> && …` and takes the directory instead of always
the workspace folder.

## Design

**Translation (in `internal/cli`).** PATH is resolved to its physical path
(invariant 2), relative to the current directory, and must be an existing
directory on the host. It is matched against the container's folders by longest
prefix: the primary's extent and container path from `primaryPath`, and each
extra folder's `HostPath` → `ContainerPath`. The in-container directory is the
matched container path joined with the remainder. This covers a worktree at its
own path, a folder at `/workspaces/<basename>`, and an isolated container's
volumes. Mounting a parent of worktrees as one folder translates correctly but
is not a working setup: git fails in those worktrees, and guarded mode does not
guard their `.git` files. Several worktrees of one repository in one guarded or
unprotected container are a known limit, fixed separately.

**Refusals, exit 2 (invariant 7):** PATH not an existing directory; PATH inside
no folder of the container, naming the folders; a folderless container.

**Provider seam.** `provider.ExecOpts` gains `Dir`, the in-container directory;
empty means the workspace folder, as today. Local wraps argv as above only when
`Dir` is set. On k8s (experimental, one folder) the workspace folder is known
only from the provider's merged configuration, so the primary's in-container
root there is the provider's `WorkspaceFolder`; how the cli hands over the
relative part is the builder's call.

**A directory missing in the container** — an isolated copy made before the
worktree existed on the host — fails at `cd` with a non-zero exit. A message that
names the directory and the container is the builder's call; no host-side probe
beforehand.

**Commands.** `start-agent` and `start-agent-team` pass it through
`launchOpts` to `launchAgent`'s exec only — not to the presence check, config
steps or relay. `shell` and `exec` pass it to their one exec. `acp` is left out:
it is experimental and editor-driven.

**Audit.** The run record gains `workdir` (the in-container path) when set.

**Surface.** Flag completion offers directories. `docs/USAGE.md` documents the
flag under each command and in the worktree section, and notes that Claude keys
history and memory by directory, so `--continue` in a worktree resumes that
worktree's sessions, not the primary's.

## Tests

Stub `devcontainer` on a temporary `PATH`, asserting the wrapped argv with
`Dir` set and the unchanged argv without it; translation table tests for the
primary (guarded git root, worktree, isolated), extra folders, a nested
directory, longest-prefix choice and each refusal; the k8s harness for its
`cd`.
