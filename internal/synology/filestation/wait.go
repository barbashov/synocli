package filestation

import (
	"context"
	"net/url"
	"strings"
	"time"

	"synocli/internal/apperr"
)

// WaitTask polls apiKey/status until the task reports finished or the deadline is exceeded.
func (c *Client) WaitTask(ctx context.Context, apiKey, taskID string, interval, maxWait time.Duration) (map[string]any, error) {
	return c.wait(ctx, apiKey, "status", url.Values{"taskid": {taskID}}, interval, maxWait)
}

func (c *Client) WaitSearch(ctx context.Context, taskID string, interval, maxWait time.Duration) (map[string]any, error) {
	return c.wait(ctx, APISearch, "list", url.Values{"taskid": {taskID}, "offset": {"0"}, "limit": {"0"}}, interval, maxWait)
}

func (c *Client) wait(ctx context.Context, key, method string, params url.Values, interval, maxWait time.Duration) (map[string]any, error) {
	if maxWait > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, maxWait)
		defer cancel()
	}
	for {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		var out map[string]any
		if err := c.Call(ctx, key, method, params, &out); err != nil {
			return nil, err
		}
		if err := TaskFailure(out); err != nil {
			return nil, err
		}
		if isFinished(out) {
			return out, nil
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(interval):
		}
	}
}

func TaskFailure(out map[string]any) error {
	status, _ := out["status"].(string)
	failed, _ := out["failed"].(bool)
	value := out["error"]
	if nested, ok := value.(map[string]any); ok {
		value = nested["code"]
	}
	code, _ := Int64FromAny(value)
	switch strings.ToLower(status) {
	case "failed", "error", "cancelled", "canceled", "stopped", "aborted", "failure", "terminated", "interrupted":
		failed = true
	}
	if flag, ok := out["success"].(bool); ok && !flag {
		failed = true
	}
	if text, ok := value.(string); ok && text != "" && text != "0" && text != "false" {
		failed = true
	}
	if failures, ok := out["errors"].([]any); ok && len(failures) > 0 {
		failed = true
	}
	if code != 0 || failed || value == true {
		e := apperr.New("task_failed", "File Station task failed", 4)
		e.Details = map[string]any{"status": status, "synology_code": code}
		return e
	}
	return nil
}

func isFinished(out map[string]any) bool {
	if b, ok := out["finished"].(bool); ok {
		return b
	}
	if s, ok := out["status"].(string); ok {
		s = strings.ToLower(s)
		return s == "finished" || s == "done" || s == "success"
	}
	if p, ok := out["progress"].(float64); ok {
		return p >= 100
	}
	return false
}
