package split

import (
	"math/rand"
	"testing"

	"task163-datasplit/internal/model"
)

func mkSample(id int64, ext, group string, labels []string) *model.Sample {
	return &model.Sample{ID: id, ExternalID: ext, GroupKey: group, Labels: labels}
}

// TestAssignGroupsDeterministic 验证同一种子产生相同分配（可复现）。
func TestAssignGroupsDeterministic(t *testing.T) {
	samples := []*model.Sample{
		mkSample(1, "a", "g1", []string{"risk:high"}),
		mkSample(2, "b", "g1", []string{"risk:low"}),
		mkSample(3, "c", "g2", []string{"risk:high"}),
		mkSample(4, "d", "g2", []string{"risk:medium"}),
		mkSample(5, "e", "g3", []string{"risk:low"}),
		mkSample(6, "f", "g3", []string{"risk:high"}),
		mkSample(7, "g", "g4", []string{"risk:medium"}),
		mkSample(8, "h", "g4", []string{"risk:low"}),
		mkSample(9, "i", "g5", []string{"risk:high"}),
		mkSample(10, "j", "g5", []string{"risk:medium"}),
	}
	p := &model.SplitPolicy{
		TrainRatio: 0.8, ValRatio: 0.1, TestRatio: 0.1,
		GroupKey: "group", StratifyLabel: "risk:high", Seed: 42,
	}
	groups := Groups(samples, p.GroupKey)
	groupList := make([]*Group, 0, len(groups))
	for _, g := range groups {
		groupList = append(groupList, g)
	}
	ComputeStratLabels(groupList, p.StratifyLabel)

	alloc1, _ := AssignGroups(groupList, p, rand.New(rand.NewSource(p.Seed)))
	alloc2, _ := AssignGroups(groupList, p, rand.New(rand.NewSource(p.Seed)))
	if len(alloc1) != len(alloc2) {
		t.Fatalf("deterministic alloc length mismatch: %d vs %d", len(alloc1), len(alloc2))
	}
	for k, v := range alloc1 {
		if alloc2[k] != v {
			t.Fatalf("deterministic alloc mismatch for sample %d: %s vs %s", k, v, alloc2[k])
		}
	}
}

// TestGroupConstraint 验证同组样本落在同一集合。
func TestGroupConstraint(t *testing.T) {
	samples := []*model.Sample{
		mkSample(1, "a", "g1", []string{"risk:high"}),
		mkSample(2, "b", "g1", []string{"risk:low"}),
		mkSample(3, "c", "g2", []string{"risk:high"}),
		mkSample(4, "d", "g2", []string{"risk:medium"}),
		mkSample(5, "e", "g3", []string{"risk:low"}),
		mkSample(6, "f", "g3", []string{"risk:high"}),
	}
	p := &model.SplitPolicy{
		TrainRatio: 0.6, ValRatio: 0.2, TestRatio: 0.2,
		GroupKey: "group", Seed: 7,
	}
	groups := Groups(samples, p.GroupKey)
	groupList := make([]*Group, 0, len(groups))
	for _, g := range groups {
		groupList = append(groupList, g)
	}
	alloc, groupSplit := AssignGroups(groupList, p, rand.New(rand.NewSource(p.Seed)))
	if len(alloc) != 6 {
		t.Fatalf("alloc len=%d want 6", len(alloc))
	}
	// 每个组只出现在一个集合
	splitOfSample := make(map[int64]string)
	for sID, sp := range alloc {
		splitOfSample[sID] = sp
	}
	for _, g := range groupList {
		want := groupSplit[g.Key]
		for _, s := range g.Samples {
			if got := splitOfSample[s.ID]; got != want {
				t.Fatalf("group %s sample %d split=%s want %s", g.Key, s.ID, got, want)
			}
		}
	}
}

// TestGroupFallbackNoGroupKey 无分组键时每样本一组。
func TestGroupFallbackNoGroupKey(t *testing.T) {
	samples := []*model.Sample{
		mkSample(1, "a", "", nil),
		mkSample(2, "b", "", nil),
		mkSample(3, "c", "", nil),
	}
	groups := Groups(samples, "")
	if len(groups) != 3 {
		t.Fatalf("groups=%d want 3", len(groups))
	}
	if _, ok := groups["b"]; !ok {
		t.Fatalf("expected group keyed by external_id")
	}
}

// TestGroupsRespectsPolicyKey 启用分组时必须按策略 group_key 聚合，
// 而非忽略参数退化为 external_id（回归：曾因 Groups 无条件覆写导致同组被拆散）。
func TestGroupsRespectsPolicyKey(t *testing.T) {
	samples := []*model.Sample{
		mkSample(1, "a", "g1", nil),
		mkSample(2, "b", "g1", nil),
		mkSample(3, "c", "g2", nil),
	}
	// 启用分组 → 2 个组（g1, g2），g1 含 a,b
	groups := Groups(samples, "group")
	if len(groups) != 2 {
		t.Fatalf("enabled: groups=%d want 2", len(groups))
	}
	if len(groups["g1"].Samples) != 2 {
		t.Fatalf("g1 should hold 2 samples, got %d", len(groups["g1"].Samples))
	}
	// 未启用分组 → 每样本一组（external_id）
	byExt := Groups(samples, "")
	if len(byExt) != 3 {
		t.Fatalf("disabled: groups=%d want 3", len(byExt))
	}
}

// TestGroupConstraintAcrossSeeds 对大量随机种子反复校验：只要启用分组约束，
// 同组样本必须始终落在同一集合（无论分层与比例如何切）。
func TestGroupConstraintAcrossSeeds(t *testing.T) {
	samples := []*model.Sample{
		mkSample(1, "a", "g1", []string{"risk:high"}),
		mkSample(2, "b", "g1", []string{"risk:low"}),
		mkSample(3, "c", "g2", []string{"risk:high"}),
		mkSample(4, "d", "g2", []string{"risk:medium"}),
		mkSample(5, "e", "g3", []string{"risk:low"}),
		mkSample(6, "f", "g3", []string{"risk:high"}),
		mkSample(7, "g", "g4", []string{"risk:medium"}),
		mkSample(8, "h", "g4", []string{"risk:low"}),
	}
	p := &model.SplitPolicy{
		TrainRatio: 0.5, ValRatio: 0.25, TestRatio: 0.25,
		GroupKey: "group", StratifyLabel: "risk:high",
	}
	for seed := int64(1); seed <= 100; seed++ {
		p.Seed = seed
		groups := Groups(samples, p.GroupKey)
		groupList := make([]*Group, 0, len(groups))
		for _, g := range groups {
			groupList = append(groupList, g)
		}
		ComputeStratLabels(groupList, p.StratifyLabel)
		alloc, _ := AssignGroups(groupList, p, rand.New(rand.NewSource(p.Seed)))
		byGroup := make(map[string]string)
		for _, g := range groupList {
			for _, s := range g.Samples {
				sp := alloc[s.ID]
				if prev, seen := byGroup[g.Key]; seen && prev != sp {
					t.Fatalf("seed=%d group %s split across %s and %s", seed, g.Key, prev, sp)
				}
				byGroup[g.Key] = sp
			}
		}
	}
}

// TestRatiosValid 校验比例合法性。
func TestRatiosValid(t *testing.T) {
	p := &model.SplitPolicy{TrainRatio: 0.8, ValRatio: 0.1, TestRatio: 0.1}
	if !p.RatiosValid() {
		t.Fatal("valid ratios rejected")
	}
	bad := &model.SplitPolicy{TrainRatio: 0.5, ValRatio: 0.5, TestRatio: 0.5}
	if bad.RatiosValid() {
		t.Fatal("invalid ratios accepted")
	}
}
