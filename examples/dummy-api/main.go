// Dummy API for testing FluxProbe locally.
//
// Endpoints:
//   GET  /health                 always 200, ~1ms
//   GET  /slow?ms=200            sleeps the given milliseconds before responding
//   GET  /flaky?error_rate=0.05  responds with 500 with the given probability (default 5%)
//   GET  /payload?kb=4           returns a body of approximately N kilobytes
//   POST /echo                   echoes the body back as JSON
//
// Run: go run ./examples/dummy-api  (default :8080)
//      PORT=9000 go run ./examples/dummy-api
package main

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"math/big"
	"net/http"
	"os"
	"strconv"
	"time"
)

func main() {
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/health", health)
	mux.HandleFunc("/slow", slow)
	mux.HandleFunc("/flaky", flaky)
	mux.HandleFunc("/payload", payload)
	mux.HandleFunc("/echo", echo)
	mux.HandleFunc("/", index)

	addr := ":" + port
	log.Printf("dummy-api listening on http://localhost%s", addr)
	srv := &http.Server{
		Addr:              addr,
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}
	if err := srv.ListenAndServe(); err != nil {
		log.Fatalf("listen: %v", err)
	}
}

func index(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	fmt.Fprintln(w, "FluxProbe dummy API")
	fmt.Fprintln(w, "  GET  /health")
	fmt.Fprintln(w, "  GET  /slow?ms=200")
	fmt.Fprintln(w, "  GET  /flaky?error_rate=0.05")
	fmt.Fprintln(w, "  GET  /payload?kb=4")
	fmt.Fprintln(w, "  POST /echo")
}

func health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "time": time.Now().UTC()})
}

func slow(w http.ResponseWriter, r *http.Request) {
	ms, _ := strconv.Atoi(r.URL.Query().Get("ms"))
	if ms < 0 || ms > 30_000 {
		http.Error(w, "ms must be between 0 and 30000", http.StatusBadRequest)
		return
	}
	if ms == 0 {
		ms = 200
	}
	time.Sleep(time.Duration(ms) * time.Millisecond)
	writeJSON(w, http.StatusOK, map[string]any{"slept_ms": ms})
}

func flaky(w http.ResponseWriter, r *http.Request) {
	rate, err := strconv.ParseFloat(r.URL.Query().Get("error_rate"), 64)
	if err != nil || rate < 0 || rate > 1 {
		rate = 0.05
	}
	if randFloat() < rate {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "synthetic failure"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func payload(w http.ResponseWriter, r *http.Request) {
	kb, _ := strconv.Atoi(r.URL.Query().Get("kb"))
	if kb <= 0 {
		kb = 4
	}
	if kb > 1024 {
		http.Error(w, "kb capped at 1024", http.StatusBadRequest)
		return
	}
	buf := make([]byte, kb*1024)
	for i := range buf {
		buf[i] = 'a' + byte(i%26)
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(buf)
}

func echo(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil {
		http.Error(w, "read body: "+err.Error(), http.StatusBadRequest)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"received_bytes": len(body),
		"received":       string(body),
	})
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

// randFloat returns a uniform float in [0, 1) using crypto/rand so we don't
// need a global rand seed.
func randFloat() float64 {
	n, err := rand.Int(rand.Reader, big.NewInt(1<<53))
	if err != nil {
		return 0.5
	}
	return float64(n.Int64()) / float64(1<<53)
}
