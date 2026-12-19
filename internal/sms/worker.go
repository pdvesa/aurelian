package sms

import (
	"context"
	"time"

	"github.com/google/uuid"
)

// workerStore is what the worker needs from the database (D07 design §5).
type workerStore interface {
	claimNext(ctx context.Context, now time.Time) (claimedRecipient, error)
	markSent(ctx context.Context, id uuid.UUID, now time.Time, provider, providerMsgID string) error
	markRetry(ctx context.Context, id uuid.UUID, next time.Time, reason string) error
	markFailed(ctx context.Context, id uuid.UUID, reason string) error
	failStale(ctx context.Context, cutoff time.Time) (int, error)
}

var _ workerStore = (*PGXRepository)(nil)
