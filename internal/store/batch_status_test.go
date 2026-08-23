package store

import (
	"context"
	"testing"

	"task163-datasplit/internal/model"
)

// TestCompletedBatchStatusPersistsOnRequery 验证已完成批次在被重新查询时
// 仍保持 completed 状态：GetBatch 不得把 status 抹回 open。
// 否则下游会误以为批次仍可写入，从而篡改已封存的数据集版本。
func TestCompletedBatchStatusPersistsOnRequery(t *testing.T) {
	ctx := context.Background()
	st, err := Open("")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer st.Close()
	repos := NewRepositories(st)

	ds, err := repos.Datasets.CreateDataset(ctx, &model.Dataset{Name: "d-locked"})
	if err != nil {
		t.Fatalf("create dataset: %v", err)
	}
	b, err := repos.Batches.CreateBatch(ctx, &model.ImportBatch{DatasetID: ds.ID, Source: "s1"})
	if err != nil {
		t.Fatalf("create batch: %v", err)
	}
	if err := repos.Batches.AdvanceOffset(ctx, b.ID, 2); err != nil {
		t.Fatalf("advance offset: %v", err)
	}
	if err := repos.Batches.CompleteBatch(ctx, b.ID); err != nil {
		t.Fatalf("complete batch: %v", err)
	}

	// 完成后立即查询：状态必须是 completed，completed_at 非空。
	got, err := repos.Batches.GetBatch(ctx, b.ID)
	if err != nil {
		t.Fatalf("get batch: %v", err)
	}
	if got.Status != model.BatchCompleted {
		t.Fatalf("immediate requery status=%s want %s", got.Status, model.BatchCompleted)
	}
	if got.CompletedAt == "" {
		t.Fatalf("immediate requery completed_at empty")
	}

	// 关闭并重开同一数据库（模拟重启后重新查询）：完成状态必须保持。
	if err := st.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	st2, err := Open(st.DBPathForTest())
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer st2.Close()
	repos2 := NewRepositories(st2)
	reopened, err := repos2.Batches.GetBatch(ctx, b.ID)
	if err != nil {
		t.Fatalf("reopen get batch: %v", err)
	}
	if reopened.Status != model.BatchCompleted {
		t.Fatalf("reopened status=%s want %s (完成状态在重新查询后丢失)",
			reopened.Status, model.BatchCompleted)
	}
	if reopened.CompletedAt == "" {
		t.Fatalf("reopened completed_at empty")
	}

	// 列表查询同样必须保持完成状态。
	list, err := repos2.Batches.ListBatches(ctx, ds.ID)
	if err != nil || len(list) != 1 {
		t.Fatalf("list batches: %v len=%d", err, len(list))
	}
	if list[0].Status != model.BatchCompleted {
		t.Fatalf("list status=%s want %s", list[0].Status, model.BatchCompleted)
	}
}

// TestAdvanceOffsetRejectedForCompletedBatch 验证已完成批次拒绝推进断点游标：
// 收尾后的迟到行不得再落库。
func TestAdvanceOffsetRejectedForCompletedBatch(t *testing.T) {
	ctx := context.Background()
	st, err := Open("")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer st.Close()
	repos := NewRepositories(st)

	ds, err := repos.Datasets.CreateDataset(ctx, &model.Dataset{Name: "d-locked2"})
	if err != nil {
		t.Fatalf("create dataset: %v", err)
	}
	b, err := repos.Batches.CreateBatch(ctx, &model.ImportBatch{DatasetID: ds.ID, Source: "s1"})
	if err != nil {
		t.Fatalf("create batch: %v", err)
	}
	if err := repos.Batches.CompleteBatch(ctx, b.ID); err != nil {
		t.Fatalf("complete batch: %v", err)
	}
	// 已完成批次再推进断点：状态不再是 open，UPDATE 的 WHERE 不命中行 →
	// affected==0 → ErrNotFound。
	if err := repos.Batches.AdvanceOffset(ctx, b.ID, 1); err != model.ErrNotFound {
		t.Fatalf("advance offset on completed batch: err=%v want %v", err, model.ErrNotFound)
	}
}
