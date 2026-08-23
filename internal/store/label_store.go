package store

import (
	"context"
	"database/sql"
	"strings"

	"task163-datasplit/internal/model"
)

// LabelStore 负责标签层级树的持久化。
type LabelStore struct {
	db *sql.DB
}

// ReplaceHierarchy 整体替换数据集标签层级（先清后插，事务保证原子性）。
// 父子关系以节点 Path 为唯一持久化锚点：先按 path 逐条插入并捕获数据库自增
// id，再依据每条 path 的父路径回填 parent_id。这样写入与重读后 parent_id
// 始终指向真实存在的父行，不会因内存 id 与库内自增 id 错位而丢失父子关联。
func (s *LabelStore) ReplaceHierarchy(ctx context.Context, datasetID int64, nodes []*model.LabelNode) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM label_nodes WHERE dataset_id = ?;`, datasetID); err != nil {
		return err
	}
	// 第一阶段：按 path 插入全部节点，记录 path → 数据库 id。
	idByPath := make(map[string]int64, len(nodes))
	ordered := make([]*model.LabelNode, 0, len(nodes))
	for _, n := range nodes {
		res, err := tx.ExecContext(ctx,
			`INSERT INTO label_nodes (dataset_id, parent_id, name, path, level)
			 VALUES (?, ?, ?, ?, ?);`,
			datasetID, 0, n.Name, n.Path, n.Level)
		if err != nil {
			return err
		}
		id, err := res.LastInsertId()
		if err != nil {
			return err
		}
		n.ID = id
		idByPath[n.Path] = id
		ordered = append(ordered, n)
	}
	// 第二阶段：依据 path 解析父路径并回填 parent_id。
	// 父路径 = path 中最后一个 "/" 之前的部分；根节点无 "/"，parent_id 保持 0。
	for _, n := range ordered {
		idx := strings.LastIndex(n.Path, "/")
		if idx <= 0 {
			continue // 根节点（无 "/" 或 path 以 "/" 开头）保持 parent_id = 0
		}
		parentPath := n.Path[:idx]
		parentID, ok := idByPath[parentPath]
		if !ok || parentID == 0 {
			continue // 父节点不在本批次（孤儿），保持 parent_id = 0
		}
		if _, err := tx.ExecContext(ctx,
			`UPDATE label_nodes SET parent_id = ? WHERE id = ?;`, parentID, n.ID); err != nil {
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
