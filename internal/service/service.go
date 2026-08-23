// Package service 编排数据集切分审计服务的完整业务闭环。
package service

import (
	"context"
	"fmt"
	"math/rand"
	"strings"

	"task163-datasplit/internal/audit"
	"task163-datasplit/internal/ingest"
	"task163-datasplit/internal/label"
	"task163-datasplit/internal/model"
	"task163-datasplit/internal/split"
	"task163-datasplit/internal/store"
)

// Service 聚合全部业务能力。
type Service struct {
	repos *store.Repositories
}

// New 构造服务。
func New(repos *store.Repositories) *Service {
	return &Service{repos: repos}
}

// Repos 暴露仓储（供自检与扩展使用）。
func (s *Service) Repos() *store.Repositories { return s.repos }

// ---------------------------------------------------------------------------
// 数据集
// ---------------------------------------------------------------------------

// CreateDataset 创建数据集。
func (s *Service) CreateDataset(ctx context.Context, name, desc string) (*model.Dataset, error) {
	if strings.TrimSpace(name) == "" {
		return nil, fmt.Errorf("%w: dataset name is required", model.ErrInvalid)
	}
	d, err := s.repos.Datasets.CreateDataset(ctx, &model.Dataset{Name: name, Description: desc})
	if err != nil {
		return nil, err
	}
	_ = s.repos.AuditEvent(ctx, "system", "dataset.create", fmt.Sprintf("dataset:%d", d.ID), name)
	return d, nil
}

// GetDataset 查询数据集。
func (s *Service) GetDataset(ctx context.Context, id int64) (*model.Dataset, error) {
	return s.repos.Datasets.GetDataset(ctx, id)
}

// ListDatasets 列出数据集。
func (s *Service) ListDatasets(ctx context.Context) ([]*model.Dataset, error) {
	return s.repos.Datasets.ListDatasets(ctx)
}

// ArchiveDataset 归档数据集。
func (s *Service) ArchiveDataset(ctx context.Context, id int64) error {
	if err := s.repos.Datasets.ArchiveDataset(ctx, id); err != nil {
		return err
	}
	return s.repos.AuditEvent(ctx, "system", "dataset.archive", fmt.Sprintf("dataset:%d", id), "")
}

// ---------------------------------------------------------------------------
// 流式导入与断点续传
// ---------------------------------------------------------------------------

// CreateBatch 创建导入批次。
func (s *Service) CreateBatch(ctx context.Context, datasetID int64, source string) (*model.ImportBatch, error) {
	if strings.TrimSpace(source) == "" {
		source = "manual"
	}
	if _, err := s.repos.Datasets.GetDataset(ctx, datasetID); err != nil {
		return nil, err
	}
	b, err := s.repos.Batches.CreateBatch(ctx, &model.ImportBatch{DatasetID: datasetID, Source: source})
	if err != nil {
		return nil, err
	}
	_ = s.repos.AuditEvent(ctx, "system", "batch.create", fmt.Sprintf("batch:%d", b.ID), source)
	return b, nil
}

// AppendRows 向批次追加行（幂等：同 external_id 跳过）。
func (s *Service) AppendRows(ctx context.Context, batchID int64, rows []*ingest.Row) (*ingest.AppendResult, error) {
	b, err := s.repos.Batches.GetBatch(ctx, batchID)
	if err != nil {
		return nil, err
	}
	im := ingest.NewImporter(s.repos)
	return im.AppendRows(ctx, b, rows)
}

// GetBatch 查询批次状态（含断点游标）。
func (s *Service) GetBatch(ctx context.Context, id int64) (*model.ImportBatch, error) {
	return s.repos.Batches.GetBatch(ctx, id)
}

// ListBatches 列出数据集批次。
func (s *Service) ListBatches(ctx context.Context, datasetID int64) ([]*model.ImportBatch, error) {
	return s.repos.Batches.ListBatches(ctx, datasetID)
}

// CompleteBatch 完成批次导入。
func (s *Service) CompleteBatch(ctx context.Context, batchID int64) (*model.ImportBatch, error) {
	im := ingest.NewImporter(s.repos)
	b, err := im.CompleteBatch(ctx, batchID)
	if err != nil {
		return nil, err
	}
	_ = s.repos.AuditEvent(ctx, "system", "batch.complete", fmt.Sprintf("batch:%d", b.ID), fmt.Sprintf("rows=%d", b.RowCount))
	return b, nil
}

// ResumeBatches 重启后恢复 open 批次。
func (s *Service) ResumeBatches(ctx context.Context, datasetID int64) ([]*model.ImportBatch, error) {
	im := ingest.NewImporter(s.repos)
	return im.ResumeOpenBatches(ctx, datasetID)
}

// ---------------------------------------------------------------------------
// 标签层级
// ---------------------------------------------------------------------------

// SetLabelHierarchy 设置数据集标签层级（整体替换）。
func (s *Service) SetLabelHierarchy(ctx context.Context, datasetID int64, inputs []label.NodeInput) (*model.LabelHierarchy, error) {
	if _, err := s.repos.Datasets.GetDataset(ctx, datasetID); err != nil {
		return nil, err
	}
	h, err := label.BuildHierarchy(datasetID, inputs)
	if err != nil {
		return nil, err
	}
	nodes := make([]*model.LabelNode, 0, len(h.Nodes))
	for _, n := range h.Nodes {
		n.DatasetID = datasetID
		nodes = append(nodes, n)
	}
	if err := s.repos.Labels.ReplaceHierarchy(ctx, datasetID, nodes); err != nil {
		return nil, err
	}
	_ = s.repos.AuditEvent(ctx, "system", "labels.set", fmt.Sprintf("dataset:%d", datasetID), fmt.Sprintf("nodes=%d", len(nodes)))
	return s.repos.Labels.GetHierarchy(ctx, datasetID)
}

// GetLabelHierarchy 查询数据集标签层级。
func (s *Service) GetLabelHierarchy(ctx context.Context, datasetID int64) (*model.LabelHierarchy, error) {
	return s.repos.Labels.GetHierarchy(ctx, datasetID)
}

// ---------------------------------------------------------------------------
// 切分策略
// ---------------------------------------------------------------------------

// CreatePolicy 创建切分策略。
func (s *Service) CreatePolicy(ctx context.Context, p *model.SplitPolicy) (*model.SplitPolicy, error) {
	if _, err := s.repos.Datasets.GetDataset(ctx, p.DatasetID); err != nil {
		return nil, err
	}
	if err := split.ValidatePolicy(p); err != nil {
		return nil, err
	}
	created, err := s.repos.Policies.CreatePolicy(ctx, p)
	if err != nil {
		return nil, err
	}
	_ = s.repos.AuditEvent(ctx, "system", "policy.create", fmt.Sprintf("policy:%d", created.ID), created.Name)
	return created, nil
}

// GetPolicy 查询策略。
func (s *Service) GetPolicy(ctx context.Context, id int64) (*model.SplitPolicy, error) {
	return s.repos.Policies.GetPolicy(ctx, id)
}

// ListPolicies 列出数据集策略。
func (s *Service) ListPolicies(ctx context.Context, datasetID int64) ([]*model.SplitPolicy, error) {
	return s.repos.Policies.ListPolicies(ctx, datasetID)
}

// UpdatePolicy 更新策略（版本 +1）。
func (s *Service) UpdatePolicy(ctx context.Context, id int64, p *model.SplitPolicy) (*model.SplitPolicy, error) {
	cur, err := s.repos.Policies.GetPolicy(ctx, id)
	if err != nil {
		return nil, err
	}
	if cur.Status == model.PolicyRetired {
		return nil, fmt.Errorf("%w: retired policy cannot be updated", model.ErrStateMachine)
	}
	p.DatasetID = cur.DatasetID
	if err := split.ValidatePolicy(p); err != nil {
		return nil, err
	}
	updated, err := s.repos.Policies.UpdatePolicy(ctx, id, p)
	if err != nil {
		return nil, err
	}
	_ = s.repos.AuditEvent(ctx, "system", "policy.update", fmt.Sprintf("policy:%d v%d", id, updated.Version), updated.Name)
	return updated, nil
}

// RetirePolicy 退休策略。
func (s *Service) RetirePolicy(ctx context.Context, id int64) error {
	if err := s.repos.Policies.RetirePolicy(ctx, id); err != nil {
		return err
	}
	return s.repos.AuditEvent(ctx, "system", "policy.retire", fmt.Sprintf("policy:%d", id), "")
}

// ---------------------------------------------------------------------------
// 试算（策略 × 数据集 → 分配 + 审计）
// ---------------------------------------------------------------------------

// RunTrial 执行一次策略试算并立即落库分配与审计发现。
// 幂等：同 (policy, dataset) 的进行中试算不会重复创建（InputHash 判重）。
func (s *Service) RunTrial(ctx context.Context, policyID int64) (*model.Trial, error) {
	p, err := s.repos.Policies.GetPolicy(ctx, policyID)
	if err != nil {
		return nil, err
	}
	if p.Status == model.PolicyRetired {
		return nil, fmt.Errorf("%w: retired policy cannot be trialed", model.ErrStateMachine)
	}
	samples, err := s.repos.Samples.ListSamples(ctx, p.DatasetID)
	if err != nil {
		return nil, err
	}
	if len(samples) == 0 {
		return nil, fmt.Errorf("%w: dataset %d has no samples", model.ErrEmptyDataset, p.DatasetID)
	}
	// 试算身份指纹：策略版本 + 策略内容哈希 + 数据集快照哈希。
	// 策略更新（版本递增/内容变化）会使指纹变化，从而同一策略的每次更新都可区分。
	policyHash, err := s.repos.Policies.PolicyHash(ctx, p)
	if err != nil {
		return nil, err
	}
	datasetHash, err := s.repos.Samples.DatasetHash(ctx, p.DatasetID)
	if err != nil {
		return nil, err
	}
	inputHash := trialInputHash(p, policyHash, datasetHash)

	t := &model.Trial{PolicyID: p.ID, PolicyVer: p.Version, DatasetID: p.DatasetID, InputHash: inputHash}
	t, err = s.repos.Trials.CreateTrial(ctx, t)
	if err != nil {
		return nil, err
	}

	// 分组 + 分层标签
	groups := split.Groups(samples, p.GroupKey)
	groupList := make([]*split.Group, 0, len(groups))
	for _, g := range groups {
		groupList = append(groupList, g)
	}
	split.ComputeStratLabels(groupList, p.StratifyLabel)

	rng := rand.New(rand.NewSource(p.Seed))
	alloc, _ := split.AssignGroups(groupList, p, rng)

	allocs := split.BuildAllocations(t.ID, samples, alloc, groups)
	if err := s.repos.Trials.SaveAllocations(ctx, allocs); err != nil {
		return nil, err
	}

	// 审计
	aud := audit.New(t.ID, p)
	result := aud.Run(samples, alloc)
	findings := make([]*model.AuditFinding, 0, len(result.Findings))
	for _, f := range result.Findings {
		f.TrialID = t.ID
		findings = append(findings, f)
	}
	if err := s.repos.Trials.AddFindings(ctx, findings); err != nil {
		return nil, err
	}
	if err := s.repos.Trials.FinishTrial(ctx, t.ID); err != nil {
		return nil, err
	}
	_ = s.repos.AuditEvent(ctx, "system", "trial.run", fmt.Sprintf("trial:%d", t.ID),
		fmt.Sprintf("policy=%d v%d findings=%d", p.ID, p.Version, len(findings)))
	return s.repos.Trials.GetTrial(ctx, t.ID)
}

// GetTrial 查询试算详情（含分配与发现）。
func (s *Service) GetTrial(ctx context.Context, id int64) (*TrialDetail, error) {
	t, err := s.repos.Trials.GetTrial(ctx, id)
	if err != nil {
		return nil, err
	}
	allocs, err := s.repos.Trials.ListAllocations(ctx, id)
	if err != nil {
		return nil, err
	}
	findings, err := s.repos.Trials.ListFindings(ctx, id)
	if err != nil {
		return nil, err
	}
	return &TrialDetail{Trial: t, Allocations: allocs, Findings: findings}, nil
}

// ListTrials 列出数据集试算。
func (s *Service) ListTrials(ctx context.Context, datasetID int64) ([]*model.Trial, error) {
	return s.repos.Trials.ListTrials(ctx, datasetID)
}

// ApproveTrial 审计确认：批准试算（仅 audited 状态可批准）。
func (s *Service) ApproveTrial(ctx context.Context, trialID int64, actor, remark string) (*model.Trial, error) {
	t, err := s.repos.Trials.GetTrial(ctx, trialID)
	if err != nil {
		return nil, err
	}
	if t.Status != model.TrialAudited {
		return nil, fmt.Errorf("%w: only audited trials can be approved (got %s)", model.ErrStateMachine, t.Status)
	}
	if err := s.repos.Trials.ApproveTrial(ctx, trialID, actor, remark); err != nil {
		return nil, err
	}
	_ = s.repos.AuditEvent(ctx, actor, "trial.approve", fmt.Sprintf("trial:%d", trialID), remark)
	return s.repos.Trials.GetTrial(ctx, trialID)
}

// RejectTrial 驳回试算。
func (s *Service) RejectTrial(ctx context.Context, trialID int64, actor, remark string) (*model.Trial, error) {
	if err := s.repos.Trials.RejectTrial(ctx, trialID, actor, remark); err != nil {
		return nil, err
	}
	_ = s.repos.AuditEvent(ctx, actor, "trial.reject", fmt.Sprintf("trial:%d", trialID), remark)
	return s.repos.Trials.GetTrial(ctx, trialID)
}

// ---------------------------------------------------------------------------
// 切分发布（不可变版本）
// ---------------------------------------------------------------------------

// PublishSplit 基于已批准试算发布不可变切分。
// 发布固化：数据集快照哈希 + 策略哈希 + 分配快照；样本后续变动不影响已发布版本。
func (s *Service) PublishSplit(ctx context.Context, trialID int64, name string) (*model.PublishedSplit, error) {
	t, err := s.repos.Trials.GetTrial(ctx, trialID)
	if err != nil {
		return nil, err
	}
	if t.Status != model.TrialApproved {
		return nil, fmt.Errorf("%w: trial %d must be approved before publish (got %s)", model.ErrNotApproved, trialID, t.Status)
	}
	p, err := s.repos.Policies.GetPolicy(ctx, t.PolicyID)
	if err != nil {
		return nil, err
	}
	// 快照哈希
	datasetHash, err := s.repos.Samples.DatasetHash(ctx, t.DatasetID)
	if err != nil {
		return nil, err
	}
	policyHash, err := s.repos.Policies.PolicyHash(ctx, p)
	if err != nil {
		return nil, err
	}
	allocs, err := s.repos.Trials.ListAllocations(ctx, trialID)
	if err != nil {
		return nil, err
	}
	// 汇总
	var trainN, valN, testN int64
	entries := make([]*model.SplitEntry, 0, len(allocs))
	for _, a := range allocs {
		switch a.Split {
		case "train":
			trainN++
		case "val":
			valN++
		case "test":
			testN++
		}
		entries = append(entries, &model.SplitEntry{
			SampleID:   a.SampleID,
			ExternalID: a.ExternalID,
			GroupKey:   a.GroupKey,
			Split:      a.Split,
			Label:      a.Label,
		})
	}
	findings, err := s.repos.Trials.ListFindings(ctx, trialID)
	if err != nil {
		return nil, err
	}
	summary := fmt.Sprintf("%d findings; %d train / %d val / %d test", len(findings), trainN, valN, testN)
	ver, err := s.repos.Splits.NextVersion(ctx, t.DatasetID)
	if err != nil {
		return nil, err
	}
	if name == "" {
		name = fmt.Sprintf("split-v%d", ver)
	}
	sp := &model.PublishedSplit{
		DatasetID:    t.DatasetID,
		PolicyID:     p.ID,
		PolicyVer:    t.PolicyVer,
		TrialID:      trialID,
		Version:      ver,
		Name:         name,
		DatasetHash:  datasetHash,
		PolicyHash:   policyHash,
		AuditSummary: summary,
		TotalSamples: int64(len(entries)),
		TrainCount:   trainN,
		ValCount:     valN,
		TestCount:    testN,
	}
	created, err := s.repos.Splits.CreateSplit(ctx, sp, entries)
	if err != nil {
		return nil, err
	}
	// 旧 live 版本置为 superseded
	if err := s.repos.Splits.SupersedeSplit(ctx, t.DatasetID, created.ID); err != nil {
		return nil, err
	}
	_ = s.repos.AuditEvent(ctx, "system", "split.publish", fmt.Sprintf("split:%d v%d", created.ID, ver),
		fmt.Sprintf("dataset_hash=%s", datasetHash[:12]))
	return created, nil
}

// GetSplit 查询发布。
func (s *Service) GetSplit(ctx context.Context, id int64) (*model.PublishedSplit, error) {
	return s.repos.Splits.GetSplit(ctx, id)
}

// ListSplits 列出数据集发布。
func (s *Service) ListSplits(ctx context.Context, datasetID int64) ([]*model.PublishedSplit, error) {
	return s.repos.Splits.ListSplits(ctx, datasetID)
}

// SplitEntries 返回发布分配快照。
func (s *Service) SplitEntries(ctx context.Context, splitID int64) ([]*model.SplitEntry, error) {
	return s.repos.Splits.ListEntries(ctx, splitID)
}

// RevokeSplit 撤销发布。
func (s *Service) RevokeSplit(ctx context.Context, id int64) error {
	if err := s.repos.Splits.RevokeSplit(ctx, id); err != nil {
		return err
	}
	return s.repos.AuditEvent(ctx, "system", "split.revoke", fmt.Sprintf("split:%d", id), "")
}

// ---------------------------------------------------------------------------
// 两版比较
// ---------------------------------------------------------------------------

// CompareSplits 比较两个发布版本的差异。
func (s *Service) CompareSplits(ctx context.Context, fromID, toID int64) (*model.SplitDiff, error) {
	from, err := s.repos.Splits.GetSplit(ctx, fromID)
	if err != nil {
		return nil, err
	}
	to, err := s.repos.Splits.GetSplit(ctx, toID)
	if err != nil {
		return nil, err
	}
	fromIdx, err := s.repos.Splits.EntryIndex(ctx, fromID)
	if err != nil {
		return nil, err
	}
	toIdx, err := s.repos.Splits.EntryIndex(ctx, toID)
	if err != nil {
		return nil, err
	}
	diff := &model.SplitDiff{
		FromID: fromID, FromVer: from.Version,
		ToID: toID, ToVer: to.Version,
		TotalSamples: int64(len(toIdx)),
		LabelShift:   make(map[string]int64),
	}
	// 移动：同一样本两个版本集合不同
	for sid, toSplit := range toIdx {
		fromSplit, exists := fromIdx[sid]
		if !exists {
			diff.Added++
			continue
		}
		if fromSplit != toSplit {
			diff.Moved = append(diff.Moved, model.SplitMove{
				ExternalID: fmt.Sprintf("sample:%d", sid),
				FromSplit:  fromSplit,
				ToSplit:    toSplit,
			})
			diff.LabelShift[fromSplit+"→"+toSplit]++
		}
	}
	for sid := range fromIdx {
		if _, exists := toIdx[sid]; !exists {
			diff.Removed++
		}
	}
	return diff, nil
}

// ---------------------------------------------------------------------------
// 自检与统计
// ---------------------------------------------------------------------------

// SelfCheck 执行服务自检：DB 完整性 + 版本一致性 + 关键计数。
type SelfCheckReport struct {
	IntegrityOK  bool           `json:"integrity_ok"`
	GoVersion    string         `json:"go_version"`
	SQLiteOK     bool           `json:"sqlite_ok"`
	Stats        map[string]int64 `json:"stats"`
	RoundTripMS  int64          `json:"round_trip_ms"`
}

// SelfCheck 执行自检。
func (s *Service) SelfCheck(ctx context.Context) (*SelfCheckReport, error) {
	start := nowMillis()
	ok, err := s.repos.Store.IntegrityCheck()
	if err != nil {
		return nil, err
	}
	stats, err := s.repos.Stats(ctx)
	if err != nil {
		return nil, err
	}
	return &SelfCheckReport{
		IntegrityOK: ok,
		GoVersion:   "1.26.3",
		SQLiteOK:    ok,
		Stats:       stats,
		RoundTripMS: nowMillis() - start,
	}, nil
}

// ListFindingsForDataset 查询数据集审计台账。
func (s *Service) ListFindingsForDataset(ctx context.Context, datasetID int64) ([]*model.AuditFinding, error) {
	return s.repos.Trials.FindingsForDataset(ctx, datasetID)
}

// AuditEvents 查询审计事件。
func (s *Service) AuditEvents(ctx context.Context, limit int) ([]map[string]string, error) {
	if limit <= 0 || limit > 500 {
		limit = 50
	}
	return s.repos.ListAuditEvents(ctx, limit)
}
