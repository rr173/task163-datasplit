package service

import (
	"context"
	"strings"
	"testing"

	"task163-datasplit/internal/ingest"
	"task163-datasplit/internal/model"
	"task163-datasplit/internal/store"
)

// TestRunDemo 端到端演示全流程（与 --smoke-test 同一路径）。
func TestRunDemo(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open("")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer st.Close()
	app := New(store.NewRepositories(st))
	if err := app.RunDemo(ctx); err != nil {
		t.Fatalf("run demo: %v", err)
	}

	// 重启恢复验证
	if err := st.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	st2, err := store.Open(st.DBPathForTest())
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer st2.Close()
	app2 := New(store.NewRepositories(st2))
	datasets, err := app2.ListDatasets(ctx)
	if err != nil || len(datasets) == 0 {
		t.Fatalf("restart list datasets: %v", err)
	}
	splits, err := app2.ListSplits(ctx, datasets[0].ID)
	if err != nil || len(splits) != 2 {
		t.Fatalf("restart list splits: %v", err)
	}
	// 发布 v1 仍是 superseded，v2 是 live
	var v1, v2 int64
	for _, sp := range splits {
		if sp.Version == 1 {
			v1 = sp.TotalSamples
		}
		if sp.Version == 2 {
			v2 = sp.TotalSamples
		}
	}
	if v1 != 95 || v2 != 100 {
		t.Fatalf("v1=%d v2=%d want 95/100", v1, v2)
	}
}

// TestCompareSplits 两版比较。
func TestCompareSplits(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open("")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer st.Close()
	app := New(store.NewRepositories(st))
	if err := app.RunDemo(ctx); err != nil {
		t.Fatalf("run demo: %v", err)
	}
	datasets, _ := app.ListDatasets(ctx)
	splits, _ := app.ListSplits(ctx, datasets[0].ID)
	if len(splits) < 2 {
		t.Fatal("need at least 2 splits")
	}
	diff, err := app.CompareSplits(ctx, splits[1].ID, splits[0].ID)
	if err != nil {
		t.Fatalf("compare: %v", err)
	}
	if diff.Added != 5 {
		t.Fatalf("added=%d want 5", diff.Added)
	}
}

// TestExternalIDIndependentAcrossSnapshot 验证同一业务组内不同样本的外部标识
// 在试算分配与发布切分快照中始终独立：不会被 GroupKey 混成同一身份，
// 且两版比较的移动记录携带样本真实 ExternalID 而非合成 sample:<id>。
func TestExternalIDIndependentAcrossSnapshot(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open("")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer st.Close()
	app := New(store.NewRepositories(st))

	ds, err := app.CreateDataset(ctx, "ind", "独立身份验证")
	if err != nil {
		t.Fatalf("create dataset: %v", err)
	}
	// 6 个样本，全部属于同一业务组 g1，但 ExternalID 各不相同。
	batch, err := app.CreateBatch(ctx, ds.ID, "independent.jsonl")
	if err != nil {
		t.Fatalf("create batch: %v", err)
	}
	rows := make([]*ingest.Row, 0, 6)
	for i := 0; i < 6; i++ {
		rows = append(rows, &ingest.Row{
			ExternalID: "s" + string(rune('0'+i)),
			GroupKey:   "g1",
			Labels:     []string{"risk:high"},
			Features:   map[string]string{"amount": "1"},
		})
	}
	if _, err := app.AppendRows(ctx, batch.ID, rows); err != nil {
		t.Fatalf("append rows: %v", err)
	}
	if _, err := app.CompleteBatch(ctx, batch.ID); err != nil {
		t.Fatalf("complete batch: %v", err)
	}

	pol, err := app.CreatePolicy(ctx, &model.SplitPolicy{
		DatasetID:        ds.ID,
		Name:             "p",
		TrainRatio:       0.8,
		ValRatio:         0.0,
		TestRatio:        0.2,
		GroupKey:         "group",
		StratifyLabel:    "risk",
		Seed:             20260823,
		MinPerSplit:      1,
		MaxBiasTolerance: 0.25,
	})
	if err != nil {
		t.Fatalf("create policy: %v", err)
	}
	trial, err := app.RunTrial(ctx, pol.ID)
	if err != nil {
		t.Fatalf("run trial: %v", err)
	}
	detail, err := app.GetTrial(ctx, trial.ID)
	if err != nil {
		t.Fatalf("get trial: %v", err)
	}
	if len(detail.Allocations) != 6 {
		t.Fatalf("allocations=%d want 6", len(detail.Allocations))
	}
	// 试算分配：组 g1 内 6 个样本 ExternalID 必须各自独立，不被 GroupKey 覆盖。
	seen := make(map[string]bool)
	for _, a := range detail.Allocations {
		if a.GroupKey != "g1" {
			t.Fatalf("group_key=%s want g1", a.GroupKey)
		}
		if a.ExternalID == "g1" {
			t.Fatalf("external_id collapsed to group_key: %s", a.ExternalID)
		}
		if seen[a.ExternalID] {
			t.Fatalf("duplicate external_id in trial allocations: %s", a.ExternalID)
		}
		seen[a.ExternalID] = true
	}

	if _, err := app.ApproveTrial(ctx, trial.ID, "auditor", "ok"); err != nil {
		t.Fatalf("approve trial: %v", err)
	}
	sp, err := app.PublishSplit(ctx, trial.ID, "ind-v1")
	if err != nil {
		t.Fatalf("publish split: %v", err)
	}
	entries, err := app.SplitEntries(ctx, sp.ID)
	if err != nil {
		t.Fatalf("split entries: %v", err)
	}
	if len(entries) != 6 {
		t.Fatalf("entries=%d want 6", len(entries))
	}
	// 发布快照：同样保持每个样本 ExternalID 独立。
	seenEntries := make(map[string]bool)
	for _, e := range entries {
		if e.GroupKey != "g1" {
			t.Fatalf("entry group_key=%s want g1", e.GroupKey)
		}
		if e.ExternalID == "g1" {
			t.Fatalf("entry external_id collapsed to group_key: %s", e.ExternalID)
		}
		if seenEntries[e.ExternalID] {
			t.Fatalf("duplicate external_id in split entries: %s", e.ExternalID)
		}
		seenEntries[e.ExternalID] = true
	}

	// 两版比较（同版本自比）不得产生合成 sample:<id> 身份。
	diff, err := app.CompareSplits(ctx, sp.ID, sp.ID)
	if err != nil {
		t.Fatalf("compare: %v", err)
	}
	for _, m := range diff.Moved {
		if strings.HasPrefix(m.ExternalID, "sample:") {
			t.Fatalf("compare emitted synthetic id %s; want real external_id", m.ExternalID)
		}
	}
}
