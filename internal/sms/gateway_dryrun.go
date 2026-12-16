package sms

import (
	"aurelian/internal/logging"
	"context"
	"unicode/utf8"

	"github.com/google/uuid"
)

// dryrunGateway accepts every message and sends nothing.
type dryrunGateway struct {
	log logging.Logger
}

// NewDryrunGateway returns a gateway that makes no network calls.
func NewDryrunGateway(l logging.Logger) smsGateway {
	if l == nil {
		panic("no nils please")
	}
	l.Warn("dry-run gateway: no SMS will be sent")
	return &dryrunGateway{log: l}
}

func (g *dryrunGateway) name() string {
	return "dryrun"
}

// send logs only the length: the number and the body are personal data.
func (g *dryrunGateway) send(_ context.Context, msg outboundSMS) (sendResult, error) {
	g.log.Debug("dry-run send", "length", utf8.RuneCountInString(msg.Body))
	return sendResult{ProviderMessageID: "dryrun-" + uuid.NewString()}, nil
}
