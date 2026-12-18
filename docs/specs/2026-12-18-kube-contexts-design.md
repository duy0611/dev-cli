# Copy several kube contexts into a container

`docs/specs/2026-12-14-kube-context-design.md` copies one host context per
command. An agent that compares two clusters, or promotes from staging to
production, needs both, and the kubeconfig `dev` writes holds one. This change
lets `--kube-context` copy several. `--kube-token` stays one token: a second
ServiceAccount token per command buys nothing a second role binding would not.

## Surface

- `--kube-context=a,b` and `--kube-context=a --kube-context=b` both name two.
  A name given twice is copied once.
- The bare flag still asks: fzf runs with `--multi`, and the plain prompt takes
  a comma-separated list. The bare flag beside a named one is exit 2; it would
  otherwise be unclear whether the operator meant to add to the list or pick.
- An empty name anywhere in the list is exit 2, as `--kube-context=` was.

## The kubeconfig

Each context is read with `kubectl config view --minify --flatten` as before,
then merged into one document. Clusters and users are keyed by name and kept
once: every view comes from the same merged host kubeconfig, where a name
already means one entry. The first context named is `current-context`, so the
order on the command line decides what a plain `kubectl` talks to.

Every context is read before the container starts, so one mistyped name fails
the whole command and copies nothing.

## What is recorded

The `kube-context` audit event and the run record's `kube_context` keep one
string, the names joined with commas, so earlier records and the audit summary
read the same.

## The trade

Unchanged from the one-context design, multiplied: each context named hands
over the operator's identity on that cluster. Contexts not named stay on the
host.
