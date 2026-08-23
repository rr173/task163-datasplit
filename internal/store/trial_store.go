package store

import (
	"context"
	"database/sql"

	"task163-datasplit/internal/model"
)

// TrialStore 负责试算的持久化：试算、样本分配、审计发现。
type TrialStore struct {
	db *sql.DB
}

// CreateTrial 创建试算（状态 running）。
func (s *TrialStore) CreateTrial(ctx context.Context, t *model.Trial) (*model.Trial, error) {
	res, err := s.db.ExecContext(ctx,
		`INSERT INTO trials (policy_id, policy_version, dataset_id, status, input_hash, created_at)
		 VALUES (?, ?, ?, ?, ?, ?);`,
		t.PolicyID, t.PolicyVer, t.DatasetID, model.TrialRunning, t.InputHash, model.NowStr())
	if err != nil {
		return nil, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return nil, err
	}
	t.ID = id
	t.Status = model.TrialRunning
	return t, nil
}

// GetTrial 按 ID 查询试算。
func (s *TrialStore) GetTrial(ctx context.Context, id int64) (*model.Trial, error) {
	row := s.db.QueryRowContext(ctx,
		`SELECT id, policy_id, policy_version, dataset_id, status, input_hash,
		        created_at, completed_at, approved_at, approved_by, remark
		 FROM trials WHERE id = ?;`, id)
	var t model.Trial
	var completed, approved sql.NullString
	if err := row.Scan(&t.ID, &t.PolicyID, &t.PolicyVer, &t.DatasetID, &t.Status, &t.InputHash,
		&t.CreatedAt, &completed, &approved, &t.ApprovedBy, &t.Remark); err != nil {
		if err == sql.ErrNoRows {
			return nil, model.ErrNotFound
		}
		return nil, err
	}
	if completed.Valid {
		t.CompletedAt = completed.String
	}
	if approved.Valid {
		t.ApprovedAt = approved.String
	}
	return &t, nil
}

// ListTrials 列出数据集下的试算，按 ID 倒序。
func (s *TrialStore) ListTrials(ctx context.Context, datasetID int64) ([]*model.Trial, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, policy_id, policy_version, dataset_id, status, input_hash,
		        created_at, completed_at, approved_at, approved_by, remark
		 FROM trials WHERE dataset_id = ? ORDER BY id DESC;`, datasetID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]*model.Trial, 0)
	for rows.Next() {
		var t model.Trial
		var completed, approved sql.NullString
		if err := rows.Scan(&t.ID, &t.PolicyID, &t.PolicyVer, &t.DatasetID, &t.Status, &t.InputHash,
			&t.CreatedAt, &completed, &approved, &t.ApprovedBy, &t.Remark); err != nil {
			return nil, err
		}
		if completed.Valid {
			t.CompletedAt = completed.String
		}
		if approved.Valid {
			t.ApprovedAt = approved.String
		}
		out = append(out, &t)
	}
	return out, rows.Err()
}

// FinishTrial 将试算置为 audited（分配与审计已完成）。
func (s *TrialStore) FinishTrial(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx,
		`UPDATE trials SET status = ?, completed_at = ? WHERE id = ? AND status = ?;`,
		model.TrialAudited, model.NowStr(), id, model.TrialRunning)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return model.ErrStateMachine
	}
	return nil
}

// ApproveTrial 批准试算（审计通过后）。
func (s *TrialStore) ApproveTrial(ctx context.Context, id int64, actor, remark string) error {
	res, err := s.db.ExecContext(ctx,
		`UPDATE trials SET status = ?, approved_at = ?, approved_by = ?, remark = ?
		 WHERE id = ? AND status = ?;`,
		model.TrialApproved, model.NowStr(), actor, remark, id, model.TrialAudited)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return model.ErrStateMachine
	}
	return nil
}

// RejectTrial 驳回试算。
func (s *TrialStore) RejectTrial(ctx context.Context, id int64, actor, remark string) error {
	res, err := s.db.ExecContext(ctx,
		`UPDATE trials SET status = ?, approved_by = ?, remark = ?
		 WHERE id = ? AND status IN (?, ?);`,
		model.TrialRejected, actor, remark, id, model.TrialRunning, model.TrialAudited)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return model.ErrStateMachine
	}
	return nil
}

// SaveAllocations 批量写入试算的样本分配（事务）。
func (s *TrialStore) SaveAllocations(ctx context.Context, allocs []*model.Allocation) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, a := range allocs {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO allocations (trial_id, sample_id, external_id, group_key, split, label)
			 VALUES (?, ?, ?, ?, ?, ?);`,
			a.TrialID, a.SampleID, a.ExternalID, a.GroupKey, a.Split, a.Label); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// ListAllocations 列出试算的样本分配。
func (s *TrialStore) ListAllocations(ctx context.Context, trialID int64) ([]*model.Allocation, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT trial_id, sample_id, external_id, group_key, split, label
		 FROM allocations WHERE trial_id = ? ORDER BY sample_id ASC;`, trialID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]*model.Allocation, 0)
	for rows.Next() {
		var a model.Allocation
		if err := rows.Scan(&a.TrialID, &a.SampleID, &a.ExternalID, &a.GroupKey, &a.Split, &a.Label); err != nil {
			return nil, err
		}
		out = append(out, &a)
	}
	return out, rows.Err()
}

// AllocationCount 返回试算分配到指定集合的样本数。
func (s *TrialStore) AllocationCount(ctx context.Context, trialID int64, split string) (int64, error) {
	var n int64
	err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM allocations WHERE trial_id = ? AND split = ?;`,
		trialID, split).Scan(&n)
	return n, err
}

// AddFinding 写入一条审计发现。
func (s *TrialStore) AddFinding(ctx context.Context, f *model.AuditFinding) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO audit_findings (trial_id, type, severity, message, details, created_at)
		 VALUES (?, ?, ?, ?, ?, ?);`,
		f.TrialID, f.Type, f.Severity, f.Message, f.Details, model.NowStr())
	return err
}

// AddFindings 批量写入审计发现。
func (s *TrialStore) AddFindings(ctx context.Context, fs []*model.AuditFinding) error {
	for _, f := range fs {
		if err := s.AddFinding(ctx, f); err != nil {
			return err
		}
	}
	return nil
}

// ListFindings 列出试算的审计发现。
func (s *TrialStore) ListFindings(ctx context.Context, trialID int64) ([]*model.AuditFinding, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, trial_id, type, severity, message, details, created_at
		 FROM audit_findings WHERE trial_id = ? ORDER BY id ASC;`, trialID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]*model.AuditFinding, 0)
	for rows.Next() {
		var f model.AuditFinding
		if err := rows.Scan(&f.ID, &f.TrialID, &f.Type, &f.Severity, &f.Message,
			&f.Details, &f.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, &f)
	}
	return out, rows.Err()
}

// FindingsForDataset 按数据集列出审计发现（跨试算，供审计台账查询）。
func (s *TrialStore) FindingsForDataset(ctx context.Context, datasetID int64) ([]*model.AuditFinding, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT f.id, f.trial_id, f.type, f.severity, f.message, f.details, f.created_at
		 FROM audit_findings f JOIN trials t ON f.trial_id = t.id
		 WHERE t.dataset_id = ? ORDER BY f.id DESC;`, datasetID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]*model.AuditFinding, 0)
	for rows.Next() {
		var f model.AuditFinding
		if err := rows.Scan(&f.ID, &f.TrialID, &f.Type, &f.Severity, &f.Message,
			&f.Details, &f.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, &f)
	}
	return out, rows.Err()
}
