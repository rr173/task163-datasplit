package service

import (
	"testing"

	"task163-datasplit/internal/ingest"
	"task163-datasplit/internal/model"
	"task163-datasplit/internal/store"
)

func TestBug07_ContentIdentityIncludesValuesAndBoundaries(t *testing.T) {
	r1 := &ingest.Row{ExternalID: "same", Features: map[string]string{"status": "open"}}
	r2 := &ingest.Row{ExternalID: "same", Features: map[string]string{"status": "closed"}}
	if r1.Canonical() == r2.Canonical() { t.Fatal("row canonical identity ignored feature value") }
	s1 := &model.Sample{ExternalID: "same", Features: map[string]string{"status": "open"}}
	s2 := &model.Sample{ExternalID: "same", Features: map[string]string{"status": "closed"}}
	if s1.Canonical() == s2.Canonical() { t.Fatal("stored sample canonical identity ignored feature value") }
	if store.HashLines([]string{"a", "bc"}) == store.HashLines([]string{"ab", "c"}) { t.Fatal("multi-row hash merged distinct content boundaries") }
}
