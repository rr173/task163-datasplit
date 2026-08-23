package service

import (
	"context"
	"testing"

	"task163-datasplit/internal/label"
	"task163-datasplit/internal/store"
)

func TestBug09_PersistedLabelHierarchyKeepsParents(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open("")
	if err != nil { t.Fatal(err) }
	defer st.Close()
	app := New(store.NewRepositories(st))
	ds, err := app.CreateDataset(ctx, "labels", "")
	if err != nil { t.Fatal(err) }
	h, err := app.SetLabelHierarchy(ctx, ds.ID, []label.NodeInput{{Name: "risk"}, {Parent: "risk", Name: "high"}, {Parent: "risk", Name: "low"}})
	if err != nil { t.Fatal(err) }
	parents := map[string]int64{}
	for _, n := range h.Nodes { parents[n.Name] = n.ParentID }
	if parents["risk"] != 0 || parents["high"] == 0 || parents["low"] == 0 { t.Fatalf("hierarchy parent links were lost: %#v", parents) }
}
