// Package api implements the REST API and serves the embedded web UI
// for the Intercept proxy dashboard.
package api

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/mrceha/intercept/internal/store"
	"github.com/mrceha/intercept/web"
)

// Server provides the web UI and REST API.
type Server struct {
	addr  string
	store *store.Store
	mux   *http.ServeMux
}

// New creates an API server instance.
func New(addr string, s *store.Store) *http.Server {
	srv := &Server{
		addr:  addr,
		store: s,
		mux:   http.NewServeMux(),
	}
	srv.routes()
	return &http.Server{
		Addr:    addr,
		Handler: srv.mux,
	}
}

func (s *Server) routes() {
	// API endpoints
	s.mux.HandleFunc("/api/requests", s.handleRequests)
	s.mux.HandleFunc("/api/requests/", s.handleRequestByID)
	s.mux.HandleFunc("/api/stream", s.handleSSE)
	s.mux.HandleFunc("/api/clear", s.handleClear)
	s.mux.HandleFunc("/api/repeat", s.handleRepeat)
	s.mux.HandleFunc("/api/decode", s.handleDecode)
	s.mux.HandleFunc("/api/stats", s.handleStats)

	// Serve embedded web UI
	s.mux.Handle("/", http.FileServer(http.FS(web.StaticFiles())))
}

// GET /api/requests?search=&method=&status=
func (s *Server) handleRequests(w http.ResponseWriter, r *http.Request) {
	setCORS(w)
	query := r.URL.Query()

	var entries []store.Entry
	if search := query.Get("search"); search != "" {
		entries = s.store.Search(search)
	} else {
		method := query.Get("method")
		status, _ := strconv.Atoi(query.Get("status"))
		if method != "" || status > 0 {
			entries = s.store.Filter(method, status)
		} else {
			entries = s.store.All()
		}
	}

	writeJSON(w, entries)
}

// GET /api/requests/{id}
func (s *Server) handleRequestByID(w http.ResponseWriter, r *http.Request) {
	setCORS(w)
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/api/requests/"), "/")
	id, err := strconv.Atoi(parts[0])
	if err != nil {
		http.Error(w, "Invalid ID", http.StatusBadRequest)
		return
	}

	entry, ok := s.store.Get(id)
	if !ok {
		http.Error(w, "Not found", http.StatusNotFound)
		return
	}
	writeJSON(w, entry)
}

// GET /api/stream — Server-Sent Events for real-time request feed
func (s *Server) handleSSE(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "Streaming not supported", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("Access-Control-Allow-Origin", "*")

	ch := s.store.Subscribe()
	defer s.store.Unsubscribe(ch)

	for {
		select {
		case entry := <-ch:
			data, _ := json.Marshal(entry)
			fmt.Fprintf(w, "data: %s\n\n", data)
			flusher.Flush()
		case <-r.Context().Done():
			return
		}
	}
}

// POST /api/clear
func (s *Server) handleClear(w http.ResponseWriter, r *http.Request) {
	setCORS(w)
	if r.Method == http.MethodOptions {
		return
	}
	s.store.Clear()
	writeJSON(w, map[string]string{"status": "cleared"})
}

// POST /api/repeat — Replay a request with optional modifications
func (s *Server) handleRepeat(w http.ResponseWriter, r *http.Request) {
	setCORS(w)
	if r.Method == http.MethodOptions {
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "POST required", http.StatusMethodNotAllowed)
		return
	}

	var req struct {
		Method  string            `json:"method"`
		URL     string            `json:"url"`
		Headers map[string]string `json:"headers"`
		Body    string            `json:"body"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	// Build and send the request
	httpReq, err := http.NewRequest(req.Method, req.URL, strings.NewReader(req.Body))
	if err != nil {
		http.Error(w, "Invalid request: "+err.Error(), http.StatusBadRequest)
		return
	}
	for k, v := range req.Headers {
		httpReq.Header.Set(k, v)
	}

	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(httpReq)
	if err != nil {
		writeJSON(w, map[string]string{"error": err.Error()})
		return
	}
	defer resp.Body.Close()

	var body strings.Builder
	io.Copy(&body, resp.Body)

	result := map[string]interface{}{
		"status_code": resp.StatusCode,
		"headers":     flattenHTTPHeaders(resp.Header),
		"body":        body.String(),
	}
	writeJSON(w, result)
}

// POST /api/decode — Encode/decode utility
func (s *Server) handleDecode(w http.ResponseWriter, r *http.Request) {
	setCORS(w)
	if r.Method == http.MethodOptions {
		return
	}

	var req struct {
		Input string `json:"input"`
		Type  string `json:"type"` // "base64_decode", "base64_encode", "url_decode", "url_encode", "hex_decode", "hex_encode"
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid body", http.StatusBadRequest)
		return
	}

	result := decode(req.Input, req.Type)
	writeJSON(w, map[string]string{"result": result})
}

// GET /api/stats
func (s *Server) handleStats(w http.ResponseWriter, r *http.Request) {
	setCORS(w)
	entries := s.store.All()

	methods := map[string]int{}
	statuses := map[int]int{}
	hosts := map[string]int{}
	totalSize := 0

	for _, e := range entries {
		methods[e.Method]++
		statuses[e.StatusCode]++
		hosts[e.Host]++
		totalSize += e.ResSize
	}

	writeJSON(w, map[string]interface{}{
		"total":      len(entries),
		"methods":    methods,
		"statuses":   statuses,
		"hosts":      hosts,
		"total_size": totalSize,
	})
}

// -- Helpers ------------------------------------------------------------------

func setCORS(w http.ResponseWriter) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
}

func writeJSON(w http.ResponseWriter, data interface{}) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(data)
}

func flattenHTTPHeaders(h http.Header) map[string]string {
	flat := make(map[string]string)
	for k, vv := range h {
		flat[k] = strings.Join(vv, "; ")
	}
	return flat
}
