// Package label 实现标签层级树的构建与校验。
package label

import (
	"fmt"
	"sort"
	"strings"

	"task163-datasplit/internal/model"
)

// NodeInput 表示待创建的标签树节点。
type NodeInput struct {
	Parent string `json:"parent"` // 父节点完整路径，根节点为空
	Name   string `json:"name"`   // 节点名称（同父下唯一）
}

// BuildHierarchy 从扁平输入构建标签层级树（按路径拓扑排序）。
// 输入允许乱序，通过父路径解析自动建立层级。
func BuildHierarchy(datasetID int64, inputs []NodeInput) (*model.LabelHierarchy, error) {
	if len(inputs) == 0 {
		return nil, fmt.Errorf("%w: label hierarchy must not be empty", model.ErrInvalid)
	}
	// 校验重名
	seen := make(map[string]bool, len(inputs))
	for _, in := range inputs {
		name := strings.TrimSpace(in.Name)
		if name == "" {
			return nil, fmt.Errorf("%w: label node name is empty", model.ErrInvalid)
		}
		key := strings.TrimSpace(in.Parent) + "/" + name
		if seen[key] {
			return nil, fmt.Errorf("%w: duplicate label node %q", model.ErrInvalid, key)
		}
		seen[key] = true
	}

	// 第一遍：构造节点（parent 解析为路径）
	byPath := make(map[string]*model.LabelNode, len(inputs))
	idSeq := int64(1)
	for _, in := range inputs {
		parent := strings.Trim(in.Parent, "/")
		path := parent
		if path != "" {
			path += "/"
		}
		path += strings.TrimSpace(in.Name)
		level := 0
		if parent != "" {
			level = strings.Count(parent, "/") + 1
		}
		n := &model.LabelNode{
			ID:        idSeq,
			DatasetID: datasetID,
			ParentID:  0, // 之后回填
			Name:      strings.TrimSpace(in.Name),
			Path:      path,
			Level:     level,
		}
		idSeq++
		byPath[path] = n
	}
	// 第二遍：回填 parent_id
	for path, n := range byPath {
		idx := strings.LastIndex(path, "/")
		if idx < 0 {
			continue
		}
		parentPath := path[:idx]
		if p, ok := byPath[parentPath]; ok {
			n.ParentID = p.ID
		}
	}
	// 拓扑排序：按 level 升序、路径字典序
	nodes := make([]*model.LabelNode, 0, len(byPath))
	for _, n := range byPath {
		nodes = append(nodes, n)
	}
	sort.Slice(nodes, func(i, j int) bool {
		if nodes[i].Level != nodes[j].Level {
			return nodes[i].Level < nodes[j].Level
		}
		return nodes[i].Path < nodes[j].Path
	})
	// 重新编号使 ID 与顺序一致
	for i, n := range nodes {
		n.ID = int64(i + 1)
	}
	for _, n := range nodes {
		idx := strings.LastIndex(n.Path, "/")
		if idx < 0 {
			n.ParentID = 0
			continue
		}
		parentPath := n.Path[:idx]
		if p, ok := byPath[parentPath]; ok {
			n.ParentID = p.ID
		}
	}
	return &model.LabelHierarchy{DatasetID: datasetID, Nodes: nodes}, nil
}

// FlattenLabels 返回层级树中全部叶子标签名（用于样本标签校验）。
func FlattenLabels(h *model.LabelHierarchy) map[string]bool {
	out := make(map[string]bool)
	for _, n := range h.Nodes {
		out[n.Name] = true
	}
	return out
}

// Depth 返回树的深度。
func Depth(h *model.LabelHierarchy) int {
	max := 0
	for _, n := range h.Nodes {
		if n.Level > max {
			max = n.Level
		}
	}
	return max + 1
}

// NodeCount 返回节点总数。
func NodeCount(h *model.LabelHierarchy) int {
	return len(h.Nodes)
}
