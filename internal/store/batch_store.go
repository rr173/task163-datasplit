package store

import (
	"context"
	"database/sql"

	"task163-datasplit/internal/model"
)

// BatchStore 负责导入批次的持久化与断点续传。
type BatchStore struct {
	db *sql.DB
}

// CreateBatch 创建导入批次。
func (s *BatchStore) CreateBatch(ctx context.Context, b *model.ImportBatch) (*model.ImportBatch, error) {
	now := model.NowStr()
	res, err := s.db.ExecContext(ctx,
		`INSERT INTO import_batches (dataset_id, source, status, content_hash, row_count, offset_n, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?);`,
		b.DatasetID, b.Source, model.BatchOpen, b.ContentHash, 0, 0, now)
	if err != nil {
		return nil, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return nil, err
	}
	b.ID = id
	b.Status = model.BatchOpen
	b.RowCount = 0
	b.Offset = 0
	b.CreatedAt = now
	return b, nil
}

// GetBatch 按 ID 查询批次。
func (s *BatchStore) GetBatch(ctx context.Context, id int64) (*model.ImportBatch, error) {
	row := s.db.QueryRowContext(ctx,
		`SELECT id, dataset_id, source, status, content_hash, row_count, offset_n, created_at, completed_at
		 FROM import_batches WHERE id = ?;`, id)
	var b model.ImportBatch
	var completed sql.NullString
	if err := row.Scan(&b.ID, &b.DatasetID, &b.Source, &b.Status, &b.ContentHash,
		&b.RowCount, &b.Offset, &b.CreatedAt, &completed); err != nil {
		if err == sql.ErrNoRows {
			return nil, model.ErrNotFound
		}
		return nil, err
	}
	if completed.Valid {
		b.CompletedAt = completed.String
	}
	// 注意：不得覆盖 status。直接返回落盘的真实状态机值，
	// 否则已完成批次在被重新查询时会丢失 completed 状态，
	// 导致下游误以为批次仍可写入，进而篡改已封存的数据集版本。
	return &b, nil
}

// FindBatchByHash 按内容哈希查找已完成批次（幂等判重用）。
func (s *BatchStore) FindBatchByHash(ctx context.Context, datasetID int64, contentHash string) (*model.ImportBatch, error) {
	row := s.db.QueryRowContext(ctx,
		`SELECT id, dataset_id, source, status, content_hash, row_count, offset_n, created_at, completed_at
		 FROM import_batches WHERE dataset_id = ? AND content_hash = ? ORDER BY id DESC LIMIT 1;`,
		datasetID, contentHash)
	var b model.ImportBatch
	var completed sql.NullString
	if err := row.Scan(&b.ID, &b.DatasetID, &b.Source, &b.Status, &b.ContentHash,
		&b.RowCount, &b.Offset, &b.CreatedAt, &completed); err != nil {
		if err == sql.ErrNoRows {
			return nil, model.ErrNotFound
		}
		return nil, err
	}
	if completed.Valid {
		b.CompletedAt = completed.String
	}
	return &b, nil
}

// ListBatches 列出数据集下的批次，按 ID 倒序。
func (s *BatchStore) ListBatches(ctx context.Context, datasetID int64) ([]*model.ImportBatch, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, dataset_id, source, status, content_hash, row_count, offset_n, created_at, completed_at
		 FROM import_batches WHERE dataset_id = ? ORDER BY id DESC;`, datasetID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]*model.ImportBatch, 0)
	for rows.Next() {
		var b model.ImportBatch
		var completed sql.NullString
		if err := rows.Scan(&b.ID, &b.DatasetID, &b.Source, &b.Status, &b.ContentHash,
			&b.RowCount, &b.Offset, &b.CreatedAt, &completed); err != nil {
			return nil, err
		}
		if completed.Valid {
			b.CompletedAt = completed.String
		}
		out = append(out, &b)
	}
	return out, rows.Err()
}

// AdvanceOffset 将批次断点游标推进 n 行并累计行数。
// 用于断点续传：已提交的行不会重复写入。
// 仅 open 批次可推进：已完成/已弃用的批次拒绝写入，避免迟到行篡改已封存的数据集版本。
func (s *BatchStore) AdvanceOffset(ctx context.Context, id int64, n int64) error {
	res, err := s.db.ExecContext(ctx,
		`UPDATE import_batches SET row_count = row_count + ?, offset_n = offset_n + ?
		 WHERE id = ? AND status = ?;`,
		n, n, id, model.BatchOpen)
	if err != nil {
		return err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		// 批次不存在，或已完成/已弃用：统一视为不可推进。
		return model.ErrNotFound
	}
	return nil
}

// SetContentHash 在首次收到内容时锁定批次的内容哈希。
// 仅 open 批次可锁定，已完成批次拒绝修改。
func (s *BatchStore) SetContentHash(ctx context.Context, id int64, contentHash string) error {
	res, err := s.db.ExecContext(ctx,
		`UPDATE import_batches SET content_hash = ?
		 WHERE id = ? AND content_hash = '' AND status = ?;`,
		contentHash, id, model.BatchOpen)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return model.ErrConflict
	}
	return nil
}

// CompleteBatch 将批次置为已完成（幂等：重复完成返回成功）。
func (s *BatchStore) CompleteBatch(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx,
		`UPDATE import_batches SET status = ?, completed_at = ? WHERE id = ? AND status = ?;`,
		model.BatchCompleted, model.NowStr(), id, model.BatchOpen)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		var st string
		if err := s.db.QueryRowContext(ctx, `SELECT status FROM import_batches WHERE id = ?;`, id).Scan(&st); err != nil {
			return model.ErrNotFound
		}
		if st == model.BatchCompleted {
			return nil // 幂等
		}
		return model.ErrStateMachine
	}
	return nil
}

// DiscardBatch 弃用批次（不再使用）。
func (s *BatchStore) DiscardBatch(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx,
		`UPDATE import_batches SET status = ? WHERE id = ?;`, model.BatchDiscarded, id)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return model.ErrNotFound
	}
	return nil
}
