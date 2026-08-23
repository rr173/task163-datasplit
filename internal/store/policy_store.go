package store

import (
	"context"
	"database/sql"
	"encoding/json"

	"task163-datasplit/internal/model"
)

// PolicyStore 负责切分策略的持久化。
type PolicyStore struct {
	db *sql.DB
}

// CreatePolicy 创建策略（版本固定为 1）。
func (s *PolicyStore) CreatePolicy(ctx context.Context, p *model.SplitPolicy) (*model.SplitPolicy, error) {
	now := model.NowStr()
	res, err := s.db.ExecContext(ctx,
		`INSERT INTO split_policies
		 (dataset_id, name, version, train_ratio, val_ratio, test_ratio, group_key,
		  stratify_label, seed, min_per_split, max_bias_tolerance, status, created_at, updated_at)
		 VALUES (?, ?, 1, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);`,
		p.DatasetID, p.Name, p.TrainRatio, p.ValRatio, p.TestRatio, p.GroupKey,
		p.StratifyLabel, p.Seed, p.MinPerSplit, p.MaxBiasTolerance,
		model.PolicyDraft, now, now)
	if err != nil {
		return nil, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return nil, err
	}
	p.ID = id
	p.Version = 1
	p.Status = model.PolicyDraft
	p.CreatedAt = now
	p.UpdatedAt = now
	return p, nil
}

// GetPolicy 按 ID 查询策略。
func (s *PolicyStore) GetPolicy(ctx context.Context, id int64) (*model.SplitPolicy, error) {
	row := s.db.QueryRowContext(ctx,
		`SELECT id, dataset_id, name, version, train_ratio, val_ratio, test_ratio, group_key,
		        stratify_label, seed, min_per_split, max_bias_tolerance, status, created_at, updated_at
		 FROM split_policies WHERE id = ?;`, id)
	var p model.SplitPolicy
	if err := row.Scan(&p.ID, &p.DatasetID, &p.Name, &p.Version,
		&p.TrainRatio, &p.ValRatio, &p.TestRatio, &p.GroupKey,
		&p.StratifyLabel, &p.Seed, &p.MinPerSplit, &p.MaxBiasTolerance,
		&p.Status, &p.CreatedAt, &p.UpdatedAt); err != nil {
		if err == sql.ErrNoRows {
			return nil, model.ErrNotFound
		}
		return nil, err
	}
	return &p, nil
}

// ListPolicies 列出数据集下的策略，按 ID 倒序。
func (s *PolicyStore) ListPolicies(ctx context.Context, datasetID int64) ([]*model.SplitPolicy, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, dataset_id, name, version, train_ratio, val_ratio, test_ratio, group_key,
		        stratify_label, seed, min_per_split, max_bias_tolerance, status, created_at, updated_at
		 FROM split_policies WHERE dataset_id = ? ORDER BY id DESC;`, datasetID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]*model.SplitPolicy, 0)
	for rows.Next() {
		var p model.SplitPolicy
		if err := rows.Scan(&p.ID, &p.DatasetID, &p.Name, &p.Version,
			&p.TrainRatio, &p.ValRatio, &p.TestRatio, &p.GroupKey,
			&p.StratifyLabel, &p.Seed, &p.MinPerSplit, &p.MaxBiasTolerance,
			&p.Status, &p.CreatedAt, &p.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, &p)
	}
	return out, rows.Err()
}

// UpdatePolicy 更新策略并递增版本号（历史版本不可变，新版本追加）。
// 每次更新版本号 +1，使同一策略的每次修订产生可追溯、可区分的版本记录。
// 更新只改策略数值内容，不改动状态机（Status 沿用当前值，避免把已激活/已退休
// 的策略被一次内容更新意外重置回 draft）。
func (s *PolicyStore) UpdatePolicy(ctx context.Context, id int64, p *model.SplitPolicy) (*model.SplitPolicy, error) {
	cur, err := s.GetPolicy(ctx, id)
	if err != nil {
		return nil, err
	}
	nextVer := cur.Version + 1
	now := model.NowStr()
	res, err := s.db.ExecContext(ctx,
		`UPDATE split_policies SET name = ?, version = ?, train_ratio = ?, val_ratio = ?,
		        test_ratio = ?, group_key = ?, stratify_label = ?, seed = ?,
		        min_per_split = ?, max_bias_tolerance = ?, updated_at = ?
		 WHERE id = ?;`,
		p.Name, nextVer, p.TrainRatio, p.ValRatio, p.TestRatio, p.GroupKey,
		p.StratifyLabel, p.Seed, p.MinPerSplit, p.MaxBiasTolerance, now, id)
	if err != nil {
		return nil, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return nil, err
	}
	if n == 0 {
		return nil, model.ErrNotFound
	}
	p.ID = id
	p.Version = nextVer
	p.Status = cur.Status
	p.UpdatedAt = now
	p.CreatedAt = cur.CreatedAt
	return p, nil
}

// RetirePolicy 将策略置为退休（不可再试算）。
func (s *PolicyStore) RetirePolicy(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx,
		`UPDATE split_policies SET status = ?, updated_at = ? WHERE id = ? AND status != ?;`,
		model.PolicyRetired, model.NowStr(), id, model.PolicyRetired)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		var exists int
		if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM split_policies WHERE id = ?;`, id).Scan(&exists); err != nil {
			return err
		}
		if exists == 0 {
			return model.ErrNotFound
		}
		return model.ErrStateMachine
	}
	return nil
}

// PolicyHash 计算策略内容的规范化哈希（不含 ID/时间戳，含版本号）。
// 版本号纳入哈希，使同一策略的每次修订产生不同哈希，从而可区分两次策略修订；
// 同版本同内容（重放）哈希一致，仍满足可复现性。
func (s *PolicyStore) PolicyHash(ctx context.Context, p *model.SplitPolicy) (string, error) {
	payload, err := json.Marshal(struct {
		Name       string  `json:"name"`
		Version    int     `json:"version"`
		TrainRatio float64 `json:"train"`
		ValRatio   float64 `json:"val"`
		TestRatio  float64 `json:"test"`
		GroupKey   string  `json:"group"`
		Stratify   string  `json:"stratify"`
		Seed       int64   `json:"seed"`
		MinPer     int     `json:"min_per_split"`
		Tolerance  float64 `json:"tolerance"`
	}{
		Name: p.Name, Version: p.Version, TrainRatio: p.TrainRatio,
		ValRatio: p.ValRatio, TestRatio: p.TestRatio, GroupKey: p.GroupKey,
		Stratify: p.StratifyLabel, Seed: p.Seed, MinPer: p.MinPerSplit,
		Tolerance: p.MaxBiasTolerance,
	})
	if err != nil {
		return "", err
	}
	h := NewHasher()
	h.Write(payload)
	return h.SumHex(), nil
}
