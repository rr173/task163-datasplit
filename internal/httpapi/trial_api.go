package httpapi

import (
	"net/http"
)

// decisionReq 审计确认/驳回请求。
type decisionReq struct {
	Actor  string `json:"actor"`
	Remark string `json:"remark"`
}

// handleRunTrial POST /api/policies/{id}/trials
// 执行一次策略试算：分配 + 审计，返回试算摘要。
func (s *Server) handleRunTrial(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeErr(w, err)
		return
	}
	trial, err := s.app.RunTrial(r.Context(), id)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, trial)
}

// handleListTrials GET /api/datasets/{id}/trials
func (s *Server) handleListTrials(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeErr(w, err)
		return
	}
	list, err := s.app.ListTrials(r.Context(), id)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"trials": list, "count": len(list)})
}

// handleGetTrial GET /api/trials/{id}
// 返回试算详情：分配明细 + 审计发现。
func (s *Server) handleGetTrial(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeErr(w, err)
		return
	}
	detail, err := s.app.GetTrial(r.Context(), id)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

// handleApproveTrial POST /api/trials/{id}/approve
// 审计确认：批准通过审计的试算（仅 audited → approved）。
func (s *Server) handleApproveTrial(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeErr(w, err)
		return
	}
	var req decisionReq
	if err := decodeBody(r, &req); err != nil {
		writeErr(w, err)
		return
	}
	who := req.Actor
	if who == "" {
		who = actor(r)
	}
	t, err := s.app.ApproveTrial(r.Context(), id, who, req.Remark)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, t)
}

// handleRejectTrial POST /api/trials/{id}/reject
func (s *Server) handleRejectTrial(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeErr(w, err)
		return
	}
	var req decisionReq
	if err := decodeBody(r, &req); err != nil {
		writeErr(w, err)
		return
	}
	who := req.Actor
	if who == "" {
		who = actor(r)
	}
	t, err := s.app.RejectTrial(r.Context(), id, who, req.Remark)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, t)
}

// handleFindings GET /api/datasets/{id}/audit/findings
// 数据集审计台账（跨试算）。
func (s *Server) handleFindings(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeErr(w, err)
		return
	}
	list, err := s.app.ListFindingsForDataset(r.Context(), id)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"findings": list, "count": len(list)})
}
