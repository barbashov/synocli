package downloadstation

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"synocli/internal/apperr"
	"synocli/internal/redact"
)

const maxTorrentSize = 16 << 20

func openAndStatTorrent(path string) (*os.File, int64, error) {
	before, err := os.Lstat(path)
	if err != nil {
		return nil, 0, err
	}
	if !before.Mode().IsRegular() || before.Size() > maxTorrentSize || strings.ContainsAny(filepath.Base(path), "\r\n") {
		return nil, 0, fmt.Errorf("expected a regular torrent file up to 16 MiB with a single-line name")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, 0, fmt.Errorf("open torrent file: %w", err)
	}
	st, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, 0, fmt.Errorf("stat torrent file: %w", err)
	}
	if !os.SameFile(before, st) || st.Size() > maxTorrentSize {
		_ = f.Close()
		return nil, 0, fmt.Errorf("torrent changed while opening")
	}
	return f, st.Size(), nil
}

func buildTorrentMultipart(r io.Reader, textFields [][2]string, fileFieldName, fileName string) (*bytes.Buffer, string, error) {
	body := &bytes.Buffer{}
	mw := multipart.NewWriter(body)
	for _, kv := range textFields {
		if err := mw.WriteField(kv[0], kv[1]); err != nil {
			return nil, "", err
		}
	}
	h := make(textproto.MIMEHeader)
	h.Set("Content-Disposition", fmt.Sprintf(`form-data; name="%s"; filename="%s"`, fileFieldName, strings.NewReplacer("\\", "\\\\", "\"", "\\\"").Replace(fileName)))
	h.Set("Content-Type", "application/x-bittorrent")
	part, err := mw.CreatePart(h)
	if err != nil {
		return nil, "", err
	}
	n, err := io.Copy(part, io.LimitReader(r, maxTorrentSize+1))
	if n > maxTorrentSize {
		return nil, "", fmt.Errorf("torrent exceeds 16 MiB")
	}
	if err != nil {
		return nil, "", err
	}
	if err := mw.Close(); err != nil {
		return nil, "", err
	}
	return body, mw.FormDataContentType(), nil
}

func (c *Client) postTorrent(ctx context.Context, reqURL string, body *bytes.Buffer, contentType string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, reqURL, body)
	if err != nil {
		return nil, fmt.Errorf("build torrent request: %w", err)
	}
	req.Header.Set("Content-Type", contentType)
	req.AddCookie(&http.Cookie{Name: "id", Value: c.sid})
	return redact.Do(c.http, req)
}

func (c *Client) AddTorrent(ctx context.Context, torrentPath, destination string) ([]string, error) {
	if !c.isDS2() {
		return nil, apperr.New("unsupported_api", "local torrent upload requires Download Station 2", 1)
	}
	dest, err := c.ResolveDestination(ctx, destination)
	if err != nil {
		return nil, err
	}
	taskIDs, listIDs, err := c.addTorrentDS2Direct(ctx, torrentPath, dest)
	if err != nil {
		return nil, err
	}
	if err := validateDirectTaskCreated(taskIDs, listIDs); err != nil {
		return nil, err
	}
	return taskIDs, nil
}

func (c *Client) ResolveDestination(ctx context.Context, destination string) (string, error) {
	dest := destination
	if strings.TrimSpace(dest) == "" {
		defDest, err := c.getDefaultDestination(ctx)
		if err != nil {
			return "", fmt.Errorf("destination is required and default_destination could not be fetched: %w", err)
		}
		if strings.TrimSpace(defDest) == "" {
			return "", fmt.Errorf("destination is required and default_destination is empty; pass --to")
		}
		dest = defDest
	}
	return dest, nil
}

func (c *Client) getDefaultDestination(ctx context.Context) (string, error) {
	cfg, err := c.GetServerConfig(ctx)
	if err != nil {
		return "", err
	}
	return cfg.DefaultDestination, nil
}

func (c *Client) addTorrentDS2Direct(ctx context.Context, torrentPath, destination string) ([]string, []string, error) {
	f, size, err := openAndStatTorrent(torrentPath)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = f.Close() }()

	apiName := c.taskAPIName()
	typeJSON, err := json.Marshal("file")
	if err != nil {
		return nil, nil, fmt.Errorf("encode type: %w", err)
	}
	fileJSON, err := json.Marshal([]string{"torrent"})
	if err != nil {
		return nil, nil, fmt.Errorf("encode file field: %w", err)
	}
	fields := [][2]string{
		{"api", apiName},
		{"method", "create"},
		{"version", strconv.Itoa(c.version)},
		{"type", string(typeJSON)},
		{"file", string(fileJSON)},
		{"create_list", "false"},
		{"size", strconv.FormatInt(size, 10)},
	}
	if destination != "" {
		destJSON, err := json.Marshal(destination)
		if err != nil {
			return nil, nil, fmt.Errorf("encode destination: %w", err)
		}
		fields = append(fields, [2]string{"destination", string(destJSON)})
	}
	body, contentType, err := buildTorrentMultipart(f, fields, "torrent", filepath.Base(torrentPath))
	if err != nil {
		return nil, nil, err
	}
	q := url.Values{}
	q.Set("_sid", c.sid)
	resp, err := c.postTorrent(ctx, c.endpoint+c.path+"/"+apiName+"?"+q.Encode(), body, contentType)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	return decodeCreate(resp.Body)
}
