package filestation

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"synocli/internal/apperr"
	"synocli/internal/redact"
)

type transferBody struct {
	io.Reader
	close func() error
}

func (b *transferBody) Close() error { return b.close() }

type idleReader struct {
	io.Reader
	timer    *time.Timer
	interval time.Duration
	ctx      context.Context
}

func (r idleReader) Read(p []byte) (int, error) {
	n, err := r.Reader.Read(p)
	if n > 0 {
		r.timer.Reset(r.interval)
	}
	if err != nil && context.Cause(r.ctx) != nil {
		return n, context.Cause(r.ctx)
	}
	return n, err
}

func (c *Client) transfer(req *http.Request) (*http.Response, error) {
	d := c.http.Timeout
	if d <= 0 {
		return redact.Do(c.transferClient(), req)
	}
	ctx, cancel := context.WithCancelCause(req.Context())
	timer := time.AfterFunc(d, func() { cancel(context.DeadlineExceeded) })
	stop := func() { timer.Stop(); cancel(nil) }
	req = req.WithContext(ctx)
	if body := req.Body; body != nil {
		req.Body = &transferBody{idleReader{body, timer, d, ctx}, body.Close}
	}
	resp, err := redact.Do(c.transferClient(), req)
	if err != nil {
		if cause := context.Cause(ctx); cause != nil {
			err = cause
		}
		stop()
		return nil, err
	}
	body := resp.Body
	resp.Body = &transferBody{idleReader{body, timer, d, ctx}, func() error { stop(); return body.Close() }}
	return resp, nil
}

// A JSON attachment is user data. Only interpret an explicit DSM error
// envelope when there is no attachment, or on an unsuccessful HTTP status.
func checkDownload(resp *http.Response) error {
	ok := resp.StatusCode == http.StatusOK
	if !ok || (resp.Header.Get("Content-Disposition") == "" && strings.Contains(strings.ToLower(resp.Header.Get("Content-Type")), "json")) {
		body := resp.Body
		data, err := io.ReadAll(io.LimitReader(body, 65537))
		if err != nil {
			return err
		}
		var base baseResponse
		var fields map[string]json.RawMessage
		if len(data) <= 65536 && json.Unmarshal(data, &base) == nil && base.Error != nil && json.Unmarshal(data, &fields) == nil && string(fields["success"]) == "false" {
			return decodeJSON(bytes.NewReader(data), nil)
		}
		resp.Body = &transferBody{io.MultiReader(bytes.NewReader(data), body), body.Close}
	}
	if !ok {
		return &apperr.Error{Code: "http_error", ExitCode: 1, Message: fmt.Sprintf("download failed: HTTP %d", resp.StatusCode), Details: map[string]any{"http_status": resp.StatusCode}}
	}
	return nil
}
