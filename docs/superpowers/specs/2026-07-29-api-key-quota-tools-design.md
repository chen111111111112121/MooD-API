# API Key Quota Reset and Usage Export Design

## Scope

Add two administrator-only actions to the authenticated API Keys page:

1. Reset quota usage for every API key owned by the currently signed-in administrator.
2. Export per-key usage for an inclusive local-calendar date range.

The actions never affect API keys owned by another user.

## Quota Reset

The reset endpoint accepts the current administrator's password in the JSON request body. It is protected by the existing session authentication, administrator authorization, and critical rate limiter. The password is compared with the current user's stored bcrypt hash and is never logged or persisted.

For every key owned by that administrator:

```text
remain_quota = remain_quota + used_quota
used_quota = 0
```

An exhausted key becomes enabled when its restored remaining quota is positive. Disabled and expired keys keep their status. Other key configuration is unchanged.

The database changes are transactional. Pending batched token-quota deltas for affected keys are discarded only after the transaction succeeds because they represent usage that occurred before the reset. Redis entries for affected keys are invalidated after commit. The operation records an administrator system log containing only the affected key count and restored quota.

## Usage Export

The frontend sends Unix-second boundaries using a half-open range:

```text
created_at >= start_time
created_at < end_time
```

The chosen end date is converted to the following local midnight, so both dates shown in the dialog are inclusive.

The main database and log database may be separate. The backend therefore:

1. Reads current key identities from `DB`.
2. Aggregates consumption and refund logs from `LOG_DB`, grouped by `token_id`.
3. Merges both result sets in Go.

Current keys with no usage are included. Keys deleted after producing logs are also included with their historical ID and name, an empty masked key, and `deleted=true`.

Each row contains:

- token ID, current/historical name, masked key, and deletion marker;
- consumed quota, refunded quota, and net quota;
- request count;
- prompt, completion, and total tokens.

Consumption logs contribute quota, request count, and tokens. Refund logs subtract from net quota but do not add request or token counts. The endpoint returns JSON; the browser produces a UTF-8 BOM CSV with properly escaped cells and both raw quota and formatted display values.

## UI

Only administrators see the two new header actions.

- Reset opens a destructive confirmation dialog with a password field.
- Export opens a dialog with start and end date inputs, defaults to the current month, validates the range, fetches aggregate rows, and downloads a CSV.

Successful reset refreshes the key table. Errors use the existing toast pattern. All user-facing strings are translated in en, zh, fr, ja, ru, and vi.

## Security and Failure Handling

- The backend scopes every query by the authenticated administrator ID.
- Exported keys are masked; raw key material is never returned.
- Invalid passwords return the same generic verification failure.
- Invalid or reversed ranges are rejected.
- Reset database failure leaves pending batched deltas intact.
- Cache invalidation errors are logged without exposing keys or passwords.
- Historical accuracy depends on retained consumption/refund logs; the UI states this limitation.

## Verification

- Model tests cover reset arithmetic, status transitions, user isolation, transactional behavior, and split main/log databases.
- Controller tests cover administrator scope, password rejection, range validation, and response shape.
- Frontend tests cover CSV escaping and raw/formatted columns.
- Final checks run Go tests, frontend unit tests, i18n sync, typecheck, lint, format check, and production build.
