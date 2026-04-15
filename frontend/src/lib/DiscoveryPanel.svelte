<script lang="ts">
  import { onMount } from 'svelte';
  import { ListDiscoveries, GetDiscovery, SaveDiscovery, DeleteDiscovery, RunUIDiscovery, RunAPIDiscovery, GenerateLifecycleSuites, SaveTestSuite, ListSSOSessions, DeleteSSOSession, ClearAllSSOSessions } from '../../wailsjs/go/main/App';
  import type { Discovery, DiscoveryVersion, DiscoveredPage, DiscoveredElement, DiscoveredEndpoint, TestCase } from '../types';

  // ── State ──
  type View = 'list' | 'new_ui' | 'new_api' | 'detail' | 'ui_pages' | 'ui_elements' | 'api_endpoints';
  let view: View = 'list';
  let error = '';
  let loading = false;

  // List
  let discoveries: any[] = [];
  let filterType: 'all' | 'ui' | 'api' = 'all';

  // Detail
  let currentDiscovery: Discovery | null = null;
  let selectedVersion: DiscoveryVersion | null = null;
  let selectedPage: DiscoveredPage | null = null;
  let selectedEndpoint: DiscoveredEndpoint | null = null;
  let selectedTestCase: TestCase | null = null;

  // New UI Discovery wizard
  let uiWizardStep: 'url' | 'crawling' | 'select_pages' | 'discovering' | 'review' = 'url';
  let uiBaseURL = '';
  let uiDiscName = '';
  let uiMaxPages = 30;
  let crawledPages: DiscoveredPage[] = [];
  let discoveredPages: DiscoveredPage[] = [];
  let generatedUITests: TestCase[] = [];

  // Source type: web app or Confluence wiki
  type SourceType = 'webapp' | 'confluence';
  let sourceType: SourceType = 'webapp';
  let confluenceSpaceKey = '';

  // Auth for UI Discovery
  type AuthStrategy = 'none' | 'sso_form' | 'cookie' | 'bearer' | 'basic';
  let authStrategy: AuthStrategy = 'none';
  let authLoginURL = '';
  let authUsernameField = '';
  let authPasswordField = '';
  let authSubmitButton = '';
  let authUsername = '';
  let authPassword = '';
  let authPostLoginWait = '';
  let authCookieName = '';
  let authCookieValue = '';
  let authCookieDomain = '';
  let authBearerToken = '';
  let authShowBrowser = false;

  // SSO session management
  let ssoSessions: any[] = [];
  let loadingSessions = false;

  // Screenshot preview
  let previewScreenshot = '';

  // New API Discovery
  let apiSpecURL = '';
  let apiSpecJSON = '';
  let apiDiscName = '';
  let apiInputMode: 'url' | 'paste' = 'url';
  let discoveredEndpoints: DiscoveredEndpoint[] = [];
  let apiBaseURL = '';
  let apiTitle = '';
  let generatedAPITests: TestCase[] = [];
  let apiStep: 'input' | 'discovering' | 'review' = 'input';
  let generatingLifecycle = false;
  let lifecycleResult: any = null;
  let generatingUISuite = false;
  let uiSuiteResult: any = null;

  $: filteredDiscoveries = filterType === 'all'
    ? discoveries
    : discoveries.filter(d => d.type === filterType);

  // Pagination
  let discPage = 1; const discPageSize = 20;
  $: discTotalPages = Math.max(1, Math.ceil(filteredDiscoveries.length / discPageSize));
  $: paginatedDiscoveries = filteredDiscoveries.slice((discPage - 1) * discPageSize, discPage * discPageSize);
  $: filterType, discPage = 1;

  // ── Data Loading ──
  async function loadAll() {
    const [discResult, sessResult] = await Promise.all([
      ListDiscoveries().catch(() => []),
      ListSSOSessions().catch(() => []),
    ]);
    discoveries = discResult || [];
    ssoSessions = sessResult || [];
  }

  async function loadSSOSessions() {
    try { ssoSessions = (await ListSSOSessions()) || []; } catch { ssoSessions = []; }
  }

  async function clearSession(domain: string) {
    try { await DeleteSSOSession(domain); await loadSSOSessions(); } catch (e: any) { error = String(e); }
  }

  async function clearAllSessions() {
    if (!confirm('Clear all saved SSO sessions?')) return;
    try { await ClearAllSSOSessions(); await loadSSOSessions(); } catch (e: any) { error = String(e); }
  }

  async function openDetail(id: string) {
    try {
      const disc = await GetDiscovery(id);
      if (disc) {
        currentDiscovery = disc as any;
        selectedVersion = currentDiscovery!.versions?.length > 0
          ? currentDiscovery!.versions[currentDiscovery!.versions.length - 1] : null;
        selectedPage = null; selectedEndpoint = null; selectedTestCase = null;
        view = 'detail';
      }
    } catch (e: any) { error = String(e); }
  }

  async function handleDelete(id: string) {
    if (!confirm('Delete this discovery and all its versions?')) return;
    try { await DeleteDiscovery(id); await loadAll(); } catch (e: any) { error = String(e); }
  }

  function backToList() {
    view = 'list'; currentDiscovery = null; selectedVersion = null;
    selectedPage = null; selectedEndpoint = null;
    loadAll();
  }

  // ── UI DISCOVERY WIZARD ──
  function getAuthParams(): Record<string, any> {
    if (authStrategy === 'none') return {};
    const p: Record<string, any> = { auth_strategy: authStrategy };
    if (authStrategy === 'sso_form') {
      if (authLoginURL) p.login_url = authLoginURL;
      if (authUsernameField) p.username_field = authUsernameField;
      if (authPasswordField) p.password_field = authPasswordField;
      if (authSubmitButton) p.submit_button = authSubmitButton;
      if (authUsername) p.username = authUsername;
      if (authPassword) p.password = authPassword;
      if (authPostLoginWait) p.post_login_wait = authPostLoginWait;
      if (authShowBrowser) p.show_browser = true;
    } else if (authStrategy === 'cookie') {
      p.cookie_name = authCookieName;
      p.cookie_value = authCookieValue;
      if (authCookieDomain) p.cookie_domain = authCookieDomain;
    } else if (authStrategy === 'bearer') {
      p.bearer_token = authBearerToken;
    } else if (authStrategy === 'basic') {
      p.username = authUsername;
      p.password = authPassword;
    }
    return p;
  }
  
  function startUIDiscovery() {
    uiBaseURL = ''; uiDiscName = ''; uiMaxPages = 30;
    crawledPages = []; discoveredPages = []; generatedUITests = [];
    sourceType = 'webapp'; confluenceSpaceKey = '';
    authStrategy = 'none'; authLoginURL = ''; authUsernameField = '';
    authPasswordField = ''; authSubmitButton = ''; authUsername = '';
    authPassword = ''; authPostLoginWait = ''; authCookieName = '';
    authCookieValue = ''; authCookieDomain = ''; authBearerToken = '';
    authShowBrowser = false;
    uiWizardStep = 'url'; view = 'new_ui';
  }

  async function runUICrawl() {
    if (!uiBaseURL.trim()) { error = 'Base URL is required'; return; }
    if (authStrategy === 'sso_form' && (!authUsername || !authPassword)) { error = 'Username and password are required for SSO login'; return; }
    if (sourceType === 'confluence' && !confluenceSpaceKey.trim()) { error = 'Confluence space key is required'; return; }
    error = ''; loading = true; uiWizardStep = 'crawling';
    try {
      const action = sourceType === 'confluence' ? 'crawl_confluence' : 'crawl';
      const params: Record<string, any> = { url: uiBaseURL.trim(), max_pages: uiMaxPages, ...getAuthParams() };
      if (sourceType === 'confluence') {
        params.space_key = confluenceSpaceKey.trim();
      }
      const result = await RunUIDiscovery(action, params);
      crawledPages = ((result as any)?.pages || []).map((p: any) => ({ ...p, selected: false }));
      uiWizardStep = 'select_pages';
    } catch (e: any) { error = String(e); uiWizardStep = 'url'; }
    loading = false;
  }

  function togglePageSelection(i: number) {
    crawledPages[i].selected = !crawledPages[i].selected;
    crawledPages = crawledPages;
  }

  function selectAllPages() {
    crawledPages = crawledPages.map(p => ({ ...p, selected: true }));
  }

  function deselectAllPages() {
    crawledPages = crawledPages.map(p => ({ ...p, selected: false }));
  }

  async function runElementDiscovery() {
    const selected = crawledPages.filter(p => p.selected);
    if (selected.length === 0) { error = 'Select at least one page'; return; }
    error = ''; loading = true; uiWizardStep = 'discovering';
    discoveredPages = [];

    const urls = selected.map(p => p.url);
    try {
      const result = await RunUIDiscovery('discover_elements', { urls, ...getAuthParams() });
      const pages = (result as any)?.pages || [];
      if (pages.length > 0) {
        // Batch result — match pages back to selected
        for (let i = 0; i < selected.length; i++) {
          const rp = pages[i] || {};
          discoveredPages = [...discoveredPages, {
            ...selected[i],
            elements: rp.elements || [],
            title: rp.title || selected[i].title,
          }];
        }
      } else {
        // Single-page fallback result
        discoveredPages = [{
          ...selected[0],
          elements: (result as any)?.elements || [],
          title: (result as any)?.title || selected[0].title,
        }];
      }
    } catch {
      // Fallback: mark all as empty
      for (const page of selected) {
        discoveredPages = [...discoveredPages, { ...page, elements: [] }];
      }
    }

    // Generate test cases
    try {
      const testResult = await RunUIDiscovery('generate_tests', {
        base_url: uiBaseURL,
        pages: discoveredPages.map(p => ({
          url: p.url, title: p.title, path: p.path, elements: p.elements,
        })),
      });
      generatedUITests = (testResult as any)?.test_cases || [];
    } catch { generatedUITests = []; }

    loading = false;
    uiWizardStep = 'review';
  }

  async function saveUIDiscovery() {
    const name = uiDiscName.trim() || `UI Discovery - ${new URL(uiBaseURL).hostname}`;
    const authConfig = authStrategy !== 'none' ? getAuthParams() : undefined;
    const disc: any = {
      name, type: 'ui', base_url: uiBaseURL,
      auth: authConfig ? { strategy: authStrategy, ...authConfig } : undefined,
      description: `UI discovery of ${uiBaseURL} — ${discoveredPages.length} pages, ${discoveredPages.reduce((s, p) => s + (p.elements?.length || 0), 0)} elements`,
      versions: [{
        id: crypto.randomUUID(), version: 1,
        label: 'Initial discovery', created_at: new Date().toISOString(),
        pages: discoveredPages, test_cases: generatedUITests,
      }],
    };
    error = '';
    try {
      await SaveDiscovery(JSON.stringify(disc));
      backToList();
    } catch (e: any) { error = String(e); }
  }

  async function generateUITestSuite() {
    if (generatedUITests.length === 0) {
      alert('No test cases generated. Run UI discovery first.');
      return;
    }
    generatingUISuite = true;
    uiSuiteResult = null;
    try {
      const hostname = new URL(uiBaseURL).hostname;
      const suiteName = uiDiscName.trim() || `UI Tests - ${hostname}`;
      const suite = {
        name: suiteName,
        description: `UI test suite for ${uiBaseURL} — ${generatedUITests.length} test cases from ${discoveredPages.length} pages`,
        category: 'ui',
        source: 'ui_discovery',
        base_url: uiBaseURL,
        status: 'ready',
        cases: generatedUITests.map((tc, i) => ({
          id: crypto.randomUUID(),
          title: tc.title || `UI Test ${i + 1}`,
          category: tc.category || 'ui',
          tags: tc.tags || ['ui'],
          status: 'draft',
          steps: (tc.steps || []).map((s, j) => ({
            order: j + 1,
            action: s.action || '',
            expected: s.expected || '',
            agent_name: s.agent_name || 'UIAgent',
            status: 'pending',
            method: s.method || '',
            url: s.url || '',
          })),
        })),
      };
      const res = await SaveTestSuite(JSON.stringify(suite));
      uiSuiteResult = { name: res.name || suiteName, case_count: suite.cases.length };
    } catch (e) {
      alert('Failed to create test suite: ' + (e?.message || e));
    }
    generatingUISuite = false;
  }

  // ── API DISCOVERY ──
  function startAPIDiscovery() {
    apiSpecURL = ''; apiSpecJSON = ''; apiDiscName = '';
    apiInputMode = 'url'; discoveredEndpoints = []; apiBaseURL = '';
    apiTitle = ''; generatedAPITests = []; apiStep = 'input';
    view = 'new_api';
  }

  async function runAPIDiscover() {
    if (apiInputMode === 'url' && !apiSpecURL.trim()) { error = 'Spec URL is required'; return; }
    if (apiInputMode === 'paste' && !apiSpecJSON.trim()) { error = 'Spec JSON is required'; return; }
    error = ''; loading = true; apiStep = 'discovering';
    try {
      const params: any = {};
      if (apiInputMode === 'url') params.spec_url = apiSpecURL.trim();
      else params.spec_json = apiSpecJSON.trim();
      const result = await RunAPIDiscovery('discover', params) as any;
      discoveredEndpoints = result?.endpoints || [];
      apiBaseURL = result?.base_url || apiSpecURL;
      apiTitle = result?.title || '';
      // Generate tests
      const testResult = await RunAPIDiscovery('generate_tests', {
        endpoints: discoveredEndpoints, base_url: apiBaseURL,
      }) as any;
      generatedAPITests = testResult?.test_cases || [];
      apiStep = 'review';
    } catch (e: any) { error = String(e); apiStep = 'input'; }
    loading = false;
  }

  async function saveAPIDiscovery() {
    const name = apiDiscName.trim() || apiTitle || `API Discovery - ${apiBaseURL}`;
    const disc: any = {
      name, type: 'api', base_url: apiBaseURL,
      description: `API discovery — ${discoveredEndpoints.length} endpoints from ${apiTitle || apiSpecURL}`,
      versions: [{
        id: crypto.randomUUID(), version: 1,
        label: 'Initial discovery', created_at: new Date().toISOString(),
        endpoints: discoveredEndpoints, test_cases: generatedAPITests,
      }],
    };
    error = '';
    try {
      await SaveDiscovery(JSON.stringify(disc));
      backToList();
    } catch (e: any) { error = String(e); }
  }

  async function generateLifecycleSuites() {
    generatingLifecycle = true;
    lifecycleResult = null;
    try {
      const specInput = apiInputMode === 'url' ? apiSpecURL.trim() : '';
      const specJSON = apiInputMode === 'paste' ? apiSpecJSON.trim() : '';
      const res = await GenerateLifecycleSuites(specInput, specJSON);
      lifecycleResult = res;
    } catch (e: any) {
      error = 'Lifecycle generation failed: ' + String(e);
    }
    generatingLifecycle = false;
  }

  // ── Version management ──
  async function cleanVersionData() {
    if (!currentDiscovery || !selectedVersion) return;
    if (!confirm('Clear all data in this version? This cannot be undone.')) return;
    selectedVersion.pages = [];
    selectedVersion.endpoints = [];
    selectedVersion.test_cases = [];
    // Save back
    try {
      await SaveDiscovery(JSON.stringify(currentDiscovery));
      await openDetail(currentDiscovery.id);
    } catch (e: any) { error = String(e); }
  }

  async function deleteVersion() {
    if (!currentDiscovery || !selectedVersion) return;
    if (!confirm('Delete this version?')) return;
    currentDiscovery.versions = currentDiscovery.versions.filter(v => v.id !== selectedVersion!.id);
    try {
      await SaveDiscovery(JSON.stringify(currentDiscovery));
      await openDetail(currentDiscovery.id);
    } catch (e: any) { error = String(e); }
  }

  async function rerunDiscovery() {
    if (!currentDiscovery) return;
    if (currentDiscovery.type === 'ui') {
      uiBaseURL = currentDiscovery.base_url;
      uiDiscName = currentDiscovery.name;
      startUIDiscovery();
      uiDiscName = currentDiscovery.name;
      uiBaseURL = currentDiscovery.base_url;
    } else {
      apiSpecURL = currentDiscovery.base_url;
      apiDiscName = currentDiscovery.name;
      startAPIDiscovery();
      apiDiscName = currentDiscovery.name;
      apiSpecURL = currentDiscovery.base_url;
    }
  }

  // ── Helpers ──
  function setFilter(val: string) { filterType = val as any; }

  function fmtDate(iso: string): string {
    if (!iso) return '—';
    try { return new Date(iso).toLocaleString(undefined, { month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit' }); } catch { return iso; }
  }

  function methodColor(m: string): string {
    const colors: Record<string, string> = {
      GET: '#22c55e', POST: '#3b82f6', PUT: '#f59e0b', PATCH: '#a855f7', DELETE: '#ef4444', HEAD: '#64748b', OPTIONS: '#64748b',
    };
    return colors[m] || '#94a3b8';
  }

  const TAG_ICONS: Record<string, string> = { input: '⊡', button: '◉', a: '🔗', form: '📋', select: '▤', textarea: '≡' };

  onMount(loadAll);
</script>

<div class="disc-panel">
  <!-- ═══ HEADER ═══ -->
  <div class="disc-header">
    {#if view === 'list'}
      <h2>Discovery</h2>
      <div class="header-actions">
        <button class="btn-accent" on:click={startUIDiscovery}>🌐 New UI Discovery</button>
        <button class="btn-secondary" on:click={startAPIDiscovery}>📡 New API Discovery</button>
      </div>
    {:else}
      <button class="btn-ghost" on:click={backToList}>← Back</button>
      <h2>
        {#if view === 'new_ui'}UI Discovery
        {:else if view === 'new_api'}API Discovery
        {:else if view === 'detail'}{currentDiscovery?.name || 'Discovery Detail'}
        {/if}
      </h2>
      <div style="flex:1"></div>
    {/if}
  </div>

  {#if error}
    <div class="error-bar">
      <span>{error}</span>
      <button class="error-dismiss" on:click={() => error = ''}>✕</button>
    </div>
  {/if}

  <!-- ═══ LIST VIEW ═══ -->
  {#if view === 'list'}
    <div class="disc-body">
      <div class="filter-bar">
        <div class="cat-pills">
          {#each [['all','All'],['ui','🌐 UI'],['api','📡 API']] as [val, label]}
            <button class="cat-pill" class:active={filterType === val} on:click={() => setFilter(val)}>{label}</button>
          {/each}
        </div>
      </div>

      {#if filteredDiscoveries.length === 0}
        <div class="empty-state">
          <div class="empty-icon">{filterType === 'ui' ? '🌐' : filterType === 'api' ? '📡' : '⟐'}</div>
          <h3>No discoveries yet</h3>
          <p>Discover UI pages or API endpoints to auto-generate test cases</p>
          <div style="display:flex;gap:8px;margin-top:12px">
            <button class="btn-accent" on:click={startUIDiscovery}>🌐 UI Discovery</button>
            <button class="btn-secondary" on:click={startAPIDiscovery}>📡 API Discovery</button>
          </div>
        </div>
      {:else}
        <div class="disc-grid">
          {#each paginatedDiscoveries as disc}
            <div class="disc-card">
              <div class="disc-card-top">
                <span class="disc-type-badge" class:ui={disc.type === 'ui'} class:api={disc.type === 'api'}>
                  {disc.type === 'ui' ? '🌐 UI' : '📡 API'}
                </span>
                <span class="disc-versions">{disc.version_count || 0} version{disc.version_count !== 1 ? 's' : ''}</span>
              </div>
              <h4 class="disc-card-title">{disc.name}</h4>
              <p class="disc-card-desc">{disc.base_url}</p>
              <div class="disc-card-meta">
                <span>Created {fmtDate(disc.created_at)}</span>
                <span>Updated {fmtDate(disc.updated_at)}</span>
              </div>
              <div class="disc-card-actions">
                <button class="btn-run" on:click={() => openDetail(disc.id)}>View</button>
                <button class="btn-ghost-sm btn-danger" on:click={() => handleDelete(disc.id)}>✕ Delete</button>
              </div>
            </div>
          {/each}
        </div>
        {#if filteredDiscoveries.length > discPageSize}
          <div class="pagination">
            <button class="page-btn" disabled={discPage <= 1} on:click={() => discPage--}>← Prev</button>
            <span class="page-info">Page {discPage} of {discTotalPages} ({filteredDiscoveries.length} total)</span>
            <button class="page-btn" disabled={discPage >= discTotalPages} on:click={() => discPage++}>Next →</button>
          </div>
        {/if}
      {/if}
    </div>

  <!-- ═══ UI DISCOVERY WIZARD ═══ -->
  {:else if view === 'new_ui'}
    <div class="disc-body wizard">
      <!-- Step indicators -->
      <div class="wizard-steps">
        {#each [['url','Enter URL'],['crawling','Crawling'],['select_pages','Select Pages'],['discovering','Discovering'],['review','Review & Save']] as [step, label], i}
          <div class="wizard-step" class:active={uiWizardStep === step} class:done={['url','crawling','select_pages','discovering','review'].indexOf(uiWizardStep) > i}>
            <span class="step-dot">{i + 1}</span>
            <span class="step-label">{label}</span>
          </div>
          {#if i < 4}<div class="step-line"></div>{/if}
        {/each}
      </div>

      {#if uiWizardStep === 'url'}
        <div class="wizard-card">
          <h3>UI Discovery</h3>

          <!-- Source Type -->
          <div class="source-tabs">
            <button class="source-tab" class:active={sourceType === 'webapp'} on:click={() => { sourceType = 'webapp'; }}>
              🌐 Web Application
            </button>
            <button class="source-tab" class:active={sourceType === 'confluence'} on:click={() => { sourceType = 'confluence'; }}>
              📖 Confluence / Jira Wiki
            </button>
          </div>

          {#if sourceType === 'confluence'}
            <div class="source-hint">Discovers pages via Confluence REST API — requires Confluence configured in Settings → Integrations</div>
          {:else}
            <div class="source-hint">Crawls a web application by following links from the base URL</div>
          {/if}

          <div class="form-group">
            <!-- svelte-ignore a11y-label-has-associated-control -->
            <label>Discovery Name (optional)</label>
            <input type="text" bind:value={uiDiscName} placeholder="My App Discovery" />
          </div>
          <div class="form-group">
            <!-- svelte-ignore a11y-label-has-associated-control -->
            <label>{sourceType === 'confluence' ? 'Confluence Wiki URL *' : 'Base URL *'}</label>
            <input type="url" bind:value={uiBaseURL} placeholder={sourceType === 'confluence' ? 'https://company.atlassian.net/wiki' : 'https://example.com'} />
          </div>
          {#if sourceType === 'confluence'}
            <div class="form-group">
            <!-- svelte-ignore a11y-label-has-associated-control -->
              <label>Space Key *</label>
              <input type="text" bind:value={confluenceSpaceKey} placeholder="e.g. DEV, TEAM, PROJ" />
              <span class="field-hint">The Confluence space key from the URL: /wiki/spaces/<strong>SPACEKEY</strong>/...</span>
            </div>
          {/if}
          <div class="form-group">
            <!-- svelte-ignore a11y-label-has-associated-control -->
            <label>Max Pages</label>
            <input type="number" bind:value={uiMaxPages} min="1" max={sourceType === 'confluence' ? 500 : 200} />
          </div>

          <!-- Authentication (only for web app — Confluence uses API token from Settings) -->
          {#if sourceType === 'webapp'}
          <div class="auth-section">
            <div class="auth-header">
              <span class="auth-icon">🔐</span>
              <span class="auth-label">Authentication</span>
            </div>
            <div class="form-group">
            <!-- svelte-ignore a11y-label-has-associated-control -->
              <label>Auth Strategy</label>
              <select bind:value={authStrategy}>
                <option value="none">None (public site)</option>
                <option value="sso_form">SSO Form Login (Playwright)</option>
                <option value="cookie">Cookie Injection</option>
                <option value="bearer">Bearer Token</option>
                <option value="basic">Basic Auth</option>
              </select>
            </div>

            {#if authStrategy === 'sso_form'}
              <div class="auth-fields">
                <div class="auth-hint">Playwright will open a browser, fill SSO credentials, and crawl in the authenticated session.</div>
                {#if ssoSessions.length > 0}
                  <div class="sso-sessions-box">
                    <div class="sso-sessions-header">
                      <span>🔑 Saved Sessions ({ssoSessions.length})</span>
                      <button class="btn-link" on:click={clearAllSessions}>Clear All</button>
                    </div>
                    {#each ssoSessions as sess}
                      <div class="sso-session-row">
                        <span class="sso-domain">{sess.domain}</span>
                        <span class="sso-expiry">expires {new Date(sess.expires_at).toLocaleString()}</span>
                        <button class="btn-icon-sm" title="Remove" on:click={() => clearSession(sess.domain)}>✕</button>
                      </div>
                    {/each}
                    <div class="sso-sessions-note">Sessions are auto-used when the domain matches. Valid for 24 hours.</div>
                  </div>
                {/if}
                <div class="form-group">
            <!-- svelte-ignore a11y-label-has-associated-control -->
                  <label>Username *</label>
                  <input type="text" bind:value={authUsername} placeholder="user@company.com" />
                </div>
                <div class="form-group">
            <!-- svelte-ignore a11y-label-has-associated-control -->
                  <label>Password *</label>
                  <input type="password" bind:value={authPassword} placeholder="••••••••" />
                </div>
                <div class="form-group">
            <!-- svelte-ignore a11y-label-has-associated-control -->
                  <label>Login URL (leave blank to use Base URL)</label>
                  <input type="url" bind:value={authLoginURL} placeholder="https://sso.company.com/login" />
                </div>
                <div class="form-group checkbox-group">
                  <label><input type="checkbox" bind:checked={authShowBrowser} /> Show Browser (non-headless) — watch the login flow live</label>
                </div>
                <details class="advanced-toggle">
                  <summary>Advanced SSO Settings</summary>
                  <div class="form-group">
            <!-- svelte-ignore a11y-label-has-associated-control -->
                    <label>Username Field Selector</label>
                    <input type="text" bind:value={authUsernameField} placeholder='Auto-detect (input[type="email"], #username, etc.)' />
                  </div>
                  <div class="form-group">
            <!-- svelte-ignore a11y-label-has-associated-control -->
                    <label>Password Field Selector</label>
                    <input type="text" bind:value={authPasswordField} placeholder='Auto-detect (input[type="password"], etc.)' />
                  </div>
                  <div class="form-group">
            <!-- svelte-ignore a11y-label-has-associated-control -->
                    <label>Submit Button Selector</label>
                    <input type="text" bind:value={authSubmitButton} placeholder='Auto-detect (button[type="submit"], etc.)' />
                  </div>
                  <div class="form-group">
            <!-- svelte-ignore a11y-label-has-associated-control -->
                    <label>Post-Login Wait Selector</label>
                    <input type="text" bind:value={authPostLoginWait} placeholder="CSS selector to wait for after login" />
                  </div>
                </details>
              </div>
            {:else if authStrategy === 'cookie'}
              <div class="auth-fields">
                <div class="auth-hint">Inject a session cookie into all requests.</div>
                <div class="form-group">
            <!-- svelte-ignore a11y-label-has-associated-control -->
                  <label>Cookie Name *</label>
                  <input type="text" bind:value={authCookieName} placeholder="session_id" />
                </div>
                <div class="form-group">
            <!-- svelte-ignore a11y-label-has-associated-control -->
                  <label>Cookie Value *</label>
                  <input type="text" bind:value={authCookieValue} placeholder="abc123..." />
                </div>
                <div class="form-group">
            <!-- svelte-ignore a11y-label-has-associated-control -->
                  <label>Cookie Domain</label>
                  <input type="text" bind:value={authCookieDomain} placeholder=".example.com" />
                </div>
              </div>
            {:else if authStrategy === 'bearer'}
              <div class="auth-fields">
                <div class="auth-hint">Inject a Bearer token into Authorization header.</div>
                <div class="form-group">
            <!-- svelte-ignore a11y-label-has-associated-control -->
                  <label>Bearer Token *</label>
                  <textarea bind:value={authBearerToken} rows="3" placeholder="eyJhbG..."></textarea>
                </div>
              </div>
            {:else if authStrategy === 'basic'}
              <div class="auth-fields">
                <div class="auth-hint">HTTP Basic Authentication (username:password).</div>
                <div class="form-group">
            <!-- svelte-ignore a11y-label-has-associated-control -->
                  <label>Username *</label>
                  <input type="text" bind:value={authUsername} placeholder="admin" />
                </div>
                <div class="form-group">
            <!-- svelte-ignore a11y-label-has-associated-control -->
                  <label>Password *</label>
                  <input type="password" bind:value={authPassword} placeholder="••••••••" />
                </div>
              </div>
            {/if}
          </div>
          {/if}

          <button class="btn-accent btn-lg" on:click={runUICrawl}>
            {sourceType === 'confluence' ? '📖 Discover Pages' : '🔍 Start Crawl'}
          </button>
        </div>

      {:else if uiWizardStep === 'crawling'}
        <div class="wizard-card loading-card">
          <div class="spinner"></div>
          <h3>
            {#if sourceType === 'confluence'}
              Discovering Confluence pages…
            {:else if authStrategy === 'sso_form'}
              Logging in & crawling {uiBaseURL}…
            {:else}
              Crawling {uiBaseURL}…
            {/if}
          </h3>
          <p>
            {#if sourceType === 'confluence'}
              Listing pages in space '{confluenceSpaceKey}' via REST API
            {:else if authStrategy === 'sso_form'}
              Authenticating via SSO, then discovering pages
            {:else}
              Discovering pages and links
            {/if}
          </p>
        </div>

      {:else if uiWizardStep === 'select_pages'}
        <div class="wizard-card wide">
          <div class="card-header">
            <h3>Found {crawledPages.length} Pages</h3>
            <div class="card-header-actions">
              <button class="btn-ghost-sm" on:click={selectAllPages}>Select All</button>
              <button class="btn-ghost-sm" on:click={deselectAllPages}>Deselect All</button>
            </div>
          </div>
          <p>Select pages for deep element discovery</p>
          <div class="page-list">
            {#each crawledPages as page, i}
              <button class="page-item" class:selected={page.selected} on:click={() => togglePageSelection(i)}>
                <span class="page-check">{page.selected ? '☑' : '☐'}</span>
                {#if page.screenshot}
                  <!-- svelte-ignore a11y-click-events-have-key-events -->
                  <img
                    class="page-thumb"
                    src={page.screenshot}
                    alt={page.title || page.path}
                    on:click|stopPropagation={() => { previewScreenshot = page.screenshot; }}
                  />
                {/if}
                <div class="page-info">
                  <span class="page-path">{page.path || page.url}</span>
                  <span class="page-title">{page.title || '(no title)'}{#if page.elements?.length} · {page.elements.length} elements{/if}</span>
                </div>
                <span class="page-status" class:ok={page.status_code >= 200 && page.status_code < 300}>{page.status_code}</span>
              </button>
            {/each}
          </div>
          <div class="wizard-actions">
            <button class="btn-ghost" on:click={() => { uiWizardStep = 'url'; }}>← Back</button>
            <button class="btn-accent btn-lg" on:click={runElementDiscovery}>
              🔍 Discover Elements ({crawledPages.filter(p => p.selected).length} pages)
            </button>
          </div>
        </div>

      {:else if uiWizardStep === 'discovering'}
        <div class="wizard-card loading-card">
          <div class="spinner"></div>
          <h3>Discovering elements…</h3>
          <p>{discoveredPages.length} of {crawledPages.filter(p => p.selected).length} pages done</p>
        </div>

      {:else if uiWizardStep === 'review'}
        <div class="wizard-card wide">
          <h3>Discovery Complete</h3>
          <div class="review-stats">
            <div class="stat-box"><span class="stat-num">{discoveredPages.length}</span><span class="stat-label">Pages</span></div>
            <div class="stat-box"><span class="stat-num">{discoveredPages.reduce((s, p) => s + (p.elements?.length || 0), 0)}</span><span class="stat-label">Elements</span></div>
            <div class="stat-box"><span class="stat-num">{generatedUITests.length}</span><span class="stat-label">Test Cases</span></div>
          </div>

          <!-- Pages with elements -->
          <div class="review-section">
            <h4>Discovered Pages</h4>
            {#each discoveredPages as page}
              <div class="review-page">
                <div class="review-page-header">
                  <span class="page-path">{page.path}</span>
                  <span class="element-count">{page.elements?.length || 0} elements</span>
                </div>
                {#if page.elements && page.elements.length > 0}
                  <div class="element-chips">
                    {#each page.elements.slice(0, 10) as el}
                      <span class="element-chip">
                        <span class="el-tag">{TAG_ICONS[el.tag] || '⊡'} {el.tag}</span>
                        {el.id || el.name || el.text?.slice(0, 20) || el.selector}
                      </span>
                    {/each}
                    {#if (page.elements?.length || 0) > 10}
                      <span class="element-chip more">+{(page.elements?.length || 0) - 10} more</span>
                    {/if}
                  </div>
                {/if}
              </div>
            {/each}
          </div>

          <!-- Test cases summary -->
          {#if generatedUITests.length > 0}
            <div class="review-section">
              <h4>Generated Test Cases</h4>
              <div class="test-list-compact">
                {#each generatedUITests.slice(0, 15) as tc}
                  <div class="test-item-compact">
                    <span class="test-cat">{tc.category}</span>
                    <span class="test-title">{tc.title}</span>
                    <span class="test-steps">{tc.steps?.length || 0} steps</span>
                  </div>
                {/each}
                {#if generatedUITests.length > 15}
                  <div class="test-more">+{generatedUITests.length - 15} more test cases</div>
                {/if}
              </div>
            </div>
          {/if}

          <div class="form-group">
            <!-- svelte-ignore a11y-label-has-associated-control -->
            <label>Discovery Name</label>
            <input type="text" bind:value={uiDiscName} placeholder="My App Discovery" />
          </div>
          <div class="wizard-actions">
            <button class="btn-ghost" on:click={() => { uiWizardStep = 'select_pages'; }}>← Back</button>
            <button class="btn-accent btn-lg" on:click={generateUITestSuite} disabled={generatingUISuite || generatedUITests.length === 0}>
              {generatingUISuite ? '⟳ Generating...' : '🧪 Generate Test Suite'}
            </button>
            <button class="btn-accent btn-lg" on:click={saveUIDiscovery}>💾 Save Discovery</button>
          </div>

          {#if uiSuiteResult}
            <div class="lifecycle-result">
              <h4>✓ UI Test Suite Created</h4>
              <p>"{uiSuiteResult.name}" with {uiSuiteResult.case_count} test cases</p>
              <p class="lifecycle-hint">Go to <strong>Test Suites</strong> (⧉ in sidebar) to view, edit, run, or create workflow jobs.</p>
            </div>
          {/if}
        </div>
      {/if}
    </div>

  <!-- ═══ API DISCOVERY ═══ -->
  {:else if view === 'new_api'}
    <div class="disc-body wizard">
      <div class="wizard-steps">
        {#each [['input','Spec Input'],['discovering','Parsing'],['review','Review & Save']] as [step, label], i}
          <div class="wizard-step" class:active={apiStep === step} class:done={['input','discovering','review'].indexOf(apiStep) > i}>
            <span class="step-dot">{i + 1}</span>
            <span class="step-label">{label}</span>
          </div>
          {#if i < 2}<div class="step-line"></div>{/if}
        {/each}
      </div>

      {#if apiStep === 'input'}
        <div class="wizard-card">
          <h3>OpenAPI / Swagger Specification</h3>
          <div class="form-group">
            <!-- svelte-ignore a11y-label-has-associated-control -->
            <label>Discovery Name (optional)</label>
            <input type="text" bind:value={apiDiscName} placeholder="My API Discovery" />
          </div>
          <div class="input-tabs">
            <button class="input-tab" class:active={apiInputMode === 'url'} on:click={() => apiInputMode = 'url'}>Spec URL</button>
            <button class="input-tab" class:active={apiInputMode === 'paste'} on:click={() => apiInputMode = 'paste'}>Paste JSON</button>
          </div>
          {#if apiInputMode === 'url'}
            <div class="form-group">
            <!-- svelte-ignore a11y-label-has-associated-control -->
              <label>Swagger/OpenAPI URL *</label>
              <input type="url" bind:value={apiSpecURL} placeholder="https://api.example.com/swagger.json" />
            </div>
          {:else}
            <div class="form-group">
            <!-- svelte-ignore a11y-label-has-associated-control -->
              <label>OpenAPI JSON *</label>
              <textarea bind:value={apiSpecJSON} rows="10" placeholder="Paste your OpenAPI or Swagger JSON spec here"></textarea>
            </div>
          {/if}
          <button class="btn-accent btn-lg" on:click={runAPIDiscover}>🔍 Discover Endpoints</button>
        </div>

      {:else if apiStep === 'discovering'}
        <div class="wizard-card loading-card">
          <div class="spinner"></div>
          <h3>Parsing specification…</h3>
          <p>Discovering endpoints and generating test data</p>
        </div>

      {:else if apiStep === 'review'}
        <div class="wizard-card wide">
          <h3>{apiTitle || 'API Discovery Complete'}</h3>
          <div class="review-stats">
            <div class="stat-box"><span class="stat-num">{discoveredEndpoints.length}</span><span class="stat-label">Endpoints</span></div>
            <div class="stat-box"><span class="stat-num">{generatedAPITests.length}</span><span class="stat-label">Test Cases</span></div>
            <div class="stat-box"><span class="stat-num">{new Set(discoveredEndpoints.flatMap(e => e.tags || [])).size}</span><span class="stat-label">Tags</span></div>
          </div>

          <div class="review-section">
            <h4>Discovered Endpoints</h4>
            <div class="endpoint-list">
              {#each discoveredEndpoints as ep}
                <div class="endpoint-item">
                  <span class="method-badge" style="color:{methodColor(ep.method)}">{ep.method}</span>
                  <span class="ep-path">{ep.path}</span>
                  <span class="ep-summary">{ep.summary}</span>
                  {#if ep.parameters && ep.parameters.length > 0}
                    <span class="ep-params">{ep.parameters.length} params</span>
                  {/if}
                </div>
              {/each}
            </div>
          </div>

          {#if generatedAPITests.length > 0}
            <div class="review-section">
              <h4>Generated Test Cases</h4>
              <div class="test-list-compact">
                {#each generatedAPITests.slice(0, 15) as tc}
                  <div class="test-item-compact">
                    <span class="test-cat">{tc.category}</span>
                    <span class="test-title">{tc.title}</span>
                    <span class="test-steps">{tc.steps?.length || 0} steps</span>
                  </div>
                {/each}
                {#if generatedAPITests.length > 15}
                  <div class="test-more">+{generatedAPITests.length - 15} more test cases</div>
                {/if}
              </div>
            </div>
          {/if}

          <div class="form-group">
            <!-- svelte-ignore a11y-label-has-associated-control -->
            <label>Discovery Name</label>
            <input type="text" bind:value={apiDiscName} placeholder={apiTitle || 'My API'} />
          </div>
          <div class="wizard-actions">
            <button class="btn-ghost" on:click={() => { apiStep = 'input'; }}>← Back</button>
            <button class="btn-accent btn-lg" on:click={generateLifecycleSuites} disabled={generatingLifecycle}>
              {generatingLifecycle ? '⟳ Generating...' : '🧪 Generate Lifecycle Test Suites'}
            </button>
            <button class="btn-accent btn-lg" on:click={saveAPIDiscovery}>💾 Save Discovery</button>
          </div>

          {#if lifecycleResult}
            <div class="lifecycle-result">
              <h4>✓ Lifecycle Test Suites Generated</h4>
              <p>{lifecycleResult.suite_count} test suites created from {lifecycleResult.endpoint_count} endpoints</p>
              <p class="lifecycle-hint">Go to <strong>Test Suites</strong> (⧉ in sidebar) to view, run, or create workflow jobs from them.</p>
            </div>
          {/if}
        </div>
      {/if}
    </div>

  <!-- ═══ DETAIL VIEW ═══ -->
  {:else if view === 'detail' && currentDiscovery}
    <div class="disc-body">
      <div class="detail-header">
        <div class="detail-header-left">
          <span class="disc-type-badge" class:ui={currentDiscovery.type === 'ui'} class:api={currentDiscovery.type === 'api'}>
            {currentDiscovery.type === 'ui' ? '🌐 UI' : '📡 API'}
          </span>
          <span class="detail-url">{currentDiscovery.base_url}</span>
        </div>
        <div class="detail-header-actions">
          <button class="btn-secondary" on:click={rerunDiscovery}>🔄 Re-discover</button>
        </div>
      </div>

      <!-- Version selector -->
      {#if currentDiscovery.versions && currentDiscovery.versions.length > 0}
        <div class="version-bar">
          <span class="version-label">Version:</span>
          {#each currentDiscovery.versions as ver}
            <button class="version-pill" class:active={selectedVersion?.id === ver.id}
              on:click={() => { selectedVersion = ver; selectedPage = null; selectedEndpoint = null; selectedTestCase = null; }}>
              v{ver.version} — {ver.label || fmtDate(ver.created_at)}
            </button>
          {/each}
          {#if selectedVersion}
            <button class="btn-ghost-sm" on:click={cleanVersionData} title="Clean data">🧹 Clean</button>
            <button class="btn-ghost-sm btn-danger" on:click={deleteVersion} title="Delete version">✕</button>
          {/if}
        </div>
      {/if}

      {#if selectedVersion}
        <div class="detail-content">
          <!-- UI Discovery detail -->
          {#if currentDiscovery.type === 'ui' && selectedVersion.pages}
            <div class="detail-sidebar">
              <div class="sidebar-title">Pages ({selectedVersion.pages.length})</div>
              {#each selectedVersion.pages as page}
                <button class="sidebar-item" class:selected={selectedPage?.url === page.url}
                  on:click={() => { selectedPage = page; selectedEndpoint = null; selectedTestCase = null; }}>
                  <span class="sidebar-item-path">{page.path || page.url}</span>
                  <span class="sidebar-item-meta">{page.elements?.length || 0} elements</span>
                </button>
              {/each}
              {#if selectedVersion.test_cases && selectedVersion.test_cases.length > 0}
                <div class="sidebar-title" style="margin-top:12px">Test Cases ({selectedVersion.test_cases.length})</div>
                {#each selectedVersion.test_cases.slice(0, 20) as tc}
                  <button class="sidebar-item" class:selected={selectedTestCase?.id === tc.id}
                    on:click={() => { selectedTestCase = tc; selectedPage = null; selectedEndpoint = null; }}>
                    <span class="sidebar-item-path">{tc.title}</span>
                    <span class="sidebar-item-meta">{tc.steps?.length || 0} steps</span>
                  </button>
                {/each}
              {/if}
            </div>

            <div class="detail-main">
              {#if selectedPage}
                <h4>{selectedPage.title || selectedPage.path}</h4>
                <div class="meta-row">
                  <span>URL: {selectedPage.url}</span>
                  <span>Status: {selectedPage.status_code}</span>
                </div>
                {#if selectedPage.elements && selectedPage.elements.length > 0}
                  <div class="element-table">
                    <div class="el-thead">
                      <span>Tag</span><span>Selector</span><span>Name/ID</span><span>Type</span><span>Text</span>
                    </div>
                    {#each selectedPage.elements as el}
                      <div class="el-row">
                        <span class="el-tag-cell">{TAG_ICONS[el.tag] || '⊡'} {el.tag}</span>
                        <span class="el-selector">{el.selector}</span>
                        <span>{el.name || el.id || '—'}</span>
                        <span>{el.type || '—'}</span>
                        <span class="el-text">{el.text?.slice(0, 40) || '—'}</span>
                      </div>
                    {/each}
                  </div>
                {:else}
                  <p class="no-data">No elements discovered on this page</p>
                {/if}
              {:else if selectedTestCase}
                <h4>{selectedTestCase.title}</h4>
                <p>{selectedTestCase.description}</p>
                <div class="test-steps-detail">
                  {#each (selectedTestCase.steps || []) as step}
                    <div class="test-step-row">
                      <span class="step-order">{step.order}</span>
                      <div>
                        <div class="step-action">{step.action}</div>
                        <div class="step-expected">Expected: {step.expected}</div>
                        <div class="step-agent">Agent: {step.agent_name}</div>
                      </div>
                    </div>
                  {/each}
                </div>
              {:else}
                <div class="detail-empty">Select a page or test case from the sidebar</div>
              {/if}
            </div>

          <!-- API Discovery detail -->
          {:else if currentDiscovery.type === 'api' && selectedVersion.endpoints}
            <div class="detail-sidebar">
              <div class="sidebar-title">Endpoints ({selectedVersion.endpoints.length})</div>
              {#each selectedVersion.endpoints as ep}
                <button class="sidebar-item" class:selected={selectedEndpoint?.path === ep.path && selectedEndpoint?.method === ep.method}
                  on:click={() => { selectedEndpoint = ep; selectedPage = null; selectedTestCase = null; }}>
                  <span class="method-badge sm" style="color:{methodColor(ep.method)}">{ep.method}</span>
                  <span class="sidebar-item-path">{ep.path}</span>
                </button>
              {/each}
              {#if selectedVersion.test_cases && selectedVersion.test_cases.length > 0}
                <div class="sidebar-title" style="margin-top:12px">Test Cases ({selectedVersion.test_cases.length})</div>
                {#each selectedVersion.test_cases.slice(0, 30) as tc}
                  <button class="sidebar-item" class:selected={selectedTestCase?.id === tc.id}
                    on:click={() => { selectedTestCase = tc; selectedPage = null; selectedEndpoint = null; }}>
                    <span class="sidebar-item-path">{tc.title}</span>
                  </button>
                {/each}
              {/if}
            </div>

            <div class="detail-main">
              {#if selectedEndpoint}
                <h4>
                  <span class="method-badge" style="color:{methodColor(selectedEndpoint.method)}">{selectedEndpoint.method}</span>
                  {selectedEndpoint.path}
                </h4>
                <p>{selectedEndpoint.summary || selectedEndpoint.description}</p>
                {#if selectedEndpoint.tags && selectedEndpoint.tags.length > 0}
                  <div class="tag-row">{#each selectedEndpoint.tags as tag}<span class="tag-chip">{tag}</span>{/each}</div>
                {/if}

                {#if selectedEndpoint.parameters && selectedEndpoint.parameters.length > 0}
                  <h5>Parameters</h5>
                  <div class="param-table">
                    <div class="param-thead"><span>Name</span><span>In</span><span>Type</span><span>Required</span><span>Example</span></div>
                    {#each selectedEndpoint.parameters as param}
                      <div class="param-row">
                        <span class="param-name">{param.name}</span>
                        <span class="param-in">{param.in}</span>
                        <span>{param.type}{param.format ? ` (${param.format})` : ''}</span>
                        <span>{param.required ? '✓' : '—'}</span>
                        <span class="param-example">{JSON.stringify(param.example) || '—'}</span>
                      </div>
                    {/each}
                  </div>
                {/if}

                {#if selectedEndpoint.request_body}
                  <h5>Request Body</h5>
                  <pre class="code-block">{JSON.stringify(selectedEndpoint.request_body.example || selectedEndpoint.request_body.schema, null, 2)}</pre>
                {/if}

                {#if selectedEndpoint.test_data && Object.keys(selectedEndpoint.test_data).length > 0}
                  <h5>Generated Test Data</h5>
                  <pre class="code-block">{JSON.stringify(selectedEndpoint.test_data, null, 2)}</pre>
                {/if}

                {#if selectedEndpoint.responses}
                  <h5>Responses</h5>
                  {#each Object.entries(selectedEndpoint.responses) as [code, resp]}
                    <div class="response-row">
                      <span class="resp-code" class:ok={code.startsWith('2')} class:err={code.startsWith('4') || code.startsWith('5')}>{code}</span>
                      <span>{resp.description}</span>
                    </div>
                  {/each}
                {/if}
              {:else if selectedTestCase}
                <h4>{selectedTestCase.title}</h4>
                <p>{selectedTestCase.description}</p>
                <div class="test-steps-detail">
                  {#each (selectedTestCase.steps || []) as step}
                    <div class="test-step-row">
                      <span class="step-order">{step.order}</span>
                      <div>
                        <div class="step-action">{step.action}</div>
                        <div class="step-expected">Expected: {step.expected}</div>
                        <div class="step-agent">Agent: {step.agent_name}</div>
                      </div>
                    </div>
                  {/each}
                </div>
              {:else}
                <div class="detail-empty">Select an endpoint or test case from the sidebar</div>
              {/if}
            </div>
          {/if}
        </div>
      {:else}
        <div class="detail-empty">No versions available. Run a new discovery.</div>
      {/if}
    </div>
  {/if}
</div>

{#if previewScreenshot}
  <div class="screenshot-overlay" on:click={() => { previewScreenshot = ''; }} on:keydown={(e) => { if (e.key === 'Escape') previewScreenshot = ''; }}>
    <span class="close-hint">Click anywhere or press Esc to close</span>
    <img src={previewScreenshot} alt="Page screenshot" />
  </div>
{/if}

<style>
  .disc-panel { display: flex; flex-direction: column; height: 100%; background: #0f172a; overflow: hidden; }
  .disc-header { display: flex; align-items: center; gap: 12px; padding: 14px 20px; border-bottom: 1px solid #1e293b; }
  .disc-header h2 { margin: 0; font-size: 18px; color: #f1f5f9; }
  .header-actions { display: flex; gap: 8px; margin-left: auto; }
  .disc-body { flex: 1; overflow-y: auto; padding: 16px 20px; }
  .disc-body.wizard { display: flex; flex-direction: column; align-items: center; }

  .error-bar { display: flex; align-items: center; gap: 8px; padding: 8px 16px; background: #7f1d1d; color: #fca5a5; font-size: 13px; }
  .error-dismiss { background: none; border: none; color: #fca5a5; cursor: pointer; }

  /* Buttons */
  .btn-accent { padding: 7px 14px; border-radius: 6px; border: none; background: #3b82f6; color: #fff; font-size: 13px; cursor: pointer; font-weight: 600; }
  .btn-accent:hover { background: #2563eb; }
  .btn-secondary { padding: 7px 14px; border-radius: 6px; border: 1px solid #334155; background: transparent; color: #cbd5e1; font-size: 13px; cursor: pointer; }
  .btn-secondary:hover { border-color: #475569; background: #1e293b; }
  .btn-ghost { background: none; border: none; color: #94a3b8; cursor: pointer; font-size: 13px; padding: 6px 10px; }
  .btn-ghost:hover { color: #e2e8f0; }
  .btn-ghost-sm { background: none; border: none; color: #64748b; cursor: pointer; font-size: 12px; padding: 4px 8px; border-radius: 4px; }
  .btn-ghost-sm:hover { background: #1e293b; color: #cbd5e1; }
  .btn-ghost-sm.btn-danger:hover { background: #7f1d1d; color: #fca5a5; }
  .btn-run { padding: 5px 14px; border-radius: 6px; border: 1px solid #334155; background: transparent; color: #60a5fa; font-size: 12px; cursor: pointer; }
  .btn-run:hover { background: #1e3a5f; }
  .btn-lg { padding: 10px 20px; font-size: 14px; }

  /* Filter */
  .filter-bar { display: flex; align-items: center; gap: 12px; margin-bottom: 16px; }
  .cat-pills { display: flex; gap: 6px; }
  .cat-pill { padding: 5px 12px; border-radius: 6px; border: 1px solid #334155; background: transparent; color: #94a3b8; font-size: 12px; cursor: pointer; }
  .cat-pill.active { background: #1e293b; border-color: #3b82f6; color: #60a5fa; }

  /* Empty state */
  .empty-state { display: flex; flex-direction: column; align-items: center; padding: 60px 20px; color: #475569; }
  .empty-icon { font-size: 48px; margin-bottom: 12px; }
  .empty-state h3 { margin: 0 0 6px; color: #64748b; }
  .empty-state p { margin: 0; font-size: 13px; }

  /* Card grid */
  .disc-grid { display: grid; grid-template-columns: repeat(auto-fill, minmax(320px, 1fr)); gap: 12px; }
  .pagination { display: flex; align-items: center; justify-content: center; gap: 1rem; padding: 0.75rem 0 0.25rem; border-top: 1px solid #334155; margin-top: 0.5rem; }
  .page-btn { background: #1e293b; border: 1px solid #334155; color: #94a3b8; padding: 0.3rem 0.8rem; border-radius: 4px; cursor: pointer; font-size: 0.78rem; }
  .page-btn:hover:not(:disabled) { background: #3b82f6; color: white; border-color: #3b82f6; }
  .page-btn:disabled { opacity: 0.4; cursor: not-allowed; }
  .page-info { font-size: 0.78rem; color: #94a3b8; }
  .disc-card { background: #1e293b; border: 1px solid #334155; border-radius: 10px; padding: 16px; transition: border-color 0.15s; }
  .disc-card:hover { border-color: #475569; }
  .disc-card-top { display: flex; justify-content: space-between; align-items: center; margin-bottom: 8px; }
  .disc-type-badge { padding: 2px 8px; border-radius: 4px; font-size: 11px; font-weight: 600; }
  .disc-type-badge.ui { background: #1e3a5f; color: #60a5fa; }
  .disc-type-badge.api { background: #14532d; color: #4ade80; }
  .disc-versions { font-size: 11px; color: #64748b; }
  .disc-card-title { margin: 0 0 4px; font-size: 15px; color: #f1f5f9; }
  .disc-card-desc { margin: 0 0 8px; font-size: 12px; color: #94a3b8; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .disc-card-meta { display: flex; gap: 16px; font-size: 11px; color: #64748b; margin-bottom: 12px; }
  .disc-card-actions { display: flex; gap: 8px; }

  /* Wizard */
  .wizard-steps { display: flex; align-items: center; gap: 0; margin-bottom: 24px; width: 100%; max-width: 700px; }
  .wizard-step { display: flex; align-items: center; gap: 6px; }
  .step-dot { width: 24px; height: 24px; border-radius: 50%; background: #334155; color: #94a3b8; display: flex; align-items: center; justify-content: center; font-size: 12px; font-weight: 700; }
  .wizard-step.active .step-dot { background: #3b82f6; color: #fff; }
  .wizard-step.done .step-dot { background: #22c55e; color: #fff; }
  .step-label { font-size: 12px; color: #64748b; white-space: nowrap; }
  .wizard-step.active .step-label { color: #e2e8f0; }
  .step-line { flex: 1; height: 2px; background: #334155; margin: 0 8px; min-width: 20px; }

  .wizard-card { background: #1e293b; border: 1px solid #334155; border-radius: 12px; padding: 24px; width: 100%; max-width: 520px; }
  .wizard-card.wide { max-width: 800px; }
  .wizard-card h3 { margin: 0 0 8px; font-size: 18px; color: #f1f5f9; }
  .wizard-card p { margin: 0 0 16px; color: #94a3b8; font-size: 13px; }
  .card-header { display: flex; justify-content: space-between; align-items: center; }
  .card-header-actions { display: flex; gap: 4px; }

  .form-group { margin-bottom: 14px; }
  .form-group label { display: block; font-size: 12px; color: #94a3b8; margin-bottom: 4px; font-weight: 600; }
  .form-group input, .form-group textarea, .form-group select { width: 100%; padding: 8px 12px; border-radius: 6px; border: 1px solid #334155; background: #0f172a; color: #e2e8f0; font-size: 13px; box-sizing: border-box; font-family: inherit; }
  .form-group input:focus, .form-group textarea:focus, .form-group select:focus { outline: none; border-color: #3b82f6; }
  .form-group textarea { resize: vertical; font-family: 'SF Mono', monospace; font-size: 12px; }

  /* Auth section */
  .auth-section { margin: 16px 0; border: 1px solid #334155; border-radius: 8px; padding: 14px; background: #0f172a; }
  .auth-header { display: flex; align-items: center; gap: 8px; margin-bottom: 12px; }
  .auth-icon { font-size: 16px; }
  .auth-label { font-size: 13px; font-weight: 600; color: #e2e8f0; }
  .auth-fields { margin-top: 8px; padding-top: 8px; border-top: 1px solid #1e293b; }
  .auth-hint { font-size: 12px; color: #64748b; margin-bottom: 10px; line-height: 1.4; }
  .advanced-toggle { margin-top: 8px; }
  .advanced-toggle summary { font-size: 12px; color: #60a5fa; cursor: pointer; margin-bottom: 8px; }
  .advanced-toggle summary:hover { color: #93c5fd; }
  .checkbox-group label { display: flex; align-items: center; gap: 8px; font-size: 13px; cursor: pointer; }
  .checkbox-group input[type="checkbox"] { width: 16px; height: 16px; cursor: pointer; }

  /* Source type tabs */
  .source-tabs { display: flex; gap: 6px; margin-bottom: 14px; }
  .source-tab { padding: 8px 18px; border-radius: 8px; border: 1px solid #334155; background: transparent; color: #94a3b8; font-size: 13px; cursor: pointer; transition: all 0.15s ease; }
  .source-tab:hover { border-color: #475569; color: #e2e8f0; }
  .source-tab.active { background: #1e293b; border-color: #3b82f6; color: #60a5fa; }
  .source-hint { font-size: 12px; color: #64748b; margin-bottom: 12px; line-height: 1.4; }
  .field-hint { display: block; font-size: 11px; color: #64748b; margin-top: 4px; line-height: 1.3; }
  .field-hint strong { color: #94a3b8; }

  .input-tabs { display: flex; gap: 4px; margin-bottom: 12px; }
  .input-tab { padding: 5px 14px; border-radius: 6px; border: 1px solid #334155; background: transparent; color: #94a3b8; font-size: 12px; cursor: pointer; }
  .input-tab.active { background: #1e293b; border-color: #3b82f6; color: #60a5fa; }

  .loading-card { text-align: center; padding: 48px 24px; }
  .spinner { width: 40px; height: 40px; border: 3px solid #334155; border-top-color: #3b82f6; border-radius: 50%; animation: spin 0.8s linear infinite; margin: 0 auto 16px; }
  @keyframes spin { to { transform: rotate(360deg); } }

  /* Page list */
  .page-list { max-height: 400px; overflow-y: auto; margin-bottom: 16px; }
  .page-item { display: flex; align-items: center; gap: 10px; width: 100%; padding: 8px 12px; background: transparent; border: 1px solid transparent; border-radius: 6px; cursor: pointer; text-align: left; color: inherit; font: inherit; }
  .page-item:hover { background: #0f172a; }
  .page-item.selected { background: #0f172a; border-color: #3b82f6; }
  .page-check { font-size: 16px; color: #64748b; flex-shrink: 0; }
  .page-item.selected .page-check { color: #3b82f6; }
  .page-info { flex: 1; overflow: hidden; }
  .page-path { display: block; font-size: 13px; color: #e2e8f0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .page-title { display: block; font-size: 11px; color: #64748b; }
  .page-status { font-size: 11px; font-weight: 600; color: #64748b; }
  .page-status.ok { color: #4ade80; }

  .wizard-actions { display: flex; justify-content: space-between; gap: 8px; margin-top: 16px; }
  .lifecycle-result { background: rgba(34, 197, 94, 0.1); border: 1px solid #22c55e; border-radius: 8px; padding: 12px 16px; margin-top: 12px; }
  .lifecycle-result h4 { margin: 0 0 4px; color: #22c55e; font-size: 0.95rem; }
  .lifecycle-result p { margin: 2px 0; font-size: 0.82rem; color: #e2e8f0; }
  .lifecycle-hint { color: #94a3b8 !important; font-size: 0.78rem !important; }
  .lifecycle-hint strong { color: #60a5fa; }

  /* Review */
  .review-stats { display: flex; gap: 16px; margin-bottom: 20px; }
  .stat-box { background: #0f172a; border: 1px solid #334155; border-radius: 8px; padding: 12px 20px; text-align: center; flex: 1; }
  .stat-num { display: block; font-size: 28px; font-weight: 700; color: #60a5fa; }
  .stat-label { font-size: 12px; color: #94a3b8; }
  .review-section { margin-bottom: 16px; }
  .review-section h4 { margin: 0 0 8px; font-size: 14px; color: #f1f5f9; }
  .review-page { background: #0f172a; border: 1px solid #1e293b; border-radius: 8px; padding: 10px 14px; margin-bottom: 6px; }
  .review-page-header { display: flex; justify-content: space-between; align-items: center; }
  .element-count { font-size: 11px; color: #64748b; }
  .element-chips { display: flex; flex-wrap: wrap; gap: 4px; margin-top: 6px; }
  .element-chip { background: #1e293b; border: 1px solid #334155; border-radius: 4px; padding: 2px 8px; font-size: 11px; color: #cbd5e1; }
  .element-chip .el-tag { color: #60a5fa; margin-right: 2px; }
  .element-chip.more { color: #64748b; }
  .test-list-compact { display: flex; flex-direction: column; gap: 4px; }
  .test-item-compact { display: flex; align-items: center; gap: 8px; padding: 6px 10px; background: #0f172a; border-radius: 4px; }
  .test-cat { font-size: 10px; color: #64748b; text-transform: uppercase; font-weight: 600; min-width: 30px; }
  .test-title { font-size: 12px; color: #e2e8f0; flex: 1; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .test-steps { font-size: 11px; color: #64748b; }
  .test-more { padding: 6px; color: #64748b; font-size: 12px; text-align: center; }

  /* Endpoint list */
  .endpoint-list { display: flex; flex-direction: column; gap: 4px; max-height: 400px; overflow-y: auto; }
  .endpoint-item { display: flex; align-items: center; gap: 10px; padding: 6px 10px; background: #0f172a; border-radius: 6px; }
  .method-badge { font-size: 11px; font-weight: 700; font-family: 'SF Mono', monospace; min-width: 52px; }
  .method-badge.sm { font-size: 10px; min-width: 40px; }
  .ep-path { font-size: 13px; color: #e2e8f0; font-family: 'SF Mono', monospace; }
  .ep-summary { font-size: 11px; color: #64748b; flex: 1; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .ep-params { font-size: 10px; color: #94a3b8; white-space: nowrap; }

  /* Detail view */
  .detail-header { display: flex; justify-content: space-between; align-items: center; padding: 12px 16px; background: #1e293b; border-radius: 10px; margin-bottom: 12px; border: 1px solid #334155; }
  .detail-header-left { display: flex; align-items: center; gap: 10px; }
  .detail-url { font-size: 13px; color: #94a3b8; font-family: 'SF Mono', monospace; }
  .detail-header-actions { display: flex; gap: 8px; }
  .version-bar { display: flex; align-items: center; gap: 8px; margin-bottom: 12px; flex-wrap: wrap; }
  .version-label { font-size: 12px; color: #64748b; font-weight: 600; }
  .version-pill { padding: 4px 12px; border-radius: 6px; border: 1px solid #334155; background: transparent; color: #94a3b8; font-size: 12px; cursor: pointer; }
  .version-pill.active { background: #1e293b; border-color: #3b82f6; color: #60a5fa; }

  .detail-content { display: flex; flex: 1; gap: 12px; min-height: 0; }
  .detail-sidebar { width: 280px; min-width: 280px; background: #1e293b; border: 1px solid #334155; border-radius: 10px; overflow-y: auto; max-height: calc(100vh - 260px); }
  .sidebar-title { padding: 10px 14px; font-size: 12px; font-weight: 600; color: #94a3b8; text-transform: uppercase; border-bottom: 1px solid #334155; }
  .sidebar-item { display: flex; align-items: center; gap: 8px; width: 100%; padding: 8px 14px; background: transparent; border: none; cursor: pointer; text-align: left; color: inherit; font: inherit; }
  .sidebar-item:hover { background: #0f172a; }
  .sidebar-item.selected { background: #0f172a; border-left: 3px solid #3b82f6; }
  .sidebar-item-path { font-size: 12px; color: #e2e8f0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; flex: 1; }
  .sidebar-item-meta { font-size: 10px; color: #64748b; white-space: nowrap; }

  .detail-main { flex: 1; background: #1e293b; border: 1px solid #334155; border-radius: 10px; padding: 16px; overflow-y: auto; max-height: calc(100vh - 260px); }
  .detail-main h4 { margin: 0 0 8px; font-size: 16px; color: #f1f5f9; display: flex; align-items: center; gap: 8px; }
  .detail-main h5 { margin: 16px 0 8px; font-size: 13px; color: #94a3b8; }
  .detail-main p { margin: 0 0 12px; font-size: 13px; color: #94a3b8; }
  .detail-empty { color: #475569; text-align: center; padding: 40px; font-size: 14px; }
  .no-data { color: #475569; font-size: 13px; }
  .meta-row { display: flex; gap: 20px; font-size: 12px; color: #64748b; margin-bottom: 12px; }

  /* Element table */
  .element-table { font-size: 12px; }
  .el-thead { display: grid; grid-template-columns: 80px 1fr 120px 80px 1fr; gap: 8px; padding: 6px 10px; color: #64748b; font-weight: 600; border-bottom: 1px solid #334155; }
  .el-row { display: grid; grid-template-columns: 80px 1fr 120px 80px 1fr; gap: 8px; padding: 6px 10px; border-bottom: 1px solid #1e293b44; color: #cbd5e1; }
  .el-tag-cell { color: #60a5fa; }
  .el-selector { font-family: 'SF Mono', monospace; font-size: 11px; color: #94a3b8; overflow: hidden; text-overflow: ellipsis; }
  .el-text { color: #64748b; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }

  /* Param table */
  .param-table { font-size: 12px; }
  .param-thead { display: grid; grid-template-columns: 1fr 70px 100px 70px 1fr; gap: 8px; padding: 6px 10px; color: #64748b; font-weight: 600; border-bottom: 1px solid #334155; }
  .param-row { display: grid; grid-template-columns: 1fr 70px 100px 70px 1fr; gap: 8px; padding: 6px 10px; border-bottom: 1px solid #1e293b44; color: #cbd5e1; }
  .param-name { font-weight: 600; color: #f1f5f9; }
  .param-in { color: #64748b; }
  .param-example { font-family: 'SF Mono', monospace; font-size: 11px; color: #94a3b8; }

  .code-block { background: #0f172a; border: 1px solid #1e293b; border-radius: 6px; padding: 12px; font-size: 12px; color: #cbd5e1; overflow-x: auto; white-space: pre-wrap; line-height: 1.5; font-family: 'SF Mono', monospace; max-height: 300px; overflow-y: auto; }

  .tag-row { display: flex; gap: 6px; margin-bottom: 12px; }
  .tag-chip { background: #334155; border-radius: 4px; padding: 2px 8px; font-size: 11px; color: #cbd5e1; }

  .response-row { display: flex; align-items: center; gap: 10px; padding: 4px 0; font-size: 12px; color: #94a3b8; }
  .resp-code { font-weight: 700; font-family: 'SF Mono', monospace; }
  .resp-code.ok { color: #4ade80; }
  .resp-code.err { color: #f87171; }

  .test-steps-detail { display: flex; flex-direction: column; gap: 8px; }
  .test-step-row { display: flex; gap: 12px; padding: 8px 12px; background: #0f172a; border-radius: 6px; }
  .step-order { width: 24px; height: 24px; border-radius: 50%; background: #334155; color: #94a3b8; display: flex; align-items: center; justify-content: center; font-size: 12px; font-weight: 700; flex-shrink: 0; }
  .step-action { font-size: 13px; color: #e2e8f0; }
  .step-expected { font-size: 12px; color: #64748b; margin-top: 2px; }
  .step-agent { font-size: 11px; color: #94a3b8; margin-top: 2px; }

  /* Screenshot thumbnail & preview */
  .page-thumb { width: 80px; height: 48px; object-fit: cover; border-radius: 4px; border: 1px solid #334155; flex-shrink: 0; cursor: zoom-in; transition: border-color 0.15s; }
  .page-thumb:hover { border-color: #3b82f6; }
  .screenshot-overlay { position: fixed; top: 0; left: 0; width: 100vw; height: 100vh; background: rgba(0,0,0,0.85); display: flex; align-items: center; justify-content: center; z-index: 1000; cursor: pointer; }
  .screenshot-overlay img { max-width: 90vw; max-height: 90vh; border-radius: 8px; box-shadow: 0 8px 32px rgba(0,0,0,0.6); }
  .screenshot-overlay .close-hint { position: absolute; top: 20px; right: 28px; font-size: 14px; color: #94a3b8; }

  /* SSO Sessions */
  .sso-sessions-box { background: #1e293b; border: 1px solid #334155; border-radius: 8px; padding: 10px 14px; margin-bottom: 8px; }
  .sso-sessions-header { display: flex; align-items: center; justify-content: space-between; font-size: 13px; color: #e2e8f0; margin-bottom: 6px; font-weight: 600; }
  .sso-session-row { display: flex; align-items: center; gap: 8px; padding: 4px 0; font-size: 12px; border-bottom: 1px solid #334155; }
  .sso-session-row:last-of-type { border-bottom: none; }
  .sso-domain { color: #3b82f6; font-weight: 500; flex: 1; }
  .sso-expiry { color: #64748b; font-size: 11px; }
  .btn-icon-sm { background: none; border: none; color: #94a3b8; font-size: 13px; cursor: pointer; padding: 2px 6px; border-radius: 4px; }
  .btn-icon-sm:hover { background: #7f1d1d; color: #fca5a5; }
  .btn-link { background: none; border: none; color: #f59e0b; font-size: 12px; cursor: pointer; text-decoration: underline; }
  .btn-link:hover { color: #fbbf24; }
  .sso-sessions-note { font-size: 11px; color: #64748b; margin-top: 6px; font-style: italic; }
</style>
