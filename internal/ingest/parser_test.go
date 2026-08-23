package ingest

import (
	"strings"
	"testing"
)

// TestParseJSONLines 解析多行 JSONL。
func TestParseJSONLines(t *testing.T) {
	input := `{"external_id":"a","group_key":"g1","labels":["risk:high"],"features":{"x":"1"}}
{"external_id":"b","group_key":"g1","labels":["risk:low"],"features":{"x":"2"}}
`
	count := 0
	n, err := ParseJSONLines(strings.NewReader(input), func(r *Row) error {
		count++
		if r.ExternalID == "" {
			t.Fatal("external_id empty")
		}
		return nil
	})
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if n != 2 || count != 2 {
		t.Fatalf("count=%d parsed=%d want 2", count, n)
	}
}

// TestParseJSONLinesInvalid 非法 JSON 行应报错。
func TestParseJSONLinesInvalid(t *testing.T) {
	input := `{"external_id":"a"}
not-json
`
	_, err := ParseJSONLines(strings.NewReader(input), func(*Row) error { return nil })
	if err == nil {
		t.Fatal("expected error for invalid json")
	}
}

// TestParseJSONLinesMissingID 缺 external_id 应报错。
func TestParseJSONLinesMissingID(t *testing.T) {
	input := `{"group_key":"g1"}
`
	_, err := ParseJSONLines(strings.NewReader(input), func(*Row) error { return nil })
	if err == nil {
		t.Fatal("expected error for missing external_id")
	}
}

// TestParseCSV 解析 CSV（表头 + 特征列）。
func TestParseCSV(t *testing.T) {
	input := "external_id,group_key,labels,amount,hour\na,g1,\"risk:high,risk:low\",100,9\nb,g2,risk:low,200,10\n"
	got := make([]*Row, 0)
	n, err := ParseCSV(strings.NewReader(input), func(r *Row) error {
		got = append(got, r)
		return nil
	})
	if err != nil {
		t.Fatalf("parse csv: %v", err)
	}
	if n != 2 {
		t.Fatalf("rows=%d want 2", n)
	}
	if got[0].ExternalID != "a" || len(got[0].Labels) != 2 {
		t.Fatalf("row0 wrong: %+v", got[0])
	}
	if got[0].Features["amount"] != "100" || got[0].Features["hour"] != "9" {
		t.Fatalf("row0 features wrong: %+v", got[0].Features)
	}
	if got[1].GroupKey != "g2" {
		t.Fatalf("row1 group wrong: %+v", got[1])
	}
}

// TestCanonical 规范化表示稳定（排序后一致）。
func TestCanonical(t *testing.T) {
	a := &Row{ExternalID: "x", GroupKey: "g", Labels: []string{"b", "a"},
		Features: map[string]string{"k2": "v2", "k1": "v1"}}
	b := &Row{ExternalID: "x", GroupKey: "g", Labels: []string{"a", "b"},
		Features: map[string]string{"k1": "v1", "k2": "v2"}}
	if a.Canonical() != b.Canonical() {
		t.Fatalf("canonical unstable:\n%s\n%s", a.Canonical(), b.Canonical())
	}
	if a.Canonical() != "x|g|a,b|k1=v1;k2=v2;" {
		t.Fatalf("canonical wrong: %s", a.Canonical())
	}
}

// TestContentHashStable 内容哈希与顺序无关（幂等）。
func TestContentHashStable(t *testing.T) {
	r1 := []*Row{{ExternalID: "a"}, {ExternalID: "b"}}
	r2 := []*Row{{ExternalID: "b"}, {ExternalID: "a"}}
	h1 := ContentHash(r1)
	h2 := ContentHash(r2)
	if h1 != h2 {
		t.Fatalf("content hash should be order-independent: %s vs %s", h1, h2)
	}
}

// TestCanonicalDistinguishesFeatureValue 特征值不同必须得到不同的规范化表示。
// 旧实现只写特征键不写值，amount=100 与 amount=999 会坍缩成同一身份。
func TestCanonicalDistinguishesFeatureValue(t *testing.T) {
	base := &Row{ExternalID: "x", GroupKey: "g", Features: map[string]string{"amount": "100"}}
	variant := &Row{ExternalID: "x", GroupKey: "g", Features: map[string]string{"amount": "999"}}
	if base.Canonical() == variant.Canonical() {
		t.Fatalf("canonical must distinguish feature values:\n%s", base.Canonical())
	}
	if !strings.Contains(base.Canonical(), "amount=100") {
		t.Fatalf("canonical must contain feature value: %s", base.Canonical())
	}
}

// TestContentHashDistinguishesFeatureValue 内容身份必须能区分字段值。
// 仅特征值不同的两批行不能得到同一内容哈希（否则幂等判重会把不同数据当同一份）。
func TestContentHashDistinguishesFeatureValue(t *testing.T) {
	r1 := []*Row{{ExternalID: "a", GroupKey: "g", Features: map[string]string{"amount": "100"}}}
	r2 := []*Row{{ExternalID: "a", GroupKey: "g", Features: map[string]string{"amount": "999"}}}
	if ContentHash(r1) == ContentHash(r2) {
		t.Fatal("content hash must distinguish feature values")
	}
}

// TestContentHashDistinguishesRowBoundary 内容身份必须能区分多行边界。
// 旧 HashLines 不分隔行，["a|","b"] 与 ["a","|b"] 拼接后相同 → 误判为同一批次。
func TestContentHashDistinguishesRowBoundary(t *testing.T) {
	r1 := []*Row{{ExternalID: "a|"}, {ExternalID: "b"}}
	r2 := []*Row{{ExternalID: "a"}, {ExternalID: "|b"}}
	if ContentHash(r1) == ContentHash(r2) {
		t.Fatal("content hash must distinguish row boundaries")
	}
	// 行数不同更不能因拼接而坍缩
	if ContentHash([]*Row{{ExternalID: "ab"}}) == ContentHash([]*Row{{ExternalID: "a"}, {ExternalID: "b"}}) {
		t.Fatal("content hash must distinguish single vs split rows")
	}
}

// TestChunkize 断点续传分块。
func TestChunkize(t *testing.T) {
	rows := make([]*Row, 10)
	for i := range rows {
		rows[i] = &Row{ExternalID: string(rune('a' + i))}
	}
	chunks := Chunkize(rows, 3, 0)
	if len(chunks) != 4 {
		t.Fatalf("chunks=%d want 4", len(chunks))
	}
	// 从 offset 6 继续 → 剩余块 [6,7,8] 与 [9]
	chunks2 := Chunkize(rows, 3, 6)
	if len(chunks2) != 2 || chunks2[0].StartOffset != 6 || len(chunks2[0].Rows) != 3 {
		t.Fatalf("resume chunks wrong: %+v", chunks2)
	}
	if chunks2[1].StartOffset != 9 || len(chunks2[1].Rows) != 1 {
		t.Fatalf("resume last chunk wrong: %+v", chunks2[1])
	}
}
