package gateway

import (
	"aurelian/internal/logging"
	"context"
	"unicode/utf8"

	"github.com/google/uuid"
)

// Dryrun accepts every message and sends nothing.
type Dryrun struct {
	log logging.Logger
}

// NewDryrun returns a gateway that makes no network calls.
func NewDryrun(l logging.Logger) *Dryrun {
	if l == nil {
		panic("no nils please")
	}
	l.Warn("dry-run gateway: no SMS will be sent")
	return &Dryrun{log: l}
}

// Name is stored with each recipient.
func (g *Dryrun) Name() string {
	return "dryrun"
}

// Send logs only the length: the number and the body are personal data.
func (g *Dryrun) Send(_ context.Context, msg Message) (Result, error) {
	g.log.Debug("dry-run send", "length", utf8.RuneCountInString(msg.Body))
	return Result{ProviderMessageID: "dryrun-" + uuid.NewString()}, nil
}
