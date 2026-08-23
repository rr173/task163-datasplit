package store

import (
	"context"
	"database/sql"
	"encoding/json"

	"task163-datasplit/internal/model"
)

// SampleStore 负责样本的持久化。
type SampleStore struct {
	db *sql.DB
}

// InsertSample 插入单个样本。若数据集内 external_id 已存在则返回 ErrDuplicate。
// 样本的 labels/features 以 JSON 存储。
func (s *SampleStore) InsertSample(ctx context.Context, smp *model.Sample) (int64, error) {
	labels, err := json.Marshal(smp.Labels)
	if err != nil {
		return 0, err
	}
	feats, err := json.Marshal(smp.Features)
	if err != nil {
		return 0, err
	}
	res, err := s.db.ExecContext(ctx,
		`INSERT INTO samples (dataset_id, batch_id, external_id, group_key, labels, features, row_hash, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?);`,
		smp.DatasetID, smp.BatchID, smp.ExternalID, smp.GroupKey,
		string(labels), string(feats), smp.RowHash, model.NowStr())
	if err != nil {
		if isUniqueViolation(err) {
			return 0, model.ErrDuplicate
		}
		return 0, err
	}
	return res.LastInsertId()
}

// GetSample 按 ID 查询样本。
func (s *SampleStore) GetSample(ctx context.Context, id int64) (*model.Sample, error) {
	row := s.db.QueryRowContext(ctx,
		`SELECT id, dataset_id, batch_id, external_id, group_key, labels, features, row_hash, created_at
		 FROM samples WHERE id = ?;`, id)
	var smp model.Sample
	var labels, feats string
	if err := row.Scan(&smp.ID, &smp.DatasetID, &smp.BatchID, &smp.ExternalID,
		&smp.GroupKey, &labels, &feats, &smp.RowHash, &smp.CreatedAt); err != nil {
		if err == sql.ErrNoRows {
			return nil, model.ErrNotFound
		}
		return nil, err
	}
	if err := json.Unmarshal([]byte(labels), &smp.Labels); err != nil {
		return nil, err
	}
	if err := json.Unmarshal([]byte(feats), &smp.Features); err != nil {
		return nil, err
	}
	return &smp, nil
}

// GetSampleByExternal 按外部 ID 查询样本（数据集内唯一）。
func (s *SampleStore) GetSampleByExternal(ctx context.Context, datasetID int64, externalID string) (*model.Sample, error) {
	row := s.db.QueryRowContext(ctx,
		`SELECT id, dataset_id, batch_id, external_id, group_key, labels, features, row_hash, created_at
		 FROM samples WHERE dataset_id = ? AND external_id = ?;`, datasetID, externalID)
	var smp model.Sample
	var labels, feats string
	if err := row.Scan(&smp.ID, &smp.DatasetID, &smp.BatchID, &smp.ExternalID,
		&smp.GroupKey, &labels, &feats, &smp.RowHash, &smp.CreatedAt); err != nil {
		if err == sql.ErrNoRows {
			return nil, model.ErrNotFound
		}
		return nil, err
	}
	if err := json.Unmarshal([]byte(labels), &smp.Labels); err != nil {
		return nil, err
	}
	if err := json.Unmarshal([]byte(feats), &smp.Features); err != nil {
		return nil, err
	}
	return &smp, nil
}

// ListSamples 列出数据集下全部样本（按 ID 升序，保证确定性顺序）。
func (s *SampleStore) ListSamples(ctx context.Context, datasetID int64) ([]*model.Sample, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, dataset_id, batch_id, external_id, group_key, labels, features, row_hash, created_at
		 FROM samples WHERE dataset_id = ? ORDER BY id ASC;`, datasetID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]*model.Sample, 0)
	for rows.Next() {
		var smp model.Sample
		var labels, feats string
		if err := rows.Scan(&smp.ID, &smp.DatasetID, &smp.BatchID, &smp.ExternalID,
			&smp.GroupKey, &labels, &feats, &smp.RowHash, &smp.CreatedAt); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(labels), &smp.Labels); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(feats), &smp.Features); err != nil {
			return nil, err
		}
		out = append(out, &smp)
	}
	return out, rows.Err()
}

// CountSamples 返回数据集样本数。
func (s *SampleStore) CountSamples(ctx context.Context, datasetID int64) (int64, error) {
	var n int64
	err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM samples WHERE dataset_id = ?;`, datasetID).Scan(&n)
	return n, err
}

// DatasetHash 计算数据集快照哈希：按外部 ID 排序后聚合全部行哈希。
// 用于发布时固化数据集版本，样本后续变动会改变哈希，从而保护已发布切分。
func (s *SampleStore) DatasetHash(ctx context.Context, datasetID int64) (string, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT external_id, row_hash FROM samples WHERE dataset_id = ? ORDER BY external_id ASC;`, datasetID)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	h := NewHasher()
	for rows.Next() {
		var ext, rh string
		if err := rows.Scan(&ext, &rh); err != nil {
			return "", err
		}
		h.Write([]byte(ext))
		h.Write([]byte{0})
		h.Write([]byte(rh))
		h.Write([]byte{1})
	}
	if err := rows.Err(); err != nil {
		return "", err
	}
	return h.SumHex(), nil
}

// SampleIDMap 返回数据集内 external_id → sample_id 映射。
// 键为样本的业务标识 ExternalID（数据集内唯一），与分组键 GroupKey 严格区分：
// 同一业务组内多个不同样本共享 GroupKey 但各有独立 ExternalID，
// 以 ExternalID 为键才能让索引保持样本独立、可追溯，不把组内样本互相覆盖。
func (s *SampleStore) SampleIDMap(ctx context.Context, datasetID int64) (map[string]int64, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT external_id, id FROM samples WHERE dataset_id = ?;`, datasetID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	m := make(map[string]int64)
	for rows.Next() {
		var ext string
		var id int64
		if err := rows.Scan(&ext, &id); err != nil {
			return nil, err
		}
		m[ext] = id
	}
	return m, rows.Err()
}

// DeleteSample 删除单个样本（用于数据修正）。
func (s *SampleStore) DeleteSample(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM samples WHERE id = ?;`, id)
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
