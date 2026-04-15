export namespace chat {
	
	export class Attachment {
	    id: string;
	    name: string;
	    path: string;
	    mime_type: string;
	    size: number;
	
	    static createFrom(source: any = {}) {
	        return new Attachment(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.path = source["path"];
	        this.mime_type = source["mime_type"];
	        this.size = source["size"];
	    }
	}
	export class Message {
	    id: string;
	    role: string;
	    content: string;
	    mode?: string;
	    skills?: string[];
	    attachments?: Attachment[];
	    metadata?: Record<string, any>;
	    // Go type: time
	    timestamp: any;
	
	    static createFrom(source: any = {}) {
	        return new Message(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.role = source["role"];
	        this.content = source["content"];
	        this.mode = source["mode"];
	        this.skills = source["skills"];
	        this.attachments = this.convertValues(source["attachments"], Attachment);
	        this.metadata = source["metadata"];
	        this.timestamp = this.convertValues(source["timestamp"], null);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class TokenUsage {
	    total_tokens: number;
	    message_count: number;
	
	    static createFrom(source: any = {}) {
	        return new TokenUsage(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.total_tokens = source["total_tokens"];
	        this.message_count = source["message_count"];
	    }
	}
	export class Session {
	    id: string;
	    title: string;
	    active_skills: string[];
	    messages: Message[];
	    context?: Record<string, string>;
	    token_usage: TokenUsage;
	    // Go type: time
	    created_at: any;
	    // Go type: time
	    updated_at: any;
	
	    static createFrom(source: any = {}) {
	        return new Session(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.title = source["title"];
	        this.active_skills = source["active_skills"];
	        this.messages = this.convertValues(source["messages"], Message);
	        this.context = source["context"];
	        this.token_usage = this.convertValues(source["token_usage"], TokenUsage);
	        this.created_at = this.convertValues(source["created_at"], null);
	        this.updated_at = this.convertValues(source["updated_at"], null);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class SkillInfo {
	    id: string;
	    label: string;
	    description: string;
	
	    static createFrom(source: any = {}) {
	        return new SkillInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.label = source["label"];
	        this.description = source["description"];
	    }
	}

}

export namespace config {
	
	export class AgentsConfig {
	    test_runner: boolean;
	    ops_guard: boolean;
	    data_trace: boolean;
	    task_master: boolean;
	    skill_builder: boolean;
	    env_manager: boolean;
	    api_probe: boolean;
	    metrics_collector: boolean;
	    security_scanner: boolean;
	    ui_tester: boolean;
	    diff_analyzer: boolean;
	    notify_agent: boolean;
	    performance_profiler: boolean;
	    default_timeout_sec?: number;
	    default_max_retries?: number;
	    agent_timeouts?: Record<string, number>;
	
	    static createFrom(source: any = {}) {
	        return new AgentsConfig(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.test_runner = source["test_runner"];
	        this.ops_guard = source["ops_guard"];
	        this.data_trace = source["data_trace"];
	        this.task_master = source["task_master"];
	        this.skill_builder = source["skill_builder"];
	        this.env_manager = source["env_manager"];
	        this.api_probe = source["api_probe"];
	        this.metrics_collector = source["metrics_collector"];
	        this.security_scanner = source["security_scanner"];
	        this.ui_tester = source["ui_tester"];
	        this.diff_analyzer = source["diff_analyzer"];
	        this.notify_agent = source["notify_agent"];
	        this.performance_profiler = source["performance_profiler"];
	        this.default_timeout_sec = source["default_timeout_sec"];
	        this.default_max_retries = source["default_max_retries"];
	        this.agent_timeouts = source["agent_timeouts"];
	    }
	}
	export class BasicAuthConfig {
	    username: string;
	    password: string;
	
	    static createFrom(source: any = {}) {
	        return new BasicAuthConfig(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.username = source["username"];
	        this.password = source["password"];
	    }
	}
	export class GenericOIDCConfig {
	    issuer_url: string;
	    client_id: string;
	    redirect_uri: string;
	    scopes: string[];
	
	    static createFrom(source: any = {}) {
	        return new GenericOIDCConfig(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.issuer_url = source["issuer_url"];
	        this.client_id = source["client_id"];
	        this.redirect_uri = source["redirect_uri"];
	        this.scopes = source["scopes"];
	    }
	}
	export class KeyCloakConfig {
	    server_url: string;
	    realm: string;
	    client_id: string;
	    redirect_uri: string;
	    scopes: string[];
	
	    static createFrom(source: any = {}) {
	        return new KeyCloakConfig(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.server_url = source["server_url"];
	        this.realm = source["realm"];
	        this.client_id = source["client_id"];
	        this.redirect_uri = source["redirect_uri"];
	        this.scopes = source["scopes"];
	    }
	}
	export class EntraConfig {
	    tenant_id: string;
	    client_id: string;
	    redirect_uri: string;
	    scopes: string[];
	
	    static createFrom(source: any = {}) {
	        return new EntraConfig(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.tenant_id = source["tenant_id"];
	        this.client_id = source["client_id"];
	        this.redirect_uri = source["redirect_uri"];
	        this.scopes = source["scopes"];
	    }
	}
	export class AuthConfig {
	    default_provider: string;
	    entra?: EntraConfig;
	    keycloak?: KeyCloakConfig;
	    generic?: GenericOIDCConfig;
	    basic_auth?: BasicAuthConfig;
	
	    static createFrom(source: any = {}) {
	        return new AuthConfig(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.default_provider = source["default_provider"];
	        this.entra = this.convertValues(source["entra"], EntraConfig);
	        this.keycloak = this.convertValues(source["keycloak"], KeyCloakConfig);
	        this.generic = this.convertValues(source["generic"], GenericOIDCConfig);
	        this.basic_auth = this.convertValues(source["basic_auth"], BasicAuthConfig);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class MediaConfig {
	    stt_provider?: string;
	    stt_model?: string;
	    stt_api_key_ref?: string;
	    stt_base_url?: string;
	    tts_provider?: string;
	    tts_model?: string;
	    tts_voice?: string;
	    tts_api_key_ref?: string;
	    tts_base_url?: string;
	    image_provider?: string;
	    image_model?: string;
	    image_api_key_ref?: string;
	    image_base_url?: string;
	    video_provider?: string;
	    video_model?: string;
	    video_api_key_ref?: string;
	    video_base_url?: string;
	
	    static createFrom(source: any = {}) {
	        return new MediaConfig(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.stt_provider = source["stt_provider"];
	        this.stt_model = source["stt_model"];
	        this.stt_api_key_ref = source["stt_api_key_ref"];
	        this.stt_base_url = source["stt_base_url"];
	        this.tts_provider = source["tts_provider"];
	        this.tts_model = source["tts_model"];
	        this.tts_voice = source["tts_voice"];
	        this.tts_api_key_ref = source["tts_api_key_ref"];
	        this.tts_base_url = source["tts_base_url"];
	        this.image_provider = source["image_provider"];
	        this.image_model = source["image_model"];
	        this.image_api_key_ref = source["image_api_key_ref"];
	        this.image_base_url = source["image_base_url"];
	        this.video_provider = source["video_provider"];
	        this.video_model = source["video_model"];
	        this.video_api_key_ref = source["video_api_key_ref"];
	        this.video_base_url = source["video_base_url"];
	    }
	}
	export class LLMProfile {
	    name: string;
	    provider: string;
	    model: string;
	    base_url?: string;
	    api_key_ref?: string;
	
	    static createFrom(source: any = {}) {
	        return new LLMProfile(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.provider = source["provider"];
	        this.model = source["model"];
	        this.base_url = source["base_url"];
	        this.api_key_ref = source["api_key_ref"];
	    }
	}
	export class NotificationsConfig {
	    webhook_url?: string;
	    webhook_type?: string;
	    enabled: boolean;
	
	    static createFrom(source: any = {}) {
	        return new NotificationsConfig(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.webhook_url = source["webhook_url"];
	        this.webhook_type = source["webhook_type"];
	        this.enabled = source["enabled"];
	    }
	}
	export class ServiceTarget {
	    name: string;
	    base_url: string;
	    health_path: string;
	
	    static createFrom(source: any = {}) {
	        return new ServiceTarget(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.base_url = source["base_url"];
	        this.health_path = source["health_path"];
	    }
	}
	export class TargetsConfig {
	    services: ServiceTarget[];
	
	    static createFrom(source: any = {}) {
	        return new TargetsConfig(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.services = this.convertValues(source["services"], ServiceTarget);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class DockerConfig {
	    host: string;
	    compose_file_path: string;
	
	    static createFrom(source: any = {}) {
	        return new DockerConfig(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.host = source["host"];
	        this.compose_file_path = source["compose_file_path"];
	    }
	}
	export class GitHubConfig {
	    name?: string;
	    api_url: string;
	    repo: string;
	    pat_ref: string;
	
	    static createFrom(source: any = {}) {
	        return new GitHubConfig(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.api_url = source["api_url"];
	        this.repo = source["repo"];
	        this.pat_ref = source["pat_ref"];
	    }
	}
	export class ConfluenceConfig {
	    name?: string;
	    url: string;
	    space_key: string;
	    username?: string;
	    api_key_ref?: string;
	    jira_ref?: string;
	
	    static createFrom(source: any = {}) {
	        return new ConfluenceConfig(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.url = source["url"];
	        this.space_key = source["space_key"];
	        this.username = source["username"];
	        this.api_key_ref = source["api_key_ref"];
	        this.jira_ref = source["jira_ref"];
	    }
	}
	export class JiraConfig {
	    name?: string;
	    url: string;
	    project_key: string;
	    api_key_ref: string;
	    username: string;
	    type?: string;
	    auth_method?: string;
	
	    static createFrom(source: any = {}) {
	        return new JiraConfig(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.url = source["url"];
	        this.project_key = source["project_key"];
	        this.api_key_ref = source["api_key_ref"];
	        this.username = source["username"];
	        this.type = source["type"];
	        this.auth_method = source["auth_method"];
	    }
	}
	export class PrometheusConfig {
	    url: string;
	    api_key_ref: string;
	
	    static createFrom(source: any = {}) {
	        return new PrometheusConfig(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.url = source["url"];
	        this.api_key_ref = source["api_key_ref"];
	    }
	}
	export class DBConnection {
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
	
	    static createFrom(source: any = {}) {
	        return new DBConnection(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.driver = source["driver"];
	        this.host = source["host"];
	        this.port = source["port"];
	        this.username = source["username"];
	        this.pass_ref = source["pass_ref"];
	        this.database = source["database"];
	        this.ssl_mode = source["ssl_mode"];
	        this.ca_file = source["ca_file"];
	        this.dsn_ref = source["dsn_ref"];
	        this.file_path = source["file_path"];
	        this.read_only = source["read_only"];
	    }
	}
	export class DatabaseConfig {
	    connections: DBConnection[];
	
	    static createFrom(source: any = {}) {
	        return new DatabaseConfig(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.connections = this.convertValues(source["connections"], DBConnection);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class KubernetesConfig {
	    name?: string;
	    kubeconfig_path: string;
	    context: string;
	    default_namespace: string;
	
	    static createFrom(source: any = {}) {
	        return new KubernetesConfig(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.kubeconfig_path = source["kubeconfig_path"];
	        this.context = source["context"];
	        this.default_namespace = source["default_namespace"];
	    }
	}
	export class EnvConfig {
	    name: string;
	    description: string;
	    variables: Record<string, string>;
	    credentials: string[];
	
	    static createFrom(source: any = {}) {
	        return new EnvConfig(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.description = source["description"];
	        this.variables = source["variables"];
	        this.credentials = source["credentials"];
	    }
	}
	export class LLMConfig {
	    provider: string;
	    model: string;
	    api_key_ref: string;
	    base_url?: string;
	
	    static createFrom(source: any = {}) {
	        return new LLMConfig(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.provider = source["provider"];
	        this.model = source["model"];
	        this.api_key_ref = source["api_key_ref"];
	        this.base_url = source["base_url"];
	    }
	}
	export class ProxyConfig {
	    url: string;
	    insecure_skip_tls: boolean;
	
	    static createFrom(source: any = {}) {
	        return new ProxyConfig(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.url = source["url"];
	        this.insecure_skip_tls = source["insecure_skip_tls"];
	    }
	}
	export class Config {
	    app_name: string;
	    data_dir: string;
	    log_level: string;
	    mode: string;
	    proxy: ProxyConfig;
	    auth: AuthConfig;
	    agents: AgentsConfig;
	    server_port: number;
	    llm: LLMConfig;
	    environments: EnvConfig[];
	    kubernetes: KubernetesConfig;
	    database: DatabaseConfig;
	    prometheus: PrometheusConfig;
	    jira: JiraConfig;
	    confluence: ConfluenceConfig;
	    github: GitHubConfig;
	    docker: DockerConfig;
	    targets: TargetsConfig;
	    notifications?: NotificationsConfig;
	    github_instances?: GitHubConfig[];
	    jira_instances?: JiraConfig[];
	    confluence_instances?: ConfluenceConfig[];
	    k8s_instances?: KubernetesConfig[];
	    persona?: string;
	    llm_profiles?: LLMProfile[];
	    media?: MediaConfig;
	
	    static createFrom(source: any = {}) {
	        return new Config(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.app_name = source["app_name"];
	        this.data_dir = source["data_dir"];
	        this.log_level = source["log_level"];
	        this.mode = source["mode"];
	        this.proxy = this.convertValues(source["proxy"], ProxyConfig);
	        this.auth = this.convertValues(source["auth"], AuthConfig);
	        this.agents = this.convertValues(source["agents"], AgentsConfig);
	        this.server_port = source["server_port"];
	        this.llm = this.convertValues(source["llm"], LLMConfig);
	        this.environments = this.convertValues(source["environments"], EnvConfig);
	        this.kubernetes = this.convertValues(source["kubernetes"], KubernetesConfig);
	        this.database = this.convertValues(source["database"], DatabaseConfig);
	        this.prometheus = this.convertValues(source["prometheus"], PrometheusConfig);
	        this.jira = this.convertValues(source["jira"], JiraConfig);
	        this.confluence = this.convertValues(source["confluence"], ConfluenceConfig);
	        this.github = this.convertValues(source["github"], GitHubConfig);
	        this.docker = this.convertValues(source["docker"], DockerConfig);
	        this.targets = this.convertValues(source["targets"], TargetsConfig);
	        this.notifications = this.convertValues(source["notifications"], NotificationsConfig);
	        this.github_instances = this.convertValues(source["github_instances"], GitHubConfig);
	        this.jira_instances = this.convertValues(source["jira_instances"], JiraConfig);
	        this.confluence_instances = this.convertValues(source["confluence_instances"], ConfluenceConfig);
	        this.k8s_instances = this.convertValues(source["k8s_instances"], KubernetesConfig);
	        this.persona = source["persona"];
	        this.llm_profiles = this.convertValues(source["llm_profiles"], LLMProfile);
	        this.media = this.convertValues(source["media"], MediaConfig);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	
	
	
	
	
	
	
	
	
	
	
	
	
	
	
	
	

}

export namespace core {
	
	export class ApprovalRequest {
	    id: string;
	    job_id: string;
	    agent_name: string;
	    task_type: string;
	    risk_level: string;
	    description: string;
	    params: Record<string, any>;
	    status: string;
	    // Go type: time
	    requested_at: any;
	    // Go type: time
	    resolved_at?: any;
	    resolved_by?: string;
	
	    static createFrom(source: any = {}) {
	        return new ApprovalRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.job_id = source["job_id"];
	        this.agent_name = source["agent_name"];
	        this.task_type = source["task_type"];
	        this.risk_level = source["risk_level"];
	        this.description = source["description"];
	        this.params = source["params"];
	        this.status = source["status"];
	        this.requested_at = this.convertValues(source["requested_at"], null);
	        this.resolved_at = this.convertValues(source["resolved_at"], null);
	        this.resolved_by = source["resolved_by"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class AuthUser {
	    name: string;
	    strategy: string;
	    provider?: string;
	    scopes?: string;
	    credential_ref?: string;
	    token?: string;
	    description?: string;
	
	    static createFrom(source: any = {}) {
	        return new AuthUser(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.strategy = source["strategy"];
	        this.provider = source["provider"];
	        this.scopes = source["scopes"];
	        this.credential_ref = source["credential_ref"];
	        this.token = source["token"];
	        this.description = source["description"];
	    }
	}
	export class Credential {
	    name: string;
	    type: string;
	    environment: string;
	    description: string;
	    // Go type: time
	    created_at: any;
	    // Go type: time
	    updated_at: any;
	
	    static createFrom(source: any = {}) {
	        return new Credential(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.type = source["type"];
	        this.environment = source["environment"];
	        this.description = source["description"];
	        this.created_at = this.convertValues(source["created_at"], null);
	        this.updated_at = this.convertValues(source["updated_at"], null);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Event {
	    id: string;
	    type: string;
	    source: string;
	    target: string;
	    // Go type: time
	    timestamp: any;
	    data: Record<string, any>;
	
	    static createFrom(source: any = {}) {
	        return new Event(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.type = source["type"];
	        this.source = source["source"];
	        this.target = source["target"];
	        this.timestamp = this.convertValues(source["timestamp"], null);
	        this.data = source["data"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class FlowEdge {
	    source: string;
	    target: string;
	    label: string;
	    // Go type: time
	    timestamp: any;
	
	    static createFrom(source: any = {}) {
	        return new FlowEdge(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.source = source["source"];
	        this.target = source["target"];
	        this.label = source["label"];
	        this.timestamp = this.convertValues(source["timestamp"], null);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class FlowNode {
	    id: string;
	    label: string;
	    status: string;
	    progress: number;
	    // Go type: time
	    started_at?: any;
	    // Go type: time
	    completed_at?: any;
	
	    static createFrom(source: any = {}) {
	        return new FlowNode(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.label = source["label"];
	        this.status = source["status"];
	        this.progress = source["progress"];
	        this.started_at = this.convertValues(source["started_at"], null);
	        this.completed_at = this.convertValues(source["completed_at"], null);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class FlowGraph {
	    nodes: Record<string, FlowNode>;
	    edges: FlowEdge[];
	
	    static createFrom(source: any = {}) {
	        return new FlowGraph(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.nodes = this.convertValues(source["nodes"], FlowNode, true);
	        this.edges = this.convertValues(source["edges"], FlowEdge);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class SkillOutput {
	    name: string;
	    type: string;
	
	    static createFrom(source: any = {}) {
	        return new SkillOutput(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.type = source["type"];
	    }
	}
	export class SkillInput {
	    name: string;
	    type: string;
	    required: boolean;
	    ref?: string;
	
	    static createFrom(source: any = {}) {
	        return new SkillInput(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.type = source["type"];
	        this.required = source["required"];
	        this.ref = source["ref"];
	    }
	}
	export class Skill {
	    id: string;
	    name: string;
	    description: string;
	    agent_name: string;
	    version: string;
	    inputs: SkillInput[];
	    outputs: SkillOutput[];
	    config: Record<string, any>;
	
	    static createFrom(source: any = {}) {
	        return new Skill(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.description = source["description"];
	        this.agent_name = source["agent_name"];
	        this.version = source["version"];
	        this.inputs = this.convertValues(source["inputs"], SkillInput);
	        this.outputs = this.convertValues(source["outputs"], SkillOutput);
	        this.config = source["config"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	
	export class TestAuth {
	    strategy: string;
	    provider?: string;
	    scopes?: string;
	    credential_ref?: string;
	    token_injection?: string;
	    cookie_name?: string;
	    cookie_domain?: string;
	    users?: AuthUser[];
	    default_user?: string;
	
	    static createFrom(source: any = {}) {
	        return new TestAuth(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.strategy = source["strategy"];
	        this.provider = source["provider"];
	        this.scopes = source["scopes"];
	        this.credential_ref = source["credential_ref"];
	        this.token_injection = source["token_injection"];
	        this.cookie_name = source["cookie_name"];
	        this.cookie_domain = source["cookie_domain"];
	        this.users = this.convertValues(source["users"], AuthUser);
	        this.default_user = source["default_user"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class TestStep {
	    order: number;
	    action: string;
	    expected: string;
	    agent_name: string;
	    status: string;
	    method?: string;
	    url?: string;
	    headers?: Record<string, string>;
	    payload?: any;
	    query_params?: Record<string, string>;
	
	    static createFrom(source: any = {}) {
	        return new TestStep(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.order = source["order"];
	        this.action = source["action"];
	        this.expected = source["expected"];
	        this.agent_name = source["agent_name"];
	        this.status = source["status"];
	        this.method = source["method"];
	        this.url = source["url"];
	        this.headers = source["headers"];
	        this.payload = source["payload"];
	        this.query_params = source["query_params"];
	    }
	}
	export class TestCase {
	    id: string;
	    title: string;
	    description: string;
	    category: string;
	    steps: TestStep[];
	    tags: string[];
	    status: string;
	    children?: TestCase[];
	    auth?: TestAuth;
	    auth_user?: string;
	    parameters?: any[];
	    request_body?: any;
	
	    static createFrom(source: any = {}) {
	        return new TestCase(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.title = source["title"];
	        this.description = source["description"];
	        this.category = source["category"];
	        this.steps = this.convertValues(source["steps"], TestStep);
	        this.tags = source["tags"];
	        this.status = source["status"];
	        this.children = this.convertValues(source["children"], TestCase);
	        this.auth = this.convertValues(source["auth"], TestAuth);
	        this.auth_user = source["auth_user"];
	        this.parameters = source["parameters"];
	        this.request_body = source["request_body"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}

}

export namespace engine {
	
	export class DaemonTask {
	    id: string;
	    name: string;
	    agent: string;
	    task_type: string;
	    params: Record<string, any>;
	    interval: number;
	    enabled: boolean;
	    // Go type: time
	    last_run?: any;
	    // Go type: time
	    next_run?: any;
	
	    static createFrom(source: any = {}) {
	        return new DaemonTask(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.agent = source["agent"];
	        this.task_type = source["task_type"];
	        this.params = source["params"];
	        this.interval = source["interval"];
	        this.enabled = source["enabled"];
	        this.last_run = this.convertValues(source["last_run"], null);
	        this.next_run = this.convertValues(source["next_run"], null);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}

}

