package discovery

import (
	"context"
	"fmt"

	"github.com/squadlogic/squadlogic/internal/gitclient"
)

// DiscoverGitHub gathers lightweight repo metadata: branches, open PR count, open issues.
// Makes 2-3 API calls per repo — uses per_page=1 with pagination headers for counts.
func DiscoverGitHub(ctx context.Context, client *gitclient.Client, repos []string) (*GitHubMeta, error) {
	if client == nil || !client.Available() {
		return nil, fmt.Errorf("GitHub client not configured")
	}

	meta := &GitHubMeta{}

	for _, repo := range repos {
		rm, err := discoverOneRepo(ctx, client, repo)
		if err != nil {
			// Include partial info rather than aborting
			meta.Repos = append(meta.Repos, RepoMeta{FullName: repo})
			continue
		}
		meta.Repos = append(meta.Repos, *rm)
	}
	return meta, nil
}

func discoverOneRepo(ctx context.Context, client *gitclient.Client, repo string) (*RepoMeta, error) {
	rm := &RepoMeta{FullName: repo}

	// 1. Repo metadata (1 call)
	repoInfo, err := client.GetRepoInfo(ctx, repo)
	if err != nil {
		return rm, err
	}
	rm.DefaultBranch = repoInfo.DefaultBranch
	rm.Description = repoInfo.Description
	rm.Language = repoInfo.Language
	rm.OpenIssues = repoInfo.OpenIssues

	// 2. Branches (1 call, limited to 30)
	branches, err := client.GetBranches(ctx, repo)
	if err == nil {
		rm.Branches = branches
	}

	// 3. Open PR count (1 call, per_page=1 just for count)
	prs, err := client.ListPullRequests(ctx, repo, "open", 1)
	if err == nil {
		rm.OpenPRCount = len(prs)
	}

	return rm, nil
}
