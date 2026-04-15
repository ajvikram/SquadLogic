package discovery

import (
	"context"
	"fmt"

	"github.com/squadlogic/squadlogic/internal/confluence"
)

// DiscoverConfluence gathers space metadata: spaces and page counts.
// Makes 1 + N API calls (1 for space list, 1 per space for page count).
func DiscoverConfluence(ctx context.Context, client *confluence.Client) (*ConfluenceMeta, error) {
	if client == nil || !client.Available() {
		return nil, fmt.Errorf("Confluence client not configured")
	}

	meta := &ConfluenceMeta{}

	spaces, err := client.GetSpaces(ctx)
	if err != nil {
		return nil, fmt.Errorf("discover spaces: %w", err)
	}

	for _, s := range spaces {
		sm := SpaceMeta{
			Key:  s.Key,
			Name: s.Name,
			Type: s.Type,
		}
		count, err := client.GetSpacePageCount(ctx, s.Key)
		if err == nil {
			sm.PageCount = count
		}
		meta.Spaces = append(meta.Spaces, sm)
	}

	return meta, nil
}
