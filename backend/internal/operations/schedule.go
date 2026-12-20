package operations

import (
	"context"
	"deployflow/backend/internal/operations/repository"
	"time"
)

type Scheduler struct{ Repository repository.Postgres }

func (s Scheduler) Run(ctx context.Context) {
	_ = s.Repository.QueueDueBackups(ctx)
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			_ = s.Repository.QueueDueBackups(ctx)
		}
	}
}
