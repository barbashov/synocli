package downloadstation

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

// encodeStringList renders a list parameter in the dialect the given API
// expects: DS2 wants a JSON array, the legacy v1 API wants comma-separated.
func encodeStringList(apiName string, items []string) (string, error) {
	if isDS2API(apiName) {
		b, err := json.Marshal(items)
		if err != nil {
			return "", fmt.Errorf("encode list: %w", err)
		}
		return string(b), nil
	}
	return strings.Join(items, ","), nil
}

func (c *Client) List(ctx context.Context) ([]Task, error) {
	tasks, err := c.listFrom(ctx, c.taskAPIName(), c.version, c.path)
	if err == nil {
		c.verifyStatuses(ctx, tasks)
	}
	return tasks, err
}

func (c *Client) listFrom(ctx context.Context, apiName string, version int, path string) ([]Task, error) {
	vals := c.baseValuesFor(apiName, version)
	vals.Set("method", "list")
	vals.Set("offset", "0")
	vals.Set("limit", "-1")
	additional, err := encodeStringList(apiName, []string{"detail", "transfer", "file"})
	if err != nil {
		return nil, fmt.Errorf("encode additional: %w", err)
	}
	vals.Set("additional", additional)
	var out listResponse
	if err := c.doGETToPath(ctx, path, vals, &out); err != nil {
		return nil, err
	}
	if len(out.Data.Tasks) > 0 {
		return out.Data.Tasks, nil
	}
	if len(out.Data.Task) > 0 {
		return out.Data.Task, nil
	}
	return out.Data.Tasks, nil
}

func (c *Client) Get(ctx context.Context, id string) (*Task, error) {
	vals := c.baseValues()
	if c.isDS2() {
		vals.Set("method", "get")
	} else {
		// The legacy v1 API has no "get" method; getinfo is its equivalent.
		vals.Set("method", "getinfo")
	}
	idArg, err := encodeStringList(c.taskAPIName(), []string{id})
	if err != nil {
		return nil, fmt.Errorf("encode id: %w", err)
	}
	additional, err := encodeStringList(c.taskAPIName(), []string{"detail", "transfer", "file", "tracker", "peer"})
	if err != nil {
		return nil, fmt.Errorf("encode additional: %w", err)
	}
	vals.Set("id", idArg)
	vals.Set("additional", additional)
	var out listResponse
	if err := c.doGET(ctx, vals, &out); err != nil {
		return nil, err
	}
	if len(out.Data.Tasks) > 0 {
		c.verifyStatuses(ctx, out.Data.Tasks[:1])
		return &out.Data.Tasks[0], nil
	}
	if len(out.Data.Task) > 0 {
		c.verifyStatuses(ctx, out.Data.Task[:1])
		return &out.Data.Task[0], nil
	}
	return nil, &APIError{Code: 404}
}

func (t Task) originalStatus() string {
	if t.rawStatus != "" {
		return t.rawStatus
	}
	return t.Status
}

// Some DS2 builds briefly emit error numbers during task initialization.
// Consult the textual API once per snapshot, preserving the original number.
func (c *Client) verifyStatuses(ctx context.Context, tasks []Task) {
	e, ok := c.Discovery[defaultAPIName]
	if !c.isDS2() || !ok || e.MinVersion > 3 || e.MaxVersion < 1 || e.Path == "" {
		return
	}
	var byID map[string]string
	for i, t := range tasks {
		if _, numeric := StatusCode(t.Status); !numeric || NormalizeStatus(t.Status) != "error" {
			continue
		}
		if byID == nil {
			legacy, err := c.listFrom(ctx, defaultAPIName, min(3, e.MaxVersion), "/webapi/"+e.Path)
			if err != nil {
				return
			}
			byID = make(map[string]string, len(legacy))
			for _, l := range legacy {
				byID[l.ID] = l.Status
			}
		}
		if status := byID[t.ID]; status != "" && NormalizeStatus(status) != "unknown" && NormalizeStatus(status) != "error" {
			tasks[i].rawStatus = t.Status
			tasks[i].Status = status
		}
	}
}
