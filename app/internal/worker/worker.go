package worker

import (
	"context"
	"log/slog"
	"math/rand/v2"
	"time"
)

func Run(ctx context.Context, name string, interval time.Duration, step func(context.Context) error) {
	var backoff time.Duration
	for ctx.Err() == nil {
		task, cancel := context.WithTimeout(ctx, 8*time.Second)
		err := step(task)
		cancel()
		delay := interval
		if err == nil {
			backoff = 0
		} else if ctx.Err() == nil {
			backoff = min(max(time.Second, backoff*2), 5*time.Second)
			delay = backoff/2 + rand.N(backoff/2)
			slog.Warn("worker retry", "operation", name, "retry_ms", delay.Milliseconds())
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
	}
}
