package repository

import (
	"context"
	"fmt"
)

func (p Postgres) QueueDueBackups(ctx context.Context) error {
	tx, err := p.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.Background())
	rows, err := tx.Query(ctx, `SELECT d.id,d.workspace_id,d.server_id,extract(epoch from d.next_run_at)::bigint FROM database_targets d JOIN servers s ON s.id=d.server_id AND s.status='active' JOIN workspaces w ON w.id=d.workspace_id AND w.status='active' WHERE d.enabled AND d.next_run_at<=now() AND NOT EXISTS(SELECT 1 FROM operation_jobs j WHERE j.database_target_id=d.id AND j.kind='backup' AND j.status IN ('queued','leased')) ORDER BY d.id FOR UPDATE OF d SKIP LOCKED LIMIT 20`)
	if err != nil {
		return err
	}
	type due struct{ id, workspace, server, when int64 }
	items := []due{}
	for rows.Next() {
		var v due
		if err := rows.Scan(&v.id, &v.workspace, &v.server, &v.when); err != nil {
			rows.Close()
			return err
		}
		items = append(items, v)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	for _, v := range items {
		var jobID int64
		key := fmt.Sprintf("scheduled-%d-%d", v.id, v.when)
		err = tx.QueryRow(ctx, `INSERT INTO operation_jobs(workspace_id,server_id,database_target_id,kind,args,idempotency_key) VALUES($1,$2,$3,'backup','{}'::jsonb,$4) ON CONFLICT(workspace_id,idempotency_key) DO UPDATE SET idempotency_key=EXCLUDED.idempotency_key RETURNING id`, v.workspace, v.server, v.id, key).Scan(&jobID)
		if err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `UPDATE database_targets SET next_run_at=now()+make_interval(hours=>interval_hours) WHERE id=$1`, v.id); err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `INSERT INTO workspace_audit(workspace_id,actor_type,action,target_type,target_id,outcome) VALUES($1,'system','backup_scheduled','database_target',$2,'queued')`, v.workspace, v.id); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}
