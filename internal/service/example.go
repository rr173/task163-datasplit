package service

import (
	"context"
	"fmt"
	"time"

	"task163-datasplit/internal/ingest"
	"task163-datasplit/internal/label"
	"task163-datasplit/internal/model"
)

// TrialDetail 试算详情（试算 + 分配 + 发现）。
type TrialDetail struct {
	*model.Trial
	Allocations []*model.Allocation    `json:"allocations"`
	Findings    []*model.AuditFinding  `json:"findings"`
}

// nowMillis 返回当前毫秒时间戳。
func nowMillis() int64 {
	return time.Now().UnixMilli()
}

// shortHash 返回哈希的短前缀，用于审计日志可读性。
// 哈希不足时返回完整哈希，避免对空/短哈希切片越界（曾导致 PublishSplit 崩溃）。
func shortHash(h string) string {
	if len(h) <= 12 {
		return h
	}
	return h[:12]
}

// trialInputHash 计算试算输入哈希：(policy_hash + 数据集快照哈希)。
// 相同输入重放得到相同结果，保证可复现。
func trialInputHash(p *model.SplitPolicy, samples []*model.Sample) string {
	sampleHash := "no-samples"
	if len(samples) > 0 {
		// 用首尾样本的行哈希做轻量指纹（完整指纹在发布时计算）
		sampleHash = fmt.Sprintf("%s..%s", samples[0].RowHash, samples[len(samples)-1].RowHash)
	}
	return fmt.Sprintf("%d/%d/%s/%s", p.ID, p.Version, p.Name, sampleHash)
}

// RunDemo 执行确定性端到端演示（smoke test 使用）。
// 覆盖：建数据集 → 流式导入（两批，第二批幂等）→ 标签层级 → 策略 → 试算
// → 审计 → 批准 → 发布 → 两版比较 → 数据修正后发布版本不受影响。
func (s *Service) RunDemo(ctx context.Context) error {
	// 1. 数据集
	ds, err := s.CreateDataset(ctx, "fraud-demo", "演示用风控样本集")
	if err != nil {
		return fmt.Errorf("create dataset: %w", err)
	}

	// 2. 流式导入：第一批 60 条
	batch1, err := s.CreateBatch(ctx, ds.ID, "samples-part1.jsonl")
	if err != nil {
		return fmt.Errorf("create batch: %w", err)
	}
	rows := demoRows(0, 60)
	if _, err := s.AppendRows(ctx, batch1.ID, rows); err != nil {
		return fmt.Errorf("append part1: %w", err)
	}
	// 幂等重放：批次 open 状态下相同内容再发一次 → 全部跳过，不产生重复样本
	replay, err := s.AppendRows(ctx, batch1.ID, rows)
	if err != nil {
		return fmt.Errorf("replay append: %w", err)
	}
	if replay.Skipped != 60 {
		return fmt.Errorf("replay skipped=%d want 60", replay.Skipped)
	}
	if _, err := s.CompleteBatch(ctx, batch1.ID); err != nil {
		return fmt.Errorf("complete part1: %w", err)
	}

	// 3. 第二批 40 条（含 5 条与第一批 external_id 重复 → 触发幂等去重）
	batch2, err := s.CreateBatch(ctx, ds.ID, "samples-part2.csv")
	if err != nil {
		return fmt.Errorf("create batch2: %w", err)
	}
	rows2 := demoRows(55, 40) // 55-59 与第一批重复
	if _, err := s.AppendRows(ctx, batch2.ID, rows2); err != nil {
		return fmt.Errorf("append part2: %w", err)
	}
	if _, err := s.CompleteBatch(ctx, batch2.ID); err != nil {
		return fmt.Errorf("complete part2: %w", err)
	}

	// 4. 标签层级
	h, err := s.SetLabelHierarchy(ctx, ds.ID, []label.NodeInput{
		{Name: "risk"},
		{Parent: "risk", Name: "high"},
		{Parent: "risk", Name: "medium"},
		{Parent: "risk", Name: "low"},
	})
	if err != nil {
		return fmt.Errorf("label hierarchy: %w", err)
	}
	if len(h.Nodes) != 4 {
		return fmt.Errorf("label hierarchy nodes=%d want 4", len(h.Nodes))
	}

	// 5. 策略：按 group 分组，8:1:1，seed 固定
	pol, err := s.CreatePolicy(ctx, &model.SplitPolicy{
		DatasetID:        ds.ID,
		Name:             "stratified-8-1-1",
		TrainRatio:       0.8,
		ValRatio:         0.1,
		TestRatio:        0.1,
		GroupKey:         "group",
		StratifyLabel:    "risk",
		Seed:             20260823,
		MinPerSplit:      1,
		MaxBiasTolerance: 0.25,
	})
	if err != nil {
		return fmt.Errorf("create policy: %w", err)
	}

	// 6. 试算 + 审计
	trial, err := s.RunTrial(ctx, pol.ID)
	if err != nil {
		return fmt.Errorf("run trial: %w", err)
	}
	if trial.Status != model.TrialAudited {
		return fmt.Errorf("trial status=%s want audited", trial.Status)
	}
	detail, err := s.GetTrial(ctx, trial.ID)
	if err != nil {
		return fmt.Errorf("get trial: %w", err)
	}
	if len(detail.Allocations) != 95 { // 100 行 - 5 条重复
		return fmt.Errorf("allocations=%d want 95", len(detail.Allocations))
	}

	// 7. 审计确认（带审计员信息）
	trial, err = s.ApproveTrial(ctx, trial.ID, "auditor-zhang", "风险标签分布可接受")
	if err != nil {
		return fmt.Errorf("approve trial: %w", err)
	}

	// 8. 发布 v1
	sp1, err := s.PublishSplit(ctx, trial.ID, "fraud-split-v1")
	if err != nil {
		return fmt.Errorf("publish v1: %w", err)
	}
	if sp1.TotalSamples != 95 {
		return fmt.Errorf("publish total=%d want 95", sp1.TotalSamples)
	}

	// 9. 数据修正后重发同策略 → 新试算 → 发布 v2；v1 不受影响（快照隔离）
	ds2HashBefore, err := s.repos.Samples.DatasetHash(ctx, ds.ID)
	if err != nil {
		return err
	}
	// 追加 5 个新样本（新批次）
	batch3, err := s.CreateBatch(ctx, ds.ID, "samples-part3.jsonl")
	if err != nil {
		return err
	}
	if _, err := s.AppendRows(ctx, batch3.ID, demoRows(200, 5)); err != nil {
		return err
	}
	if _, err := s.CompleteBatch(ctx, batch3.ID); err != nil {
		return err
	}
	ds2HashAfter, err := s.repos.Samples.DatasetHash(ctx, ds.ID)
	if err != nil {
		return err
	}
	if ds2HashBefore == ds2HashAfter {
		return fmt.Errorf("dataset hash should change after adding samples")
	}

	trial2, err := s.RunTrial(ctx, pol.ID)
	if err != nil {
		return fmt.Errorf("run trial2: %w", err)
	}
	if _, err := s.ApproveTrial(ctx, trial2.ID, "auditor-zhang", "ok"); err != nil {
		return err
	}
	sp2, err := s.PublishSplit(ctx, trial2.ID, "fraud-split-v2")
	if err != nil {
		return fmt.Errorf("publish v2: %w", err)
	}
	if sp2.TotalSamples != 100 {
		return fmt.Errorf("publish v2 total=%d want 100", sp2.TotalSamples)
	}
	// v1 快照不变
	sp1After, err := s.GetSplit(ctx, sp1.ID)
	if err != nil {
		return err
	}
	if sp1After.TotalSamples != 95 {
		return fmt.Errorf("v1 snapshot mutated: total=%d want 95", sp1After.TotalSamples)
	}
	if sp1After.Status != model.SplitSuperseded {
		return fmt.Errorf("v1 status=%s want superseded", sp1After.Status)
	}

	// 10. 两版比较
	diff, err := s.CompareSplits(ctx, sp1.ID, sp2.ID)
	if err != nil {
		return fmt.Errorf("compare: %w", err)
	}
	if diff.Added != 5 {
		return fmt.Errorf("diff added=%d want 5", diff.Added)
	}

	// 11. 自检
	report, err := s.SelfCheck(ctx)
	if err != nil {
		return fmt.Errorf("selfcheck: %w", err)
	}
	if !report.IntegrityOK {
		return fmt.Errorf("integrity check failed")
	}
	if report.Stats["samples"] != 100 {
		return fmt.Errorf("samples=%d want 100", report.Stats["samples"])
	}
	if report.Stats["published_splits"] != 2 {
		return fmt.Errorf("published_splits=%d want 2", report.Stats["published_splits"])
	}
	return nil
}

// demoRows 生成确定性演示样本：external_id=sample-<i>，
// group 每 5 条一组（g0..g19），risk 标签循环 high/medium/low。
func demoRows(start, n int) []*ingest.Row {
	out := make([]*ingest.Row, 0, n)
	for i := start; i < start+n; i++ {
		labels := []string{"risk:" + riskLevel(i)}
		if i%3 == 0 {
			labels = append(labels, "spike:"+riskLevel(i%4))
		}
		out = append(out, &ingest.Row{
			ExternalID: fmt.Sprintf("sample-%d", i),
			GroupKey:   fmt.Sprintf("g%d", i/5),
			Labels:     labels,
			Features: map[string]string{
				"amount": fmt.Sprintf("%d", 100+i*7),
				"hour":   fmt.Sprintf("%d", i%24),
			},
		})
	}
	return out
}

// riskLevel 确定性标签分配。
func riskLevel(i int) string {
	switch i % 3 {
	case 0:
		return "high"
	case 1:
		return "medium"
	default:
		return "low"
	}
}
