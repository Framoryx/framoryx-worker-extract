package processing

import (
	"context"
	"time"
)

func (h *Handler) supervise(parent context.Context, cancelWork context.CancelFunc, reservation Reservation) *leaseGuard {
	ctx, stop := context.WithCancel(parent)
	guard := &leaseGuard{stop: stop, done: make(chan struct{})}
	job := reservation.Assignment.Job
	go func() {
		defer close(guard.done)
		expires := reservation.LeaseExpiresAt
		for {
			remaining := time.Until(expires.Add(-h.config.LeaseSafetyMargin))
			if remaining <= 0 {
				guard.lose(cancelWork)
				return
			}
			if !pause(ctx, min(remaining, h.config.RenewInterval)) {
				return
			}
			if time.Until(expires.Add(-h.config.LeaseSafetyMargin)) <= 0 {
				guard.lose(cancelWork)
				return
			}
			renewCtx, cancel := context.WithDeadline(ctx, expires.Add(-h.config.LeaseSafetyMargin))
			next, err := h.coordinator.Renew(renewCtx, job.ID, job.AttemptID)
			cancel()
			if ctx.Err() != nil {
				return
			}
			if err != nil || next.Before(expires) || !next.Add(-h.config.LeaseSafetyMargin).After(time.Now()) {
				guard.lose(cancelWork)
				return
			}
			expires = next
		}
	}()
	return guard
}

func (g *leaseGuard) lose(cancel context.CancelFunc) {
	g.lost.Store(true)
	cancel()
}

func (g *leaseGuard) close() {
	g.stop()
	<-g.done
}

func pause(ctx context.Context, delay time.Duration) bool {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}
