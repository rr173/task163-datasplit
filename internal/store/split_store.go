package store

import (
	"context"
	"database/sql"
	"encoding/json"

	"task163-datasplit/internal/model"
)

// SplitStore 负责已发布切分（不可变版本）的持久化。
type SplitStore struct {
	db *sql.DB
}

// NextVersion 返回数据集下一个发布版本号（从 1 递增）。
func (s *SplitStore) NextVersion(ctx context.Context, datasetID int64) (int, error) {
	var max int
	err := s.db.QueryRowContext(ctx,
		`SELECT COALESCE(MAX(version), 0) FROM published_splits WHERE dataset_id = ?;`,
		datasetID).Scan(&max)
	return max + 1, err
}

// CreateSplit 发布切分：写入发布头 + 分配快照（单事务，原子）。
func (s *SplitStore) CreateSplit(ctx context.Context, sp *model.PublishedSplit, entries []*model.SplitEntry) (*model.PublishedSplit, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	res, err := tx.ExecContext(ctx,
		`INSERT INTO published_splits
		 (dataset_id, policy_id, policy_version, trial_id, version, name, dataset_hash,
		  policy_hash, audit_summary, status, created_at, total_samples,
		  train_count, val_count, test_count)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);`,
		sp.DatasetID, sp.PolicyID, sp.PolicyVer, sp.TrialID, sp.Version, sp.Name,
		sp.DatasetHash, sp.PolicyHash, sp.AuditSummary, model.SplitLive, model.NowStr(),
		sp.TotalSamples, sp.TrainCount, sp.ValCount, sp.TestCount)
	if err != nil {
		return nil, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return nil, err
	}
	sp.ID = id
	sp.Status = model.SplitLive

	for _, e := range entries {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO split_entries (split_id, sample_id, external_id, group_key, split, label)
			 VALUES (?, ?, ?, ?, ?, ?);`,
			sp.ID, e.SampleID, e.ExternalID, e.GroupKey, e.Split, e.Label); err != nil {
			return nil, err
		}
	}
	return sp, tx.Commit()
}

// GetSplit 按 ID 查询发布。
func (s *SplitStore) GetSplit(ctx context.Context, id int64) (*model.PublishedSplit, error) {
	row := s.db.QueryRowContext(ctx,
		`SELECT id, dataset_id, policy_id, policy_version, trial_id, version, name,
		        dataset_hash, policy_hash, audit_summary, status, created_at, revoked_at,
		        total_samples, train_count, val_count, test_count
		 FROM published_splits WHERE id = ?;`, id)
	var sp model.PublishedSplit
	var revoked sql.NullString
	if err := row.Scan(&sp.ID, &sp.DatasetID, &sp.PolicyID, &sp.PolicyVer, &sp.TrialID,
		&sp.Version, &sp.Name, &sp.DatasetHash, &sp.PolicyHash, &sp.AuditSummary,
		&sp.Status, &sp.CreatedAt, &revoked, &sp.TotalSamples, &sp.TrainCount,
		&sp.ValCount, &sp.TestCount); err != nil {
		if err == sql.ErrNoRows {
			return nil, model.ErrNotFound
		}
		return nil, err
	}
	if revoked.Valid {
		sp.RevokedAt = revoked.String
	}
	return &sp, nil
}

// ListSplits 列出数据集下的发布，按 ID 倒序。
func (s *SplitStore) ListSplits(ctx context.Context, datasetID int64) ([]*model.PublishedSplit, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, dataset_id, policy_id, policy_version, trial_id, version, name,
		        dataset_hash, policy_hash, audit_summary, status, created_at, revoked_at,
		        total_samples, train_count, val_count, test_count
		 FROM published_splits WHERE dataset_id = ? ORDER BY id DESC;`, datasetID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]*model.PublishedSplit, 0)
	for rows.Next() {
		var sp model.PublishedSplit
		var revoked sql.NullString
		if err := rows.Scan(&sp.ID, &sp.DatasetID, &sp.PolicyID, &sp.PolicyVer, &sp.TrialID,
			&sp.Version, &sp.Name, &sp.DatasetHash, &sp.PolicyHash, &sp.AuditSummary,
			&sp.Status, &sp.CreatedAt, &revoked, &sp.TotalSamples, &sp.TrainCount,
			&sp.ValCount, &sp.TestCount); err != nil {
			return nil, err
		}
		if revoked.Valid {
			sp.RevokedAt = revoked.String
		}
		out = append(out, &sp)
	}
	return out, rows.Err()
}

// ListEntries 列出发布的分配快照。
func (s *SplitStore) ListEntries(ctx context.Context, splitID int64) ([]*model.SplitEntry, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT split_id, sample_id, external_id, group_key, split, label
		 FROM split_entries WHERE split_id = ? ORDER BY sample_id ASC;`, splitID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]*model.SplitEntry, 0)
	for rows.Next() {
		var e model.SplitEntry
		if err := rows.Scan(&e.SplitID, &e.SampleID, &e.ExternalID, &e.GroupKey, &e.Split, &e.Label); err != nil {
			return nil, err
		}
		out = append(out, &e)
	}
	return out, rows.Err()
}

// RevokeSplit 撤销发布（不可删除，只能撤销或建新版）。
func (s *SplitStore) RevokeSplit(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx,
		`UPDATE published_splits SET status = ?, revoked_at = ? WHERE id = ? AND status = ?;`,
		model.SplitRevoked, model.NowStr(), id, model.SplitLive)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		var exists int
		if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM published_splits WHERE id = ?;`, id).Scan(&exists); err != nil {
			return err
		}
		if exists == 0 {
			return model.ErrNotFound
		}
		return model.ErrStateMachine
	}
	return nil
}

// SupersedeSplit 将旧发布置为被取代（发布新版本时调用）。
func (s *SplitStore) SupersedeSplit(ctx context.Context, datasetID int64, exceptID int64) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE published_splits SET status = ?, revoked_at = ?
		 WHERE dataset_id = ? AND status = ? AND id != ?;`,
		model.SplitSuperseded, model.NowStr(), datasetID, model.SplitLive, exceptID)
	return err
}

// EntryIndex 返回发布版本 sample_id → split 映射。
func (s *SplitStore) EntryIndex(ctx context.Context, splitID int64) (map[int64]string, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT sample_id, split FROM split_entries WHERE split_id = ?;`, splitID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	m := make(map[int64]string)
	for rows.Next() {
		var sid int64
		var sp string
		if err := rows.Scan(&sid, &sp); err != nil {
			return nil, err
		}
		m[sid] = sp
	}
	return m, rows.Err()
}

// EntryIndexByID 返回发布版本 sample_id → (external_id, split) 映射。
// external_id 为样本的业务标识，用于在两版比较中保持样本身份独立、可追溯，
// 避免 sample_id 被当作身份输出（与切分快照中的业务标识保持一致）。
func (s *SplitStore) EntryIndexByID(ctx context.Context, splitID int64) (map[int64]SplitEntryRef, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT sample_id, external_id, split FROM split_entries WHERE split_id = ?;`, splitID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	m := make(map[int64]SplitEntryRef)
	for rows.Next() {
		var sid int64
		var ext, sp string
		if err := rows.Scan(&sid, &ext, &sp); err != nil {
			return nil, err
		}
		m[sid] = SplitEntryRef{ExternalID: ext, Split: sp}
	}
	return m, rows.Err()
}

// SplitEntryRef 是 split_entries 中一条记录的业务标识与集合引用。
type SplitEntryRef struct {
	ExternalID string
	Split      string
}

// MarshalSplitJSON 辅助序列化（供日志/审计使用）。
func MarshalSplitJSON(sp *model.PublishedSplit) (string, error) {
	b, err := json.Marshal(sp)
	if err != nil {
		return "", err
	}
	return string(b), nil
}
