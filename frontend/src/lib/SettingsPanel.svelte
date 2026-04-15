<script lang="ts">
  import { onMount } from 'svelte';
  import { GetConfig, UpdateConfig, SaveLLMAPIKey, LLMGetProfiles, LLMSaveProfile, LLMDeleteProfile, LLMTestProfile, ListCredentials, PickFolder, PickFile, GetK8sContexts, GetK8sNamespaces, GetStorageInfo, DiscoverDatabase, DiscoverDatabaseSchemas, DiscoverDatabaseTables, DiscoverK8sNamespace, DiscoverGitHub, DiscoverJira, DiscoverConfluence, GetDiscoverySnapshot, SetK8sContext, SetK8sKubeconfig, TestDBConnection, TestJiraConnection, TestGitHubConnection, TestPrometheusConnection, TestConfluenceConnection, AddCredential } from '../../wailsjs/go/main/App';
  import type { AppConfig } from '../types';

  let cfg: any = null;
  let llmApiKey = '';
  let saved = false;
  let error = '';
  let activeTab: string = 'llm';
  let credentials: { name: string }[] = [];
  let k8sContexts: string[] = [];
  let k8sNamespaces: string[] = [];
  let storageInfo: Record<string, any> = {};

  // Discovery state
  let discovering: Record<string, boolean> = {};
  let discoveryResults: Record<string, any> = {};
  let discoverErrors: Record<string, string> = {};

  // Test connection state
  let testing: Record<string, boolean> = {};
  let testResults: Record<string, { ok: boolean; data?: any; error?: string }> = {};

  // Transient passwords for DB test (not persisted to config)
  let dbTestPasswords: Record<number, string> = {};

  const defaultPorts: Record<string, number> = { postgres: 5432, mysql: 3306, oracle: 1521, sqlserver: 1433, sqlite3: 0 };


  // Named LLM profile state
  let llmProfiles: { name: string; provider: string; model: string; base_url?: string; api_key_ref?: string }[] = [];
  let profileForm = { name: '', provider: 'openai', model: '', base_url: '', api_key: '' };
  let profileEditing = ''; // name of profile being edited; '' = new
  let profileShowForm = false;
  let profileTesting = false;
  let profileTestResult: { ok: boolean; models: { id: string; name: string }[]; latency_ms?: number; error?: string } | null = null;
  let profileSaving = false;

  // Environment editor state
  let newEnvName = '';

  // Ensure auth and new config sub-objects exist for binding
  function ensureAuth() {
    if (!cfg) return;
    if (!cfg.auth.entra) cfg.auth.entra = { tenant_id: '', client_id: '', redirect_uri: '', scopes: [] };
    if (!cfg.auth.keycloak) cfg.auth.keycloak = { server_url: '', realm: '', client_id: '', redirect_uri: '', scopes: [] };
    if (!cfg.kubernetes) cfg.kubernetes = { kubeconfig_path: '', context: '', default_namespace: 'default' };
    if (!cfg.database) cfg.database = { connections: [] };
    if (!cfg.prometheus) cfg.prometheus = { url: '', api_key_ref: '' };
    if (!cfg.jira) cfg.jira = { url: '', project_key: '', api_key_ref: '', username: '', type: 'cloud', auth_method: 'basic' };
    if (!cfg.jira.type) cfg.jira.type = 'cloud';
    if (!cfg.jira.auth_method) cfg.jira.auth_method = 'basic';
    if (cfg.jira_instances) cfg.jira_instances.forEach(j => { if (!j.type) j.type = 'cloud'; if (!j.auth_method) j.auth_method = 'basic'; });
    if (!cfg.confluence) cfg.confluence = { url: '', space_key: '' };
    if (!cfg.github) cfg.github = { api_url: 'https://api.github.com', repo: '', pat_ref: '' };
    if (!cfg.docker) cfg.docker = { host: '', compose_file_path: '' };
    if (!cfg.targets) cfg.targets = { services: [] };
    if (!cfg.notifications) cfg.notifications = { webhook_url: '', webhook_type: 'generic', enabled: false };
    if (!cfg.github_instances) cfg.github_instances = [];
    if (!cfg.jira_instances) cfg.jira_instances = [];
    if (!cfg.confluence_instances) cfg.confluence_instances = [];
  }

  async function load() {
    try {
      const [c, creds] = await Promise.all([GetConfig(), ListCredentials()]);
      cfg = c;
      ensureAuth();
      credentials = creds || [];
      // Try loading k8s info (non-blocking)
      try { k8sContexts = await GetK8sContexts() || []; } catch { k8sContexts = []; }
      try { k8sNamespaces = await GetK8sNamespaces() || []; } catch { k8sNamespaces = []; }
      try { storageInfo = await GetStorageInfo() || {}; } catch { storageInfo = {}; }
      // Load cached discovery metadata
      try { discoveryResults = await GetDiscoverySnapshot() || {}; } catch { discoveryResults = {}; }
      // Load named LLM profiles
      try { llmProfiles = await LLMGetProfiles() || []; } catch { llmProfiles = []; }
    } catch (e: any) {
      error = e?.message || String(e);
    }
  }

  async function save() {
    if (!cfg) return;
    saved = false;
    error = '';
    try {
      await UpdateConfig(cfg as any);
      saved = true;
      setTimeout(() => (saved = false), 2000);
    } catch (e: any) {
      error = e?.message || String(e);
    }
  }

  async function handleSaveLLMKey() {
    if (!llmApiKey.trim()) return;
    error = '';
    try {
      await SaveLLMAPIKey(llmApiKey);
      llmApiKey = '';
      await load(); // reload config to see updated ref
      saved = true;
      setTimeout(() => (saved = false), 2000);
    } catch (e: any) {
      error = e?.message || String(e);
    }
  }

  async function handlePickDataDir() {
    try {
      const dir = await PickFolder('Select Data Directory');
      if (dir && cfg) {
        cfg.data_dir = dir;
      }
    } catch (e: any) {
      error = e?.message || String(e);
    }
  }

  function addEnvironment() {
    if (!newEnvName.trim() || !cfg) return;
    cfg.environments = [...(cfg.environments || []), { name: newEnvName, description: '', variables: {}, credentials: [] }];
    newEnvName = '';
  }

  // --- K8s helpers ---
  let k8sRefreshing = false;

  async function refreshK8sContexts() {
    k8sRefreshing = true;
    try {
      // Push current kubeconfig path to the runner before listing contexts
      if (cfg?.kubernetes?.kubeconfig_path) await SetK8sKubeconfig(cfg.kubernetes.kubeconfig_path);
      k8sContexts = await GetK8sContexts() || [];
    } catch (e: any) {
      error = 'Failed to load K8s contexts: ' + (e?.message || String(e));
      k8sContexts = [];
    }
    k8sRefreshing = false;
  }

  async function refreshK8sNamespaces() {
    k8sRefreshing = true;
    try {
      // Ensure runner is using the selected context
      if (cfg?.kubernetes?.context) await SetK8sContext(cfg.kubernetes.context);
      if (cfg?.kubernetes?.kubeconfig_path) await SetK8sKubeconfig(cfg.kubernetes.kubeconfig_path);
      k8sNamespaces = await GetK8sNamespaces() || [];
    } catch (e: any) {
      error = 'Failed to load K8s namespaces: ' + (e?.message || String(e));
      k8sNamespaces = [];
    }
    k8sRefreshing = false;
  }

  async function onK8sContextChange() {
    if (!cfg?.kubernetes?.context) return;
    await SetK8sContext(cfg.kubernetes.context);
    // Auto-refresh namespaces when context changes
    await refreshK8sNamespaces();
    // Reset namespace to default if the current one isn't available
    if (cfg.kubernetes.default_namespace && !k8sNamespaces.includes(cfg.kubernetes.default_namespace)) {
      cfg.kubernetes.default_namespace = k8sNamespaces.includes('default') ? 'default' : (k8sNamespaces[0] || 'default');
    }
  }

  function removeEnvironment(idx: number) {
    if (!cfg) return;
    cfg.environments = cfg.environments.filter((_, i) => i !== idx);
  }

  onMount(load);

  // --- Named LLM Profile handlers ---

  function openNewProfileForm() {
    profileEditing = '';
    profileForm = { name: '', provider: 'openai', model: '', base_url: '', api_key: '' };
    profileTestResult = null;
    profileShowForm = true;
  }

  function openEditProfileForm(p: typeof llmProfiles[0]) {
    profileEditing = p.name;
    profileForm = { name: p.name, provider: p.provider, model: p.model, base_url: p.base_url || '', api_key: '' };
    profileTestResult = null;
    profileShowForm = true;
  }

  function cancelProfileForm() {
    profileShowForm = false;
    profileTestResult = null;
  }

  async function handleTestProfile() {
    profileTesting = true;
    profileTestResult = null;
    error = '';
    try {
      const result = await LLMTestProfile({
        provider: profileForm.provider,
        model: profileForm.model,
        base_url: profileForm.base_url,
        api_key: profileForm.api_key,
      });
      profileTestResult = result as any;
      // Populate model list from test result
      if (result?.models?.length > 0 && !profileForm.model) {
        profileForm.model = result.models[0].id;
      }
    } catch (e: any) {
      profileTestResult = { ok: false, models: [], error: e?.message || String(e) };
    }
    profileTesting = false;
  }

  async function handleSaveProfile() {
    if (!profileForm.name.trim()) { error = 'Profile name is required'; return; }
    profileSaving = true;
    error = '';
    try {
      await LLMSaveProfile({
        name: profileForm.name,
        provider: profileForm.provider,
        model: profileForm.model,
        base_url: profileForm.base_url,
        api_key: profileForm.api_key,
      });
      llmProfiles = await LLMGetProfiles() || [];
      profileShowForm = false;
      profileTestResult = null;
      saved = true;
      setTimeout(() => (saved = false), 2000);
    } catch (e: any) {
      error = e?.message || String(e);
    }
    profileSaving = false;
  }

  async function handleDeleteProfile(name: string) {
    if (!confirm(`Delete profile "${name}"?`)) return;
    error = '';
    try {
      await LLMDeleteProfile(name);
      llmProfiles = await LLMGetProfiles() || [];
    } catch (e: any) {
      error = e?.message || String(e);
    }
  }

  const providerLabels: Record<string, string> = {
    openai: 'OpenAI', 'azure-openai': 'Azure OpenAI',
    ollama: 'Ollama', anthropic: 'Anthropic', custom: 'Custom',
  };
</script>

<div class="panel">
  <div class="panel-header">
    <h2>Settings</h2>
    <div class="header-actions">
      {#if saved}<span class="saved-badge">Saved</span>{/if}
      {#if error}<span class="error-badge">{error}</span>{/if}
      <button class="btn-primary" on:click={save}>Save All</button>
    </div>
  </div>

  <div class="tabs">
    {#each [['llm','LLM / AI'],['proxy','Proxy'],['auth','Authentication'],['agents','Agents'],['environments','Environments'],['kubernetes','Kubernetes'],['integrations','Integrations'],['database','Database'],['targets','Targets'],['storage','Storage'],['notifications','Notifications']] as [id, label]}
      <button class="tab" class:active={activeTab === id} on:click={() => (activeTab = id)}>{label}</button>
    {/each}
  </div>

  {#if cfg}
    <div class="tab-content">

      <!-- LLM Settings -->
      {#if activeTab === 'llm'}
        <div class="section">
          <h3>LLM Provider</h3>
          <p class="hint">Configure your AI model provider. The API key is stored encrypted in the vault.</p>
          <div class="form-grid">
            <label>
              Provider
              <select bind:value={cfg.llm.provider}>
                <option value="openai">OpenAI</option>
                <option value="azure-openai">Azure OpenAI</option>
                <option value="ollama">Ollama (local)</option>
                <option value="anthropic">Anthropic</option>
                <option value="custom">Custom</option>
              </select>
            </label>
            <label>
              Model Name
              <input bind:value={cfg.llm.model} placeholder="gpt-4o, gpt-3.5-turbo, llama3..." />
            </label>
            <label>
              Base URL
              <input bind:value={cfg.llm.base_url} placeholder="https://api.openai.com/v1 (leave empty for default)" />
            </label>
            <label>
              API Key Reference
              <input value={cfg.llm.api_key_ref || '(not set)'} disabled />
            </label>
          </div>
          <div class="key-section">
            <h4>Set API Key</h4>
            <p class="hint">This key is encrypted and stored in the local vault. It never leaves your machine.</p>
            <div class="key-row">
              <input type="password" bind:value={llmApiKey} placeholder="sk-..." />
              <button class="btn-primary" on:click={handleSaveLLMKey}>Save Key to Vault</button>
            </div>
          </div>
        </div>

        <!-- Named LLM Profiles -->
        <div class="section">
          <h3>Named LLM Profiles</h3>
          <p class="hint">Save multiple provider configurations and pick one per chat request.</p>

          {#if llmProfiles.length > 0}
            <div class="profile-list">
              {#each llmProfiles as p}
                <div class="profile-row">
                  <span class="profile-name">{p.name}</span>
                  <span class="profile-badge">{providerLabels[p.provider] || p.provider}</span>
                  {#if p.model}<span class="profile-model">{p.model}</span>{/if}
                  <div class="profile-actions">
                    <button class="btn-secondary-sm" on:click={() => openEditProfileForm(p)}>Edit</button>
                    <button class="btn-danger-sm" on:click={() => handleDeleteProfile(p.name)}>Delete</button>
                  </div>
                </div>
              {/each}
            </div>
          {:else}
            <p class="hint" style="margin-top:4px">No profiles saved yet. Add one below.</p>
          {/if}

          {#if !profileShowForm}
            <button class="btn-secondary" style="margin-top:12px" on:click={openNewProfileForm}>+ Add Profile</button>
          {:else}
            <div class="profile-form">
              <div class="form-grid">
                <label>
                  Profile Name <span class="req">*</span>
                  <input bind:value={profileForm.name} placeholder="My Nemotron, Work Copilot…"
                    disabled={!!profileEditing} />
                </label>
                <label>
                  Provider
                  <select bind:value={profileForm.provider}>
                    <option value="openai">OpenAI</option>
                    <option value="azure-openai">Azure OpenAI</option>
                    <option value="ollama">Ollama (local)</option>
                    <option value="anthropic">Anthropic</option>
                    <option value="custom">Custom</option>
                  </select>
                </label>
                <label>
                  Model
                  {#if profileTestResult?.ok && profileTestResult.models?.length > 0}
                    <select bind:value={profileForm.model}>
                      {#each profileTestResult.models as m}
                        <option value={m.id}>{m.name || m.id}</option>
                      {/each}
                    </select>
                  {:else}
                    <input bind:value={profileForm.model} placeholder="gpt-4o, llama3…" />
                  {/if}
                </label>
                <label>
                  Base URL
                  <input bind:value={profileForm.base_url} placeholder="https://api.openai.com/v1 (empty = default)" />
                </label>
                <label>
                  API Key
                  <input type="password" bind:value={profileForm.api_key} placeholder="sk-… (leave empty to keep existing)" />
                </label>
              </div>

              {#if profileTestResult}
                <div class="test-result" class:ok={profileTestResult.ok} class:fail={!profileTestResult.ok}>
                  {#if profileTestResult.ok}
                    <span>&#10003; Connected</span>
                    {#if profileTestResult.latency_ms !== undefined}
                      <span class="test-latency">{profileTestResult.latency_ms}ms</span>
                    {/if}
                    {#if profileTestResult.models?.length > 0}
                      <span class="test-models">{profileTestResult.models.length} models found</span>
                    {/if}
                  {:else}
                    <span>&#10007; {profileTestResult.error || 'Connection failed'}</span>
                  {/if}
                </div>
              {/if}

              <div class="profile-form-actions">
                <button class="btn-secondary" on:click={handleTestProfile} disabled={profileTesting}>
                  {profileTesting ? 'Testing…' : 'Test Connection'}
                </button>
                <button class="btn-primary" on:click={handleSaveProfile} disabled={profileSaving}>
                  {profileSaving ? 'Saving…' : (profileEditing ? 'Update Profile' : 'Save Profile')}
                </button>
                <button class="btn-link" on:click={cancelProfileForm}>Cancel</button>
              </div>
            </div>
          {/if}
        </div>
      {/if}

      <!-- Proxy Settings -->
      {#if activeTab === 'proxy'}
        <div class="section">
          <h3>Corporate Proxy</h3>
          <p class="hint">All HTTP traffic will be routed through this proxy.</p>
          <div class="form-grid">
            <label>
              Proxy URL
              <input bind:value={cfg.proxy.url} placeholder="http://proxy.example.com:8080" />
            </label>
            <label class="toggle-label">
              <input type="checkbox" bind:checked={cfg.proxy.insecure_skip_tls} />
              Skip TLS verification (insecure — use behind corporate proxy)
            </label>
          </div>
          <div class="form-grid" style="margin-top:16px">
            <label>
              Data Directory
              <div class="browse-row">
                <input value={cfg.data_dir} disabled />
                <button class="btn-secondary" on:click={handlePickDataDir}>Browse...</button>
              </div>
            </label>
          </div>
        </div>
      {/if}

      <!-- Auth Settings -->
      {#if activeTab === 'auth'}
        <div class="section">
          <h3>Authentication</h3>
          <div class="form-grid">
            <label>
              Default Provider
              <select bind:value={cfg.auth.default_provider}>
                <option value="entra">Microsoft Entra ID</option>
                <option value="keycloak">Keycloak</option>
                <option value="generic">Generic OIDC</option>
                <option value="basic">Basic Auth</option>
                <option value="none">None</option>
              </select>
            </label>
          </div>

          <h4>Microsoft Entra ID</h4>
          <div class="form-grid">
            <label>
              Tenant ID
              <input bind:value={cfg.auth.entra.tenant_id} placeholder="xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx" />
            </label>
            <label>
              Client ID
              <input bind:value={cfg.auth.entra.client_id} placeholder="your-client-id" />
            </label>
            <label>
              Redirect URI
              <input bind:value={cfg.auth.entra.redirect_uri} placeholder="http://localhost:9090/callback" />
            </label>
          </div>

          <h4>Keycloak</h4>
          <div class="form-grid">
            <label>
              Server URL
              <input bind:value={cfg.auth.keycloak.server_url} placeholder="https://keycloak.example.com" />
            </label>
            <label>
              Realm
              <input bind:value={cfg.auth.keycloak.realm} placeholder="my-realm" />
            </label>
            <label>
              Client ID
              <input bind:value={cfg.auth.keycloak.client_id} placeholder="your-client-id" />
            </label>
          </div>
        </div>
      {/if}

      <!-- Agent Toggle -->
      {#if activeTab === 'agents'}
        <div class="section">
          <h3>Agent Configuration</h3>
          <p class="hint">Enable or disable individual agents. Changes take effect on next restart.</p>
          <div class="agent-toggles">
            {#each [
              ['test_runner','TestRunner','Playwright UI test execution'],
              ['ops_guard','OpsGuard','Kubernetes monitoring & health'],
              ['data_trace','DataTrace','Database query verification'],
              ['task_master','TaskMaster','Jira/GitHub issue reporting'],
              ['skill_builder','SkillBuilder','Meta-agent for skill generation'],
              ['env_manager','EnvManager','Environment provisioning'],
              ['api_probe','APIProbe','REST/gRPC/GraphQL endpoint testing'],
              ['metrics_collector','MetricsCollector','Prometheus/Grafana metrics'],
              ['security_scanner','SecurityScanner','Header, TLS & secrets scanning']
            ] as [key, name, desc]}
              <label class="agent-toggle">
                <input type="checkbox" bind:checked={cfg.agents[key]} />
                <div>
                  <span class="toggle-name">{name}</span>
                  <span class="toggle-desc">{desc}</span>
                </div>
              </label>
            {/each}
          </div>
        </div>
      {/if}

      <!-- Environments -->
      {#if activeTab === 'environments'}
        <div class="section">
          <h3>Target Environments</h3>
          <p class="hint">Define environments (dev, staging, prod). Each env can have its own variables and credential bindings.</p>
          <div class="env-add">
            <input bind:value={newEnvName} placeholder="e.g. staging" />
            <button class="btn-primary" on:click={addEnvironment}>+ Add Environment</button>
          </div>
          {#each (cfg.environments || []) as env, i}
            <div class="env-card">
              <div class="env-header">
                <strong>{env.name}</strong>
                <button class="btn-danger" on:click={() => removeEnvironment(i)}>Remove</button>
              </div>
              <label>
                Description
                <input bind:value={env.description} placeholder="Description..." />
              </label>
              <label>
                Linked Credentials
                <select multiple bind:value={env.credentials}>
                  {#each credentials as cred}
                    <option value={cred.name}>{cred.name}</option>
                  {/each}
                </select>
              </label>
            </div>
          {/each}
          {#if !cfg.environments || cfg.environments.length === 0}
            <p class="empty">No environments configured. Add one above.</p>
          {/if}
        </div>
      {/if}

      <!-- Kubernetes Settings -->
      {#if activeTab === 'kubernetes'}
        <div class="section">
          <h3>Kubernetes / kubectl</h3>
          <p class="hint">Configure kubectl access. OpsGuard and EnvManager agents use this to check pod health, fetch logs, and monitor deployments.</p>
          <div class="form-grid">
            <label>
              Kubeconfig Path
              <div class="browse-row">
                <input bind:value={cfg.kubernetes.kubeconfig_path} placeholder="~/.kube/config"
                  on:change={async () => { if (cfg?.kubernetes?.kubeconfig_path) { await SetK8sKubeconfig(cfg.kubernetes.kubeconfig_path); await refreshK8sContexts(); } }} />
                <button class="btn-secondary" on:click={async () => {
                  try {
                    const d = await PickFolder('Select kubeconfig directory');
                    if (d && cfg) {
                      cfg.kubernetes.kubeconfig_path = d + '/config';
                      await SetK8sKubeconfig(cfg.kubernetes.kubeconfig_path);
                      await refreshK8sContexts();
                    }
                  } catch {}
                }}>Browse</button>
              </div>
            </label>
            <label>
              Context
              <select bind:value={cfg.kubernetes.context} on:change={onK8sContextChange}>
                <option value="">(use current context)</option>
                {#each k8sContexts as ctx}
                  <option value={ctx}>{ctx}</option>
                {/each}
              </select>
              <button class="btn-link" disabled={k8sRefreshing} on:click={refreshK8sContexts}>
                {k8sRefreshing ? 'Loading...' : 'Refresh Contexts'}
              </button>
            </label>
            <label>
              Default Namespace
              <select bind:value={cfg.kubernetes.default_namespace}>
                <option value="default">default</option>
                {#each k8sNamespaces.filter(n => n !== 'default') as ns}
                  <option value={ns}>{ns}</option>
                {/each}
              </select>
              <button class="btn-link" disabled={k8sRefreshing} on:click={refreshK8sNamespaces}>
                {k8sRefreshing ? 'Loading...' : 'Refresh Namespaces'}
              </button>
            </label>
          </div>

          <!-- K8s Discovery -->
          <div class="discovery-section">
            <div style="display:flex;gap:8px;align-items:center;flex-wrap:wrap">
              <button class="btn-secondary"
                disabled={discovering['k8s'] || !cfg.kubernetes?.default_namespace}
                on:click={async () => {
                  discovering = { ...discovering, k8s: true };
                  discoverErrors = { ...discoverErrors, k8s: '' };
                  try {
                    const res = await DiscoverK8sNamespace(cfg?.kubernetes?.default_namespace || 'default');
                    discoveryResults = { ...discoveryResults, kubernetes_ns: res };
                    const snap = await GetDiscoverySnapshot();
                    if (snap?.kubernetes) discoveryResults = { ...discoveryResults, kubernetes: snap.kubernetes };
                  } catch (e) {
                    discoverErrors = { ...discoverErrors, k8s: String(e) };
                  }
                  discovering = { ...discovering, k8s: false };
                }}>
                {discovering['k8s'] ? 'Discovering...' : '🔍 Discover Namespace Resources'}
              </button>
              <span style="font-size:11px;color:#64748b">Discovers pods, deployments, services, configmaps · cached locally</span>
            </div>
            {#if discoverErrors.k8s}
              <span class="test-fail">❌ {discoverErrors.k8s}</span>
            {/if}
            {#if discoveryResults.kubernetes}
              {#each (discoveryResults.kubernetes.namespaces || []) as ns}
                <details class="discovery-details">
                  <summary>
                    <strong>📦 {ns.name}</strong> — {ns.pod_count ?? 0} pods
                  </summary>
                  {#if ns.deployments?.length > 0}
                    <details class="disc-schema" style="margin-left:12px">
                      <summary class="disc-schema-header">
                        <span>🚀 Deployments</span>
                        <span class="disc-schema-badge">{ns.deployments.length}</span>
                      </summary>
                      <div class="disc-col-grid">
                        {#each ns.deployments as dep}
                          <span class="disc-col">{dep}</span>
                        {/each}
                      </div>
                    </details>
                  {/if}
                  {#if ns.services?.length > 0}
                    <details class="disc-schema" style="margin-left:12px">
                      <summary class="disc-schema-header">
                        <span>🌐 Services</span>
                        <span class="disc-schema-badge">{ns.services.length}</span>
                      </summary>
                      <div class="disc-col-grid">
                        {#each ns.services as svc}
                          <span class="disc-col">{svc}</span>
                        {/each}
                      </div>
                    </details>
                  {/if}
                  {#if ns.configmaps?.length > 0}
                    <details class="disc-schema" style="margin-left:12px">
                      <summary class="disc-schema-header">
                        <span>⚙️ ConfigMaps</span>
                        <span class="disc-schema-badge">{ns.configmaps.length}</span>
                      </summary>
                      <div class="disc-col-grid">
                        {#each ns.configmaps as cm}
                          <span class="disc-col">{cm}</span>
                        {/each}
                      </div>
                    </details>
                  {/if}
                </details>
              {/each}
            {/if}
          </div>
          <p class="hint" style="margin-top:16px">
            <strong>How it works:</strong> When you run an OpsGuard investigation with actions like <code>pod_status</code>,
            <code>logs</code>, <code>events</code>, or <code>deployments</code>, the agent uses kubectl with the context and
            namespace configured here. You can also override the namespace per-job via the <code>namespace</code> parameter.
          </p>
        </div>
      {/if}

      <!-- Integrations: Prometheus, Jira, GitHub -->
      {#if activeTab === 'integrations'}
        <div class="section">
          <h3>Prometheus</h3>
          <p class="hint">MetricsCollector agent queries this Prometheus instance.</p>
          <div class="form-grid">
            <label>
              Prometheus URL
              <input bind:value={cfg.prometheus.url} placeholder="http://localhost:9090" />
            </label>
            <label>
              API Key Ref (vault)
              <select bind:value={cfg.prometheus.api_key_ref}>
                <option value="">(none)</option>
                {#each credentials as cred}
                  <option value={cred.name}>{cred.name}</option>
                {/each}
              </select>
            </label>
          </div>
          <div class="discovery-section">
            <button class="btn-test" disabled={testing['prometheus']}
              on:click={async () => {
                testing = { ...testing, prometheus: true };
                testResults = { ...testResults, prometheus: undefined };
                try {
                  const res = await TestPrometheusConnection(cfg?.prometheus?.url || '', cfg?.prometheus?.api_key_ref || '');
                  testResults = { ...testResults, prometheus: { ok: true, data: res } };
                } catch (e) {
                  testResults = { ...testResults, prometheus: { ok: false, error: e?.message || String(e) } };
                }
                testing = { ...testing, prometheus: false };
              }}>
              {testing['prometheus'] ? 'Testing...' : '🔌 Test Connection'}
            </button>
            {#if testResults.prometheus}
              <span class={testResults.prometheus.ok ? 'test-ok' : 'test-fail'}>
                {testResults.prometheus.ok ? '✅ Connected — ' + testResults.prometheus.data?.latency_ms + 'ms' : '❌ ' + testResults.prometheus.error}
              </span>
            {/if}
          </div>

          <h4>Jira</h4>
          <p class="hint">TaskMaster agent creates issues; also used for story/bug search and viewing. Add multiple Jira instances below.</p>
          <div class="env-card">
            <div class="env-header">
              <strong>Default Jira</strong>
            </div>
            <div class="form-grid">
              <label>
                Jira URL
                <input bind:value={cfg.jira.url} placeholder="https://yourcompany.atlassian.net" />
              </label>
              <label>
                Instance Type
                <select bind:value={cfg.jira.type}>
                  <option value="cloud">Cloud</option>
                  <option value="server">Server / Data Center</option>
                </select>
              </label>
              <label>
                Project Key
                <input bind:value={cfg.jira.project_key} placeholder="PROJ" />
              </label>
              <label>
                Auth Method
                <select bind:value={cfg.jira.auth_method}>
                  <option value="basic">Basic Auth (email + API token)</option>
                  <option value="pat">Personal Access Token (PAT)</option>
                </select>
              </label>
              <label>
                Username
                <input bind:value={cfg.jira.username} placeholder="user@company.com" />
              </label>
              <label>
                API Key Ref (vault)
                <select bind:value={cfg.jira.api_key_ref}>
                  <option value="">(none)</option>
                  {#each credentials as cred}
                    <option value={cred.name}>{cred.name}</option>
                  {/each}
                </select>
              </label>
            </div>
            <div class="discovery-section">
              <button class="btn-test" disabled={testing['jira']}
                on:click={async () => {
                  testing = { ...testing, jira: true };
                  testResults = { ...testResults, jira: undefined };
                  try {
                    const res = await TestJiraConnection(cfg?.jira?.url || '', cfg?.jira?.username || '', cfg?.jira?.api_key_ref || '', '', cfg?.jira?.type || 'cloud', cfg?.jira?.auth_method || 'basic');
                    testResults = { ...testResults, jira: { ok: true, data: res } };
                  } catch (e) {
                    testResults = { ...testResults, jira: { ok: false, error: e?.message || String(e) } };
                  }
                  testing = { ...testing, jira: false };
                }}>
                {testing['jira'] ? 'Testing...' : '🔌 Test Connection'}
              </button>
              {#if testResults.jira}
                <span class={testResults.jira.ok ? 'test-ok' : 'test-fail'}>
                  {testResults.jira.ok ? '✅ Connected — ' + testResults.jira.data?.projects + ' project(s), ' + testResults.jira.data?.latency_ms + 'ms' : '❌ ' + testResults.jira.error}
                </span>
              {/if}
            </div>
          </div>
          <!-- Additional Jira instances -->
          <button class="btn-secondary" style="margin:8px 0" on:click={() => { if (cfg) cfg.jira_instances = [...(cfg.jira_instances || []), { name: '', url: '', project_key: '', api_key_ref: '', username: '', type: 'cloud', auth_method: 'basic' }]; }}>
            + Add Jira Instance
          </button>
          {#each (cfg.jira_instances || []) as inst, i}
            <div class="env-card">
              <div class="env-header">
                <strong>{inst.name || '(unnamed)'}</strong>
                <button class="btn-danger" on:click={() => { if (cfg) cfg.jira_instances = cfg.jira_instances.filter((_, idx) => idx !== i); }}>Remove</button>
              </div>
              <div class="form-grid">
                <label>Name <input bind:value={inst.name} placeholder="staging-jira" /></label>
                <label>URL <input bind:value={inst.url} placeholder="https://other.atlassian.net" /></label>
                <label>Project Key <input bind:value={inst.project_key} placeholder="PROJ" /></label>
                <label>
                  Instance Type
                  <select bind:value={inst.type}>
                    <option value="cloud">Cloud</option>
                    <option value="server">Server / Data Center</option>
                  </select>
                </label>
                <label>Username <input bind:value={inst.username} placeholder="user@company.com" /></label>
                <label>
                  Auth Method
                  <select bind:value={inst.auth_method}>
                    <option value="basic">Basic Auth (email + API token)</option>
                    <option value="pat">Personal Access Token (PAT)</option>
                  </select>
                </label>
                <label>
                  API Key Ref (vault)
                  <select bind:value={inst.api_key_ref}>
                    <option value="">(none)</option>
                    {#each credentials as cred}
                      <option value={cred.name}>{cred.name}</option>
                    {/each}
                  </select>
                </label>
              </div>
            </div>
          {/each}
          <div class="discovery-section">
            <div style="display:flex;gap:8px;align-items:center;flex-wrap:wrap">
              <button class="btn-secondary" disabled={discovering['jira']}
                on:click={async () => {
                  discovering = { ...discovering, jira: true };
                  discoverErrors = { ...discoverErrors, jira: '' };
                  discoveryResults = { ...discoveryResults, jira: null };
                  try {
                    await UpdateConfig(cfg);
                    const res = await DiscoverJira();
                    const snap = await GetDiscoverySnapshot();
                    if (snap?.jira) {
                      discoveryResults = { ...discoveryResults, jira: snap.jira };
                    } else {
                      discoverErrors = { ...discoverErrors, jira: 'Discovery returned no data (projects: ' + (res?.projects ?? 0) + ')' };
                    }
                  } catch (e) {
                    discoverErrors = { ...discoverErrors, jira: String(e) || 'Unknown error' };
                  }
                  discovering = { ...discovering, jira: false };
                }}>
                {discovering['jira'] ? 'Discovering...' : '🔍 Discover Projects'}
              </button>
              <span style="font-size:11px;color:#64748b">Discovers projects, issue types, statuses · cached locally</span>
            </div>
            {#if discoverErrors.jira}
              <span class="test-fail">❌ {discoverErrors.jira}</span>
            {/if}
            {#if discoveryResults.jira && (discoveryResults.jira.projects || []).length > 0}
              <div class="discovery-badge">{discoveryResults.jira.projects.length} project(s) discovered</div>
              {#each (discoveryResults.jira.projects || []) as proj}
                <details class="discovery-details">
                  <summary>
                    <strong>📋 {proj.key}</strong> — {proj.name}
                    <span class="disc-schema-badge" style="margin-left:8px">{proj.open_count ?? 0} open</span>
                  </summary>
                  {#if proj.issue_types?.length > 0}
                    <details class="disc-schema" style="margin-left:12px">
                      <summary class="disc-schema-header">
                        <span>🏷️ Issue Types</span>
                        <span class="disc-schema-badge">{proj.issue_types.length}</span>
                      </summary>
                      <div class="disc-col-grid">
                        {#each proj.issue_types as t}
                          <span class="disc-col">{t}</span>
                        {/each}
                      </div>
                    </details>
                  {/if}
                  {#if proj.statuses?.length > 0}
                    <details class="disc-schema" style="margin-left:12px">
                      <summary class="disc-schema-header">
                        <span>📊 Statuses</span>
                        <span class="disc-schema-badge">{proj.statuses.length}</span>
                      </summary>
                      <div class="disc-col-grid">
                        {#each proj.statuses as s}
                          <span class="disc-col">{s}</span>
                        {/each}
                      </div>
                    </details>
                  {/if}
                </details>
              {/each}
            {/if}
          </div>

          <h4>Confluence Wiki</h4>
          <p class="hint">Search and read wiki pages. By default uses Jira credentials for authentication. Add multiple instances below.</p>
          <div class="env-card">
            <div class="env-header">
              <strong>Default Confluence</strong>
            </div>
            <div class="form-grid">
              <label>
                Confluence URL (optional — auto-derived from Jira URL)
                <input bind:value={cfg.confluence.url} placeholder="https://yourcompany.atlassian.net/wiki" />
              </label>
              <label>
                Default Space Key
                <input bind:value={cfg.confluence.space_key} placeholder="TEAM" />
              </label>
            </div>
            <div class="discovery-section">
              <button class="btn-test" disabled={testing['confluence']}
                on:click={async () => {
                  testing = { ...testing, confluence: true };
                  testResults = { ...testResults, confluence: undefined };
                  try {
                    const res = await TestConfluenceConnection(cfg?.confluence?.url || '', cfg?.jira?.url || '', cfg?.jira?.username || '', cfg?.jira?.api_key_ref || '', '');
                    testResults = { ...testResults, confluence: { ok: true, data: res } };
                  } catch (e) {
                    testResults = { ...testResults, confluence: { ok: false, error: e?.message || String(e) } };
                  }
                  testing = { ...testing, confluence: false };
                }}>
                {testing['confluence'] ? 'Testing...' : '🔌 Test Connection'}
              </button>
              {#if testResults.confluence}
                <span class={testResults.confluence.ok ? 'test-ok' : 'test-fail'}>
                  {testResults.confluence.ok ? '✅ Connected — ' + testResults.confluence.data?.spaces + ' space(s), ' + testResults.confluence.data?.latency_ms + 'ms' : '❌ ' + testResults.confluence.error}
                </span>
              {/if}
            </div>
          </div>
          <!-- Additional Confluence instances -->
          <button class="btn-secondary" style="margin:8px 0" on:click={() => { if (cfg) cfg.confluence_instances = [...(cfg.confluence_instances || []), { name: '', url: '', space_key: '', username: '', api_key_ref: '', jira_ref: '' }]; }}>
            + Add Confluence Instance
          </button>
          {#each (cfg.confluence_instances || []) as inst, i}
            <div class="env-card">
              <div class="env-header">
                <strong>{inst.name || '(unnamed)'}</strong>
                <button class="btn-danger" on:click={() => { if (cfg) cfg.confluence_instances = cfg.confluence_instances.filter((_, idx) => idx !== i); }}>Remove</button>
              </div>
              <div class="form-grid">
                <label>Name <input bind:value={inst.name} placeholder="team-wiki" /></label>
                <label>URL <input bind:value={inst.url} placeholder="https://other.atlassian.net/wiki" /></label>
                <label>Space Key <input bind:value={inst.space_key} placeholder="TEAM" /></label>
                <label>Username (optional) <input bind:value={inst.username} placeholder="user@company.com" /></label>
                <label>
                  API Key Ref (optional — falls back to Jira credentials)
                  <select bind:value={inst.api_key_ref}>
                    <option value="">(use Jira credentials)</option>
                    {#each credentials as cred}
                      <option value={cred.name}>{cred.name}</option>
                    {/each}
                  </select>
                </label>
                <label>
                  Jira Ref (which Jira instance to share auth with)
                  <input bind:value={inst.jira_ref} placeholder="(first Jira by default)" />
                </label>
              </div>
            </div>
          {/each}
          <div class="discovery-section">
            <div style="display:flex;gap:8px;align-items:center;flex-wrap:wrap">
              <button class="btn-secondary" disabled={discovering['confluence']}
                on:click={async () => {
                  discovering = { ...discovering, confluence: true };
                  discoverErrors = { ...discoverErrors, confluence: '' };
                  discoveryResults = { ...discoveryResults, confluence: null };
                  try {
                    await UpdateConfig(cfg);
                    const res = await DiscoverConfluence();
                    const snap = await GetDiscoverySnapshot();
                    if (snap?.confluence) {
                      discoveryResults = { ...discoveryResults, confluence: snap.confluence };
                    } else {
                      discoverErrors = { ...discoverErrors, confluence: 'Discovery returned no data (spaces: ' + (res?.spaces ?? 0) + ')' };
                    }
                  } catch (e) {
                    discoverErrors = { ...discoverErrors, confluence: String(e) || 'Unknown error' };
                  }
                  discovering = { ...discovering, confluence: false };
                }}>
                {discovering['confluence'] ? 'Discovering...' : '🔍 Discover Spaces'}
              </button>
              <span style="font-size:11px;color:#64748b">Discovers spaces & page counts · cached locally</span>
            </div>
            {#if discoverErrors.confluence}
              <span class="test-fail">❌ {discoverErrors.confluence}</span>
            {/if}
            {#if discoveryResults.confluence && (discoveryResults.confluence.spaces || []).length > 0}
              <div class="discovery-badge">{discoveryResults.confluence.spaces.length} space(s) discovered</div>
              {#each (discoveryResults.confluence.spaces || []) as space}
                <details class="discovery-details">
                  <summary>
                    <strong>📖 {space.key}</strong> — {space.name}
                    <span class="disc-schema-badge" style="margin-left:8px">{space.page_count ?? 0} pages</span>
                  </summary>
                  <div style="margin-left:12px;font-size:11px;color:#64748b;padding:4px 0">
                    Type: {space.type || 'global'}
                  </div>
                </details>
              {/each}
            {/if}
          </div>

          <h4>GitHub</h4>
          <p class="hint">Code browsing, commit history, PR listing, and issue creation. Add multiple repositories below.</p>
          <div class="env-card">
            <div class="env-header">
              <strong>Default GitHub</strong>
            </div>
            <div class="form-grid">
              <label>
                API URL
                <input bind:value={cfg.github.api_url} placeholder="https://api.github.com" />
              </label>
              <label>
                Repository (owner/repo)
                <input bind:value={cfg.github.repo} placeholder="org/repo-name" />
              </label>
              <label>
                PAT Ref (vault)
                <select bind:value={cfg.github.pat_ref}>
                  <option value="">(none)</option>
                  {#each credentials as cred}
                    <option value={cred.name}>{cred.name}</option>
                  {/each}
                </select>
              </label>
            </div>
            <div class="discovery-section">
              <button class="btn-test" disabled={testing['github']}
                on:click={async () => {
                  testing = { ...testing, github: true };
                  testResults = { ...testResults, github_test: undefined };
                  try {
                    const res = await TestGitHubConnection(cfg?.github?.api_url || '', cfg?.github?.repo || '', cfg?.github?.pat_ref || '', '');
                    testResults = { ...testResults, github_test: { ok: true, data: res } };
                  } catch (e) {
                    testResults = { ...testResults, github_test: { ok: false, error: e?.message || String(e) } };
                  }
                  testing = { ...testing, github: false };
                }}>
                {testing['github'] ? 'Testing...' : '🔌 Test Connection'}
              </button>
              {#if testResults.github_test}
                <span class={testResults.github_test.ok ? 'test-ok' : 'test-fail'}>
                  {testResults.github_test.ok ? '✅ Connected — ' + testResults.github_test.data?.repo + ', ' + testResults.github_test.data?.open_issues + ' issues, ' + testResults.github_test.data?.latency_ms + 'ms' : '❌ ' + testResults.github_test.error}
                </span>
              {/if}
            </div>
          </div>
          <!-- Additional GitHub instances -->
          <button class="btn-secondary" style="margin:8px 0" on:click={() => { if (cfg) cfg.github_instances = [...(cfg.github_instances || []), { name: '', api_url: 'https://api.github.com', repo: '', pat_ref: '' }]; }}>
            + Add GitHub Repository
          </button>
          {#each (cfg.github_instances || []) as inst, i}
            <div class="env-card">
              <div class="env-header">
                <strong>{inst.name || inst.repo || '(unnamed)'}</strong>
                <button class="btn-danger" on:click={() => { if (cfg) cfg.github_instances = cfg.github_instances.filter((_, idx) => idx !== i); }}>Remove</button>
              </div>
              <div class="form-grid">
                <label>Name <input bind:value={inst.name} placeholder="frontend-app" /></label>
                <label>API URL <input bind:value={inst.api_url} placeholder="https://api.github.com" /></label>
                <label>Repository (owner/repo) <input bind:value={inst.repo} placeholder="org/repo-name" /></label>
                <label>
                  PAT Ref (vault)
                  <select bind:value={inst.pat_ref}>
                    <option value="">(none)</option>
                    {#each credentials as cred}
                      <option value={cred.name}>{cred.name}</option>
                    {/each}
                  </select>
                </label>
              </div>
            </div>
          {/each}
          <div class="discovery-section">
            <div style="display:flex;gap:8px;align-items:center;flex-wrap:wrap">
              <button class="btn-secondary" disabled={discovering['github']}
                on:click={async () => {
                  discovering = { ...discovering, github: true };
                  discoverErrors = { ...discoverErrors, github: '' };
                  discoveryResults = { ...discoveryResults, github: null };
                  try {
                    await UpdateConfig(cfg);
                    const res = await DiscoverGitHub([]);
                    const snap = await GetDiscoverySnapshot();
                    if (snap?.github) {
                      discoveryResults = { ...discoveryResults, github: snap.github };
                    } else {
                      discoverErrors = { ...discoverErrors, github: 'Discovery returned no data (repos: ' + (res?.repos ?? 0) + ')' };
                    }
                  } catch (e) {
                    discoverErrors = { ...discoverErrors, github: String(e) || 'Unknown error' };
                  }
                  discovering = { ...discovering, github: false };
                }}>
                {discovering['github'] ? 'Discovering...' : '🔍 Discover Repository'}
              </button>
              <span style="font-size:11px;color:#64748b">Discovers repos, branches, PRs, issues · cached locally</span>
            </div>
            {#if discoverErrors.github}
              <span class="test-fail">❌ {discoverErrors.github}</span>
            {/if}
            {#if discoveryResults.github && (discoveryResults.github.repos || []).length > 0}
              <div class="discovery-badge">{discoveryResults.github.repos.length} repo(s) discovered</div>
              {#each (discoveryResults.github.repos || []) as repo}
                <details class="discovery-details">
                  <summary>
                    <strong>🔗 {repo.full_name}</strong>
                    {#if repo.language}<span class="disc-schema-badge" style="margin-left:8px">{repo.language}</span>{/if}
                    <span class="disc-schema-badge" style="margin-left:4px">{repo.open_issues ?? 0} issues</span>
                    <span class="disc-schema-badge" style="margin-left:4px">{repo.open_pr_count ?? 0} PRs</span>
                  </summary>
                  <div style="margin-left:12px">
                    {#if repo.description}
                      <div style="font-size:11px;color:#94a3b8;padding:4px 0">{repo.description}</div>
                    {/if}
                    {#if repo.default_branch}
                      <div style="font-size:11px;color:#64748b;padding:2px 0">Default branch: <strong style="color:#e2e8f0">{repo.default_branch}</strong></div>
                    {/if}
                    {#if repo.branches?.length > 0}
                      <details class="disc-schema">
                        <summary class="disc-schema-header">
                          <span>🌿 Branches</span>
                          <span class="disc-schema-badge">{repo.branches.length}</span>
                        </summary>
                        <div class="disc-col-grid">
                          {#each repo.branches as br}
                            <span class="disc-col">{br === repo.default_branch ? '★ ' : ''}{br}</span>
                          {/each}
                        </div>
                      </details>
                    {/if}
                  </div>
                </details>
              {/each}
            {/if}
          </div>
        </div>
      {/if}

      <!-- Database Connections -->
      {#if activeTab === 'database'}
        <div class="section">
          <h3>Database Connections</h3>
          <p class="hint">DataTrace agent uses these connections for data verification. Supports PostgreSQL, MySQL, Oracle, MSSQL, and SQLite.</p>
          <button class="btn-primary" style="margin-bottom:12px" on:click={() => { if (cfg) cfg.database.connections = [...(cfg.database.connections || []), { name: '', driver: 'postgres', host: '', port: 5432, username: '', pass_ref: '', database: '', ssl_mode: 'require', ca_file: '', dsn_ref: '', file_path: '', read_only: true }]; }}>
            + Add Connection
          </button>
          {#each (cfg.database.connections || []) as conn, i}
            <div class="env-card">
              <div class="env-header">
                <strong>{conn.name || '(unnamed)'}</strong>
                <div style="display:flex;gap:8px;align-items:center">
                  {#if testResults['db_' + i]}
                    <span class={testResults['db_' + i].ok ? 'test-ok' : 'test-fail'}>
                      {testResults['db_' + i].ok ? '✅ Connected' : '❌ ' + testResults['db_' + i].error}
                      {#if testResults['db_' + i].ok && testResults['db_' + i].data}
                        — {testResults['db_' + i].data.tables} tables, {testResults['db_' + i].data.latency_ms}ms
                      {/if}
                    </span>
                  {/if}
                  <button class="btn-danger" on:click={() => { if (cfg) cfg.database.connections = cfg.database.connections.filter((_, idx) => idx !== i); }}>Remove</button>
                </div>
              </div>
              <div class="form-grid">
                <label>
                  Name
                  <input bind:value={conn.name} placeholder="staging-db" />
                </label>
                <label>
                  Driver
                  <select bind:value={conn.driver} on:change={() => { conn.port = defaultPorts[conn.driver] ?? 5432; }}>
                    <option value="postgres">PostgreSQL</option>
                    <option value="mysql">MySQL</option>
                    <option value="oracle">Oracle</option>
                    <option value="sqlserver">SQL Server (MSSQL)</option>
                    <option value="sqlite3">SQLite</option>
                  </select>
                </label>
                {#if conn.driver === 'sqlite3'}
                  <label>
                    File Path
                    <div class="browse-row">
                      <input bind:value={conn.file_path} placeholder="/path/to/database.db" />
                      <button class="btn-secondary" on:click={async () => {
                        try {
                          const d = await PickFolder('Select SQLite Directory');
                          if (d) conn.file_path = d + '/data.db';
                        } catch {}
                      }}>Browse</button>
                    </div>
                  </label>
                {:else}
                  <label>
                    Host
                    <input bind:value={conn.host} placeholder="localhost" />
                  </label>
                  <label>
                    Port
                    <input type="number" bind:value={conn.port} placeholder={String(defaultPorts[conn.driver] ?? 5432)} />
                  </label>
                  <label>
                    Username
                    <input bind:value={conn.username} placeholder="dbuser" />
                  </label>
                  <label>
                    Password
                    <div class="browse-row">
                      <input type="password" bind:value={dbTestPasswords[i]} placeholder="Enter password" />
                      <button class="btn-secondary" on:click={async () => {
                        const pw = dbTestPasswords[i];
                        if (!pw) { error = 'Enter a password first'; return; }
                        const vaultKey = 'db-' + (conn.name || 'conn-' + i) + '-pass';
                        try {
                          await AddCredential(vaultKey, 'username_password', '', 'DB password for ' + (conn.name || 'connection'), pw);
                          conn.pass_ref = vaultKey;
                          credentials = await ListCredentials() || credentials;
                          saved = true; setTimeout(() => (saved = false), 2000);
                        } catch (e) { error = e?.message || String(e); }
                      }}>Save to Vault</button>
                    </div>
                  </label>
                  <label>
                    Saved Password
                    <select bind:value={conn.pass_ref}>
                      <option value="">(none — use password above)</option>
                      {#each credentials as cred}
                        <option value={cred.name}>{cred.name}</option>
                      {/each}
                    </select>
                  </label>
                  <label>
                    Database
                    <input bind:value={conn.database} placeholder="mydb" />
                  </label>
                  <label>
                    SSL Mode
                    <select bind:value={conn.ssl_mode}>
                      <option value="disable">disable</option>
                      <option value="prefer">prefer</option>
                      <option value="require">require</option>
                      <option value="skip-verify">skip-verify</option>
                      <option value="verify-ca">verify-ca</option>
                      <option value="verify-full">verify-full</option>
                    </select>
                  </label>
                  {#if conn.ssl_mode && conn.ssl_mode !== 'disable'}
                    <label>
                      CA Certificate File <span style="font-size:10px;color:#64748b">(PEM)</span>
                      <div class="browse-row">
                        <input bind:value={conn.ca_file} placeholder="/path/to/ca-cert.pem" />
                        <button class="btn-secondary" on:click={async () => {
                          try {
                            const f = await PickFile('Select CA Certificate', [
                              {display: 'PEM Certificates', pattern: '*.pem'},
                              {display: 'CRT Certificates', pattern: '*.crt'},
                              {display: 'CER Certificates', pattern: '*.cer'},
                              {display: 'All Files', pattern: '*'}
                            ]);
                            if (f) conn.ca_file = f;
                          } catch (e) {
                            console.error('PickFile error:', e);
                          }
                        }}>Browse</button>
                      </div>
                      <span class="hint" style="font-size:10px">Required for verify-ca / verify-full. Accepts .pem, .crt, .cer files.</span>
                    </label>
                  {/if}
                {/if}
                <label class="toggle-label">
                  <input type="checkbox" bind:checked={conn.read_only} />
                  Read-only (recommended)
                </label>
              </div>
              <details style="margin-top:4px">
                <summary style="font-size:11px;color:#64748b;cursor:pointer">Advanced: Legacy DSN Override</summary>
                <label style="display:flex;flex-direction:column;gap:4px;font-size:12px;color:#94a3b8;margin-top:8px">
                  DSN Ref (vault key — overrides individual fields)
                  <input bind:value={conn.dsn_ref} placeholder="vault:staging-db-dsn" />
                </label>
              </details>
              <button class="btn-test" disabled={testing['db_' + i]}
                on:click={async () => {
                  const key = 'db_' + i;
                  testing = { ...testing, [key]: true };
                  testResults = { ...testResults, [key]: undefined };
                  try {
                    const payload = { ...conn, password: dbTestPasswords[i] || '' };
                    const res = await TestDBConnection(payload);
                    testResults = { ...testResults, [key]: { ok: true, data: res } };
                  } catch (e) {
                    testResults = { ...testResults, [key]: { ok: false, error: e?.message || String(e) } };
                  }
                  testing = { ...testing, [key]: false };
                }}>
                {testing['db_' + i] ? 'Testing...' : '🔌 Test Connection'}
              </button>
            </div>
          {/each}
          {#if !cfg.database.connections || cfg.database.connections.length === 0}
            <p class="empty">No database connections configured. Add a connection to enable database verification in workflows.</p>
          {/if}

          <!-- DB Discovery (per-connection, schema → table lazy) -->
          {#if cfg.database.connections && cfg.database.connections.length > 0}
            <div class="discovery-section">
              <div style="display:flex;gap:8px;align-items:center;flex-wrap:wrap">
                <button class="btn-secondary"
                  disabled={discovering['db']}
                  on:click={async () => {
                    discovering = { ...discovering, db: true };
                    discoverErrors = { ...discoverErrors, db: '' };
                    discoveryResults = { ...discoveryResults, database_summary: null, database: null };
                    try {
                      await UpdateConfig(cfg);
                      for (const conn of cfg.database.connections) {
                        if (!conn.name) continue;
                        discovering = { ...discovering, ['dbconn_' + conn.name]: true };
                        try {
                          await DiscoverDatabaseSchemas(conn.name);
                        } catch (e) {
                          discoverErrors = { ...discoverErrors, ['dbconn_' + conn.name]: String(e) };
                        }
                        discovering = { ...discovering, ['dbconn_' + conn.name]: false };
                      }
                      const snap = await GetDiscoverySnapshot();
                      if (snap?.database) discoveryResults = { ...discoveryResults, database: snap.database };
                      if (!snap?.database?.connections?.length) {
                        discoverErrors = { ...discoverErrors, db: 'No schemas discovered' };
                      }
                    } catch (e) {
                      discoverErrors = { ...discoverErrors, db: String(e) || 'Unknown error' };
                    }
                    discovering = { ...discovering, db: false };
                  }}>
                  {discovering['db'] ? 'Discovering Schemas...' : '🔍 Discover Schemas (all connections)'}
                </button>
                <span style="font-size:11px;color:#64748b">Discovers schema names & table counts · cached locally</span>
              </div>
              {#if discoverErrors.db}
                <span class="test-fail">❌ {discoverErrors.db}</span>
              {/if}
              <!-- Show per-connection discovery errors (even for connections not in results) -->
              {#each (cfg.database.connections || []) as cfgConn}
                {#if discoverErrors['dbconn_' + cfgConn.name]}
                  <div style="margin:4px 0"><span class="test-fail">❌ {cfgConn.name}: {discoverErrors['dbconn_' + cfgConn.name]}</span></div>
                {/if}
              {/each}
              {#if discoveryResults.database}
                {#each (discoveryResults.database.connections || []) as conn}
                  <details class="discovery-details" open>
                    <summary>
                      <strong>{conn.name}</strong> ({conn.driver})
                      {#if conn.schemas?.length}
                        — {conn.schemas.length} schema{conn.schemas.length > 1 ? 's' : ''}
                      {:else if conn.tables?.length}
                        — {conn.tables.length} table{conn.tables.length > 1 ? 's' : ''} (flat)
                      {:else}
                        — no data yet
                      {/if}
                    </summary>
                    {#if discoverErrors['dbconn_' + conn.name]}
                      <span class="test-fail" style="margin-left:12px">❌ {discoverErrors['dbconn_' + conn.name]}</span>
                    {/if}
                    {#if conn.schemas?.length > 0}
                      {#each conn.schemas as schema}
                        <details class="disc-schema">
                          <summary class="disc-schema-header">
                            <span>📁 {schema.name}</span>
                            <span class="disc-schema-badge">{schema.table_count ?? 0} tables</span>
                            {#if !(schema.tables?.length > 0)}
                              <button class="btn-mini"
                                disabled={discovering['dbtbl_' + conn.name + '_' + schema.name]}
                                on:click|stopPropagation={async () => {
                                  const key = 'dbtbl_' + conn.name + '_' + schema.name;
                                  discovering = { ...discovering, [key]: true };
                                  discoverErrors = { ...discoverErrors, [key]: '' };
                                  try {
                                    await DiscoverDatabaseTables(conn.name, schema.name);
                                    const snap = await GetDiscoverySnapshot();
                                    if (snap?.database) discoveryResults = { ...discoveryResults, database: snap.database };
                                  } catch (e) {
                                    discoverErrors = { ...discoverErrors, [key]: String(e) };
                                  }
                                  discovering = { ...discovering, [key]: false };
                                }}>
                                {discovering['dbtbl_' + conn.name + '_' + schema.name] ? '⏳' : '📋 Load Tables'}
                              </button>
                            {/if}
                          </summary>
                          {#if discoverErrors['dbtbl_' + conn.name + '_' + schema.name]}
                            <span class="test-fail" style="margin-left:24px;font-size:11px">❌ {discoverErrors['dbtbl_' + conn.name + '_' + schema.name]}</span>
                          {/if}
                          {#if schema.tables?.length > 0}
                            <div class="disc-table-list">
                              {#each schema.tables as tbl}
                                <details class="disc-tbl">
                                  <summary>📋 {tbl.name} <span class="disc-col-count">({tbl.columns?.length ?? 0} cols)</span></summary>
                                  {#if tbl.columns?.length > 0}
                                    <div class="disc-col-grid">
                                      {#each tbl.columns as col}
                                        <span class="disc-col">{col.is_pk ? '🔑 ' : ''}{col.name} <em>({col.data_type})</em>{col.nullable === 'YES' ? ' NULL' : ''}</span>
                                      {/each}
                                    </div>
                                  {/if}
                                </details>
                              {/each}
                            </div>
                          {:else if !discovering['dbtbl_' + conn.name + '_' + schema.name]}
                            <p class="disc-hint">Click "Load Tables" to fetch tables & columns for this schema</p>
                          {/if}
                        </details>
                      {/each}
                    {:else if conn.tables?.length > 0}
                      <!-- Flat tables (SQLite or legacy) -->
                      {#each conn.tables.slice(0, 30) as tbl}
                        <div class="disc-table">📋 {tbl.name} ({tbl.columns?.length ?? 0} columns)</div>
                      {/each}
                      {#if conn.tables.length > 30}
                        <div class="disc-table">... and {conn.tables.length - 30} more</div>
                      {/if}
                    {/if}
                  </details>
                {/each}
              {/if}
            </div>
          {/if}
        </div>
      {/if}

      <!-- Service Targets -->
      {#if activeTab === 'targets'}
        <div class="section">
          <h3>Service Targets</h3>
          <p class="hint">EnvManager and APIProbe agents use these targets for health checks and API testing.</p>
          <button class="btn-primary" style="margin-bottom:12px" on:click={() => { if (cfg) cfg.targets.services = [...(cfg.targets.services || []), { name: '', base_url: '', health_path: '/health' }]; }}>
            + Add Service
          </button>
          {#each (cfg.targets.services || []) as svc, i}
            <div class="env-card">
              <div class="env-header">
                <strong>{svc.name || '(unnamed)'}</strong>
                <button class="btn-danger" on:click={() => { if (cfg) cfg.targets.services = cfg.targets.services.filter((_, idx) => idx !== i); }}>Remove</button>
              </div>
              <div class="form-grid">
                <label>
                  Name
                  <input bind:value={svc.name} placeholder="user-service" />
                </label>
                <label>
                  Base URL
                  <input bind:value={svc.base_url} placeholder="http://localhost:8080" />
                </label>
                <label>
                  Health Path
                  <input bind:value={svc.health_path} placeholder="/health" />
                </label>
              </div>
            </div>
          {/each}
          {#if !cfg.targets.services || cfg.targets.services.length === 0}
            <p class="empty">No service targets configured.</p>
          {/if}
        </div>
      {/if}

      <!-- Storage Settings -->
      {#if activeTab === 'storage'}
        <div class="section">
          <h3>Local File Storage</h3>
          <p style="color:#94a3b8;font-size:0.85rem;margin-bottom:12px">
            SquadLogic stores workflows, skills, payloads, and run history locally.
          </p>
          <div class="form-grid">
            <label>
              Storage Path
              <div class="browse-row">
                <input value={cfg.data_dir} disabled />
                <button class="btn-secondary" on:click={handlePickDataDir}>Browse...</button>
              </div>
            </label>
          </div>
          {#if storageInfo && !storageInfo.error}
            <div class="storage-stats" style="margin-top:16px;display:grid;grid-template-columns:repeat(3,1fr);gap:12px">
              {#each ['workflows','skills','payloads','runs','exports'] as sub}
                <div class="stat-card" style="background:#1e293b;border-radius:8px;padding:12px;text-align:center">
                  <div style="font-size:1.5rem;font-weight:700;color:#60a5fa">{storageInfo[sub + '_count'] ?? 0}</div>
                  <div style="font-size:0.8rem;color:#94a3b8;text-transform:capitalize">{sub}</div>
                </div>
              {/each}
              <div class="stat-card" style="background:#1e293b;border-radius:8px;padding:12px;text-align:center">
                <div style="font-size:1.5rem;font-weight:700;color:#60a5fa">{(storageInfo.total_size_mb ?? 0).toFixed(2)}</div>
                <div style="font-size:0.8rem;color:#94a3b8">Total MB</div>
              </div>
            </div>
          {/if}
        </div>
      {/if}

      <!-- Notifications -->
      {#if activeTab === 'notifications'}
        <div class="section">
          <h3>Webhook Notifications</h3>
          <p class="hint">Get notified when investigations and workflows complete. Supports Slack, Microsoft Teams, or any generic webhook endpoint.</p>
          <div class="form-grid">
            <label>
              Enable Notifications
              <select bind:value={cfg.notifications.enabled}>
                <option value={true}>Enabled</option>
                <option value={false}>Disabled</option>
              </select>
            </label>
            <label>
              Webhook Type
              <select bind:value={cfg.notifications.webhook_type}>
                <option value="slack">Slack</option>
                <option value="teams">Microsoft Teams</option>
                <option value="generic">Generic (JSON POST)</option>
              </select>
            </label>
            <label style="grid-column:1/-1">
              Webhook URL
              <input bind:value={cfg.notifications.webhook_url} placeholder="https://hooks.slack.com/services/..." />
            </label>
          </div>
          <div style="margin-top:16px;padding:12px;background:#1e293b;border-radius:8px;font-size:13px;color:#94a3b8">
            <strong style="color:#f1f5f9">Events that trigger notifications:</strong>
            <ul style="margin:8px 0 0 16px;padding:0">
              <li>Investigation completed (success)</li>
              <li>Investigation failed</li>
              <li>Workflow completed</li>
              <li>Workflow failed</li>
            </ul>
          </div>
        </div>
      {/if}

    </div>
  {:else}
    <p class="loading">Loading settings...</p>
  {/if}
</div>

<style>
  .panel { height: 100%; display: flex; flex-direction: column; }
  .panel-header {
    display: flex; justify-content: space-between; align-items: center;
    padding: 16px 20px; border-bottom: 1px solid #1e293b;
  }
  .panel-header h2 { margin: 0; font-size: 18px; color: #f1f5f9; }
  .header-actions { display: flex; align-items: center; gap: 12px; }
  .saved-badge { font-size: 12px; color: #4ade80; background: #14532d; padding: 4px 10px; border-radius: 4px; }
  .error-badge { font-size: 12px; color: #f87171; background: #7f1d1d; padding: 4px 10px; border-radius: 4px; max-width: 300px; overflow: hidden; text-overflow: ellipsis; }
  .tabs {
    display: flex; border-bottom: 1px solid #1e293b; padding: 0 16px;
  }
  .tab {
    padding: 10px 16px; border: none; background: transparent; color: #94a3b8;
    font-size: 13px; cursor: pointer; border-bottom: 2px solid transparent;
  }
  .tab:hover { color: #e2e8f0; }
  .tab.active { color: #60a5fa; border-bottom-color: #3b82f6; }
  .tab-content { flex: 1; overflow-y: auto; padding: 20px; }
  .section h3 { margin: 0 0 4px; font-size: 16px; color: #f1f5f9; }
  .section h4 { margin: 20px 0 8px; font-size: 14px; color: #94a3b8; border-top: 1px solid #1e293b; padding-top: 16px; }
  .hint { font-size: 13px; color: #64748b; margin: 0 0 16px; }
  .form-grid { display: grid; grid-template-columns: repeat(auto-fill, minmax(280px, 1fr)); gap: 14px; }
  .form-grid label { display: flex; flex-direction: column; gap: 4px; font-size: 12px; color: #94a3b8; }
  input, select {
    background: #0f172a; border: 1px solid #334155; border-radius: 6px;
    padding: 8px 12px; color: #e2e8f0; font-size: 13px;
  }
  input:focus, select:focus { outline: none; border-color: #3b82f6; }
  input:disabled { color: #64748b; }
  select[multiple] { min-height: 80px; }
  .toggle-label {
    display: flex; align-items: center; gap: 8px; font-size: 13px; color: #94a3b8;
    cursor: pointer;
  }
  .toggle-label input[type="checkbox"] { width: 16px; height: 16px; accent-color: #3b82f6; }
  .key-section {
    margin-top: 20px; padding-top: 16px; border-top: 1px solid #1e293b;
  }
  .key-section h4 { margin: 0 0 4px; font-size: 14px; color: #f1f5f9; border: none; padding: 0; }
  .key-row { display: flex; gap: 10px; margin-top: 8px; }
  .key-row input { flex: 1; }
  .browse-row { display: flex; gap: 8px; }
  .browse-row input { flex: 1; }
  .btn-primary {
    background: #2563eb; color: white; border: none; border-radius: 6px;
    padding: 8px 16px; font-size: 13px; cursor: pointer; font-weight: 600;
    white-space: nowrap;
  }
  .btn-primary:hover { background: #1d4ed8; }
  .btn-secondary {
    background: #334155; color: #e2e8f0; border: none; border-radius: 6px;
    padding: 8px 12px; font-size: 13px; cursor: pointer;
  }
  .btn-secondary:hover { background: #475569; }
  .btn-secondary:disabled { opacity: 0.5; cursor: not-allowed; }
  .btn-danger {
    background: transparent; color: #f87171; border: 1px solid #7f1d1d;
    border-radius: 4px; padding: 4px 10px; font-size: 11px; cursor: pointer;
  }
  .btn-danger:hover { background: #7f1d1d; }
  .btn-link {
    background: transparent; border: none; color: #60a5fa; font-size: 11px;
    cursor: pointer; padding: 2px 0; text-decoration: underline;
  }
  .btn-link:hover { color: #93c5fd; }
  .agent-toggles { display: flex; flex-direction: column; gap: 8px; }
  .agent-toggle {
    display: flex; align-items: flex-start; gap: 10px; padding: 10px 12px;
    background: #1e293b; border-radius: 6px; cursor: pointer;
  }
  .agent-toggle input { margin-top: 2px; width: 16px; height: 16px; accent-color: #3b82f6; }
  .toggle-name { display: block; font-size: 14px; font-weight: 600; color: #e2e8f0; }
  .toggle-desc { display: block; font-size: 12px; color: #64748b; }
  .env-add { display: flex; gap: 10px; margin-bottom: 16px; }
  .env-add input { flex: 1; }
  .env-card {
    background: #1e293b; border-radius: 8px; padding: 14px; margin-bottom: 10px;
    border: 1px solid #334155; display: flex; flex-direction: column; gap: 10px;
  }
  .env-card label { display: flex; flex-direction: column; gap: 4px; font-size: 12px; color: #94a3b8; }
  .env-header { display: flex; justify-content: space-between; align-items: center; }
  .env-header strong { color: #e2e8f0; }
  .empty { color: #64748b; text-align: center; padding: 20px; }
  .loading { color: #64748b; text-align: center; padding: 40px; }

  .btn-danger-sm {
    background: transparent; color: #f87171; border: 1px solid #7f1d1d;
    border-radius: 4px; padding: 4px 12px; font-size: 12px; cursor: pointer;
    margin-left: auto;
  }
  .btn-danger-sm:hover { background: #7f1d1d; }

  /* Named LLM Profiles */
  .profile-list { display: flex; flex-direction: column; gap: 6px; margin-top: 8px; }
  .profile-row {
    display: flex; align-items: center; gap: 8px; background: #0f172a;
    border: 1px solid #1e293b; border-radius: 6px; padding: 8px 12px; flex-wrap: wrap;
  }
  .profile-name { font-weight: 600; color: #e2e8f0; font-size: 13px; }
  .profile-badge {
    background: #1e3a5f; color: #60a5fa; border-radius: 4px;
    padding: 2px 8px; font-size: 11px; font-weight: 500;
  }
  .profile-model { color: #64748b; font-size: 12px; }
  .profile-actions { margin-left: auto; display: flex; gap: 6px; }
  .btn-secondary-sm {
    background: transparent; color: #94a3b8; border: 1px solid #334155;
    border-radius: 4px; padding: 4px 12px; font-size: 12px; cursor: pointer;
  }
  .btn-secondary-sm:hover { background: #1e293b; color: #e2e8f0; }
  .profile-form {
    margin-top: 16px; background: #0f172a; border: 1px solid #1e293b;
    border-radius: 8px; padding: 16px;
  }
  .profile-form-actions { display: flex; gap: 8px; align-items: center; margin-top: 12px; flex-wrap: wrap; }
  .test-result {
    padding: 8px 12px; border-radius: 6px; font-size: 12px; margin-top: 10px;
    display: flex; align-items: center; gap: 10px;
  }
  .test-result.ok { background: #052e16; color: #4ade80; border: 1px solid #166534; }
  .test-result.fail { background: #2d0f0f; color: #f87171; border: 1px solid #7f1d1d; }
  .test-latency { color: #94a3b8; }
  .test-models { color: #60a5fa; }
  .req { color: #f87171; }

  /* Discovery */
  .discovery-section { margin-top: 16px; display: flex; flex-direction: column; gap: 10px; }
  .discovery-badge {
    background: #1e3a5f; color: #93c5fd; border-radius: 6px;
    padding: 4px 12px; font-size: 12px; font-weight: 500;
  }
  .discovery-details {
    width: 100%; margin-top: 8px; background: #0c1222; border: 1px solid #1e293b;
    border-radius: 8px; padding: 12px; font-size: 12px; color: #94a3b8;
  }
  .discovery-details summary { cursor: pointer; color: #60a5fa; font-weight: 500; margin-bottom: 8px; }
  .disc-table { margin-left: 16px; font-size: 11px; color: #64748b; }

  /* Schema/Table discovery UI */
  .disc-schema { margin: 4px 0 4px 12px; }
  .disc-schema > summary { cursor: pointer; }
  .disc-schema-header { display: flex; align-items: center; gap: 8px; font-size: 12px; color: #e2e8f0; padding: 4px 0; }
  .disc-schema-badge { background: #1e3a5f; color: #fbbf24; border-radius: 4px; padding: 1px 8px; font-size: 10px; font-weight: 500; }
  .btn-mini {
    background: #1e293b; color: #60a5fa; border: 1px solid #334155;
    border-radius: 4px; padding: 2px 8px; font-size: 10px; cursor: pointer;
    font-weight: 500; white-space: nowrap;
  }
  .btn-mini:hover { background: #334155; color: #93c5fd; }
  .btn-mini:disabled { opacity: 0.5; cursor: wait; }
  .disc-hint { margin: 4px 0 4px 24px; font-size: 11px; color: #475569; font-style: italic; }
  .disc-table-list { margin-left: 16px; }
  .disc-tbl { margin: 2px 0; }
  .disc-tbl > summary { cursor: pointer; font-size: 11px; color: #94a3b8; padding: 2px 0; }
  .disc-tbl > summary:hover { color: #e2e8f0; }
  .disc-col-count { color: #64748b; font-size: 10px; }
  .disc-col-grid { display: flex; flex-wrap: wrap; gap: 4px 12px; margin: 4px 0 4px 20px; }
  .disc-col { font-size: 10px; color: #64748b; }
  .disc-col em { color: #475569; font-style: normal; }

  /* Test Connection */
  .btn-test {
    background: #1e3a5f; color: #93c5fd; border: 1px solid #2563eb;
    border-radius: 6px; padding: 6px 14px; font-size: 12px; cursor: pointer;
    font-weight: 500; white-space: nowrap;
  }
  .btn-test:hover { background: #1e40af; }
  .btn-test:disabled { opacity: 0.5; cursor: not-allowed; }
  .test-ok { font-size: 12px; color: #4ade80; }
  .test-fail { font-size: 12px; color: #f87171; max-width: 400px; word-break: break-word; }
</style>
