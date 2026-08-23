package service

import (
	"context"
	"task163-datasplit/internal/ingest"
	"task163-datasplit/internal/store"
	"testing"
)

func TestBug02_ResumeCursorMatchesCommittedRows(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open("")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	app := New(store.NewRepositories(st))
	ds, err := app.CreateDataset(ctx, "cursor", "")
	if err != nil {
		t.Fatal(err)
	}
	b, err := app.CreateBatch(ctx, ds.ID, "part")
	if err != nil {
		t.Fatal(err)
	}
	result, err := app.AppendRows(ctx, b.ID, []*ingest.Row{{ExternalID: "a"}, {ExternalID: "b"}, {ExternalID: "c"}})
	if err != nil {
		t.Fatal(err)
	}
	if result.Offset != 3 {
		t.Errorf("append offset=%d want 3", result.Offset)
	}
	var stored int
	if err := app.Repos().Store.DB().QueryRowContext(ctx, "SELECT offset_n FROM import_batches WHERE id=?", b.ID).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored != 3 {
		t.Errorf("stored offset=%d want 3", stored)
	}
	got, err := app.GetBatch(ctx, b.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Offset != 3 {
		t.Errorf("reported offset=%d want 3", got.Offset)
	}
}
