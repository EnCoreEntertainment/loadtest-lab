package orders

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/prometheus/client_golang/prometheus/promhttp"

	"loadtest-lab/internal/obs"
)

// StoreAPI is the storage surface used by the HTTP handler.
type StoreAPI interface {
	List(ctx context.Context, q ListQuery) ([]Order, *Cursor, error)
	Create(ctx context.Context, in CreateInput) (Order, error)
	Ping(ctx context.Context) error
}

// Handler serves the public orders API.
type Handler struct {
	store   StoreAPI
	metrics *obs.Metrics
	log     *slog.Logger
}

// NewHandler wires store, metrics and logger.
func NewHandler(store StoreAPI, metrics *obs.Metrics, log *slog.Logger) *Handler {
	return &Handler{store: store, metrics: metrics, log: log}
}

// Routes registers HTTP routes and wraps them with observability middleware.
func (h *Handler) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /orders", h.list)
	mux.HandleFunc("POST /orders", h.create)
	mux.HandleFunc("GET /healthz", h.health)
	mux.HandleFunc("GET /readyz", h.health)
	mux.Handle("GET /metrics", promhttp.HandlerFor(h.metrics.Registry, promhttp.HandlerOpts{}))
	return h.metrics.Middleware(h.log, mux)
}

type listResponse struct {
	Items      []Order `json:"items"`
	NextCursor *string `json:"next_cursor"`
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	qs := r.URL.Query()
	q, err := ParseListQuery(qs.Get("status"), qs.Get("limit"), qs.Get("cursor"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	start := time.Now()
	items, next, err := h.store.List(r.Context(), q)
	h.metrics.DBQueryDuration.WithLabelValues("list").Observe(time.Since(start).Seconds())
	if err != nil {
		h.log.ErrorContext(r.Context(), "list orders failed", "err", err.Error())
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}

	resp := listResponse{Items: items}
	if next != nil {
		c := next.Encode()
		resp.NextCursor = &c
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *Handler) create(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()

	var in CreateInput
	if err := dec.Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body: "+err.Error())
		return
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		writeError(w, http.StatusBadRequest, "invalid json body: expected a single object")
		return
	}
	if err := in.NormalizeAndValidate(); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	start := time.Now()
	order, err := h.store.Create(r.Context(), in)
	h.metrics.DBQueryDuration.WithLabelValues("create").Observe(time.Since(start).Seconds())
	if err != nil {
		h.log.ErrorContext(r.Context(), "create order failed", "err", err.Error())
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	writeJSON(w, http.StatusCreated, order)
}

func (h *Handler) health(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := h.store.Ping(ctx); err != nil {
		h.log.ErrorContext(r.Context(), "health check failed", "err", err.Error())
		writeError(w, http.StatusServiceUnavailable, "database unavailable")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
