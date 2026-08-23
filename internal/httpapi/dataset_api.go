package httpapi

import (
	"net/http"

	"task163-datasplit/internal/ingest"
	"task163-datasplit/internal/label"
)

// createDatasetReq 创建数据集请求。
type createDatasetReq struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

// handleCreateDataset POST /api/datasets
func (s *Server) handleCreateDataset(w http.ResponseWriter, r *http.Request) {
	var req createDatasetReq
	if err := decodeBody(r, &req); err != nil {
		writeErr(w, err)
		return
	}
	d, err := s.app.CreateDataset(r.Context(), req.Name, req.Description)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, d)
}

// handleListDatasets GET /api/datasets
func (s *Server) handleListDatasets(w http.ResponseWriter, r *http.Request) {
	list, err := s.app.ListDatasets(r.Context())
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"datasets": list, "count": len(list)})
}

// handleGetDataset GET /api/datasets/{id}
func (s *Server) handleGetDataset(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeErr(w, err)
		return
	}
	d, err := s.app.GetDataset(r.Context(), id)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, d)
}

// handleArchiveDataset POST /api/datasets/{id}/archive
func (s *Server) handleArchiveDataset(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeErr(w, err)
		return
	}
	if err := s.app.ArchiveDataset(r.Context(), id); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"dataset_id": id, "status": "archived"})
}

// ---------------------------------------------------------------------------
// 批次与导入
// ---------------------------------------------------------------------------

// createBatchReq 创建批次请求。
type createBatchReq struct {
	Source string `json:"source"`
}

// handleCreateBatch POST /api/datasets/{id}/batches
func (s *Server) handleCreateBatch(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeErr(w, err)
		return
	}
	var req createBatchReq
	if err := decodeBody(r, &req); err != nil {
		writeErr(w, err)
		return
	}
	b, err := s.app.CreateBatch(r.Context(), id, req.Source)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, b)
}

// handleListBatches GET /api/datasets/{id}/batches
func (s *Server) handleListBatches(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeErr(w, err)
		return
	}
	list, err := s.app.ListBatches(r.Context(), id)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"batches": list, "count": len(list)})
}

// handleResumeBatches POST /api/datasets/{id}/batches/resume
// 重启后恢复：返回所有 open 批次，客户端从 offset 之后续传。
func (s *Server) handleResumeBatches(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeErr(w, err)
		return
	}
	list, err := s.app.ResumeBatches(r.Context(), id)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"resumable": list, "count": len(list)})
}

// handleGetBatch GET /api/batches/{id}
func (s *Server) handleGetBatch(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeErr(w, err)
		return
	}
	b, err := s.app.GetBatch(r.Context(), id)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, b)
}

// handleAppendRows POST /api/batches/{id}/rows
// 请求体：{"rows":[...]}，支持断点续传（重复提交幂等）。
func (s *Server) handleAppendRows(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeErr(w, err)
		return
	}
	var req struct {
		Rows []*ingest.Row `json:"rows"`
	}
	if err := decodeBody(r, &req); err != nil {
		writeErr(w, err)
		return
	}
	res, err := s.app.AppendRows(r.Context(), id, req.Rows)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// handleCompleteBatch POST /api/batches/{id}/complete
func (s *Server) handleCompleteBatch(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeErr(w, err)
		return
	}
	b, err := s.app.CompleteBatch(r.Context(), id)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, b)
}

// ---------------------------------------------------------------------------
// 标签层级
// ---------------------------------------------------------------------------

// setLabelsReq 设置标签层级请求。
type setLabelsReq struct {
	Nodes []label.NodeInput `json:"nodes"`
}

// handleSetLabels PUT /api/datasets/{id}/labels
func (s *Server) handleSetLabels(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeErr(w, err)
		return
	}
	var req setLabelsReq
	if err := decodeBody(r, &req); err != nil {
		writeErr(w, err)
		return
	}
	h, err := s.app.SetLabelHierarchy(r.Context(), id, req.Nodes)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, h)
}

// handleGetLabels GET /api/datasets/{id}/labels
func (s *Server) handleGetLabels(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "id")
	if err != nil {
		writeErr(w, err)
		return
	}
	h, err := s.app.GetLabelHierarchy(r.Context(), id)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, h)
}
