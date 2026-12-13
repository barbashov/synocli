package downloadstation

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"synocli/internal/synology/apiinfo"
)

func TestVerifiedTransientStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		status := "11"
		if r.URL.Path == "/webapi/task.cgi" {
			status = "\"downloading\""
		}
		_, _ = fmt.Fprintf(w, "{\"success\":true,\"data\":{\"tasks\":[{\"id\":\"a\",\"status\":%s,\"additional\":{\"detail\":{\"created_time\":123}}}]}}", status)
	}))
	defer srv.Close()
	c, err := NewClient(srv.URL, "s", srv.Client(), "/webapi/entry.cgi", 2, "SYNO.DownloadStation2.Task")
	if err != nil {
		t.Fatal(err)
	}
	c.Discovery = map[string]apiinfo.Entry{defaultAPIName: {MinVersion: 1, MaxVersion: 3, Path: "task.cgi"}}
	tasks, err := c.List(t.Context())
	if err != nil || len(tasks) != 1 {
		t.Fatal(err)
	}
	got := MapTask(tasks[0])
	if got["raw_status"] != "11" || got["normalized_status"] != "downloading" || got["created_time"] != int64(123) {
		t.Fatal(got)
	}
	task, err := c.Get(t.Context(), "a")
	if err != nil || task.Status != tasks[0].Status {
		t.Fatal(err)
	}
}

func TestSignedURLAndTorrentName(t *testing.T) {
	kind, err := DetectAddInputKind("https://example.invalid/" + strings.Repeat("x", 8192) + "?token=abc")
	if err != nil || kind != AddInputURL {
		t.Fatal(kind, err)
	}
	body, _, err := buildTorrentMultipart(strings.NewReader("content"), nil, "torrent", "a\"b.torrent")
	if err != nil || !strings.Contains(body.String(), "a\\\"b.torrent") {
		t.Fatal(err)
	}
}
