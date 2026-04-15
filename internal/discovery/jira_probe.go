package discovery

import (
	"context"
	"fmt"

	"github.com/squadlogic/squadlogic/internal/jira"
)

// DiscoverJira gathers project metadata: projects, issue types, statuses, open counts.
// If the list endpoints return 0 projects but a projectKey is configured, fetches that project directly.
func DiscoverJira(ctx context.Context, client *jira.Client, projectKey string) (*JiraMeta, error) {
	if client == nil || !client.Available() {
		return nil, fmt.Errorf("Jira client not configured")
	}

	meta := &JiraMeta{}

	// 1. Get projects via list endpoints
	projects, err := client.GetProjects(ctx)
	if err != nil {
		return nil, fmt.Errorf("discover projects: %w", err)
	}

	// 1b. Fallback: if list returned 0 and a project key is configured, fetch it directly
	if len(projects) == 0 && projectKey != "" {
		p, err := client.GetProject(ctx, projectKey)
		if err != nil {
			return nil, fmt.Errorf("list endpoints returned 0 projects and direct lookup of %q also failed: %w", projectKey, err)
		}
		projects = append(projects, *p)
	}

	// 2. Get statuses (1 API call)
	statuses, _ := client.GetStatuses(ctx)

	// 3. For each project, get open issue count (1 JQL search each, maxResults=0)
	for _, p := range projects {
		pm := JiraProjectMeta{
			Key:        p.Key,
			Name:       p.Name,
			IssueTypes: p.IssueTypes,
			Statuses:   statuses, // same across instance
		}
		count, err := client.GetOpenIssueCount(ctx, p.Key)
		if err == nil {
			pm.OpenCount = count
		}
		meta.Projects = append(meta.Projects, pm)
	}

	return meta, nil
}
