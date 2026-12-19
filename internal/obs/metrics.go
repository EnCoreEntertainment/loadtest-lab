// Package obs provides Prometheus metrics and HTTP observability middleware.
package obs

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
)

// Metrics holds the Prometheus registry and application collectors.
type Metrics struct {
	Registry        *prometheus.Registry
	RequestsTotal   *prometheus.CounterVec
	RequestDuration *prometheus.HistogramVec
	InFlight        prometheus.Gauge
	DBQueryDuration *prometheus.HistogramVec
}

var durationBuckets = []float64{
	0.001, 0.0025, 0.005, 0.01, 0.025, 0.05, 0.1, 0.2, 0.4, 0.8, 1.6, 3.2, 6.4,
}

// New builds a registry with Go/process collectors, HTTP and DB metrics.
// db may be nil (unit tests), in which case pool metrics are omitted.
func New(db *sql.DB) *Metrics {
	reg := prometheus.NewRegistry()
	m := &Metrics{
		Registry: reg,
		RequestsTotal: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "http_requests_total",
			Help: "Total number of HTTP requests handled by the target.",
		}, []string{"method", "route", "status"}),
		RequestDuration: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name:    "http_request_duration_seconds",
			Help:    "HTTP request latency in seconds.",
			Buckets: durationBuckets,
		}, []string{"method", "route"}),
		InFlight: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "http_in_flight_requests",
			Help: "Number of HTTP requests currently being served.",
		}),
		DBQueryDuration: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name:    "db_query_duration_seconds",
			Help:    "Database query latency in seconds.",
			Buckets: durationBuckets,
		}, []string{"op"}),
	}
	reg.MustRegister(
		collectors.NewGoCollector(),
		collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}),
		m.RequestsTotal,
		m.RequestDuration,
		m.InFlight,
		m.DBQueryDuration,
	)
	if db != nil {
		// Pre-initialize pool gauges/counters so graphs have series before traffic.
		reg.MustRegister(newDBStatsCollector(db))
	}
	return m
}

// Route normalizes paths to bounded label values.
func Route(path string) string {
	switch path {
	case "/orders", "/healthz", "/readyz", "/metrics":
		return path
	default:
		return "other"
	}
}

type statusRecorder struct {
	http.ResponseWriter
	status int
	bytes  int
}

func (r *statusRecorder) WriteHeader(code int) {
	if r.status == 0 {
		r.status = code
	}
	r.ResponseWriter.WriteHeader(code)
}

func (r *statusRecorder) Write(b []byte) (int, error) {
	if r.status == 0 {
		r.status = http.StatusOK
	}
	n, err := r.ResponseWriter.Write(b)
	r.bytes += n
	return n, err
}

// Middleware records latency/status metrics and emits one structured log line
// per request. /metrics scrapes are excluded from request counters.
func (m *Metrics) Middleware(log *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/metrics" {
			next.ServeHTTP(w, r)
			return
		}
		start := time.Now()
		m.InFlight.Inc()
		defer m.InFlight.Dec()

		reqID := r.Header.Get("X-Request-ID")
		if reqID == "" {
			reqID = newRequestID()
		}
		w.Header().Set("X-Request-ID", reqID)

		rec := &statusRecorder{ResponseWriter: w}
		next.ServeHTTP(rec, r)
		if rec.status == 0 {
			rec.status = http.StatusOK
		}
		elapsed := time.Since(start)
		route := Route(r.URL.Path)
		status := strconv.Itoa(rec.status)

		m.RequestsTotal.WithLabelValues(r.Method, route, status).Inc()
		m.RequestDuration.WithLabelValues(r.Method, route).Observe(elapsed.Seconds())

		log.LogAttrs(r.Context(), slog.LevelInfo, "http request",
			slog.String("request_id", reqID),
			slog.String("method", r.Method),
			slog.String("route", route),
			slog.String("path", r.URL.Path),
			slog.Int("status", rec.status),
			slog.Float64("duration_ms", float64(elapsed.Microseconds())/1000),
			slog.Int("bytes", rec.bytes),
			slog.String("remote", r.RemoteAddr),
		)
	})
}

func newRequestID() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return strconv.FormatInt(time.Now().UnixNano(), 16)
	}
	return hex.EncodeToString(b[:])
}

var (
	poolDescMaxOpen = prometheus.NewDesc(
		"db_pool_max_open_connections", "Configured maximum number of open DB connections.", nil, nil)
	poolDescConnections = prometheus.NewDesc(
		"db_pool_connections", "Current DB pool connections by state.", []string{"state"}, nil)
	poolDescWaitTotal = prometheus.NewDesc(
		"db_pool_wait_total", "Total number of requests that waited for a free DB connection.", nil, nil)
	poolDescWaitDuration = prometheus.NewDesc(
		"db_pool_wait_duration_seconds_total", "Total time requests spent waiting for a free DB connection.", nil, nil)
	poolDescClosed = prometheus.NewDesc(
		"db_pool_closed_total", "Total closed DB connections by reason.", []string{"reason"}, nil)
)

type dbStatsCollector struct{ db *sql.DB }

func newDBStatsCollector(db *sql.DB) prometheus.Collector {
	return &dbStatsCollector{db: db}
}

func (c *dbStatsCollector) Describe(ch chan<- *prometheus.Desc) {
	ch <- poolDescMaxOpen
	ch <- poolDescConnections
	ch <- poolDescWaitTotal
	ch <- poolDescWaitDuration
	ch <- poolDescClosed
}

func (c *dbStatsCollector) Collect(ch chan<- prometheus.Metric) {
	s := c.db.Stats()
	ch <- prometheus.MustNewConstMetric(poolDescMaxOpen, prometheus.GaugeValue, float64(s.MaxOpenConnections))
	ch <- prometheus.MustNewConstMetric(poolDescConnections, prometheus.GaugeValue, float64(s.OpenConnections), "open")
	ch <- prometheus.MustNewConstMetric(poolDescConnections, prometheus.GaugeValue, float64(s.InUse), "in_use")
	ch <- prometheus.MustNewConstMetric(poolDescConnections, prometheus.GaugeValue, float64(s.Idle), "idle")
	ch <- prometheus.MustNewConstMetric(poolDescWaitTotal, prometheus.CounterValue, float64(s.WaitCount))
	ch <- prometheus.MustNewConstMetric(poolDescWaitDuration, prometheus.CounterValue, s.WaitDuration.Seconds())
	ch <- prometheus.MustNewConstMetric(poolDescClosed, prometheus.CounterValue, float64(s.MaxIdleClosed), "max_idle")
	ch <- prometheus.MustNewConstMetric(poolDescClosed, prometheus.CounterValue, float64(s.MaxIdleTimeClosed), "max_idle_time")
	ch <- prometheus.MustNewConstMetric(poolDescClosed, prometheus.CounterValue, float64(s.MaxLifetimeClosed), "max_lifetime")
}
