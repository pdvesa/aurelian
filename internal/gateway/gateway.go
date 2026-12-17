// Package gateway sends SMS through a provider, one file per provider (D10).
// It knows nothing about contacts, stored messages or HTTP handlers.
package gateway

// Message is one SMS to one recipient.
type Message struct {
	From, To, Body string
}

// Result is the provider's answer when it has accepted a message.
type Result struct {
	ProviderMessageID string
}
