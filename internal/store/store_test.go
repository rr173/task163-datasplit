package store

import (
	"context"
	"strings"
	"testing"

	"task163-datasplit/internal/model"
)

// TestStoreRoundTrip 数据集/批次/样本/策略/发布全链路落盘与重读。
func TestStoreRoundTrip(t *testing.T) {
	ctx := context.Background()
	st, err := Open("")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer st.Close()
	repos := NewRepositories(st)

	// 数据集
	ds, err := repos.Datasets.CreateDataset(ctx, &model.Dataset{Name: "d1"})
	if err != nil {
		t.Fatalf("create dataset: %v", err)
	}
	if ds.ID == 0 {
		t.Fatal("dataset id not assigned")
	}
	got, err := repos.Datasets.GetDataset(ctx, ds.ID)
	if err != nil || got.Name != "d1" {
		t.Fatalf("get dataset: %v", err)
	}

	// 批次
	b, err := repos.Batches.CreateBatch(ctx, &model.ImportBatch{DatasetID: ds.ID, Source: "s1"})
	if err != nil {
		t.Fatalf("create batch: %v", err)
	}
	if err := repos.Batches.AdvanceOffset(ctx, b.ID, 3); err != nil {
		t.Fatalf("advance offset: %v", err)
	}
	b2, err := repos.Batches.GetBatch(ctx, b.ID)
	if err != nil || b2.Offset != 3 || b2.RowCount != 3 {
		t.Fatalf("batch offset not persisted: %+v err=%v", b2, err)
	}
	if err := repos.Batches.CompleteBatch(ctx, b.ID); err != nil {
		t.Fatalf("complete batch: %v", err)
	}
	if err := repos.Batches.CompleteBatch(ctx, b.ID); err != nil {
		t.Fatalf("complete batch idempotent: %v", err)
	}

	// 样本 + 幂等
	smp := &model.Sample{DatasetID: ds.ID, BatchID: b.ID, ExternalID: "x1",
		GroupKey: "g1", Labels: []string{"risk:high"}, Features: map[string]string{"a": "1"},
		RowHash: HashString("x1|g1|risk:high|a=1;")}
	id1, err := repos.Samples.InsertSample(ctx, smp)
	if err != nil {
		t.Fatalf("insert sample: %v", err)
	}
	if _, err := repos.Samples.InsertSample(ctx, smp); err != model.ErrDuplicate {
		t.Fatalf("duplicate should return ErrDuplicate, got %v", err)
	}
	smp2 := &model.Sample{DatasetID: ds.ID, BatchID: b.ID, ExternalID: "x2",
		GroupKey: "g1", Labels: nil, Features: map[string]string{},
		RowHash: HashString("x2|g1||")}
	if _, err := repos.Samples.InsertSample(ctx, smp2); err != nil {
		t.Fatalf("insert sample2: %v", err)
	}
	_ = id1

	n, err := repos.Samples.CountSamples(ctx, ds.ID)
	if err != nil || n != 2 {
		t.Fatalf("count samples=%d err=%v", n, err)
	}
	hash, err := repos.Samples.DatasetHash(ctx, ds.ID)
	if err != nil || len(hash) != 64 {
		t.Fatalf("dataset hash=%s err=%v", hash, err)
	}

	// 标签
	if err := repos.Labels.ReplaceHierarchy(ctx, ds.ID, []*model.LabelNode{
		{ParentID: 0, Name: "risk", Path: "risk", Level: 0},
		{ParentID: 1, Name: "high", Path: "risk/high", Level: 1},
	}); err != nil {
		t.Fatalf("replace hierarchy: %v", err)
	}
	h, err := repos.Labels.GetHierarchy(ctx, ds.ID)
	if err != nil || len(h.Nodes) != 2 {
		t.Fatalf("get hierarchy: %+v err=%v", h, err)
	}
	// 回读后父子关联必须保留：risk 为根，high 的 parent_id 指向 risk。
	byPath := make(map[string]*model.LabelNode, len(h.Nodes))
	for _, n := range h.Nodes {
		byPath[n.Path] = n
	}
	if risk := byPath["risk"]; risk == nil || risk.ParentID != 0 {
		t.Fatalf("root risk parent_id=%v want 0", risk)
	}
	high := byPath["risk/high"]
	if high == nil || high.ParentID != byPath["risk"].ID {
		t.Fatalf("high parent_id=%v want %v", high, byPath["risk"].ID)
	}

	// 策略
	pol, err := repos.Policies.CreatePolicy(ctx, &model.SplitPolicy{
		DatasetID: ds.ID, Name: "p1", TrainRatio: 0.8, ValRatio: 0.1, TestRatio: 0.1,
		Seed: 42, Status: model.PolicyDraft,
	})
	if err != nil {
		t.Fatalf("create policy: %v", err)
	}
	if pol.Version != 1 {
		t.Fatalf("policy version=%d want 1", pol.Version)
	}
	ph, err := repos.Policies.PolicyHash(ctx, pol)
	if err != nil || len(ph) != 64 {
		t.Fatalf("policy hash=%s err=%v", ph, err)
	}

	// 试算 + 分配 + 发现
	trial, err := repos.Trials.CreateTrial(ctx, &model.Trial{
		PolicyID: pol.ID, PolicyVer: 1, DatasetID: ds.ID, InputHash: "h",
	})
	if err != nil {
		t.Fatalf("create trial: %v", err)
	}
	if err := repos.Trials.SaveAllocations(ctx, []*model.Allocation{
		{TrialID: trial.ID, SampleID: 1, ExternalID: "x1", Split: "train"},
		{TrialID: trial.ID, SampleID: 2, ExternalID: "x2", Split: "val"},
	}); err != nil {
		t.Fatalf("save allocations: %v", err)
	}
	if err := repos.Trials.AddFinding(ctx, &model.AuditFinding{
		TrialID: trial.ID, Type: model.FindingLeak, Severity: model.SevError,
		Message: "test finding",
	}); err != nil {
		t.Fatalf("add finding: %v", err)
	}
	if err := repos.Trials.FinishTrial(ctx, trial.ID); err != nil {
		t.Fatalf("finish trial: %v", err)
	}
	if err := repos.Trials.ApproveTrial(ctx, trial.ID, "auditor", "ok"); err != nil {
		t.Fatalf("approve trial: %v", err)
	}
	trial2, err := repos.Trials.GetTrial(ctx, trial.ID)
	if err != nil || trial2.Status != model.TrialApproved {
		t.Fatalf("trial status=%v err=%v", trial2, err)
	}

	// 发布
	ver, err := repos.Splits.NextVersion(ctx, ds.ID)
	if err != nil || ver != 1 {
		t.Fatalf("next version=%d err=%v", ver, err)
	}
	sp, err := repos.Splits.CreateSplit(ctx, &model.PublishedSplit{
		DatasetID: ds.ID, PolicyID: pol.ID, PolicyVer: 1, TrialID: trial.ID,
		Version: 1, Name: "v1", DatasetHash: hash, PolicyHash: ph,
		TotalSamples: 2, TrainCount: 1, ValCount: 1, TestCount: 0,
	}, []*model.SplitEntry{
		{SampleID: 1, ExternalID: "x1", Split: "train"},
		{SampleID: 2, ExternalID: "x2", Split: "val"},
	})
	if err != nil {
		t.Fatalf("create split: %v", err)
	}
	entries, err := repos.Splits.ListEntries(ctx, sp.ID)
	if err != nil || len(entries) != 2 {
		t.Fatalf("list entries: %v", err)
	}
	idx, err := repos.Splits.EntryIndex(ctx, sp.ID)
	if err != nil || idx[1] != "train" {
		t.Fatalf("entry index: %v", err)
	}

	// 完整性
	ok, err := st.IntegrityCheck()
	if err != nil || !ok {
		t.Fatalf("integrity: %v", err)
	}
}

// TestLabelHierarchyPersistsParentLinks 验证写入并重读（含关闭重开）后，
// 多级标签树的 parent_id 仍正确指向各自父节点，不会全部塌缩为根节点。
// 这是 task163 标签层级父子关系丢失 BUG 的回归测试。
func TestLabelHierarchyPersistsParentLinks(t *testing.T) {
	ctx := context.Background()
	st, err := Open("")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer st.Close()
	repos := NewRepositories(st)
	ds, err := repos.Datasets.CreateDataset(ctx, &model.Dataset{Name: "labels"})
	if err != nil {
		t.Fatalf("create dataset: %v", err)
	}

	// 多级树：risk → medium → sub；其余为 risk 直接子节点。
	tree := []*model.LabelNode{
		{ParentID: 0, Name: "risk", Path: "risk", Level: 0},
		{ParentID: 1, Name: "high", Path: "risk/high", Level: 1},
		{ParentID: 1, Name: "low", Path: "risk/low", Level: 1},
		{ParentID: 1, Name: "medium", Path: "risk/medium", Level: 1},
		{ParentID: 4, Name: "sub", Path: "risk/medium/sub", Level: 2},
	}
	if err := repos.Labels.ReplaceHierarchy(ctx, ds.ID, tree); err != nil {
		t.Fatalf("replace hierarchy: %v", err)
	}

	// checkParentLinks 校验回读后 parent_id 与 path 解析出的父路径一致。
	checkParentLinks := func(t *testing.T, h *model.LabelHierarchy) {
		t.Helper()
		byPath := make(map[string]*model.LabelNode, len(h.Nodes))
		for _, n := range h.Nodes {
			byPath[n.Path] = n
		}
		if len(byPath) != len(tree) {
			t.Fatalf("node count=%d want %d", len(byPath), len(tree))
		}
		for _, n := range h.Nodes {
			idx := strings.LastIndex(n.Path, "/")
			wantParent := int64(0)
			if idx > 0 {
				p, ok := byPath[n.Path[:idx]]
				if !ok {
					t.Fatalf("missing parent for %q", n.Path)
				}
				wantParent = p.ID
			}
			if n.ParentID != wantParent {
				t.Fatalf("node %q parent_id=%d want %d (collapsed to root?)",
					n.Path, n.ParentID, wantParent)
			}
		}
	}

	h, err := repos.Labels.GetHierarchy(ctx, ds.ID)
	if err != nil {
		t.Fatalf("get hierarchy: %v", err)
	}
	checkParentLinks(t, h)

	// 关闭并重新打开数据库（模拟服务重启），确认 parent_id 真正落盘。
	dbPath := st.DBPathForTest()
	if err := st.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	st2, err := Open(dbPath)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer st2.Close()
	repos2 := NewRepositories(st2)
	h2, err := repos2.Labels.GetHierarchy(ctx, ds.ID)
	if err != nil {
		t.Fatalf("get hierarchy after reopen: %v", err)
	}
	checkParentLinks(t, h2)
}
