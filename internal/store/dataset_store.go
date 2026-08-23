package store

import (
	"context"
	"database/sql"

	"task163-datasplit/internal/model"
)

// DatasetStore 负责数据集的持久化。
type DatasetStore struct {
	db *sql.DB
}

// CreateDataset 创建数据集并返回带 ID 的实体。
func (s *DatasetStore) CreateDataset(ctx context.Context, d *model.Dataset) (*model.Dataset, error) {
	now := model.NowStr()
	res, err := s.db.ExecContext(ctx,
		`INSERT INTO datasets (name, description, status, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?);`,
		d.Name, d.Description, model.DatasetActive, now, now)
	if err != nil {
		return nil, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return nil, err
	}
	d.ID = id
	d.Status = model.DatasetActive
	d.CreatedAt = now
	d.UpdatedAt = now
	return d, nil
}

// GetDataset 按 ID 查询数据集。
func (s *DatasetStore) GetDataset(ctx context.Context, id int64) (*model.Dataset, error) {
	row := s.db.QueryRowContext(ctx,
		`SELECT d.id, d.name, d.description, d.status, d.created_at, d.updated_at,
		        (SELECT COUNT(*) FROM samples s WHERE s.dataset_id = d.id)
		 FROM datasets d WHERE d.id = ?;`, id)
	var d model.Dataset
	if err := row.Scan(&d.ID, &d.Name, &d.Description, &d.Status,
		&d.CreatedAt, &d.UpdatedAt, &d.SampleCount); err != nil {
		if err == sql.ErrNoRows {
			return nil, model.ErrNotFound
		}
		return nil, err
	}
	return &d, nil
}

// ListDatasets 列出全部数据集，按创建时间倒序。
func (s *DatasetStore) ListDatasets(ctx context.Context) ([]*model.Dataset, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT d.id, d.name, d.description, d.status, d.created_at, d.updated_at,
		        (SELECT COUNT(*) FROM samples s WHERE s.dataset_id = d.id)
		 FROM datasets d ORDER BY d.id DESC;`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]*model.Dataset, 0)
	for rows.Next() {
		var d model.Dataset
		if err := rows.Scan(&d.ID, &d.Name, &d.Description, &d.Status,
			&d.CreatedAt, &d.UpdatedAt, &d.SampleCount); err != nil {
			return nil, err
		}
		out = append(out, &d)
	}
	return out, rows.Err()
}

// ArchiveDataset 归档数据集（软删除：保留数据但不可再试算）。
func (s *DatasetStore) ArchiveDataset(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx,
		`UPDATE datasets SET status = ?, updated_at = ? WHERE id = ? AND status = ?;`,
		model.DatasetArchived, model.NowStr(), id, model.DatasetActive)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		var exists int
		if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM datasets WHERE id = ?;`, id).Scan(&exists); err != nil {
			return err
		}
		if exists == 0 {
			return model.ErrNotFound
		}
		return model.ErrStateMachine
	}
	return nil
}

// CountBatches 返回数据集下的批次数量。
func (s *DatasetStore) CountBatches(ctx context.Context, datasetID int64) (int64, error) {
	var n int64
	err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM import_batches WHERE dataset_id = ?;`, datasetID).Scan(&n)
	return n, err
}

// TouchDataset 更新数据集更新时间。
func (s *DatasetStore) TouchDataset(ctx context.Context, id int64) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE datasets SET updated_at = ? WHERE id = ?;`, model.NowStr(), id)
	return err
}

// DeleteDatasetSamples 删除数据集下全部样本（用于重建）。
func (s *DatasetStore) DeleteDatasetSamples(ctx context.Context, datasetID int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM allocations WHERE sample_id IN (SELECT id FROM samples WHERE dataset_id = ?);`, datasetID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM samples WHERE dataset_id = ?;`, datasetID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM import_batches WHERE dataset_id = ?;`, datasetID); err != nil {
		return err
	}
	return tx.Commit()
}
