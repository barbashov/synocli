package filestation

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestTransferIdleTimeout(t *testing.T) {
	for _, stall := range []bool{false, true} {
		t.Run(fmt.Sprint(stall), func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/octet-stream")
				for range 10 {
					_, _ = w.Write([]byte("x"))
					w.(http.Flusher).Flush()
					if stall {
						<-r.Context().Done()
						return
					}
					time.Sleep(30 * time.Millisecond)
				}
			}))
			defer srv.Close()
			hc := srv.Client()
			hc.Timeout = 150 * time.Millisecond
			c, err := NewClient(srv.URL, "s", hc, nil)
			if err != nil {
				t.Fatal(err)
			}
			resp, err := c.Download(t.Context(), nil)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = resp.Body.Close() }()
			data, err := io.ReadAll(resp.Body)
			if stall {
				if !errors.Is(err, context.DeadlineExceeded) {
					t.Fatalf("expected idle timeout: %v", err)
				}
			} else if err != nil || len(data) != 10 {
				t.Fatalf("transfer aborted at %d: %v", len(data), err)
			}
		})
	}
}

func TestDeleteRequiresFileEvidence(t *testing.T) {
	for _, files := range []string{"[]", "[{}]", "[{\"isdir\":\"true\"}]", "[{\"isdir\":false,\"code\":407}]"} {
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = fmt.Fprintf(w, "{\"success\":true,\"data\":{\"files\":%s}}", files)
		}))
		c, err := NewClient(ts.URL, "s", ts.Client(), nil)
		if err != nil {
			t.Fatal(err)
		}
		if c.EnsureDeleteSafety(t.Context(), []string{"/test"}, false) == nil {
			t.Error(files)
		}
		ts.Close()
	}
}
