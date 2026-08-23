package service

import (
	"context"
	"testing"

	"task163-datasplit/internal/store"
)

func TestBug05_PublishKeepsPolicySnapshotAvailable(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open("")
	if err != nil { t.Fatal(err) }
	defer st.Close()
	app := New(store.NewRepositories(st))
	if err := app.RunDemo(ctx); err != nil { t.Fatalf("demo should publish a split without panicking: %v", err) }
	datasets, err := app.ListDatasets(ctx)
	if err != nil || len(datasets) != 1 { t.Fatalf("datasets=%d err=%v", len(datasets), err) }
	splits, err := app.ListSplits(ctx, datasets[0].ID)
	if err != nil || len(splits) == 0 { t.Fatalf("splits=%d err=%v", len(splits), err) }
	if splits[0].PolicyHash == "" { t.Fatal("published split lost its policy snapshot hash") }
}
