package orders

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"loadtest-lab/internal/obs"
)

type fakeStore struct {
	listFn   func(ctx context.Context, q ListQuery) ([]Order, *Cursor, error)
	createFn func(ctx context.Context, in CreateInput) (Order, error)
	pingErr  error
	lastList ListQuery
	lastIn   CreateInput
}

func (f *fakeStore) List(ctx context.Context, q ListQuery) ([]Order, *Cursor, error) {
	f.lastList = q
	if f.listFn != nil {
		return f.listFn(ctx, q)
	}
	return []Order{}, nil, nil
}

func (f *fakeStore) Create(ctx context.Context, in CreateInput) (Order, error) {
	f.lastIn = in
	if f.createFn != nil {
		return f.createFn(ctx, in)
	}
	return Order{ID: 1, CustomerID: in.CustomerID, AmountCents: in.AmountCents, Currency: in.Currency, Status: in.Status, CreatedAt: time.Now().UTC()}, nil
}

func (f *fakeStore) Ping(ctx context.Context) error { return f.pingErr }

func newTestServer(store StoreAPI) http.Handler {
	log := slog.New(slog.NewJSONHandler(io.Discard, nil))
	return NewHandler(store, obs.New(nil), log).Routes()
}

func TestListAppliesDefaultsAndReturnsPage(t *testing.T) {
	store := &fakeStore{
		listFn: func(ctx context.Context, q ListQuery) ([]Order, *Cursor, error) {
			next := &Cursor{CreatedAt: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC), ID: 7}
			return []Order{{ID: 8, CustomerID: "c", AmountCents: 100, Currency: "USD", Status: StatusPaid}}, next, nil
		},
	}
	srv := newTestServer(store)
	req := httptest.NewRequest(http.MethodGet, "/orders", nil)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if store.lastList.Status != StatusPaid || store.lastList.Limit != DefaultLimit {
		t.Fatalf("defaults not passed to store: %+v", store.lastList)
	}
	var resp struct {
		Items      []Order `json:"items"`
		NextCursor *string `json:"next_cursor"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(resp.Items) != 1 || resp.NextCursor == nil || *resp.NextCursor == "" {
		t.Fatalf("unexpected response: %+v", resp)
	}
	if rec.Header().Get("X-Request-ID") == "" {
		t.Error("X-Request-ID header is missing")
	}
}

func TestListEmptyReturnsEmptyArray(t *testing.T) {
	srv := newTestServer(&fakeStore{})
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/orders?status=shipped&limit=5", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), `"items":[]`) || !strings.Contains(rec.Body.String(), `"next_cursor":null`) {
		t.Fatalf("unexpected body: %s", rec.Body.String())
	}
}

func TestListBadQuery(t *testing.T) {
	srv := newTestServer(&fakeStore{})
	for _, path := range []string{"/orders?status=nope", "/orders?limit=0", "/orders?limit=101", "/orders?cursor=bad"} {
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s: status = %d, want 400", path, rec.Code)
		}
		if !strings.Contains(rec.Body.String(), `"error"`) {
			t.Errorf("%s: missing error body: %s", path, rec.Body.String())
		}
	}
}

func TestListStoreErrorReturns500(t *testing.T) {
	store := &fakeStore{listFn: func(ctx context.Context, q ListQuery) ([]Order, *Cursor, error) {
		return nil, nil, errors.New("db down")
	}}
	srv := newTestServer(store)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/orders", nil))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
}

func TestCreateValidAppliesDefaults(t *testing.T) {
	store := &fakeStore{}
	srv := newTestServer(store)
	body := `{"customer_id":"cust-1","amount_cents":2500}`
	req := httptest.NewRequest(http.MethodPost, "/orders", strings.NewReader(body))
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if store.lastIn.Currency != "USD" || store.lastIn.Status != StatusPending {
		t.Fatalf("defaults not applied: %+v", store.lastIn)
	}
	var out Order
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if out.ID == 0 || out.CustomerID != "cust-1" {
		t.Fatalf("unexpected order: %+v", out)
	}
}

func TestCreateRejectsBadRequests(t *testing.T) {
	srv := newTestServer(&fakeStore{})
	bodies := []string{
		``,
		`not json`,
		`{"customer_id":"c","amount_cents":10,"unknown":true}`,
		`{"customer_id":"","amount_cents":10}`,
		`{"customer_id":"c","amount_cents":0}`,
		`{"customer_id":"c","amount_cents":10,"currency":"US"}`,
		`{"customer_id":"c","amount_cents":10,"status":"bad"}`,
		`{"customer_id":"c","amount_cents":10}{"customer_id":"d","amount_cents":10}`,
	}
	for _, body := range bodies {
		req := httptest.NewRequest(http.MethodPost, "/orders", strings.NewReader(body))
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("body %q: status = %d, want 400 (resp %s)", body, rec.Code, rec.Body.String())
		}
	}
}

func TestHealth(t *testing.T) {
	srv := newTestServer(&fakeStore{})
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"ok"`) {
		t.Fatalf("healthz: status = %d, body = %s", rec.Code, rec.Body.String())
	}

	srv = newTestServer(&fakeStore{pingErr: errors.New("down")})
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("readyz: status = %d, want 503", rec.Code)
	}
}

func TestMetricsEndpoint(t *testing.T) {
	srv := newTestServer(&fakeStore{})
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/orders", nil))
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("metrics status = %d", rec.Code)
	}
	for _, want := range []string{"http_requests_total", "http_request_duration_seconds_bucket", "http_in_flight_requests"} {
		if !strings.Contains(rec.Body.String(), want) {
			t.Errorf("metrics output missing %s", want)
		}
	}
}

func TestMethodNotAllowed(t *testing.T) {
	srv := newTestServer(&fakeStore{})
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodDelete, "/orders", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d, want 405", rec.Code)
	}
}
