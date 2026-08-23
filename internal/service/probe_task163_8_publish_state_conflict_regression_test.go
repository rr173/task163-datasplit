package service

import (
	"context"
	"testing"

	"task163-datasplit/internal/ingest"
	"task163-datasplit/internal/model"
	"task163-datasplit/internal/store"
)

func TestBug08_UnapprovedTrialReportsConflict(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open("")
	if err != nil { t.Fatal(err) }
	defer st.Close()
	app := New(store.NewRepositories(st))
	ds, _ := app.CreateDataset(ctx, "state", "")
	b, _ := app.CreateBatch(ctx, ds.ID, "state")
	rows := make([]*ingest.Row, 0, 12)
	for i := 0; i < 12; i++ { rows = append(rows, &ingest.Row{ExternalID: string(rune('a'+i))}) }
	if _, err := app.AppendRows(ctx, b.ID, rows); err != nil { t.Fatal(err) }
	if _, err := app.CompleteBatch(ctx, b.ID); err != nil { t.Fatal(err) }
	p, err := app.CreatePolicy(ctx, &model.SplitPolicy{DatasetID: ds.ID, Name: "state", TrainRatio: .8, ValRatio: .1, TestRatio: .1, Seed: 8, MinPerSplit: 0, MaxBiasTolerance: 1})
	if err != nil { t.Fatal(err) }
	trial, err := app.RunTrial(ctx, p.ID)
	if err != nil { t.Fatal(err) }
	if _, err := app.PublishSplit(ctx, trial.ID, "too-early"); !model.ConflictError(err) { t.Fatalf("unapproved publish should report a state conflict, got %v", err) }
}
