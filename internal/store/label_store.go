package store

import (
	"context"
	"database/sql"

	"task163-datasplit/internal/model"
)

// LabelStore 负责标签层级树的持久化。
type LabelStore struct {
	db *sql.DB
}

// ReplaceHierarchy 整体替换数据集标签层级（先清后插，事务保证原子性）。
func (s *LabelStore) ReplaceHierarchy(ctx context.Context, datasetID int64, nodes []*model.LabelNode) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM label_nodes WHERE dataset_id = ?;`, datasetID); err != nil {
		return err
	}
	for _, n := range nodes {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO label_nodes (dataset_id, parent_id, name, path, level)
			 VALUES (?, ?, ?, ?, ?);`,
			datasetID, n.ParentID, n.Name, n.Path, n.Level); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// GetHierarchy 返回数据集完整标签层级树（按路径排序）。
func (s *LabelStore) GetHierarchy(ctx context.Context, datasetID int64) (*model.LabelHierarchy, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, dataset_id, parent_id, name, path, level
		 FROM label_nodes WHERE dataset_id = ? ORDER BY path ASC;`, datasetID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	h := &model.LabelHierarchy{DatasetID: datasetID, Nodes: make([]*model.LabelNode, 0)}
	for rows.Next() {
		var n model.LabelNode
		if err := rows.Scan(&n.ID, &n.DatasetID, &n.ParentID, &n.Name, &n.Path, &n.Level); err != nil {
			return nil, err
		}
		h.Nodes = append(h.Nodes, &n)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	h.BuiltAt = model.NowStr()
	return h, nil
}

// ContainsLabel 判断某个标签名是否在层级树中（按 name 匹配任意层级）。
func (s *LabelStore) ContainsLabel(ctx context.Context, datasetID int64, label string) (bool, error) {
	var n int64
	err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM label_nodes WHERE dataset_id = ? AND name = ?;`,
		datasetID, label).Scan(&n)
	return n > 0, err
}

// LabelPaths 返回标签名 → 全路径的映射（用于审计展示）。
func (s *LabelStore) LabelPaths(ctx context.Context, datasetID int64) (map[string]string, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT name, path FROM label_nodes WHERE dataset_id = ?;`, datasetID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	m := make(map[string]string)
	for rows.Next() {
		var name, path string
		if err := rows.Scan(&name, &path); err != nil {
			return nil, err
		}
		m[name] = path
	}
	return m, rows.Err()
}

// ListLabels 返回数据集下全部标签名（去重）。
func (s *LabelStore) ListLabels(ctx context.Context, datasetID int64) ([]string, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT DISTINCT name FROM label_nodes WHERE dataset_id = ? ORDER BY path ASC;`, datasetID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]string, 0)
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		out = append(out, name)
	}
	return out, rows.Err()
}
