// Package workspace provides workflow workspace management with import/export
// and git-friendly directory-based storage.
//
// Each workspace is a named directory with two sub-areas:
//
//	templates/   — Reusable workflow blueprints (shareable via git)
//	jobs/        — Configured instances: template + params + env + run history
//
// Registry: ~/.squad_logic/workspaces/registry.json
// Default workspace: ~/.squad_logic/workspaces/default/
package workspace

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

// Workspace represents a named workflow storage location.
type Workspace struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Path      string    `json:"path"`        // absolute directory path
	IsDefault bool      `json:"is_default"`  // true for the built-in default workspace
	IsGitRepo bool      `json:"is_git_repo"` // whether .git exists in the directory
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// TemplateFile represents a workflow template JSON file within a workspace.
type TemplateFile struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	Category    string    `json:"category"`
	StepCount   int       `json:"step_count"`
	Filename    string    `json:"filename"`
	ModifiedAt  time.Time `json:"modified_at"`
}

// WorkflowFile is an alias kept for backward compatibility.
type WorkflowFile = TemplateFile

// JobFile represents a workspace-level job: a template reference + params + env + run history.
type JobFile struct {
	ID           string                 `json:"id"`
	Name         string                 `json:"name"`
	TemplateFile string                 `json:"template_file"` // filename of the source template
	TemplateName string                 `json:"template_name"` // display name of the source template
	Environment  string                 `json:"environment"`
	Params       map[string]interface{} `json:"params"`
	Tags         []string               `json:"tags,omitempty"`
	Filename     string                 `json:"filename"`
	CreatedAt    time.Time              `json:"created_at"`
	UpdatedAt    time.Time              `json:"updated_at"`
	LastRunAt    time.Time              `json:"last_run_at,omitempty"`
	LastStatus   string                 `json:"last_status,omitempty"`
	RunCount     int                    `json:"run_count"`
}

// Manager handles workspace CRUD and template/job management.
type Manager struct {
	mu         sync.RWMutex
	rootDir    string // base directory for workspaces (e.g. ~/.squad_logic/workspaces)
	workspaces map[string]*Workspace
	activeID   string // currently active workspace ID
}

// NewManager creates a workspace manager rooted at the given directory.
func NewManager(dataDir string) (*Manager, error) {
	rootDir := filepath.Join(dataDir, "workspaces")
	if err := os.MkdirAll(rootDir, 0755); err != nil {
		return nil, fmt.Errorf("create workspaces dir: %w", err)
	}

	m := &Manager{
		rootDir:    rootDir,
		workspaces: make(map[string]*Workspace),
	}

	// Load registry
	m.loadRegistry()

	// Ensure default workspace exists
	if !m.hasDefault() {
		defPath := filepath.Join(rootDir, "default")
		os.MkdirAll(defPath, 0755)
		defWs := &Workspace{
			ID:        "default",
			Name:      "Default",
			Path:      defPath,
			IsDefault: true,
			CreatedAt: time.Now(),
			UpdatedAt: time.Now(),
		}
		m.workspaces[defWs.ID] = defWs
		m.saveRegistry()
	}

	// Set active to default if not set
	if m.activeID == "" {
		m.activeID = "default"
	}

	// Ensure templates/ and jobs/ subdirs exist in each workspace + detect git
	for _, ws := range m.workspaces {
		ws.IsGitRepo = isGitRepo(ws.Path)
		os.MkdirAll(filepath.Join(ws.Path, "templates"), 0755)
		os.MkdirAll(filepath.Join(ws.Path, "jobs"), 0755)
	}

	return m, nil
}

func (m *Manager) hasDefault() bool {
	for _, ws := range m.workspaces {
		if ws.IsDefault {
			return true
		}
	}
	return false
}

// --- Registry persistence ---

type registryData struct {
	Workspaces []*Workspace `json:"workspaces"`
	ActiveID   string       `json:"active_id"`
}

func (m *Manager) registryPath() string {
	return filepath.Join(m.rootDir, "registry.json")
}

func (m *Manager) loadRegistry() {
	data, err := os.ReadFile(m.registryPath())
	if err != nil {
		return
	}
	var reg registryData
	if json.Unmarshal(data, &reg) != nil {
		return
	}
	for _, ws := range reg.Workspaces {
		m.workspaces[ws.ID] = ws
	}
	m.activeID = reg.ActiveID
}

func (m *Manager) saveRegistry() error {
	reg := registryData{
		ActiveID: m.activeID,
	}
	for _, ws := range m.workspaces {
		reg.Workspaces = append(reg.Workspaces, ws)
	}
	b, err := json.MarshalIndent(reg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(m.registryPath(), b, 0600)
}

// --- Workspace CRUD ---

// List returns all workspaces sorted by name.
func (m *Manager) List() []*Workspace {
	m.mu.RLock()
	defer m.mu.RUnlock()

	result := make([]*Workspace, 0, len(m.workspaces))
	for _, ws := range m.workspaces {
		ws.IsGitRepo = isGitRepo(ws.Path)
		result = append(result, ws)
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].IsDefault {
			return true
		}
		if result[j].IsDefault {
			return false
		}
		return result[i].Name < result[j].Name
	})
	return result
}

// Get returns a workspace by ID.
func (m *Manager) Get(id string) (*Workspace, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	ws, ok := m.workspaces[id]
	return ws, ok
}

// ActiveID returns the currently active workspace ID.
func (m *Manager) ActiveID() string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.activeID
}

// Active returns the currently active workspace.
func (m *Manager) Active() (*Workspace, bool) {
	return m.Get(m.ActiveID())
}

// SetActive changes the active workspace.
func (m *Manager) SetActive(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if _, ok := m.workspaces[id]; !ok {
		return fmt.Errorf("workspace %q not found", id)
	}
	m.activeID = id
	return m.saveRegistry()
}

// Create creates a new local workspace with templates/ and jobs/ subdirectories.
func (m *Manager) Create(name string) (*Workspace, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if name == "" {
		return nil, fmt.Errorf("workspace name is required")
	}

	id := uuid.New().String()[:8]
	dirName := sanitizeDirName(name)
	wsPath := filepath.Join(m.rootDir, dirName)

	// Avoid collisions
	if _, err := os.Stat(wsPath); err == nil {
		wsPath = filepath.Join(m.rootDir, dirName+"-"+id)
	}

	// Create workspace root + templates/ + jobs/
	for _, sub := range []string{"", "templates", "jobs"} {
		if err := os.MkdirAll(filepath.Join(wsPath, sub), 0755); err != nil {
			return nil, fmt.Errorf("create workspace dir: %w", err)
		}
	}

	ws := &Workspace{
		ID:        id,
		Name:      name,
		Path:      wsPath,
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}
	m.workspaces[ws.ID] = ws

	if err := m.saveRegistry(); err != nil {
		return nil, err
	}
	return ws, nil
}

// Link adds an existing external directory as a workspace (e.g. a git clone).
// Creates templates/ and jobs/ subdirs if they're missing.
func (m *Manager) Link(name, dirPath string) (*Workspace, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if name == "" {
		return nil, fmt.Errorf("workspace name is required")
	}

	// Resolve and validate path
	absPath, err := filepath.Abs(dirPath)
	if err != nil {
		return nil, fmt.Errorf("resolve path: %w", err)
	}
	info, err := os.Stat(absPath)
	if err != nil {
		return nil, fmt.Errorf("directory not found: %w", err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("%q is not a directory", absPath)
	}

	// Ensure subdirs exist
	os.MkdirAll(filepath.Join(absPath, "templates"), 0755)
	os.MkdirAll(filepath.Join(absPath, "jobs"), 0755)

	ws := &Workspace{
		ID:        uuid.New().String()[:8],
		Name:      name,
		Path:      absPath,
		IsGitRepo: isGitRepo(absPath),
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}
	m.workspaces[ws.ID] = ws

	if err := m.saveRegistry(); err != nil {
		return nil, err
	}
	return ws, nil
}

// Rename changes a workspace name.
func (m *Manager) Rename(id, newName string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	ws, ok := m.workspaces[id]
	if !ok {
		return fmt.Errorf("workspace %q not found", id)
	}
	ws.Name = newName
	ws.UpdatedAt = time.Now()
	return m.saveRegistry()
}

// Delete removes a workspace. Does not delete external linked directories.
func (m *Manager) Delete(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	ws, ok := m.workspaces[id]
	if !ok {
		return fmt.Errorf("workspace %q not found", id)
	}
	if ws.IsDefault {
		return fmt.Errorf("cannot delete the default workspace")
	}

	// Only delete directory if it lives inside our rootDir
	if strings.HasPrefix(ws.Path, m.rootDir) {
		os.RemoveAll(ws.Path)
	}

	delete(m.workspaces, id)

	if m.activeID == id {
		m.activeID = "default"
	}

	return m.saveRegistry()
}

// --- Helper: resolve workspace subpath ---

func (m *Manager) wsDir(wsID, sub string) (string, error) {
	m.mu.RLock()
	ws, ok := m.workspaces[wsID]
	m.mu.RUnlock()
	if !ok {
		return "", fmt.Errorf("workspace %q not found", wsID)
	}
	dir := filepath.Join(ws.Path, sub)
	os.MkdirAll(dir, 0755)
	return dir, nil
}

// --- Template listing within a workspace ---

// ListTemplates returns all template JSON files in a workspace's templates/ dir.
func (m *Manager) ListTemplates(wsID string) ([]TemplateFile, error) {
	dir, err := m.wsDir(wsID, "templates")
	if err != nil {
		return nil, err
	}
	return m.readTemplateDir(dir)
}

// ListWorkflows is an alias for ListTemplates (backward compat).
func (m *Manager) ListWorkflows(wsID string) ([]WorkflowFile, error) {
	return m.ListTemplates(wsID)
}

func (m *Manager) readTemplateDir(dirPath string) ([]TemplateFile, error) {
	entries, err := os.ReadDir(dirPath)
	if err != nil {
		return nil, fmt.Errorf("read dir: %w", err)
	}

	var files []TemplateFile
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		wf, err := m.readTemplateFile(dirPath, e.Name())
		if err != nil {
			continue
		}
		files = append(files, *wf)
	}

	sort.Slice(files, func(i, j int) bool {
		return files[i].ModifiedAt.After(files[j].ModifiedAt)
	})
	return files, nil
}

func (m *Manager) readTemplateFile(dirPath, filename string) (*TemplateFile, error) {
	fpath := filepath.Join(dirPath, filename)
	data, err := os.ReadFile(fpath)
	if err != nil {
		return nil, err
	}

	var def struct {
		ID          string            `json:"id"`
		Name        string            `json:"name"`
		Description string            `json:"description"`
		Category    string            `json:"category"`
		Steps       []json.RawMessage `json:"steps"`
	}
	if err := json.Unmarshal(data, &def); err != nil {
		return nil, err
	}
	if def.Name == "" {
		return nil, fmt.Errorf("not a workflow file")
	}

	fi, _ := os.Stat(fpath)
	modTime := time.Now()
	if fi != nil {
		modTime = fi.ModTime()
	}

	return &TemplateFile{
		ID:          def.ID,
		Name:        def.Name,
		Description: def.Description,
		Category:    def.Category,
		StepCount:   len(def.Steps),
		Filename:    filename,
		ModifiedAt:  modTime,
	}, nil
}

// --- Job listing within a workspace ---

// ListJobs returns all job JSON files in a workspace's jobs/ dir.
func (m *Manager) ListJobs(wsID string) ([]JobFile, error) {
	dir, err := m.wsDir(wsID, "jobs")
	if err != nil {
		return nil, err
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("read jobs dir: %w", err)
	}

	var jobs []JobFile
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		fpath := filepath.Join(dir, e.Name())
		data, err := os.ReadFile(fpath)
		if err != nil {
			continue
		}
		var j JobFile
		if json.Unmarshal(data, &j) != nil {
			continue
		}
		if j.Name == "" {
			continue
		}
		j.Filename = e.Name()
		fi, _ := os.Stat(fpath)
		if fi != nil {
			j.UpdatedAt = fi.ModTime()
		}
		jobs = append(jobs, j)
	}

	sort.Slice(jobs, func(i, j int) bool {
		return jobs[i].UpdatedAt.After(jobs[j].UpdatedAt)
	})
	return jobs, nil
}

// SaveJob persists a job to the workspace's jobs/ dir.
func (m *Manager) SaveJob(wsID string, job *JobFile) error {
	dir, err := m.wsDir(wsID, "jobs")
	if err != nil {
		return err
	}

	if job.ID == "" {
		job.ID = uuid.New().String()[:8]
	}
	if job.Name == "" {
		return fmt.Errorf("job name is required")
	}
	if job.CreatedAt.IsZero() {
		job.CreatedAt = time.Now()
	}
	job.UpdatedAt = time.Now()

	filename := sanitizeDirName(job.Name) + ".json"
	// If updating an existing job, keep its filename
	if job.Filename != "" {
		filename = filepath.Base(job.Filename)
	}
	job.Filename = filename

	formatted, err := json.MarshalIndent(job, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, filename), formatted, 0644)
}

// LoadJob reads a job file from a workspace.
func (m *Manager) LoadJob(wsID, filename string) (*JobFile, error) {
	dir, err := m.wsDir(wsID, "jobs")
	if err != nil {
		return nil, err
	}
	clean := filepath.Base(filename)
	data, err := os.ReadFile(filepath.Join(dir, clean))
	if err != nil {
		return nil, err
	}
	var j JobFile
	if err := json.Unmarshal(data, &j); err != nil {
		return nil, err
	}
	j.Filename = clean
	return &j, nil
}

// DeleteJob removes a job file from a workspace.
func (m *Manager) DeleteJob(wsID, filename string) error {
	dir, err := m.wsDir(wsID, "jobs")
	if err != nil {
		return err
	}
	return os.Remove(filepath.Join(dir, filepath.Base(filename)))
}

// UpdateJobRunStatus updates a job's last-run metadata after execution.
func (m *Manager) UpdateJobRunStatus(wsID, filename, status string) error {
	job, err := m.LoadJob(wsID, filename)
	if err != nil {
		return err
	}
	job.LastRunAt = time.Now()
	job.LastStatus = status
	job.RunCount++
	return m.SaveJob(wsID, job)
}

// --- Template import / export ---

// ExportTemplate writes a workflow definition to the workspace's templates/ dir.
func (m *Manager) ExportTemplate(wsID string, workflowDef []byte) (string, error) {
	dir, err := m.wsDir(wsID, "templates")
	if err != nil {
		return "", err
	}

	var def struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	if err := json.Unmarshal(workflowDef, &def); err != nil {
		return "", fmt.Errorf("invalid workflow JSON: %w", err)
	}
	if def.Name == "" {
		return "", fmt.Errorf("template name is required")
	}

	// Pretty-print for git-friendliness
	var pretty json.RawMessage
	if err := json.Unmarshal(workflowDef, &pretty); err != nil {
		return "", err
	}
	formatted, err := json.MarshalIndent(pretty, "", "  ")
	if err != nil {
		return "", err
	}

	filename := sanitizeDirName(def.Name) + ".json"
	if err := os.WriteFile(filepath.Join(dir, filename), formatted, 0644); err != nil {
		return "", fmt.Errorf("write template: %w", err)
	}

	m.mu.Lock()
	if ws, ok := m.workspaces[wsID]; ok {
		ws.UpdatedAt = time.Now()
		m.saveRegistry()
	}
	m.mu.Unlock()

	return filename, nil
}

// ExportWorkflow is an alias for ExportTemplate (backward compat).
func (m *Manager) ExportWorkflow(wsID string, workflowDef []byte) (string, error) {
	return m.ExportTemplate(wsID, workflowDef)
}

// ExportWorkflowToPath writes a workflow definition to an arbitrary path.
func (m *Manager) ExportWorkflowToPath(workflowDef []byte, destPath string) error {
	var pretty json.RawMessage
	if err := json.Unmarshal(workflowDef, &pretty); err != nil {
		return fmt.Errorf("invalid JSON: %w", err)
	}
	formatted, err := json.MarshalIndent(pretty, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(destPath, formatted, 0644)
}

// ImportWorkflow reads a workflow JSON file from disk and returns its contents.
func (m *Manager) ImportWorkflow(filePath string) ([]byte, error) {
	absPath, err := filepath.Abs(filePath)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(absPath)
	if err != nil {
		return nil, fmt.Errorf("read file: %w", err)
	}

	// Validate it looks like a workflow template
	var def struct {
		Name  string            `json:"name"`
		Steps []json.RawMessage `json:"steps"`
	}
	if err := json.Unmarshal(data, &def); err != nil {
		return nil, fmt.Errorf("invalid JSON: %w", err)
	}
	if def.Name == "" {
		return nil, fmt.Errorf("file does not contain a valid workflow (missing 'name')")
	}
	if len(def.Steps) == 0 {
		return nil, fmt.Errorf("workflow has no steps")
	}

	return data, nil
}

// LoadTemplate reads a specific template file from a workspace.
func (m *Manager) LoadTemplate(wsID, filename string) ([]byte, error) {
	dir, err := m.wsDir(wsID, "templates")
	if err != nil {
		return nil, err
	}
	clean := filepath.Base(filename)
	return os.ReadFile(filepath.Join(dir, clean))
}

// LoadWorkflow is an alias for LoadTemplate (backward compat).
func (m *Manager) LoadWorkflow(wsID, filename string) ([]byte, error) {
	return m.LoadTemplate(wsID, filename)
}

// DeleteTemplate removes a template file from a workspace.
func (m *Manager) DeleteTemplate(wsID, filename string) error {
	dir, err := m.wsDir(wsID, "templates")
	if err != nil {
		return err
	}
	return os.Remove(filepath.Join(dir, filepath.Base(filename)))
}

// DeleteWorkflowFile is an alias for DeleteTemplate (backward compat).
func (m *Manager) DeleteWorkflowFile(wsID, filename string) error {
	return m.DeleteTemplate(wsID, filename)
}

// ListWorkspaceWorkflows is an alias for ListTemplates (backward compat).
func (m *Manager) ListWorkspaceWorkflows(wsID string) ([]TemplateFile, error) {
	return m.ListTemplates(wsID)
}

// --- Git helpers ---

// GitStatus returns basic git status information for a workspace.
func (m *Manager) GitStatus(wsID string) map[string]interface{} {
	m.mu.RLock()
	ws, ok := m.workspaces[wsID]
	m.mu.RUnlock()

	result := map[string]interface{}{
		"is_git_repo": false,
	}
	if !ok {
		return result
	}

	result["is_git_repo"] = isGitRepo(ws.Path)
	result["path"] = ws.Path

	if isGitRepo(ws.Path) {
		headPath := filepath.Join(ws.Path, ".git", "HEAD")
		if data, err := os.ReadFile(headPath); err == nil {
			ref := strings.TrimSpace(string(data))
			if strings.HasPrefix(ref, "ref: refs/heads/") {
				result["branch"] = strings.TrimPrefix(ref, "ref: refs/heads/")
			} else {
				result["branch"] = ref[:min(8, len(ref))]
			}
		}
	}

	return result
}

// --- Helpers ---

func isGitRepo(dirPath string) bool {
	info, err := os.Stat(filepath.Join(dirPath, ".git"))
	return err == nil && info.IsDir()
}

func sanitizeDirName(name string) string {
	var b strings.Builder
	for _, c := range strings.ToLower(name) {
		if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-' || c == '_' {
			b.WriteRune(c)
		} else if c == ' ' {
			b.WriteRune('-')
		}
	}
	result := b.String()
	if result == "" {
		result = "workspace"
	}
	return result
}
