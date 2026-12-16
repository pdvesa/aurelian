package sms

import "context"

// outboundSMS is one message to one recipient.
type outboundSMS struct {
	From, To, Body string
}

// sendResult is the provider's answer when it has accepted a message.
type sendResult struct {
	ProviderMessageID string
}

// smsGateway sends one message through one provider. name() is stored with each recipient.
type smsGateway interface {
	send(ctx context.Context, msg outboundSMS) (sendResult, error)
	name() string
}
