// Package httpapi 提供 HTTP 接口层，路由统一以 /api 前缀。
package httpapi

import (
	"encoding/json"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"task163-datasplit/internal/model"
	"task163-datasplit/internal/service"
)

// Server 封装 HTTP 服务。
type Server struct {
	app *service.Service
	mux *http.ServeMux
}

// New 构造 HTTP 服务并注册全部路由。
func New(app *service.Service) *Server {
	s := &Server{app: app, mux: http.NewServeMux()}
	s.routes()
	return s
}

// Handler 返回 http.Handler。
func (s *Server) Handler() http.Handler {
	return logMiddleware(s.mux)
}

// routes 注册路由（统一 /api 前缀）。
func (s *Server) routes() {
	// 元信息
	s.mux.HandleFunc("GET /healthz", s.handleHealthz)
	s.mux.HandleFunc("POST /api/selfcheck", s.handleSelfCheck)
	s.mux.HandleFunc("GET /api/stats", s.handleStats)
	s.mux.HandleFunc("GET /api/audit/events", s.handleAuditEvents)

	// 数据集
	s.mux.HandleFunc("POST /api/datasets", s.handleCreateDataset)
	s.mux.HandleFunc("GET /api/datasets", s.handleListDatasets)
	s.mux.HandleFunc("GET /api/datasets/{id}", s.handleGetDataset)
	s.mux.HandleFunc("POST /api/datasets/{id}/archive", s.handleArchiveDataset)

	// 批次与导入
	s.mux.HandleFunc("POST /api/datasets/{id}/batches", s.handleCreateBatch)
	s.mux.HandleFunc("GET /api/datasets/{id}/batches", s.handleListBatches)
	s.mux.HandleFunc("POST /api/datasets/{id}/batches/resume", s.handleResumeBatches)
	s.mux.HandleFunc("GET /api/batches/{id}", s.handleGetBatch)
	s.mux.HandleFunc("POST /api/batches/{id}/rows", s.handleAppendRows)
	s.mux.HandleFunc("POST /api/batches/{id}/complete", s.handleCompleteBatch)

	// 标签层级
	s.mux.HandleFunc("PUT /api/datasets/{id}/labels", s.handleSetLabels)
	s.mux.HandleFunc("GET /api/datasets/{id}/labels", s.handleGetLabels)

	// 策略
	s.mux.HandleFunc("POST /api/datasets/{id}/policies", s.handleCreatePolicy)
	s.mux.HandleFunc("GET /api/datasets/{id}/policies", s.handleListPolicies)
	s.mux.HandleFunc("GET /api/policies/{id}", s.handleGetPolicy)
	s.mux.HandleFunc("PUT /api/policies/{id}", s.handleUpdatePolicy)
	s.mux.HandleFunc("POST /api/policies/{id}/retire", s.handleRetirePolicy)

	// 试算
	s.mux.HandleFunc("POST /api/policies/{id}/trials", s.handleRunTrial)
	s.mux.HandleFunc("GET /api/datasets/{id}/trials", s.handleListTrials)
	s.mux.HandleFunc("GET /api/trials/{id}", s.handleGetTrial)
	s.mux.HandleFunc("POST /api/trials/{id}/approve", s.handleApproveTrial)
	s.mux.HandleFunc("POST /api/trials/{id}/reject", s.handleRejectTrial)

	// 发布与比较
	s.mux.HandleFunc("POST /api/splits", s.handlePublishSplit)
	s.mux.HandleFunc("GET /api/datasets/{id}/splits", s.handleListSplits)
	s.mux.HandleFunc("GET /api/splits/{id}", s.handleGetSplit)
	s.mux.HandleFunc("GET /api/splits/{id}/entries", s.handleSplitEntries)
	s.mux.HandleFunc("POST /api/splits/{id}/revoke", s.handleRevokeSplit)
	s.mux.HandleFunc("POST /api/splits/compare", s.handleCompareSplits)

	// 审计台账
	s.mux.HandleFunc("GET /api/datasets/{id}/audit/findings", s.handleFindings)
}

// ---------------------------------------------------------------------------
// 工具
// ---------------------------------------------------------------------------

// writeJSON 写出 JSON 响应。
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Printf("write json: %v", err)
	}
}

// writeErr 写出错误响应。
func writeErr(w http.ResponseWriter, err error) {
	status := http.StatusBadRequest
	switch {
	case model.NotFoundError(err):
		status = http.StatusNotFound
	case model.ConflictError(err):
		status = http.StatusConflict
	case model.InvalidError(err):
		status = http.StatusBadRequest
	case err == model.ErrEmptyDataset:
		status = http.StatusBadRequest
	case err == model.ErrNotApproved:
		status = http.StatusBadRequest
	case err == model.ErrNotCompleted:
		status = http.StatusConflict
	}
	writeJSON(w, status, map[string]string{"error": err.Error()})
}

// parseID 解析路径参数 ID。
func parseID(r *http.Request, key string) (int64, error) {
	raw := r.PathValue(key)
	if raw == "" {
		return 0, model.ErrInvalid
	}
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return 0, model.ErrInvalid
	}
	return id, nil
}

// decodeBody 解析 JSON 请求体（限制大小）。
func decodeBody(r *http.Request, v any) error {
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 8<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return err
	}
	return nil
}

// queryInt 读取查询参数整数。
func queryInt(r *http.Request, key string, def int64) int64 {
	raw := r.URL.Query().Get(key)
	if raw == "" {
		return def
	}
	if v, err := strconv.ParseInt(raw, 10, 64); err == nil {
		return v
	}
	return def
}

// logMiddleware 请求日志中间件。
func logMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		next.ServeHTTP(w, r)
		log.Printf("%s %s (%s)", r.Method, r.URL.Path, time.Since(start).Round(time.Microsecond))
	})
}

// actor 提取请求方标识（简单起见从 X-Actor 头取，缺省 system）。
func actor(r *http.Request) string {
	a := strings.TrimSpace(r.Header.Get("X-Actor"))
	if a == "" {
		return "system"
	}
	return a
}
