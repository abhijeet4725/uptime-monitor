package handler

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"uptime-monitor/internal/service"
)

const (
	maxRequestBodyBytes = 1 << 20 // 1 MiB
	healthPingTimeout   = 2 * time.Second
)

// Handler serves the Uptime Monitor REST API.
type Handler struct {
	service    *service.MonitorService
	pingDB     func(ctx context.Context) error
	logger     *slog.Logger
	instanceID string
	version    string
}

// New constructs an API Handler with explicit dependencies.
func New(
	svc *service.MonitorService,
	pingDB func(ctx context.Context) error,
	logger *slog.Logger,
	instanceID string,
	version string,
) *Handler {
	return &Handler{
		service:    svc,
		pingDB:     pingDB,
		logger:     logger,
		instanceID: instanceID,
		version:    version,
	}
}

// Routes registers all endpoints on a Go 1.22+ ServeMux wrapped with middleware.
func (h *Handler) Routes() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /health", h.handleHealth)
	mux.HandleFunc("GET /{$}", h.handleRoot)
	mux.HandleFunc("POST /monitors", h.handleCreateMonitor)
	mux.HandleFunc("GET /monitors", h.handleListMonitors)
	mux.HandleFunc("GET /monitors/{id}", h.handleGetMonitor)
	mux.HandleFunc("GET /monitors/{id}/checks", h.handleListChecks)
	mux.HandleFunc("DELETE /monitors/{id}", h.handleDeleteMonitor)
	mux.Handle("GET /ui/", http.StripPrefix("/ui/", http.FileServer(http.Dir("web"))))
	mux.HandleFunc("/", h.handleNotFound)

	return RecoverMiddleware(h.logger, LoggingMiddleware(h.logger, mux))
}

func (h *Handler) handleHealth(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), healthPingTimeout)
	defer cancel()

	if err := h.pingDB(ctx); err != nil {
		h.logger.Error("health check database ping failed", "error", err)
		writeError(w, http.StatusServiceUnavailable, "database unavailable")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (h *Handler) handleRoot(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{
		"instance_id": h.instanceID,
		"version":     h.version,
	})
}

type createMonitorRequest struct {
	Name            string `json:"name"`
	URL             string `json:"url"`
	IntervalSeconds int    `json:"interval_seconds"`
}

func (h *Handler) handleCreateMonitor(w http.ResponseWriter, r *http.Request) {
	var req createMonitorRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	created, err := h.service.CreateMonitor(r.Context(), service.CreateMonitorInput{
		Name:            req.Name,
		URL:             req.URL,
		IntervalSeconds: req.IntervalSeconds,
	})
	if err != nil {
		h.handleServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, created)
}

func (h *Handler) handleListMonitors(w http.ResponseWriter, r *http.Request) {
	monitors, err := h.service.ListMonitors(r.Context())
	if err != nil {
		h.handleServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, monitors)
}

func (h *Handler) handleGetMonitor(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid monitor id")
		return
	}

	detail, err := h.service.GetMonitorDetail(r.Context(), id)
	if err != nil {
		h.handleServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

func (h *Handler) handleListChecks(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid monitor id")
		return
	}

	limit := 0
	if rawLimit := r.URL.Query().Get("limit"); rawLimit != "" {
		parsed, err := strconv.Atoi(rawLimit)
		if err != nil || parsed <= 0 {
			writeError(w, http.StatusBadRequest, "limit must be a positive integer")
			return
		}
		limit = parsed
	}

	checks, err := h.service.ListChecks(r.Context(), id, limit)
	if err != nil {
		h.handleServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, checks)
}

func (h *Handler) handleDeleteMonitor(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid monitor id")
		return
	}

	if err := h.service.DeleteMonitor(r.Context(), id); err != nil {
		h.handleServiceError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) handleNotFound(w http.ResponseWriter, _ *http.Request) {
	writeError(w, http.StatusNotFound, "not found")
}

func (h *Handler) handleServiceError(w http.ResponseWriter, err error) {
	var validationErr *service.ValidationError
	if errors.As(err, &validationErr) {
		writeError(w, http.StatusBadRequest, validationErr.Message)
		return
	}
	if errors.Is(err, service.ErrNotFound) {
		writeError(w, http.StatusNotFound, "monitor not found")
		return
	}
	h.logger.Error("internal error", "error", err)
	writeError(w, http.StatusInternalServerError, "internal server error")
}

func parseID(raw string) (int64, error) {
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id <= 0 {
		return 0, errors.New("invalid id")
	}
	return id, nil
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, maxRequestBodyBytes)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()

	if err := dec.Decode(dst); err != nil {
		return errors.New("invalid JSON request body")
	}
	// Reject trailing data after the first JSON value.
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		return errors.New("request body must contain a single JSON object")
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}
