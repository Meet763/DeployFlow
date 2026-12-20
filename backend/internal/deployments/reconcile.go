package deployments

import (
	"context"
	"errors"
	"deployflow/backend/internal/deployments/repository"
	"time"
)

type Reconciler struct {
	Repository repository.Postgres
	Verifier   Verifier
}

func (r Reconciler) Once(ctx context.Context) error {
	pending, err := r.Repository.PendingBuilds(ctx)
	if err != nil {
		return err
	}
	for _, s := range pending {
		sourceErr := r.Verifier.VerifyCompletedRun(ctx, BuildEvidence{ProjectID: s.ProjectID, RepositoryID: s.RepositoryID, InstallationID: s.InstallationID, WorkflowID: s.WorkflowID, RunID: s.RunID, RunAttempt: s.RunAttempt, FullName: s.ImageRepository[len("ghcr.io/"):], Branch: s.Branch, CommitSHA: s.CommitSHA})
		if errors.Is(sourceErr, ErrPending) {
			_ = r.Repository.TouchBuild(ctx, s.ID)
			continue
		}
		if errors.Is(sourceErr, ErrUnverified) {
			if err := r.Repository.FinishBuild(ctx, s, false); err != nil {
				return err
			}
			continue
		}
		if sourceErr != nil {
			_ = r.Repository.TouchBuild(ctx, s.ID)
			continue
		}
		if err := r.Repository.FinishBuild(ctx, s, true); err != nil {
			return err
		}
	}
	return nil
}
func (r Reconciler) Run(ctx context.Context) {
	ticker := time.NewTicker(20 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			_ = r.Once(ctx)
		}
	}
}
