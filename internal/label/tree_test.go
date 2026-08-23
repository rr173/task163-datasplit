package label

import (
	"errors"
	"testing"

	"task163-datasplit/internal/model"
)

// TestBuildHierarchy 验证层级构建与拓扑排序。
func TestBuildHierarchy(t *testing.T) {
	h, err := BuildHierarchy(1, []NodeInput{
		{Parent: "risk", Name: "high"},
		{Name: "risk"},
		{Parent: "risk", Name: "low"},
		{Parent: "risk", Name: "medium"},
		{Parent: "risk/medium", Name: "sub"},
	})
	if err != nil {
		t.Fatalf("build hierarchy: %v", err)
	}
	if len(h.Nodes) != 5 {
		t.Fatalf("nodes=%d want 5", len(h.Nodes))
	}
	// 根节点 risk 应排最前
	if h.Nodes[0].Name != "risk" || h.Nodes[0].Level != 0 {
		t.Fatalf("root node wrong: %+v", h.Nodes[0])
	}
	// sub 的父应为 medium
	var sub *model.LabelNode
	for _, n := range h.Nodes {
		if n.Name == "sub" {
			sub = n
		}
	}
	if sub == nil || sub.Level != 2 {
		t.Fatalf("sub node wrong: %+v", sub)
	}
	// 深度 = 3（risk/medium/sub）
	if Depth(h) != 3 {
		t.Fatalf("depth=%d want 3", Depth(h))
	}
	if NodeCount(h) != 5 {
		t.Fatalf("count=%d want 5", NodeCount(h))
	}
}

// TestBuildHierarchyDuplicate 重复节点应报错。
func TestBuildHierarchyDuplicate(t *testing.T) {
	_, err := BuildHierarchy(1, []NodeInput{
		{Name: "risk"},
		{Name: "risk"},
	})
	if err == nil {
		t.Fatal("expected duplicate error")
	}
	if !errors.Is(err, model.ErrInvalid) {
		t.Fatalf("expected ErrInvalid, got %v", err)
	}
}

// TestBuildHierarchyEmpty 空输入应报错。
func TestBuildHierarchyEmpty(t *testing.T) {
	_, err := BuildHierarchy(1, nil)
	if err == nil {
		t.Fatal("expected error for empty input")
	}
}

// TestBuildHierarchyNameEmpty 空节点名应报错。
func TestBuildHierarchyNameEmpty(t *testing.T) {
	_, err := BuildHierarchy(1, []NodeInput{{Name: "  "}})
	if err == nil {
		t.Fatal("expected error for empty name")
	}
}

// TestFlattenLabels 叶子标签提取。
func TestFlattenLabels(t *testing.T) {
	h, _ := BuildHierarchy(1, []NodeInput{
		{Name: "risk"},
		{Parent: "risk", Name: "high"},
		{Parent: "risk", Name: "low"},
	})
	flat := FlattenLabels(h)
	for _, want := range []string{"risk", "high", "low"} {
		if !flat[want] {
			t.Fatalf("missing label %q", want)
		}
	}
}
