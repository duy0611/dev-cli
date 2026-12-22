# Using dev

Walkthroughs for the jobs this tool exists to do, then a reference for every
command. For what `dev` *is* and how it fits together, read the
[README](../README.md) first.

- [Walkthroughs](#walkthroughs)
  - [First setup](#first-setup)
  - [Run an agent on a project](#run-an-agent-on-a-project)
  - [Run an agent team (experimental)](#run-an-agent-team-experimental)
  - [Serve an agent to Buzz Desktop (experimental)](#serve-an-agent-to-buzz-desktop-experimental)
  - [A scratch sandbox with no project](#a-scratch-sandbox-with-no-project)
  - [A project that ships no devcontainer config](#a-project-that-ships-no-devcontainer-config)
  - [Change what a generated container installs](#change-what-a-generated-container-installs)
  - [Add a secret and rotate it](#add-a-secret-and-rotate-it)
  - [Which credentials to give a container](#which-credentials-to-give-a-container)
  - [Push to git from inside a container](#push-to-git-from-inside-a-container)
  - [What a container can do to your git](#what-a-container-can-do-to-your-git)
  - [Changing a container's mode](#changing-a-containers-mode)
  - [Keep an agent's plugins across a rebuild](#keep-an-agents-plugins-across-a-rebuild)
  - [Declare a project's agent setup](#declare-a-projects-agent-setup)
  - [Commit a devcontainer.json that also works under dev](#commit-a-devcontainerjson-that-also-works-under-dev)
  - [Query a cluster from inside a container](#query-a-cluster-from-inside-a-container)
  - [Give a container your own access to a cluster](#give-a-container-your-own-access-to-a-cluster)
  - [Run a workspace in Kubernetes](#run-a-workspace-in-kubernetes)
  - [See what ran, and when](#see-what-ran-and-when)
  - [Clean up](#clean-up)
- [Troubleshooting](#troubleshooting)
- [Command reference](#command-reference)

## Walkthroughs

### First setup

A provider says where containers run; a workspace groups them and holds their
settings. You need one of each before anything else works.

```sh
dev provider configure local --kind local
dev workspace init personal --provider local
```

The first workspace becomes the active one, so nothing needs `dev workspace
use` yet. Check:

```sh
dev provider list
dev workspace list
```

### Run an agent on a project

The common case: a repository that already has a `.devcontainer/` directory.

```sh
dev container create api --folder ~/code/api
dev container start-agent api --agent claude
```

`create` reads the project's own configuration and never edits it. The first
run builds the image, which can take minutes; later starts are seconds.

`start-agent` starts the container if it is stopped, then checks the agent is
installed in the image. If it is not, `dev` says so and points at the project's
`devcontainer.json` — installing an agent means adding it there, which this tool
will not do to someone else's repository.

Anything after `--` goes to the agent:

```sh
dev container start-agent api --agent claude -- --help
```

To get a shell instead:

```sh
dev container shell api
```

### Run an agent team (experimental)

> **Experimental.** The command, its flags and the team folder may change
> without a migration.

A team is a lead agent plus one to five workers it hands tasks to. The point is
cost and a second pair of eyes: an expensive model plans and reviews, cheaper
ones implement, and each worker has a role that limits what it does.

```sh
dev container team tier set opencode small=deepseek/deepseek-v4.1-flash \
  medium=moonshot/kimi-k3 large=anthropic/claude-opus-5-5   # once

dev container start-agent-team api \
  --lead claude --lead-model large \
  --workers opencode \
  --worker researcher --worker architect --worker coder \
  --worker tester --worker reviewer
```

`--lead` and `--workers` take `claude` or `opencode`, in any combination, and
both tools have to be installed in the image already. Any other agent is
refused, exit 2: the team drives workers only through these two. `--worker` is
`ROLE` or `ROLE=MODEL`, one per role, and repeats up to five times. The model
is a tier (see [Model tiers](#model-tiers)) or a model name, passed through in
the worker tool's own syntax: opencode wants `provider/model` and Claude an
alias or a full ID. `dev` does not check a name. Without `--lead-model` the
lead uses its tool's default.

The launch is `start-agent` with team wiring: the same container start,
settings, ssh agent, kube token and Herdr name, and the same interactive
session. Nothing is planned for you. You talk to the lead, approve a plan, and
it breaks the plan into tasks and hands each to a worker. Arguments after `--`
go to the lead, as for `start-agent`:

```sh
dev container start-agent-team api --lead claude --workers claude --worker coder=haiku -- --continue
```

#### Roles

| Role | Does | Boundary |
|---|---|---|
| `researcher` | gathers facts from code, docs and constraints; cites each claim and lists unknowns as open questions | no edits |
| `architect` | turns requirements and research into a spec: files, interfaces, inputs, outputs, error states, an ordered checklist | no edits; the spec comes back in its report |
| `coder` | implements the spec test-first, writing and running its own unit tests | never approves its own work; never changes a test it did not write; no unrelated refactors |
| `tester` | tries to break the result with adversarial tests written from the spec, on top of the coder's, and runs the suite | edits tests only, never other source; reports failures with steps to reproduce |
| `reviewer` | audits logic, security, maintainability and fit to intent; splits findings into blockers and nits | no edits; never blocks on style |

Some boundaries are locked by the tool and some are only instructions.
`researcher`, `architect` and `reviewer` have the edit tools removed; on
opencode the lock also denies the shell, subagent and execute tools. `coder`
and `tester` have to edit and run commands, so nothing is locked for them: that
the tester touches only tests, and the coder leaves alone tests it did not
write, rests on the role's instructions. Neither tool can scope an edit lock to
paths. As for any agent, the container's guarded or isolated mode is the fence
that holds.

Only one editor runs at a time. `coder` and `tester` never run together: a
`dev-team start` for either is refused while the other, or another task of the
same role, is running, and the error names that task. The other roles run
alongside anything.

Each worker gets its role's instructions on top of the task text. For Claude
they go in `--append-system-prompt`; for opencode in the agent's `system` field
in `OPENCODE_CONFIG_CONTENT`. The task text stays on stdin, and neither lands in
your working tree.

Every worker ends its answer with one JSON block, the last thing in it:

```json
{
  "status": "done | failed | blocked",
  "summary": "what was done or found, briefly",
  "artifacts": ["paths changed or produced"],
  "blockers": ["what must change before this can ship"],
  "nits": ["optional polish, reviewer only"]
}
```

A tester's blockers each carry the steps to reproduce; a researcher's are open
questions for the lead. Dispatch passes the answer through unchanged and does
not parse the block. A missing or malformed one is judged from the prose, and a
tester or reviewer that leaves it out has not passed anything.

#### The lead

The lead is a Chief of Staff: it decomposes, routes, checks results against the
plan's acceptance criteria and escalates. It does not do leaf work that changes
files. The plan you approve with it is the one approval point. An architect's
spec refines that plan and needs no second sign-off, unless it would change what
you approved; then the lead asks.

The flow runs through the roles present: researcher, architect, coder, tester,
reviewer. A tester failure or a reviewer blocker goes back to the coder as a
retry of its task, with the failures on stdin; nits do not. A coder that reports
`blocked` on a flaw in the spec gets a fixed spec, through the architect when
there is one, and asks you if the fix changes the approved scope.

A role with no worker is handled by a rule, not named in the lead's
instructions, and the rule is stated only for the roles that are missing.
Reading and thinking work (research, design, review) the lead does itself and
may use its own subagents for. Implementing with no coder it never does: it
stops and asks you, and a tester failure or reviewer blocker goes to you too,
since no worker can fix it. With a coder but no tester the coder's own tests
stand. A full team gets none of these sentences.

A task is retried at most twice. If the third attempt still falls short, the
lead stops and asks you what to do. It never takes the work over by itself; if
you tell it to, it records that with `dev-team takeover ID --reason TEXT`.

A worker runs headless, with its permissions pre-approved because nobody is
there to answer a prompt. Every task stops at its turn cap and wall-clock limit:
`--worker-max-turns` (default 30) and `--worker-timeout` (default `30m`). The
cap is counted from the worker's stream and enforced by dispatch, not handed to
the tool. A task cut off that way comes back to the lead as a failure with the
tail of its log, and counts as an attempt. Quitting the lead does not stop a
worker already running: it reaches its limits and leaves its result in the
folder. A task's cost is recorded when the worker's tool reports one.

The lead gets a standing instruction describing the team it has and how to hand
work over. It travels in the lead's argv (`--append-system-prompt` for Claude)
or in a file in the run folder (opencode), never in your working tree. Its
tools are not locked.

Hand-offs go through a `dev-team` binary installed in the container beside the
runs. `dev-team start ROLE` takes the task text on stdin and prints an id at
once; `--title TEXT` names the task (trimmed to one line and 60 characters;
without it the title is the first line of the text). `dev-team start ROLE
--retry ID` sends a finished task back to the same worker, with the new text
from stdin, continuing its session; the retry keeps the original's title unless
you give `--title`. `dev-team wait ID`
blocks until the task ends or 60 seconds pass, then prints its status and
answer; `STATUS: running` means call it again. `dev-team result ID` prints a
finished task's answer, and `dev-team takeover` takes an id plus `--reason TEXT`
and records the lead doing the work itself, only when you said so.
`dev-team list` lists the run's tasks.

#### Model tiers

A tier is a name for a model, so a launch need not spell one out for every role.
The tiers are `small`, `medium` and `large`. `--worker ROLE` alone takes the
role's default; `--worker ROLE=small|medium|large` picks a tier; any other value
is a model name.

| Role | Default tier |
|---|---|
| `researcher` | `small` |
| `architect` | `large` |
| `coder` | `medium` |
| `tester` | `medium` |
| `reviewer` | `large` |

`--lead-model` takes a tier or a model name too. A tier means a model for one
tool, and is looked up in this order, the first hit winning:

1. `--tier TIER=MODEL` on this launch, repeatable.
2. The model saved for that tool with `dev container team tier set`.
3. The built-in one. Claude has `small=haiku`, `medium=sonnet` and
   `large=opus`, its own aliases, which follow the newest models. opencode has
   none, because its models are whatever providers you configured.

`--tier` applies to the workers' tool only. The lead may be another tool, and a
one-off lead model is just a name given to `--lead-model`. A tier with no model
is exit 2 before anything starts, and the error gives both fixes:

```
tier "medium" has no model for opencode: run dev container team tier set opencode medium=MODEL, or pass --tier medium=MODEL
```

Save mappings once per tool, and see what a launch would pick:

```sh
dev container team tier set opencode small=deepseek/deepseek-v4.1-flash medium=moonshot/kimi-k3
dev container team tier list opencode
dev container team tier unset opencode small
```

Before the session starts, the launch prints what each role and the lead will
run, with where a tier's model came from:

```
researcher: small → haiku (built-in)
coder: medium → sonnet (built-in)
reviewer: large → opus (saved)
lead: large → opus (built-in)
```

A role given a model name prints as `coder: litellm/deepseek-v4.1-flash`, with no
tier. `config.json` in the run folder records each role's tier, when it had one,
and the model used.

#### The run folder

The team folder is a base in the container: `/var/dev-state/dev-team` on the
state volume, `/tmp/dev-team` for a container created with `--no-persist-state`.
The dispatch binary is at `bin/dev-team` under it, and each launch is a run at
`runs/<container>-<UTC launch time>/`. A run holds `config.json`,
`lead-instruction.md` when opencode leads, and `tasks/<id>/` with `task.md`,
`task.json`, `log.jsonl` and `result.md`. A rebuild keeps the volume, so the
runs survive it; `container remove` deletes the volume, so nothing outlives its
container unless you pass `--keep-state`.

Watch it from the host while the lead works:

```sh
dev container team list api          # runs, newest first, then the newest run's tasks
dev container team list api --run api-20261026T101500Z
dev container team logs api -f       # the running task, rendered
dev container team logs api --task t3
```

`team list` shows each task's role, title, status, attempts, cost, takeover and
whether its result has been collected; a `-` under COST means the worker never
reported one, and under TITLE that the task has none (records from before titles
existed). A retry shows its attempt count and the task it retries, `2 (t1)`:

```
ID  ROLE        TITLE                STATUS   ATTEMPTS  COST     TAKEOVER  UNCOLLECTED
t1  coder       Task 3: saved tiers  failed   1         $0.0123  -         -
t2  coder       Task 3: saved tiers  running  2 (t1)    -        -         -
```

 A finished task nobody collected still has its result in the folder.
`team logs` renders a worker's stream as messages, tool calls and edits, and
`-f` follows it until the task ends. Both need the container running.

Resuming the lead with `--continue` (or `-c`, `--resume`, `-r`) keeps the newest
run instead of starting another, so its next task lands in the same folder. The
run's stored team is what dispatches the work, and the standing instruction and
the launch print-out are built from it too: roles, models and limits given again
on the command line are ignored. On a stopped container, one with no run yet, or
a run whose stored team cannot be read, `--continue` starts a new run.

With an opencode lead, `--lead-model` goes into its config's top-level `model`,
because the interactive opencode has no model flag. Give it provider-qualified,
as `litellm/deepseek-v4.1-flash`; an unprefixed value is probably ignored
without a word.

The local provider is what this is built for. The team commands reach inside the
container only through `Provider.Exec`, so nothing depends on how the provider
runs one; the k8s provider is experimental either way.

### Serve an agent to Buzz Desktop (experimental)

> **Experimental.** The command, its flags and its output may change without a
> migration. Buzz v0 is the one client this is built and tested against: Buzz
> Desktop 0.5.x with buzz-acp from `block/buzz`, on a self-hosted relay.

Without `--integration`, `dev container acp` is a plain ACP agent that any ACP
client can start: Zed, JetBrains IDEs, VS Code extensions, Neovim and Emacs
plugins, acpx. Point the client's custom-agent command at
`dev container acp NAME --workspace W`. Everything below about Buzz applies
with `--integration buzz`.

`dev container acp` serves a container's agent over the Agent Client Protocol
on stdin and stdout. Buzz Desktop starts it the way it starts any harness: the
agent's ACP adapter runs inside the container, its protocol travels over the
pipes, and everything `dev` itself prints goes to stderr. An agent set up this
way answers @mentions in a Buzz channel, doing its work in the container with
that container's tools and credentials. The command reference is
[container](#container-alias-c).

The setup, once per container and architecture:

**1. Get the buzz CLI for Linux.** `block/buzz` publishes no Linux build, so
this repository builds one. Run the "buzz CLI" workflow with a `block/buzz` tag,
branch or commit (the Actions tab, or `gh workflow run buzz-cli.yml -f ref=<tag>`),
then download the result from the prerelease it publishes:

```sh
gh release download buzz-cli-<ref>-<sha> -R duy0611/dev-cli -p 'buzz-linux-*'
chmod +x buzz-linux-*
```

The release notes name the commit built. Without GitHub, build it yourself in a
Rust container (`cargo build --release -p buzz-cli` from a `block/buzz` clone,
once per architecture, with `--platform linux/amd64` for the other one).

**2. Name the files.** Give each architecture's binary to the workspace:

```sh
dev workspace buzz-binary --arm64 buzz-linux-arm64 --amd64 buzz-linux-amd64
```

A container mounts only the file for its own architecture, read-only, at
`/usr/local/bin/buzz`. See [dev workspace buzz-binary](#workspace-alias-ws).

**3. Install the adapter and rebuild.** The buzz mount is applied at create or
rebuild, not when the setting changes, so one rebuild does both. For a generated
container, add the adapter's catalog entry (`node` comes with it); for a
project's own configuration, add the adapter to its `devcontainer.json` and run
`dev container rebuild api`. `acp` checks that the adapter is on the
container's `PATH` and, if not, names the configuration to change.

```sh
dev container rebuild api --tools +claude-agent-acp
```

**4. Write the harness.** Save the generic script once; it serves every
container:

```sh
mkdir -p ~/.local/bin
dev container acp --integration buzz --print-harness > ~/.local/bin/dev-acp
chmod +x ~/.local/bin/dev-acp
```

The script runs this `dev` by its absolute path and reads which container to
serve from the agent's environment. Rerun it when you move `dev` or change the
flags given to `--print-harness`.

**5. Set up the agent in Desktop.**

- Leave **ACP command** as Buzz ACP. The harness is not the ACP command.
- Register one custom harness pointing at `~/.local/bin/dev-acp`. The harness
  goes in the agent **runtime**.
- For each agent, set these in the agent's environment variables:
  `DEV_ACP_CONTAINER` (the container name) and `DEV_ACP_WORKSPACE`, and
  optionally `DEV_ACP_AGENT` (default `claude`) and `DEV_ACP_TRACE` (default
  `/tmp/acp-<container>.log`). The script exits 2 naming the first of the
  two required ones that is missing.
- Create the agent and start it.
- @mention it in a channel.

`dev container acp api --integration buzz --print-harness` (with a NAME) prints
a fixed script for that one container instead. Neither script sets `PATH`:
Desktop starts harnesses with the login-shell `PATH`.

**Podman.** Desktop does not read your shell's environment, so a `DOCKER_HOST`
exported in `.zshrc` never reaches the harness. `docker` then falls back to its
active context, usually `desktop-linux`, and the agent fails at start with
`Cannot connect to the Docker daemon at unix:///Users/…/.docker/run/docker.sock`.
Make the engine part of the docker config instead, which every `docker`
process reads: `docker context use podman`. The `podman` context exists once
Podman's machine is set up (`docker context ls`).

**Lifecycle.** Starting the agent in Desktop runs `dev container acp`, which
starts the container if it is stopped and launches the adapter. Stopping the
agent closes the adapter's stdin, and the adapter and `dev` exit. Two things
follow:

- Stopping the container kills the adapter. buzz-acp restarts it, and that
  restart starts the container again. **To stop a container for good, stop its
  agents in Desktop first.**
- A rebuild kills running agents. buzz-acp brings them back once the container
  is up.

`acp` never sets a container up: an unknown name is an error, as for
`start-agent`. It does re-create an engine container whose record exists but
whose engine container is gone, as `start-agent` does. Desktop is the only
record of which agents run.

### Review an agent's changes (experimental)

> **Experimental.** The review flow is still being worked out; its commands,
> flags and review file may change without a migration.

A guarded container leaves the work on your disk, so `dev` can show you the
uncommitted diff and carry your comments back to the agent.

```sh
dev diff edit api
```

`edit` writes the changes to a temporary file and opens your editor on it.
Write a comment on its own line under the line it is about, starting with `>>`
at column 0:

```diff
@@ -12,6 +12,7 @@
 func handler(w http.ResponseWriter, r *http.Request) {
+    if r.Method != http.MethodPost {
>> why not let the router enforce this?
         http.Error(w, "method", http.StatusMethodNotAllowed)
     }
```

Lines starting with `#` are dev's own — the instructions, and the last round's
comments — and are ignored when the file is read back. Saving keeps the
comments as a draft and prints how many were saved.

`$VISUAL` opens the file, else `$EDITOR`, else `vi`. `edit` reads the file back
when the editor process exits, so an editor that detaches — VS Code, for one —
needs its wait flag: plain `code` returns at once and dev would save the file
before you typed.

```sh
EDITOR="code --wait" dev diff edit api
```

When the file comes back unchanged, dev says so and names this fix.

When you are done, quit the agent (or leave it running), then send the whole
draft in one message:

```sh
dev diff complete api
```

`complete` starts the container if it is stopped and continues the agent's most
recent session, so the conversation that made the changes reads your comments.
If that agent is still running in the container, it asks first: two processes
would share one conversation. `--new-session` starts a fresh session instead;
the review carries its own context, so it works nearly as well. `--print`
writes the message to stdout for pasting into a session dev cannot type into,
and is the way round a review too large for one message (about 100 KiB; Linux
caps a single argument at 128 KiB).

The argv each agent gets, after its binary:

| Agent | Continues the last session | New session |
|---|---|---|
| `claude` | `--continue PROMPT` | `PROMPT` |
| `opencode` | `--continue --prompt PROMPT` | `--prompt PROMPT` |
| `hermes` | `chat --continue --query PROMPT` | `chat --query PROMPT` |
| `goose` | `run --interactive --resume --text=PROMPT` | `run --interactive --text=PROMPT` |
| `omp` | `--continue -- PROMPT` | `-- PROMPT` |

`codex` cannot take a first message, so `--agent codex` is refused; use
`--print`. `claude`'s combination was checked against the real CLI;
`opencode`'s and `hermes`'s come from their documentation, and `goose`'s and
`omp`'s from their source; none was confirmed against a running agent — if one
of them ignores the prompt, rerun with `--new-session` or use `--print`. Hermes
keeps its interactive mode only on a real TTY, which the exec gives it; what
its bare `--continue` resumes was not checked here. goose's `--resume` fails
when the container has no goose session yet: use `--new-session` the first
time.

After a send, the next `edit` starts with a `# Last review` block listing what
was sent and when, and marks the hunks that changed since with
`# changed since your last review`. Comments on code that disappeared are
carried to the nearest remaining anchor with a note saying where they were —
`complete` refuses rather than send one whose hunk it cannot find, and points
back at `edit`.

Review reads the folder with host git, so it needs a folder on the host: only a
guarded container has one. An isolated container copies it into its volume, and
a folderless container has none at all; both are refused. Legacy containers,
made before modes existed, are accepted as guarded.

### Work a branch in its own checkout

A worktree gives a branch its own directory, so an agent can work on it without
disturbing what you have open. `dev worktree` makes the checkout; a container
on it is an ordinary `dev container create NAME`, which finds the checkout by
name.

```
❯ dev worktree create fix-header
worktree fix-header on branch fix-header at ~/.local/state/dev/worktrees/default/fix-header
run a container on it: dev container create fix-header
❯ dev container create fix-header --generate
❯ dev container start-agent fix-header
```

Run `worktree create` from inside the repository, or name one with `--repo`.
The branch is named NAME unless `--branch` says otherwise; pass `--branch` for a
name NAME cannot express, such as `feat/x`.

The checkout goes to `$DEV_WORKTREE_ROOT/NAME` when that variable is set, and
otherwise to `worktrees/<workspace>/NAME` under the state directory
(`~/.local/state/dev`, or `DEV_STATE`). To keep checkouts somewhere you can see
them, set the variable once in your shell profile:

```sh
export DEV_WORKTREE_ROOT=~/wt
```

The shell expands the `~`. The value must be an absolute path: dev refuses a
relative one, or a literal `~` it has not expanded, with a usage error.

With it set, the same command puts the checkout at `~/wt/fix-header`. The
examples below assume that setting. `--path` overrides either default for one
checkout. A relative `--path` is resolved against the current directory, as
`../feat-x` is in the container example further down. A path that already
exists is refused.

The env root has no workspace segment, so two workspaces that each want a
worktree named `fix-header` collide there. The second create is refused because
the path exists; give it its own `--path`.

git works inside the container. A worktree's `.git` is a file pointing at an
absolute path in the repository, so `container create` asks git where that
repository is and bind-mounts it at the same path — commits you make inside are
commits the repository can see, sharing one object store. It does this for any
worktree, including one made with plain `git worktree add`.

A fresh checkout holds only what git tracks, so the `.env` files and
dependency trees your project ignores are missing. List the ones worth carrying
over in a `.worktreeinclude` at the root of the checkout you run `create` from,
in `.gitignore` syntax:

```gitignore
.env*
node_modules/
!.env.production
```

`create` then copies the ignored files it matches from that checkout into the
new one:

```
❯ dev worktree create fix-header
worktree fix-header on branch fix-header at ~/wt/fix-header
copied 3 ignored paths from ~/src/app (.env, .env.local, node_modules/)
run a container on it: dev container create fix-header
```

On APFS and on btrfs or xfs the copy is a clone, costing neither time nor disk
until a file changes; elsewhere it is a real copy. Run the project's install
once the container is up — it fetches only what differs, and repairs a library
built for the host rather than the container. A copied Python `.venv` still
names the original checkout's path, so recreate it (`uv sync`,
`python -m venv --clear`) rather than reuse it.

When the branch is done, remove the container, then the checkout:

```
❯ dev container remove fix-header
❯ dev worktree remove fix-header
worktree fix-header removed; branch fix-header kept
```

`worktree remove` refuses while a container is still on the checkout. The
branch stays. git refuses to remove a checkout with uncommitted work in it, and
so does this — pass `--force` when you mean it.

```
❯ dev worktree list
WORKSPACE  NAME        BRANCH      CHECKOUT  PATH             CONTAINERS
default    fix-header  fix-header  ok        ~/wt/fix-header  fix-header
```

`CHECKOUT` is read from git every time. `gone` means the checkout was removed
outside `dev`; `dev worktree remove` still drops the record. `CONTAINERS` names
the containers whose folder is the checkout. With no worktrees, `list` prints
`no worktrees; run: dev worktree create NAME`.

One container can hold several worktrees. Give it each as an extra folder with
`--folder` (see
[Work across several repositories at once](#work-across-several-repositories-at-once)).
Then `--workdir` picks the one an agent starts in:

```
❯ dev container start-agent box --workdir ~/wt/fix-header
```

PATH is a host directory inside one of the container's folders. dev runs the
command in the matching directory inside the container. Only the command runs
there; the setup steps still run in the workspace folder, and without the flag
the command runs in the workspace folder as it always has.

`--workdir` is refused, exit 2, in these cases, with the message as written:

- `--workdir: resolving PATH: ...` when PATH does not exist, and
  `--workdir: not a directory: RESOLVED` when it is a file.
- `--workdir RESOLVED is in none of NAME's folders: FOLDER, ...` when PATH lies
  in none of the container's folders. The message lists them.
- `container NAME has no folder; --workdir needs one` for a folderless container.

An isolated copy made before the worktree existed on the host has no such
directory. The command fails at `cd` with a non-zero exit.

Claude keys history and memory by directory, so each worktree has its own
sessions. Pass `--continue` after `--` to resume that worktree's sessions, not
the primary's:

```
❯ dev container start-agent box --workdir ~/wt/fix-header -- --continue
```

Git works in each worktree, but what it can do depends on the container's mode.
Guarded: `git status`, `diff` and `log` work, and `git commit` fails because the
repository's git directory is read-only; commit from the host. Unprotected: git
works fully. Isolated: each folder is a copy; bring the work home with
`dev container fetch`.

A plain folder that holds worktrees, and is not a repository itself, can be
given as an extra folder once, however many worktrees it holds. In a guarded or
unprotected container on the local provider with such a folder, `dev` mounts the
common git directory of each of the container's repositories at its host path,
so a worktree of one of those repositories made in that folder later works with
git inside, with no rebuild per worktree. A container that already exists needs
one `dev container rebuild` to get these mounts.

Several worktrees of one repository fit in one container, as folders or inside
such a folder. Git in them depends on the mode. Guarded: `git status`, `diff`
and `log` work, and `git commit` fails because the common directory is
read-only; commit from the host. In guarded mode `dev` also warns about the
folder when it creates the container and on every rebuild. Unprotected: git
works fully.

A worktree made after the container started works with `--workdir` without a
restart: `dev` trusts it right before the command runs. The next
`dev container start` trusts it too, and works on a running container, and with
git 2.46 or later in the image it is trusted straight away. Otherwise a plain
shell or exec into it can fail with git's "dubious ownership" error until one of
those.

If you added these mounts to your `devcontainer.json` by hand, remove them
before rebuilding: a differently spelled target, such as `${localEnv:HOME}`,
collides with `dev`'s own. The first rebuild after removing them reports
configuration drift; pass `--accept-config` once.

The guarded warning fires for a folder that holds a worktree when you create or
rebuild the container.

These are not covered, and git fails in them:

- worktrees of a repository the container does not hold;
- worktrees nested inside a repository folder, such as `stack/.worktrees/x`;
- a primary folder that holds worktrees; give that directory as an extra folder
  instead;
- isolated mode, whose folders are copies.

A container on a worktree needs a local provider. A pod has no host bind
mounts, so the paths a worktree depends on cannot resolve there.

### A scratch sandbox with no project

No repository, no host directory — somewhere to let an agent clone, scaffold or
experiment.

```sh
dev container create scratch --no-folder --tools node,gh,claude-code
dev container shell scratch
```

The work lives in `/workspaces/scratch`, backed by a volume `dev` creates and
removes with the container. It survives `stop` and `start` and it survives a
`rebuild`; only `dev container remove` destroys it.

At a terminal you can leave `--tools` off and pick from a list:

```sh
dev container create scratch --no-folder
```

In a script, no `--tools` means a bare Ubuntu image — a scripted run never
blocks on a question nobody is there to answer.

Nothing on your host is mounted, and nothing needs to be: `dev` never copies
your files into a container, folderless or not.

### A project that ships no devcontainer config

A checkout with no `.devcontainer/` is not a dead end. `--generate` renders a
base Ubuntu configuration from a catalog of tools and keeps it in dev's own
database — the project folder is still never written to.

```sh
dev container tools                       # what the catalog offers
dev container create tmp --folder ~/code/tmp --generate --tools node,yq
```

At a terminal, `create` offers this rather than failing, so `--generate` is
optional there. In a script it is required, and its absence is an error naming
the flag.

Unlike a folderless container, this one *does* bind-mount your folder: the
generated configuration only supplies what the project lacks.

To keep the setup beside the project, the
[`dev-setup` skill](../skills/dev-setup/SKILL.md) lays out a sibling directory;
the next section uses it for a hand-written `devcontainer.json` too.

A folder that ships its own configuration wins over `--generate`, which against
one is an error rather than a silent shadowing (`--config`, below, is the
explicit override):

```
dev: ~/code/api already has a devcontainer config; --generate would shadow it
```

To see what was generated:

```sh
dev container config show tmp
```

`config show` answers the same question for a container whose project ships its
own `devcontainer.json`, and there the answer is not the file on disk: `dev`
merges its state mount in on every invocation, so the document the container is
built from exists only for the length of one command.

The document goes to stdout and nothing else does, so `config show NAME | jq`
receives JSON. Everything dev knows about the container goes to stderr above it:
the columns `container list` prints, and the settings that have no column there
— where the configuration came from, the extra folders, which `agents.yaml`
applies, the worktree it belongs to, and when it was created.

```
❯ dev container config show api
container api (workspace default)
  source:       ~/code/api
  folder:       ~/code/lib -> /workspaces/lib
  config:       merged from ~/code/api/.devcontainer/devcontainer.json
  mode:         guarded
  state:        on
  host access:  refused
  agents:       project (.devcontainer/agents.yaml)
  created:      2026-10-20 10:11:12
{
  "image": "mcr.microsoft.com/devcontainers/base:1-ubuntu-24.04",
  "mounts": [
    "source=dev-<workspace>-api-state,target=/var/dev-state,type=volume"
  ],
  ...
}
```

A container created with `--no-persist-state` has no merge to show, and says so:
what the CLI receives really is the project's file, unchanged. Live status is
not part of the record — that answer comes from the engine, so it stays with
`container list`.

### Use a devcontainer.json kept outside the project

When the project does not ship a `devcontainer.json` and you do not want one
committed — a repository that is not yours, a team that has not adopted
devcontainers — keep the file in a sibling directory and name it:

```sh
dev container create api --folder ~/work/api --config ~/work/api-dev/devcontainer.json
```

The project stays the folder (bind-mounted, the working directory) and the file
is the configuration, with a custom image, Dockerfile, Features and lifecycle
hooks the catalog cannot express. The path is resolved and stored on the
container, so `dev container config show api` prints that file and `rebuild`
reads it again without the flag. `dev` writes nothing to the project or to the
file.

- The file must be named `devcontainer.json` or `.devcontainer.json`: the
  devcontainer CLI reads the layout around it and rejects other names (exit 2).
  A missing file or one that is not a regular file is exit 3.
- It cannot be combined with `--generate`, `--no-folder` or `--tools`: it is
  the configuration, so there is nothing to generate (exit 2). All of these are
  refused before anything is created.
- If the project also has its own `.devcontainer/devcontainer.json`, `--config`
  wins and `create` warns, naming the ignored file.
- `--from SOURCE` passes on a config that is not at SOURCE's default location
  (`.devcontainer/devcontainer.json`, `.devcontainer.json`): a path outside its
  folder as is, with the shadow warning if the new folder has its own; one inside
  it at the same place in the new folder (exit 3 if absent). `--config` on the
  new container overrides it.
- The project's `.devcontainer/agents.yaml` is still read from the project;
  `--agent-config` points elsewhere.
- Guarded mode is unchanged: the project's `.git` is still mounted read-only. The
  agent cannot edit this file either, since it is outside the mount.
- `--config` is a `create` flag only; the stored path is not changed afterwards.
- On the k8s provider (experimental) the same stored path is read and used for the
  host build; nothing k8s-specific is added.

A relative `build.dockerfile` and `build.context` in the file resolve against
the file's own directory, not the project, and `${localWorkspaceFolder}` is the
project. `make smoke` checks both (`TestSmokeExternalConfig`).

### Change what a generated container installs

`rebuild --tools` takes either a replacement list or `+`/`-` changes, never a
mix of the two:

```sh
dev container rebuild scratch --tools +helm,-yq       # adjust
dev container rebuild scratch --tools node,gh         # replace outright
```

The current set is read back out of the stored document, so a configuration you
edited by hand is still something this understands. A feature reference the
catalog does not know is left alone rather than dropped.

This only applies to containers `dev` generated. For a project-owned one, edit
the project's `devcontainer.json` and run `dev container rebuild NAME`.

### Start another container like an existing one

`--from` starts a new container from the setup of one you already have in the
workspace, so you do not retype its tools. `--copy` goes further and reuses the
source's image and its agent state. The usual case is a git worktree: a second
checkout of the same repository, set up the same way.

```sh
dev worktree create feat-x --path ../feat-x
dev container create feat-x --from web --copy image,state
```

Plain `--from` copies three things from the source: its tool list, whether it
keeps agent state on a volume, and which agents.yaml it applies. If the source
is generated, its tools come with it, and `--tools` then takes only `+`/`-`
changes to that list (`--tools +helm,-yq`), since a replacement list would throw
away what `--from` copied. If the source uses its project's own config, it
supplies no tools: the new container uses its own folder's `.devcontainer`,
which must exist, and `--tools` is refused. Its agents.yaml choice then means the
new folder's own agents.yaml. `--no-persist-state`, `--agent-config` and
`--no-agent-config` override what is inherited.

`--copy` takes `image`, `state` or `image,state`, and needs `--from`. Both are
local provider only.

- **`image`** starts the new container from a snapshot of the image `web`'s
  container was created from. Nothing is built, so the first start skips the
  build. The snapshot is the copy's own image: it keeps `web`'s Features and the
  base image's own settings (such as `remoteUser`) and drops `web`'s own
  container config entry when it carries mounts, lifecycle commands or
  privileges (other keys stay). A project-owned `web`'s `containerEnv` is baked
  into its image as `ENV` by the devcontainer CLI, so those values carry into
  the copy unless its config sets the same keys. A `web` whose config builds
  nothing (no `features`, `build`, `dockerFile`) is tagged as it is. The
  new container's own config supplies those, and its `onCreateCommand`,
  `updateContentCommand` and `postCreateCommand` still run, since they set
  ownership on its new volumes. Only the first start uses the snapshot: a later
  start of the existing container just starts it, and if the container is gone
  a start builds from the config; the snapshot rewrite never applies again,
  and the kept image tag only holds the image until remove or rebuild. The image is removed with the
  container. Refused, exit 2:
  - a source whose configuration would not produce the same image. For a
    project-owned source dev compares `image`, `build`, `dockerFile`, `context`
    and `features`, and the Dockerfile, and names what differs; it does not see
    local Feature directories or files the Dockerfile `COPY`s. For a generated
    source it compares the document stored for `web` with what dev renders now,
    so a dev upgrade can trigger it. Because a failed `rebuild --tools` rewrites
    `web`'s stored document before building, that comparison cannot see it; dev
    also reads the Feature ids recorded in `web`'s image and refuses when any
    non-local Feature the new container's configuration lists is missing from
    them, naming it. Extra Features in the image are not refused. It also
    refuses when `web` has no recorded configuration, which is the case when it
    was never started. The fix is to drop `--copy image` and build;
  - `--tools` with `image`, since the tools are already in the image;
  - a config that uses `dockerComposeFile`, on either side;
  - `web` with no container in the engine (start it once), or whose image is
    gone locally (rebuild it).
- **`state`** copies `web`'s `/var/dev-state` volume into a new state volume
  before the new container first starts. The copy is everything: logins,
  settings, plugins, MCP config, gitconfig, Claude history and memory, and
  `dev-team` run folders. Nothing is filtered, and ownership and modes are kept.
  The copy runs from `web`'s image, so `web` must have been started once and its
  image must still be present locally.
  - Logins are duplicated, not moved. Both containers hold the same tokens, so
    revoking one does not revoke the other.
  - Claude keys history and memory by path. A worktree at `../feat-x` is a
    different project to it, so the copied history and memory stay under `web`'s
    path, and the new folder starts as a new project.
  - If `web` is running, its files may change during the copy, and one may come
    out torn. `create` warns on stderr. For a clean copy, stop `web` first
    (`dev container stop web`); dev never stops `web` itself.
  - Refused, exit 2, if either container was made with `--no-persist-state`, or
    `web` has no state volume in the engine.

A leftover state volume or image tag from an earlier create of the same name
refuses the create, exit 2. For an image tag the message says to clear it with
`docker rmi`. For the state volume it says the volume may have been kept by
`dev container remove --keep-state` and that `--copy state` will not overwrite
it; create without `--copy state` to reattach the kept state, or remove the
volume with `docker volume rm` if it is not wanted. With `--copy image` alone
an existing state volume is not a leftover: the new container reattaches it, and
a failed create leaves it in place. An existing image tag still refuses.

`--copy` is refused, exit 2, when either `web` or the new container is isolated.
The new container's mode is `--mode`, which defaults to guarded. Isolated
containers cannot share an image or state; see
[SECURITY.md](SECURITY.md#isolated). On the experimental k8s provider every
container is isolated and `--copy` needs the local provider, so it is refused
there too. Plain `--from` still works on k8s.

These are never copied:

- **Mode.** The new container's mode is its own, set by `--mode`.
- **Folders.** The new container's folders are this command's `--folder` flags
  or, with neither, the checkout of the worktree named NAME.
- **Volumes and mounts.** The configuration is rendered afresh for the new
  container, so it gets its own workspace volume, its own state volume and, for a
  worktree, bind mounts for its own checkout. The two containers share nothing on
  disk.
- **Work.** Files, uncommitted changes and ignored files stay with the source's
  checkout. `dev worktree create` copies ignored files listed in
  `.worktreeinclude`, as it always does.

After create, the two containers are independent. A rebuild of either leaves the
other's image alone, and removing `web` does not affect the copy. The source is
only read. Plain `--from` needs no running source, and `--copy image` needs a
container for the source to exist, started at least once.

### Add a secret and rotate it

A setting is one environment variable for every container in a workspace,
stored as a *spec* saying where the value comes from — never as the value:

```sh
dev workspace set GH_TOKEN op://Private/github/token
dev workspace set ANTHROPIC_API_KEY keychain:anthropic
dev workspace set API_URL literal:https://api.example.invalid
```

`keychain:` reads the macOS Keychain. On Linux, use `keyring:` for the
freedesktop Secret Service (GNOME Keyring or KWallet) through `secret-tool`:

```sh
secret-tool store --label=anthropic service anthropic
dev workspace set ANTHROPIC_API_KEY keyring:anthropic
```

A bare `keyring:SERVICE` is shorthand for the `service` attribute. An item
stored with more attributes is matched by naming them all, comma-separated:

```sh
secret-tool store --label=litellm service litellm username dnguyen
dev workspace set LITELLM_API_KEY keyring:service=litellm,username=dnguyen
```

Specs are resolved on every invocation, so rotating the secret in 1Password, the
Keychain or the keyring needs no rebuild and no restart — the next command picks
it up. On the k8s provider that holds for anything you `exec`, but the pod's own
environment comes from a Secret read at pod start, so a process already running
there keeps the old value until `dev container stop` and `start`.

After rotating, run `sync` on your k8s containers:

```sh
dev container sync api
```

That refreshes the Secret in the cluster without touching the running pod. It
matters for the restart you did not ask for — an eviction, an OOM kill, a node
drain — where the ReplicaSet builds a replacement pod from the Secret as it
currently stands. Without a `sync`, that pod comes back holding the token you
rotated away, and the agent that was working starts getting 401s.

On the local provider `sync` has nothing to do and says so: every command
resolves the settings afresh, so there is no copy anywhere that could be stale.

`dev workspace show` prints the specs and never the resolved values:

```sh
dev workspace show personal
dev workspace unset API_URL
```

Your git `user.name` and `user.email` are passed through as `GIT_AUTHOR_NAME`,
`GIT_AUTHOR_EMAIL`, `GIT_COMMITTER_NAME` and `GIT_COMMITTER_EMAIL`, so the first
commit inside a container works with no gitconfig there. They take precedence
over a `git config user.name` set inside the container; to commit as someone
else, set those variables on the workspace, since an explicit setting of the
same name wins.

### Which credentials to give a container

Anything a container can read, an agent in it can send anywhere: assume a
setting's value will leak one day, and choose settings that make that cheap.
`dev` keeps values out of its database and its audit log, but inside the
container they are ordinary environment variables — that is deliberate, and
what follows is how to live with it.

- **Model API keys:** one key per workspace, never your personal key or one
  shared with anything else. Put a spend limit on it at the issuer — an
  Anthropic workspace spend limit, an OpenRouter per-key `limit` — so a leaked
  key costs a capped amount. Anthropic keys do not expire, so revocable and
  capped is the most there is.
- **GitHub:** prefer the ssh relay (see
  [Push to git from inside a container](#push-to-git-from-inside-a-container)),
  and feed it an ssh agent that holds only your GitHub key. The relay forwards
  every key your agent holds, so a container could otherwise sign for any host
  your personal key reaches:

  ```sh
  eval "$(ssh-agent -s)"          # a fresh agent, in this shell only
  ssh-add ~/.ssh/github_ed25519   # the GitHub key and nothing else
  dev container start-agent api --ssh-agent   # relays this agent, not your usual one
  ```

  When a token is needed instead, use a fine-grained personal access token
  scoped to the one repository, with the shortest expiry that fits.
- **Kubernetes:** `--kube-token`, minted for a ServiceAccount bound to the
  narrowest role that does the job. `--kube-context` copies your own access to
  the clusters you name instead; use it only when a ServiceAccount cannot do the job, and
  remove it with `dev container kube-clear` when done. On the k8s provider,
  leave the pod's own ServiceAccount unbound.
- **Logging in inside the container:** `claude /login` and `opencode auth login`
  store a long-lived token on the container's state volume. Prefer a workspace
  setting: it is revocable at the issuer and resolved fresh on every command.

When a key may have leaked, revoke it at the issuer first, then repoint the
setting at its replacement — `dev workspace set NAME <new spec>`, or rotate the
value behind the spec. Local containers pick it up on their next command; k8s
containers need `dev container sync NAME`. `dev audit` says which containers
ran with the workspace, and when.

### Push to git from inside a container

A container has no credentials of its own, so `git fetch` in one fails with
`Permission denied (publickey)`. Turn on agent forwarding and it can reach the
ssh agent already running on your machine:

```sh
dev workspace init personal --provider local --ssh-forward
```

Nothing is copied into the container. An ssh agent signs on request and never
hands the key over, so `dev` carries the *conversation* rather than the key:
there is nothing in the container to steal, even if something in it turns
hostile.

Commits are signed the same way. Since git 2.34 an ssh key can sign a commit,
so the agent that authenticates the push signs the commit too — no GPG, no
second key, and the signing happens on your machine:

```sh
dev container exec api -- git fetch
dev container exec api -- git commit -m 'signed by the agent on your laptop'
```

Five things to know:

- **It lasts for one command.** The agent is reachable while a `dev` command is
  running and no longer. A container you reach some other way — `docker exec`,
  say — has no relay and no git access.
- **Your host needs an agent with a key in it.** `ssh-add -l` should list one.
  If `SSH_AUTH_SOCK` is not set, `dev` says so by name rather than letting git
  fail later for reasons that look unrelated.
- **Signing uses the agent's first key.** An agent holding several gives no
  indication which one you meant. If the first is not the key your forge knows,
  commits arrive unverified — reorder your `ssh-add` calls, or start a fresh
  agent holding only the key you want.
- **github.com is already trusted.** Every `start` and `rebuild` adds
  github.com's host key to the container's `~/.ssh/known_hosts`, so the first
  push does not fail on `Host key verification failed`. The keys come from
  `ssh-keyscan` inside the container, and only those matching
  [GitHub's published fingerprints](https://docs.github.com/en/authentication/keeping-your-account-and-data-secure/githubs-ssh-key-fingerprints)
  are written; a scan that matches none writes nothing. A failure — no network,
  no `ssh-keyscan` or `ssh-keygen` in the image, an unrecognised key — is a
  warning, and the container starts anyway. Other hosts are yours to add.
- **Local verification is not set up.** `git log --show-signature` reports that
  `gpg.ssh.allowedSignersFile` is unset. The commit is signed and your forge
  verifies it; only local checking needs a file mapping emails to keys, which
  `dev` cannot write for you.

The workspace setting is a default, not a lock.
`dev workspace ssh-agent on|off NAME` changes that default for good, and applies
from the next command. For one command only, `--ssh-agent` forwards the agent in
a workspace that does not, and `--no-ssh-agent` keeps it out of a workspace that
does — an agent you are about to leave unattended, say:

```sh
dev container exec api --ssh-agent -- git push
dev container start-agent api --no-ssh-agent
```

Both providers support this. On k8s the relay rides `kubectl exec` rather than a
local socket, so it works the same way from a pod.

### Work across several repositories at once

Name each folder with `--folder`; the first is the **primary**:

```sh
dev container create both --folder ~/code/something/repo-1 --folder ~/code/something/repo-2
```

The primary is the project: its `.devcontainer`, or a generated configuration,
builds the container, and its `.devcontainer/agents.yaml` is the one applied.
Every other folder appears at `/workspaces/<its folder name>` — a git worktree
checkout at its own host path, as a primary one is — and has the mode
the primary has (see
[What a container can do to your git](#what-a-container-can-do-to-your-git)).
In guarded mode each repository's `.git` is read-only; in unprotected mode it is
writable; in isolated mode each folder is copied into a volume of its own. A
folder you do not name is not in the container at all.

A new container puts its primary at `/workspaces/<its folder name>` in every
mode, so one set of agent instructions serves all three.

`create` refuses, exit 2, a set it cannot mount cleanly: a folder given twice,
a folder inside another — for a guarded primary that includes anywhere else in
its repository, which is already mounted whole — and two folders that would
appear at one path, such as `--folder a/api --folder b/api`. Rename one, or
leave one out.

`container list` shows the primary followed by `+N`.

`dev container rebuild NAME --mode MODE` changes a local container's mode; see
[Changing a container's mode](#changing-a-containers-mode). A guarded or
unprotected container's extra folders can change on a rebuild; each flag is
repeatable:

```sh
dev container rebuild both --add-folder ~/code/something/repo-3
dev container rebuild both --remove-folder ~/code/something/repo-2
```

An added folder gets the container's mode from the rebuilt container's first
command; a removed one's work is already on your host. If an extra folder
disappears from your host, `start` refuses, exit 1, naming it and the
`--remove-folder` that drops it. An isolated container's folders, and any
container's primary, are fixed: recreate the container to change them. In
isolated mode `fetch` brings each repository's branches home into that
repository, and `remove` checks each one, naming the folder that still holds
work.

The experimental k8s provider takes one folder; more is exit 2.

### What a container can do to your git

A container's workspace is your checkout, bind-mounted, so anything running in
it can write anywhere in it — including `.git`. Host git runs programs named
there: `core.fsmonitor` in `.git/config` runs on every `git status`, which your
editor runs every few seconds, and hooks run on commit, checkout and push.
[SECURITY.md](SECURITY.md) explains the risk and how to choose a mode; this
section is what each mode does.

**Guarded** (`--mode guarded`, the default on the local provider) mounts `.git`
read-only, whole. Nothing under it can be written from inside — not its config,
not its hooks, not a planted `commondir`, under any spelling of the name — and
your own git on the host is unaffected: you can commit, push, set upstreams and
change configuration while the container runs.

What works inside: `git status`, `diff`, `log`, `blame`, anything that only
reads. What does not: `commit`, `add`, `stash`, creating a branch, `fetch` and
`pull`, all of which write to `.git` and fail with `Read-only file system`. You
review the agent's edits in your checkout and commit them yourself. Tell the
agent so in your project's agent instructions, or it will keep trying. The
project's `AGENTS.md` or `CLAUDE.md` is in the container in every mode, so one
passage can serve all by telling the agent how to recognise the guarded
case:

```markdown
## Git in the dev container

This container may be guarded, with `.git` mounted read-only:
- `git status`, `diff` and `log` always work.
- If `git commit` (or `add`, `stash`, `checkout -b`, `fetch`) fails with
  `Read-only file system`, the container is guarded. Do not retry or work
  around it: leave the changes uncommitted and say so in your summary.
  The operator reviews and commits them from the host.
- Otherwise commit on a branch, and push if asked. If the container is
  isolated, the operator brings the work home with `dev container fetch`.
```

Go by the error rather than a probe: in a worktree `.git` is a file, and
`test -w` calls a read-only mount writable as root.

A guarded container has no use for the ssh agent, so it gets none:
`--ssh-agent` is refused, and a workspace created with `--ssh-forward` does not
forward into it.

For a git worktree, the repository's common directory is mounted read-only at
its own path instead.

Host git can also be pointed *into* the working tree: a `core.hooksPath` such as
`.githooks` or `.husky`, or an `include.path` naming a file in the checkout.
Those are ordinary files the container can edit, and host git runs them. So
before every `start`, `exec`, `shell`, `start-agent` and `rebuild`, `dev` asks
your host git what it would run from inside the workspace — your global config
counts too — and:

- mounts each one read-only inside the container, with every directory between
  it and the workspace root pinned so it cannot be renamed away. The agent can
  still read and run the hooks, but not change them.
- refuses a path no mount can hold, naming it and the setting: one that does
  not exist yet (`core.hooksPath .husky` before husky has created it), or one
  reached through a symlink inside the workspace, which the container could
  repoint. Create the directory, or point the setting at the real path.
- refuses a running or stopped container created before the setting appeared —
  you ran `make hooks` on the host after `create` — because mounts are fixed
  when a container is created. `dev container rebuild <name>` gives it them.
- refuses one where a file held this way has become writable from inside. A
  read-only mount on a single file is lifted when the file is saved on the host
  — git and most editors save by renaming a new file over the old — and stays
  lifted until the container restarts. `dev container stop` and `start` put it
  back. Directories are not affected.

None of this is decided at create, since the setting usually arrives later.
Nor does it count as a configuration change for `rebuild`'s drift check: the
mounts follow your host git config, not the project. A hooks directory edited
on the host is seen inside at once, as any file in the workspace is; the
container just cannot write it.

Setting `core.hooksPath` to a directory in the checkout still means your host
runs whatever the branch you check out puts there. Copying hooks into
`.git/hooks` instead — this repository's `make hooks` does — makes installing a
changed hook a step you take after reading it.

What guarded does not cover:

- **A submodule's `.git` file.** It sits in the working tree and points your git
  at the submodule's repository; the container can repoint it. `create` warns
  when a folder has submodules, naming it when there are several.
- **A worktree checkout's `.git` file**, for the same reason. `create` warns
  when a folder is a worktree.
- **A nested repository** the agent creates in the working tree, which your
  editor may find and run git in.
- **A project whose `devcontainer.json` names its own `workspaceMount` or
  `workspaceFolder`.** That puts `.git` where `dev` cannot mount it, so `create`
  refuses it in guarded mode.
- **Files that run only when you run them** — `.envrc`, `.vscode/tasks.json`, a
  `Makefile`, `package.json` scripts, a hook manager's config in the tree
  (lefthook's `lefthook.yml`, pre-commit's `.pre-commit-config.yaml`). The agent
  edits those like any other file. Review before running workspace code.

**Unprotected** (`--mode unprotected`, local provider only) mounts your folder
live with nothing over `.git`: it is writable, and the agent can commit,
branch, stash and fetch in it, with your checkout showing each change as it
happens. It gives up the guard. Anything running in the container can write
`core.fsmonitor`, a hook or any other setting that names a program, and host git
runs it the next time you use git in the folder. `create --mode unprotected`
and a rebuild into it print a warning that says so and names
`rebuild --mode guarded` as the way back.

None of guarded's checks run: no hooks-path or `include.path` mounts, no probe
before each command, and no refusal of a project that sets its own
`workspaceMount`, whose mount is used as the project wrote it. The ssh agent is
allowed, as in isolated: `--ssh-agent` and `--ssh-forward` work, so the agent
can push and sign. A worktree folder's common directory is mounted writable at
its own path so the checkout's `.git` file resolves. `fetch` refuses an
unprotected container, since its work is already in your folder. `container
list` shows `unprotected` in `MODE`. [SECURITY.md](SECURITY.md) says when to
choose it.

**Isolated** (`--mode isolated`) never shares your folder with the container.
On first create, `dev` copies it into a volume the container owns: the working
tree as it is — uncommitted changes, untracked and ignored files, so `.env` and
`node_modules` come along — and the repository rebuilt from a git bundle, with
the branch you have checked out and your `origin` URL. Nothing of your `.git`
itself is copied, so neither its config nor its hooks reach the container. The
project's lifecycle commands (`postCreateCommand` and the rest) run after the
copy, so an install step finds the project there. The image needs git for this.

The agent then commits, branches and rebases as it would anywhere, and pushes
and signs through the ssh relay. Bring its work home with
[`dev container fetch`](#container-alias-c):

```sh
dev container fetch api
git log --oneline main..api/agent-work   # review before you merge
```

Nothing the container does reaches your folder or your git, so isolated mode
covers everything guarded does not. What it costs: you do not see the agent's
edits on your machine until you fetch, and the volume is the only copy of its
work until then. `dev container remove` refuses while the container holds
changes nobody committed, or a branch that is not merged into one of your
branches or pushed to a remote: a fetched `api/<branch>` alone does not count.
Once the check passes, `remove` deletes the `api/*` refs `fetch` wrote.
`--force` removes the container anyway and keeps those refs. `rebuild` keeps
the volume.

**Containers created before modes** keep the guard they were created with:
`.git` writable, with `.git/config` read-only as a single file and `.git/hooks`
a copy only the container sees. That guard has two known gaps — a git command
on your host that writes repository configuration (`push -u`, `remote add`, your
editor publishing a branch) lifts it until the container restarts, and on
macOS a write to `.git/CONFIG` gets past it — and, for a project that moves its
workspace, it only fingerprints `.git` around each command. Recreate such a
container in a mode.

### Changing a container's mode

`dev container rebuild NAME --mode MODE` recreates a local container in another
mode. Each allowed change, and what it keeps:

| From \ To | guarded | unprotected | isolated |
|---|---|---|---|
| guarded | no-op | yes | yes, one way |
| unprotected | yes | no-op | yes, one way |
| isolated | no | no | no-op |

Asking for the current mode changes nothing about the mode and the rebuild goes
ahead. Everything else is exit 2 and touches nothing: leaving isolated (bring
the work home with `dev container fetch` and create a new container), any change
on a container created before modes or with `--no-folder`, `guarded` or
`unprotected` on the k8s provider, and `--mode guarded` on a project that sets
its own `workspaceMount`. Every folder is placed again for the new mode and the
set is checked as `create` checks it, so a set the new mode refuses is exit 2.
`--mode` combines with `--add-folder` and `--remove-folder`. A change of mode is
printed, as `container api rebuilt (guarded -> unprotected)`, and recorded in the
audit log. The mode switch itself is not configuration drift; a change to the
project's own `devcontainer.json` made at the same time still is.

The common use is to open a guarded container up for a while, then close it:

```sh
dev container rebuild api --mode unprotected   # open up for a stack of PRs
dev container rebuild api --mode guarded       # guarded again
```

Switching to guarded protects from then on and undoes nothing: whatever the
container wrote to `.git` while it was unprotected is still there. Read
`.git/config` and the hooks before you trust the folder again. A rebuild
replaces the container, so a running agent session stops; `start-agent` resumes
where the agent keeps its own state.

A switch into isolated copies each folder into a volume as it is at that moment,
uncommitted and untracked files included, exactly as the first create of an
isolated container does, then runs the lifecycle commands. If `up` or the copy
fails, `dev` removes the new container and volumes, returns the original error
and keeps the old mode: rerun the command, or `rebuild` for the old container
back. If only a lifecycle command fails, the container is already isolated and
its volume holds the copy, so the mode is recorded as isolated. A volume left
from an earlier isolated life is exit 1, naming it.

The mode is recorded only after the rebuild succeeds, never by `start` or
`exec`. The audit log's `rebuild` record carries `mode_from` and `mode_to`.

### Keep an agent's plugins across a rebuild

A rebuild replaces the container filesystem, and on the local provider that is
where an agent keeps its configuration. Plugins, marketplaces, MCP servers and
anything you set with `git config --global` go with it:

```
❯ dev container exec api -- claude plugin marketplace list
No marketplaces configured.
```

New containers put that configuration on a volume instead, so there is nothing
to turn on:

```sh
dev container create api --folder ~/code/api
```

`--no-persist-state` opts out, and containers created before this existed stay
as they were — `dev container list` shows which is which under STATE.

It covers Claude Code, Codex, goose, Hermes, omp and opencode, each pointed at
its own directory on the volume by the variable it documents for the purpose —
`CLAUDE_CONFIG_DIR`, `CODEX_HOME`, `GOOSE_PATH_ROOT`, `HERMES_HOME`,
`PI_CODING_AGENT_DIR`, `OPENCODE_CONFIG_DIR` — plus a global gitconfig at
`GIT_CONFIG_GLOBAL`. Set any of those as a workspace
setting and yours wins.

**Credentials do not go on the volume.** Agents read those from the workspace's
settings, resolved on every command:

```sh
dev workspace set ANTHROPIC_API_KEY keychain:anthropic
```

That is deliberate: a container runs programs that execute code on their own, so
nothing worth stealing should rest in one. The volume holds configuration. If
you log in interactively inside the container instead, the token that login
writes *will* persist there — that is your call to make, not something `dev`
does for you.

It is fixed at create, because a rebuild must not be able to change what a
container is mounted on. To change it, `remove` and `create` again. The volume
is removed with the container and survives everything else, including
`rebuild`.

One asymmetry worth knowing: for **opencode**, `OPENCODE_CONFIG_DIR` carries its
agents, commands, modes, plugins, skills and themes, but its `auth.json` lives
elsewhere and is not on the volume — so an opencode login does not survive a
rebuild, where a Claude Code one would. That is the tools differing, not `dev`
treating them differently.

On k8s all of this already worked — the pod's home directory lives on the PVC —
and a third subPath there carries the same paths, so the two providers behave
identically.

### Declare a project's agent setup

The state volume keeps what you install in one container across its rebuilds.
It does nothing for the next container, unless you recreate one of the same
name after `container remove --keep-state`. To stop typing the same `claude plugin
install` in every new one, declare it in the project:

```yaml
# .devcontainer/agents.yaml
version: 1

skills:                       # every installed agent gets these
  - path: ./skills/our-conventions          # relative to this file
  - git: https://github.com/obra/superpowers
    ref: v6.4.1
    paths:                                  # or path: for a single skill
      - skills/brainstorming
      - skills/writing-plans

mcp:                          # and these
  context7:
    command: npx
    args: ["-y", "@upstash/context7-mcp"]
    env:
      CONTEXT7_API_KEY: ${CONTEXT7_API_KEY}

claude:
  marketplaces:
    claude-plugins-official: anthropics/claude-plugins-official
  plugins: [superpowers@claude-plugins-official]
opencode:
  plugins: [opencode-wakatime]
```

```sh
dev workspace set CONTEXT7_API_KEY keychain:context7
dev container create api --folder ~/code/api
```

`create` applies the file once the container is running — Claude Code through
its own CLI, opencode, hermes, goose and omp by writing their config files —
and `rebuild` applies it again. `start` does not: like a `devcontainer.json`, an edit waits
for a rebuild. After `create --no-start`, the first `start` applies it. An
`opencode.config_file` replaces the container's `opencode.json` when it is
applied; without one, the declared entries are merged into the existing file.

- **Top level vs. per agent.** `skills` and `mcp` at the top reach every agent
  installed in the container; each agent's own section adds more. `plugins`
  exists only under `claude` and `opencode`, `marketplaces` only under `claude`.
  hermes, goose and omp have no plugins. A per-agent MCP server with a top-level server's name
  replaces it for that agent.
- **An opencode document can be the whole file.** `opencode.config_file` names
  a JSON or JSONC document, relative to this file or absolute; `~` is not
  expanded. On create and on every rebuild it replaces the container's
  `opencode.json`, then the `plugins` and `mcp` entries declared here are added.
  The document is authoritative: edit it and rebuild, and anything you added to
  the container's copy — or deleted from this file — is gone at that rebuild.
  Without `config_file`, the existing merge behavior stands.
- **One repository, several skills.** `paths` lists subdirectories of a git
  skill, each named after its last segment; `path` takes one. The repository is
  cloned once per agent, and skills from the same repository and `ref` share
  that clone even across entries. If any path lacks a `SKILL.md`, none of that
  repository's skills is replaced.
- **`${NAME}` is a reference, never a value.** The file is committed, so `dev`
  never substitutes it; each agent resolves it when it starts, from the
  workspace's settings. A reference no setting defines is a warning. An
  opencode `config_file` uses opencode's own `{env:NAME}` for the same thing;
  both read the same workspace settings.
- **goose resolves fewer references.** It expands `${NAME}` only in a remote
  server's `url` and `headers`, and in a local server's `env` only as
  `KEY: ${KEY}`; `dev` hands those names to goose as `env_keys`, read from the
  container's environment. A reference anywhere else — in `command`, `args`,
  or an `env` value of another shape — fails the apply naming the server.
  Declare a goose-shaped server of the same name under `goose.mcp` to replace
  it for goose.
- **An agent the container lacks is skipped with a warning**, so one file works
  across containers with different tools. A step that fails — a plugin that
  does not exist, a marketplace that cannot be reached — fails the command; the
  container stays running and the next `start` retries.
- **Nothing is removed, unless an opencode `config_file` says so.** A declared
  entry or skill directory is replaced; a plugin you drop from the file stays
  installed until the container is recreated. Things you added by hand are left
  alone. A `config_file` document is the exception: it replaces the whole file,
  so a key removed from it disappears at the next rebuild.
- **`dev` only reads the file.** It never writes into the project.

[`docs/agents.sample.yaml`](agents.sample.yaml) lists every key the file
accepts, with a comment on each; copy it and delete what you do not need.

`--agent-config PATH` applies another file instead — one in your dotfiles, say,
which also gives a `--no-folder` container something to apply — and
`--no-agent-config` applies none. The choice is fixed at create, so `rebuild`
reads the same file without being told again.

Both providers support this; on k8s (experimental) the steps run through
`kubectl exec`.

#### An opencode config document

opencode takes more than plugins and MCP servers: providers, models, agent
overrides, permissions. Point `opencode.config_file` at a JSON or JSONC
document and `dev` puts it at `opencode.json` for you:

```yaml
# .devcontainer/agents.yaml
version: 1
opencode:
  config_file: ./opencode.json        # next to this file
  plugins:
    - superpowers@git+https://github.com/obra/superpowers.git
```

```jsonc
// .devcontainer/opencode.json
{
  "$schema": "https://opencode.ai/config.json",
  "model": "litellm/deepseek-v4.1-flash",
  "providers": {
    "litellm": {
      "name": "LiteLLM",
      "package": "@opencode/ai/providers/openai-compatible",
      "settings": {
        "baseURL": "{env:LITELLM_BASE_URL}/v1",
        "apiKey": "{env:LITELLM_API_KEY}"
      },
      "compatibility": { "cacheFormat": "anthropic" },
      "models": {
        "claude-opus-5-5": {
          "name": "Claude Opus 5.5",
          "limit": { "context": 1000000 },
          "cost": {
            "input": 4,
            "output": 20,
            "cache": { "read": 0.2 }
          }
        },
        "claude-sonnet-5-5": {
          "name": "Claude Sonnet 5.5",
          "limit": { "context": 1000000 },
          "cost": {
            "input": 2,
            "output": 10,
            "cache": { "read": 0.2 }
          }
        },
        "claude-haiku-5-5": {
          "name": "Claude Haiku 5.5",
          "limit": { "context": 1000000 },
          "cost": {
            "input": 0.1,
            "output": 0.5
          }
        },
        "deepseek-v4.1-flash": {
          "name": "DeepSeek 4.1 Flash",
          "limit": { "context": 1000000 },
          "cost": {
            "input": 0.3,
            "output": 1.2,
            "cache": { "read": 0.003 }
          }
        }
      }
    }
  },
  "agents": {
    "title": { "model": "litellm/deepseek-v4.1-flash" }
  }
}
```

That is the V2 shape: `providers` with a `package`, `settings` and `models`,
and `agents.title.model` for the small model opencode uses for titles. Each
model carries `limit.context: 1000000` — opencode needs it to know when to
compact — and a `cost` in USD per million tokens, where `cache.read` is the
cached-input price; omit `cache` for a model that does not charge for cached
input. `compatibility.cacheFormat: "anthropic"` says the proxy speaks
Anthropic-style cache markers; drop it if yours does not.

`{env:NAME}` is opencode's own reference syntax, resolved from the workspace
setting when opencode starts, so no token is in the file. The example appends
`/v1` to the host, so the setting names the host only:

```sh
dev workspace set LITELLM_BASE_URL https://litellm.example
dev workspace set LITELLM_API_KEY keychain:litellm
```

The document is authoritative. `dev` replaces the container's `opencode.json`
with it on create and on every rebuild, then adds the declared `plugins` and
`mcp` entries. Edit this file and rebuild; editing the copy inside the
container is lost at the next rebuild, and a key you delete here is gone then
too. The file is read and validated on the host before the container is
created or recreated, so a missing or malformed document fails the command
before anything changes. Comments and trailing commas are accepted here; the
copy written to the container is plain JSON.

### Commit a devcontainer.json that also works under dev

A project's own `.devcontainer/devcontainer.json` can name a mount at
`/var/dev-state` — a plain `source=dev-cli-state` volume is enough — and stay
correct for VS Code, which never sees anything else. While `dev` drives, it
reads that file, replaces whatever is mounted at `/var/dev-state` with the
per-container volume (`dev-<workspace>-<container>-state`), and passes the
merged result on both `up` and `exec`; nothing about the replacement is
stored, so editing the project file takes effect on the next command. A
project mounting something of its own elsewhere is untouched — only
`/var/dev-state` is ever replaced. (For a `dockerComposeFile` project, see
`--no-persist-state` under [`create`](#container-alias-c) — the mount does not
reliably apply there.)

Plainly: **a container opened directly in VS Code gets no workspace
settings.** A workspace setting is stored as a spec — `keychain:NAME`,
`keyring:NAME`, `op://…` — and resolved to a value fresh on every `dev`
command; no field in a `devcontainer.json` can call that resolver. Opened
outside `dev`, the container starts, the agents have their state volume, and
the secrets are simply absent.

### Query a cluster from inside a container

An agent sometimes needs to read a cluster — the pods behind a change, the
events behind a failing rollout. `--kube-token` gives it `kubectl` access as a
ServiceAccount you choose, with a token that expires on its own.

This works the same on both providers and has nothing to do with the
experimental k8s provider: the cluster you query and the engine the container
runs in are unrelated.

Make the ServiceAccount first, with only the access you mean to give. A
read-only one in a single namespace:

```sh
kubectl -n team-a create serviceaccount reader
kubectl -n team-a create rolebinding reader-view --clusterrole view --serviceaccount team-a:reader
```

Then pass the flag to `shell`, `exec` or `start-agent`:

```
$ dev container start-agent api --kube-token
context: prod-eu
namespace: team-a
service account: reader
duration, empty for kubectl's default (1h): 4h
dev: token for team-a/reader on prod-eu expires at 19:42 (4h0m0s)
```

With `fzf` installed on the host, the first three questions are fzf lists of
what your kubeconfig and the cluster offer. Without it, the choices are listed
and you type one. A list the cluster will not give you — RBAC often forbids
listing ServiceAccounts — becomes a free-text question, since you may know the
name without being allowed to list it. The questions are asked every time.

`dev` mints the token on the host with `kubectl create token`, writes a
kubeconfig holding it to `/tmp/dev-kube/config` in the container, and runs the
command with `KUBECONFIG` pointing there. The kubeconfig carries the token and
nothing else of yours: your own client certificates and exec plugins never leave
the host. The container needs `kubectl`; `dev` warns when it has none, and does
not install it.

**Refreshing.** When the token expires, `kubectl` in the container starts
answering `Unauthorized`. Mint a new one from the host:

```sh
dev container exec api --kube-token -- true
```

`kubectl` rereads its kubeconfig on every call, so the session already running
— the agent you started four hours ago — picks up the new token on its next
call, without a restart.

**The duration.** 1h is kubectl's default, not a limit. The cluster's limit is
the API server's `--service-account-max-token-expiration`; upstream sets none,
but a managed cluster may, and a cluster that caps below your request issues a
shorter token without refusing. `dev` reads the token's real expiry and says so:

```
dev: asked for 4h0m0s, the cluster issued 1h0m0s; its maximum is lower
```

**The last mint wins.** There is one kubeconfig per container. A later
`--kube-token` that picks a different ServiceAccount changes the identity of
every session already using it — a read-only session becomes whatever the new
account can do. Pick the same account when you refresh.

Only commands run with the flag get `KUBECONFIG`. A plain `shell` afterwards
does not, though the file is still there; on a k8s-provider pod that keeps it on
the pod's own in-cluster credentials. Those are the token of the provider's
`serviceAccount` — the namespace's `default` account when unset, which holds no
permissions unless someone has bound some to it. Leave that account unbound,
and `--kube-token` and `--kube-context` stay the only ways a container gains
cluster access.

### Give a container your own access to a cluster

Sometimes a ServiceAccount is not enough: the agent needs to do what you can do
on a cluster, for a while. `--kube-context` copies the contexts you pick from
your kubeconfig — their clusters and your credentials for them — into the
container. The other contexts in your kubeconfig, and their credentials, stay
on the host.
That is the difference from running the agent on your laptop, where it reaches
all of them.

Prefer `--kube-token` when it will do. What `--kube-context` hands over is
**your identity** on each cluster, and a client certificate or static token in
it **does not expire on its own**. Removing it is your job:

```
$ dev container start-agent api --kube-context
contexts, comma-separated [prod-eu]: prod-eu
dev: copied context prod-eu into api; remove it with: dev container kube-clear api
...
$ dev container kube-clear api
removed the kubeconfig from api
```

The flag alone asks which contexts, with `fzf` when it is installed (tab marks
several) or as a comma-separated list at the plain prompt.
`--kube-context=NAME` names one and asks nothing, so it works without a
terminal; the `=` is required, and `--kube-context NAME` is exit 2. Name more
with a comma list, `--kube-context=prod-eu,staging`, or by repeating the flag,
`--kube-context=prod-eu --kube-context=staging`; a name given twice is copied
once. The bare flag together with a named one is exit 2.

```
$ dev container start-agent api --kube-context=prod-eu,staging
dev: copied contexts prod-eu, staging into api; remove it with: dev container kube-clear api
```

All of them go into one kubeconfig, and the first named is its
`current-context`, so a plain `kubectl` in the container talks to that one and
`kubectl --context staging` to the other. Each context is read on the host
before anything starts, so a mistyped name fails without starting the
container. It works on `shell`, `exec`, `start-agent` and
`start-agent-team`, and not together with `--kube-token`.

`dev` runs `kubectl config view --minify --flatten` for each context on the
host, so certificate data is inlined rather than left as host paths, merges the
results, and writes them to the same `/tmp/dev-kube/config` as `--kube-token`. `KUBECONFIG`
points there only for commands run with the flag. `dev` warns, and copies
anyway, when the context:

- **authenticates through an exec plugin** (`aws`, `gke-gcloud-auth-plugin`,
  `kubelogin`): the container needs that command and a login of its own for it.
- **names a host file** in its user (`tokenFile`, a certificate path): that path
  means nothing in the container.

`kube-clear` removes the file. Sessions started with the flag lose cluster
access on their next `kubectl` call. The credential itself stays valid at the
cluster; `kube-clear` removes only the container's copy. A rebuild discards the
file too, since it lives outside the state volume, but stopping the container
does not: on the local provider it is there again after `start`.

**One file, two flags.** `--kube-token` and `--kube-context` write the same
file, so the last one wins for every session using it. A `--kube-context` after
a `--kube-token` turns every token session into your full identity.

### Run a workspace in Kubernetes

> The k8s provider is **experimental**. It works, but its configuration and
> behaviour may change without a migration path. See
> [the README](../README.md#the-k8s-provider-experimental) for what it does and
> the parts that bite.

```sh
dev provider configure prod --kind k8s      # prompts, defaulting from kubeconfig
dev workspace init cloud --provider prod
dev workspace use cloud
dev container create api --folder ~/code/api
```

Two things to do before the first create: log the builder in to your registry
(`docker login ghcr.io`), and, if the image will be private, create a pull
secret in the namespace and name it with `--image-pull-secret`.

Your files are a **copy**, not a mount. `create` streams the folder in once, and
that is the only time `dev` writes to the container's workspace. From then on
the container's copy is the live one — an agent has been working in it, and
nothing you run from the host will overwrite that in either direction.

Getting later changes across is yours to arrange, the way it would be between
any two machines: commit and push from one, pull on the other.

```sh
dev container exec api -- git pull
```

`dev container sync api` pushes your workspace *settings*, not your files. See
[Add a secret and rotate it](#add-a-secret-and-rotate-it).

### See what ran, and when

Every container `dev` creates, rebuilds, starts, stops or removes, every command
it runs in one, every kube token it mints or kube context it copies and every
ssh agent relay it opens is
written to an audit log on the host, beside the database. No container can
reach it, so an agent cannot edit the record of what it did.

```sh
dev audit                                # everything, oldest first
dev audit --container api --since 24h    # one container, the last day
dev audit --event exec,start-agent       # only commands that ran
dev audit --json | jq 'select(.exit_code != 0)'
```

```
2026-10-08 14:02:11  personal/api  create       folder
2026-10-08 14:02:40  personal/api  start
2026-10-08 14:03:05  personal/api  kube-token   sa reader in team-a (dev-cluster), expires 15:03
2026-10-08 16:15:52  personal/api  start-agent  claude, exit 0, after 2h12m47s
2026-10-08 16:15:52  personal/api  relay        clean after 2h12m47s
2026-10-09 10:13:09  personal/api  relay        clean after 22h41m32s, recovered from 1 drop
```

It records names, never values: the command you typed, setting names, the
ServiceAccount a token was minted for — never a setting's value, an environment
variable's value, or a token. It is the place to start when deciding what to
revoke after a container has had something it should not.

A removed container's history stays: the log outlives `container remove` and
`workspace remove`, and `dev audit --container NAME` reads it for a container
that no longer exists. A command that runs for a long time is recorded once it
ends, so a session cut off by the host going down leaves no record of itself.

What the log cannot see is what an agent did *inside* a session — that is the
agent's own transcript.

### Clean up

```sh
dev container remove scratch        # engine object and record, volumes included
dev container remove scratch --keep-state   # same, but the state volume stays
dev workspace remove personal       # refused while it still holds containers
dev provider remove local           # refused while a workspace still names it
```

The refusals are the point: removing a workspace that still holds containers
would leave them running on the engine with nothing that knows their names.
Remove the containers first.

`container remove --force` drops the record even when the engine removal fails,
which is how you clean up after an engine that no longer exists.

`container remove --keep-state` removes the container and its workspace volume
but leaves the agent-state volume (`dev-<workspace>-<container>-state`) and
prints `kept volume <name>`. Creating a container with the same name in the
same workspace mounts that volume again, with the plugins, settings and team
runs it held. A container made with `--no-persist-state` has nothing to keep;
the command says so and removes it as usual. The flag is local-only: on the
experimental k8s provider the state shares the workspace's claim, so the
command refuses it before removing anything. The kept volume is yours to
delete with `docker volume rm`.

## Troubleshooting

**`no active workspace; run: dev workspace use NAME`** — every container command
acts on one workspace. Set the active one, or pass `--workspace NAME`.

**`… would mount everything under it`** — `create` was run from your home
directory or `/`, or given one as `--folder`. With no `--folder`, `create` uses
the checkout of the worktree named NAME when the workspace has one, and
otherwise the current directory: `cd` into the project first, or pass
`--folder PATH`.

**`no devcontainer config in …`** — the folder ships none. Add `--generate`, or
run it at a terminal and accept the offer.

**`a local container takes its settings on every command; nothing to push`** —
`sync` on the local provider. Not an error: it exits 0, and the settings are
already current in every process `dev` starts.

**A rebuild did not pick up my new image (k8s)** — it should: `rebuild` bumps an
annotation on the pod template, because the tag never changes and nothing else
would make a new image visible. If it genuinely did not, check the push
succeeded.

**`image platform (linux/amd64) does not match the expected platform
(linux/arm64)`, or `uname -m` prints `x86_64` on Apple Silicon** — a local
container built from an amd64 image under emulation, typically after a k8s build
moved the base image's tag. `create` and `rebuild` now build for the engine's
own platform, so a rebuild fixes it. If you set `DOCKER_DEFAULT_PLATFORM`
yourself, `dev` passes it through and you get the platform you asked for.

**`exec format error` in a k8s pod** — an arm64 image landed on an amd64 node.
The build targets `linux/amd64` by default; if your nodes are arm64, set
`--platform linux/arm64` on the provider.

**`ImagePullBackOff`** — the nodes cannot read the registry. Create a pull secret
in the namespace and name it with `--image-pull-secret`.

**Permission denied writing into a folderless container's workspace** — should
not happen: the generated configuration chowns the volume to the remote user
once, at create. If you see it, the `postCreateCommand` did not run — check
`dev container logs NAME`.

**`agents.yaml: hermes is not installed in this container; skipping it`** —
the file declares something for an agent the image does not have. Add the agent
to the project's `devcontainer.json` (or `--tools hermes` for a generated one)
and rebuild, or ignore it if this container is not meant to run that agent.

**`claude: marketplace NAME: the command succeeded but the change is not
visible afterwards`** — the key under `marketplaces` is not the name the
marketplace gives itself. `dev container exec NAME -- claude plugin marketplace
list` shows the real one; use it as the key.

**My agent's plugins are gone after a rebuild** — the container does not
persist its state, which means it predates the volume becoming the default, or
it was created with `--no-persist-state`. `dev container list` says which under
STATE. It is fixed at create, so turning it on means `remove` and `create`
again; that destroys the container's work, so move anything you need off it
first.

**My opencode login is gone after a rebuild, but my plugins are not** —
expected. `OPENCODE_CONFIG_DIR` moves opencode's configuration onto the volume;
its
`auth.json` sits outside that directory and stays in the container filesystem.
Credentials are meant to come from workspace settings, not from the volume.

**`no SSH agent on this host: SSH_AUTH_SOCK is not set`** — the workspace
forwards the agent and there is nothing to forward. Start one and add a key:
`eval "$(ssh-agent -s)" && ssh-add`. Reported here rather than left to fail
inside the container, where it surfaces as `error fetching identities:
communication with agent failed` and says nothing about your machine.

**`Permission denied (publickey)` even with `--ssh-forward`** — check the agent
is reachable from inside: `dev container exec NAME -- ssh-add -l` should list
your keys. If it does, the key it lists is not one the forge accepts. If it
lists nothing, the agent on your machine is empty — `ssh-add` there first.

**git works under `dev` but not in a shell I opened another way** — expected.
The relay lives for the length of a `dev` command, so a shell started with
`docker exec` or `kubectl exec` has no agent to reach. Use `dev container shell`.

**`the ssh agent relay stopped unexpectedly and could not be restarted; commits
will not sign`** — the relay's exec channel collapsed while the command was still
running, and no replacement came up within five minutes. `dev` restarts a
dropped relay by itself, on the same socket path, so the `SSH_AUTH_SOCK` your
agent was started with keeps working and nothing needs restarting. A git command
that runs in the gap fails, and the next one works. The usual cause is a laptop
sleeping through a long session or Docker Desktop restarting, and both normally
recover on the first retry. This message means the engine stayed unreachable:
check that the container is still running, then restart the `dev` command.
`dev audit --event relay` shows every drop, as `recovered from 1 drop` or
`down since 2026-10-09 23:14`.

**My commits arrive unverified** — signing uses the agent's *first* key, and an
agent holding several gives no indication which you meant. Check with
`ssh-add -L | head -1`; if that is not the key your forge knows, reorder your
`ssh-add` calls or run an agent holding only that key.

**`gpg.ssh.allowedSignersFile needs to be configured`** — from
`git log --show-signature`, and not a failure: the commit is signed and your
forge will verify it. Only *local* verification needs a file mapping emails to
public keys, which `dev` does not write because the mapping is yours to decide.

**`GIT_CONFIG_COUNT is set for this workspace; not configuring commit signing`**
— you have set git's environment-based configuration yourself. Both would arrive
as the same variables and the last would win, so `dev` leaves yours alone rather
than silently replacing it. Add `gpg.format`, `user.signingkey` and
`commit.gpgsign` to your own pairs if you want signing too.

**Everything looks wrong and I want to start over without losing my real state**
— point `DEV_STATE` somewhere else:

```sh
DEV_STATE=$(mktemp -d) dev workspace list
```

## Command reference

Every container and workspace-scoped command accepts `--workspace NAME`,
defaulting to the active workspace.

With the generated completion script loaded (`dev completion bash|zsh|fish`,
see the README), `dev` completes subcommands, flags, and the names of existing
workspaces, containers and worktrees. `--workspace` scopes the container and
worktree names, so give it before the name you are completing; `dev audit`
is the exception, offering every workspace's containers unless `--workspace`
is given, because its log spans them all.

Exit codes: `0` success, `1` the work failed, `2` the request was malformed,
`3` something named does not exist.

Top-level commands have short aliases: `dev p` (provider), `dev ws`
(workspace), `dev c` (container), `dev d` (diff), `dev wt` (worktree) and
`dev a` (audit). They are exact spellings, not prefixes — no other abbreviation
resolves — and the canonical name stays primary in the blocks below. Subcommands
have no aliases.

### provider (alias: p)

```
dev provider configure NAME --kind local
dev provider configure NAME --kind k8s [--context CTX] [--namespace NS]
                                       [--registry PREFIX] [--platform linux/amd64]
                                       [--storage-size 1Gi] [--storage-class SC]
                                       [--service-account SA] [--image-pull-secret NAME]
dev provider list
dev provider remove NAME
```

| Flag | Applies to | Meaning |
|---|---|---|
| `--kind` | both | `local` or `k8s`. Cannot change after creation. |
| `--context` | k8s | kubeconfig context; default is the current one |
| `--namespace` | k8s | must already exist; `dev` creates no namespaces |
| `--registry` | k8s | prefix images are pushed to and pulled from; required |
| `--platform` | k8s | what to build for; default `linux/amd64` |
| `--storage-size` | k8s | PVC size per container; default `1Gi` |
| `--storage-class` | k8s | optional; default is the cluster's |
| `--service-account` | k8s | optional; default is the namespace's |
| `--image-pull-secret` | k8s | optional; needed when the image is private |

`configure` changes only the settings you name and leaves the rest as they were.
Pass `-` as the value of an optional k8s setting to clear it. At a terminal it
prompts for whatever the flags left empty; run from a script, a missing required
setting is an error naming the flag rather than a question nobody will see.

The kind cannot change. Workspaces go on naming the provider and their
containers stay in the engine they were created in, so a flip would leave
records pointing at an engine that has never heard of them. Remove and configure
again instead — `provider remove` refuses while a workspace names it, which is
what makes that route safe.

### workspace (alias: ws)

```
dev workspace init NAME --provider NAME [--ssh-forward]
dev workspace init NAME --from WORKSPACE [--provider NAME] [--ssh-forward]
dev workspace use NAME
dev workspace list
dev workspace set KEY SPEC
dev workspace unset KEY
dev workspace show NAME
dev workspace ssh-agent on|off NAME
dev workspace buzz-binary [--arm64 FILE] [--amd64 FILE] [--workspace NAME]
dev workspace remove NAME
```

`--ssh-forward` lets containers reach the ssh agent on your machine, for the
length of each `dev` command, and signs commits with its first key. See
[Push to git from inside a container](#push-to-git-from-inside-a-container).
Change it afterwards with `dev workspace ssh-agent on NAME` or
`dev workspace ssh-agent off NAME`; the new default applies from the next
command. A single command can still override it with `--ssh-agent` or
`--no-ssh-agent`.

`--from` starts a workspace as a copy of another: the same provider, the same
`--ssh-forward` choice, and every setting. `--provider` and `--ssh-forward`
given alongside it override what is copied, which is how to put one set of
settings on a second provider:

```sh
dev workspace init staging --from personal --provider prod
```

The provider is shared, not duplicated — a later `provider configure` changes
it for both workspaces. Settings are copied as specs, never resolved, and after
the copy each workspace's settings change independently. Containers are not
copied.

| Spec | Resolved by |
|---|---|
| `literal:https://example.invalid` | used as written |
| `keychain:SERVICE` | `security find-generic-password -a "$USER" -s SERVICE -w` |
| `keyring:SERVICE` | `secret-tool lookup service SERVICE` |
| `keyring:KEY=VALUE[,KEY=VALUE…]` | `secret-tool lookup KEY VALUE …` |
| `op://vault/item/field` | `op read` |

`show` names its workspace outright rather than defaulting to the active one:
it is the command you read before trusting what a container will launch with,
and it should not depend on a pointer set somewhere else. It prints specs, never
values.

`buzz-binary` (experimental) names the host files holding the `buzz` CLI, one
per container architecture, since `block/buzz` publishes no Linux build. A
container mounts the file for its own architecture, read-only, at
`/usr/local/bin/buzz` when it is created or rebuilt, so a change applies only
then; it is not configuration drift. The architecture is the engine's, or
`DOCKER_DEFAULT_PLATFORM` when set. A file that is missing or is not a 64-bit
Linux ELF for its architecture is refused when set and again at create and
rebuild, by name. No file for the container's architecture means no mount. With
no flag it prints what is set; an empty value (`--amd64 ''`) clears one. A
Kubernetes workspace refuses it: a pod has no host mounts, so put `buzz` in the
image.

`remove` is refused while the workspace holds containers, running or not.
Removing the active workspace leaves none active rather than a dangling pointer.

### container (alias: c)

```
dev container create NAME [--folder PATH]...
                         [--mode guarded|unprotected|isolated] [--generate | --config PATH] [--tools LIST] [--no-persist-state]
                         [--agent-config PATH | --no-agent-config] [--no-start]
                         [--allow-privileged]
dev container create NAME --no-folder [--tools LIST] [--no-persist-state]
                         [--agent-config PATH | --no-agent-config] [--no-start]
dev container create NAME --from SOURCE [--folder PATH | --no-folder] [--tools +ID,-ID]
                         [--copy image,state] [--no-persist-state]
                         [--agent-config PATH | --no-agent-config] [--no-start]
dev container list [--all] [--timeout DURATION]
dev container start NAME
dev container stop NAME
dev container remove NAME [--force] [--keep-state]
dev container rebuild NAME [--no-cache] [--tools LIST] [--accept-config]
                          [--add-folder PATH]... [--remove-folder PATH]...
                          [--mode guarded|unprotected|isolated]
dev container logs NAME [-f]
dev container shell NAME [--kube-token|--kube-context[=CONTEXT[,CONTEXT...]]] [--ssh-agent|--no-ssh-agent] [--workdir PATH]
dev container exec NAME [--kube-token|--kube-context[=CONTEXT[,CONTEXT...]]] [--ssh-agent|--no-ssh-agent] [--workdir PATH] -- CMD [ARGS...]
dev container kube-clear NAME
dev container start-agent NAME [--agent claude|codex|goose|hermes|omp|opencode] [--agent-name NAME] [--workdir PATH] [--kube-token|--kube-context[=CONTEXT[,CONTEXT...]]] [--ssh-agent|--no-ssh-agent] [-- ARGS...]
dev container start-agent-team NAME --lead claude|opencode [--lead-model MODEL|TIER]
                                --workers claude|opencode --worker ROLE[=MODEL|TIER]...
                                [--tier TIER=MODEL]...
                                [--worker-max-turns N] [--worker-timeout DURATION]
                                [--agent-name NAME] [--workdir PATH] [--kube-token|--kube-context[=CONTEXT[,CONTEXT...]]] [--ssh-agent|--no-ssh-agent] [-- ARGS...]
dev container acp [NAME] [--workspace W] [--agent claude|codex|goose|hermes|omp|opencode] [--pass-env NAME]...
                       [--integration buzz] [--ssh-agent|--no-ssh-agent] [--trace FILE] [--print-harness]
                       [-- COMMAND [ARGS...]]
dev container team list NAME [--run ID]
dev container team logs NAME [--run ID] [--task ID] [-f]
dev container team tier set TOOL TIER=MODEL [TIER=MODEL...]
dev container team tier unset TOOL TIER [TIER...]
dev container team tier list [TOOL]
dev container sync NAME
dev container fetch NAME
dev container tools
dev container config show NAME
```

**`create`** takes `--folder PATH` or `--no-folder`, never both. With neither,
the folder is the checkout of the worktree named NAME when the workspace has
one, and otherwise the current directory. `create` prints which one it used,
as `using <path> (worktree NAME)` for a worktree. If that worktree's checkout
is gone, `create` fails and names the worktree: remove the record with
`dev worktree remove NAME`, or pass `--folder`. `--no-folder` never looks up a
worktree.
The host's root and your home directory are refused as a folder: either would
mount everything under it. `--folder` may be repeated: the first is the
primary, and the rest are extra folders (see
[Work across several repositories at once](#work-across-several-repositories-at-once)).

| Flag | Meaning |
|---|---|
| `--folder` | host folder holding the project; bind-mounted on local, copied in on k8s. Repeatable: the first is the primary, each other appears at `/workspaces/<basename>`. Default: the checkout of the worktree named NAME if the workspace has one, otherwise the current directory |
| `--mode` | `guarded`: the folder live, `.git` read-only; `unprotected`: the folder live, `.git` writable (local only); `isolated`: a copy the agent owns. Default `guarded` on local, `isolated` on k8s. Change it later with `rebuild --mode` |
| `--no-folder` | no host directory at all; work lives in a volume `dev` owns |
| `--generate` | render a base Ubuntu configuration when the folder ships none |
| `--tools` | comma-separated catalog tools for a generated container |
| `--config` | use this `devcontainer.json` or `.devcontainer.json`, which may live outside the folder, instead of the folder's own (warns when it shadows one). Not with `--generate`, `--no-folder` or `--tools`. See [Use a devcontainer.json kept outside the project](#use-a-devcontainerjson-kept-outside-the-project) |
| `--no-persist-state` | do not give the container a volume for its agents' configuration |
| `--agent-config` | apply this agents.yaml instead of the project's `.devcontainer/agents.yaml` |
| `--no-agent-config` | apply no agents.yaml, even if the project has one |
| `--from` | start from another container's settings in this workspace: its tools if it is generated, its state and agents.yaml choices always |
| `--copy` | with `--from`: `image` reuses the image SOURCE was created from, `state` copies SOURCE's state volume, `image,state` both. Local provider only; refused when SOURCE or the new container is isolated |
| `--no-start` | record the container without starting it |

The mode is chosen at create and changed only by `rebuild --mode`; see
[What a container can do to your git](#what-a-container-can-do-to-your-git). A
`--no-folder` container takes no mode. `--mode guarded` or `--mode unprotected`
on a k8s workspace is exit 2, since a pod cannot mount your folder live. A
local `create --mode unprotected` prints a warning naming
`rebuild --mode guarded`.

Extra folders are refused, exit 2, when one is given twice, lies inside another
folder or inside a guarded primary's repository, or would appear at the same
container path as another — the message names both. More than one `--folder`
on the experimental k8s provider, or alongside `--no-folder`, is exit 2 too.
`--from` never carries folders: this command's `--folder` flags decide them.

With `--from` on a generated source, `--generate` is implied and `--tools` takes
only `+`/`-` changes. A source that uses its project's own config uses the
folder's own `.devcontainer`, which must exist, and `--tools` is refused. A
plain `--tools` list is exit 2 either way. A source that does not exist is
exit 3. `--copy` without `--from` is exit 2, and so is an entry that is neither
`image` nor `state`. See
[Start another container like an existing one](#start-another-container-like-an-existing-one).

The folder is resolved to a physical path before it is stored or mounted. On
macOS the engine runs in a VM and resolves paths inside it, where `/tmp` is a
real directory rather than a symlink to `/private/tmp` — an unresolved path
mounts an empty directory, silently.

A container keeps its agents' configuration on a volume unless
`--no-persist-state` says otherwise. Either way it is fixed at create: a rebuild
must not be able to change what a container is mounted on, so changing your mind
is `remove` then `create` — which is explicit about destroying what was on the
volume.

Containers created before this existed keep their old behaviour. The volume they
never had is not conjured up by an upgrade; `dev container list` shows them as
`off`.

A project whose `devcontainer.json` names `dockerComposeFile` does not
reliably get the state volume: the devcontainer CLI treats `mounts` under
compose as the compose file's business, and implementations differ on whether
they apply it anyway. `create` still creates the container — everything else
works — but warns on stderr so a silently missing `/var/dev-state` is not a
surprise at the next rebuild. Add the volume to your compose file yourself, or
pass `--no-persist-state`.

A project's `.devcontainer/agents.yaml` is applied once the container is
running, and again on every `rebuild`; see
[Declare a project's agent setup](#declare-a-projects-agent-setup). A malformed
file is exit 2 before anything is created; an `--agent-config` file that does
not exist is exit 3, at create or at a later rebuild.

A project-owned configuration that asks its engine for the host is refused,
exit 2, before anything is created: privileged mode (from the project or from a
feature such as `docker-in-docker`), a mount of the engine socket, a host
namespace (`--pid=host`, `--network=host`, `--ipc=host`, `--userns=host`,
`--uts=host`), a `--device`, or a bind mount of `/` or your home directory or
anything above it. For a compose project, every service in its compose files is
checked the same way. The refusal names each finding and where it came from.
`--allow-privileged` lets it through; it is the operator's decision, fixed at
create, and nothing in the project can grant it. `start` and `rebuild` check
again, so a configuration edited to ask for the host later is refused then,
while the old container still exists — recreate it with the flag if you mean
it. `capAdd` and `securityOpt` are not refused: they widen what root can do
inside the container, not the way out of it. Generated configurations are
never checked, since they hold nothing privileged. The local provider only: the
experimental k8s provider builds its own pod spec and ignores all of these.

**`list`** reads live status from the engine every time; a stored copy would be
wrong the moment anything happened outside `dev`. A `?` means the engine could
not be reached, or did not answer within `--timeout` (default `10s`, any Go
duration such as `30s` or `2m`). The timeout is per workspace, so one
unreachable cluster costs one wait, not one per container, and leaves the other
workspaces' statuses alone. Either way the list still prints and exits 0. The SOURCE column is `-` for a folderless container, and the primary
followed by `+N` for one with extra folders. CONFIG
is `generated` when `dev` rendered the configuration (`--generate` or
`--no-folder`) and `project` when the folder ships its own, STATE says
whether its agents' configuration is on a volume, and HOST says whether the
container may ask its engine for the host — `allowed` for one created with
`--allow-privileged` or before that check existed, `refused` otherwise. MODE is
`guarded` or `isolated` (see
[What a container can do to your git](#what-a-container-can-do-to-your-git)),
`legacy` for a container created before modes, and `-` for a folderless one.
A legacy container that was guarded prints a warning on every `start`, `exec`,
`shell` and `start-agent`, since its guard can lapse; recreate it in a mode.

**`start`** creates the container if the engine has none, which is what makes
`create --no-start` followed by `start` work.

**`remove`** never touches the project folder's files. For a folderless
container it also deletes the volume, matching the k8s provider deleting its
PVC; `--keep-state` leaves the state volume (local only, see
[Clean up](#clean-up)). For an isolated one it first checks that nothing would be lost (see
[What a container can do to your git](#what-a-container-can-do-to-your-git)), then deletes the `NAME/*` refs `fetch` wrote. If the
engine refuses, the record is kept so the command can be retried; `--force`
drops it anyway.

**`rebuild`** recreates the container from its configuration. There is no
`devcontainer rebuild` — it is `up --remove-existing-container` underneath.
`--no-cache` rebuilds the image without the layer cache. `--tools` takes a
replacement list or `+`/`-` changes, but not both in one invocation, and applies
only to a container `dev` generated.

A rebuild keeps the volume on both providers. To start from an empty workspace,
`remove` and `create` — which is explicit about destroying the contents.

`--mode` changes the container's mode along the edges in [Changing a container's
mode](#changing-a-containers-mode); the new mode is written only once the
rebuild succeeds. `--add-folder` and `--remove-folder`, each repeatable, change
a guarded or unprotected container's extra folders. The resulting set is checked
as `create` checks it before anything changes, and the record is written only
once the rebuild succeeds. `--remove-folder` of the primary, `--add-folder` of a
folder already there, and either flag on an isolated or legacy container are
exit 2; a folder gone from the host can still be removed by the path it was
added with.

A rebuild of a project-owned container first compares its configuration with
the one the container was last built from — the merged configuration, its
Dockerfile when it builds one, and its compose files — and refuses, exit 2, when
it changed, naming the fields and files that did. `initializeCommand` runs on
your host and a Dockerfile `RUN` line runs at build, so a change you did not
make is worth reading before it runs. `--accept-config` rebuilds with it and
records it as the new baseline; the next rebuild of the same configuration needs
no flag. A container with no recorded configuration — one created before this
check, or with `--no-start` and never started — records one at its next start or
rebuild rather than refusing. Generated configurations are `dev`'s own and are
never compared. The local provider only.

**`exec`** needs the `--`; everything after it belongs to the command being run,
not to `dev`.

**`start-agent`** defaults to `--agent claude`. The agent must already be
installed in the image. Run inside a Herdr pane, it names the agent
(`herdr agent rename`) with `--agent-name`, or else after the container,
lowercased with `.` turned into `-` and cut to 32 characters; a container name
that does not start with a letter leaves the agent unnamed. `--agent-name` must
be what Herdr accepts — a lowercase letter, then up to 31 of `a-z`, `0-9`, `_`
and `-` — or it is exit 2, before anything starts. Outside a Herdr pane it does
nothing.

**`--kube-token`**, on `shell`, `exec` and `start-agent`, asks for a context,
namespace, ServiceAccount and duration, mints a token for that account on the
host, writes a kubeconfig holding it to `/tmp/dev-kube/config` in the container
and sets `KUBECONFIG` for the command. It needs a terminal — without one it is
exit 2 — and a host `kubectl`. `shell` and `exec` refuse a stopped container
before asking anything; `start-agent` asks before it starts one. See
[Query a cluster from inside a container](#query-a-cluster-from-inside-a-container).

**`--kube-context`**, on the same commands, copies contexts from the host
kubeconfig, credentials included, to the same file and sets `KUBECONFIG` for
the command. Alone it asks which contexts and needs a terminal;
`=CONTEXT[,CONTEXT...]` names them and does not, and the flag repeats. The first
named is the kubeconfig's current context. An empty name (`--kube-context=`,
`--kube-context=a,`), the bare flag with a named one, or both `--kube-token`
and `--kube-context`, is exit 2. `shell` and `exec` refuse a stopped container
first; `start-agent` asks before it starts one. See
[Give a container your own access to a cluster](#give-a-container-your-own-access-to-a-cluster).

**`kube-clear`** removes the kubeconfig either flag wrote. A stopped container
is exit 3.

**`--ssh-agent`** and **`--no-ssh-agent`**, on `shell`, `exec` and
`start-agent`, override the workspace's `--ssh-forward` for that one command:
the first forwards the agent even if the workspace does not, the second keeps
it out even if the workspace forwards it. With neither, the workspace decides.
Giving both is exit 2. See
[Push to git from inside a container](#push-to-git-from-inside-a-container).

**`--workdir PATH`**, on `shell`, `exec`, `start-agent` and `start-agent-team`,
runs the command in the container directory that matches the host directory
PATH, instead of the workspace folder. On `start-agent-team` it is the lead's
launch, and its workers run in the lead's directory. On the experimental k8s
provider the same flag takes a directory inside its one folder; the local
provider is the stable one. See
[Work a branch in its own checkout](#work-a-branch-in-its-own-checkout).

**`start-agent-team`** runs a lead agent with a team of workers; see
[Run an agent team](#run-an-agent-team-experimental). It is experimental: its
flags and the team folder may change without a migration. `--lead`, `--workers`
and at least one `--worker` are required, and a missing one is exit 2 before the
container is touched. Any other agent is refused as either, exit 2: only
`claude` and `opencode` run as team workers. The lead and the workers may be
different tools; all workers are the same tool.

| Flag | Meaning |
|---|---|
| `--lead` | `claude` or `opencode`; required |
| `--lead-model` | the lead's model or tier; default is the tool's own. For an opencode lead it goes in its config's `model`, provider-qualified (`litellm/NAME`) |
| `--workers` | `claude` or `opencode`; required. Every worker runs this tool |
| `--worker` | `ROLE` alone or `ROLE=MODEL`, one to five; `ROLE` is `researcher`, `architect`, `coder`, `tester` or `reviewer`, each at most once. `MODEL` is a tier (`small`, `medium`, `large`) or a model name; `ROLE` alone uses its default tier |
| `--tier` | `TIER=MODEL` for the workers' tool, this launch only; repeatable (a tier no worker uses is ignored), one per tier. Beats a saved tier, which beats the built-in one |
| `--worker-max-turns` | stop a worker after this many turns; default `30` |
| `--worker-timeout` | stop a worker after this long, as a Go duration; default `30m` |
| `--agent-name` | the lead's name in Herdr, as on `start-agent` |
| `--workdir` | the lead starts in the container directory matching this host directory, as on `start-agent` |

A role is not checked against the model, and `dev` does not validate model
names. Arguments after `--` go to the lead unchanged, so a lead flag such as
`--continue` belongs there. `--kube-token`, `--kube-context`, `--ssh-agent` and `--no-ssh-agent`
behave as they do on `start-agent`. A lead or a worker that is not installed in
the image is reported before the session starts, naming the project's
configuration.

**`team tier`** saves which model each tier means for a tool; see
[Model tiers](#model-tiers). It is experimental too. `team tier set TOOL
TIER=MODEL...` saves one or more, `team tier unset TOOL TIER...` forgets them so
the built-in one applies again, and `team tier list [TOOL]` prints TOOL, TIER,
MODEL and SOURCE (`saved`, `built-in`, or `-` for a tier with no model) for each
tool and tier. `TOOL` is `claude` or `opencode` and `TIER` one of `small`,
`medium`, `large`; anything else, or a malformed `TIER=MODEL`, is exit 2. Unsetting
a tier that is not saved is exit 3. Saved tiers are per tool, not per project or
workspace, and `set` and `unset` go in the audit log as `team-tier-set` and
`team-tier-unset`.

**`team list`** lists the container's runs, newest first, then the newest run's
tasks; `--run` shows one run's tasks alone. The table gives each task's role,
title, status, attempts (`2 (t1)` for a retry of `t1`), cost, takeover and
whether its result has been collected. No
run yet prints a message and exits 0. A run named by `--run` that does not exist
is exit 3.

**`team logs`** renders one task's worker log as messages, tool calls and edits.
Without `--task` it reads the run's running task, or its most recent one;
without `--run`, the newest run. `-f` keeps printing new lines until the task
finishes and stops on interrupt. An unknown run or task is exit 3.

Neither watch command reads your files: both go through the container, so a
stopped container is exit 1 for either.

**`sync`** pushes the workspace's settings into a container and never touches
your files. On k8s it refreshes the Secret the pod is built from, leaving the
running pod alone; on local it exits 0 having done nothing, because every
command already resolves the settings afresh. The container has to be running
either way.

**`fetch`** brings an isolated container's branches into the folder it was
created from, as `NAME/<branch>` remote-tracking refs — nothing local changes,
and you decide what to merge. They travel as a git bundle, so only commit data
crosses, checked as it arrives. Uncommitted work stays in the container. A
guarded or folderless container has nothing to fetch (exit 2), and a folder that
has gone is exit 1. With extra folders, each repository's branches go into that
repository, one `fetched into` line each; a folder that is not a repository is
skipped with a line saying so, and a git remote named `NAME` in any of them
refuses the fetch before anything is fetched.

**`remove`** on an isolated container first asks it what it holds: commits on
any branch your folder lacks, or uncommitted changes. Either refuses the
removal (exit 2), naming them — and, with extra folders, which folder holds
each; `fetch` and commit inside first, or `--force`. It deletes every folder's
volume.

**`tools`** lists the catalog, marking each entry official or community.
**`config show`** prints what dev recorded about the container — source,
folders, where its configuration came from, mode, state, host access, the
`agents.yaml` that applies, worktree and creation time — to stderr, then the
configuration it is built from to stdout: the generated document, or for a
project-owned container the merged one. `agents` names the file dev would use,
or `none`, and adds `, not yet applied` while an apply is still owed and
`, invalid` when a start or rebuild would refuse the file as it stands. Stdout
carries the document alone, so the command pipes into `jq`. Live status stays
with `container list`.

**`acp`** (experimental) serves the container's agent over ACP on stdin and
stdout; the setup is in [Serve an agent to Buzz Desktop](#serve-an-agent-to-buzz-desktop-experimental).
It starts a stopped container and re-creates an engine container that is gone
but whose record exists, as `start-agent` does; it never creates one that was
never set up with `dev container create`. A re-creation without the configured
buzz file is refused, naming the file. Stdout carries nothing but protocol. The adapter must be in
the image: if it is not, `acp` fails naming it and the project's configuration,
with no rebuild offer.

| Flag | Meaning |
|---|---|
| `--agent` | `claude`, `codex`, `goose`, `hermes`, `omp` or `opencode`; default `claude`. Selects the adapter in the table below |
| `--workspace` | workspace to act on; default the active one |
| `--integration` | add behaviour for one ACP client; only `buzz`, anything else is exit 2. Without it the command is a plain ACP agent. See the table below |
| `--pass-env` | pass this host variable, by exact name; repeatable. A pattern is exit 2. With no `--integration`, only these are passed |
| `--trace` | append every protocol message, after rewriting, to this file, created `0600`. It holds the conversation, so keep it private |
| `--print-harness` | print a script that runs this command, then exit. With NAME: a fixed script for that container, after checking it exists. Without NAME: a generic script that reads `DEV_ACP_CONTAINER`, `DEV_ACP_WORKSPACE`, and optionally `DEV_ACP_AGENT` and `DEV_ACP_TRACE`; `--agent` and `--trace` then set the defaults for the last two. Carries `--integration`, `--pass-env` and the ssh flags given. Touches no container |
| `--ssh-agent`, `--no-ssh-agent` | as on `start-agent` |
| `--kube-token` | refused, exit 2: it asks for a cluster and namespace at a terminal, and stdin here is the protocol. Use `start-agent --kube-token` |
| `--kube-context` | refused, exit 2. Use `start-agent --kube-context` |
| `-- COMMAND` | run this in place of the agent's adapter. The adapter's own environment still applies |

| `--agent` | Adapter (argv in the container) | Also set | Catalog entry |
|---|---|---|---|
| `claude` | `claude-agent-acp` | `CLAUDE_AGENT_ACP_PROTOCOL=v1` with `--integration buzz` only | `claude-agent-acp` |
| `codex` | `codex-acp` | | `codex-acp` |
| `opencode` | `opencode acp` | | `opencode` |
| `hermes` | `hermes acp` | | `hermes`; the catalog entry does not install hermes's `acp` extra, so `hermes acp` works only if the upstream installer includes it |
| `goose` | `goose acp` | | `goose` |
| `omp` | `omp acp` | | `omp`; an ACP session loads only the MCP servers its client sends; servers in `mcp.json` load only when named in omp's `mcp.acpServers` setting |

**`--integration buzz`** adds:

| Behaviour | Without `--integration` |
|---|---|
| passes `BUZZ_PRIVATE_KEY`, `BUZZ_AUTH_TAG`, `BUZZ_RELAY_URL`, `BUZZ_OUTPUT_FORMAT` when set, plus `--pass-env` | only `--pass-env` names |
| sets `CLAUDE_AGENT_ACP_PROTOCOL=v1` for the `claude` agent | no pin |
| warns when no `buzz` CLI is on the container's `PATH` | no check |

The Claude pin exists because buzz-acp and `claude-agent-acp` implement
different drafts of protocol v2; drop it when they agree.

**What reaches the agent.** Each `--pass-env` name and, with
`--integration buzz`, `BUZZ_PRIVATE_KEY`, `BUZZ_AUTH_TAG`, `BUZZ_RELAY_URL` and
`BUZZ_OUTPUT_FORMAT`, from `dev`'s own environment and only when set. Values pass unchanged. They never go on a
command line: `dev` writes them to a private file in the container, over a
separate exec's stdin, and the adapter's launch reads and deletes that file
before it execs the adapter. The file is created exclusively with mode `0600`,
under `/tmp`, and exists only from the write until that read. Stderr names each
variable passed, never its value.

**Paths.** Host folder paths in the protocol map to container paths and back,
as whole paths, inside prose and `file://` URIs alike. The folders are the
primary (for a guarded container, the repository root, which may be above the
folder you named) and each extra folder. A session whose `cwd` is no folder of
the container, which is what Buzz sends for its own working directory, starts in
the container's workspace folder, with a line on stderr.

**What is dropped.** At `initialize` the client's filesystem and terminal
capabilities are removed, so the agent uses the container's own. The client's
MCP servers run on your machine, so they are replaced with none. An
`additionalDirectories` entry outside the container's folders is dropped. Each
drop is logged on stderr.

**The relay URL.** `BUZZ_RELAY_URL` passes to the agent unchanged, so the relay must be reachable from inside the container. A relay on your machine's `127.0.0.1` is not: that address is the container's own.

With `--integration buzz`, if no `buzz` is on the container's `PATH`, `acp` warns on stderr and starts the
agent anyway. The agent then cannot reply in Buzz.

### worktree (alias: wt)

```
dev worktree create NAME [--branch B] [--path P] [--repo R] [--base REF]
                         [--include-file PATH] [--no-herdr] [--workspace W]
dev worktree list [--all] [--workspace W]
dev worktree remove NAME [--force] [--workspace W]
```

`worktree` makes and removes git worktree checkouts. A container on one is made
with `dev container create NAME`, which uses the checkout of the same name, or
with `--folder`.

**`create`**

| Flag | Meaning |
|---|---|
| `--repo` | repository to add the worktree to (default: the one holding the working directory) |
| `--branch` | branch to check out or create (default: NAME) |
| `--path` | where to create the checkout (default: `$DEV_WORKTREE_ROOT/NAME`, or `worktrees/<workspace>/NAME` under the state directory) |
| `--base` | start point for a new branch |
| `--include-file` | more patterns of ignored files to copy in, on top of the source's `.worktreeinclude` |
| `--no-herdr` | do not register the checkout with Herdr |

`--branch` defaults to NAME, and `--path` to `$DEV_WORKTREE_ROOT/NAME` when that
variable is set, otherwise to `worktrees/<workspace>/NAME` under the state
directory. The fallback is a directory `dev` owns; set `DEV_WORKTREE_ROOT` to
choose a visible one. The env root has no workspace segment, so the same NAME
in two workspaces collides there; pass `--path` for the second. A path that
already exists is refused. `--base` only has an effect when the branch does not
already exist — passing it for one that does is a usage error, not a silent
no-op. A name already taken in the workspace is refused before git runs.

Ignored files are copied in from the *source* checkout: the one holding the
working directory — from inside a linked worktree, that worktree — or the one
`--repo` names. The patterns come from its `.worktreeinclude` and from
`--include-file`:

| `.worktreeinclude` | `--include-file` | Copied |
|---|---|---|
| absent | absent | nothing |
| present | absent | what the file lists |
| absent | given | what the flag's file lists |
| present | given | both, the flag's patterns applied after the file's |

Applied after, so a `!pattern` in the flag's file drops an entry the project's
file lists, for that one create. A path is copied only when the patterns match
it, the source's own ignore rules ignore it, and the new checkout does not
track it — so a broad pattern cannot reach tracked files or `.git`, and a file
the new branch commits is never overwritten. Symlinks are copied as symlinks.
A missing or unreadable `--include-file` is a usage error before anything is
created; so is passing one from a bare repository, which has no checkout to
copy from. A copy that fails removes the checkout again. Nothing about the copy
is recorded, and `remove` needs no `--force` on its account, since git removes
ignored files with the checkout. A project that ignores its `.devcontainer/` and
lists it gets that configuration copied too, so a container made there uses it.

**A container on a worktree.** `dev container create` on a worktree checkout
asks git for the repository and bind-mounts it at its own host path, alongside
the checkout at its own. A checkout of a repository that ships its own
`.devcontainer` keeps it untouched — `dev` never writes into a project's folder
— and those mounts are merged into the document at invocation time instead, the
same way the agent-state mount is for any other project-owned container. It
needs a local provider.

**`list`** reads the checkouts git still knows about, live, every time. The
CHECKOUT column reads `ok` or `gone`; `gone` means the checkout was removed
outside `dev`, and `dev worktree remove` still drops the record. CONTAINERS
names the containers whose folder is the checkout, or `-`.

**`remove`** refuses while a container is on the checkout, naming it: remove it
first with `dev container remove`. Then it asks git to remove the checkout, then
drops the record. git refuses a checkout holding modified or untracked files;
that refusal leaves the record intact so the command is retryable, and `--force`
passes through to git. The branch is never deleted — the checkout is
scaffolding, the branch is the work.

`dev container remove` on a container on a worktree removes the container and
leaves the checkout and its record. `dev workspace remove` refuses while the
workspace holds worktrees, as it does for containers.

### diff (alias: d, experimental)

```
dev diff edit NAME [--workspace W]
dev diff complete NAME [--workspace W] [--agent ID] [--new-session] [--print]
```

> **Experimental.** Its commands, flags and review file may change without a
> migration.

`diff` reviews a guarded container's uncommitted changes and sends comments on
them to its agent. The container need not be running for `edit`, and `complete`
starts it as `start-agent` does. See
[Review an agent's changes](#review-an-agents-changes-experimental).

**`edit`** opens the changes in `$VISUAL`, else `$EDITOR`, else `vi`.
Comments are lines starting with `>>` at column 0 under the line they are
about; consecutive `>>` lines are one comment. `#` lines are dev's and are
ignored. Saving stores the draft and prints how many comments it saved. A file
whose diff lines were edited is refused rather than stored, naming the line;
at a terminal it offers to reopen the file, and otherwise exits 1 with the
file's path, which is kept. A successful edit removes the temporary file.

**`complete`**

| Flag | Meaning |
|---|---|
| `--agent ID` | which agent runs: `claude` (default), `opencode`, `hermes`, `goose` or `omp` |
| `--new-session` | start a fresh session instead of continuing the agent's last |
| `--print` | print the message instead of running an agent; cannot be combined with `--agent` or `--new-session` |

The round is marked sent once the agent has started, so a crash in the agent
does not resend the comments. `--print` marks it sent too, since printing is
how you send it.

| Case | Exit |
|---|---|
| Container does not exist | 3 |
| Container isolated or folderless | 2 |
| No uncommitted changes (`edit`) | 0 |
| No comments in the draft | 2 |
| A commented hunk is no longer in the diff | 1 |
| The saved file changed a diff line | 1 (offers a reopen at a terminal) |
| The editor exited non-zero | 1 |
| The agent cannot take a first message | 2 |
| The agent is already running and there is no terminal | 1 |
| The review is too large for one message | 1 |
| `--print` with `--agent` or `--new-session` | 2 |

### audit (alias: a)

```
dev audit [--workspace W] [--container C] [--event E]... [--since D] [--json]
```

Prints the audit log oldest first, one record per line: time, workspace and
container, event, and a summary. See
[See what ran, and when](#see-what-ran-and-when).

| Flag | |
|---|---|
| `--workspace W` | only records for this workspace. Does **not** default to the active workspace: the log is the view across everything |
| `--container C` | only records for this container |
| `--event E` | only these events; repeatable or comma-separated |
| `--since D` | a duration back from now (`24h`, `30m`) or an RFC 3339 time |
| `--json` | the matching records as raw JSON lines, for `jq` |

Events: `create`, `rebuild`, `start`, `stop`, `remove`, `exec`, `shell`,
`start-agent`, `start-agent-team`, `team-tier-set`, `team-tier-unset`, `kube-token`, `kube-context`, `kube-clear`, `relay`, `sync`, `refused` for
a command a guard stopped (with the reason — `escape`, `drift` or `git` — and
what it found), and `accept-config` for a rebuild told to take a changed
configuration (with what changed).

Names are not looked up: a workspace or container that no longer exists still
has history, so an unknown name prints nothing and exits `0` rather than `3`.
No log yet also prints nothing. A damaged line is skipped with a warning naming
its line number. `--since` that is neither form exits `2`.

The file is `audit.jsonl` in the state directory, mode `0600`. A record that
cannot be written warns once and never fails the command it belongs to.

### Environment

| Variable | Meaning |
|---|---|
| `DEV_STATE` | the state directory: the SQLite database `dev.db` and the audit log `audit.jsonl`; default `~/.local/state/dev/`. Worktree checkouts default to `worktrees/<workspace>/NAME` under it |
| `DEV_WORKTREE_ROOT` | where `worktree create` puts a checkout when `--path` is not given: `$DEV_WORKTREE_ROOT/NAME`, with no workspace segment. Must be an absolute path; a relative value or a literal `~` is a usage error. Unset, the checkout goes under the state directory. See [Work a branch in its own checkout](#work-a-branch-in-its-own-checkout) |
| `DOCKER_HOST` | read by `docker`, which `dev` shells out to; how you point at Podman |
| `SSH_AUTH_SOCK` | your ssh agent, read on the host when a workspace uses `--ssh-forward`. Inside the container it names the relay instead |
| `KUBECONFIG` | set inside the container, for a command run with `--kube-token` or `--kube-context`, to the kubeconfig it wrote |
| `DEV_SMOKE_K8S_CONTEXT` | turns on the Kubernetes half of `make smoke` |
| `DEV_SMOKE_REGISTRY` | the other half of that switch; both must be set |
| `DEV_SMOKE_K8S_NAMESPACE` | optional, default `default` |
| `DEV_SMOKE_K8S_PULL_SECRET` | optional; only matters when the pushed image is private |
