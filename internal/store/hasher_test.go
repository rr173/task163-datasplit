package store

import "testing"

// TestHashLinesDistinguishesRowBoundary 行边界不同必须得到不同摘要。
// 旧实现把各行直接拼接，没有行边界，导致 ["a|","b"] 与 ["a","|b"]、
// ["ab",""] 与 ["a","b"] 摘要相同，批次幂等判重会把内容不同的批次误当同一份。
func TestHashLinesDistinguishesRowBoundary(t *testing.T) {
	cases := []struct {
		name string
		a    []string
		b    []string
	}{
		{"pipe-split", []string{"a|", "b"}, []string{"a", "|b"}},
		{"single-vs-split", []string{"ab", ""}, []string{"a", "b"}},
		{"empty-tail-collapse", []string{"ab"}, []string{"a", "b"}},
		{"order-equal-must-pass", []string{"a", "b"}, []string{"a", "b"}},
	}
	for _, c := range cases {
		ha := HashLines(c.a)
		hb := HashLines(c.b)
		// 同输入必须稳定相等；不同边界必须区分。
		if c.name == "order-equal-must-pass" {
			if ha != hb {
				t.Fatalf("%s: equal input must hash equal: %s vs %s", c.name, ha, hb)
			}
			continue
		}
		if ha == hb {
			t.Fatalf("%s: distinct row boundaries must hash distinctly:\n%v vs %v", c.name, c.a, c.b)
		}
	}
}

// TestHashLinesStable 相同输入（相同顺序）必须得到稳定摘要。
// 注意：HashLines 本身对顺序敏感（编码保留行边界信息）；
// 批次幂等的“乱序重放相等”由 ingest.ContentHash 在调用前排序保证，
// 见 internal/ingest 的 TestContentHashStable。
func TestHashLinesStable(t *testing.T) {
	rows := []string{"a|x", "b|y", "c|z"}
	if HashLines(rows) != HashLines([]string{"a|x", "b|y", "c|z"}) {
		t.Fatal("HashLines must be stable for identical input")
	}
	// 行集合不同（缺一行）必须区分
	if HashLines(rows) == HashLines([]string{"a|x", "b|y"}) {
		t.Fatal("HashLines must distinguish different line sets")
	}
}

// TestHashStringStable 单串摘要稳定。
func TestHashStringStable(t *testing.T) {
	if HashString("abc") != HashString("abc") {
		t.Fatal("HashString not stable")
	}
	if HashString("abc") == HashString("abd") {
		t.Fatal("HashString must distinguish strings")
	}
}
