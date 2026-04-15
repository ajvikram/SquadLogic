package confluence

import (
	"context"
	"encoding/json"
	"fmt"
)

// SpaceInfo holds lightweight space metadata.
type SpaceInfo struct {
	Key   string `json:"key"`
	Name  string `json:"name"`
	Type  string `json:"type"`
}

// GetSpaces fetches accessible Confluence spaces (1 API call).
func (c *Client) GetSpaces(ctx context.Context) ([]SpaceInfo, error) {
	body, err := c.doGet(ctx, fmt.Sprintf("%s/rest/api/space?limit=50&type=global", c.baseURL))
	if err != nil {
		return nil, err
	}

	var raw struct {
		Results []struct {
			Key  string `json:"key"`
			Name string `json:"name"`
			Type string `json:"type"`
		} `json:"results"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("parse spaces: %w", err)
	}

	spaces := make([]SpaceInfo, len(raw.Results))
	for i, s := range raw.Results {
		spaces[i] = SpaceInfo{Key: s.Key, Name: s.Name, Type: s.Type}
	}
	return spaces, nil
}

// GetSpacePageCount returns the page count in a space (1 CQL search with limit=1).
func (c *Client) GetSpacePageCount(ctx context.Context, spaceKey string) (int, error) {
	cql := fmt.Sprintf("space = \"%s\" AND type = page", spaceKey)
	sr, err := c.SearchPages(ctx, cql, 1)
	if err != nil {
		return 0, err
	}
	return sr.Total, nil
}
