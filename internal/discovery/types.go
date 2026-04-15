// Package discovery provides lightweight metadata discovery across integrations.
// Snapshots are persisted to the data store and kept in memory for agent use.
package discovery

import "time"

// Snapshot is the top-level container for all discovered metadata.
type Snapshot struct {
	Database   *DatabaseMeta   `json:"database,omitempty"`
	Kubernetes *KubernetesMeta `json:"kubernetes,omitempty"`
	GitHub     *GitHubMeta     `json:"github,omitempty"`
	Jira       *JiraMeta       `json:"jira,omitempty"`
	Confluence *ConfluenceMeta `json:"confluence,omitempty"`
}

// --- Database ---

// DatabaseMeta holds schema information for all configured database connections.
type DatabaseMeta struct {
	Connections []DBConnectionMeta `json:"connections"`
	DiscoveredAt time.Time         `json:"discovered_at"`
}

// DBConnectionMeta holds schemas/tables/columns for a single connection.
type DBConnectionMeta struct {
	Name    string       `json:"name"`
	Driver  string       `json:"driver"`
	Schemas []SchemaMeta `json:"schemas,omitempty"`
	Tables  []TableMeta  `json:"tables"` // kept for backward compat (flat list when schemas not used)
}

// SchemaMeta describes a database schema (namespace).
type SchemaMeta struct {
	Name         string      `json:"name"`
	TableCount   int         `json:"table_count"`
	Tables       []TableMeta `json:"tables,omitempty"` // populated lazily on drill-down
	DiscoveredAt time.Time   `json:"discovered_at,omitempty"`
}

// TableMeta describes a single database table.
type TableMeta struct {
	Name        string       `json:"name"`
	Schema      string       `json:"schema,omitempty"`
	Columns     []ColumnMeta `json:"columns"`
	RowEstimate int64        `json:"row_estimate,omitempty"`
}

// ColumnMeta describes a single column in a table.
type ColumnMeta struct {
	Name       string `json:"name"`
	DataType   string `json:"data_type"`
	Nullable   string `json:"nullable"`
	DefaultVal string `json:"default_val,omitempty"`
	IsPK       bool   `json:"is_pk,omitempty"`
}

// --- Kubernetes ---

// KubernetesMeta holds namespace-level resource summaries.
type KubernetesMeta struct {
	Context      string          `json:"context"`
	Namespaces   []NamespaceMeta `json:"namespaces"`
	DiscoveredAt time.Time       `json:"discovered_at"`
}

// NamespaceMeta summarises resources in a single namespace.
type NamespaceMeta struct {
	Name           string           `json:"name"`
	PodCount       int              `json:"pod_count"`
	Deployments    []string         `json:"deployments,omitempty"`
	Services       []string         `json:"services,omitempty"`
	ConfigMaps     []string         `json:"configmaps,omitempty"`
	DiscoveredAt   time.Time        `json:"discovered_at"`
}

// --- GitHub ---

// GitHubMeta holds repository-level metadata.
type GitHubMeta struct {
	Repos        []RepoMeta `json:"repos"`
	DiscoveredAt time.Time  `json:"discovered_at"`
}

// RepoMeta describes a GitHub repository.
type RepoMeta struct {
	FullName      string   `json:"full_name"`
	DefaultBranch string   `json:"default_branch"`
	Description   string   `json:"description,omitempty"`
	Language      string   `json:"language,omitempty"`
	Branches      []string `json:"branches,omitempty"`
	OpenPRCount   int      `json:"open_pr_count"`
	OpenIssues    int      `json:"open_issues"`
}

// --- Jira ---

// JiraMeta holds project-level metadata.
type JiraMeta struct {
	Projects     []JiraProjectMeta `json:"projects"`
	DiscoveredAt time.Time         `json:"discovered_at"`
}

// JiraProjectMeta describes a Jira project.
type JiraProjectMeta struct {
	Key         string   `json:"key"`
	Name        string   `json:"name"`
	IssueTypes  []string `json:"issue_types"`
	Statuses    []string `json:"statuses,omitempty"`
	OpenCount   int      `json:"open_count"`
}

// --- Confluence ---

// ConfluenceMeta holds space-level metadata.
type ConfluenceMeta struct {
	Spaces       []SpaceMeta `json:"spaces"`
	DiscoveredAt time.Time   `json:"discovered_at"`
}

// SpaceMeta describes a Confluence space.
type SpaceMeta struct {
	Key       string `json:"key"`
	Name      string `json:"name"`
	Type      string `json:"type"` // "global", "personal"
	PageCount int    `json:"page_count"`
}
