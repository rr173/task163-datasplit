package service

import (
	"context"
	"errors"
	"testing"

	"task163-datasplit/internal/ingest"
	"task163-datasplit/internal/model"
	"task163-datasplit/internal/store"
)

// TestAppendRowsRejectedAfterCompletion 验证已完成批次拒绝后续写入：
// 收尾后迟到的行不得落库，否则会篡改已封存的数据集版本。
func TestAppendRowsRejectedAfterCompletion(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open("")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer st.Close()
	app := New(store.NewRepositories(st))

	ds, err := app.CreateDataset(ctx, "d-immutable", "")
	if err != nil {
		t.Fatalf("create dataset: %v", err)
	}
	batch, err := app.CreateBatch(ctx, ds.ID, "p1")
	if err != nil {
		t.Fatalf("create batch: %v", err)
	}
	// 导入并完成批次。
	rows := []*ingest.Row{{ExternalID: "x1", GroupKey: "g1"}}
	if _, err := app.AppendRows(ctx, batch.ID, rows); err != nil {
		t.Fatalf("append rows: %v", err)
	}
	if _, err := app.CompleteBatch(ctx, batch.ID); err != nil {
		t.Fatalf("complete batch: %v", err)
	}
	// 重新查询：完成状态必须保持（不得被抹回 open）。
	got, err := app.GetBatch(ctx, batch.ID)
	if err != nil {
		t.Fatalf("get batch: %v", err)
	}
	if got.Status != model.BatchCompleted {
		t.Fatalf("batch status=%s want %s", got.Status, model.BatchCompleted)
	}
	// 收尾后再追加行 → 必须拒绝（状态机错误）。
	lateRows := []*ingest.Row{{ExternalID: "x-late", GroupKey: "g1"}}
	_, err = app.AppendRows(ctx, batch.ID, lateRows)
	if !errors.Is(err, model.ErrStateMachine) {
		t.Fatalf("append after completion: err=%v want %v", err, model.ErrStateMachine)
	}
	// 迟到行不得落库：样本数仍为 1。
	n, err := app.Repos().Samples.CountSamples(ctx, ds.ID)
	if err != nil {
		t.Fatalf("count samples: %v", err)
	}
	if n != 1 {
		t.Fatalf("samples=%d want 1 (迟到行落库，已封存版本被篡改)", n)
	}
}
