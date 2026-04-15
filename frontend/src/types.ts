// TypeScript types mirroring Go structs for the SquadLogic frontend

export interface FlowNode {
  id: string;
  label: string;
  status: string; // "idle" | "running" | "success" | "failed" | "waiting"
  progress: number;
  started_at?: string;
  completed_at?: string;
}

export interface FlowEdge {
  source: string;
  target: string;
  label: string;
  timestamp: string;
}

export interface FlowGraph {
  nodes: Record<string, FlowNode>;
  edges: FlowEdge[];
}

export interface SquadEvent {
  id: string;
  type: string;
  source: string;
  target: string;
  timestamp: string;
  data: Record<string, any>;
}

export interface AgentInfo {
  name: string;
  description: string;
  status: string;
  capabilities: string[];
}

export interface Investigation {
  id: string;
  title: string;
  status: string;
  environment: string;
  job_count: number;
  result_count: number;
  created_at: string;
}

export interface Credential {
  name: string;
  type: string;
  environment: string;
  description: string;
  created_at: string;
  updated_at: string;
}

export interface TestStep {
  order: number;
  action: string;
  expected: string;
  agent_name: string;
  status: string;
  method?: string;
  url?: string;
}

export interface TestAuth {
  strategy: string;       // "oidc", "basic", "bearer", "cookie", "none"
  provider?: string;      // "entra", "keycloak", "generic"
  scopes?: string;
  credential_ref?: string;
  token_injection?: string; // "header", "cookie", "storage"
  cookie_name?: string;
  cookie_domain?: string;
}

export interface TestCase {
  id: string;
  title: string;
  description: string;
  category: string;
  steps: TestStep[];
  tags: string[];
  status: string;
  children?: TestCase[];
  auth?: TestAuth;
}

export interface JobDef {
  agent: string;
  task_type: string;
  params: Record<string, any>;
}

export interface AppConfig {
  app_name: string;
  data_dir: string;
  log_level: string;
  mode: string;
  proxy: { url: string; insecure_skip_tls: boolean };
  auth: {
    default_provider: string;
    entra?: { tenant_id: string; client_id: string; redirect_uri: string; scopes: string[] };
    keycloak?: { server_url: string; realm: string; client_id: string; redirect_uri: string; scopes: string[] };
    generic?: { issuer_url: string; client_id: string; redirect_uri: string; scopes: string[] };
  };
  llm: { provider: string; model: string; api_key_ref: string; base_url?: string };
  agents: Record<string, boolean>;
  environments: { name: string; description: string; variables: Record<string, string>; credentials: string[] }[];
  kubernetes: KubernetesConfig;
  database: DatabaseConfig;
  prometheus: PrometheusConfig;
  jira: JiraConfig;
  confluence: ConfluenceConfig;
  github: GitHubConfig;
  docker: DockerConfig;
  targets: TargetsConfig;
  notifications: { webhook_url: string; webhook_type: string; enabled: boolean };
  github_instances: GitHubConfig[];
  jira_instances: JiraConfig[];
  confluence_instances: ConfluenceConfig[];
}

export interface KubernetesConfig {
  kubeconfig_path: string;
  context: string;
  default_namespace: string;
}

export interface DatabaseConfig {
  connections: DBConnection[];
}

export interface DBConnection {
  name: string;
  driver: string;
  host: string;
  port: number;
  username: string;
  pass_ref: string;
  database: string;
  ssl_mode: string;
  ca_file: string;
  dsn_ref: string;
  file_path: string;
  read_only: boolean;
}

export interface PrometheusConfig {
  url: string;
  api_key_ref: string;
}

export interface JiraConfig {
  name?: string;
  url: string;
  project_key: string;
  api_key_ref: string;
  username: string;
  type?: string;
  auth_method?: string;
}

export interface ConfluenceConfig {
  name?: string;
  url: string;
  space_key: string;
  username?: string;
  api_key_ref?: string;
  jira_ref?: string;
}

export interface GitHubConfig {
  name?: string;
  api_url: string;
  repo: string;
  pat_ref: string;
}

export interface DockerConfig {
  host: string;
  compose_file_path: string;
}

export interface TargetsConfig {
  services: ServiceTarget[];
}

export interface ServiceTarget {
  name: string;
  base_url: string;
  health_path: string;
}

export interface InvestigationDetail {
  id: string;
  title: string;
  description: string;
  status: string;
  environment: string;
  created_at: string;
  updated_at: string;
  jobs: JobDetail[];
  results: ResultDetail[];
}

export interface JobDetail {
  id: string;
  agent_name: string;
  task_type: string;
  params: Record<string, any>;
}

export interface ResultDetail {
  id: string;
  job_id: string;
  agent_name: string;
  status: string;
  data: Record<string, any>;
  error: string;
  started_at: string;
  completed_at: string;
  duration_ms: number;
}

export interface K8sPod {
  name: string;
  namespace: string;
  status: string;
  ready: boolean;
  restarts: number;
  node: string;
}

export interface SkillInput {
  name: string;
  type: string;
  required: boolean;
  ref: string;
}

export interface SkillDef {
  id: string;
  name: string;
  description: string;
  agent_name: string;
  version: string;
  inputs: SkillInput[];
  config: Record<string, any>;
}

// ── Discovery types ──

export interface DiscoveredPage {
  url: string; path: string; title: string; status_code: number;
  content_type: string; links?: string[]; selected: boolean;
  elements?: DiscoveredElement[]; screenshot?: string;
}

export interface DiscoveredElement {
  tag: string; type: string; id: string; name: string; classes: string;
  text: string; href?: string; placeholder?: string; required: boolean;
  selector: string; attributes?: Record<string, string>;
}

export interface DiscoveredEndpoint {
  path: string; method: string; operation_id: string; summary: string;
  description: string; tags?: string[]; parameters?: EndpointParam[];
  request_body?: EndpointBody; responses?: Record<string, EndpointResp>;
  security?: Record<string, string[]>[]; test_data?: Record<string, any>;
}

export interface EndpointParam {
  name: string; in: string; required: boolean; type: string;
  format?: string; description: string; example?: any; schema?: any;
}

export interface EndpointBody {
  content_type: string; required: boolean; schema?: any; example?: any;
}

export interface EndpointResp {
  description: string; content_type?: string; schema?: any;
}

export interface DiscoveryVersion {
  id: string; version: number; label: string; created_at: string;
  pages?: DiscoveredPage[]; endpoints?: DiscoveredEndpoint[];
  test_cases?: TestCase[];
}

export interface Discovery {
  id: string; name: string; type: 'ui' | 'api'; base_url: string;
  description: string; created_at: string; updated_at: string;
  versions: DiscoveryVersion[];
}

export type ViewName = 'dashboard' | 'chat' | 'flow' | 'mindmap' | 'agents' | 'credentials' | 'investigations' | 'workflows' | 'workspaces' | 'skills' | 'settings' | 'setup' | 'logs' | 'guide' | 'discovery' | 'primpact' | 'sprint' | 'cicd' | 'testmanager' | 'testsuites' | 'incidents' | 'metrics' | 'dataexplorer' | 'kubernetes';

// Kubernetes resource types for Lens-like panel
export interface K8sResource {
  apiVersion: string;
  kind: string;
  metadata: {
    name: string;
    namespace?: string;
    labels?: Record<string, string>;
    annotations?: Record<string, string>;
    creationTimestamp?: string;
    uid?: string;
    resourceVersion?: string;
    [key: string]: any;
  };
  spec?: any;
  status?: any;
  data?: Record<string, string>; // for ConfigMaps/Secrets
  [key: string]: any;
}

export interface K8sResourceList {
  apiVersion: string;
  kind: string;
  items: K8sResource[];
  metadata?: { resourceVersion?: string };
}

export interface K8sAPIResource {
  name: string;
  apiVersion: string;
  namespaced: string;
  kind: string;
  shortNames?: string;
}

export interface K8sCRD {
  metadata: { name: string };
  spec: {
    group: string;
    names: { kind: string; plural: string; singular: string; shortNames?: string[] };
    scope: string;
    versions?: { name: string; served: boolean; storage: boolean }[];
  };
}
