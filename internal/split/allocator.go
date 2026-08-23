// Package split 实现可复现的切分算法：分组约束、分层抽样、种子随机。
package split

import (
	"fmt"
	"math/rand"
	"sort"

	"task163-datasplit/internal/model"
)

// Group 表示按分组键聚合后的一组样本。
type Group struct {
	Key    string
	Samples []*model.Sample
	// stratLabel 为组内分层标签（多数票），空表示不参与分层
	stratLabel string
}

// Groups 按分组键聚合样本。groupKey 非空时按样本自身 GroupKey 聚合（同组样本被整体分配到
// 同一集合，从而满足分组约束）；groupKey 为空时退化为每样本一组（以 external_id 为键），
// 即不启用分组约束。若策略启用了分组但个别样本未带 GroupKey，则该样本以 external_id 自成
// 一组，不与其他样本混入，避免把无组别样本错误地并到同一集合。
func Groups(samples []*model.Sample, groupKey string) map[string]*Group {
	enabled := groupKey != ""
	out := make(map[string]*Group)
	for _, s := range samples {
		var key string
		if enabled && s.GroupKey != "" {
			key = s.GroupKey
		} else {
			key = s.ExternalID
		}
		g, ok := out[key]
		if !ok {
			g = &Group{Key: key}
			out[key] = g
		}
		g.Samples = append(g.Samples, s)
	}
	return out
}

// majorityLabel 返回组内出现次数最多的分层标签。
func (g *Group) majorityLabel(stratifyLabel string) string {
	if stratifyLabel == "" {
		return ""
	}
	counts := make(map[string]int)
	for _, s := range g.Samples {
		for _, l := range s.Labels {
			if l == stratifyLabel {
				counts[l]++
			}
		}
	}
	best := ""
	bestN := 0
	for l, n := range counts {
		if n > bestN {
			best, bestN = l, n
		}
	}
	return best
}

// AssignGroups 把组分配到 train/val/test。
// 返回 分配映射（sample_id → split） 与 组级分配明细（key → split）。
func AssignGroups(groups []*Group, p *model.SplitPolicy, rng *rand.Rand) (map[int64]string, map[string]string) {
	// 分层：按 stratLabel 分组，每层内部做比例分配，保证各类别在集合中的比例接近全局比例。
	layers := make(map[string][]*Group)
	for _, g := range groups {
		layers[g.stratLabel] = append(layers[g.stratLabel], g)
	}
	alloc := make(map[int64]string)
	groupSplit := make(map[string]string)
	for _, layer := range layers {
		// 打乱层内组顺序（种子确定 → 结果可复现）
		rng.Shuffle(len(layer), func(i, j int) {
			layer[i], layer[j] = layer[j], layer[i]
		})
		total := 0
		for _, g := range layer {
			total += len(g.Samples)
		}
		if total == 0 {
			continue
		}
		// 比例边界：按累计样本数决定切点
		var trainN, valN int
		if p.TestRatio == 0 && p.ValRatio == 0 {
			trainN = total
		} else {
			trainN = int(float64(total) * p.TrainRatio / (p.TrainRatio + p.ValRatio + p.TestRatio))
			valN = int(float64(total) * p.ValRatio / (p.TrainRatio + p.ValRatio + p.TestRatio))
		}
		if trainN > total {
			trainN = total
		}
		if trainN+valN > total {
			valN = total - trainN
		}
		cur := 0
		for _, g := range layer {
			split := "test"
			if cur < trainN {
				split = "train"
			} else if cur < trainN+valN {
				split = "val"
			}
			cur += len(g.Samples)
			groupSplit[g.Key] = split
			for _, s := range g.Samples {
				alloc[s.ID] = split
			}
		}
	}
	return alloc, groupSplit
}

// ValidatePolicy 校验策略数值合法性。
func ValidatePolicy(p *model.SplitPolicy) error {
	if !p.RatiosValid() {
		return fmt.Errorf("%w: split ratios must be non-negative and sum to 1 (got %.2f/%.2f/%.2f)",
			model.ErrInvalid, p.TrainRatio, p.ValRatio, p.TestRatio)
	}
	if p.MinPerSplit < 0 {
		return fmt.Errorf("%w: min_per_split must be >= 0", model.ErrInvalid)
	}
	if p.MaxBiasTolerance < 0 || p.MaxBiasTolerance > 1 {
		return fmt.Errorf("%w: max_bias_tolerance must be in [0,1]", model.ErrInvalid)
	}
	if p.Seed == 0 {
		return fmt.Errorf("%w: seed must be non-zero", model.ErrInvalid)
	}
	if p.TrainRatio == 0 && p.ValRatio == 0 && p.TestRatio == 0 {
		return fmt.Errorf("%w: at least one ratio must be positive", model.ErrInvalid)
	}
	return nil
}

// ComputeStratLabels 预计算每个组的分层标签。
func ComputeStratLabels(groups []*Group, stratifyLabel string) {
	for _, g := range groups {
		g.stratLabel = g.majorityLabel(stratifyLabel)
	}
}

// SortedGroupKeys 返回按字典序排序的组键（确定性）。
func SortedGroupKeys(groups map[string]*Group) []string {
	keys := make([]string, 0, len(groups))
	for k := range groups {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// BuildAllocations 从分配映射构造 Allocation 记录（确定性顺序）。
func BuildAllocations(trialID int64, samples []*model.Sample, alloc map[int64]string, groupMap map[string]*Group) []*model.Allocation {
	out := make([]*model.Allocation, 0, len(alloc))
	for _, s := range samples {
		split, ok := alloc[s.ID]
		if !ok {
			continue
		}
		label := ""
		if g, ok := groupMap[s.GroupKey]; ok {
			label = g.stratLabel
		}
		out = append(out, &model.Allocation{
			TrialID:    trialID,
			SampleID:   s.ID,
			ExternalID: s.ExternalID,
			GroupKey:   s.GroupKey,
			Split:      split,
			Label:      label,
		})
	}
	return out
}

// GroupMapByKey 按分组键建立组映射（外部 ID 键）。
func GroupMapByKey(groups map[string]*Group) map[string]*Group {
	return groups
}
