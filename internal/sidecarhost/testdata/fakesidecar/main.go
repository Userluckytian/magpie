// fakesidecar is a tiny test-only provider-serve binary built into a temp
// folder by internal/sidecarhost tests. It never talks to the network
// outside its own 127.0.0.1 HTTP listener.
package main

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

type fakeConfig struct {
	Mode           string   `json:"mode"`
	Models         []string `json:"models"`
	NeedConfigMs   int      `json:"needConfigMs"`
	CrashAfterMs   int      `json:"crashAfterMs"`
	WithGrandchild bool     `json:"withGrandchild"`
}

func emit(v any) {
	b, _ := json.Marshal(v)
	_, _ = os.Stdout.Write(append(b, '\n'))
}

func main() {
	if len(os.Args) >= 2 && os.Args[1] == "--fake-grandchild" {
		runGrandchild()
		return
	}
	dir := os.Getenv("PROVIDER_DIR")
	tok := os.Getenv("PLUGIN_AUTH_TOKEN")
	// record one spawn per process in start-count.txt
	if f, err := os.OpenFile(filepath.Join(dir, "start-count.txt"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644); err == nil {
		_, _ = f.WriteString("1\n")
		_ = f.Close()
	}

	cfg := fakeConfig{Mode: "ready", Models: []string{"m1", "m2"}}
	if b, err := os.ReadFile(filepath.Join(dir, "fake-config.json")); err == nil {
		_ = json.Unmarshal(b, &cfg)
	}
	if cfg.Mode == "" {
		cfg.Mode = "ready"
	}
	if len(cfg.Models) == 0 {
		cfg.Models = []string{"m1", "m2"}
	}

	port := 0
	for i := 1; i+1 < len(os.Args); i++ {
		if os.Args[i] == "--port" {
			port, _ = strconv.Atoi(os.Args[i+1])
		}
	}
	id := filepath.Base(dir)

	switch cfg.Mode {
	case "earlyexit":
		os.Exit(7)
	case "fatal":
		emit(map[string]any{"state": "fatal", "id": id, "error": "broken fake config"})
		time.Sleep(50 * time.Millisecond)
		os.Exit(2)
	}

	ln, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(port))
	if err != nil {
		emit(map[string]any{"state": "fatal", "id": id, "error": "listen failed"})
		os.Exit(3)
	}
	actualPort := ln.Addr().(*net.TCPAddr).Port
	go serveHTTP(ln, tok, actualPort, cfg.Models, dir)

	ready := map[string]any{"state": "ready", "port": actualPort, "auth": tok, "id": id, "version": "test"}

	switch cfg.Mode {
	case "badauth":
		ready["auth"] = "wrong-token"
		emit(ready)
	case "need_config":
		emit(map[string]any{"state": "need_config", "port": actualPort, "auth": tok, "id": id, "hint": "please set upstream key"})
		ms := cfg.NeedConfigMs
		if ms <= 0 {
			ms = 200
		}
		time.Sleep(time.Duration(ms) * time.Millisecond)
		emit(ready)
	case "noisy":
		fmt.Fprintln(os.Stdout, "plain text log that is not json")
		emit(map[string]any{"state": "panel_ready", "url": "http://127.0.0.1:1/"})
		line := "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef\n"
		for i := 0; i < 3200; i++ { // ~200 KB stderr, blocks if host doesn't drain
			fmt.Fprint(os.Stderr, line)
		}
		emit(ready)
		go func() {
			for i := 0; i < 10; i++ {
				time.Sleep(30 * time.Millisecond)
				emit(map[string]any{"state": "heartbeat", "n": i})
			}
		}()
	default: // ready / crash
		emit(ready)
	}

	if cfg.WithGrandchild {
		exe, _ := os.Executable()
		gf := filepath.Join(dir, "grandchild.json")
		env := append(os.Environ(), "FAKE_GRAND_FILE="+gf)
		p, err := os.StartProcess(exe, []string{exe, "--fake-grandchild"}, &os.ProcAttr{Files: []*os.File{os.Stdin, os.Stdout, os.Stderr}, Env: env})
		if err == nil {
			_ = p.Release()
		}
	}

	if cfg.Mode == "crash" {
		ms := cfg.CrashAfterMs
		if ms <= 0 {
			ms = 250
		}
		time.Sleep(time.Duration(ms) * time.Millisecond)
		os.Exit(9)
	}
	select {}
}

func serveHTTP(ln net.Listener, tok string, port int, models []string, dir string) {
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/models", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+tok {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":{"message":"unauthorized"}}`))
			return
		}
		data := make([]map[string]any, 0, len(models))
		for _, m := range models {
			data = append(data, map[string]any{"id": m})
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"object": "list", "data": data})
	})
	mux.HandleFunc("/v1/chat/completions", func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		if auth != "Bearer "+tok {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		model, _ := body["model"].(string)
		rec, _ := json.Marshal(map[string]any{"model": model, "auth": auth, "port": port})
		if f, err := os.OpenFile(filepath.Join(dir, "chat-requests.jsonl"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644); err == nil {
			_, _ = f.Write(append(rec, '\n'))
			_ = f.Close()
		}
		if stream, _ := body["stream"].(bool); stream {
			w.Header().Set("Content-Type", "text/event-stream")
			w.WriteHeader(http.StatusOK)
			_, _ = fmt.Fprintf(w, "data: {\"id\":\"chatcmpl-fake\",\"object\":\"chat.completion.chunk\",\"created\":1,\"model\":%q,\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"content\":\"ok\"}}]}\n\n", model)
			_, _ = fmt.Fprint(w, "data: {\"id\":\"chatcmpl-fake\",\"object\":\"chat.completion.chunk\",\"created\":1,\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}]}\n\n")
			_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
			if f, ok := w.(http.Flusher); ok {
				f.Flush()
			}
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id": "chatcmpl-fake", "object": "chat.completion", "created": 1, "model": model,
			"choices": []map[string]any{{"index": 0, "message": map[string]any{"role": "assistant", "content": "ok"}, "finish_reason": "stop"}},
		})
	})
	_ = http.Serve(ln, mux)
}

func runGrandchild() {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		os.Exit(4)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			_ = c.Close()
		}
	}()
	gf := os.Getenv("FAKE_GRAND_FILE")
	if gf != "" {
		b, _ := json.Marshal(map[string]any{"port": port, "pid": os.Getpid()})
		_ = os.WriteFile(gf, b, 0o644)
	}
	select {}
}
