package config

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// Config holds the application-level configuration.
type Config struct {
	AppName       string              `json:"app_name"`
	DataDir       string              `json:"data_dir"`
	LogLevel      string              `json:"log_level"`
	Mode          string              `json:"mode"` // "desktop", "cli", "server"
	Proxy         ProxyConfig         `json:"proxy"`
	Auth          AuthConfig          `json:"auth"`
	Agents        AgentsConfig        `json:"agents"`
	ServerPort    int                 `json:"server_port"`
	LLM           LLMConfig           `json:"llm"`
	Environments  []EnvConfig         `json:"environments"`
	Kubernetes    KubernetesConfig    `json:"kubernetes"`
	Database      DatabaseConfig      `json:"database"`
	Prometheus    PrometheusConfig    `json:"prometheus"`
	Jira          JiraConfig          `json:"jira"`
	Confluence    ConfluenceConfig    `json:"confluence"`
	GitHub        GitHubConfig        `json:"github"`
	Docker        DockerConfig        `json:"docker"`
	Targets       TargetsConfig       `json:"targets"`
	Notifications NotificationsConfig `json:"notifications,omitempty"`

	// Multi-resource support — arrays of named instances.
	// When populated, these take precedence; the singular fields above serve as backward-compat defaults.
	GitHubInstances     []GitHubConfig     `json:"github_instances,omitempty"`
	JiraInstances       []JiraConfig       `json:"jira_instances,omitempty"`
	ConfluenceInstances []ConfluenceConfig `json:"confluence_instances,omitempty"`
	K8sInstances        []KubernetesConfig `json:"k8s_instances,omitempty"`

	Persona     string       `json:"persona,omitempty"`      // UI persona: "all", "developer", "tester", "scrummaster", "devops", "techlead", "productowner"
	LLMProfiles []LLMProfile `json:"llm_profiles,omitempty"` // named provider profiles for multi-provider support
	Media       MediaConfig  `json:"media,omitempty"`        // multimodal AI: STT, TTS, image & video generation
}

// ProxyConfig holds corporate proxy settings.
type ProxyConfig struct {
	URL             string `json:"url"`               
	InsecureSkipTLS bool   `json:"insecure_skip_tls"` // skip TLS verification behind proxy
}

// AuthConfig holds authentication configuration.
type AuthConfig struct {
	DefaultProvider string             `json:"default_provider"` // "entra", "keycloak", "basic", "generic"
	Entra           *EntraConfig       `json:"entra,omitempty"`
	KeyCloak        *KeyCloakConfig    `json:"keycloak,omitempty"`
	Generic         *GenericOIDCConfig `json:"generic,omitempty"`
	BasicAuth       *BasicAuthConfig   `json:"basic_auth,omitempty"`
}

// EntraConfig holds Microsoft Entra ID (Azure AD) OIDC settings.
type EntraConfig struct {
	TenantID    string   `json:"tenant_id"`
	ClientID    string   `json:"client_id"`
	RedirectURI string   `json:"redirect_uri"`
	Scopes      []string `json:"scopes"`
}

// KeyCloakConfig holds Keycloak OIDC settings.
type KeyCloakConfig struct {
	ServerURL   string   `json:"server_url"`
	Realm       string   `json:"realm"`
	ClientID    string   `json:"client_id"`
	RedirectURI string   `json:"redirect_uri"`
	Scopes      []string `json:"scopes"`
}

// GenericOIDCConfig holds generic OIDC provider settings.
type GenericOIDCConfig struct {
	IssuerURL   string   `json:"issuer_url"`
	ClientID    string   `json:"client_id"`
	RedirectURI string   `json:"redirect_uri"`
	Scopes      []string `json:"scopes"`
}

// BasicAuthConfig for plain username/password API auth.
type BasicAuthConfig struct {
	Username string `json:"username"`
	Password string `json:"password"` // should reference vault
}

// LLMConfig holds LLM provider settings.
type LLMConfig struct {
	Provider  string `json:"provider"` // "openai", "azure-openai", "ollama", "anthropic", "custom"
	Model     string `json:"model"`
	APIKeyRef string `json:"api_key_ref"` // vault reference
	BaseURL   string `json:"base_url,omitempty"`
}

// LLMProfile is a named LLM provider configuration saved by the user.
type LLMProfile struct {
	Name      string `json:"name"`                  // unique display name, e.g. "My Nemotron"
	Provider  string `json:"provider"`
	Model     string `json:"model"`
	BaseURL   string `json:"base_url,omitempty"`
	APIKeyRef string `json:"api_key_ref,omitempty"` // vault reference "llm-profile-<sanitized-name>"
}

// MediaConfig holds multimodal AI provider settings (STT, TTS, image & video generation).
type MediaConfig struct {
	// Speech-to-Text
	STTProvider  string `json:"stt_provider,omitempty"`
	STTModel     string `json:"stt_model,omitempty"`       // "whisper-1"
	STTAPIKeyRef string `json:"stt_api_key_ref,omitempty"` // vault reference
	STTBaseURL   string `json:"stt_base_url,omitempty"`

	// Text-to-Speech
	TTSProvider  string `json:"tts_provider,omitempty"`
	TTSModel     string `json:"tts_model,omitempty"` // "tts-1", "tts-1-hd"
	TTSVoice     string `json:"tts_voice,omitempty"` // "alloy", "echo", "fable", "onyx", "nova", "shimmer"
	TTSAPIKeyRef string `json:"tts_api_key_ref,omitempty"`
	TTSBaseURL   string `json:"tts_base_url,omitempty"`

	// Image Generation
	ImageProvider  string `json:"image_provider,omitempty"`
	ImageModel     string `json:"image_model,omitempty"` // "dall-e-3", "dall-e-2"
	ImageAPIKeyRef string `json:"image_api_key_ref,omitempty"`
	ImageBaseURL   string `json:"image_base_url,omitempty"`

	// Video Generation
	VideoProvider  string `json:"video_provider,omitempty"`
	VideoModel     string `json:"video_model,omitempty"`
	VideoAPIKeyRef string `json:"video_api_key_ref,omitempty"`
	VideoBaseURL   string `json:"video_base_url,omitempty"`
}

// AgentsConfig controls which agents are enabled.
type AgentsConfig struct {
	TestRunner       bool `json:"test_runner"`
	OpsGuard         bool `json:"ops_guard"`
	DataTrace        bool `json:"data_trace"`
	TaskMaster       bool `json:"task_master"`
	SkillBuilder     bool `json:"skill_builder"`
	EnvManager       bool `json:"env_manager"`
	APIProbe         bool `json:"api_probe"`
	MetricsCollector bool `json:"metrics_collector"`
	SecurityScanner      bool `json:"security_scanner"`
	UITester             bool `json:"ui_tester"`
	DiffAnalyzer         bool `json:"diff_analyzer"`
	NotifyAgent          bool `json:"notify_agent"`
	PerformanceProfiler  bool `json:"performance_profiler"`
	// Timeout & retry defaults (apply to all agents unless overridden per-job)
	DefaultTimeoutSec int            `json:"default_timeout_sec,omitempty"` // 0 = 5 minutes
	DefaultMaxRetries int            `json:"default_max_retries,omitempty"` // 0 = no retry
	AgentTimeouts     map[string]int `json:"agent_timeouts,omitempty"`      // per-agent timeout overrides (seconds)
}

// EnvConfig represents a target environment.
type EnvConfig struct {
	Name        string            `json:"name"` // "staging", "prod"
	Description string            `json:"description"`
	Variables   map[string]string `json:"variables"`
	Credentials []string          `json:"credentials"` // vault credential names
}

// KubernetesConfig holds Kubernetes cluster settings.
type KubernetesConfig struct {
	Name           string `json:"name,omitempty"`  // human-friendly name (multi-cluster)
	KubeconfigPath string `json:"kubeconfig_path"` // e.g. ~/.kube/config
	Context        string `json:"context"`         // kubectl context name
	Namespace      string `json:"default_namespace"`
}

// DatabaseConfig holds database connection settings.
type DatabaseConfig struct {
	Connections []DBConnection `json:"connections"`
}

// DBConnection is a single database connection reference.
type DBConnection struct {
	Name     string `json:"name"`
	Driver   string `json:"driver"` // "postgres", "mysql", "oracle", "sqlserver", "sqlite3"
	Host     string `json:"host"`   // hostname or IP
	Port     int    `json:"port"`   // 0 = use driver default
	Username string `json:"username"`
	PassRef  string `json:"pass_ref"`  // vault credential name for password
	Database string `json:"database"`  // database name or service name (Oracle)
	SSLMode  string `json:"ssl_mode"`  // e.g. "disable", "require", "verify-full"
	CAFile   string `json:"ca_file"`   // path to user-provided CA cert (PEM)
	DSNRef   string `json:"dsn_ref"`   // legacy: full DSN in vault (overrides individual fields)
	FilePath string `json:"file_path"` // SQLite file path
	ReadOnly bool   `json:"read_only"`
}

// PrometheusConfig holds Prometheus/metrics configuration.
type PrometheusConfig struct {
	URL       string `json:"url"`         // http://prometheus:9090
	APIKeyRef string `json:"api_key_ref"` // optional API key in vault
}

// JiraConfig holds Jira integration settings.
type JiraConfig struct {
	Name       string `json:"name,omitempty"`        // human-friendly name (multi-instance)
	URL        string `json:"url"`                   // https://company.atlassian.net or https://jira.company.com/jira
	ProjectKey string `json:"project_key"`           // default project key
	APIKeyRef  string `json:"api_key_ref"`           // vault credential name for API token/password/PAT
	Username   string `json:"username"`              // email (cloud) or username (server)
	Type       string `json:"type,omitempty"`        // "cloud" (default) or "server" (Data Center / self-hosted)
	AuthMethod string `json:"auth_method,omitempty"` // "basic" (default) or "pat" (Personal Access Token — bearer)
}

// ConfluenceConfig holds Confluence wiki integration settings.
type ConfluenceConfig struct {
	Name      string `json:"name,omitempty"`        // human-friendly name (multi-instance)
	URL       string `json:"url"`                   // https://company.atlassian.net/wiki (auto-derived from Jira URL if empty)
	SpaceKey  string `json:"space_key"`             // default space key
	Username  string `json:"username,omitempty"`    // email for auth (falls back to Jira username if empty)
	APIKeyRef string `json:"api_key_ref,omitempty"` // vault credential name (falls back to Jira API key if empty)
	JiraRef   string `json:"jira_ref,omitempty"`    // name of the Jira instance to share auth with
}

// NotificationsConfig holds webhook notification settings.
type NotificationsConfig struct {
	WebhookURL  string `json:"webhook_url,omitempty"`  // Slack/Teams/generic incoming webhook URL
	WebhookType string `json:"webhook_type,omitempty"` // "slack", "teams", "generic"
	Enabled     bool   `json:"enabled"`
}

// GitHubConfig holds GitHub integration settings.
type GitHubConfig struct {
	Name   string `json:"name,omitempty"` // human-friendly name (multi-instance)
	APIURL string `json:"api_url"`        // https://api.github.com or GHE URL
	Repo   string `json:"repo"`           // "owner/repo" default repo
	PATRef string `json:"pat_ref"`        // vault credential name
}

// DockerConfig holds Docker/compose settings.
type DockerConfig struct {
	Host            string `json:"host"` // unix:///var/run/docker.sock
	ComposeFilePath string `json:"compose_file_path"`
}

// TargetsConfig holds target service URLs for testing.
type TargetsConfig struct {
	Services []ServiceTarget `json:"services"`
}

// ServiceTarget represents a target service to test.
type ServiceTarget struct {
	Name       string `json:"name"`
	BaseURL    string `json:"base_url"`
	HealthPath string `json:"health_path"` // e.g. /healthz
}

// DefaultConfig returns a config with sensible defaults.
func DefaultConfig() *Config {
	homeDir, _ := os.UserHomeDir()
	return &Config{
		AppName:    "SquadLogic",
		DataDir:    filepath.Join(homeDir, ".squad_logic"),
		LogLevel:   "info",
		Mode:       "desktop",
		ServerPort: 9090,
		Proxy: ProxyConfig{
			URL:             "", // Set in Settings → Proxy if behind a corporate proxy
			InsecureSkipTLS: false,
		},
		Auth: AuthConfig{
			DefaultProvider: "entra",
		},
		Agents: AgentsConfig{
			TestRunner:       true,
			OpsGuard:         true,
			DataTrace:        true,
			TaskMaster:       true,
			SkillBuilder:     true,
			EnvManager:       true,
			APIProbe:         true,
			MetricsCollector: true,
			SecurityScanner:      true,
			UITester:             true,
			DiffAnalyzer:         true,
			NotifyAgent:          true,
			PerformanceProfiler:  true,
		},
		LLM: LLMConfig{
			Provider: "openai",
			Model:    "gpt-4",
		},
		Kubernetes: KubernetesConfig{
			KubeconfigPath: filepath.Join(homeDir, ".kube", "config"),
			Namespace:      "default",
		},
		Docker: DockerConfig{
			Host: "unix:///var/run/docker.sock",
		},
		GitHub: GitHubConfig{
			APIURL: "https://api.github.com",
		},
	}
}

// Load reads config from the given path.
func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	cfg := DefaultConfig()
	if err := json.Unmarshal(data, cfg); err != nil {
		return nil, err
	}
	return cfg, nil
}

// Save writes config to the given path atomically (write to temp file, then rename).
func (c *Config) Save(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// AllGitHubConfigs returns the combined list of GitHub instances:
// the plural array first, then the singular config (if it has a repo) as "default".
func (c *Config) AllGitHubConfigs() []GitHubConfig {
	seen := map[string]bool{}
	var out []GitHubConfig
	for _, g := range c.GitHubInstances {
		if g.Repo == "" {
			continue
		}
		if g.Name == "" {
			g.Name = g.Repo
		}
		seen[g.Repo] = true
		out = append(out, g)
	}
	if c.GitHub.Repo != "" && !seen[c.GitHub.Repo] {
		g := c.GitHub
		if g.Name == "" {
			g.Name = g.Repo
		}
		out = append(out, g)
	}
	return out
}

// AllJiraConfigs returns the combined list of Jira instances.
func (c *Config) AllJiraConfigs() []JiraConfig {
	seen := map[string]bool{}
	var out []JiraConfig
	for _, j := range c.JiraInstances {
		if j.URL == "" {
			continue
		}
		if j.Name == "" {
			j.Name = j.URL
		}
		seen[j.URL] = true
		out = append(out, j)
	}
	if c.Jira.URL != "" && !seen[c.Jira.URL] {
		j := c.Jira
		if j.Name == "" {
			j.Name = j.URL
		}
		out = append(out, j)
	}
	return out
}

// AllConfluenceConfigs returns the combined list of Confluence instances.
func (c *Config) AllConfluenceConfigs() []ConfluenceConfig {
	seen := map[string]bool{}
	var out []ConfluenceConfig
	for _, w := range c.ConfluenceInstances {
		key := w.URL + ":" + w.SpaceKey
		if w.URL == "" {
			continue
		}
		if w.Name == "" {
			w.Name = w.URL
		}
		seen[key] = true
		out = append(out, w)
	}
	if c.Confluence.URL != "" && !seen[c.Confluence.URL+":"+c.Confluence.SpaceKey] {
		w := c.Confluence
		if w.Name == "" {
			w.Name = w.URL
		}
		out = append(out, w)
	}
	return out
}

// AllK8sConfigs returns the combined list of Kubernetes cluster configs.
// Merges the singular Kubernetes field with the K8sInstances array, deduplicating by context name.
func (c *Config) AllK8sConfigs() []KubernetesConfig {
	seen := map[string]bool{}
	var out []KubernetesConfig
	for _, k := range c.K8sInstances {
		key := k.KubeconfigPath + ":" + k.Context
		if seen[key] {
			continue
		}
		if k.Name == "" {
			if k.Context != "" {
				k.Name = k.Context
			} else {
				k.Name = "(default)"
			}
		}
		seen[key] = true
		out = append(out, k)
	}
	// Add the singular Kubernetes config if not already seen
	singular := c.Kubernetes
	key := singular.KubeconfigPath + ":" + singular.Context
	if !seen[key] {
		if singular.Name == "" {
			if singular.Context != "" {
				singular.Name = singular.Context
			} else {
				singular.Name = "(default)"
			}
		}
		out = append(out, singular)
	}
	return out
}
