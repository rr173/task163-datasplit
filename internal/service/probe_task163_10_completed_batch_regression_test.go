package service

import (
	"context"
	"testing"

	"task163-datasplit/internal/ingest"
	"task163-datasplit/internal/model"
	"task163-datasplit/internal/store"
)

func TestBug10_CompletedBatchRejectsFurtherRows(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open("")
	if err != nil { t.Fatal(err) }
	defer st.Close()
	app := New(store.NewRepositories(st))
	ds, _ := app.CreateDataset(ctx, "closed-batch", "")
	b, _ := app.CreateBatch(ctx, ds.ID, "closed-batch")
	if _, err := app.AppendRows(ctx, b.ID, []*ingest.Row{{ExternalID: "first"}}); err != nil { t.Fatal(err) }
	if _, err := app.CompleteBatch(ctx, b.ID); err != nil { t.Fatal(err) }
	if _, err := app.AppendRows(ctx, b.ID, []*ingest.Row{{ExternalID: "late"}}); !model.ConflictError(err) { t.Fatalf("completed batch accepted late rows: %v", err) }
	got, err := app.GetBatch(ctx, b.ID)
	if err != nil { t.Fatal(err) }
	if got.Status != model.BatchCompleted || got.RowCount != 1 { t.Fatalf("completed batch state was not preserved: %+v", got) }
}
