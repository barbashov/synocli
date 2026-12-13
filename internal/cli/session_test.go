package cli

import (
	"errors"
	"fmt"
	"testing"

	"synocli/internal/apperr"
	"synocli/internal/synology/downloadstation"

	"synocli/internal/synology/apiinfo"
	"synocli/internal/synology/filestation"
)

// Regression: a batch op (e.g. `fs search clear`) must treat only genuine
// per-task FileStation errors as "this id failed"; session-expiry and
// transport errors must propagate so withSession can retry/re-login.
func TestIsPerTaskFailure(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want bool
	}{
		{"per-task filestation error", &filestation.APIError{Code: 408}, true},
		{"session expiry", &filestation.APIError{Code: 106}, false},
		{"session expiry 107", &filestation.APIError{Code: 107}, false},
		{"transport error", errors.New("connection refused"), false},
		{"wrapped transport error", fmt.Errorf("call failed: %w", errors.New("eof")), false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := isPerTaskFailure(tc.err); got != tc.want {
				t.Fatalf("isPerTaskFailure(%v) = %v, want %v", tc.err, got, tc.want)
			}
		})
	}
}

func TestTaskVersionIntersection(t *testing.T) {
	entries := map[string]apiinfo.Entry{
		"SYNO.DownloadStation3.Task": {Path: "future.cgi", MinVersion: 1, MaxVersion: 8},
		"SYNO.DownloadStation2.Task": {Path: "entry.cgi", MinVersion: 3, MaxVersion: 7},
	}
	if _, _, v := selectDownloadStationAPIs(entries); v != 0 {
		t.Fatal(v)
	}
	entries["SYNO.DownloadStation.Task"] = apiinfo.Entry{Path: "task.cgi", MinVersion: 1, MaxVersion: 4}
	if api, _, v := selectDownloadStationAPIs(entries); api != "SYNO.DownloadStation.Task" || v != 3 {
		t.Fatal(api, v)
	}
	entries["SYNO.DownloadStation2.Task"] = apiinfo.Entry{Path: "entry.cgi", MinVersion: 1, MaxVersion: 7}
	if api, _, v := selectDownloadStationAPIs(entries); api != "SYNO.DownloadStation2.Task" || v != 2 {
		t.Fatal(api, v)
	}
}

func TestBTPartialChange(t *testing.T) {
	s := &session{dsClient: &downloadstation.Client{}}
	partial := trackBTChanges(s, "task")
	expired := &downloadstation.APIError{Code: 119}
	if !errors.Is(partial(expired), expired) || s.committed {
		t.Fatal("failed before mutation")
	}
	s.dsClient.OnBTChange("wanted", "true", []int64{1, 2})
	err := partial(expired)
	applied := apperr.Details(err)["applied"].([]map[string]any)
	if !s.committed || apperr.Code(toAppError(err)) != "partial_failure" || len(applied) != 1 {
		t.Fatal("partial BT change not reported")
	}
}
