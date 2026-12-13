package cli

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"synocli/internal/config"
)

// A successful upload must survive a later session expiry without being sent
// twice. Either resuming at b.txt or returning a partial failure is acceptable.
func TestRecursiveUploadDoesNotReplayCompletedFiles(t *testing.T) {
	var firstUploads, secondUploads atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("/webapi/query.cgi", func(w http.ResponseWriter, r *http.Request) {
		writeOK(w, map[string]any{})
	})
	mux.HandleFunc("/webapi/auth.cgi", func(w http.ResponseWriter, r *http.Request) {
		writeOK(w, map[string]any{"sid": "fresh"})
	})
	mux.HandleFunc("/webapi/entry.cgi", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeOK(w, map[string]any{"files": []any{map[string]any{"isdir": true}}})
			return
		}
		file, header, err := r.FormFile("file")
		if err != nil {
			t.Errorf("parse upload: %v", err)
			writeErrCode(w, 101)
			return
		}
		_ = file.Close()
		switch header.Filename {
		case "a.txt":
			firstUploads.Add(1)
		case "b.txt":
			secondUploads.Add(1)
			if r.URL.Query().Get("_sid") == "old" {
				writeErrCode(w, 119)
				return
			}
		default:
			t.Errorf("unexpected filename %q", header.Filename)
		}
		writeOK(w, map[string]any{"done": true})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	cfg := writeTestConfig(t, t.TempDir(), "endpoint="+srv.URL, "user=test", "password=dummy", "reuse_session=true")
	cached := config.Session{SID: "old", Endpoint: srv.URL, User: "test"}
	if err := config.WriteSession(config.SessionPathFromConfig(cfg), cached); err != nil {
		t.Fatal(err)
	}
	src := t.TempDir()
	for _, name := range []string{"a.txt", "b.txt"} {
		if err := os.WriteFile(filepath.Join(src, name), []byte("ok"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	_, _, err := runCLI(t, "--config", cfg, "--json", "fs", "upload", src, "/demo")
	if secondUploads.Load() == 0 {
		t.Fatalf("second upload never reached: %v", err)
	}
	if err == nil && secondUploads.Load() < 2 {
		t.Fatal("reported success before completing the second file")
	}
	if got := firstUploads.Load(); got != 1 {
		t.Fatalf("a.txt sent %d times, want 1", got)
	}
}
