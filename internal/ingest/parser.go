// Package ingest 实现样本清单的流式导入：内容哈希幂等、断点续传、行解析。
package ingest

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"

	"task163-datasplit/internal/model"
)

// Row 表示一行原始样本输入（JSON 或 CSV 的规范形态）。
type Row struct {
	ExternalID string            `json:"external_id"` // 必填
	GroupKey   string            `json:"group_key"`   // 可选
	Labels     []string          `json:"labels"`      // 可选
	Features   map[string]string `json:"features"`    // 可选
}

// Valid 校验行的基本合法性。
func (r *Row) Valid() error {
	if strings.TrimSpace(r.ExternalID) == "" {
		return fmt.Errorf("%w: external_id is required", model.ErrInvalid)
	}
	return nil
}

// Canonical 输出行的规范化表示，用于哈希（幂等键）。
// 字段以不可含于字段内的分隔符划分，特征必须写入键与值，
// 否则仅键不同而值不同（如 amount=100 与 amount=999）会得到同一身份。
func (r *Row) Canonical() string {
	labels := append([]string(nil), r.Labels...)
	sort.Strings(labels)
	featKeys := make([]string, 0, len(r.Features))
	for k := range r.Features {
		featKeys = append(featKeys, k)
	}
	sort.Strings(featKeys)
	var b strings.Builder
	b.WriteString(r.ExternalID)
	b.WriteByte('|')
	b.WriteString(r.GroupKey)
	b.WriteByte('|')
	b.WriteString(strings.Join(labels, ","))
	b.WriteByte('|')
	for _, k := range featKeys {
		b.WriteString(k)
		b.WriteByte('=')
		b.WriteString(r.Features[k])
		b.WriteByte(';')
	}
	return b.String()
}

// ParseJSONLines 从 JSONL 流中解析样本行，逐行回调。
// 返回解析成功的行数与是否遇到格式错误。
func ParseJSONLines(r io.Reader, fn func(*Row) error) (int, error) {
	dec := json.NewDecoder(r)
	count := 0
	for {
		var row Row
		err := dec.Decode(&row)
		if err == io.EOF {
			break
		}
		if err != nil {
			return count, fmt.Errorf("%w: invalid json line: %v", model.ErrInvalid, err)
		}
		if err := row.Valid(); err != nil {
			return count, err
		}
		if err := fn(&row); err != nil {
			return count, err
		}
		count++
	}
	return count, nil
}

// ParseCSV 从 CSV 流解析样本行（首行为表头）。
// 表头列：external_id, group_key, labels(逗号分隔), 其余列为特征键值。
func ParseCSV(r io.Reader, fn func(*Row) error) (int, error) {
	reader := csv.NewReader(r)
	header, err := reader.Read()
	if err != nil {
		return 0, fmt.Errorf("%w: csv header: %v", model.ErrInvalid, err)
	}
	colIndex := make(map[string]int, len(header))
	for i, h := range header {
		colIndex[strings.TrimSpace(h)] = i
	}
	count := 0
	for {
		rec, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return count, fmt.Errorf("%w: csv row: %v", model.ErrInvalid, err)
		}
		row := Row{Features: map[string]string{}}
		if i, ok := colIndex["external_id"]; ok && i < len(rec) {
			row.ExternalID = strings.TrimSpace(rec[i])
		}
		if i, ok := colIndex["group_key"]; ok && i < len(rec) {
			row.GroupKey = strings.TrimSpace(rec[i])
		}
		if i, ok := colIndex["labels"]; ok && i < len(rec) {
			labels := strings.TrimSpace(rec[i])
			if labels != "" {
				row.Labels = splitLabels(labels)
			}
		}
		for name, i := range colIndex {
			switch name {
			case "external_id", "group_key", "labels":
				continue
			}
			if i < len(rec) {
				row.Features[name] = rec[i]
			}
		}
		if err := row.Valid(); err != nil {
			return count, err
		}
		if err := fn(&row); err != nil {
			return count, err
		}
		count++
	}
	return count, nil
}

// splitLabels 拆分逗号分隔的标签，忽略空片段。
func splitLabels(s string) []string {
	parts := strings.Split(s, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

// Chunk 表示一批待写入的行（断点续传的最小单元）。
type Chunk struct {
	StartOffset int64
	Rows        []*Row
}

// Chunkize 将原始行列表切成固定大小的块，用于分页写入与断点续传。
// 已处理的 offset 之前的块会被跳过。
func Chunkize(rows []*Row, chunkSize int, fromOffset int64) []*Chunk {
	if chunkSize <= 0 {
		chunkSize = 500
	}
	out := make([]*Chunk, 0)
	for i := 0; i < len(rows); i += chunkSize {
		end := i + chunkSize
		if end > len(rows) {
			end = len(rows)
		}
		off := int64(i)
		if off < fromOffset {
			continue // 断点之前已确认落库
		}
		out = append(out, &Chunk{
			StartOffset: off,
			Rows:        rows[i:end],
		})
	}
	return out
}
