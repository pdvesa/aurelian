# Twilio (first provider)

> **Status: verified 2026-11-29** by the lead against the source pages below; the send
> part, trial limits and Finland rules were checked again on 2026-12-15. Gaps that the
> pages don't answer are listed under "Not verified". Implementers treat the **Send** and
> **Config** sections as the spec. The webhook sections are facts for a later design (D10).

## Source docs (read 2026-11-29)

- Message resource (send API, status values):
  https://www.twilio.com/docs/messaging/api/message-resource
- Track outbound message status (status callbacks):
  https://www.twilio.com/docs/messaging/guides/track-outbound-message-status
- Which status changes trigger callbacks:
  https://www.twilio.com/docs/messaging/guides/outbound-message-status-in-status-callbacks
- Webhook security (signature validation):
  https://www.twilio.com/docs/usage/webhooks/webhooks-security
- Webhook security reference (duplicates, replay, endpoint security):
  https://www.twilio.com/docs/usage/api-security-reference-guide/webhook
- Signature algorithm, step by step: https://www.twilio.com/docs/usage/security
- REST responses and error body: https://www.twilio.com/docs/usage/twilios-response
- Retries / 429: https://www.twilio.com/docs/usage/rest-api-best-practices
- Error codes: https://www.twilio.com/docs/api/errors/20429, `/21211`, `/21610`, `/30003`
- Trial account: https://www.twilio.com/docs/usage/tutorials/how-to-use-your-free-trial-account
- Finland SMS rules: https://www.twilio.com/en-us/guidelines/fi/sms

## Before real sending (read 2026-12-15)

**Finland requires registered senders.** The page says registration is required for all
sender IDs sent to Finland, including alphanumeric names, Finnish and international long
codes, and short codes.
- Since 2 November 2026, operators block messages from unregistered Finnish numbers. They
  block unregistered names or show them as "Roskaposti" (spam).
- Registering an alphanumeric name takes "up to 3 weeks".
- Finnish long codes are supported for sending. International long codes are not supported
  by the operators: delivery is best effort and the sender is replaced by a generic name.
- Gambling and lottery content is prohibited.

**A trial account can't test our send path.** It only sends Twilio's own templates ("Custom
message bodies ... aren't available during trial"), to at most 5 verified numbers, and it
expires after 30 days.

## Send

- `POST {base}/2010-04-01/Accounts/{AccountSid}/Messages.json`, base
  `https://api.twilio.com`. `AccountSid` matches `^AC[0-9a-fA-F]{32}$`.
  The `.json` suffix is required (the 2010 API defaults to XML).
- Body: `application/x-www-form-urlencoded`.
- Auth: HTTP Basic. The docs use an **API key**: user = API key SID, password = API key
  secret. Twilio recommends API keys over Account SID + Auth Token, so we use the key.
- Params we send:
  - `To`: E.164 (`+` country code + number, no spaces). Required.
  - `From`: E.164 Twilio number owned by the account (our `senders.phonenumber`).
  - `Body`: up to 1600 characters (our limit 1028 is lower). Segments are 160 GSM-7 or
    70 UCS-2 characters.
  - `StatusCallback`: only when configured. Must have a valid hostname, no underscores.
    It overrides a Messaging Service-level callback.
- Params we don't use: `MessagingServiceSid`, `SendAt`/`ScheduleType`, `ValidityPeriod`
  (default 36000 s), `MediaUrl`, `ContentSid`.
- **No idempotency key exists.** Twilio can't de-duplicate a resent request, so a
  retried request whose first copy reached Twilio sends a second SMS.
- Success: **`201 Created`**, JSON Message resource. Fields we read: `sid`
  (`^(SM|MM)[0-9a-fA-F]{32}$`, 34 chars, this is our `provider_message_id`) and
  `status` (initially `queued` without a Messaging Service). The docs say not to use
  `error_code`/`error_message` on the resource programmatically.
- Error: JSON `{"status": <http>, "message": "...", "code": <int, optional>,
  "more_info": "<url, optional>"}`. Example: `400`, code `21201` "No to number is specified".

### HTTP status → our classification (D10)

| HTTP | Meaning (Twilio) | Ours |
|---|---|---|
| 201 | created | success, store `sid` |
| 400 | invalid request (e.g. 21211 invalid To, 21610 recipient opted out with STOP) | `gateway.ErrPermanent` |
| 401 | credentials missing or invalid | `gateway.ErrPermanent` (config error, log at Error) |
| 404 | resource not found (wrong AccountSid) | `gateway.ErrPermanent` |
| 429 | concurrency limit hit (code 20429), "the request wasn't processed and you can safely retry" | `gateway.ErrRetryable` |
| other 4xx | | `gateway.ErrPermanent` |
| 500 | internal error; the docs don't say whether the message was accepted | `gateway.ErrUnknown` |
| 503 | "Try again later."; the docs don't say whether the message was accepted | `gateway.ErrUnknown` |
| other | | `gateway.ErrUnknown` |

Transport errors: failure to connect (dial or DNS, nothing reached Twilio) is
`gateway.ErrRetryable`. A timeout or a broken connection after the request was written is
`gateway.ErrUnknown`. Unknown outcomes are never resent, because there is no idempotency key.

No numeric rate limits are published. Twilio queues messages above the account's send
rate itself. The docs recommend exponential backoff on 429; no `Retry-After` header is
documented.

## Status callback (delivery-report webhook)

- Twilio sends `POST`, `Content-Type: application/x-www-form-urlencoded`, to the
  `StatusCallback` URL of the message. **HTTPS with a valid, trusted cert only**
  (self-signed is refused), so local dev needs a tunnel.
- Our response: `200`, no body required.
- Params (the set "is subject to change", and new ones are added without notice):
  - `MessageSid`: the message SID (= `sid` from send). `SmsSid` is the same value.
  - `MessageStatus`: the status at callback time. `SmsStatus` is the same value.
  - `AccountSid`, `From`, `To` (personal data, never log).
  - `ErrorCode`: present for `failed` / `undelivered`, e.g. `30003` unreachable handset.
  - `RawDlrDoneDate`: carrier `YYMMDDhhmm`, for most `delivered`/`undelivered`. Not used.
  - `ChannelStatusMessage`, `ChannelPrefix`, `ChannelInstallSid`, `EventType`:
    non-SMS channels. Not used.
- No callback for the initial status (`queued`). Without a Messaging Service the
  sequence is `queued → sending → sent | failed`, then `sent → delivered | undelivered`.
  `read` exists for RCS/WhatsApp only.
- **Callbacks can arrive out of order** (documented) and **can be duplicated** ("at
  least once ... might send duplicates"). Handlers must be idempotent.

### MessageStatus → our delivery status (proposal, decided with the webhook design)

| Twilio `MessageStatus` | Ours |
|---|---|
| `delivered`, `read` | `delivered` |
| `undelivered`, `failed` | `undelivered`, with the `ErrorCode` kept as the reason |
| `queued`, `sending`, `sent`, `accepted`, `scheduled`, `canceled`, anything else | ignored, still 200 |

## Signature validation

Header `X-Twilio-Signature`. Algorithm for a form-encoded POST (from /docs/usage/security):

1. Start with the full URL as configured in Twilio (scheme, host, port if any, path,
   query string). **Don't decode or re-encode it.** For SMS callbacks Twilio drops any
   `user:pass@` and keeps the port. We use our configured `TWILIO_STATUS_CALLBACK_URL`
   verbatim and never rebuild it from the request (TLS ends at the proxy).
2. Take all POST body params (not the query string), sort them by name in
   case-sensitive byte order (Go `sort.Strings`).
3. Append each `name` + `value` with **no delimiters**.
4. HMAC-SHA1 over that string, key = the **primary Auth Token** (case-sensitive). A
   new secondary token isn't used until it is promoted.
5. Base64 (standard, padded) encode the hash, then compare with the header.

Test vector (illustrative key from the docs): URL
`https://example.com/myapp.php?foo=1&bar=2`, params `CallSid=CA1234567890ABCDE`,
`Caller=+14158675310`, `Digits=1234`, `From=+14158675310`, `To=+18005551212`, key
`12345`. The string to sign is
`https://example.com/myapp.php?foo=1&bar=2CallSidCA1234567890ABCDECaller+14158675310Digits1234From+14158675310To+18005551212`
and the expected signature is `L/OH5YylLD5NRKLltdqwSvS0BnU=`.

Other facts:
- JSON-bodied webhooks use a `bodySHA256` query param. Status callbacks are form-encoded,
  so this doesn't apply.
- Middleware that trims form values breaks the hash. We have none; keep it that way.
- **No timestamp or nonce is signed**, and Twilio documents no replay window. A captured
  callback stays valid forever. The webhook design has to make replays harmless instead.
- Twilio has **no fixed IP range** for webhooks, so IP allowlisting isn't possible.
- Optional "shared keys" (HMAC-SHA256, header `X-Twilio-Webhooks-Signature-Settings`)
  exist. Not used. If that header is absent, the Auth Token signed the request.
- Twilio recommends its SDK validators (Go: `client.NewRequestValidator(authToken)`,
  `Validate(url, params, sig)` in `github.com/twilio/twilio-go/client`) over writing your
  own. Our choice is open until the webhook design.
- Comparison: the docs don't say. We use `hmac.Equal` (constant time).

## Config (env vars)

`SMS_PROVIDER=twilio` selects this provider (D10). The keys below are required only then (D11).

| Var | Required | Notes |
|---|---|---|
| `TWILIO_ACCOUNT_SID` | yes | `AC...`, used in the URL path |
| `TWILIO_API_KEY_SID` | yes | `SK...`, Basic auth user |
| `TWILIO_API_KEY_SECRET` | yes | `config.Secret`, Basic auth password |
| `TWILIO_BASE_URL` | no | default `https://api.twilio.com`, must be `https` and contain no user info |

The request timeout is the shared `SMS_GATEWAY_TIMEOUT` (D07 design). The webhook later adds
`TWILIO_AUTH_TOKEN` (`config.Secret`, signature key only) and `TWILIO_STATUS_CALLBACK_URL`
(the exact public `https://` URL).

Secrets are never logged. `.env_example` gets obviously fake values only.

## Local testing

- Tests never call Twilio, not even with test credentials. The Twilio client is tested
  against an `httptest.Server`. Webhook tests sign requests with the
  algorithm above and a fake token, and check the test vector above.
- Local runs use `SMS_PROVIDER=dryrun` (the default): no network, fake SID
  `dryrun-<uuid>`.
- Receiving real callbacks locally needs a public HTTPS tunnel to nginx `/api/`. The
  callback URL is then e.g. `https://<tunnel-host>/api/webhooks/twilio/status`. That is
  an owner-only manual step, not something agents do.

## Not verified

- Finland: how to register a sender, whether a Finnish company is required, whether a
  private person can register, and whether a Finnish number bought from Twilio still has
  to be registered. Ask Twilio support before buying a number.
- That upgrading a trial account unlocks custom message bodies. The page implies it but
  doesn't say it.
- Webhook connect/read timeouts, retry count and the `#ct`/`#rt`/`#rc`/`#rp` URL-fragment
  overrides (page `/docs/usage/webhooks/webhook-settings` wasn't read). Sending doesn't
  depend on them: we answer fast and are idempotent.
- How repeated form keys are signed. Status callbacks don't repeat keys, so we reject a
  callback with a repeated key (400).
