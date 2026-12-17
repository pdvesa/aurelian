package gateway

import (
	"aurelian/internal/logging"
	"context"
	"fmt"
	"unicode/utf8"

	"github.com/google/uuid"
)

const dryrunName = "dryrun"

// Dryrun accepts every message and sends nothing.
type Dryrun struct {
	log logging.Logger
}

func NewDryrun(l logging.Logger) *Dryrun {
	if l == nil {
		panic("no nils please")
	}

	l.Warn("dry-run gateway: no SMS will be sent")

	return &Dryrun{
		log: l,
	}
}

func (g *Dryrun) Name() string {
	return dryrunName
}

// Send logs only the length: the number and the body are personal data.
func (g *Dryrun) Send(_ context.Context, msg Message) (Result, error) {
	g.log.Debug("dry-run send", "length", utf8.RuneCountInString(msg.Body))
	return Result{ProviderMessageID: fmt.Sprintf("%s=", dryrunName) + uuid.NewString()}, nil
}
