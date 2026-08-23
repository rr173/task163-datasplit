package service

import (
	"context"
	"testing"

	"task163-datasplit/internal/ingest"
	"task163-datasplit/internal/model"
	"task163-datasplit/internal/store"
)

func TestBug06_ExternalIdentitySurvivesIndexesAndAllocations(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open("")
	if err != nil { t.Fatal(err) }
	defer st.Close()
	app := New(store.NewRepositories(st))
	ds, _ := app.CreateDataset(ctx, "identity", "")
	b, _ := app.CreateBatch(ctx, ds.ID, "identity")
	rows := []*ingest.Row{{ExternalID: "case-a", GroupKey: "account-7", Labels: []string{"risk"}}, {ExternalID: "case-b", GroupKey: "account-7", Labels: []string{"risk"}}, {ExternalID: "case-c", GroupKey: "account-8", Labels: []string{"risk"}}}
	if _, err := app.AppendRows(ctx, b.ID, rows); err != nil { t.Fatal(err) }
	if _, err := app.CompleteBatch(ctx, b.ID); err != nil { t.Fatal(err) }
	index, err := app.Repos().Samples.SampleIDMap(ctx, ds.ID)
	if err != nil { t.Fatal(err) }
	if len(index) != 3 || index["case-a"] == 0 || index["case-b"] == 0 { t.Fatalf("sample index lost external identities: %#v", index) }
	p, err := app.CreatePolicy(ctx, &model.SplitPolicy{DatasetID: ds.ID, Name: "identity", TrainRatio: 1, Seed: 6, MinPerSplit: 0, MaxBiasTolerance: 1})
	if err != nil { t.Fatal(err) }
	trial, err := app.RunTrial(ctx, p.ID)
	if err != nil { t.Fatal(err) }
	detail, err := app.GetTrial(ctx, trial.ID)
	if err != nil { t.Fatal(err) }
	seen := map[string]bool{}
	for _, a := range detail.Allocations { seen[a.ExternalID] = true }
	if !seen["case-a"] || !seen["case-b"] || !seen["case-c"] { t.Fatalf("allocation snapshot lost external identities: %#v", seen) }
}
