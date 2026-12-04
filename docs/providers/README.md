# Provider docs

One file per SMS provider, written by the lead from the provider's official docs:
`<provider>.md` with base URL, auth, send request/response, delivery-report webhook
(payload, status values, signature verification), retry/rate limits, error codes,
required config (`<PROVIDER>_*` env vars), and the source URLs + date read.

When a provider has a status webhook, we use it: it is the only source of the real
delivery status. Sending must still work with a provider that has none; then `sent`
("accepted by the provider") is the final state (D10).

Implementers and the test-engineer treat these files as the spec.
