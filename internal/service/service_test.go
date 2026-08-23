package service

import (
	"context"
	"testing"

	"task163-datasplit/internal/store"
)

// TestAppendRowsOffsetConsistency 断点续传三处一致性：
// AppendRows 返回的续传位置、持久化的断点、重新查询到的断点必须相等，
// 且都准确表示已成功落库的行数（客户端从该位置之后续传）。
func TestAppendRowsOffsetConsistency(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open("")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer st.Close()
	app := New(store.NewRepositories(st))

	ds, err := app.CreateDataset(ctx, "consistency", "")
	if err != nil {
		t.Fatalf("create dataset: %v", err)
	}
	b, err := app.CreateBatch(ctx, ds.ID, "rows.jsonl")
	if err != nil {
		t.Fatalf("create batch: %v", err)
	}

	// 第一段：3 条全新行 → 落库 3 条。
	rows := demoRows(1000, 3)
	res1, err := app.AppendRows(ctx, b.ID, rows)
	if err != nil {
		t.Fatalf("append part1: %v", err)
	}
	if res1.Offset != 3 {
		t.Fatalf("append1 returned offset=%d want 3", res1.Offset)
	}
	// 重新查询断点：与返回的续传位置、持久化的断点必须一致。
	got1, err := app.GetBatch(ctx, b.ID)
	if err != nil {
		t.Fatalf("get batch1: %v", err)
	}
	if got1.Offset != res1.Offset || got1.Offset != got1.RowCount {
		t.Fatalf("inconsistent after part1: returned=%d stored_offset=%d row_count=%d",
			res1.Offset, got1.Offset, got1.RowCount)
	}
	if got1.Offset != 3 {
		t.Fatalf("stored offset=%d want 3", got1.Offset)
	}

	// 第二段：幂等重放第一段（3 条已存在）→ 全部跳过，断点不应推进或错位。
	// ContentHash 与首批锁定值一致，通过重放校验；真正落库 0 条 → 游标停在 3。
	replay, err := app.AppendRows(ctx, b.ID, rows)
	if err != nil {
		t.Fatalf("replay append: %v", err)
	}
	if replay.Skipped != 3 || replay.Inserted != 0 {
		t.Fatalf("replay counts wrong: inserted=%d skipped=%d", replay.Inserted, replay.Skipped)
	}
	if replay.Offset != 3 {
		t.Fatalf("replay returned offset=%d want 3", replay.Offset)
	}
	got2, err := app.GetBatch(ctx, b.ID)
	if err != nil {
		t.Fatalf("get batch2: %v", err)
	}
	// 持久化的断点、重新查询到的断点都须仍等于已落库行数 3。
	if got2.Offset != replay.Offset || got2.Offset != 3 {
		t.Fatalf("offset drifted after replay: returned=%d stored=%d want 3",
			replay.Offset, got2.Offset)
	}
	if got2.Offset != got2.RowCount {
		t.Fatalf("offset != row_count after replay: %d vs %d", got2.Offset, got2.RowCount)
	}
}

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
