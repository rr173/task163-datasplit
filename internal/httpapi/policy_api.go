package httpapi

import (
	"net/http"

	"task163-datasplit/internal/model"
)

// policyReq 创建/更新策略请求。
type policyReq struct {
	Name             string  `json:"name"`
	TrainRatio       float64 `json:"train_ratio"`
	ValRatio         float64 `json:"val_ratio"`
	TestRatio        float64 `json:"test_ratio"`
	GroupKey         string  `json:"group_key"`
	StratifyLabel    string  `json:"stratify_label"`
	Seed             int64   `json:"seed"`
	MinPerSplit      int     `json:"min_per_split"`
	MaxBiasTolerance float64 `json:"max_bias_tolerance"`
}

// toModel 转换为领域模型。
func (r *policyReq) toModel(datasetID int64) *model.SplitPolicy {
	return &model.SplitPolicy{
		DatasetID:        datasetID,
		Name:             r.Name,
		TrainRatio:       r.TrainRatio,
		ValRatio:         r.ValRatio,
		TestRatio:        r.TestRatio,
		GroupKey:         r.GroupKey,
		StratifyLabel:    r.StratifyLabel,
		Seed:             r.Seed,
		MinPerSplit:      r.MinPerSplit,
		MaxBiasTolerance: r.MaxBiasTolerance,
		Status:           model.PolicyDraft,
	}
}

// handleCreatePolicy POST /api/datasets/{id}/policies
func (s *Server) handleCreatePolicy(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeErr(w, err)
		return
	}
	var req policyReq
	if err := decodeBody(r, &req); err != nil {
		writeErr(w, err)
		return
	}
	p, err := s.app.CreatePolicy(r.Context(), req.toModel(id))
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, p)
}

// handleListPolicies GET /api/datasets/{id}/policies
func (s *Server) handleListPolicies(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeErr(w, err)
		return
	}
	list, err := s.app.ListPolicies(r.Context(), id)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"policies": list, "count": len(list)})
}

// handleGetPolicy GET /api/policies/{id}
func (s *Server) handleGetPolicy(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeErr(w, err)
		return
	}
	p, err := s.app.GetPolicy(r.Context(), id)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

// handleUpdatePolicy PUT /api/policies/{id}
// 更新会递增策略版本号，历史版本保持不可变。
func (s *Server) handleUpdatePolicy(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeErr(w, err)
		return
	}
	var req policyReq
	if err := decodeBody(r, &req); err != nil {
		writeErr(w, err)
		return
	}
	p, err := s.app.UpdatePolicy(r.Context(), id, req.toModel(0))
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

// handleRetirePolicy POST /api/policies/{id}/retire
func (s *Server) handleRetirePolicy(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeErr(w, err)
		return
	}
	if err := s.app.RetirePolicy(r.Context(), id); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"policy_id": id, "status": "retired"})
}
