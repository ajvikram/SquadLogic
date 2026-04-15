package gitclient

import (
	"context"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"sync"
)

// BlastRadius represents the full impact analysis of a pull request.
type BlastRadius struct {
	PR           PRDetail          `json:"pr"`
	ChangedFiles []PRFile          `json:"changed_files"`
	ImpactAreas  []ImpactArea      `json:"impact_areas"`
	Dependencies []Dependency      `json:"dependencies"`
	RiskScore    int               `json:"risk_score"`    // 0-100
	RiskLevel    string            `json:"risk_level"`    // low, medium, high, critical
	Summary      string            `json:"summary"`
	Stats        BlastStats        `json:"stats"`
	FileTree     []FileTreeNode    `json:"file_tree"`
}

// ImpactArea groups changed files by their functional domain.
type ImpactArea struct {
	Name        string   `json:"name"`
	Category    string   `json:"category"` // backend, frontend, infra, config, test, docs, ci
	FileCount   int      `json:"file_count"`
	Additions   int      `json:"additions"`
	Deletions   int      `json:"deletions"`
	Files       []string `json:"files"`
	RiskFactor  string   `json:"risk_factor"` // low, medium, high
}

// Dependency represents a detected dependency relationship.
type Dependency struct {
	Source    string `json:"source"`    // the changed file
	Target    string `json:"target"`    // the dependent file/package
	Type      string `json:"type"`      // import, config, migration, api, deployment
	Direction string `json:"direction"` // upstream (source depends on target) or downstream (target depends on source)
}

// BlastStats holds aggregate statistics.
type BlastStats struct {
	TotalFiles      int            `json:"total_files"`
	TotalAdditions  int            `json:"total_additions"`
	TotalDeletions  int            `json:"total_deletions"`
	ByCategory      map[string]int `json:"by_category"`
	ByStatus        map[string]int `json:"by_status"`
	LanguageBreakdown map[string]int `json:"language_breakdown"`
}

// FileTreeNode represents a node in the file hierarchy for visualization.
type FileTreeNode struct {
	Name     string         `json:"name"`
	Path     string         `json:"path"`
	Type     string         `json:"type"` // file or dir
	Status   string         `json:"status,omitempty"`
	Changes  int            `json:"changes,omitempty"`
	Category string         `json:"category,omitempty"`
	Children []FileTreeNode `json:"children,omitempty"`
}

// AnalyzePRBlastRadius fetches a PR's files and computes the full blast radius.
func (c *Client) AnalyzePRBlastRadius(ctx context.Context, ownerRepo string, prNumber int) (*BlastRadius, error) {
	// Fetch PR detail and changed files in parallel (independent API calls)
	var detail *PRDetail
	var files []PRFile
	var detailErr, filesErr error

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		detail, detailErr = c.GetPRDetail(ctx, ownerRepo, prNumber)
	}()
	go func() {
		defer wg.Done()
		files, filesErr = c.GetPRFiles(ctx, ownerRepo, prNumber)
	}()
	wg.Wait()

	if detailErr != nil {
		return nil, fmt.Errorf("get PR detail: %w", detailErr)
	}
	if filesErr != nil {
		return nil, fmt.Errorf("get PR files: %w", filesErr)
	}

	br := &BlastRadius{
		PR:           *detail,
		ChangedFiles: files,
	}

	// Compute statistics
	br.Stats = computeStats(files)

	// Identify impact areas
	br.ImpactAreas = classifyImpactAreas(files)

	// Detect dependencies
	br.Dependencies = detectDependencies(files)

	// Build file tree
	br.FileTree = buildFileTree(files)

	// Calculate risk score
	br.RiskScore, br.RiskLevel = calculateRisk(br)

	// Generate summary
	br.Summary = generateSummary(br)

	return br, nil
}

// computeStats aggregates statistics from the changed files.
func computeStats(files []PRFile) BlastStats {
	stats := BlastStats{
		TotalFiles:        len(files),
		ByCategory:        make(map[string]int),
		ByStatus:          make(map[string]int),
		LanguageBreakdown: make(map[string]int),
	}
	for _, f := range files {
		stats.TotalAdditions += f.Additions
		stats.TotalDeletions += f.Deletions
		stats.ByStatus[f.Status]++
		cat := categorizeFile(f.Filename)
		stats.ByCategory[cat]++
		lang := detectLanguage(f.Filename)
		if lang != "" {
			stats.LanguageBreakdown[lang]++
		}
	}
	return stats
}

// classifyImpactAreas groups changed files into functional areas.
func classifyImpactAreas(files []PRFile) []ImpactArea {
	areaMap := make(map[string]*ImpactArea)

	for _, f := range files {
		cat := categorizeFile(f.Filename)
		area := detectArea(f.Filename, cat)

		key := area + "|" + cat
		ia, ok := areaMap[key]
		if !ok {
			ia = &ImpactArea{
				Name:     area,
				Category: cat,
			}
			areaMap[key] = ia
		}
		ia.FileCount++
		ia.Additions += f.Additions
		ia.Deletions += f.Deletions
		ia.Files = append(ia.Files, f.Filename)
	}

	// Assign risk factors
	var areas []ImpactArea
	for _, ia := range areaMap {
		ia.RiskFactor = areaRiskFactor(ia)
		areas = append(areas, *ia)
	}

	// Sort by risk factor desc, then by file count desc
	sort.Slice(areas, func(i, j int) bool {
		ri, rj := riskOrd(areas[i].RiskFactor), riskOrd(areas[j].RiskFactor)
		if ri != rj {
			return ri > rj
		}
		return areas[i].FileCount > areas[j].FileCount
	})

	return areas
}

// detectDependencies analyzes patches for import/config/deployment relationships.
func detectDependencies(files []PRFile) []Dependency {
	var deps []Dependency
	changedSet := make(map[string]bool)
	for _, f := range files {
		changedSet[f.Filename] = true
	}

	for _, f := range files {
		// Detect based on file type and patch content
		deps = append(deps, detectFileDependencies(f, changedSet)...)
	}

	// Deduplicate
	seen := make(map[string]bool)
	var unique []Dependency
	for _, d := range deps {
		key := d.Source + "|" + d.Target + "|" + d.Type
		if !seen[key] {
			seen[key] = true
			unique = append(unique, d)
		}
	}
	return unique
}

// detectFileDependencies finds dependencies for a single changed file.
func detectFileDependencies(f PRFile, changedSet map[string]bool) []Dependency {
	var deps []Dependency

	ext := strings.ToLower(filepath.Ext(f.Filename))
	dir := filepath.Dir(f.Filename)

	// 1. Package/module file changes affect all files in the directory
	base := filepath.Base(f.Filename)
	if isPackageFile(base) {
		deps = append(deps, Dependency{
			Source:    f.Filename,
			Target:    dir + "/*",
			Type:      "config",
			Direction: "downstream",
		})
	}

	// 2. Parse patch for import/require statements pointing to other changed files
	if f.Patch != "" {
		for _, line := range strings.Split(f.Patch, "\n") {
			if !strings.HasPrefix(line, "+") || strings.HasPrefix(line, "+++") {
				continue
			}
			line = strings.TrimPrefix(line, "+")

			// Go imports
			if strings.Contains(line, `"`) && (strings.Contains(line, "import") || strings.HasPrefix(strings.TrimSpace(line), `"`)) {
				if imp := extractGoImport(line); imp != "" {
					deps = append(deps, Dependency{
						Source:    f.Filename,
						Target:    imp,
						Type:      "import",
						Direction: "upstream",
					})
				}
			}

			// JS/TS imports
			if strings.Contains(line, "import ") || strings.Contains(line, "require(") || strings.Contains(line, "from '") || strings.Contains(line, `from "`) {
				if imp := extractJSImport(line); imp != "" {
					deps = append(deps, Dependency{
						Source:    f.Filename,
						Target:    imp,
						Type:      "import",
						Direction: "upstream",
					})
				}
			}
		}
	}

	// 3. Infrastructure/deployment files
	if isInfraFile(f.Filename) {
		deps = append(deps, Dependency{
			Source:    f.Filename,
			Target:    "deployment/*",
			Type:      "deployment",
			Direction: "downstream",
		})
	}

	// 4. Database migration files
	if isMigrationFile(f.Filename) {
		deps = append(deps, Dependency{
			Source:    f.Filename,
			Target:    "database/schema",
			Type:      "migration",
			Direction: "downstream",
		})
	}

	// 5. API definition files (OpenAPI, proto, GraphQL)
	if isAPIDefFile(f.Filename) {
		deps = append(deps, Dependency{
			Source:    f.Filename,
			Target:    "api/consumers",
			Type:      "api",
			Direction: "downstream",
		})
	}

	// 6. Cross-file references within the same PR
	for other := range changedSet {
		if other == f.Filename {
			continue
		}
		if samePackage(f.Filename, other) && ext == filepath.Ext(other) {
			deps = append(deps, Dependency{
				Source:    f.Filename,
				Target:    other,
				Type:      "import",
				Direction: "lateral",
			})
		}
	}

	return deps
}

// buildFileTree creates a hierarchical view of changed files.
func buildFileTree(files []PRFile) []FileTreeNode {
	root := make(map[string]*FileTreeNode) // top-level dirs

	for _, f := range files {
		parts := strings.Split(f.Filename, "/")
		cat := categorizeFile(f.Filename)

		if len(parts) == 1 {
			// Root-level file
			root[f.Filename] = &FileTreeNode{
				Name:     f.Filename,
				Path:     f.Filename,
				Type:     "file",
				Status:   f.Status,
				Changes:  f.Changes,
				Category: cat,
			}
			continue
		}

		topDir := parts[0]
		if _, ok := root[topDir]; !ok {
			root[topDir] = &FileTreeNode{
				Name: topDir,
				Path: topDir,
				Type: "dir",
			}
		}

		root[topDir].Children = append(root[topDir].Children, FileTreeNode{
			Name:     strings.Join(parts[1:], "/"),
			Path:     f.Filename,
			Type:     "file",
			Status:   f.Status,
			Changes:  f.Changes,
			Category: cat,
		})
		root[topDir].Changes += f.Changes
	}

	var nodes []FileTreeNode
	for _, n := range root {
		nodes = append(nodes, *n)
	}
	sort.Slice(nodes, func(i, j int) bool {
		return nodes[i].Changes > nodes[j].Changes
	})
	return nodes
}

// calculateRisk assigns a 0-100 risk score based on multiple signals.
func calculateRisk(br *BlastRadius) (int, string) {
	score := 0

	// File count factor (0-25)
	switch {
	case br.Stats.TotalFiles > 50:
		score += 25
	case br.Stats.TotalFiles > 20:
		score += 20
	case br.Stats.TotalFiles > 10:
		score += 15
	case br.Stats.TotalFiles > 5:
		score += 10
	default:
		score += 5
	}

	// Change volume factor (0-20)
	totalChanges := br.Stats.TotalAdditions + br.Stats.TotalDeletions
	switch {
	case totalChanges > 2000:
		score += 20
	case totalChanges > 500:
		score += 15
	case totalChanges > 100:
		score += 10
	default:
		score += 5
	}

	// Category diversity (0-15)
	catCount := len(br.Stats.ByCategory)
	switch {
	case catCount >= 5:
		score += 15
	case catCount >= 3:
		score += 10
	default:
		score += 5
	}

	// High-risk area presence (0-25)
	for _, area := range br.ImpactAreas {
		switch area.RiskFactor {
		case "high":
			score += 8
		case "medium":
			score += 4
		}
	}
	if score > 85 {
		score = 85
	}

	// Dependency count (0-15)
	switch {
	case len(br.Dependencies) > 20:
		score += 15
	case len(br.Dependencies) > 10:
		score += 10
	case len(br.Dependencies) > 5:
		score += 7
	default:
		score += 3
	}

	if score > 100 {
		score = 100
	}

	level := "low"
	switch {
	case score >= 75:
		level = "critical"
	case score >= 50:
		level = "high"
	case score >= 25:
		level = "medium"
	}

	return score, level
}

// generateSummary produces a human-readable summary of the blast radius.
func generateSummary(br *BlastRadius) string {
	var sb strings.Builder

	sb.WriteString(fmt.Sprintf("**PR #%d** — %s\n", br.PR.Number, br.PR.Title))
	sb.WriteString(fmt.Sprintf("**Author:** %s | **Branch:** %s → %s\n", br.PR.Author, br.PR.Head, br.PR.Base))
	sb.WriteString(fmt.Sprintf("**Risk:** %s (%d/100)\n\n", strings.ToUpper(br.RiskLevel), br.RiskScore))

	sb.WriteString(fmt.Sprintf("**Changes:** %d files | +%d / -%d lines\n\n",
		br.Stats.TotalFiles, br.Stats.TotalAdditions, br.Stats.TotalDeletions))

	// Impact areas
	if len(br.ImpactAreas) > 0 {
		sb.WriteString("**Impact Areas:**\n")
		for _, ia := range br.ImpactAreas {
			risk := ""
			if ia.RiskFactor == "high" {
				risk = " ⚠️"
			} else if ia.RiskFactor == "medium" {
				risk = " ⚡"
			}
			sb.WriteString(fmt.Sprintf("- **%s** (%s): %d files (+%d/-%d)%s\n",
				ia.Name, ia.Category, ia.FileCount, ia.Additions, ia.Deletions, risk))
		}
		sb.WriteString("\n")
	}

	// Dependencies
	if len(br.Dependencies) > 0 {
		sb.WriteString(fmt.Sprintf("**Dependencies:** %d detected\n", len(br.Dependencies)))
		byType := make(map[string]int)
		for _, d := range br.Dependencies {
			byType[d.Type]++
		}
		for t, c := range byType {
			sb.WriteString(fmt.Sprintf("- %s: %d\n", t, c))
		}
	}

	return sb.String()
}

// --- classification helpers ---

func categorizeFile(path string) string {
	lower := strings.ToLower(path)

	// CI/CD
	if strings.Contains(lower, ".github/") || strings.Contains(lower, "jenkins") ||
		strings.Contains(lower, ".gitlab-ci") || strings.Contains(lower, "azure-pipelines") ||
		strings.Contains(lower, ".circleci") {
		return "ci"
	}

	// Infrastructure/deployment
	if isInfraFile(path) {
		return "infra"
	}

	// Tests
	if strings.Contains(lower, "_test.") || strings.Contains(lower, ".test.") ||
		strings.Contains(lower, ".spec.") || strings.Contains(lower, "__tests__") ||
		strings.Contains(lower, "test/") || strings.Contains(lower, "tests/") {
		return "test"
	}

	// Documentation
	if strings.HasSuffix(lower, ".md") || strings.HasSuffix(lower, ".txt") ||
		strings.HasSuffix(lower, ".rst") || strings.Contains(lower, "docs/") ||
		strings.Contains(lower, "doc/") {
		return "docs"
	}

	// Config files
	if isConfigFile(path) {
		return "config"
	}

	// Frontend
	if strings.Contains(lower, "frontend/") || strings.Contains(lower, "src/lib/") ||
		strings.Contains(lower, "src/components/") || strings.Contains(lower, "src/pages/") ||
		strings.HasSuffix(lower, ".svelte") || strings.HasSuffix(lower, ".vue") ||
		strings.HasSuffix(lower, ".tsx") || strings.HasSuffix(lower, ".jsx") ||
		strings.HasSuffix(lower, ".css") || strings.HasSuffix(lower, ".scss") {
		return "frontend"
	}

	// Backend
	return "backend"
}

func detectArea(path, category string) string {
	dir := filepath.Dir(path)
	parts := strings.Split(dir, "/")

	// Use directory structure to infer area name
	if len(parts) >= 2 {
		// e.g., internal/kubectl → "kubectl", src/lib → "lib"
		return parts[len(parts)-1]
	}
	if len(parts) == 1 && parts[0] != "." {
		return parts[0]
	}

	// Fallback to category
	return category
}

func areaRiskFactor(ia *ImpactArea) string {
	// High risk: infra, config touching security/auth, DB migrations
	if ia.Category == "infra" || ia.Category == "ci" {
		return "high"
	}
	for _, f := range ia.Files {
		lower := strings.ToLower(f)
		if strings.Contains(lower, "security") || strings.Contains(lower, "auth") ||
			strings.Contains(lower, "crypt") || strings.Contains(lower, "credential") ||
			strings.Contains(lower, "secret") || isMigrationFile(f) {
			return "high"
		}
	}
	if ia.Category == "config" || (ia.Category == "backend" && ia.FileCount > 5) {
		return "medium"
	}
	if ia.Category == "test" || ia.Category == "docs" {
		return "low"
	}
	return "medium"
}

func detectLanguage(path string) string {
	ext := strings.ToLower(filepath.Ext(path))
	switch ext {
	case ".go":
		return "Go"
	case ".ts", ".tsx":
		return "TypeScript"
	case ".js", ".jsx":
		return "JavaScript"
	case ".py":
		return "Python"
	case ".java":
		return "Java"
	case ".rs":
		return "Rust"
	case ".rb":
		return "Ruby"
	case ".cs":
		return "C#"
	case ".svelte":
		return "Svelte"
	case ".vue":
		return "Vue"
	case ".css", ".scss", ".less":
		return "CSS"
	case ".html":
		return "HTML"
	case ".sql":
		return "SQL"
	case ".yaml", ".yml":
		return "YAML"
	case ".json":
		return "JSON"
	case ".sh", ".bash":
		return "Shell"
	case ".proto":
		return "Protobuf"
	case ".graphql", ".gql":
		return "GraphQL"
	default:
		return ""
	}
}

func isPackageFile(name string) bool {
	switch strings.ToLower(name) {
	case "package.json", "go.mod", "go.sum", "cargo.toml", "cargo.lock",
		"requirements.txt", "pyproject.toml", "pom.xml", "build.gradle",
		"gemfile", "gemfile.lock", "package-lock.json", "yarn.lock":
		return true
	}
	return false
}

func isInfraFile(path string) bool {
	lower := strings.ToLower(path)
	return strings.HasSuffix(lower, ".bicep") || strings.HasSuffix(lower, ".tf") ||
		strings.Contains(lower, "dockerfile") || strings.Contains(lower, "docker-compose") ||
		strings.Contains(lower, "k8s/") || strings.Contains(lower, "kubernetes/") ||
		strings.Contains(lower, "helm/") || strings.Contains(lower, "deploy/") ||
		strings.Contains(lower, "infra/") || strings.Contains(lower, "terraform/") ||
		strings.Contains(lower, "pulumi/")
}

func isConfigFile(path string) bool {
	lower := strings.ToLower(filepath.Base(path))
	return lower == ".env" || lower == ".env.example" ||
		strings.HasPrefix(lower, ".env.") ||
		lower == "config.yaml" || lower == "config.yml" || lower == "config.json" ||
		lower == "application.properties" || lower == "application.yml" ||
		lower == "appsettings.json" || lower == "tsconfig.json" ||
		lower == "vite.config.ts" || lower == "webpack.config.js" ||
		lower == "eslint.config.js" || lower == ".eslintrc.json"
}

func isMigrationFile(path string) bool {
	lower := strings.ToLower(path)
	return strings.Contains(lower, "migration") || strings.Contains(lower, "migrate") ||
		(strings.HasSuffix(lower, ".sql") && (strings.Contains(lower, "up") || strings.Contains(lower, "down")))
}

func isAPIDefFile(path string) bool {
	lower := strings.ToLower(path)
	return strings.HasSuffix(lower, ".proto") || strings.HasSuffix(lower, ".graphql") ||
		strings.HasSuffix(lower, ".gql") ||
		(strings.Contains(lower, "openapi") || strings.Contains(lower, "swagger")) &&
			(strings.HasSuffix(lower, ".yaml") || strings.HasSuffix(lower, ".json"))
}

func samePackage(a, b string) bool {
	return filepath.Dir(a) == filepath.Dir(b)
}

func extractGoImport(line string) string {
	// Extract import path from: "github.com/foo/bar"
	start := strings.Index(line, `"`)
	if start < 0 {
		return ""
	}
	end := strings.Index(line[start+1:], `"`)
	if end < 0 {
		return ""
	}
	return line[start+1 : start+1+end]
}

func extractJSImport(line string) string {
	// Extract from: from 'path' or from "path" or require('path')
	for _, delim := range []string{"'", `"`} {
		idx := strings.LastIndex(line, "from "+delim)
		if idx < 0 {
			idx = strings.LastIndex(line, "require("+delim)
		}
		if idx >= 0 {
			rest := line[idx:]
			start := strings.Index(rest, delim)
			if start >= 0 {
				end := strings.Index(rest[start+1:], delim)
				if end >= 0 {
					return rest[start+1 : start+1+end]
				}
			}
		}
	}
	return ""
}

func riskOrd(level string) int {
	switch level {
	case "high":
		return 3
	case "medium":
		return 2
	case "low":
		return 1
	default:
		return 0
	}
}
