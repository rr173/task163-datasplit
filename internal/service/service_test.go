package service

import (
	"context"
	"testing"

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
