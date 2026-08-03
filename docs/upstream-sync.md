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