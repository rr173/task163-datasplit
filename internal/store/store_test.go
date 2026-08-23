package store

import (
	"context"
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

// TestSampleIDMapKeepsExternalIDIndependent 验证样本索引按业务标识 ExternalID 建立，
// 同一业务组（共享 GroupKey）内不同样本在外部 ID 索引中保持独立、互不覆盖。
func TestSampleIDMapKeepsExternalIDIndependent(t *testing.T) {
	ctx := context.Background()
	st, err := Open("")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer st.Close()
	repos := NewRepositories(st)

	ds, err := repos.Datasets.CreateDataset(ctx, &model.Dataset{Name: "d"})
	if err != nil {
		t.Fatalf("create dataset: %v", err)
	}
	b, err := repos.Batches.CreateBatch(ctx, &model.ImportBatch{DatasetID: ds.ID, Source: "s"})
	if err != nil {
		t.Fatalf("create batch: %v", err)
	}
	// 同一组 g1 内三个不同 ExternalID 样本。
	for _, ext := range []string{"a", "b", "c"} {
		smp := &model.Sample{DatasetID: ds.ID, BatchID: b.ID, ExternalID: ext,
			GroupKey: "g1", Features: map[string]string{},
			RowHash: HashString(ext + "|g1||")}
		if _, err := repos.Samples.InsertSample(ctx, smp); err != nil {
			t.Fatalf("insert sample %s: %v", ext, err)
		}
	}

	idMap, err := repos.Samples.SampleIDMap(ctx, ds.ID)
	if err != nil {
		t.Fatalf("sample id map: %v", err)
	}
	if len(idMap) != 3 {
		t.Fatalf("id map len=%d want 3 (group g1 has 3 distinct external_ids)", len(idMap))
	}
	for _, ext := range []string{"a", "b", "c"} {
		id, ok := idMap[ext]
		if !ok {
			t.Fatalf("external_id %s missing from index (collapsed into group?)", ext)
		}
		if id == 0 {
			t.Fatalf("external_id %s mapped to zero sample_id", ext)
		}
	}
	// 索引不得以 group_key 为键：g1 不应作为映射键出现。
	if _, ok := idMap["g1"]; ok {
		t.Fatal("index must not be keyed by group_key; same-group samples must stay independent")
	}
}
