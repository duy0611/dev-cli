# Worktree create defaults

Status: accepted

## Problem

Making a worktree and a container on it takes the name four times:

```
dev worktree create fix-header --branch fix-header --path ~/wt/fix-header
cd ~/wt/fix-header && dev container create fix-header
```

The branch repeats the name, the path repeats it again, and the container
command repeats it once more, with a `cd` in between so that `create` finds the
checkout. Most of this input has one obvious answer. The operator still has to
type it, and a mistyped path or branch is only caught later.

## Design

Four changes to `dev worktree create` and `dev container create`.

1. **`--branch` defaults to NAME.** A branch NAME cannot express, such as
   `feat/x`, still takes `--branch`. The existing rule holds: `--base` is refused
   when the branch already exists.

2. **`--path` defaults to a directory dev can name.** The default is
   `$DEV_WORKTREE_ROOT/NAME` when that variable is set. Otherwise it is
   `<state dir>/worktrees/<workspace>/NAME`, where the state dir is `$DEV_STATE`
   or `~/.local/state/dev`. `DEV_WORKTREE_ROOT` must be absolute: a relative
   value, or a literal `~` dev has not expanded, is a usage error. `--path`
   overrides either. A relative `--path` is resolved against the current
   directory. A path that already exists is refused, so a default never writes
   over anything.

3. **`container create` finds the checkout by name.** With neither `--folder`
   nor `--no-folder`, `dev container create NAME` uses the path of the worktree
   record NAME in the workspace, when one exists, and prints
   `using <path> (worktree NAME)`. Otherwise it uses the current directory. If
   the record exists but its checkout is gone, `create` fails and names the
   worktree; the fix is `dev worktree remove NAME` or `--folder`. An explicit
   `--folder` always wins, and `--no-folder` never looks up a worktree.

4. **Output points at the next step.** `worktree create` ends with
   `run a container on it: dev container create NAME`, with no `cd`, since the
   container no longer depends on the working directory. `worktree list` with no
   rows prints `no worktrees; run: dev worktree create NAME`.

The typical flow becomes three commands with one name:

```
dev worktree create fix-header
dev container create fix-header --generate
dev container start-agent fix-header
```

## Why the path default is in the state directory

The original design of worktree containers,
[2026-09-21-git-worktree-containers.md](2026-09-21-git-worktree-containers.md),
declined a `--path` default. A default would have to invent a directory beside
the repository or under `DEV_STATE`, and either puts directories on the
operator's disk in a place they did not choose. That design named
`DEV_STATE/worktrees/` as the place a default would go if one was wanted. This
spec takes that place.

The state directory is still a directory `dev` owns, so the default is not a
surprise. Two details follow from that:

- In the state-dir fallback, the workspace is a path segment, because names are
  unique per workspace, not globally. Two workspaces can each have a
  `fix-header`, and the segment keeps their checkouts apart. The segment is
  specific to this fallback; it does not apply under `DEV_WORKTREE_ROOT`.
- Under `DEV_WORKTREE_ROOT` the path is `$DEV_WORKTREE_ROOT/NAME`, with no
  workspace segment. Two workspaces that each want a worktree with the same NAME
  collide there, and the second create is refused because the path exists. The
  operator passes `--path` for the second one. This is accepted: a root shared
  across workspaces is the operator's choice, and the refusal is loud.
- Operators who want checkouts somewhere visible set `DEV_WORKTREE_ROOT` once in
  their shell profile. It is an environment variable rather than a stored
  per-workspace setting, so it needs no schema migration in `internal/store`,
  and it applies to every workspace on the machine. The shell expands `~`, so
  the value must be absolute by the time dev reads it.

## Rejected alternatives

- **Sanitising NAME into a branch name.** Mapping NAME to a branch by rewriting
  characters, such as `/` to `-`, adds a renaming rule the operator has to
  remember. NAME is used verbatim as the branch, and `--branch` covers the names
  that cannot be used that way.
- **A per-workspace stored checkout root.** It would let each workspace choose
  its own location, but it needs a schema migration, and an operator who wants
  one location for everything gets no benefit from it. `DEV_WORKTREE_ROOT`
  covers that case without storage.
- **`worktree create --container` to chain the two commands.** It would mirror
  `container create`'s flags: mode, tools, generate, from, copy, agent config,
  and more. The original design moved away from that surface by keeping the two
  commands separate. The shared NAME already links them, so the second command
  stays a plain `dev container create NAME`.

## Out of scope

`worktree remove`, the columns of `worktree list`, and the `--folder` rules for
extra folders are unchanged. The operator reference is `docs/USAGE.md`.
