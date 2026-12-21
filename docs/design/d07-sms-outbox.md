# D07 design: persistent SMS outbox and worker

Status: **agreed with the owner** (2026-12-10; questions decided in §14), except the form of the
worker loop, which is **OPEN** (§9, §14.5). Checked
against the code and corrected 2026-12-16 (§14.4). Written by
the lead; briefs for D07 are written from this file. Decisions it implements: D07, D07a, D16, D10,
D06 (caps), D05 (message rules), D13 (worker shutdown), D21 (status codes), D03 (split
interfaces), D11 (config).

## 1. Goals and non-goals

Goals:
- No send is lost on restart or crash. The only exception: sends that were running when the
  process died (at most `SMS_WORKER_CONCURRENCY`) become `failed`, because nobody knows
  whether the provider got them.
- A paid SMS is never sent twice when the outcome is ambiguous (at-most-once on doubt).
- Bounded work: a fixed number of concurrent gateway calls, timeouts on every call.
- Status is visible per message and per recipient (`GET /messages/{id}`).
- Testable without sleeps: single-pass functions and an injected clock.

Non-goals (later, separate designs): provider status webhooks (`delivered`/`undelivered`,
D10), multi-provider routing, scheduled sends, per-sender quotas over time, SMS segment
counting (D19), auth scoping (D08).

## 2. Request path: `POST /send_message` (D16)

Request:
```json
{"sender_id": "uuid", "message": "Hello", "contact_ids": ["uuid"], "group_ids": ["uuid"]}
```

`service.sendMessage(ctx, req)` does, in order:
1. `req.validate()` (D05, D06):
   - `message`: not whitespace-only, ≤ 1028 characters, control characters only `\n`/`\r`.
   - `sender_id` not `uuid.Nil`.
   - at least one of `contact_ids` / `group_ids` non-empty;
     `len(contact_ids) + len(group_ids)` ≤ 100, else `ErrTooManyRecipients` (400). The limit
     counts the IDs as sent; duplicates are removed after it (D16).
2. `resolver.senderNumber(ctx, senderID)`: not found → `ErrSenderNotFound` (400, D21).
3. `resolver.resolve(ctx, contactIDs, groupIDs, maxRecipients)` → recipients
   `[{contact_id, number}]`, **each contact once** whether named directly or through any number
   of groups, plus `notFound{contact_ids, group_ids}` in request order, each ID once. A group
   that exists but has no members is *not* "not found"; it just contributes nothing. More than
   1000 contacts → `errTooMany` → `ErrTooManyRecipients` (400), nothing stored (D06, owner
   2026-12-22). How `resolve` works: §2.1.
4. Per recipient, before anything is stored:
   - the stored number goes through `validate.PhoneNumber` (D05); not E.164 → recipient is
     stored as `failed`, `error_message = "invalid number"`, never sent;
   - if `SMS_ALLOWED_PREFIXES` is set and the number matches none → stored as `failed`,
     `"destination not allowed"`, never sent; the rest of the message goes out (D06; §14.1).
5. `deduplicateByPhone` on the sendable recipients, by the **normalized** number from step 4,
   and that same normalized text is stored: `checkNewMessage` compares pending numbers as exact
   text (two contacts can share one phone).
6. Zero sendable recipients → `ErrNoValidRecipients` (400, "no valid recipients"), nothing
   stored. (No second cap here: `resolve` already allows at most 1000 contacts.)
7. `outbox.createMessage(ctx, newMessage, now)`: **one transaction** inserts the `messages` row
   and all recipient rows (sendable ones `pending`, the rest `failed` as above)
   with a pgx batch inside the transaction. `group_id` is no longer recorded, always NULL: a
   contact can come through several groups (owner, 2026-12-22; the column goes in the migration
   fix pass). The request timeout must not turn a saved message into an error reply (owner,
   2026-12-22; how is open, see `notes.md`).
8. Response **202**, `Content-Type: application/json` (D07a, D21):
   ```json
   {"message_id": "uuid", "status": "pending", "status_url": "/messages/uuid",
    "recipients": 12, "rejected": 1, "not_found": {"contact_ids": [], "group_ids": []}}
   ```
   `recipients` counts the sendable ones; `rejected` counts those stored as `failed` in
   step 4 (invalid number, destination not allowed). The reasons are per recipient behind
   `status_url`. RFC 9110 §15.3.3 asks a 202 body to describe the request's current
   status; there is no current standard header for "accepted, with a caveat" (`Warning` is
   obsoleted by RFC 9111), so the count lives in the body.

No goroutine is started; nothing is sent on the request path. `/send_sms` is removed (D16).

### 2.1 `resolve` (owner, 2026-12-22)

Three small queries in **one read-only REPEATABLE READ transaction**, so they share one
snapshot: a group deleted between the queries can't be reported as found but empty. Read-only,
so it takes no locks and can't fail on conflicts. An empty ID list skips its query.

```sql
-- 1. groups that exist (an empty group is simply found)
SELECT id FROM contact_groups WHERE id = ANY($1)

-- 2. direct contacts that exist
SELECT id FROM contacts WHERE id = ANY($1)

-- 3. every contact once, named directly or through any group
SELECT id, number FROM contacts WHERE id = ANY($1)
UNION
SELECT c.id, c.number
FROM contact_group_members m
JOIN contacts c ON c.id = m.contact_id
WHERE m.group_id = ANY($2)
LIMIT $3          -- limit + 1, so "more than limit" is visible
```

- More than `limit` rows → `errTooMany`. The `+ 1` stays inside the repository; the service passes
  `maxRecipients` (1000, D06) and only sees the sentinel.
- The not-found lists come from queries 1 and 2 in Go (`missing`): request order, each ID once.
- Numbers come back as stored; the service validates them (step 4).
- Only what comes back is bounded: the database still reads every member row of the requested
  groups (`UNION` needs them all). Fine at this scale; a hard bound on database work would need
  a group size cap.
- With D08, `resolve` takes the sender ID, and queries 1 and 3 filter on
  `contact_groups.sender_id`.

## 3. `GET /messages/{id}` (D07a)

200:
```json
{"id": "uuid", "sender_id": "uuid", "status": "pending|sent|partial|failed", "created_at": "...",
 "recipients": [{"contact_id": "uuid", "status": "pending|sending|sent|failed",
                 "attempts": 1, "sent_at": "...", "error_message": "..."}]}
```
The message `status` is **not stored**: it is derived from the recipients on every lookup
(owner, 2026-12-10; §8), so it can't drift from them.

No phone numbers or message body in the response (personal data stays out of status
polling). Invalid UUID → 400 `invalid message_id`; unknown → 404 `message not found`.
Not scoped per sender until D08. At most 1000 recipients per message (D06), so no paging.

## 4. Schema

**In the migration baseline** (006, 2026-12-18, owner; replaces the planned slice-2 migration):
- `status` is TEXT with `CHECK (status IN ('pending', 'sending', 'sent', 'failed'))`, not an enum,
  so values can be added or removed in a normal transaction (the webhook statuses, D10).
- `attempts INT NOT NULL DEFAULT 0`, `next_attempt_at TIMESTAMPTZ NOT NULL DEFAULT NOW()`,
  `claimed_at TIMESTAMPTZ`.
- `CHECK ((status = 'sending') = (claimed_at IS NOT NULL))`: the rule from §8, enforced.
- Indexes:
  - due rows: `ON message_recipients (next_attempt_at) WHERE status = 'pending'`
  - stuck claims: `ON message_recipients (claimed_at) WHERE status = 'sending'`
  - `ON message_recipients (message_id)`

**Slice 5, together with the new send path:** one migration drops `messages.status` and
`message_status_enum` (derived now, §8). `main`'s old send path fails between applying it and
merging the branch; accepted, nothing is in production (owner, 2026-12-16). Down re-adds the column
with default `'pending'`; the old values can't be restored, the PR must say so (D18 exception).

Old rows aren't cleaned up by a migration: today's code can leave `pending` rows and zero-UUID
`group_id`s behind, so the dev database is rebuilt before the worker starts for the first time.

Not in the schema yet: webhook fields (`delivery_status`, `delivery_updated_at`, unique
`(provider_name, provider_message_id)`). They come with the webhook design (D10).

## 5. Package layout (`internal/sms`)

| File | Contents |
|---|---|
| `error.go` | repo sentinels `errNotFound`, `errForeignKey`, `errInvalidInput` (refused before the database, 500) and `errTooMany` (`resolve` over `limit`); `errUnavailable` comes in slice 5 with the 503 mapping (D01, D21, owner 2026-12-21); API sentinels below |
| `service.go` | `smsGateway` interface (implemented in another package, D03); `sendMessage`, `getMessage`, `deriveStatus` (back with the slice 5 service, owner 2026-12-22); request types and `validate()`; `NewService` returns the concrete type (D03) |
| `worker.go` | `worker`, `NewWorker`, `Run` (exported, `main` calls them), `processNext`, `recoverStale` |
| `repository.go` | the three role interfaces `workerStore`, `recipientResolver`, `outboxStore` next to `PGXRepository`, which implements them (D03); all SQL |
| `repository_legacy.go` | the old send path (`LegacyPGXRepository`, `Legacy*` types) until slice 5 deletes it |
| `handlers.go` | `SendMessage` (`POST /send_message`), `GetMessage` (`GET /messages/{id}`) |

The gateways are in their own package, `internal/gateway` (D10): the types `Message` and `Result`,
the sentinels `ErrRetryable`, `ErrPermanent` and `ErrUnknown`, and one file per provider. The
`smsGateway` interface stays in `sms` (its implementations are in another package): in
`service.go` until the worker takes over the sending, then in `worker.go`. Constructors return
the concrete type and panic on nil (D03).

Role interfaces (unexported, in `repository.go` next to `PGXRepository`, D03). The service gets
`recipientResolver` and `outboxStore`, the worker only `workerStore`, so the worker can't create or
read messages:
```go
type recipientResolver interface {
    senderNumber(ctx context.Context, senderID uuid.UUID) (string, error)
    resolve(ctx context.Context, contactIDs, groupIDs []uuid.UUID, limit int) (resolved, error) // §2.1; errTooMany over limit
}

type outboxStore interface {
    createMessage(ctx context.Context, m newMessage, now time.Time) (uuid.UUID, error) // now: caller's clock (§12)
    getMessage(ctx context.Context, id uuid.UUID) (messageView, error)
}

type workerStore interface {
    claimNext(ctx context.Context, now time.Time) (claimedRecipient, error) // errNotFound: nothing due
    markSent(ctx context.Context, id uuid.UUID, now time.Time, provider, providerMsgID string) error
    markRetry(ctx context.Context, id uuid.UUID, next time.Time, reason string) error
    markFailed(ctx context.Context, id uuid.UUID, reason string) error
    failStale(ctx context.Context, cutoff time.Time) (int, error) // rows marked failed
}
```
`claimedRecipient{ID, MessageID, To, From, Body string/uuid…, Attempts int}`; the exact
field list goes in the repository brief.

## 6. Claiming (one statement)

```sql
WITH due AS (
    SELECT id
    FROM message_recipients
    WHERE status = 'pending' AND next_attempt_at <= $1
    ORDER BY next_attempt_at
    LIMIT 1
    FOR UPDATE SKIP LOCKED
)
UPDATE message_recipients r
SET status = 'sending', claimed_at = $1, attempts = r.attempts + 1
FROM due, messages m, senders s
WHERE r.id = due.id AND m.id = r.message_id AND s.id = m.sender_id
RETURNING r.id, r.message_id, r.phone_number, r.attempts, m.body, s.phonenumber
```
`$1` = the worker's clock. `'pending'` stays a literal, not a parameter: only then can Postgres use
the partial due-rows index, also with the generic plans pgx's prepared statements get. `SKIP LOCKED` keeps two claims from getting the same row, also
when several copies of the program run. All worker SQL takes `now` as a parameter; no
`NOW()` in worker queries (testable with a fixed clock).

## 7. One send: `processNext(ctx) (bool, error)`

Claims **one** recipient, sends it and saves the result. At most `SMS_WORKER_CONCURRENCY` run at
the same time. A row is only claimed when it can be sent right away, so a slow send never holds
up other claimed rows. Rows nobody has claimed stay `pending` and survive a restart or crash.
These steps are the same for both loops in §9. With the semaphore loop, steps 1–2 run in the
loop and step 3 in a goroutine, so the function is cut in two there.

1. If `ctx` is done, return `false` (no new claims on shutdown).
2. `claimNext` with `context.WithTimeout(context.WithoutCancel(ctx), 5s)`. Nothing due →
   return `false`.
3. Send and record. A `defer recover()` around this step logs a panic at Error with
   `recipient_id` and marks the recipient `failed`, `"internal error"` (ambiguous →
   at-most-once); the worker goes on with the next row.
   - Send with `context.WithTimeout(context.WithoutCancel(ctx), SMS_GATEWAY_TIMEOUT)`, so
     shutdown doesn't cut a send in half.
   - Record with its own `context.WithTimeout(context.WithoutCancel(ctx), 5s)`:

| Gateway result | Record |
|---|---|
| success | `markSent(id, now, gw.Name(), providerMsgID)` |
| `gateway.ErrRetryable` and `attempts < SMS_MAX_ATTEMPTS` | `markRetry(id, now + backoff(attempts), "retryable: <short>")`, back to `pending` |
| `gateway.ErrRetryable` and attempts exhausted | `markFailed(id, "gave up after N attempts")` |
| `gateway.ErrPermanent` | `markFailed(id, "rejected by provider")` |
| `gateway.ErrUnknown` or anything else | `markFailed(id, "outcome unknown")`, never retried |

   `backoff(n) = min(30s · 2^(n−1), 15 min)`. `error_message` never contains the phone
   number, the body or the provider's response text (personal data, size); at most 1028
   characters. The worker cuts reasons and the provider's ID to the column length (1028, by
   characters) and drops NUL bytes before `mark…`: otherwise the update fails, and a sent SMS later
   shows as "claim expired" (worker-store review, 2026-12-18). The real gateway checks the
   provider's ID too. `markSent` refuses an empty provider name (`errInvalidInput`, a bug), but
   stores an empty provider ID as NULL: the SMS went out, and refusing it would later show it as
   "claim expired" (owner, 2026-12-22).
4. Return `true`.

## 8. Message status (derived) and stale claims

**Message status is derived on lookup, never stored** (owner, 2026-12-10). The worker,
retries, stale recovery and later the webhooks only ever write recipient rows; there is no
second copy to keep in sync. The repository's `getMessage` reads the recipients once and
returns them as they are; the service derives the status from those same rows (`deriveStatus`
in `service.go`, a business rule, owner 2026-12-21), so the status and the recipient list in one
response always agree (two separate queries could disagree when the worker writes in between).
Rule (§14.2): any recipient still `pending`/`sending` → `pending`; all `sent` → `sent`;
none `sent` → `failed`; otherwise `partial`. A message without recipients is `failed`: the new
code can't create one, but today's code saves the message and its recipients separately, so
old ones can exist. Recipients stored as `failed` at creation
(§2 step 4) count as failed, so "some rejected, the rest sent" is `partial`. Webhooks
(D10) later extend this one rule (`delivered`/`undelivered`). Cost: at most 1000 rows per
message (D06) through the `message_id` index. If filtering or listing messages by status
is ever needed at scale, add a cached column or index then, not before.

**Rule: a result is only recorded on a row that is still `sending`** (lead, 2026-12-18), with one
exception. `markRetry` and `markFailed` have `WHERE id = $1 AND status = 'sending'` and return
`errNotFound` when nothing changed: a slow send may have been failed by `failStale` in the
meantime, and a late retry must not bring it back. `markSent` also accepts a row that `failStale`
failed (`status = 'failed'` with exactly its reason): the SMS did go out and was paid for, and the
provider message ID is needed for webhooks. It can't cause a resend, because only `pending` rows
are claimed (owner, 2026-12-21). Any other late result: the worker logs it and moves on.

**Rule: `claimed_at` is set exactly while a row is `sending`.** `claimNext` sets it; `markSent`,
`markRetry`, `markFailed` and `failStale` clear it. The database enforces it with a CHECK constraint
(§4), so a forgotten clear fails at once, and the integration tests check `claimed_at` after each
transition.

`recoverStale(ctx) (int, error)`: `failStale(now − SMS_CLAIM_TTL)` sets `sending` rows
(it filters on `status` and `claimed_at` both) with an older `claimed_at` to `failed`, `"outcome unknown: claim expired"`, clears
`claimed_at`, and returns how many. Every instance uses its own clock: one running more than about
`SMS_CLAIM_TTL` − 20 s (100 s with the defaults) ahead fails other instances' sends while they're
still running. Never a double send, and a late success is still recorded (§8 rule above), but a send that
fails late keeps the stale reason. Keep the clocks in sync (NTP).
A stale claim is never resent (the process may have
died after the provider accepted it).

## 9. Run loop and lifecycle (D13)

`Run(ctx) error` calls `recoverStale` once and then every 30 s, runs the sending loop until `ctx`
is done, and then waits for all running sends. After an error (logged) or when nothing is due,
the loop waits one poll interval (`select` on `ctx.Done()` and a timer).

**OPEN: the form of the loop.** The owner decides before slice 4 (§13):

| | Worker pool | Semaphore loop |
|---|---|---|
| How | `SMS_WORKER_CONCURRENCY` goroutines, each calls `processNext` again and again | one loop: wait for a free slot, claim one row, send it in a new goroutine, which frees the slot |
| Idle | one small query per worker and poll interval (10 per second) | one query per poll interval |
| Code | each worker is a plain loop | the slot must be freed on every path: nothing due, claim error, panic |

Both claim one row per free slot and have the same limit, crash behaviour and shutdown. The
schema, the SQL, the store interface and the settings don't depend on the choice. With the
semaphore, the slot must be taken **before** the claim: otherwise claimed rows wait, and a crash
marks them `failed` without sending them.

`main` starts `go worker.Run(ctx)` with the signal context and a `done` channel. The signal
stops the HTTP server and the worker **at the same time**: `server.Shutdown`
(`HTTP_SHUTDOWN_TIMEOUT`, 15 s) and the last running sends (claim 5 s + send
`SMS_GATEWAY_TIMEOUT` + record 5 s = 20 s) overlap. `main` waits for both, at most 20 s after
the signal, then closes both DB pools. That fits in compose's `stop_grace_period: 30s`. A
gateway timeout above 15 s would need a longer grace period. Messages accepted while the
server shuts down stay `pending` and go out after the restart.

**The worker runs in the API process on purpose** (owner, 2026-12-17). With one database and one
compose stack that's the simplest. The API and the worker only meet in the database, so the
worker can become its own service later without changing the schema, the SQL or the API: its
few lines of wiring move to `cmd/worker/main.go`, and compose gets one more service.

To keep that cheap, the worker shares only the logger with the HTTP side:
- **Its own DB pool**, 5 connections (a constant). It also helps today: busy HTTP requests can't
  keep a worker from saving the result of a paid SMS. `NewPGXPool` gets the number of
  connections as an argument.
- **Its own gateway.** Nothing on the request path uses one.
- **Its own config section**, `SMSConfig` (D11). `NewService` only gets `SMS_ALLOWED_PREFIXES`, as
  an argument.
- **Its own interface**, `workerStore` (§5).

Split it when an API deploy must not pause sending, or when the worker has to be scaled or
restarted on its own. Running several copies of the API isn't a reason by itself: they don't
claim the same rows (§6). But every copy brings its own worker, so sends at the same time =
copies × `SMS_WORKER_CONCURRENCY`, which matters if the provider limits it.

## 10. Configuration (D11)

| Key | Default | Rule |
|---|---|---|
| `SMS_PROVIDER` | `dryrun` | known provider name (D10) |
| `SMS_WORKER_CONCURRENCY` | 10 | 1–100, sends at the same time (§7) |
| `SMS_WORKER_POLL` | `1s` | > 0 |
| `SMS_MAX_ATTEMPTS` | 5 | 1–20 |
| `SMS_GATEWAY_TIMEOUT` | `10s` | > 0 |
| `SMS_CLAIM_TTL` | `2m` | > gateway timeout + 10 s (claim and record, 5 s each) |
| `SMS_ALLOWED_PREFIXES` | empty (all allowed, startup warning) | each `+` and 1–6 digits (D06) |

## 11. Errors and status codes (D21)

| Sentinel | Status | Message |
|---|---|---|
| `ErrInvalidJSON` | 400 | `invalid json body` |
| `ErrInvalidRequest` | 400 | `invalid request parameter(s)` |
| `ErrTooManyRecipients` | 400 | `too many recipients` |
| `ErrNoValidRecipients` | 400 | `no valid recipients` |
| `ErrSenderNotFound` | 400 | `sender not found` (ID in the body, D21) |
| `ErrInvalidMessageID` | 400 | `invalid message_id` |
| `ErrMessageNotFound` | 404 | `message not found` |
| `ErrServiceUnavailable` | 503 | `service temporarily unavailable` (D21) |

413 comes from `feat/body-limit` (D06). The repository's `errInvalidInput` has no case of its
own: it's a caller bug and falls through to 500 (D01, owner 2026-12-22).

## 12. Testing

Tests come with the new code. Today's send path is replaced, so it gets none (owner, 2026-12-17).

- **Unit:** `validate` (message rules, caps, dedup of IDs), `backoff`, outcome classification, `deduplicateByPhone`; handlers with a stub service
  in-process (`httptest.NewRecorder`, no server; notes S21).
- **Clocks:** `next_attempt_at` defaults to the database's `NOW()`, but the worker compares it with
  its injected clock. Test fixtures set `next_attempt_at` explicitly, otherwise a fixed clock in
  the past finds nothing due.
- **Integration (real DB, fake gateway, fixed clock):** `createMessage` is atomic (a
  failing batch leaves no message row); `claimNext` never hands the same row to two
  parallel `processNext` calls; one call claims one row and the rest stay `pending`; with
  nothing due it returns `false`; retry scheduling by advancing the clock; attempts
  exhausted → failed; unknown outcome → failed, not retried; `recoverStale`;
  a panicking gateway marks the recipient failed and the process survives;
  `GET /messages/{id}` shape; the 202 body; the derived message status for each case
  (some pending/sending, all sent, none sent, mixed, rejected-at-creation plus sent, no
  recipients).
- **Lifecycle:** `Run` returns after cancel; one blocked send doesn't stop the others; an in-flight send (fake gateway blocks on a
  channel) completes and is recorded before `Run` returns. Channels and `select` with a
  timeout, no `time.Sleep`.
- **Fake gateway** (test files only): records calls behind a mutex; per-number behaviour:
  ok, retryable, permanent, unknown, panic, block-until-released.

## 13. Slices (branches, in order; all go through test-engineer and reviewer)

The config work that used to be slice 0 is done in a smaller form (#34, D11). Each slice adds
the §10 keys it uses.

1. **D10 gateway** (`feat/sms-gateway`, done in #42): `internal/gateway` with the dry-run gateway, delete
   the old gateways (the sentinels come with slice 4); adapt today's send goroutine to the new interface so nothing breaks.
2. **Schema:** done in the migration baseline (§4).
3. **Repository**, in two branches. The old send path moved to `repository_legacy.go` with
   `Legacy*` names, so the new SQL has the final names (`PGXRepository` in `repository.go`) and
   slice 5 only deletes the legacy file (owner, 2026-12-19).
   - `feat/sms-outbox-store` (merged by the owner at `4b408b0`, 2026-12-22): `workerStore`
     (§5, §6, §8: claim, mark, failStale), `recipientResolver` and `outboxStore` (createMessage
     in one transaction, getMessage), with integration tests. The worker SQL, first planned as
     `feat/sms-worker-store`, came in the same branch. `resolveGroups` is a stub there.
   - `feat/sms-resolve`: `resolve` as in §2.1, and the unit tests (`notes.md`).
4. **Worker** (`feat/sms-worker`): §7, §8 (`recoverStale`) and `Run` from §9, with tests. The
   form of the loop must be decided first (§9). `main`
   does **not** start it yet: today's goroutine sends the same `pending` rows, so every message
   would go out twice. Needs the worker SQL (in `main` since `feat/sms-outbox-store`); `fix/db-pool-timeouts` is done (#45).
5. **API switch** (`feat/send-message`): §2, §3, D16 route and body, remove the goroutine
   and `/send_sms`, start the worker in `main` with its own DB pool and the shutdown from §9, update the UI console
   and README; plus the second migration (§4).
6. **First real gateway** (`feat/gateway-<provider>`, D10): last on purpose (owner,
   2026-12-16). Before slice 5 the send path has no recipient limit, and these messages cost
   money. The provider isn't chosen yet.

## 14. Decisions (owner, 2026-12-10)

1. **Disallowed destinations (D06 allowlist):** those recipients are stored as `failed`,
   "destination not allowed", never sent; the rest of the message is sent. The 202 body
   reports them as `"rejected": n` (§2 step 8). Rejected alternative: 400 for the whole
   request (one foreign number would block a whole group).
2. **Mixed outcome:** all sent → `sent`, none sent → `failed`, some → `partial`. Rejected
   alternative: `sent` when at least one was sent (hides failures).
3. **Message status is derived, not stored** (§8): computed from the recipients on lookup,
   so the worker, retries, stale recovery and webhooks only write recipient rows.
   `messages.status` and `message_status_enum` are dropped in slice 5. Rejected
   alternative: a stored aggregate kept in sync by a roll-up on every path (more code, can
   drift; fast filtering by status isn't needed today).
4. **Corrections after checking the code** (owner, 2026-12-16): claim only what is sent right
   away, no `SMS_WORKER_BATCH` (§7); a message without recipients is `failed` (§8); the real
   gateway comes last (§13).
5. **OPEN: worker pool or semaphore loop** (§9). Decided so far (owner, 2026-12-17): not one loop
   that claims 10 and waits for all of them, because one slow send holds up the other nine.
6. **The worker stays in the API process for now, ready to be split off** (owner, 2026-12-17, §9).
