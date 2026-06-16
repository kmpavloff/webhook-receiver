package main

import (
	"context"
	"database/sql"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path"
	"strconv"
	"strings"
	"syscall"
	"time"

	_ "modernc.org/sqlite"
)

//go:embed ui/*
var uiFiles embed.FS

const maxBodyBytes = 10 << 20

type app struct {
	db     *sql.DB
	logger *slog.Logger
}

type webhookRecord struct {
	ID           int64           `json:"id"`
	ReceivedAt   string          `json:"received_at"`
	Method       string          `json:"method"`
	Path         string          `json:"path"`
	Query        string          `json:"query"`
	Headers      json.RawMessage `json:"headers"`
	Body         string          `json:"body"`
	ResponseCode int             `json:"response_code"`
	ResponseBody string          `json:"response_body"`
}

type listRequestsResponse struct {
	Items      []webhookRecord `json:"items"`
	Page       int             `json:"page"`
	PageSize   int             `json:"page_size"`
	Total      int             `json:"total"`
	TotalPages int             `json:"total_pages"`
}

func main() {
	logger := slog.New(slog.NewTextHandler(os.Stdout, nil))

	addr := getenv("ADDR", ":8080")
	dbPath := getenv("DB_PATH", "/data/webhooks.db")

	db, err := openDB(dbPath)
	if err != nil {
		logger.Error("open database", "error", err)
		os.Exit(1)
	}
	defer db.Close()

	a := &app{db: db, logger: logger}
	staticUI, err := fs.Sub(uiFiles, "ui")
	if err != nil {
		logger.Error("open embedded ui", "error", err)
		os.Exit(1)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", a.health)
	mux.HandleFunc("GET /api/requests", a.listRequests)
	mux.HandleFunc("/api/webhook/", a.acceptWebhook)
	mux.Handle("/ui/", http.StripPrefix("/ui/", http.FileServerFS(staticUI)))
	mux.HandleFunc("GET /ui", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/ui/", http.StatusMovedPermanently)
	})

	server := &http.Server{
		Addr:              addr,
		Handler:           requestLogMiddleware(logger, mux),
		ReadHeaderTimeout: 5 * time.Second,
	}

	go func() {
		logger.Info("server started", "addr", addr, "db", dbPath)
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("server failed", "error", err)
			os.Exit(1)
		}
	}()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	<-ctx.Done()

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := server.Shutdown(shutdownCtx); err != nil {
		logger.Error("server shutdown", "error", err)
	}
}

func openDB(dbPath string) (*sql.DB, error) {
	if dir := path.Dir(dbPath); dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, err
		}
	}

	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)

	if _, err := db.Exec(`
CREATE TABLE IF NOT EXISTS webhook_requests (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	received_at TEXT NOT NULL,
	method TEXT NOT NULL,
	path TEXT NOT NULL,
	query TEXT NOT NULL,
	headers_json TEXT NOT NULL,
	body TEXT NOT NULL,
	response_code INTEGER NOT NULL,
	response_body TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_webhook_requests_received_at
	ON webhook_requests(received_at DESC);
`); err != nil {
		_ = db.Close()
		return nil, err
	}

	return db, nil
}

func (a *app) health(w http.ResponseWriter, r *http.Request) {
	if err := a.db.PingContext(r.Context()); err != nil {
		http.Error(w, "database unavailable", http.StatusServiceUnavailable)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *app) acceptWebhook(w http.ResponseWriter, r *http.Request) {
	if !strings.HasPrefix(r.URL.Path, "/api/webhook/") {
		http.NotFound(w, r)
		return
	}

	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	if err != nil {
		http.Error(w, "request body is too large", http.StatusRequestEntityTooLarge)
		return
	}

	status, responseBody, ok := webhookResponse(r.URL.Path)
	if !ok {
		http.NotFound(w, r)
		return
	}

	headersJSON, err := json.Marshal(r.Header)
	if err != nil {
		http.Error(w, "cannot serialize headers", http.StatusInternalServerError)
		return
	}

	receivedAt := time.Now().UTC().Format(time.RFC3339Nano)
	if _, err := a.db.ExecContext(
		r.Context(),
		`INSERT INTO webhook_requests
			(received_at, method, path, query, headers_json, body, response_code, response_body)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		receivedAt,
		r.Method,
		r.URL.Path,
		r.URL.RawQuery,
		string(headersJSON),
		string(body),
		status,
		responseBody,
	); err != nil {
		a.logger.Error("insert webhook request", "error", err)
		http.Error(w, "cannot save request", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(responseBody))
}

func webhookResponse(requestPath string) (int, string, bool) {
	switch {
	case strings.HasSuffix(requestPath, "success"):
		return http.StatusOK, "OK\n", true
	case strings.HasSuffix(requestPath, "fail"):
		return http.StatusInternalServerError, "FAIL\n", true
	default:
		return 0, "", false
	}
}

func (a *app) listRequests(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	page := parsePositiveInt(r.URL.Query().Get("page"), 1)
	pageSize := parsePositiveInt(r.URL.Query().Get("page_size"), 25)
	if pageSize > 100 {
		pageSize = 100
	}
	offset := (page - 1) * pageSize

	var (
		rows  *sql.Rows
		err   error
		total int
	)
	if q == "" {
		if err := a.db.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM webhook_requests`).Scan(&total); err != nil {
			http.Error(w, "cannot count requests", http.StatusInternalServerError)
			return
		}
		rows, err = a.db.QueryContext(r.Context(), `
SELECT id, received_at, method, path, query, headers_json, body, response_code, response_body
FROM webhook_requests
ORDER BY received_at DESC, id DESC
LIMIT ? OFFSET ?`, pageSize, offset)
	} else {
		needle := fmt.Sprintf("%%%s%%", q)
		if err := a.db.QueryRowContext(r.Context(), `
SELECT COUNT(*)
FROM webhook_requests
WHERE headers_json LIKE ? OR body LIKE ?`, needle, needle).Scan(&total); err != nil {
			http.Error(w, "cannot count requests", http.StatusInternalServerError)
			return
		}
		rows, err = a.db.QueryContext(r.Context(), `
SELECT id, received_at, method, path, query, headers_json, body, response_code, response_body
FROM webhook_requests
WHERE headers_json LIKE ? OR body LIKE ?
ORDER BY received_at DESC, id DESC
LIMIT ? OFFSET ?`, needle, needle, pageSize, offset)
	}
	if err != nil {
		http.Error(w, "cannot query requests", http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	records := make([]webhookRecord, 0)
	for rows.Next() {
		var headers string
		var rec webhookRecord
		if err := rows.Scan(
			&rec.ID,
			&rec.ReceivedAt,
			&rec.Method,
			&rec.Path,
			&rec.Query,
			&headers,
			&rec.Body,
			&rec.ResponseCode,
			&rec.ResponseBody,
		); err != nil {
			http.Error(w, "cannot read requests", http.StatusInternalServerError)
			return
		}
		rec.Headers = json.RawMessage(headers)
		records = append(records, rec)
	}
	if err := rows.Err(); err != nil {
		http.Error(w, "cannot read requests", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(listRequestsResponse{
		Items:      records,
		Page:       page,
		PageSize:   pageSize,
		Total:      total,
		TotalPages: totalPages(total, pageSize),
	})
}

func parsePositiveInt(value string, fallback int) int {
	if value == "" {
		return fallback
	}
	parsed, err := strconv.Atoi(value)
	if err != nil || parsed < 1 {
		return fallback
	}
	return parsed
}

func totalPages(total, pageSize int) int {
	if total == 0 {
		return 1
	}
	return (total + pageSize - 1) / pageSize
}

func requestLogMiddleware(logger *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		next.ServeHTTP(w, r)
		logger.Info("request", "method", r.Method, "path", r.URL.Path, "duration", time.Since(start))
	})
}

func getenv(key, fallback string) string {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback
	}
	return value
}
