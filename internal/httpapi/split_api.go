package httpapi

import (
	"net/http"
)

// publishReq 发布切分请求。
type publishReq struct {
	Name string `json:"name"`
}

// handlePublishSplit POST /api/splits
// 请求体：{"trial_id":..., "name":"..."}
func (s *Server) handlePublishSplit(w http.ResponseWriter, r *http.Request) {
	var req struct {
		TrialID int64  `json:"trial_id"`
		Name    string `json:"name"`
	}
	if err := decodeBody(r, &req); err != nil {
		writeErr(w, err)
		return
	}
	if req.TrialID <= 0 {
		writeErr(w, errInvalidTrial)
		return
	}
	sp, err := s.app.PublishSplit(r.Context(), req.TrialID, req.Name)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, sp)
}

// handleListSplits GET /api/datasets/{id}/splits
func (s *Server) handleListSplits(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeErr(w, err)
		return
	}
	list, err := s.app.ListSplits(r.Context(), id)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"splits": list, "count": len(list)})
}

// handleGetSplit GET /api/splits/{id}
func (s *Server) handleGetSplit(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeErr(w, err)
		return
	}
	sp, err := s.app.GetSplit(r.Context(), id)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, sp)
}

// handleSplitEntries GET /api/splits/{id}/entries
// 返回已发布切分的分配快照（不可变）。
func (s *Server) handleSplitEntries(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeErr(w, err)
		return
	}
	list, err := s.app.SplitEntries(r.Context(), id)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"entries": list, "count": len(list)})
}

// handleRevokeSplit POST /api/splits/{id}/revoke
// 撤销发布（不可删除，只能撤销或建新版）。
func (s *Server) handleRevokeSplit(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeErr(w, err)
		return
	}
	if err := s.app.RevokeSplit(r.Context(), id); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"split_id": id, "status": "revoked"})
}

// handleCompareSplits POST /api/splits/compare
// 请求体：{"from_id":..., "to_id":...}
func (s *Server) handleCompareSplits(w http.ResponseWriter, r *http.Request) {
	var req struct {
		FromID int64 `json:"from_id"`
		ToID   int64 `json:"to_id"`
	}
	if err := decodeBody(r, &req); err != nil {
		writeErr(w, err)
		return
	}
	if req.FromID <= 0 || req.ToID <= 0 {
		writeErr(w, errInvalidCompare)
		return
	}
	diff, err := s.app.CompareSplits(r.Context(), req.FromID, req.ToID)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, diff)
}
