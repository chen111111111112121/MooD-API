# Upstream synchronization baseline

## Source and migration bases

- Upstream repository: `https://github.com/QuantumNous/new-api.git`
- Original planned migration base (2026-07-31): `8461e5339d483f3c0699fb009567be9cec25846d`
- Actual migration base (2026-08-03): `9724ef1b248a436ea47270bb5b394a0fdb013a6c`

The actual base was advanced before overlay work started so the migration does not begin
behind upstream. The following upstream drift commits were reviewed and do not overlap
with the planned overlay file scope:

- `e78e1db1`: `fix(oauth): stop treating a foreign window.opener as a bind flow (#6425)`
- `aa7d0d39`: `style: use text-sm for public header nav links to match other nav components (#6557)`
- `9724ef1b`: `feat: deepseek responses api (#6562)`

## Legacy MooD snapshot

- Snapshot commit: `74185a4d75960eb26c94921b670b0b80cbdc39a0`
- Legacy preservation branch: `mood/legacy-20260731`

The migration strategy rebuilds MooD as an overlay on the actual upstream base instead of
merging unrelated histories. Apply overlay work in this order:

1. Branding and deployment
2. API key tools
3. Codex image compatibility

## Baseline verification on 2026-08-03

Root Go validation used `GOWORK=off`, worktree-local `GOCACHE` and `GOMODCACHE`, and
`GOFLAGS=-buildvcs=false`. The last flag is required only for this Windows isolated
worktree because Git VCS stamping cannot read ownership metadata there; it is not a
source build failure.

- Root: `go vet ./...`, `go build ./...`, and `go test ./... -count=1` passed.
- RelayKit: `go vet ./...`, `go build ./...`, and `go test ./... -count=1` passed.
- The Task 2 Go test-cache-key isolation fix gives each channel-affinity usage-cache test
  a deterministic, process-unique fixture identity. It prevents Windows clock-resolution
  collisions from leaking shared cache state between independent tests.
- Web checks used the fixed image
  `oven/bun:1@sha256:0733e50325078969732ebe3b15ce4c4be5082f18c4ac1a0f0ca4839c2e4e42a7`
  and `bun install --frozen-lockfile`. In that environment, `bun run typecheck`,
  `bun test` (122 pass, 0 fail), targeted lint for `cache-stats-dialog.tsx`, and
  `bun run build` passed. The Task 2 front-end fix resolves the 12 lint errors
  attributable to `cache-stats-dialog.tsx`. `web/bun.lock` was not changed.

The full upstream web lint and formatting gates were also run against actual baseline
`9724ef1b248a436ea47270bb5b394a0fdb013a6c` in the same fixed Bun image with the frozen
lockfile. They remain actual upstream baseline quality exceptions outside the Task 2
cache-stats correction:

- `bun run lint`: 374 errors and 81 warnings across existing upstream files.
- `bun run format:check`: existing format issues in
  `src/features/channels/components/drawers/channel-mutate-drawer.tsx`,
  `src/features/channels/lib/channel-form.ts`, `scripts/format-with-protected-headers.mjs`,
  and `scripts/sync-i18n.mjs`.

No broad lint or formatting rewrite is included in this migration-baseline commit. These
exceptions must be resolved or explicitly accepted before the final migration quality gate.

## Protected build and dependency files

No MooD overlay changes are permitted in this migration phase for the following files:

- `Dockerfile`, `Dockerfile.dev`, `makefile`
- `go.mod`, `go.sum`, `relaykit/go.mod`, `relaykit/go.sum`
- `web/package.json`, `web/bun.lock`
## Full migration quality-gate verification on 2026-08-04

- Tested commit: `254cc9b261e4ad97d5219504873f4a74fb76e893`
  (`codex/upstream-sync-20260731`).
- Actual upstream migration base: `9724ef1b248a436ea47270bb5b394a0fdb013a6c`.
  `upstream/main` resolved to that same commit; no network fetch was performed.

### Static migration guards

- No `web/default` or `web/classic` references were found when scanning the tree with
  documentation plan/spec paths excluded.
- The strict root-import guard is **not clean**: 38 Go import lines reference
  `github.com/QuantumNous/new-api/dto` or `github.com/QuantumNous/new-api/types`.
  All 38 are already present at the actual migration base, and the overlay adds zero,
  but their continued presence must not be reported as a passing forbidden-import gate.
- Relative to the actual migration base, none of the protected files changed:
  `Dockerfile`, `Dockerfile.dev`, `makefile`, `go.mod`, `go.sum`, `relaykit/go.mod`,
  `relaykit/go.sum`, `web/package.json`, `web/bun.lock`, or any root `dto/` file.

### Backend and RelayKit

Verification used `GOWORK=off`, worktree-local ignored `.gocache`, and
`GOFLAGS=-buildvcs=false` on Windows. All non-race Go gates passed:

- Root `go vet ./...` (25.1s), `go build ./...` (20.2s), and
  `go test ./... -count=1` (48.5s): passed.
- In `relaykit`, `go vet ./...` (12.8s), `go build ./...` (0.5s), and
  `go test ./... -count=1` (4.6s): passed.

`go test -race ./... -count=1` was attempted but did **not** execute tests: the
Windows toolchain reports `CGO_ENABLED=0` and exits 2 with
`go: -race requires cgo; enable cgo by setting CGO_ENABLED=1`. This is a local
race-compiler/environment limitation, not a passing race result or a source-level
race verification.

### Frontend (existing dependencies only)

Used the pre-existing `web/node_modules` and Bun `1.3.14` at
`C:\tmp\npm-cache\_npx\5c4f1b4a21be27f7\node_modules\bun\bin\bun.exe`.
No install command was run, and `web/package.json` / `web/bun.lock` had no diff.
`web/dist/index.html` remained untracked and ignored.

- `bun run i18n:sync`: passed; locale JSON files had no diff.
- `bun run typecheck`: passed.
- `bun test`: passed, 134 pass / 0 fail across 28 files.
- `bun run build`: passed.
- `bun run lint`: failed with 373 errors and 81 warnings across 192 files. None of
  the emitted violation files is modified by this overlay relative to the actual
  migration base, so this is inherited upstream baseline debt in this candidate,
  not a passing lint gate.
- `bun run format:check`: failed. Four failures are inherited from the actual base:
  `scripts/add-copyright.mjs`, `scripts/format-with-protected-headers.mjs`,
  `src/features/channels/components/drawers/channel-mutate-drawer.tsx`, and
  `src/features/channels/lib/channel-form.ts`. Three failures are in overlay-changed
  files and remain unresolved: `src/features/keys/components/api-keys-dialogs.tsx`,
  `src/features/keys/components/api-keys-primary-buttons.tsx`, and
  `src/features/keys/components/dialogs/reset-quota-dialog.tsx`.
- `bun run copyright:check`: failed only for two files inherited unchanged from the
  actual base: `src/features/auth/lib/oauth-callback-mode.ts` and
  `src/features/channels/lib/channel-field-update.ts`.

### Docker static configuration only

No Docker service/build/pull/up/down/restart command was run. A first static
`docker compose -f compose.windows.yml --env-file <temporary candidate env> config`
attempt showed that Compose also requires its `env_file: .env.windows`. Repeating
that same static `config` command with a temporary candidate `.env.windows` succeeded
and the temporary file was deleted afterwards. Docker CLI still warned that it could
not read `C:\Users\25081\.docker\config.json` due to access denial. No Docker engine
or running `mood-api` state was accessed.

### Runtime verification status

HTTP smoke tests, live Token API checks, and live Codex endpoint smoke tests were
**not executed**. This task does not start a candidate or production deployment; each
requires separate deployment authorization. The unresolved strict import guard,
frontend lint/format/copyright failures, and unavailable race execution mean this
record does **not** claim the migration is deploy-ready.

### Final repository integrity check

Immediately before this docs-only addendum, at
`6be7fa42594cedbcc106f4c83dcf9d6f6a0fc90a`, the final read-only repository
integrity commands were re-run in this worktree:

- `git status --short --branch` printed only
  `## codex/upstream-sync-20260731`, with no changed-path entries.
- `git status --porcelain` produced no output.
- `git diff --check HEAD` completed with exit code `0`.

Together these commands establish that the worktree was clean and that `HEAD` had no
whitespace errors at the end of the Task13 quality-gate verification.

## Post-gate overlay formatting follow-up on 2026-08-04

Commit `629bc9c12dcfc87ed71843f301a66107c8c0ff95`
(`style(keys): format quota tool dialogs`) removed the remaining migration-overlay
formatter finding with a formatting-only change to the `Field` import in
`web/src/features/keys/components/dialogs/reset-quota-dialog.tsx`. The other two
previously identified overlay files,
`web/src/features/keys/components/api-keys-dialogs.tsx` and
`web/src/features/keys/components/api-keys-primary-buttons.tsx`, were checked with
the project formatter and already matched the formatter output, so they produced no
new diff. All three overlay target files are now absent from `bun run format:check`
failure output.

Using the existing frontend dependencies, the protected-copyright-header-safe format
check for those three files passed. `bun run typecheck` passed, and
`bun test src/features/keys/components/dialogs/export-usage-dialog.test.tsx` passed
with 1 pass / 0 fail. The complete `bun run format:check` gate still fails only for
these inherited baseline files:

- `scripts/add-copyright.mjs`
- `scripts/format-with-protected-headers.mjs`
- `src/features/channels/components/drawers/channel-mutate-drawer.tsx`
- `src/features/channels/lib/channel-form.ts`

This follow-up removes the outstanding overlay formatting issue, but it does not
clear the global lint and copyright failures, the 38 inherited root `dto`/`types`
imports, the unavailable local race verification, or the lack of an authorized,
running isolated candidate environment and runtime smoke tests. It does **not** make
this migration deploy-ready.

## Future upstream sync workflow

Use this workflow for normal upstream updates after this migration is merged. It
assumes the verified production/default branch and `upstream/main` share the migration
ancestor; it is not an instruction to modify a running deployment.

1. Start from the current verified production/default branch. Before creating the
   sync branch, record `<verified-base>` as that branch's verified commit SHA, then
   create a named branch such as `codex/upstream-sync-YYYYMMDD`. Do not develop
   directly on `master` or the default branch.
2. Run `git fetch upstream --tags --prune`, then review
   `<verified-base>..upstream/main` with `git log`, `git diff --stat`, and any
   necessary `git diff` views. Inspect overlay-sensitive areas before merging:
   RelayKit/Codex behavior, token model/controller/router, keys UI, and MooD theme
   and isolated Windows deployment files.
3. Merge with `git merge --no-ff upstream/main`. After this migration there should be
   a common ancestor; do not use `--allow-unrelated-histories` and do not resolve a
   broad conflict set with global `--ours` or `--theirs` choices.
4. Resolve conflicts in this order: preserve upstream architecture, shared DTOs,
   router conventions, and build behavior first; then restore only the minimal MooD
   brand/theme and isolated Windows Compose overlay; then restore the token API
   contract and tests; finally adapt Codex image behavior and tests to the current
   RelayKit implementation.
5. Run the full quality gate: root and RelayKit Go validation; web i18n, typecheck,
   tests, lint, formatting, and build; and static Compose configuration validation.
   Run isolated-candidate smoke tests only when separately authorized. Do not merge
   unresolved validation failures into the default branch.
6. Record the old and new upstream SHAs, conflicts and resolutions, validation
   results, and rollback refs. Push only the sync branch first; merge it after required
   CI is green and the normal review/approval process is complete.

### Rollback rules

Keep the legacy preservation branch and tag. Revert an individual overlay change with
an exact `git revert <commit>` when appropriate; do not reset or rewrite upstream
history to remove an overlay. Before traffic is switched, a failed candidate can be
deleted by removing its candidate branch and isolated candidate resources, which does
not affect the old production deployment.

## Remote backup status on 2026-08-04

The user repository (`origin`) is
`https://github.com/chen111111111112121/MooD-API.git`. The following references
were pushed safely in this order and initially verified remotely:

1. legacy branch `mood/legacy-20260731` at
   `74185a4d75960eb26c94921b670b0b80cbdc39a0`;
2. annotated tag `mood-legacy-20260731`, whose tag object is
   `f17a8d74df7b1f9cbff5e82ce9e6bd03163b5035` and whose local peeled target is the
   same legacy commit;
3. candidate branch `codex/upstream-sync-20260731` at
   `42a60fffef6be16fa8a782b10320388d2e1c14a9`, configured to track its `origin`
   branch.

This operation did not force-push, push `master`, change a default branch, push to
`upstream`, create a pull request, or perform Docker, candidate, production, or
traffic-switch actions. A later optional read-only remote query encountered an
`schannel` TLS handshake failure after the successful pushes and initial remote
verification. That later query does not by itself invalidate the completed pushes;
local tracking references, reflogs, and the locally peeled tag target corroborate the
recorded backup state, subject to normal future remote verification.

The cloud backup is present, but the candidate has not been deployed and remains not
deploy-ready: the documented quality gates (including inherited import/frontend debt,
local race-verification limitation, and authorized candidate runtime smoke tests) are
still unresolved.
