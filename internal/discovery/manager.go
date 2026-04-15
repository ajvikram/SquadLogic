package discovery

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Manager coordinates metadata discovery and persists snapshots.
type Manager struct {
	mu       sync.RWMutex
	snapshot Snapshot
	dataDir  string // persists to {dataDir}/discovery/
}

// NewManager creates a discovery manager backed by the given data directory.
func NewManager(dataDir string) (*Manager, error) {
	dir := filepath.Join(dataDir, "discovery")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, fmt.Errorf("create discovery dir: %w", err)
	}
	m := &Manager{dataDir: dataDir}
	m.load() // best-effort restore from disk
	return m, nil
}

// GetSnapshot returns a copy of the current discovery snapshot.
func (m *Manager) GetSnapshot() Snapshot {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.snapshot
}

// GetDatabase returns the cached database metadata.
func (m *Manager) GetDatabase() *DatabaseMeta {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.snapshot.Database
}

// SetDatabase stores discovered database metadata and persists to disk.
func (m *Manager) SetDatabase(meta *DatabaseMeta) {
	meta.DiscoveredAt = time.Now()
	m.mu.Lock()
	m.snapshot.Database = meta
	m.mu.Unlock()
	m.persist("database.json", meta)
}

// UpsertDBConnection adds or replaces a single connection in the database snapshot.
func (m *Manager) UpsertDBConnection(conn DBConnectionMeta) {
	m.mu.Lock()
	if m.snapshot.Database == nil {
		m.snapshot.Database = &DatabaseMeta{}
	}
	found := false
	for i, existing := range m.snapshot.Database.Connections {
		if existing.Name == conn.Name {
			m.snapshot.Database.Connections[i] = conn
			found = true
			break
		}
	}
	if !found {
		m.snapshot.Database.Connections = append(m.snapshot.Database.Connections, conn)
	}
	m.snapshot.Database.DiscoveredAt = time.Now()
	snap := m.snapshot.Database
	m.mu.Unlock()
	m.persist("database.json", snap)
}

// UpsertDBSchemaTables merges table data into a specific schema within a connection.
func (m *Manager) UpsertDBSchemaTables(connName, schemaName string, tables []TableMeta) {
	now := time.Now()
	m.mu.Lock()
	if m.snapshot.Database == nil {
		m.mu.Unlock()
		return
	}
	for ci, conn := range m.snapshot.Database.Connections {
		if conn.Name != connName {
			continue
		}
		for si, s := range conn.Schemas {
			if s.Name == schemaName {
				m.snapshot.Database.Connections[ci].Schemas[si].Tables = tables
				m.snapshot.Database.Connections[ci].Schemas[si].TableCount = len(tables)
				m.snapshot.Database.Connections[ci].Schemas[si].DiscoveredAt = now
				break
			}
		}
		break
	}
	m.snapshot.Database.DiscoveredAt = now
	snap := m.snapshot.Database
	m.mu.Unlock()
	m.persist("database.json", snap)
}

// GetKubernetes returns the cached K8s metadata.
func (m *Manager) GetKubernetes() *KubernetesMeta {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.snapshot.Kubernetes
}

// SetKubernetes stores K8s metadata and persists to disk.
func (m *Manager) SetKubernetes(meta *KubernetesMeta) {
	meta.DiscoveredAt = time.Now()
	m.mu.Lock()
	m.snapshot.Kubernetes = meta
	m.mu.Unlock()
	m.persist("kubernetes.json", meta)
}

// UpsertNamespace adds or replaces a single namespace discovery in the K8s metadata.
func (m *Manager) UpsertNamespace(ctx string, ns NamespaceMeta) {
	ns.DiscoveredAt = time.Now()
	m.mu.Lock()
	if m.snapshot.Kubernetes == nil {
		m.snapshot.Kubernetes = &KubernetesMeta{Context: ctx}
	}
	m.snapshot.Kubernetes.Context = ctx
	found := false
	for i, existing := range m.snapshot.Kubernetes.Namespaces {
		if existing.Name == ns.Name {
			m.snapshot.Kubernetes.Namespaces[i] = ns
			found = true
			break
		}
	}
	if !found {
		m.snapshot.Kubernetes.Namespaces = append(m.snapshot.Kubernetes.Namespaces, ns)
	}
	m.snapshot.Kubernetes.DiscoveredAt = time.Now()
	snap := m.snapshot.Kubernetes
	m.mu.Unlock()
	m.persist("kubernetes.json", snap)
}

// GetGitHub returns the cached GitHub metadata.
func (m *Manager) GetGitHub() *GitHubMeta {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.snapshot.GitHub
}

// SetGitHub stores GitHub metadata and persists to disk.
func (m *Manager) SetGitHub(meta *GitHubMeta) {
	meta.DiscoveredAt = time.Now()
	m.mu.Lock()
	m.snapshot.GitHub = meta
	m.mu.Unlock()
	m.persist("github.json", meta)
}

// GetJira returns the cached Jira metadata.
func (m *Manager) GetJira() *JiraMeta {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.snapshot.Jira
}

// SetJira stores Jira metadata and persists to disk.
func (m *Manager) SetJira(meta *JiraMeta) {
	meta.DiscoveredAt = time.Now()
	m.mu.Lock()
	m.snapshot.Jira = meta
	m.mu.Unlock()
	m.persist("jira.json", meta)
}

// GetConfluence returns the cached Confluence metadata.
func (m *Manager) GetConfluence() *ConfluenceMeta {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.snapshot.Confluence
}

// SetConfluence stores Confluence metadata and persists to disk.
func (m *Manager) SetConfluence(meta *ConfluenceMeta) {
	meta.DiscoveredAt = time.Now()
	m.mu.Lock()
	m.snapshot.Confluence = meta
	m.mu.Unlock()
	m.persist("confluence.json", meta)
}

// persist writes a single discovery file to disk.
func (m *Manager) persist(filename string, data interface{}) {
	dir := filepath.Join(m.dataDir, "discovery")
	b, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		return
	}
	_ = os.WriteFile(filepath.Join(dir, filename), b, 0600)
}

// load restores all discovery files from disk on startup.
func (m *Manager) load() {
	dir := filepath.Join(m.dataDir, "discovery")

	if b, err := os.ReadFile(filepath.Join(dir, "database.json")); err == nil {
		var v DatabaseMeta
		if json.Unmarshal(b, &v) == nil {
			m.snapshot.Database = &v
		}
	}
	if b, err := os.ReadFile(filepath.Join(dir, "kubernetes.json")); err == nil {
		var v KubernetesMeta
		if json.Unmarshal(b, &v) == nil {
			m.snapshot.Kubernetes = &v
		}
	}
	if b, err := os.ReadFile(filepath.Join(dir, "github.json")); err == nil {
		var v GitHubMeta
		if json.Unmarshal(b, &v) == nil {
			m.snapshot.GitHub = &v
		}
	}
	if b, err := os.ReadFile(filepath.Join(dir, "jira.json")); err == nil {
		var v JiraMeta
		if json.Unmarshal(b, &v) == nil {
			m.snapshot.Jira = &v
		}
	}
	if b, err := os.ReadFile(filepath.Join(dir, "confluence.json")); err == nil {
		var v ConfluenceMeta
		if json.Unmarshal(b, &v) == nil {
			m.snapshot.Confluence = &v
		}
	}
}
