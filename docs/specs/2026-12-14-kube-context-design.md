# Copy one kube context into a container

`--kube-token` gives a container a ServiceAccount token: scoped, short-lived,
and the operator's own identity never leaves the host. Sometimes that is not
enough. The agent needs to do what the operator can do on one cluster, for a
while, and the alternative today is running the agent on the laptop, where it
reaches every context in the kubeconfig.

After this change `shell`, `exec`, `start-agent` and `team` also take
`--kube-context`. With it, `dev` copies one context from the host kubeconfig,
credentials and all, into the container, and runs the command with
`KUBECONFIG` pointing at it. The operator removes it when done, with
`dev container kube-clear NAME`.

## The trade, stated

This reverses the choice `docs/specs/2026-09-28-kube-token-design.md` made for
`--kube-token`, on purpose and only behind its own flag:

- **It is the operator's identity.** Everything the operator can do on that
  cluster, the container can do.
- **It does not expire on its own** when the credential is a client
  certificate or a static token. Removing it is the operator's job.
- **It is one context.** The other contexts in the host kubeconfig, and their
  credentials, stay on the host. That is the improvement over running the agent
  on the laptop.
- **It is asked for.** No container gets one without `--kube-context` on the
  command that put it there.

`--kube-token` stays the recommended way; `docs/USAGE.md` says so where both
appear.

## Approaches

| | Credential in the container | Exec-plugin contexts (EKS, GKE, AKS) |
|---|---|---|
| **A. Copy as is** — chosen | whatever the context holds: cert, static token, OIDC refresh token | written, with a warning that the plugin and a cloud login are needed in the container |
| B. Resolve on the host | the plugin's token, run on the host | work, but the token lasts 15–60 min |
| C. A, falling back to B | either | work |

A is what was asked for — the whole context — and the operator has no
exec-plugin cluster today. B (and so C) is a follow-up for when one appears.

## What the operator sees

```
$ dev container start-agent api --kube-context
context: (fzf list of kubectl config get-contexts -o name, current first)
dev: copied context prod-eu into api; remove it with: dev container kube-clear api
```

- `--kube-context` alone asks which context, through the same `choose` (fzf or
  free text) `--kube-token` uses.
- `--kube-context=NAME` names it and asks nothing, so it works without a
  terminal. (Cobra `NoOptDefVal`: the value must be attached with `=`.) A word
  after the container name is refused, so `--kube-context NAME` is a usage error
  suggesting the `=` form rather than a prompt that defaults to another
  context.
- `--kube-context` and `--kube-token` together are a usage error (exit 2).
- `--kube-context` alone without a terminal is a usage error naming
  `--kube-context=NAME`.

## The kubeconfig

On the host:

```sh
kubectl --context C config view --minify --flatten -o json
```

`--minify` keeps only that context, its cluster and its user; `--flatten`
inlines CA data, client certificate and key, so host paths do not leak in as
dangling references. `dev` sets `current-context` to C and writes the document
otherwise unchanged — the context's name and its namespace, if any, are the
operator's.

If the user entry has `exec:`, `dev` warns that the container needs that
command and a login for it, and writes the file anyway. A user with no
credential at all is written as is; kubectl in the container will say so.

The copied kubeconfig is never printed, logged or put in an argument or
environment variable, as with the token.

## Into the container, and out

The write is `--kube-token`'s: the same `writeKubeconfig` over `Exec` on stdin,
to the same `/tmp/dev-kube/config`, with the same `command -v kubectl` check
and the same `KUBECONFIG` appended only on commands run with the flag. The
order of steps is `--kube-token`'s table, with "ask context" in place of the
four questions, except that the copy happens with the asking, before `Up`: a
mistyped name then starts nothing, and a static credential has no lifetime to
protect by copying late.

One file per container still holds, so the last write wins across both flags:
a `--kube-token` after a `--kube-context` replaces the operator's identity with
the token, and the reverse upgrades every session using the file to the
operator's identity. `docs/USAGE.md` says so.

`dev container kube-clear NAME` runs `rm -rf /tmp/dev-kube` in the container.
It refuses a stopped container, like `shell`. It clears either flag's file.

## Where the code goes

- `internal/kubetoken` (the package keeps its name; a rename is out of scope):
  `Copy(ctx, kubeContext) (Copied, error)` — the kubeconfig bytes and whether
  the user uses an exec plugin.
- `internal/cli/kubetoken.go`: `addKubeContextFlag`, an `askKubeContextIf`
  matching `askKubeTokenIf`, and an apply step that copies, warns, writes,
  prints the `kube-clear` hint and returns `KUBECONFIG`. Builder's call how
  much to share with the token path.
- `internal/cli`: the `kube-clear` command.
- Audit: the commands' records gain `"kube_context": NAME` (empty when unused)
  beside `kube_token`.
- `acp` keeps both flags hidden and refused, as today.

## Tests

`make test` only, stub `kubectl` on a replaced `PATH`:

- `Copy` passes `--context`, sets `current-context`, keeps exactly one context,
  inlines the cert data the stub returns, and flags an `exec:` user.
- `--kube-context=NAME` asks nothing; bare `--kube-context` goes through
  `choose`; both flags together exit 2; bare without a terminal exits 2.
- With a fake provider: the kubeconfig reaches `Exec` on stdin only;
  `KUBECONFIG` only with the flag; `start-agent` asks before `Up`.
- `kube-clear` runs the removal through `Exec` and refuses a stopped container.

## Docs

`docs/USAGE.md`: the flag on the four commands, `kube-clear`, and a section
beside "Query a cluster from inside a container" covering when to use which,
the trade above, the exec-plugin warning and removal. The credentials line
"never a copied kubeconfig" becomes a preference for `--kube-token` that points
at the new section. `docs/SECURITY.md` gets a line if it covers kube access.

## Later

- **Resolve exec-plugin credentials on the host** (approach B), when an
  exec-plugin cluster is in use.
