package service

import (
	"context"
	"testing"

	"task163-datasplit/internal/ingest"
	"task163-datasplit/internal/model"
	"task163-datasplit/internal/store"
)

func TestBug04_GroupedSamplesStayTogetherInPublishedTrial(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open("")
	if err != nil { t.Fatal(err) }
	defer st.Close()
	app := New(store.NewRepositories(st))
	ds, err := app.CreateDataset(ctx, "grouped", "")
	if err != nil { t.Fatal(err) }
	b, err := app.CreateBatch(ctx, ds.ID, "groups")
	if err != nil { t.Fatal(err) }
	rows := make([]*ingest.Row, 0, 18)
	for i := 0; i < 18; i++ {
		group := "g" + string(rune('A'+i))
		if i < 2 { group = "account-17" }
		rows = append(rows, &ingest.Row{ExternalID: "sample-" + string(rune('a'+i)), GroupKey: group, Labels: []string{"risk"}})
	}
	if _, err := app.AppendRows(ctx, b.ID, rows); err != nil { t.Fatal(err) }
	if _, err := app.CompleteBatch(ctx, b.ID); err != nil { t.Fatal(err) }
	p, err := app.CreatePolicy(ctx, &model.SplitPolicy{DatasetID: ds.ID, Name: "group-safe", TrainRatio: .5, ValRatio: .25, TestRatio: .25, GroupKey: "group", Seed: 2, MinPerSplit: 0, MaxBiasTolerance: 1})
	if err != nil { t.Fatal(err) }
	trial, err := app.RunTrial(ctx, p.ID)
	if err != nil { t.Fatal(err) }
	detail, err := app.GetTrial(ctx, trial.ID)
	if err != nil { t.Fatal(err) }
	var split string
	for _, a := range detail.Allocations {
		if a.GroupKey != "account-17" { continue }
		if split == "" { split = a.Split; continue }
		if a.Split != split { t.Fatalf("group account-17 was split across %s and %s", split, a.Split) }
	}
	if split == "" { t.Fatal("group account-17 missing from trial allocations") }
}
