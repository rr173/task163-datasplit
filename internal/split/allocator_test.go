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

// TestBuildAllocationsKeepsExternalIDIndependent 验证试算分配快照中样本的外部标识
// 始终独立：同一业务组（共享 GroupKey）内不同 ExternalID 的样本在 Allocation 中
// 必须各自保留自己的 ExternalID，不被 GroupKey 混成同一身份。
func TestBuildAllocationsKeepsExternalIDIndependent(t *testing.T) {
	samples := []*model.Sample{
		mkSample(1, "a", "g1", []string{"risk:high"}),
		mkSample(2, "b", "g1", []string{"risk:low"}),
		mkSample(3, "c", "g1", []string{"risk:high"}),
	}
	p := &model.SplitPolicy{TrainRatio: 1.0, ValRatio: 0.0, TestRatio: 0.0,
		GroupKey: "group", Seed: 7}
	groups := Groups(samples, p.GroupKey)
	groupList := make([]*Group, 0, len(groups))
	for _, g := range groups {
		groupList = append(groupList, g)
	}
	ComputeStratLabels(groupList, "")
	alloc, _ := AssignGroups(groupList, p, rand.New(rand.NewSource(p.Seed)))

	allocs := BuildAllocations(1, samples, alloc, groups)
	if len(allocs) != 3 {
		t.Fatalf("allocations=%d want 3", len(allocs))
	}
	// 组 g1 内三个样本 ExternalID 各不相同；GroupKey 一致。
	seen := make(map[string]bool)
	for _, a := range allocs {
		if a.GroupKey != "g1" {
			t.Fatalf("group_key=%s want g1", a.GroupKey)
		}
		if a.ExternalID == "g1" {
			t.Fatalf("external_id must not collapse to group_key %q", a.ExternalID)
		}
		if seen[a.ExternalID] {
			t.Fatalf("duplicate external_id in allocations: %s", a.ExternalID)
		}
		seen[a.ExternalID] = true
	}
	want := map[string]bool{"a": true, "b": true, "c": true}
	for id := range want {
		if !seen[id] {
			t.Fatalf("external_id %s missing from allocations", id)
		}
	}
}
