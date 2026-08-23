package service

import (
	"context"
	"task163-datasplit/internal/model"
	"task163-datasplit/internal/store"
	"testing"
)

func TestBug03_PublishedSplitBindsDatasetHash(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open("")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	app := New(store.NewRepositories(st))
	if err := app.RunDemo(ctx); err != nil {
		t.Fatal(err)
	}
	ds, err := app.ListDatasets(ctx)
	if err != nil || len(ds) != 1 {
		t.Fatal(err)
	}
	splits, err := app.ListSplits(ctx, ds[0].ID)
	if err != nil || len(splits) == 0 {
		t.Fatal(err)
	}
	if splits[0].DatasetHash == "" {
		t.Error("published split has empty dataset hash")
	}
	var stored string
	if err := app.Repos().Store.DB().QueryRowContext(ctx, "SELECT dataset_hash FROM published_splits WHERE id=?", splits[0].ID).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored == "" {
		t.Error("stored snapshot hash is empty")
	}
	left, _ := app.CreateDataset(ctx, "left", "")
	right, _ := app.CreateDataset(ctx, "right", "")
	lb, _ := app.CreateBatch(ctx, left.ID, "l")
	rb, _ := app.CreateBatch(ctx, right.ID, "r")
	if _, err := app.Repos().Samples.InsertSample(ctx, &model.Sample{DatasetID: left.ID, BatchID: lb.ID, ExternalID: "left-id", RowHash: "same-row"}); err != nil {
		t.Fatal(err)
	}
	if _, err := app.Repos().Samples.InsertSample(ctx, &model.Sample{DatasetID: right.ID, BatchID: rb.ID, ExternalID: "right-id", RowHash: "same-row"}); err != nil {
		t.Fatal(err)
	}
	h1, err := app.Repos().Samples.DatasetHash(ctx, left.ID)
	if err != nil {
		t.Fatal(err)
	}
	h2, err := app.Repos().Samples.DatasetHash(ctx, right.ID)
	if err != nil {
		t.Fatal(err)
	}
	if h1 == h2 {
		t.Error("dataset hash ignored external sample identity")
	}
}
