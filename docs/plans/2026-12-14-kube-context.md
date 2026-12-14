# Copy one kube context Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** `--kube-context[=NAME]` on `shell`, `exec`, `start-agent` and `start-agent-team` copies one host kube context, credentials included, into the container; `dev container kube-clear NAME` removes it.

**Architecture:** `internal/kubetoken` gains `Copy`, which minifies and flattens one context. `internal/cli/kubetoken.go` replaces the `kubeToken bool` passed through the commands with a `kubeFlags` value and a `*kubeAccess` request covering either flag, so both share the write, the kubectl check and `KUBECONFIG`.

**Tech Stack:** Go, cobra/pflag (`NoOptDefVal`), host `kubectl`, `go.yaml.in/yaml/v3`.

**Spec:** `docs/specs/2026-12-14-kube-context-design.md`

## Global Constraints

- Same file as `--kube-token`: `/tmp/dev-kube/config`, written by `writeKubeconfig` over `Exec` on stdin.
- The kubeconfig never appears in an argument, an environment variable, an error, the audit log or stdout.
- `--kube-context` with `--kube-token`: usage error, exit 2.
- Bare `--kube-context` without a terminal: usage error naming `--kube-context=NAME`, exit 2.
- Every host `kubectl` call carries `--context`.
- `make lint && make test` before every commit; Conventional Commit subjects, no tooling-attribution trailer.

## Review Focus

- A context name that does not exist in the host kubeconfig: kubectl's error, prefixed with the context name, nothing written (Task 1 test).
- A user entry with `exec:`: warning naming the command, file still written (Task 1 flags it, Task 2 warns).
- A user entry with `tokenFile:` or another host path `--flatten` does not inline: warn that it names a host file (Task 1 flags it).
- `--kube-context=` (empty value): usage error, not a prompt (Task 2 test).
- `start-agent --kube-context` on a stopped container asks before `Up` (Task 2 test).

---

### Task 1: `kubetoken.Copy`

**Files:**
- Modify: `internal/kubetoken/kubetoken.go` (package doc, `Copy`, `kubectl`'s missing-binary message)
- Test: `internal/kubetoken/kubetoken_test.go`

**Interfaces:**
- Produces:
  ```go
  type Copied struct {
      Kubeconfig []byte // holds a credential; never logged
      Exec       string // the user's exec command, "" when none
      HostPaths  []string // user fields naming a host file, e.g. "tokenFile"
  }
  func Copy(ctx context.Context, kubeContext string) (Copied, error)
  ```

- [ ] **Step 1: Write the failing tests** with `stubKubectl`:
  - `TestCopy`: stub answers `--context prod-eu config view --minify --flatten -o json` with a view holding one cluster (CA data), one user (`client-certificate-data`, `client-key-data`), one context `prod-eu` with namespace `team-a`, `current-context: ""`. Assert the YAML parses, has exactly one context/cluster/user, `current-context == "prod-eu"`, keeps the cert data and namespace, `Exec == ""`, every logged call carries `--context prod-eu`.
  - `TestCopyExecUser`: user has `exec: {command: aws, ...}` → `Exec == "aws"`, no error.
  - `TestCopyTokenFile`: user has `tokenFile: /home/me/t` → `HostPaths` contains `"tokenFile"`.
  - `TestCopyUnknownContext`: stub exits 1 with `error: context "nope" not found` → error contains `nope`.
- [ ] **Step 2:** `go test ./internal/kubetoken/ -run TestCopy` — FAIL, `Copy` undefined.
- [ ] **Step 3: Implement `Copy`.** Unmarshal the JSON view into `map[string]any`, require exactly one context, set `current-context`, read `users[0].user.exec.command` and the keys `tokenFile`, `client-certificate`, `client-key` for `HostPaths`, marshal as YAML. Errors wrap as `reading context %s: %w`. Change `kubectl`'s missing-binary message to name both flags.
- [ ] **Step 4:** `go test ./internal/kubetoken/` — PASS.
- [ ] **Step 5:** `make lint && make test`, commit `feat(kubetoken): copy one context from the host kubeconfig`.

### Task 2: `--kube-context` on the commands

**Files:**
- Modify: `internal/cli/kubetoken.go`, `internal/cli/container.go` (shell, exec), `internal/cli/agent.go` (start-agent, `launchOpts`, `launchAgent`), `internal/cli/team.go`, `internal/cli/acp.go`, `internal/cli/audit.go` (`kube-context` summary)
- Modify callers in tests: `agent_test.go`, `audit_test.go`, `gitguard_test.go`, `mode_test.go`, `kubetoken_test.go` (`false`/`true` → `kubeFlags{}` / `kubeFlags{token: true}`)
- Test: `internal/cli/kubetoken_test.go`

**Interfaces:**
- Consumes: `kubetoken.Copy`, `kubetoken.Copied` (Task 1).
- Produces:
  ```go
  type kubeFlags struct { token bool; context string } // context: "" unset, askKubeContext when bare
  const askKubeContext = "(ask)" // NoOptDefVal of --kube-context
  func addKubeFlags(cmd *cobra.Command, f *kubeFlags)   // registers --kube-token and --kube-context
  type kubeAccess struct { token *kubetoken.Request; context string }
  func askKube(ctx context.Context, f kubeFlags) (*kubeAccess, error) // nil when neither flag
  func (a *app) applyKube(ctx context.Context, t *target, k *kubeAccess, environ []provider.EnvVar) ([]provider.EnvVar, error)
  func (a *app) injectKubeContextWith(ctx context.Context, t *target, name string, copyFn func(context.Context, string) (kubetoken.Copied, error)) (provider.EnvVar, error)
  ```
  `askKube` and `applyKube` replace `askKubeTokenIf` and `applyKubeToken`; `runContainerShell`, `runContainerExec`, `runContainerStartAgent`, `runContainerStartAgentTeam` and `launchOpts` take `kubeFlags` in place of `kubeToken bool`.

- [ ] **Step 1: Write the failing tests:**
  - `TestExecKubeContextNamed`: stub `kubectl` on `PATH` answering `Copy`'s view; `runContainerExec(..., kubeFlags{context: "prod-eu"}, nil)` on a running fake with `noTerminal` → no error; the first exec's stdin holds the kubeconfig and no exec's argv or env holds it; the command's env has `KUBECONFIG=/tmp/dev-kube/config`.
  - `TestKubeBothFlags`: `kubeFlags{token: true, context: "x"}` → exit 2, no execs.
  - `TestKubeContextBareNoTerminal`: `kubeFlags{context: askKubeContext}` with `noTerminal` → exit 2, message contains `--kube-context=NAME`.
  - `TestKubeContextEmpty`: `kubeFlags{context: ""}` given explicitly through the cobra command (`--kube-context=`) → exit 2. Builder's call how to tell "empty given" from "unset" (e.g. check `Flags().Changed`).
  - `TestStartAgentKubeContextAsksBeforeUp`: stopped fake, bare flag, `noTerminal` → exit 2 and no `up` in `fake.log`.
  - `TestInjectKubeContextExecWarns`: `injectKubeContextWith` with a copy returning `Exec: "aws"` → stderr names `aws`; the file is still written.
  - `TestInjectKubeContextPrintsClear`: stderr contains `dev container kube-clear api`.
- [ ] **Step 2:** `go test ./internal/cli/ -run 'Kube'` — FAIL to compile.
- [ ] **Step 3: Implement.** `--kube-context` help: `copy one context from the host kubeconfig, credentials included, and point KUBECONFIG at it; =NAME skips the question`. Bare flag asks with `newChooser().choose(ctx, "context", contexts, current)`. `injectKubeContextWith` copies, warns on `Exec` / `HostPaths`, records audit event `kube-context` with field `context` only, writes via the same exec the token path uses (factor the write + kubectl check out of `injectKubeTokenWith` into one helper), then prints `copied context NAME into CONTAINER; remove it with: dev container kube-clear CONTAINER`. Run records gain `"kube_context": NAME` (omit when empty). Audit summary for `kube-context`: `context NAME`. `acp` registers both flags hidden and refuses either with the existing reason, naming the flag given.
- [ ] **Step 4:** `go test ./internal/cli/` — PASS.
- [ ] **Step 5:** `make lint && make test`, commit `feat(cli): copy one kube context into a container with --kube-context`.

### Task 3: `dev container kube-clear`

**Files:**
- Modify: `internal/cli/kubetoken.go` (command), `internal/cli/container.go:46` (register), `internal/cli/audit.go` (summary for `kube-clear`, if events render by name)
- Test: `internal/cli/kubetoken_test.go`

**Interfaces:**
- Produces: `newContainerKubeClearCmd(a *app) *cobra.Command`, `runContainerKubeClear(ctx context.Context, a *app, workspace, name string) error`.

- [ ] **Step 1: Write the failing tests:**
  - `TestKubeClear`: running fake → one exec, argv `["rm", "-rf", "/tmp/dev-kube"]`; stderr/stdout says it was removed.
  - `TestKubeClearStopped`: stopped fake → `exitNotFound`, no exec.
- [ ] **Step 2:** `go test ./internal/cli/ -run KubeClear` — FAIL.
- [ ] **Step 3: Implement** with `resolve`, `requireOverride`, `requireRunning`, one `Exec`, audit event `kube-clear`. Short: `Remove the kubeconfig --kube-token or --kube-context wrote`. `addWorkspaceFlag`, `addContainerArg`.
- [ ] **Step 4:** `go test ./internal/cli/` — PASS.
- [ ] **Step 5:** `make lint && make test`, commit `feat(cli): add container kube-clear`.

### Task 4: Docs

**Files:** `docs/USAGE.md`, `README.md` (tool table rows naming `--kube-token`), `docs/SECURITY.md` only if it mentions kube access (it does not today: leave it).

- [ ] **Step 1:** USAGE.md: add `--kube-context[=NAME]` wherever `--kube-token` is listed on `shell`, `exec`, `start-agent`, `start-agent-team`; add `kube-clear` to the container command reference; replace "never a copied kubeconfig" with a preference for `--kube-token` pointing at the new section; add "Give a container your own access to one cluster" after "Query a cluster from inside a container": when to use it over `--kube-token`, the trade (your identity, no expiry for certs/static tokens, one context only), the picker and `=NAME`, the exec-plugin warning, the last-write-wins note across both flags, and `kube-clear`.
- [ ] **Step 2:** `dist/dev container --help` and `dist/dev container shell --help` after `make build` match what USAGE.md says.
- [ ] **Step 3:** Commit `docs(usage): document --kube-context and kube-clear`.
