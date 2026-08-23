package audit

import (
	"testing"

	"task163-datasplit/internal/model"
)

func mkSample(id int64, ext string, labels []string) *model.Sample {
	return &model.Sample{ID: id, ExternalID: ext, Labels: labels}
}

// TestNoFindings 健康分配不应产生任何发现。
func TestNoFindings(t *testing.T) {
	// 所有样本标签一致 → 任何分配下各类别占比均为 100%，无偏差。
	samples := []*model.Sample{
		mkSample(1, "a", []string{"risk:high"}),
		mkSample(2, "b", []string{"risk:high"}),
		mkSample(3, "c", []string{"risk:high"}),
		mkSample(4, "d", []string{"risk:high"}),
		mkSample(5, "e", []string{"risk:high"}),
		mkSample(6, "f", []string{"risk:high"}),
	}
	alloc := map[int64]string{1: "train", 2: "train", 3: "train", 4: "val", 5: "val", 6: "test"}
	p := &model.SplitPolicy{MaxBiasTolerance: 0.2, MinPerSplit: 1}
	a := New(10, p)
	res := a.Run(samples, alloc)
	if len(res.Findings) != 0 {
		t.Fatalf("expected no findings, got %d: %+v", len(res.Findings), res.Findings)
	}
}

// TestDuplicateExternalIDLeak 重复 external_id 应产生泄漏发现。
func TestDuplicateExternalIDLeak(t *testing.T) {
	samples := []*model.Sample{
		mkSample(1, "dup", nil),
		mkSample(2, "dup", nil),
		mkSample(3, "c", nil),
	}
	alloc := map[int64]string{1: "train", 2: "val", 3: "test"}
	p := &model.SplitPolicy{MaxBiasTolerance: 0.5, MinPerSplit: 1}
	a := New(10, p)
	res := a.Run(samples, alloc)
	found := false
	for _, f := range res.Findings {
		if f.Type == model.FindingLeak {
			found = true
		}
	}
	if !found {
		t.Fatal("expected leak finding for duplicate external_id")
	}
}

// TestGroupSplitAcross 组被拆散应产生分组约束发现。
func TestGroupSplitAcross(t *testing.T) {
	samples := []*model.Sample{
		{ID: 1, ExternalID: "a", GroupKey: "g1"},
		{ID: 2, ExternalID: "b", GroupKey: "g1"},
		{ID: 3, ExternalID: "c", GroupKey: "g2"},
	}
	// g1 的两个样本被拆到 train 和 val
	alloc := map[int64]string{1: "train", 2: "val", 3: "test"}
	p := &model.SplitPolicy{GroupKey: "group", MaxBiasTolerance: 0.5, MinPerSplit: 1}
	a := New(10, p)
	res := a.Run(samples, alloc)
	if res.GroupOK {
		t.Fatal("expected group constraint violation")
	}
	found := false
	for _, f := range res.Findings {
		if f.Type == model.FindingGroup {
			found = true
		}
	}
	if !found {
		t.Fatal("expected group_constraint finding")
	}
}

// TestGroupConstraintDisabled 未启用分组约束时不报分组违规
// （每样本自成一组，天然满足"同组同集合"，避免误报）。
func TestGroupConstraintDisabled(t *testing.T) {
	samples := []*model.Sample{
		{ID: 1, ExternalID: "a", GroupKey: ""},
		{ID: 2, ExternalID: "b", GroupKey: ""},
		{ID: 3, ExternalID: "c", GroupKey: ""},
	}
	alloc := map[int64]string{1: "train", 2: "val", 3: "test"}
	p := &model.SplitPolicy{GroupKey: "", MaxBiasTolerance: 0.5, MinPerSplit: 1}
	a := New(10, p)
	res := a.Run(samples, alloc)
	for _, f := range res.Findings {
		if f.Type == model.FindingGroup {
			t.Fatalf("unexpected group_constraint finding when group disabled: %+v", f)
		}
	}
}

// TestClassBias 极端类别偏差应产生发现。
func TestClassBias(t *testing.T) {
	samples := []*model.Sample{
		mkSample(1, "a", []string{"rare"}),
		mkSample(2, "b", []string{"common"}),
		mkSample(3, "c", []string{"common"}),
		mkSample(4, "d", []string{"common"}),
		mkSample(5, "e", []string{"common"}),
		mkSample(6, "f", []string{"common"}),
		mkSample(7, "g", []string{"common"}),
		mkSample(8, "h", []string{"common"}),
		mkSample(9, "i", []string{"common"}),
		mkSample(10, "j", []string{"common"}),
	}
	// rare 只进 train；common 分布到 train/val/test → train 中 rare 占比 25% vs 全局 10%，
	// val/test 中 common 占比 100% vs 全局 90% → 触发偏差。
	alloc := map[int64]string{1: "train", 2: "train", 3: "train", 4: "train",
		5: "val", 6: "val", 7: "val", 8: "test", 9: "test", 10: "test"}
	p := &model.SplitPolicy{MaxBiasTolerance: 0.1, MinPerSplit: 1}
	a := New(10, p)
	res := a.Run(samples, alloc)
	if res.BiasOK {
		t.Fatal("expected class bias finding")
	}
	found := false
	for _, f := range res.Findings {
		if f.Type == model.FindingClassBias {
			found = true
		}
	}
	if !found {
		t.Fatal("expected class_bias finding")
	}
}

// TestCoverage 样本数低于 min_per_split 应产生覆盖度发现。
func TestCoverage(t *testing.T) {
	samples := []*model.Sample{
		mkSample(1, "a", nil),
		mkSample(2, "b", nil),
		mkSample(3, "c", nil),
	}
	alloc := map[int64]string{1: "train", 2: "train", 3: "train"}
	p := &model.SplitPolicy{MaxBiasTolerance: 0.5, MinPerSplit: 5}
	a := New(10, p)
	res := a.Run(samples, alloc)
	found := false
	for _, f := range res.Findings {
		if f.Type == model.FindingCoverage {
			found = true
		}
	}
	if !found {
		t.Fatal("expected coverage finding")
	}
}

// TestSummary 摘要非空。
func TestSummary(t *testing.T) {
	s := (&Result{Findings: []*model.AuditFinding{
		{Severity: model.SevError, Type: model.FindingLeak},
	}}).Summary()
	if s == "" {
		t.Fatal("summary should not be empty")
	}
}
