package main

import (
	"database/sql"
	"encoding/json"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func TestWebhookFlow(t *testing.T) {
	db := testDB(t)
	a := &app{db: db}

	req := httptest.NewRequest(http.MethodPost, "/api/webhook/order/success", strings.NewReader(`{"event":"created"}`))
	req.Header.Set("X-WH-Request-Id", "550e8400-e29b-41d4-a716-446655440000")
	req.Header.Set("X-HW-webhook-time", "2026-06-04T12:00:00Z")

	rr := httptest.NewRecorder()
	a.acceptWebhook(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("success status = %d, want %d", rr.Code, http.StatusOK)
	}

	req = httptest.NewRequest(http.MethodPost, "/api/webhook/order/fail", strings.NewReader(`{"event":"failed"}`))
	rr = httptest.NewRecorder()
	a.acceptWebhook(rr, req)

	if rr.Code != http.StatusInternalServerError {
		t.Fatalf("fail status = %d, want %d", rr.Code, http.StatusInternalServerError)
	}

	req = httptest.NewRequest(http.MethodGet, "/api/requests?q=550e8400-e29b-41d4-a716-446655440000&page=1&page_size=10", nil)
	rr = httptest.NewRecorder()
	a.listRequests(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("list status = %d, want %d", rr.Code, http.StatusOK)
	}
	var result listRequestsResponse
	if err := json.Unmarshal(rr.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.Total != 1 || result.Page != 1 || result.PageSize != 10 || result.TotalPages != 1 {
		t.Fatalf("unexpected pagination: %+v", result)
	}
	if len(result.Items) != 1 {
		t.Fatalf("records len = %d, want 1: %s", len(result.Items), rr.Body.String())
	}
	if !strings.Contains(string(result.Items[0].Headers), "X-Wh-Request-Id") ||
		!strings.Contains(string(result.Items[0].Headers), "X-Hw-Webhook-Time") ||
		result.Items[0].Body != `{"event":"created"}` {
		t.Fatalf("list response does not include saved header and body: %+v", result.Items[0])
	}
	if strings.Contains(result.Items[0].Body, "failed") {
		t.Fatalf("search response unexpectedly includes non-matching request: %+v", result.Items[0])
	}
}

func TestListRequestsPagination(t *testing.T) {
	db := testDB(t)
	a := &app{db: db}

	for i := range 3 {
		req := httptest.NewRequest(http.MethodPost, "/api/webhook/order/success", strings.NewReader(`{"event":"created"}`))
		req.Header.Set("X-WH-Request-Id", "550e8400-e29b-41d4-a716-44665544000"+string(rune('0'+i)))

		rr := httptest.NewRecorder()
		a.acceptWebhook(rr, req)
		if rr.Code != http.StatusOK {
			t.Fatalf("insert request %d status = %d", i, rr.Code)
		}
	}

	req := httptest.NewRequest(http.MethodGet, "/api/requests?page=2&page_size=2", nil)
	rr := httptest.NewRecorder()
	a.listRequests(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("list status = %d, want %d", rr.Code, http.StatusOK)
	}

	var result listRequestsResponse
	if err := json.Unmarshal(rr.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.Page != 2 || result.PageSize != 2 || result.Total != 3 || result.TotalPages != 2 {
		t.Fatalf("unexpected pagination: %+v", result)
	}
	if len(result.Items) != 1 {
		t.Fatalf("items len = %d, want 1", len(result.Items))
	}
}

func TestWebhookUnknownSuffix(t *testing.T) {
	db := testDB(t)
	a := &app{db: db}

	req := httptest.NewRequest(http.MethodPost, "/api/webhook/order/unknown", strings.NewReader(`{}`))
	rr := httptest.NewRecorder()
	a.acceptWebhook(rr, req)

	if rr.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want %d", rr.Code, http.StatusNotFound)
	}
}

func TestUIEmbeddedFiles(t *testing.T) {
	staticUI, err := fs.Sub(uiFiles, "ui")
	if err != nil {
		t.Fatal(err)
	}

	handler := http.StripPrefix("/ui/", http.FileServerFS(staticUI))
	req := httptest.NewRequest(http.MethodGet, "/ui/", nil)
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rr.Code, http.StatusOK)
	}
	if !strings.Contains(rr.Body.String(), "Webhook Receiver") {
		t.Fatalf("ui response does not include expected title: %s", rr.Body.String())
	}
}

func testDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := openDB(filepath.Join(t.TempDir(), "webhooks.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = db.Close()
	})
	return db
}
