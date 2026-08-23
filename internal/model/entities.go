package model

import (
	"encoding/json"
	"sort"
	"strings"
	"time"
)

// TimeNow 返回当前 UTC 时间，统一时间源，便于测试替换。
var TimeNow = func() time.Time { return time.Now().UTC() }

// NowStr 返回当前 UTC RFC3339 时间字符串。
func NowStr() string { return TimeNow().Format(time.RFC3339) }

// Dataset 表示一个待切分的数据集。
// 数据集聚合导入批次与样本，只有处于 active 状态的数据集才能发起试算。
type Dataset struct {
	ID          int64     `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	Status      string    `json:"status"` // active | archived
	CreatedAt   string    `json:"created_at"`
	UpdatedAt   string    `json:"updated_at"`
	SampleCount int64     `json:"sample_count"`
}

// Dataset 状态常量。
const (
	DatasetActive   = "active"
	DatasetArchived = "archived"
)

// ValidStatus 校验数据集状态。
func (d *Dataset) ValidStatus() bool {
	return d.Status == DatasetActive || d.Status == DatasetArchived
}

// ImportBatch 表示一次样本清单导入批次。
// 批次保存内容哈希（幂等判重）、已接收行数（断点游标）与状态机。
// 超大批次可在服务重启后通过 Resume 继续，无需从头重传。
type ImportBatch struct {
	ID          int64     `json:"id"`
	DatasetID   int64     `json:"dataset_id"`
	Source      string    `json:"source"` // 来源说明，如文件名/服务名
	Status      string    `json:"status"` // open | completed | discarded
	ContentHash string    `json:"content_hash"`
	RowCount    int64     `json:"row_count"`
	Offset      int64     `json:"offset"` // 断点游标：已成功落库的行数
	CreatedAt   string    `json:"created_at"`
	CompletedAt string    `json:"completed_at"`
}

// 批次状态常量。
const (
	BatchOpen      = "open"
	BatchCompleted = "completed"
	BatchDiscarded = "discarded"
)

// ValidBatchStatus 校验批次状态。
func (b *ImportBatch) ValidBatchStatus() bool {
	switch b.Status {
	case BatchOpen, BatchCompleted, BatchDiscarded:
		return true
	}
	return false
}

// Sample 表示数据集中的单个样本记录。
// ExternalID 是业务侧唯一标识（幂等键），GroupKey 用于分组约束，
// Labels 是该样本携带的标签集合，Features 为任意结构化特征（JSON 序列化）。
type Sample struct {
	ID         int64             `json:"id"`
	DatasetID  int64             `json:"dataset_id"`
	BatchID    int64             `json:"batch_id"`
	ExternalID string            `json:"external_id"`
	GroupKey   string            `json:"group_key"`
	Labels     []string          `json:"labels"`
	Features   map[string]string `json:"features"`
	RowHash    string            `json:"row_hash"` // 行内容哈希
	CreatedAt  string            `json:"created_at"`
}

// Key 返回样本的全局标识（数据集内唯一）。
func (s *Sample) Key() string {
	return s.ExternalID
}

// Canonical 序列化样本的可规范化内容（不含 ID/时间戳），用于计算行哈希。
func (s *Sample) Canonical() string {
	labels := append([]string(nil), s.Labels...)
	sort.Strings(labels)
	featKeys := make([]string, 0, len(s.Features))
	for k := range s.Features {
		featKeys = append(featKeys, k)
	}
	sort.Strings(featKeys)
	var b strings.Builder
	b.WriteString(s.ExternalID)
	b.WriteByte('|')
	b.WriteString(s.GroupKey)
	b.WriteByte('|')
	b.WriteString(strings.Join(labels, ","))
	b.WriteByte('|')
	for _, k := range featKeys {
		b.WriteString(k)
		b.WriteByte('=')
		b.WriteString(s.Features[k])
		b.WriteByte(';')
	}
	return b.String()
}

// LabelNode 表示标签层级树中的一个节点。
type LabelNode struct {
	ID        int64  `json:"id"`
	DatasetID int64  `json:"dataset_id"`
	ParentID  int64  `json:"parent_id,omitempty"` // 0 表示根
	Name      string `json:"name"`
	Path      string `json:"path"` // 全路径，如 /root/leaf
	Level     int    `json:"level"`
}

// LabelHierarchy 表示整个数据集的标签层级树。
type LabelHierarchy struct {
	DatasetID int64        `json:"dataset_id"`
	Nodes     []*LabelNode `json:"nodes"`
	BuiltAt   string       `json:"built_at"`
}

// SplitPolicy 表示一次切分策略，版本化：每次更新都会生成新版本。
// 试算与发布都绑定策略版本，保证可复现。
type SplitPolicy struct {
	ID               int64   `json:"id"`
	DatasetID        int64   `json:"dataset_id"`
	Name             string  `json:"name"`
	Version          int     `json:"version"`
	TrainRatio       float64 `json:"train_ratio"`
	ValRatio         float64 `json:"val_ratio"`
	TestRatio        float64 `json:"test_ratio"`
	GroupKey         string  `json:"group_key"`          // 分组字段，空表示按样本自身分组
	StratifyLabel    string  `json:"stratify_label"`     // 分层标签，空表示不分层
	Seed             int64   `json:"seed"`               // 随机种子，保证可复现
	MinPerSplit      int     `json:"min_per_split"`      // 每个集合最小样本数
	MaxBiasTolerance float64 `json:"max_bias_tolerance"` // 类别偏差容忍度
	Status           string  `json:"status"`             // draft | active | retired
	CreatedAt        string  `json:"created_at"`
	UpdatedAt        string  `json:"updated_at"`
}

// 策略状态常量。
const (
	PolicyDraft   = "draft"
	PolicyActive  = "active"
	PolicyRetired = "retired"
)

// RatiosValid 校验切分比例之和近似为 1 且各项非负。
func (p *SplitPolicy) RatiosValid() bool {
	sum := p.TrainRatio + p.ValRatio + p.TestRatio
	return p.TrainRatio >= 0 && p.ValRatio >= 0 && p.TestRatio >= 0 &&
		sum > 0.99 && sum < 1.01
}

// Splits 返回该策略启用的集合名称列表（按 train/val/test 顺序）。
// 仅当对应比例 > 0 时该集合才启用；合法策略至少启用一个集合（见 ValidatePolicy）。
// PolicyHash 依赖此列表判定策略是否有可切分内容，空列表会导致快照哈希为空。
func (p *SplitPolicy) Splits() []string {
	var out []string
	if p.TrainRatio > 0 {
		out = append(out, "train")
	}
	if p.ValRatio > 0 {
		out = append(out, "val")
	}
	if p.TestRatio > 0 {
		out = append(out, "test")
	}
	return out
}

// Trial 表示一次策略试算：策略 × 数据集快照 → 样本分配 + 审计发现。
type Trial struct {
	ID          int64  `json:"id"`
	PolicyID    int64  `json:"policy_id"`
	PolicyVer   int    `json:"policy_version"`
	DatasetID   int64  `json:"dataset_id"`
	Status      string `json:"status"` // running | audited | approved | rejected
	InputHash   string `json:"input_hash"` // 数据集+策略的规范化哈希
	CreatedAt   string `json:"created_at"`
	CompletedAt string `json:"completed_at"`
	ApprovedAt  string `json:"approved_at"`
	ApprovedBy  string `json:"approved_by"`
	Remark      string `json:"remark"`
}

// 试算状态常量。
const (
	TrialRunning  = "running"
	TrialAudited  = "audited"
	TrialApproved = "approved"
	TrialRejected = "rejected"
)

// ValidTrialStatus 校验试算状态。
func (t *Trial) ValidTrialStatus() bool {
	switch t.Status {
	case TrialRunning, TrialAudited, TrialApproved, TrialRejected:
		return true
	}
	return false
}

// Allocation 表示一次试算中单个样本被分配到的集合。
type Allocation struct {
	TrialID   int64  `json:"trial_id"`
	SampleID  int64  `json:"sample_id"`
	ExternalID string `json:"external_id"`
	GroupKey  string `json:"group_key"`
	Split     string `json:"split"` // train | val | test
	Label     string `json:"label"` // 分层标签（若策略指定）
}

// Severity 审计发现严重度。
type Severity string

// 严重度常量。
const (
	SevInfo  Severity = "info"
	SevWarn  Severity = "warning"
	SevError Severity = "error"
)

// AuditFinding 表示审计发现：泄漏、类别偏差、分组约束违规等。
type AuditFinding struct {
	ID         int64    `json:"id"`
	TrialID    int64    `json:"trial_id"`
	Type       string   `json:"type"` // leak | class_bias | group_constraint | coverage
	Severity   Severity `json:"severity"`
	Message    string   `json:"message"`
	Details    string   `json:"details"`
	CreatedAt  string   `json:"created_at"`
}

// 审计发现类型常量。
const (
	FindingLeak      = "leak"
	FindingClassBias = "class_bias"
	FindingGroup     = "group_constraint"
	FindingCoverage  = "coverage"
)

// PublishedSplit 表示一次已发布的不可变切分。
// 发布时固化了数据集快照哈希、策略版本与分配清单快照，
// 之后样本的增删改不会影响已发布版本（快照隔离）。
type PublishedSplit struct {
	ID           int64  `json:"id"`
	DatasetID    int64  `json:"dataset_id"`
	PolicyID     int64  `json:"policy_id"`
	PolicyVer    int    `json:"policy_version"`
	TrialID      int64  `json:"trial_id"`
	Version      int    `json:"version"` // 发布版本号，从 1 递增
	Name         string `json:"name"`
	DatasetHash  string `json:"dataset_hash"` // 数据集快照哈希（全部样本行哈希聚合）
	PolicyHash   string `json:"policy_hash"`
	AuditSummary string `json:"audit_summary"`
	Status       string `json:"status"` // live | superseded | revoked
	CreatedAt    string `json:"created_at"`
	RevokedAt    string `json:"revoked_at"`
	TotalSamples int64  `json:"total_samples"`
	TrainCount   int64  `json:"train_count"`
	ValCount     int64  `json:"val_count"`
	TestCount    int64  `json:"test_count"`
}

// 发布状态常量。
const (
	SplitLive       = "live"
	SplitSuperseded = "superseded"
	SplitRevoked    = "revoked"
)

// SplitEntry 表示已发布切分中的一条分配记录（不可变快照）。
type SplitEntry struct {
	SplitID    int64  `json:"split_id"`
	SampleID   int64  `json:"sample_id"`
	ExternalID string `json:"external_id"`
	GroupKey   string `json:"group_key"`
	Split      string `json:"split"`
	Label      string `json:"label"`
}

// SplitDiff 表示两个发布版本之间的差异摘要。
type SplitDiff struct {
	FromID     int64             `json:"from_id"`
	FromVer    int               `json:"from_version"`
	ToID       int64             `json:"to_id"`
	ToVer      int               `json:"to_version"`
	TotalSamples  int64          `json:"total_samples"`
	Moved      []SplitMove       `json:"moved"`
	Added      int64             `json:"added"`
	Removed    int64             `json:"removed"`
	LabelShift map[string]int64  `json:"label_shift"`
}

// SplitMove 表示一个样本在两个版本之间的移动。
type SplitMove struct {
	ExternalID string `json:"external_id"`
	FromSplit  string `json:"from_split"`
	ToSplit    string `json:"to_split"`
}

// MarshalJSON 提供自定义序列化（保持字段稳定）。
func (f *AuditFinding) MarshalJSON() ([]byte, error) {
	type alias AuditFinding
	return json.Marshal((*alias)(f))
}
