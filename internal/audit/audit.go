// Package audit 实现切分审计：泄漏检测、类别偏差、分组约束、覆盖度。
package audit

import (
	"fmt"
	"sort"
	"strings"

	"task163-datasplit/internal/model"
)

// Auditor 执行一次试算的全面审计。
type Auditor struct {
	trialID int64
	policy  *model.SplitPolicy
}

// New 构造审计器。
func New(trialID int64, p *model.SplitPolicy) *Auditor {
	return &Auditor{trialID: trialID, policy: p}
}

// Result 审计结果汇总。
type Result struct {
	Findings []*model.AuditFinding
	LeakFree bool
	BiasOK   bool
	GroupOK  bool
}

// Errors 返回 error 级别的发现数量。
func (r *Result) Errors() int {
	n := 0
	for _, f := range r.Findings {
		if f.Severity == model.SevError {
			n++
		}
	}
	return n
}

// Run 对样本与分配执行全部审计。
func (a *Auditor) Run(samples []*model.Sample, alloc map[int64]string) *Result {
	res := &Result{Findings: make([]*model.AuditFinding, 0), LeakFree: true, BiasOK: true, GroupOK: true}
	a.checkLeak(samples, alloc, res)
	a.checkGroup(samples, alloc, res)
	a.checkBias(samples, alloc, res)
	a.checkCoverage(samples, alloc, res)
	return res
}

// checkLeak 泄漏检测：同一样本被分配到多个集合（样本级泄漏）或
// 数据集内存在重复 external_id（数据级泄漏）。
func (a *Auditor) checkLeak(samples []*model.Sample, alloc map[int64]string, res *Result) {
	splitOf := make(map[int64]string)
	for _, s := range samples {
		if sp, ok := alloc[s.ID]; ok {
			if prev, seen := splitOf[s.ID]; seen && prev != sp {
				res.LeakFree = false
				res.Findings = append(res.Findings, &model.AuditFinding{
					TrialID:  a.trialID,
					Type:     model.FindingLeak,
					Severity: model.SevError,
					Message:  fmt.Sprintf("sample %d assigned to both %s and %s", s.ID, prev, sp),
					Details:  fmt.Sprintf("external_id=%s", s.ExternalID),
				})
				continue
			}
			splitOf[s.ID] = sp
		}
	}
	// 数据级泄漏：external_id 重复
	seenExt := make(map[string]bool)
	for _, s := range samples {
		if seenExt[s.ExternalID] {
			res.LeakFree = false
			res.Findings = append(res.Findings, &model.AuditFinding{
				TrialID:  a.trialID,
				Type:     model.FindingLeak,
				Severity: model.SevError,
				Message:  fmt.Sprintf("duplicate external_id %q in dataset", s.ExternalID),
				Details:  fmt.Sprintf("sample ids: %d", s.ID),
			})
		}
		seenExt[s.ExternalID] = true
	}
}

// checkGroup 分组约束审计：同一组（group_key）的样本必须落在同一集合。
// 仅在策略启用分组（GroupKey 非空）时校验；未启用分组时每样本自成一组，天然满足约束。
func (a *Auditor) checkGroup(samples []*model.Sample, alloc map[int64]string, res *Result) {
	if a.policy.GroupKey == "" {
		return
	}
	groupSplit := make(map[string]string)
	for _, s := range samples {
		sp, ok := alloc[s.ID]
		if !ok {
			continue
		}
		if prev, seen := groupSplit[s.GroupKey]; seen && prev != sp {
			res.GroupOK = false
			res.Findings = append(res.Findings, &model.AuditFinding{
				TrialID:  a.trialID,
				Type:     model.FindingGroup,
				Severity: model.SevError,
				Message:  fmt.Sprintf("group %q split across %s and %s", s.GroupKey, prev, sp),
				Details:  fmt.Sprintf("external_id=%s", s.ExternalID),
			})
		}
		groupSplit[s.GroupKey] = sp
	}
}

// checkBias 类别偏差审计：每个标签在各集合中的占比相对全局占比的偏移。
// 偏差率 = |集合占比 - 全局占比| / 全局占比，超过策略容忍度即告警。
func (a *Auditor) checkBias(samples []*model.Sample, alloc map[int64]string, res *Result) {
	if len(samples) == 0 {
		return
	}
	// 全局标签计数
	global := make(map[string]int)
	for _, s := range samples {
		for _, l := range s.Labels {
			global[l]++
		}
	}
	// 每集合标签计数
	perSplit := make(map[string]map[string]int)
	splitCount := make(map[string]int)
	for _, s := range samples {
		sp, ok := alloc[s.ID]
		if !ok {
			continue
		}
		splitCount[sp]++
		if perSplit[sp] == nil {
			perSplit[sp] = make(map[string]int)
		}
		for _, l := range s.Labels {
			perSplit[sp][l]++
		}
	}
	tol := a.policy.MaxBiasTolerance
	if tol <= 0 {
		tol = 0.2
	}
	for label, gN := range global {
		if gN < 2 {
			continue
		}
		gRatio := float64(gN) / float64(len(samples))
		for _, sp := range []string{"train", "val", "test"} {
			per := perSplit[sp]
			if per == nil {
				continue
			}
			n := per[label]
			sN := splitCount[sp]
			if sN == 0 {
				continue
			}
			sRatio := float64(n) / float64(sN)
			var deviation float64
			if gRatio > 0 {
				deviation = absFloat(sRatio-gRatio) / gRatio
			}
			if deviation > tol {
				sev := model.SevWarn
				if deviation > tol*2 {
					sev = model.SevError
				}
				res.BiasOK = false
				res.Findings = append(res.Findings, &model.AuditFinding{
					TrialID:  a.trialID,
					Type:     model.FindingClassBias,
					Severity: sev,
					Message:  fmt.Sprintf("label %q in %s deviates %.1f%% from global ratio", label, sp, deviation*100),
					Details:  fmt.Sprintf("global=%d(%.2f%%) split=%d(%.2f%%) tol=%.2f", gN, gRatio*100, n, sRatio*100, tol),
				})
			}
		}
	}
}

// checkCoverage 覆盖度审计：每个集合的样本数不得低于 min_per_split。
func (a *Auditor) checkCoverage(samples []*model.Sample, alloc map[int64]string, res *Result) {
	count := make(map[string]int)
	for _, s := range samples {
		if sp, ok := alloc[s.ID]; ok {
			count[sp]++
		}
	}
	min := a.policy.MinPerSplit
	if min <= 0 {
		min = 1
	}
	for _, sp := range []string{"train", "val", "test"} {
		if count[sp] < min {
			res.Findings = append(res.Findings, &model.AuditFinding{
				TrialID:  a.trialID,
				Type:     model.FindingCoverage,
				Severity: model.SevError,
				Message:  fmt.Sprintf("split %q has %d samples, below min_per_split=%d", sp, count[sp], min),
				Details:  fmt.Sprintf("ratios=%.2f/%.2f/%.2f", a.policy.TrainRatio, a.policy.ValRatio, a.policy.TestRatio),
			})
		}
	}
}

// Summary 生成审计摘要（用于发布记录）。
func (r *Result) Summary() string {
	if len(r.Findings) == 0 {
		return "no findings: leakage-free, class-bias within tolerance, group constraint satisfied"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%d finding(s):", len(r.Findings))
	types := make(map[string]int)
	for _, f := range r.Findings {
		types[string(f.Severity)]++
	}
	keys := make([]string, 0, len(types))
	for k := range types {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		fmt.Fprintf(&b, " %d %s", types[k], k)
	}
	return b.String()
}

func absFloat(v float64) float64 {
	if v < 0 {
		return -v
	}
	return v
}
