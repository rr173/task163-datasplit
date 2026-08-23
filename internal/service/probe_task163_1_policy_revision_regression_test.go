package service

import (
	"context"
	"testing"

	"task163-datasplit/internal/ingest"
	"task163-datasplit/internal/model"
	"task163-datasplit/internal/store"
)

func TestBug01_PolicyRevisionPropagatesToTrialsAndSnapshots(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open("")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	app := New(store.NewRepositories(st))
	ds, err := app.CreateDataset(ctx, "revision", "")
	if err != nil {
		t.Fatal(err)
	}
	b, err := app.CreateBatch(ctx, ds.ID, "seed.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	rows := make([]*ingest.Row, 0, 12)
	for i := 0; i < 12; i++ {
		rows = append(rows, &ingest.Row{ExternalID: string(rune('a' + i)), GroupKey: string(rune('A' + i)), Labels: []string{"risk"}})
	}
	if _, err := app.AppendRows(ctx, b.ID, rows); err != nil {
		t.Fatal(err)
	}
	if _, err := app.CompleteBatch(ctx, b.ID); err != nil {
		t.Fatal(err)
	}
	p, err := app.CreatePolicy(ctx, &model.SplitPolicy{DatasetID: ds.ID, Name: "versioned", TrainRatio: .8, ValRatio: .1, TestRatio: .1, Seed: 17, MinPerSplit: 0, MaxBiasTolerance: 1})
	if err != nil {
		t.Fatal(err)
	}
	first, err := app.RunTrial(ctx, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	beforeHash, err := app.Repos().Policies.PolicyHash(ctx, p)
	if err != nil {
		t.Fatal(err)
	}
	updated := *p
	p, err = app.UpdatePolicy(ctx, p.ID, &updated)
	if err != nil {
		t.Fatal(err)
	}
	if p.Version != 2 {
		t.Errorf("updated policy version=%d, want 2", p.Version)
	}
	afterHash, err := app.Repos().Policies.PolicyHash(ctx, p)
	if err != nil {
		t.Fatal(err)
	}
	if beforeHash == afterHash {
		t.Error("policy hash did not change with policy revision")
	}
	second, err := app.RunTrial(ctx, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if first.InputHash == second.InputHash {
		t.Error("trial input hash did not change with policy revision")
	}
	if second.PolicyVer != p.Version {
		t.Errorf("trial policy version=%d, want %d", second.PolicyVer, p.Version)
	}
}
