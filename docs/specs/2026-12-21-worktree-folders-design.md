# Folders that hold worktrees

Status: accepted

## Problem

An operator keeps worktrees in one directory, `~/projects/worktrees`, and gives
it to a container once as an extra folder, so that a worktree made later needs
no rebuild. `--workdir` (see
[2026-12-21-workdir-design.md](2026-12-21-workdir-design.md)) starts an agent
in any of them. But git fails there:

```
fatal: not a git repository: /Users/u/projects/stack/.git/worktrees/fix-header
```

A worktree's `.git` is a file naming the repository's common directory by host
path. `dev` mounts a common directory at its host path only when a folder is
itself a worktree (`placeFolder`, invariant 11). A plain folder that holds
worktrees gets nothing.

The route that does mount it, one `--folder` per worktree, has two costs: a
rebuild per worktree, and a limit. Every worktree folder of one repository
appends the same common-directory mount (`folderMounts`, and the primary's
`ReadOnlyWorktreeMounts` or `OverlayWorktree`), nothing removes the repeat, and
the engine refuses a duplicate mount point. So a guarded or unprotected
container holds one worktree per repository, counting the primary.

The operator's workaround today is two mounts written by hand into the
project's `devcontainer.json`. This design makes `dev` write them.

## Goal

In a guarded or unprotected container, git works in any worktree that lies in
a non-repository extra folder, including one made after the rebuild that adds
these mounts, provided its repository is one of the container's own
repositories. No hand-edited configuration, no rebuild per worktree. Several
worktrees of one repository fit in one container, as folders or inside such a
folder.

## Non-goals

- Isolated mode: its folders are copies, and a copied `.git` file names a host
  path no copy can satisfy. Unchanged.
- k8s (experimental): no host mounts. Unchanged.
- Worktrees of a repository the container does not hold. Their common
  directory is not mounted; git fails in them as it does today.
- Worktrees nested inside a repository folder (e.g. `stack/.worktrees/x`).
  Their checkout is not at its host path, so the backlink would not resolve.
- A primary folder that holds worktrees. Give such a directory as an extra
  folder; the docs say so. (My call: a second host-path mount of the primary
  touches both config routes, `primaryPath` and `containerDir` for no case the
  operator has.)
- A folder that holds a repository as well as its worktrees (e.g. a `.bare`
  layout). It classifies as non-repository; its repository is not one of the
  container's, so its worktrees behave as today. (My call.)
- `dev worktree list` and `remove` counting a container that holds a worktree
  through such a folder. (My call.)
- A flag or stored setting. Detection is automatic (operator's choice, over an
  explicit `--worktree-folder`).

## Anti-goals

- Weakening guarded mode: no common directory becomes writable in guarded
  mode; nothing the container could not already write becomes writable.
- Moving existing folders: `/workspaces/<basename>` stays where it is, so
  `--workdir`, scripts and docs keep their paths.
- A schema change.

## Approaches

| Approach | Verdict |
|---|---|
| Derive the mounts at every config build from git, as the guarded `.git` mounts already are | **chosen** |
| Store each repository's common directory at create/rebuild, as `WorktreeRepo` is | a migration and columns for a difference only seen when a folder becomes or stops being a repository between rebuilds |
| Place non-repository folders at their host path instead of a second mount | moves `/workspaces/<basename>` for every existing container |

## Design

### Which containers

Guarded and unprotected containers with a folder (`SourceKind` folder), on the
local provider. The new targets join `plan.folderTargets`, so the config digest's drift check
ignores them as it ignores the other mounts `dev` owns. A container created
before this change gets them at its next `rebuild`, not at `start`; the docs
say to rebuild once. (My call.)

The new mounts are added only when the container has at least
one **non-repository extra folder**: an extra folder that is neither a
repository root (`gitguard.RootLayout`) nor a worktree (`WorktreeRepo` set).
Deduplication (below) applies to every container.

### The container's repositories

The primary, when it is a repository or a worktree, and every extra folder that
is a repository or a worktree. For each, its **common directory**, asked of
git with `gitwt.CommonDir` (invariant 11: never `<repo>/.git`, which differs
for a bare repository); for a worktree, its stored `WorktreeRepo`.

### Mounts added

For a container in scope:

1. Each repository's common directory, bound at its own host path: read-only
   in guarded mode (`gitguard.ReadOnlyWorktreeMounts`), writable in unprotected
   mode (the same bind `OverlayWorktree` writes).
2. **Unprotected mode only:** each non-repository extra folder, bound a second
   time at its own host path, writable, in addition to its
   `/workspaces/<basename>` mount. This is the backlink half of invariant 11:
   `git worktree prune`, run by `git gc --auto`, deletes a registration whose
   checkout path does not resolve. The second mount is the same host directory
   as the first, so files written at either path are the same files.

   Guarded mode gets no second mount (my call). Its common directory is
   read-only, so no prune inside can delete a registration, and a writable
   second view of the folder would bypass the guard's tree binds, which are
   aimed at `/workspaces/<basename>/…` only.

They join the plan in `planGitGuard` after `folderMounts`, so the generated
route and the `--override-config` route (invariant 10) both carry them, on
`up` and `exec` alike.

### Deduplication

Before the plan's mounts are used, entries with an identical target collapse
into one when they are byte-identical. Two entries with one target that differ
(e.g. one read-only, one writable) are a bug in `dev`, not an operator error:
fail with exit 1, naming the target. Mount order is kept: the first occurrence
stays, so a parent still precedes a mount inside it.

This alone lifts the one-worktree-per-repository limit for worktree folders:
every worktree of a repository asks for the identical common-directory entry in
a given mode.

### Trust (`safe.directory`)

`trustMountedRepository` adds each mounted repository to `safe.directory` at
every start, because the macOS engine VM does not remap ownership. A worktree
made after the start is not trusted, and git refuses it as dubious ownership.

- At every start, also trust each repository's common directory and each
  worktree then present at the top level of a non-repository extra folder (a
  child directory holding a `.git` file), at its `/workspaces/<basename>/…`
  path and its host path.
- Before the command's own exec, `start-agent`, `start-agent-team`, `shell` and
  `exec` with `--workdir` trust the worktree or repository that holds the
  directory: `git rev-parse --show-toplevel` run on the host path, mapped with
  `containerDir`. Nothing is trusted when the host path is in no repository.
  (My call: a `--workdir` into a subdirectory of a new worktree must work too.)

Trust is idempotent: the existing `grep -qxF … || git config --global --add`
form.

### Guarded-mode warning

A worktree's `.git` file inside a non-repository folder is writable from the
container, which can repoint it at a config of its own that host git then runs.
This is the existing worktree gap (`docs/SECURITY.md`), now reachable through a
folder `warnGuardGaps` never looks at. At guarded `create` and `rebuild`, for
each non-repository extra folder holding at least one worktree at its top level,
warn once, naming the folder, in the same words as the existing worktree
warning. The same warning covers the related gap the guard's tree search does
not reach: a relative `core.hooksPath` in the shared repository config
resolves, in host git, against each worktree's checkout, which the container
can write, so host git would run hooks the container put there. Neither gap is new — both exist for such a folder
today — and the mounts added here make nothing more writable. (My call: warn,
not scan; a scan at config build could never cover a worktree made later.)

### Unchanged

- Isolated, k8s and folderless containers: their mounts are byte-identical to
  today's.
- A guarded or unprotected container with no non-repository extra folder: its
  mounts are today's, minus exact duplicates.
- Where every folder appears inside the container.

## Docs

- `docs/USAGE.md`: replace the "at most one worktree of a given repository"
  limit and the "do not mount the directory that holds them" warning with the
  supported setup: give the directory once as an extra folder; worktrees of the
  container's repositories made there later work with git, no rebuild; what
  git can do per mode (guarded: status, diff, log; commit from the host).
  State the non-goals an operator could hit: worktrees of a repository the
  container lacks, worktrees nested in a repository folder, isolated mode.
- `docs/specs/2026-12-21-workdir-design.md`: point its "known limit" sentence
  here.
- `docs/ARCHITECTURE.md`, invariant 11: add the folder-of-worktrees case and
  the deduplication rule.
- `docs/SECURITY.md`: the worktree `.git` gap now also covers worktrees inside
  a non-repository folder.

## Tests

Unit tests with real temporary repositories (`initRepo`, `git worktree add`)
and stub executables, no engine:

- A guarded container with a non-repository extra folder holding a worktree of
  the primary: the plan holds the common directory read-only at its host path
  and no second mount of the folder; unprotected: the common directory
  writable and the folder also at its host path.
- A bare repository's worktree: the common directory, not `<repo>/.git`.
- Two worktree folders of one repository, guarded and unprotected, and a
  worktree primary plus a worktree folder of the same repository: one
  common-directory entry.
- Two differing entries at one target: exit 1 naming it.
- No non-repository extra folder: plan identical to today's except
  deduplication. Isolated: identical to today's.
- Trust: the start trusts the common directories and present worktrees at both
  paths; `--workdir` into a worktree made after the start trusts it before the
  command's exec.
- Guarded warning fires for a folder holding a worktree, not for one without.
- `make smoke` (operator's Mac): a worktree made after start in the folder,
  `git status` inside succeeds; two worktrees of one repository in one guarded
  container start.

## Left to the builder

- Where the scope test and mount derivation live (`internal/cli/folders.go`
  beside `folderMounts` is the natural place).
- Whether trust at `--workdir` reuses `trustMountedRepository`'s script.
