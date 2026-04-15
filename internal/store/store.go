// Package store provides local file-based persistence for SquadLogic data
// including workflows, skills, payloads, and other user-created content.
//
// Default storage directory: ~/.squad_logic/
// Structure:
//
//	~/.squad_logic/
//	├── workflows/      (custom workflow definitions)
//	├── skills/         (saved skills)
//	├── payloads/       (reusable test payloads)
//	├── runs/           (workflow run history)
//	└── exports/        (exported reports/data)
package store

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Store manages local file-based persistence.
type Store struct {
	mu      sync.RWMutex
	rootDir string

	// Cached storage info (avoids repeated filesystem walks)
	cachedStorageInfo   map[string]interface{}
	cachedStorageInfoAt time.Time
}

// New creates a Store rooted at the given directory.
// Creates the directory tree if it doesn't exist.
func New(rootDir string) (*Store, error) {
	s := &Store{rootDir: rootDir}

	// Create subdirectories
	for _, sub := range []string{"workflows", "skills", "payloads", "runs", "exports", "discoveries", "jobs", "test_suites", "test_suite_runs", "sessions"} {
		dir := filepath.Join(rootDir, sub)
		if err := os.MkdirAll(dir, 0700); err != nil {
			return nil, fmt.Errorf("create %s dir: %w", sub, err)
		}
	}
	return s, nil
}

// RootDir returns the storage root path.
func (s *Store) RootDir() string {
	return s.rootDir
}

// DefaultRootDir returns the default storage path (~/.squad_logic).
func DefaultRootDir() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".squad_logic")
}

// --- Generic JSON file operations ---

// SaveJSON writes data as formatted JSON to a file under the given subdirectory.
func (s *Store) SaveJSON(subDir, filename string, data interface{}) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	filename = sanitizeFilename(filename)
	dir := filepath.Join(s.rootDir, subDir)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}

	b, err := json.Marshal(data)
	if err != nil {
		return fmt.Errorf("marshal: %w", err)
	}

	path := filepath.Join(dir, filename)
	return os.WriteFile(path, b, 0600)
}

// LoadJSON reads a JSON file from a subdirectory into dest.
func (s *Store) LoadJSON(subDir, filename string, dest interface{}) error {
	s.mu.RLock()
	defer s.mu.RUnlock()

	path := filepath.Join(s.rootDir, subDir, sanitizeFilename(filename))
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, dest)
}

// DeleteFile removes a file from a subdirectory.
func (s *Store) DeleteFile(subDir, filename string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	path := filepath.Join(s.rootDir, subDir, sanitizeFilename(filename))
	return os.Remove(path)
}

// ListFiles returns filenames in a subdirectory, optionally filtered by extension.
func (s *Store) ListFiles(subDir, ext string) ([]string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	dir := filepath.Join(s.rootDir, subDir)
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}

	var names []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		if ext == "" || strings.HasSuffix(e.Name(), ext) {
			names = append(names, e.Name())
		}
	}
	return names, nil
}

// --- Typed helpers ---

// SaveWorkflow persists a workflow definition.
func (s *Store) SaveWorkflow(id string, data interface{}) error {
	return s.SaveJSON("workflows", id+".json", data)
}

// LoadWorkflow reads a workflow definition.
func (s *Store) LoadWorkflow(id string, dest interface{}) error {
	return s.LoadJSON("workflows", id+".json", dest)
}

// DeleteWorkflow removes a workflow file.
func (s *Store) DeleteWorkflow(id string) error {
	return s.DeleteFile("workflows", id+".json")
}

// ListWorkflows returns IDs of saved workflows.
func (s *Store) ListWorkflows() ([]string, error) {
	files, err := s.ListFiles("workflows", ".json")
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(files))
	for i, f := range files {
		ids[i] = strings.TrimSuffix(f, ".json")
	}
	return ids, nil
}

// SaveSkill persists a skill definition.
func (s *Store) SaveSkill(id string, data interface{}) error {
	return s.SaveJSON("skills", id+".json", data)
}

// LoadSkill reads a skill definition.
func (s *Store) LoadSkill(id string, dest interface{}) error {
	return s.LoadJSON("skills", id+".json", dest)
}

// DeleteSkill removes a skill file.
func (s *Store) DeleteSkill(id string) error {
	return s.DeleteFile("skills", id+".json")
}

// ListSkills returns IDs of saved skills.
func (s *Store) ListSkills() ([]string, error) {
	files, err := s.ListFiles("skills", ".json")
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(files))
	for i, f := range files {
		ids[i] = strings.TrimSuffix(f, ".json")
	}
	return ids, nil
}

// SavePayload persists a reusable test payload.
func (s *Store) SavePayload(name string, data interface{}) error {
	return s.SaveJSON("payloads", name+".json", data)
}

// LoadPayload reads a payload.
func (s *Store) LoadPayload(name string, dest interface{}) error {
	return s.LoadJSON("payloads", name+".json", dest)
}

// DeletePayload removes a payload file.
func (s *Store) DeletePayload(name string) error {
	return s.DeleteFile("payloads", name+".json")
}

// ListPayloads returns names of saved payloads.
func (s *Store) ListPayloads() ([]string, error) {
	files, err := s.ListFiles("payloads", ".json")
	if err != nil {
		return nil, err
	}
	names := make([]string, len(files))
	for i, f := range files {
		names[i] = strings.TrimSuffix(f, ".json")
	}
	return names, nil
}

// SaveRun persists a workflow run result.
func (s *Store) SaveRun(id string, data interface{}) error {
	return s.SaveJSON("runs", id+".json", data)
}

// ListRuns returns IDs of saved runs.
func (s *Store) ListRuns() ([]string, error) {
	files, err := s.ListFiles("runs", ".json")
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(files))
	for i, f := range files {
		ids[i] = strings.TrimSuffix(f, ".json")
	}
	return ids, nil
}

// GetStorageInfo returns info about the storage directory.
// Results are cached for 5 minutes to avoid repeated filesystem walks.
func (s *Store) GetStorageInfo() map[string]interface{} {
	s.mu.RLock()
	if s.cachedStorageInfo != nil && time.Since(s.cachedStorageInfoAt) < 5*time.Minute {
		result := s.cachedStorageInfo
		s.mu.RUnlock()
		return result
	}
	s.mu.RUnlock()

	info := map[string]interface{}{
		"root_dir": s.rootDir,
	}
	for _, sub := range []string{"workflows", "skills", "payloads", "runs", "exports", "discoveries", "jobs", "test_suites", "test_suite_runs", "sessions", "env_profiles"} {
		dir := filepath.Join(s.rootDir, sub)
		entries, _ := os.ReadDir(dir)
		count := 0
		for _, e := range entries {
			if !e.IsDir() {
				count++
			}
		}
		info[sub+"_count"] = count
	}
	var totalSize int64
	filepath.Walk(s.rootDir, func(_ string, fi os.FileInfo, _ error) error {
		if fi != nil && !fi.IsDir() {
			totalSize += fi.Size()
		}
		return nil
	})
	info["total_size_bytes"] = totalSize
	info["total_size_mb"] = float64(totalSize) / (1024 * 1024)

	s.mu.Lock()
	s.cachedStorageInfo = info
	s.cachedStorageInfoAt = time.Now()
	s.mu.Unlock()

	return info
}

// --- Discovery helpers ---

// SaveDiscovery persists a discovery.
func (s *Store) SaveDiscovery(id string, data interface{}) error {
	return s.SaveJSON("discoveries", id+".json", data)
}

// LoadDiscovery reads a discovery.
func (s *Store) LoadDiscovery(id string, dest interface{}) error {
	return s.LoadJSON("discoveries", id+".json", dest)
}

// DeleteDiscovery removes a discovery file.
func (s *Store) DeleteDiscovery(id string) error {
	return s.DeleteFile("discoveries", id+".json")
}

// ListDiscoveries returns IDs of saved discoveries.
func (s *Store) ListDiscoveries() ([]string, error) {
	files, err := s.ListFiles("discoveries", ".json")
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(files))
	for i, f := range files {
		ids[i] = strings.TrimSuffix(f, ".json")
	}
	return ids, nil
}

// --- Workflow Jobs ---

// SaveJob persists a workflow job.
func (s *Store) SaveJob(id string, data interface{}) error {
	return s.SaveJSON("jobs", id+".json", data)
}

// LoadJob reads a workflow job.
func (s *Store) LoadJob(id string, dest interface{}) error {
	return s.LoadJSON("jobs", id+".json", dest)
}

// DeleteJob removes a job file.
func (s *Store) DeleteJob(id string) error {
	return s.DeleteFile("jobs", id+".json")
}

// ListJobs returns IDs of saved jobs.
func (s *Store) ListJobs() ([]string, error) {
	files, err := s.ListFiles("jobs", ".json")
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(files))
	for i, f := range files {
		ids[i] = strings.TrimSuffix(f, ".json")
	}
	return ids, nil
}

// --- Test Suites ---

// SaveTestSuite persists a test suite.
func (s *Store) SaveTestSuite(id string, data interface{}) error {
	return s.SaveJSON("test_suites", id+".json", data)
}

// LoadTestSuite reads a test suite.
func (s *Store) LoadTestSuite(id string, dest interface{}) error {
	return s.LoadJSON("test_suites", id+".json", dest)
}

// DeleteTestSuite removes a test suite file.
func (s *Store) DeleteTestSuite(id string) error {
	return s.DeleteFile("test_suites", id+".json")
}

// ListTestSuites returns IDs of saved test suites.
func (s *Store) ListTestSuites() ([]string, error) {
	files, err := s.ListFiles("test_suites", ".json")
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(files))
	for i, f := range files {
		ids[i] = strings.TrimSuffix(f, ".json")
	}
	return ids, nil
}

// SaveTestSuiteRun persists a test suite run result.
func (s *Store) SaveTestSuiteRun(id string, data interface{}) error {
	return s.SaveJSON("test_suite_runs", id+".json", data)
}

// ListTestSuiteRuns returns IDs of saved test suite runs.
func (s *Store) ListTestSuiteRuns() ([]string, error) {
	files, err := s.ListFiles("test_suite_runs", ".json")
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(files))
	for i, f := range files {
		ids[i] = strings.TrimSuffix(f, ".json")
	}
	return ids, nil
}

// --- Environment Profiles ---

func (s *Store) SaveEnvProfile(id string, data interface{}) error {
	return s.SaveJSON("env_profiles", id+".json", data)
}

func (s *Store) LoadEnvProfile(id string, dest interface{}) error {
	return s.LoadJSON("env_profiles", id+".json", dest)
}

func (s *Store) DeleteEnvProfile(id string) error {
	return s.DeleteFile("env_profiles", id+".json")
}

func (s *Store) ListEnvProfiles() ([]string, error) {
	files, err := s.ListFiles("env_profiles", ".json")
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(files))
	for i, f := range files {
		ids[i] = strings.TrimSuffix(f, ".json")
	}
	return ids, nil
}

// --- Helpers ---

func sanitizeFilename(name string) string {
	// Allow only safe characters
	var b strings.Builder
	for _, c := range name {
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') ||
			c == '-' || c == '_' || c == '.' {
			b.WriteRune(c)
		}
	}
	result := b.String()
	if result == "" {
		result = fmt.Sprintf("unnamed_%d", time.Now().UnixMilli())
	}
	return result
}
