# Provider docs

One file per SMS provider, written by the lead from the provider's official docs:
`<provider>.md` with base URL, auth, send request/response, delivery-report webhook
(payload, status values, signature verification), retry/rate limits, error codes,
required config (`<PROVIDER>_*` env vars), and the source URLs + date read.

Sending without a delivery callback must always be possible: "accepted by the provider"
(`sent`) is a valid final state, and delivery webhooks are optional per provider (D10).

Implementers and the test-engineer treat these files as the spec.
