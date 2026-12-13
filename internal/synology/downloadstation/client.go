package downloadstation

import (
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"synocli/internal/apperr"
	"synocli/internal/synology/apiinfo"
)

type Client struct {
	Discovery  map[string]apiinfo.Entry
	OnBTChange func(field, value string, indices []int64)

	endpoint string
	path     string
	version  int
	apiName  string
	sid      string
	http     *http.Client
}

const (
	defaultPath    = "/webapi/DownloadStation/task.cgi"
	defaultVersion = 1
	defaultAPIName = "SYNO.DownloadStation.Task"
)

func NewClient(endpoint, sid string, httpClient *http.Client, path string, version int, apiName string) (*Client, error) {
	endpoint = strings.TrimSpace(endpoint)
	if endpoint == "" {
		return nil, fmt.Errorf("endpoint is required")
	}
	sid = strings.TrimSpace(sid)
	if sid == "" {
		return nil, fmt.Errorf("sid is required")
	}
	if httpClient == nil {
		return nil, fmt.Errorf("http client is required")
	}
	if strings.TrimSpace(path) == "" {
		path = defaultPath
	}
	if version <= 0 {
		version = defaultVersion
	}
	if strings.TrimSpace(apiName) == "" {
		apiName = defaultAPIName
	}
	return &Client{
		endpoint: endpoint,
		path:     path,
		version:  version,
		apiName:  apiName,
		sid:      sid,
		http:     httpClient,
	}, nil
}

func (c *Client) baseValues() url.Values {
	return c.baseValuesFor(c.taskAPIName(), c.version)
}

func (c *Client) baseValuesFor(apiName string, version int) url.Values {
	vals := url.Values{}
	vals.Set("api", apiName)
	vals.Set("version", strconv.Itoa(version))
	vals.Set("_sid", c.sid)
	return vals
}

func (c *Client) taskAPIName() string {
	if c.apiName != "" {
		return c.apiName
	}
	return defaultAPIName
}

// isDS2 reports whether the selected task API speaks the DownloadStation2
// dialect (JSON-encoded parameters) rather than the legacy comma-separated one.
func (c *Client) isDS2() bool {
	return isDS2API(c.taskAPIName())
}

func isDS2API(apiName string) bool {
	return strings.HasPrefix(apiName, "SYNO.DownloadStation2.")
}

func (c *Client) apiPath(name, fallback string, version int) (string, error) {
	if c.Discovery == nil {
		return fallback, nil
	}
	e, ok := c.Discovery[name]
	if !ok || e.MinVersion > version || e.MaxVersion < version || e.Path == "" {
		return "", apperr.New("unsupported_api", fmt.Sprintf("%s version %d unavailable", name, version), 1)
	}
	return "/webapi/" + strings.TrimPrefix(e.Path, "/webapi/"), nil
}
