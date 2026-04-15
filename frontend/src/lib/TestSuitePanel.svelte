<script lang="ts">
  import { onMount, onDestroy } from 'svelte';
  import { EventsEmit, EventsOn, EventsOff } from '../../wailsjs/runtime/runtime';
  import {
    ListTestSuites,
    GetTestSuite,
    DeleteTestSuite,
    GenerateLifecycleSuites,
    CreateTestSuiteJob,
    RunTestSuite,
    RunWorkflowJob,
    GenerateTestData,
    LLMGetProfiles,
    UpdateTestSuiteK8s,
    UpdateTestSuiteAuth,
    UpdateTestStepDetails,
    GetConfiguredResources,
    ListTestSuiteRuns,
    GetTestSuiteRun,
    DeleteTestSuiteRun,
    ListMFASessions,
    DeleteMFASession,
    StartMFALogin,
    GetAuthProviders,
    AddTestSuiteAuthUser,
    RemoveTestSuiteAuthUser,
    UpdateTestSuiteAuthUser,
    SetTestSuiteDefaultUser,
    SetTestCaseAuthUser,
  } from '../../wailsjs/go/main/App';

  let suites: any[] = [];
  let selectedSuite: any = null;
  let loading = true;
  let generating = false;
  let generatingTestData = false;
  let running = false;
  let lastRunResult: any = null;

  // Model selector for AI test data generation
  let aiModels: string[] = [];
  let selectedModel = '';
  let showPromptEditor = false;
  let customSystemPrompt = '';

  // Real-time run progress
  let runProgress = { current: 0, total: 0, caseTitle: '', caseStatus: '' };

  // Generate form
  let showGenerate = false;
  let specURLInput = '';

  // K8s attach form
  let showK8sForm = false;
  let clusters: string[] = [];
  let k8sCluster = '';
  let k8sNamespace = '';
  let k8sPod = '';

  // Auth configuration form
  let showAuthForm = false;
  let authStrategy = 'none';
  let authToken = '';

  // OIDC configuration
  let oidcProvider = '';
  let oidcScopes = 'openid';
  let authProviders: any[] = [];

  // MFA session management
  let showMFAPanel = false;
  let mfaSessions: any[] = [];
  let mfaLoading = false;
  let mfaLoginURL = '';
  let mfaProvider = '';
  let mfaType: 'totp' | 'push' | 'rsa' | 'sms' | '' = '';
  let mfaSuccessPattern = '';
  let mfaUsername = '';
  let mfaTimeoutSec = 120;
  let mfaSessionTTL = 8;
  let mfaLaunching = false;

  // Multi-user auth profiles
  let showUserManager = false;
  let newUserName = '';
  let newUserStrategy = 'oidc';
  let newUserProvider = '';
  let newUserScopes = 'openid';
  let newUserCredentialRef = '';
  let newUserToken = '';
  let newUserDescription = '';
  let editingUser: string | null = null;
  let savingUser = false;

  // Delete confirmation
  let deleteConfirmId: string | null = null;

  // Run history
  let showHistory = false;
  let runHistory: any[] = [];
  let loadingHistory = false;
  let selectedRun: any = null;
  let loadingRun = false;

  // Expanded test cases
  let expandedCaseIds: Set<string> = new Set();

  // Step editing state: key = 'caseIdx-stepIdx'
  let editingSteps: Set<string> = new Set();
  let editHeaders: Record<string, {key: string, val: string}[]> = {};
  let editPayload: Record<string, string> = {};
  let editPayloadError: Record<string, string> = {};
  let savingStep: Record<string, boolean> = {};

  // Filters
  let filterCategory = '';

  // Toast notification system
  type Toast = { id: number; message: string; type: 'success' | 'error' | 'info'; };
  let toasts: Toast[] = [];
  let toastCounter = 0;
  function showToast(message: string, type: 'success' | 'error' | 'info' = 'info') {
    const id = ++toastCounter;
    toasts = [...toasts, { id, message, type }];
    setTimeout(() => { toasts = toasts.filter(t => t.id !== id); }, 4000);
  }
  function dismissToast(id: number) { toasts = toasts.filter(t => t.id !== id); }
  $: filteredSuites = filterCategory
    ? suites.filter(s => s.category === filterCategory)
    : suites;

  // Pagination for suites list and run history
  let suitePage = 1; const suitePageSize = 20;
  let histPage = 1; const histPageSize = 20;
  $: suiteTotalPages = Math.max(1, Math.ceil(filteredSuites.length / suitePageSize));
  $: paginatedSuites = filteredSuites.slice((suitePage - 1) * suitePageSize, suitePage * suitePageSize);
  $: histTotalPages = Math.max(1, Math.ceil(runHistory.length / histPageSize));
  $: paginatedHistory = runHistory.slice((histPage - 1) * histPageSize, histPage * histPageSize);
  $: filterCategory, suitePage = 1;

  const CATEGORY_COLORS: Record<string, string> = {
    api_lifecycle: '#8b5cf6',
    api: '#3b82f6',
    ui: '#f97316',
    e2e: '#22c55e',
    custom: '#64748b',
  };

  const STATUS_COLORS: Record<string, string> = {
    draft: '#64748b',
    ready: '#3b82f6',
    running: '#eab308',
    passed: '#22c55e',
    failed: '#ef4444',
  };

  const METHOD_COLORS: Record<string, string> = {
    GET: '#22c55e',
    POST: '#3b82f6',
    PUT: '#f97316',
    PATCH: '#eab308',
    DELETE: '#ef4444',
  };

  async function load() {
    loading = true;
    try {
      suites = await ListTestSuites() || [];
    } catch (e) {
      console.error('TestSuitePanel load error:', e);
    }
    loading = false;
  }

  async function selectSuite(suiteId: string) {
    try {
      selectedSuite = await GetTestSuite(suiteId);
      lastRunResult = null;
      expandedCaseIds = new Set();
      // Reset all open panels/forms
      showK8sForm = false;
      showAuthForm = false;
      showHistory = false;
      showPromptEditor = false;
      deleteConfirmId = null;
      selectedRun = null;
      runHistory = [];
      editingSteps = new Set();
    } catch (e) {
      console.error('Failed to load suite:', e);
    }
  }

  function confirmDelete(suiteId: string) {
    deleteConfirmId = suiteId;
  }

  function cancelDelete() {
    deleteConfirmId = null;
  }

  async function deleteSuite(suiteId: string) {
    try {
      await DeleteTestSuite(suiteId);
      deleteConfirmId = null;
      if (selectedSuite && selectedSuite.id === suiteId) selectedSuite = null;
      showToast('Test suite deleted', 'success');
      await load();
    } catch (e: any) {
      showToast('Failed to delete suite: ' + (e?.message || e), 'error');
    }
  }

  async function generateFromSpec() {
    if (!specURLInput) return;
    generating = true;
    showToast('Generating lifecycle suites from OpenAPI spec...', 'info');
    try {
      const res = await GenerateLifecycleSuites(specURLInput, '');
      specURLInput = '';
      showGenerate = false;
      await load();
      showToast(`Generated ${res.suite_count} suites from ${res.endpoint_count} endpoints (${res.api_title})`, 'success');
    } catch (e: any) {
      showToast('Generation failed: ' + (e?.message || e), 'error');
    }
    generating = false;
  }

  async function runSuite() {
    if (!selectedSuite) return;
    running = true;
    lastRunResult = null;
    const caseCount = selectedSuite.cases?.length || 0;
    runProgress = { current: 0, total: caseCount, caseTitle: '', caseStatus: '' };
    showToast(`Running suite "${selectedSuite.name}" (${caseCount} cases)...`, 'info');
    try {
      lastRunResult = await RunTestSuite(selectedSuite.id);
      await load();
      selectedSuite = await GetTestSuite(selectedSuite.id);
      const status = lastRunResult?.status || 'unknown';
      const dur = lastRunResult?.duration_ms || 0;
      showToast(`Suite finished: ${status.toUpperCase()} (${dur}ms)`, status === 'passed' ? 'success' : 'error');
      // Auto-refresh history if open
      if (showHistory) {
        runHistory = (await ListTestSuiteRuns(selectedSuite.id)) || [];
      }
    } catch (e: any) {
      showToast('Run failed: ' + (e?.message || e), 'error');
    }
    running = false;
    runProgress = { current: 0, total: 0, caseTitle: '', caseStatus: '' };
  }

  async function createJob() {
    if (!selectedSuite) return;
    showToast('Creating workflow job & running...', 'info');
    try {
      const res = await CreateTestSuiteJob(selectedSuite.id, '');
      showToast(`Created job "${res.job_name}" (${res.step_count} steps). Starting execution...`, 'success');
      // Auto-run the job
      try {
        await RunWorkflowJob(res.job_id);
      } catch (_) {
        // job started async, ignore
      }
      // Navigate to Workflows panel
      setTimeout(() => EventsEmit('app:navigate', 'workflows'), 600);
    } catch (e: any) {
      showToast('Failed to create job: ' + (e?.message || e), 'error');
    }
  }

  async function generateTestData() {
    if (!selectedSuite) return;
    generatingTestData = true;
    const stepCount = (selectedSuite.cases || []).reduce((n: number, c: any) => n + (c.steps?.length || 0), 0);
    const modelLabel = selectedModel || 'default';
    showToast(`Generating test data for ${stepCount} steps with ${modelLabel}...`, 'info');
    try {
      const res = await GenerateTestData(selectedSuite.id, selectedModel, customSystemPrompt);
      selectedSuite = await GetTestSuite(selectedSuite.id);
      showToast(`Generated test data for ${res.updated}/${res.total_steps} steps (${res.model}, ${res.tokens_used} tokens)`, 'success');
    } catch (e: any) {
      showToast('Test data generation failed: ' + (e?.message || e), 'error');
    }
    generatingTestData = false;
  }

  async function loadResources() {
    try {
      const res = await GetConfiguredResources();
      clusters = (res.k8s || []).map((k: any) => k.name || k.context);
    } catch (_) {}
  }

  async function saveK8sSettings() {
    if (!selectedSuite) return;
    try {
      await UpdateTestSuiteK8s(selectedSuite.id, k8sCluster, k8sNamespace, k8sPod);
      selectedSuite = await GetTestSuite(selectedSuite.id);
      showK8sForm = false;
      showToast('K8s pod settings saved', 'success');
    } catch (e: any) {
      showToast('Failed to save K8s settings: ' + (e?.message || e), 'error');
    }
  }

  function openK8sForm() {
    if (!selectedSuite) return;
    k8sCluster = selectedSuite.k8s_cluster || '';
    k8sNamespace = selectedSuite.k8s_namespace || '';
    k8sPod = selectedSuite.k8s_pod || '';
    showK8sForm = true;
  }

  function openAuthForm() {
    if (!selectedSuite) return;
    const auth = selectedSuite.auth;
    authStrategy = auth ? auth.strategy || 'none' : 'none';
    authToken = '';
    oidcProvider = auth?.provider || '';
    oidcScopes = auth?.scopes || 'openid';
    resetNewUserForm();
    showUserManager = (auth?.users?.length > 0);
    // Load OIDC providers if needed
    GetAuthProviders().then((p: any[]) => { authProviders = p || []; }).catch(() => {});
    showAuthForm = true;
  }

  async function toggleHistory() {
    if (showHistory) { showHistory = false; selectedRun = null; return; }
    if (!selectedSuite) return;
    showHistory = true;
    loadingHistory = true;
    try {
      runHistory = (await ListTestSuiteRuns(selectedSuite.id)) || [];
    } catch (e: any) {
      showToast('Failed to load run history: ' + (e?.message || e), 'error');
      runHistory = [];
    }
    loadingHistory = false;
  }

  async function viewRun(runId: string) {
    loadingRun = true;
    try {
      selectedRun = await GetTestSuiteRun(runId);
    } catch (e: any) {
      showToast('Failed to load run details: ' + (e?.message || e), 'error');
    }
    loadingRun = false;
  }

  async function deleteRun(runId: string) {
    try {
      await DeleteTestSuiteRun(runId);
      runHistory = runHistory.filter(r => r.id !== runId);
      if (selectedRun && selectedRun.id === runId) selectedRun = null;
      showToast('Run record deleted', 'success');
    } catch (e: any) {
      showToast('Failed to delete run: ' + (e?.message || e), 'error');
    }
  }

  function formatRunDate(iso: string): string {
    if (!iso) return '—';
    const d = new Date(iso);
    return d.toLocaleDateString(undefined, { month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit' });
  }

  function formatDuration(ms: number): string {
    if (ms < 1000) return ms + 'ms';
    return (ms / 1000).toFixed(1) + 's';
  }

  async function saveAuthSettings() {
    if (!selectedSuite) return;
    try {
      let tokenArg = authToken;
      if (authStrategy === 'oidc') {
        // Pack provider|scopes into the token field for OIDC
        tokenArg = oidcProvider + '|' + oidcScopes;
      }
      await UpdateTestSuiteAuth(selectedSuite.id, authStrategy, tokenArg);
      selectedSuite = await GetTestSuite(selectedSuite.id);
      showAuthForm = false;
      authToken = '';
      const msg = authStrategy === 'oidc'
        ? 'OIDC auth configured — token will be acquired at runtime'
        : 'Auth settings saved and injected into all steps';
      showToast(msg, 'success');
    } catch (e: any) {
      showToast('Failed to save auth settings: ' + (e?.message || e), 'error');
    }
  }

  function getAuthLabel(auth) {
    if (!auth || !auth.strategy || auth.strategy === 'none') return '';
    if (auth.users && auth.users.length > 0) return '👥 Multi-User (' + auth.users.length + ')';
    if (auth.strategy === 'oidc') return '🔐 OIDC' + (auth.provider ? ' (' + auth.provider + ')' : '');
    if (auth.strategy === 'bearer') return '🔑 Bearer Token';
    if (auth.strategy === 'basic') return '🔑 Basic Auth';
    if (auth.strategy === 'apikey') return '🔑 API Key';
    if (auth.strategy === 'mfa_interactive') return '🔐 MFA Interactive';
    return '🔑 ' + auth.strategy;
  }

  // --- Multi-User Auth Management ---
  function resetNewUserForm() {
    newUserName = '';
    newUserStrategy = 'oidc';
    newUserProvider = '';
    newUserScopes = 'openid';
    newUserCredentialRef = '';
    newUserToken = '';
    newUserDescription = '';
    editingUser = null;
  }

  async function addAuthUser() {
    if (!selectedSuite || !newUserName.trim()) return;
    savingUser = true;
    try {
      if (editingUser) {
        await UpdateTestSuiteAuthUser(selectedSuite.id, editingUser, newUserStrategy, newUserProvider, newUserScopes, newUserCredentialRef, newUserToken, newUserDescription);
        showToast(`User "${editingUser}" updated`, 'success');
      } else {
        await AddTestSuiteAuthUser(selectedSuite.id, newUserName.trim(), newUserStrategy, newUserProvider, newUserScopes, newUserCredentialRef, newUserToken, newUserDescription);
        showToast(`User "${newUserName.trim()}" added`, 'success');
      }
      selectedSuite = await GetTestSuite(selectedSuite.id);
      resetNewUserForm();
    } catch (e: any) {
      showToast((e?.message || e), 'error');
    }
    savingUser = false;
  }

  async function removeAuthUser(name: string) {
    if (!selectedSuite) return;
    try {
      await RemoveTestSuiteAuthUser(selectedSuite.id, name);
      selectedSuite = await GetTestSuite(selectedSuite.id);
      showToast(`User "${name}" removed`, 'success');
    } catch (e: any) {
      showToast((e?.message || e), 'error');
    }
  }

  function startEditUser(u: any) {
    editingUser = u.name;
    newUserName = u.name;
    newUserStrategy = u.strategy || 'oidc';
    newUserProvider = u.provider || '';
    newUserScopes = u.scopes || 'openid';
    newUserCredentialRef = u.credential_ref || '';
    newUserToken = u.token || '';
    newUserDescription = u.description || '';
    showUserManager = true;
  }

  async function setDefaultUser(name: string) {
    if (!selectedSuite) return;
    try {
      await SetTestSuiteDefaultUser(selectedSuite.id, name);
      selectedSuite = await GetTestSuite(selectedSuite.id);
      showToast(`Default user set to "${name}"`, 'success');
    } catch (e: any) {
      showToast((e?.message || e), 'error');
    }
  }

  async function setCaseUser(caseId: string, userName: string) {
    if (!selectedSuite) return;
    try {
      await SetTestCaseAuthUser(selectedSuite.id, caseId, userName);
      selectedSuite = await GetTestSuite(selectedSuite.id);
    } catch (e: any) {
      showToast((e?.message || e), 'error');
    }
  }

  // --- MFA Session Management ---
  async function loadMFASessions() {
    mfaLoading = true;
    try {
      mfaSessions = (await ListMFASessions()) || [];
    } catch (e: any) {
      showToast('Failed to load MFA sessions: ' + (e?.message || e), 'error');
      mfaSessions = [];
    }
    mfaLoading = false;
  }

  async function openMFAPanel() {
    showMFAPanel = true;
    await loadMFASessions();
  }

  async function removeMFASession(domain: string, provider: string) {
    try {
      await DeleteMFASession(domain, provider);
      showToast('MFA session removed', 'success');
      await loadMFASessions();
    } catch (e: any) {
      showToast('Failed to remove session: ' + (e?.message || e), 'error');
    }
  }

  async function launchMFALogin() {
    if (!mfaLoginURL) { showToast('Login URL is required', 'error'); return; }
    mfaLaunching = true;
    showToast('Opening browser for MFA login — complete authentication in the browser window...', 'info');
    try {
      const result = await StartMFALogin(
        mfaLoginURL, mfaProvider, mfaType, mfaSuccessPattern, mfaUsername, mfaTimeoutSec, mfaSessionTTL
      );
      if (result.success) {
        showToast('MFA login completed — session saved for reuse', 'success');
        await loadMFASessions();
        // Clear form
        mfaLoginURL = ''; mfaProvider = ''; mfaType = ''; mfaSuccessPattern = ''; mfaUsername = '';
      } else {
        showToast('MFA login failed: ' + (result.error || 'timeout'), 'error');
      }
    } catch (e: any) {
      showToast('MFA login failed: ' + (e?.message || e), 'error');
    }
    mfaLaunching = false;
  }

  function isWriteMethod(method) {
    return method === 'POST' || method === 'PUT' || method === 'PATCH';
  }

  function startEditStep(caseIdx: number, stepIdx: number, step: any) {
    const key = `${caseIdx}-${stepIdx}`;
    // Initialize editable headers from current step
    const headers = step.headers ? Object.entries(step.headers).map(([k, v]) => ({key: k, val: v as string})) : [];
    if (headers.length === 0) headers.push({key: '', val: ''});
    editHeaders[key] = headers;
    editHeaders = editHeaders;
    // Initialize editable payload
    editPayload[key] = step.payload ? formatJson(step.payload) : '';
    editPayload = editPayload;
    editPayloadError[key] = '';
    editPayloadError = editPayloadError;
    editingSteps.add(key);
    editingSteps = editingSteps;
  }

  function cancelEditStep(caseIdx: number, stepIdx: number) {
    const key = `${caseIdx}-${stepIdx}`;
    editingSteps.delete(key);
    editingSteps = editingSteps;
    delete editHeaders[key];
    delete editPayload[key];
    delete editPayloadError[key];
  }

  function addHeaderRow(key: string) {
    editHeaders[key] = [...(editHeaders[key] || []), {key: '', val: ''}];
    editHeaders = editHeaders;
  }

  function removeHeaderRow(key: string, idx: number) {
    editHeaders[key] = editHeaders[key].filter((_, i) => i !== idx);
    editHeaders = editHeaders;
  }

  function validatePayloadJson(key: string) {
    const val = editPayload[key];
    if (!val || val.trim() === '') {
      editPayloadError[key] = '';
      editPayloadError = editPayloadError;
      return true;
    }
    try {
      JSON.parse(val);
      editPayloadError[key] = '';
      editPayloadError = editPayloadError;
      return true;
    } catch (e) {
      editPayloadError[key] = 'Invalid JSON';
      editPayloadError = editPayloadError;
      return false;
    }
  }

  async function saveStepDetails(caseIdx: number, stepIdx: number) {
    if (!selectedSuite) return;
    const key = `${caseIdx}-${stepIdx}`;
    if (!validatePayloadJson(key)) return;

    savingStep[key] = true;
    savingStep = savingStep;
    try {
      // Build headers JSON from editable rows (skip empty rows)
      const hdrRows = (editHeaders[key] || []).filter(h => h.key.trim() !== '');
      const hdrObj: Record<string, string> = {};
      hdrRows.forEach(h => { hdrObj[h.key.trim()] = h.val; });
      const headersJSON = Object.keys(hdrObj).length > 0 ? JSON.stringify(hdrObj) : '';

      const payloadVal = (editPayload[key] || '').trim();
      const payloadJSON = payloadVal || '';

      await UpdateTestStepDetails(selectedSuite.id, caseIdx, stepIdx, headersJSON, payloadJSON, '');
      selectedSuite = await GetTestSuite(selectedSuite.id);
      editingSteps.delete(key);
      editingSteps = editingSteps;
      showToast('Step details saved', 'success');
    } catch (e: any) {
      showToast('Failed to save step: ' + (e?.message || e), 'error');
    }
    savingStep[key] = false;
    savingStep = savingStep;
  }

  function toggleCaseExpand(caseId: string) {
    if (expandedCaseIds.has(caseId)) {
      expandedCaseIds.delete(caseId);
    } else {
      expandedCaseIds.add(caseId);
    }
    expandedCaseIds = expandedCaseIds; // trigger reactivity
  }

  function formatJson(val: any): string {
    if (!val) return '';
    if (typeof val === 'string') return val;
    try { return JSON.stringify(val, null, 2); } catch { return String(val); }
  }

  function hasDetails(tc: any): boolean {
    if (tc.parameters && tc.parameters.length > 0) return true;
    if (tc.request_body) return true;
    const step = tc.steps?.[0];
    if (!step) return false;
    if (step.headers && Object.keys(step.headers).length > 0) return true;
    if (step.payload) return true;
    if (step.query_params && Object.keys(step.query_params).length > 0) return true;
    return false;
  }

  onMount(async () => {
    await loadResources();
    await load();
    // Load available AI models from LLM profiles
    try {
      const profiles = await LLMGetProfiles();
      aiModels = (profiles || []).map((p: any) => p.model).filter(Boolean);
    } catch (_) {
      aiModels = [];
    }
    EventsOn('testsuite:progress', (ev: any) => {
      if (selectedSuite && ev?.suite_id === selectedSuite.id) {
        runProgress = {
          current: ev.current || 0,
          total: ev.total || 0,
          caseTitle: ev.case_title || '',
          caseStatus: ev.status || '',
        };
      }
    });
  });

  onDestroy(() => {
    EventsOff('testsuite:progress');
  });
</script>

<div class="panel">
  <!-- Toast notifications -->
  {#if toasts.length > 0}
    <div class="toast-container">
      {#each toasts as toast (toast.id)}
        <div class="toast toast-{toast.type}" role="button" tabindex="0" on:click={() => dismissToast(toast.id)} on:keydown={(e) => e.key === 'Enter' && dismissToast(toast.id)}>
          <span class="toast-icon">{toast.type === 'success' ? '✓' : toast.type === 'error' ? '✗' : 'ℹ'}</span>
          <span class="toast-msg">{toast.message}</span>
          <button class="toast-close">✕</button>
        </div>
      {/each}
    </div>
  {/if}

  <div class="header">
    <h2>Test Suites</h2>
    <div class="actions">
      <select class="filter-select" bind:value={filterCategory}>
        <option value="">All Categories</option>
        <option value="api_lifecycle">API Lifecycle</option>
        <option value="api">API</option>
        <option value="ui">UI</option>
        <option value="e2e">E2E</option>
        <option value="custom">Custom</option>
      </select>
      <button class="btn primary" on:click={() => showGenerate = !showGenerate}>
        {showGenerate ? '✕ Cancel' : '+ From OpenAPI'}
      </button>
      <button class="btn" on:click={load}>↻</button>
    </div>
  </div>

  {#if showGenerate}
    <div class="generate-form">
      <h3>Generate Lifecycle Suites from OpenAPI / Swagger</h3>
      <p class="hint">Enter the URL of your OpenAPI (v3) or Swagger (v2) spec. Lifecycle suites (Create→Get→Update→Delete) will be auto-generated for each CRUD resource.</p>
      <div class="form-row">
        <input type="text" class="input" bind:value={specURLInput} placeholder="https://petstore.swagger.io/v2/swagger.json" />
        <button class="btn primary" on:click={generateFromSpec} disabled={generating || !specURLInput}>
          {generating ? 'Generating...' : 'Generate'}
        </button>
      </div>
    </div>
  {/if}

  <div class="content">
    <!-- Suite list -->
    <div class="suite-list">
      {#if loading}
        <p class="empty">Loading suites...</p>
      {:else if filteredSuites.length === 0}
        <p class="empty">No test suites yet. Generate from an OpenAPI spec or create manually.</p>
      {:else}
        {#each paginatedSuites as suite}
          <div class="suite-card-wrap">
            <button class="suite-card" class:selected={selectedSuite && selectedSuite.id === suite.id} on:click={() => selectSuite(suite.id)}>
              <div class="suite-top">
                <span class="cat-badge" style="background:{CATEGORY_COLORS[suite.category] || '#64748b'}">{suite.category}</span>
                <span class="status-dot" style="background:{STATUS_COLORS[suite.status] || '#64748b'}"></span>
              </div>
              <div class="suite-name">{suite.name}</div>
              <div class="suite-meta">
                {suite.case_count} cases
                {#if suite.k8s_cluster}
                  &nbsp;• ☸ {suite.k8s_cluster}
                {/if}
              </div>
            </button>
            {#if deleteConfirmId === suite.id}
              <div class="delete-confirm">
                <span>Delete this suite?</span>
                <button class="btn danger sm" on:click={() => deleteSuite(suite.id)}>Yes, Delete</button>
                <button class="btn sm" on:click={cancelDelete}>Cancel</button>
              </div>
            {:else}
              <button class="suite-delete-btn" on:click|stopPropagation={() => confirmDelete(suite.id)} title="Delete suite">✕</button>
            {/if}
          </div>
        {/each}
        {#if filteredSuites.length > suitePageSize}
          <div class="pagination">
            <button class="page-btn" disabled={suitePage <= 1} on:click={() => suitePage--}>← Prev</button>
            <span class="page-info">{suitePage}/{suiteTotalPages}</span>
            <button class="page-btn" disabled={suitePage >= suiteTotalPages} on:click={() => suitePage++}>Next →</button>
          </div>
        {/if}
      {/if}
    </div>

    <!-- Suite detail -->
    <div class="suite-detail">
      {#if selectedSuite}
        <div class="detail-header">
          <div>
            <h3>{selectedSuite.name}</h3>
            <p class="desc">{selectedSuite.description}</p>
            <div class="detail-meta">
              <span class="cat-badge" style="background:{CATEGORY_COLORS[selectedSuite.category] || '#64748b'}">{selectedSuite.category}</span>
              <span class="status-badge" style="color:{STATUS_COLORS[selectedSuite.status] || '#64748b'}">{selectedSuite.status}</span>
              {#if selectedSuite.base_url}
                <span class="url">{selectedSuite.base_url}</span>
              {/if}
              {#if selectedSuite.k8s_cluster}
                <span class="k8s-badge">☸ {selectedSuite.k8s_cluster}/{selectedSuite.k8s_namespace || 'default'}/{selectedSuite.k8s_pod}</span>
              {/if}
              {#if selectedSuite.auth && selectedSuite.auth.strategy && selectedSuite.auth.strategy !== 'none'}
                <span class="auth-badge">{getAuthLabel(selectedSuite.auth)}</span>
              {/if}
            </div>
          </div>
          <div class="detail-actions">
            <button class="btn success" on:click={runSuite} disabled={running}>
              {running ? '⟳ Running...' : '▶ Run Suite'}
            </button>
            <button class="btn primary" on:click={createJob}>⚡ Create Job</button>
            <button class="btn ai" on:click={generateTestData} disabled={generatingTestData}>
              {generatingTestData ? '⟳ Generating...' : '🤖 Generate Test Data'}
            </button>
            {#if aiModels.length > 0}
              <select class="model-select" bind:value={selectedModel}>
                <option value="">Default model</option>
                {#each aiModels as m}
                  <option value={m}>{m}</option>
                {/each}
              </select>
            {/if}
            <button class="btn sm" class:active={showPromptEditor} on:click={() => showPromptEditor = !showPromptEditor} title="Custom AI instructions">
              ✏️ Prompt
            </button>
            <button class="btn" on:click={openK8sForm}>☸ Attach Pod</button>
            <button class="btn" on:click={openAuthForm}>🔑 Auth</button>
            <button class="btn" class:active={showHistory} on:click={toggleHistory}>📋 History</button>
            {#if deleteConfirmId === selectedSuite.id}
              <span class="inline-confirm">
                Delete?
                <button class="btn danger sm" on:click={() => deleteSuite(selectedSuite.id)}>Yes</button>
                <button class="btn sm" on:click={cancelDelete}>No</button>
              </span>
            {:else}
              <button class="btn danger" on:click={() => confirmDelete(selectedSuite.id)}>🗑 Delete</button>
            {/if}
          </div>
        </div>

        {#if showPromptEditor}
          <div class="prompt-editor">
            <div class="prompt-editor-header">
              <span>🤖 AI System Prompt — Custom Instructions</span>
              <button class="btn sm" on:click={() => { customSystemPrompt = ''; }}>Clear</button>
            </div>
            <textarea
              class="prompt-textarea"
              bind:value={customSystemPrompt}
              placeholder="Add custom instructions for test data generation, e.g.:
• This is a pet store API — use pet names like 'Buddy', 'Max', breeds like 'Golden Retriever'
• For the create→read→update→delete lifecycle, use petId=42 consistently
• Include pagination params: page=1, limit=20 for list endpoints
• Use OAuth2 Bearer tokens in Authorization headers
• Generate edge-case data: empty strings, very long names, special characters"
              rows="5"
            ></textarea>
          </div>
        {/if}

        {#if running && runProgress.total > 0}
          <div class="run-progress">
            <div class="run-progress-header">
              <span>Running: {runProgress.current} / {runProgress.total} cases</span>
              <span class="run-progress-pct">{Math.round((runProgress.current / runProgress.total) * 100)}%</span>
            </div>
            <div class="run-progress-bar">
              <div class="run-progress-fill" style="width:{(runProgress.current / runProgress.total) * 100}%"></div>
            </div>
            {#if runProgress.caseTitle}
              <div class="run-progress-case">
                {#if runProgress.caseStatus === 'running'}⟳{:else if runProgress.caseStatus === 'passed'}✓{:else if runProgress.caseStatus === 'failed'}✗{:else}⏭{/if}
                {runProgress.caseTitle}
              </div>
            {/if}
          </div>
        {/if}

        {#if showK8sForm}
          <div class="k8s-form">
            <h4>Attach K8s Pod for Log Capture</h4>
            <div class="form-grid">
              <label>
                Cluster
                <select class="input" bind:value={k8sCluster}>
                  <option value="">None</option>
                  {#each clusters as c}
                    <option value={c}>{c}</option>
                  {/each}
                </select>
              </label>
              <label>
                Namespace
                <input class="input" type="text" bind:value={k8sNamespace} placeholder="default" />
              </label>
              <label>
                Pod name / prefix
                <input class="input" type="text" bind:value={k8sPod} placeholder="my-service-abc123" />
              </label>
            </div>
            <div class="form-row">
              <button class="btn primary" on:click={saveK8sSettings}>Save</button>
              <button class="btn" on:click={() => showK8sForm = false}>Cancel</button>
            </div>
          </div>
        {/if}

        {#if showAuthForm}
          <div class="auth-form">
            <h4>🔑 Authentication Configuration</h4>
            <p class="auth-hint">Configure auth credentials for all test cases in this suite. The Authorization header will be injected into every test step.</p>
            <div class="form-grid auth-grid">
              <label>
                Auth Strategy
                <select class="input" bind:value={authStrategy}>
                  <option value="none">None</option>
                  <option value="oidc">OIDC (Entra / Keycloak / Generic)</option>
                  <option value="bearer">Bearer Token (JWT / OAuth2)</option>
                  <option value="basic">Basic Auth</option>
                  <option value="apikey">API Key</option>
                  <option value="mfa_interactive">MFA Interactive (Browser)</option>
                </select>
              </label>
              {#if authStrategy === 'oidc'}
                <label>
                  OIDC Provider
                  <select class="input" bind:value={oidcProvider}>
                    <option value="">Default</option>
                    {#each authProviders.filter(p => p.type === 'oidc') as p}
                      <option value={p.id}>{p.name}</option>
                    {/each}
                  </select>
                </label>
                <label>
                  Scopes
                  <input class="input" type="text" bind:value={oidcScopes} placeholder="openid profile api://your-client-id/.default" />
                  <span class="field-hint">Space-separated OIDC scopes (e.g. openid, api://client-id/.default)</span>
                </label>
                <div class="span2 oidc-info-box">
                  <p class="auth-hint">OIDC acquires a fresh token at runtime using the configured provider's client credentials flow. No static token is needed — the token is fetched automatically each time the suite runs.</p>
                  {#if authProviders.filter(p => p.type === 'oidc').length === 0}
                    <p class="auth-hint" style="color: #fbbf24;">⚠ No OIDC providers configured. Add Entra, Keycloak, or Generic OIDC in Settings → Auth.</p>
                  {/if}
                </div>
              {:else if authStrategy === 'bearer'}
                <label class="span2">
                  Bearer Token
                  <input class="input" type="password" bind:value={authToken} placeholder="eyJhbGciOiJSUzI1NiIs..." />
                </label>
              {:else if authStrategy === 'basic'}
                <label class="span2">
                  Base64 Encoded Credentials
                  <input class="input" type="password" bind:value={authToken} placeholder="dXNlcm5hbWU6cGFzc3dvcmQ=" />
                  <span class="field-hint">Base64 of username:password</span>
                </label>
              {:else if authStrategy === 'apikey'}
                <label class="span2">
                  API Key
                  <input class="input" type="password" bind:value={authToken} placeholder="your-api-key" />
                </label>
              {:else if authStrategy === 'mfa_interactive'}
                <div class="span2 mfa-hint-box">
                  <p class="auth-hint">MFA Interactive opens a real browser window so you can complete MFA (push, TOTP, RSA, SMS). The session is saved and reused until it expires.</p>
                  <button class="btn primary" on:click={openMFAPanel}>🔐 Manage MFA Sessions</button>
                </div>
              {/if}
            </div>
            <div class="form-row">
              <button class="btn primary" on:click={saveAuthSettings} disabled={authStrategy !== 'none' && authStrategy !== 'mfa_interactive' && authStrategy !== 'oidc' && !authToken}>Save Auth</button>
              <button class="btn" on:click={() => { showUserManager = !showUserManager; if (showUserManager) GetAuthProviders().then((p) => { authProviders = p || []; }).catch(() => {}); }}>
                👥 {showUserManager ? 'Hide' : 'Manage'} Users ({selectedSuite?.auth?.users?.length || 0})
              </button>
              <button class="btn" on:click={() => showAuthForm = false}>Cancel</button>
            </div>
            {#if selectedSuite.auth && selectedSuite.auth.strategy && selectedSuite.auth.strategy !== 'none'}
              <div class="current-auth">
                <span class="detail-title">Current Auth</span>
                <div class="kv-table">
                  <div class="kv-row">
                    <span class="kv-key">Strategy</span>
                    <span class="kv-val">{selectedSuite.auth.strategy}</span>
                  </div>
                  {#if selectedSuite.auth.strategy === 'oidc'}
                    <div class="kv-row">
                      <span class="kv-key">Provider</span>
                      <span class="kv-val">{selectedSuite.auth.provider || 'default'}</span>
                    </div>
                    <div class="kv-row">
                      <span class="kv-key">Scopes</span>
                      <span class="kv-val">{selectedSuite.auth.scopes || 'openid'}</span>
                    </div>
                  {/if}
                  <div class="kv-row">
                    <span class="kv-key">Injection</span>
                    <span class="kv-val">{selectedSuite.auth.token_injection || 'header'}</span>
                  </div>
                </div>
              </div>
            {/if}

            <!-- Multi-User Manager -->
            {#if showUserManager}
              <div class="user-manager">
                <h5>👥 Auth User Profiles</h5>
                <p class="auth-hint">Define named user personas (admin, viewer, service-account). Each test case can run as a different user. Tokens are acquired at runtime for OIDC users.</p>

                <!-- Existing users -->
                {#if selectedSuite?.auth?.users?.length > 0}
                  <div class="user-list">
                    {#each selectedSuite.auth.users as u}
                      <div class="user-card" class:is-default={selectedSuite.auth.default_user === u.name}>
                        <div class="user-card-header">
                          <span class="user-name">{u.name}</span>
                          <span class="user-strategy-badge">{u.strategy}</span>
                          {#if selectedSuite.auth.default_user === u.name}
                            <span class="default-badge">default</span>
                          {/if}
                        </div>
                        {#if u.description}
                          <span class="user-desc">{u.description}</span>
                        {/if}
                        {#if u.provider}
                          <span class="user-detail">Provider: {u.provider}{u.scopes ? ' · ' + u.scopes : ''}</span>
                        {/if}
                        <div class="user-actions">
                          <button class="btn-sm" on:click={() => startEditUser(u)}>✎</button>
                          {#if selectedSuite.auth.default_user !== u.name}
                            <button class="btn-sm" on:click={() => setDefaultUser(u.name)} title="Set as default">⭐</button>
                          {/if}
                          <button class="btn-sm danger" on:click={() => removeAuthUser(u.name)} title="Remove">✕</button>
                        </div>
                      </div>
                    {/each}
                  </div>
                {/if}

                <!-- Add/Edit user form -->
                <div class="user-form">
                  <h6>{editingUser ? `Edit "${editingUser}"` : 'Add User'}</h6>
                  <div class="form-grid user-grid">
                    <label>
                      Name <span class="required">*</span>
                      <input class="input" type="text" bind:value={newUserName} placeholder="admin, viewer, svc-account..." disabled={!!editingUser} />
                    </label>
                    <label>
                      Strategy
                      <select class="input" bind:value={newUserStrategy}>
                        <option value="oidc">OIDC</option>
                        <option value="bearer">Bearer Token</option>
                        <option value="basic">Basic Auth</option>
                        <option value="apikey">API Key</option>
                      </select>
                    </label>
                    {#if newUserStrategy === 'oidc'}
                      <label>
                        Provider
                        <select class="input" bind:value={newUserProvider}>
                          <option value="">Default</option>
                          {#each authProviders.filter(p => p.type === 'oidc') as p}
                            <option value={p.id}>{p.name}</option>
                          {/each}
                        </select>
                      </label>
                      <label>
                        Scopes
                        <input class="input" type="text" bind:value={newUserScopes} placeholder="openid api://..." />
                      </label>
                    {:else}
                      <label class="span2">
                        {newUserStrategy === 'basic' ? 'Base64 Credentials' : newUserStrategy === 'bearer' ? 'Bearer Token' : 'API Key'}
                        <input class="input" type="password" bind:value={newUserToken}
                          placeholder={newUserStrategy === 'basic' ? 'dXNlcjpwYXNz' : newUserStrategy === 'bearer' ? 'eyJhbG...' : 'key-value'} />
                      </label>
                    {/if}
                    <label class="span2">
                      Description
                      <input class="input" type="text" bind:value={newUserDescription} placeholder="Role or purpose of this user..." />
                    </label>
                  </div>
                  <div class="form-row">
                    <button class="btn primary" on:click={addAuthUser} disabled={savingUser || !newUserName.trim()}>
                      {savingUser ? '...' : editingUser ? 'Update User' : 'Add User'}
                    </button>
                    {#if editingUser}
                      <button class="btn" on:click={resetNewUserForm}>Cancel Edit</button>
                    {/if}
                  </div>
                </div>
              </div>
            {/if}
          </div>
        {/if}

        <!-- MFA Session Management Panel -->
        {#if showMFAPanel}
          <div class="mfa-panel">
            <div class="mfa-header">
              <h4>🔐 MFA Session Management</h4>
              <button class="btn-icon" on:click={() => showMFAPanel = false} title="Close">✕</button>
            </div>
            <p class="auth-hint">Launch a visible browser to complete MFA login. The authenticated session is saved and reused for subsequent UI tests until it expires.</p>

            <div class="mfa-login-form">
              <h5>New MFA Login</h5>
              <div class="form-grid mfa-grid">
                <label>
                  Login URL <span class="required">*</span>
                  <input class="input" type="text" bind:value={mfaLoginURL} placeholder="https://login.example.com" />
                </label>
                <label>
                  Auth Provider
                  <input class="input" type="text" bind:value={mfaProvider} placeholder="entra, okta, keycloak..." />
                </label>
                <label>
                  MFA Type
                  <select class="input" bind:value={mfaType}>
                    <option value="">Auto-detect</option>
                    <option value="totp">TOTP (Authenticator App)</option>
                    <option value="push">Push Notification</option>
                    <option value="rsa">RSA SecurID</option>
                    <option value="sms">SMS Code</option>
                  </select>
                </label>
                <label>
                  Username
                  <input class="input" type="text" bind:value={mfaUsername} placeholder="user@example.com" />
                </label>
                <label>
                  Success URL Pattern
                  <input class="input" type="text" bind:value={mfaSuccessPattern} placeholder="/dashboard, /home (optional)" />
                  <span class="field-hint">URL substring that indicates login completed</span>
                </label>
                <label>
                  Timeout (seconds)
                  <input class="input" type="number" bind:value={mfaTimeoutSec} min="30" max="600" />
                </label>
                <label>
                  Session TTL (hours)
                  <input class="input" type="number" bind:value={mfaSessionTTL} min="1" max="72" />
                  <span class="field-hint">How long before session expires</span>
                </label>
              </div>
              <div class="form-row">
                <button class="btn primary" on:click={launchMFALogin} disabled={!mfaLoginURL || mfaLaunching}>
                  {mfaLaunching ? '⏳ Waiting for MFA...' : '🌐 Launch Browser for MFA Login'}
                </button>
              </div>
            </div>

            <div class="mfa-sessions-list">
              <h5>Active Sessions</h5>
              {#if mfaLoading}
                <p class="mfa-loading">Loading sessions...</p>
              {:else if mfaSessions.length === 0}
                <p class="mfa-empty">No active MFA sessions. Launch a browser login above to create one.</p>
              {:else}
                <div class="mfa-session-cards">
                  {#each mfaSessions as session}
                    <div class="mfa-session-card">
                      <div class="mfa-session-info">
                        <span class="mfa-domain">{session.domain}</span>
                        {#if session.auth_provider}
                          <span class="mfa-badge provider">{session.auth_provider}</span>
                        {/if}
                        {#if session.mfa_type}
                          <span class="mfa-badge type">{session.mfa_type}</span>
                        {/if}
                        {#if session.username}
                          <span class="mfa-user">{session.username}</span>
                        {/if}
                      </div>
                      <div class="mfa-session-meta">
                        <span class="mfa-time" title="Expires at {session.expires_at}">⏱ {session.remaining_min}m remaining</span>
                        <button class="btn-icon danger" on:click={() => removeMFASession(session.domain, session.auth_provider)} title="Remove session">🗑</button>
                      </div>
                    </div>
                  {/each}
                </div>
              {/if}
              <div class="form-row">
                <button class="btn" on:click={loadMFASessions}>↻ Refresh</button>
              </div>
            </div>
          </div>
        {/if}

        <!-- Run History -->
        {#if showHistory}
          <div class="history-panel">
            <div class="history-header">
              <h4>📋 Run History</h4>
              {#if runHistory.length > 0}
                <span class="history-count">{runHistory.length} run{runHistory.length !== 1 ? 's' : ''}</span>
              {/if}
            </div>
            {#if loadingHistory}
              <p class="history-loading">Loading history...</p>
            {:else if runHistory.length === 0}
              <p class="history-empty">No runs yet. Click "▶ Run Suite" to execute this suite.</p>
            {:else}
              <div class="history-layout">
                <div class="history-list">
                  {#each paginatedHistory as run}
                    <button class="history-row" class:selected={selectedRun && selectedRun.id === run.id} on:click={() => viewRun(run.id)}>
                      <span class="history-status" style="color:{STATUS_COLORS[run.status] || '#64748b'}">
                        {run.status === 'passed' ? '✓' : run.status === 'failed' ? '✗' : '⟳'}
                      </span>
                      <div class="history-info">
                        <span class="history-date">{formatRunDate(run.started_at)}</span>
                        <span class="history-stats">
                          <span class="stat-pass">{run.passed}✓</span>
                          <span class="stat-fail">{run.failed}✗</span>
                          {#if run.skipped > 0}<span class="stat-skip">{run.skipped}○</span>{/if}
                          <span class="stat-dur">{formatDuration(run.duration_ms)}</span>
                        </span>
                      </div>
                      <button class="history-del" title="Delete run" on:click|stopPropagation={() => deleteRun(run.id)}>✕</button>
                    </button>
                  {/each}
                  {#if runHistory.length > histPageSize}
                    <div class="pagination">
                      <button class="page-btn" disabled={histPage <= 1} on:click={() => histPage--}>←</button>
                      <span class="page-info">{histPage}/{histTotalPages}</span>
                      <button class="page-btn" disabled={histPage >= histTotalPages} on:click={() => histPage++}>→</button>
                    </div>
                  {/if}
                </div>
                {#if selectedRun}
                  <div class="history-detail">
                    {#if loadingRun}
                      <p class="history-loading">Loading...</p>
                    {:else}
                      <div class="run-detail-header">
                        <span class="run-status-lg" style="color:{STATUS_COLORS[selectedRun.status] || '#64748b'}">{selectedRun.status?.toUpperCase()}</span>
                        <span class="run-date-lg">{formatRunDate(selectedRun.started_at)}</span>
                        <span class="run-dur-lg">{formatDuration(selectedRun.duration_ms)}</span>
                      </div>
                      <div class="run-results-list">
                        {#each selectedRun.case_results || [] as cr}
                          <div class="result-case" class:pass={cr.status === 'passed'} class:fail={cr.status === 'failed'} class:skip={cr.status === 'skipped'}>
                            <span class="result-icon">{cr.status === 'passed' ? '✓' : cr.status === 'failed' ? '✗' : '○'}</span>
                            <span class="result-title">{cr.case_title}</span>
                            <span class="result-time">{cr.duration_ms}ms</span>
                            {#if cr.error}
                              <span class="result-err">{cr.error}</span>
                            {/if}
                          </div>
                        {/each}
                      </div>
                      {#if selectedRun.pod_logs}
                        <details class="pod-logs">
                          <summary>☸ Pod Logs</summary>
                          <pre>{selectedRun.pod_logs}</pre>
                        </details>
                      {/if}
                    {/if}
                  </div>
                {:else}
                  <div class="history-detail">
                    <p class="history-empty">Select a run to view details</p>
                  </div>
                {/if}
              </div>
            {/if}
          </div>
        {/if}

        <!-- Test cases list -->
        <div class="cases-section">
          <h4>Test Cases ({selectedSuite.cases?.length || 0})</h4>
          <div class="case-list">
            {#each selectedSuite.cases || [] as tc, idx}
              <div class="case-card" class:expanded={expandedCaseIds.has(tc.id)}>
                <button class="case-header" on:click={() => toggleCaseExpand(tc.id)}>
                  <span class="case-num">{idx + 1}</span>
                  <div class="case-info">
                    <span class="case-title">{tc.title}</span>
                    {#if tc.auth_user}
                      <span class="case-user-badge">👤 {tc.auth_user}</span>
                    {/if}
                    {#if tc.steps && tc.steps.length > 0 && tc.steps[0].method}
                      <span class="case-method" style="color:{METHOD_COLORS[tc.steps[0].method] || '#94a3b8'}">{tc.steps[0].method}</span>
                      <span class="case-url">{tc.steps[0].url || ''}</span>
                    {:else if tc.steps && tc.steps.length > 0}
                      <span class="case-action-text">{tc.steps[0].action}</span>
                    {/if}
                  </div>
                  <span class="case-expand-icon">{expandedCaseIds.has(tc.id) ? '▾' : '▸'}</span>
                </button>

                {#if expandedCaseIds.has(tc.id)}
                  <div class="case-detail">
                    <!-- Per-case user assignment -->
                    {#if selectedSuite?.auth?.users?.length > 0}
                      <div class="case-user-row">
                        <span class="case-user-label">Run as:</span>
                        <select class="input case-user-select" value={tc.auth_user || ''}
                          on:change={(e) => { const sel = e.currentTarget; setCaseUser(tc.id, sel.value); }}>
                          <option value="">Default ({selectedSuite.auth.default_user || '—'})</option>
                          {#each selectedSuite.auth.users as u}
                            <option value={u.name}>{u.name} ({u.strategy})</option>
                          {/each}
                        </select>
                      </div>
                    {/if}
                    <!-- Steps overview -->
                    {#each tc.steps || [] as step, stepIdx}
                      {@const editKey = `${idx}-${stepIdx}`}
                      {@const isEditing = editingSteps.has(editKey)}
                      <div class="step-block">
                        <div class="step-row-top">
                          <span class="step-order">Step {step.order}</span>
                          {#if step.method}
                            <span class="step-method" style="color:{METHOD_COLORS[step.method] || '#94a3b8'}">{step.method}</span>
                          {/if}
                          {#if step.url}
                            <span class="step-url">{step.url}</span>
                          {/if}
                          <span class="step-agent">{step.agent_name}</span>
                          {#if step.method && !isEditing}
                            <button class="btn-edit" on:click={() => startEditStep(idx, stepIdx, step)}>✎ Edit</button>
                          {/if}
                        </div>
                        <div class="step-detail-row">
                          <span class="step-label">Action:</span>
                          <span>{step.action}</span>
                        </div>
                        <div class="step-detail-row">
                          <span class="step-label">Expected:</span>
                          <span>{step.expected}</span>
                        </div>

                        {#if isEditing}
                          <!-- EDIT MODE: Headers -->
                          <div class="detail-section edit-section">
                            <span class="detail-title">Headers <span class="edit-badge">EDITING</span></span>
                            <div class="edit-headers">
                              {#each editHeaders[editKey] || [] as hdr, hdrIdx}
                                <div class="edit-hdr-row">
                                  <input class="input hdr-key" type="text" placeholder="Header name" bind:value={hdr.key} />
                                  <input class="input hdr-val" type="text" placeholder="Value" bind:value={hdr.val} />
                                  <button class="btn-icon danger" on:click={() => removeHeaderRow(editKey, hdrIdx)} title="Remove">✕</button>
                                </div>
                              {/each}
                              <button class="btn sm" on:click={() => addHeaderRow(editKey)}>+ Add Header</button>
                            </div>
                          </div>

                          <!-- EDIT MODE: Payload -->
                          <div class="detail-section edit-section">
                            <span class="detail-title">Request Body / Payload <span class="edit-badge">EDITING</span></span>
                            <textarea class="edit-payload" rows="8" bind:value={editPayload[editKey]} on:blur={() => validatePayloadJson(editKey)} placeholder="Enter JSON payload..."></textarea>
                            {#if editPayloadError[editKey]}
                              <span class="edit-error">{editPayloadError[editKey]}</span>
                            {/if}
                          </div>

                          <!-- Save / Cancel -->
                          <div class="edit-actions">
                            <button class="btn primary sm" on:click={() => saveStepDetails(idx, stepIdx)} disabled={savingStep[editKey]}>
                              {savingStep[editKey] ? 'Saving...' : '💾 Save'}
                            </button>
                            <button class="btn sm" on:click={() => cancelEditStep(idx, stepIdx)}>Cancel</button>
                          </div>
                        {:else}
                          <!-- VIEW MODE: Headers -->
                          {#if step.method}
                            <div class="detail-section">
                              <span class="detail-title">Headers</span>
                              <div class="kv-table">
                                {#if step.headers && Object.keys(step.headers).length > 0}
                                  {#each Object.entries(step.headers) as [key, val]}
                                    <div class="kv-row">
                                      <span class="kv-key">{key}</span>
                                      <span class="kv-val">{key === 'Authorization' ? String(val).substring(0, 20) + '...' : val}</span>
                                    </div>
                                  {/each}
                                {:else}
                                  {#if isWriteMethod(step.method)}
                                    <div class="kv-row">
                                      <span class="kv-key">Content-Type</span>
                                      <span class="kv-val kv-default">application/json</span>
                                    </div>
                                  {/if}
                                  {#if selectedSuite.auth && selectedSuite.auth.strategy && selectedSuite.auth.strategy !== 'none'}
                                    <div class="kv-row">
                                      <span class="kv-key">Authorization</span>
                                      <span class="kv-val kv-default">{selectedSuite.auth.strategy === 'oidc' ? 'OIDC (runtime)' : selectedSuite.auth.strategy === 'bearer' ? 'Bearer <token>' : selectedSuite.auth.strategy === 'basic' ? 'Basic <credentials>' : selectedSuite.auth.strategy === 'mfa_interactive' ? 'MFA Session' : '<api-key>'}</span>
                                    </div>
                                  {:else}
                                    <div class="kv-row">
                                      <span class="kv-key dim">—</span>
                                      <span class="kv-val dim">No auth configured. Click 🔑 Auth to set credentials.</span>
                                    </div>
                                  {/if}
                                {/if}
                              </div>
                            </div>
                          {/if}

                          <!-- VIEW MODE: Query Params -->
                          {#if step.query_params && Object.keys(step.query_params).length > 0}
                            <div class="detail-section">
                              <span class="detail-title">Query Parameters</span>
                              <div class="kv-table">
                                {#each Object.entries(step.query_params) as [key, val]}
                                  <div class="kv-row">
                                    <span class="kv-key">{key}</span>
                                    <span class="kv-val">{val}</span>
                                  </div>
                                {/each}
                              </div>
                            </div>
                          {/if}

                          <!-- VIEW MODE: Payload -->
                          {#if step.payload}
                            <div class="detail-section">
                              <span class="detail-title">Request Body / Payload</span>
                              <pre class="code-block">{formatJson(step.payload)}</pre>
                            </div>
                          {:else if isWriteMethod(step.method)}
                            <div class="detail-section">
                              <span class="detail-title">Request Body / Payload</span>
                              {#if tc.request_body}
                                <pre class="code-block">{formatJson(tc.request_body)}</pre>
                              {:else}
                                <pre class="code-block placeholder-block">// No request body schema detected from the API spec.
// Re-generate suites to extract payload from the OpenAPI/Swagger definition.</pre>
                              {/if}
                            </div>
                          {/if}
                        {/if}
                      </div>
                    {/each}

                    <!-- Case-level Parameters -->
                    {#if tc.parameters && tc.parameters.length > 0}
                      <div class="detail-section">
                        <span class="detail-title">Endpoint Parameters</span>
                        <div class="param-table">
                          <div class="param-thead">
                            <span>Name</span><span>In</span><span>Type</span><span>Required</span><span>Example</span>
                          </div>
                          {#each tc.parameters as param}
                            <div class="param-row">
                              <span class="param-name">{param.name}</span>
                              <span class="param-in">{param.in}</span>
                              <span>{param.type || '—'}</span>
                              <span>{param.required ? '✓' : '—'}</span>
                              <span class="param-example">{param.example ? JSON.stringify(param.example) : '—'}</span>
                            </div>
                          {/each}
                        </div>
                      </div>
                    {/if}

                    <!-- Tags -->
                    {#if tc.tags && tc.tags.length > 0}
                      <div class="case-tags">
                        {#each tc.tags as tag}
                          <span class="tag-chip">{tag}</span>
                        {/each}
                      </div>
                    {/if}
                  </div>
                {/if}
              </div>
            {/each}
          </div>
        </div>

        <!-- Run result -->
        {#if lastRunResult}
          <div class="run-result" class:passed={lastRunResult.status === 'passed'} class:failed={lastRunResult.status === 'failed'}>
            <h4>Run Result: <span style="color:{STATUS_COLORS[lastRunResult.status]}">{lastRunResult.status.toUpperCase()}</span> ({lastRunResult.duration_ms}ms)</h4>
            <div class="result-cases">
              {#each lastRunResult.case_results || [] as cr}
                <div class="result-case" class:pass={cr.status === 'passed'} class:fail={cr.status === 'failed'}>
                  <span class="result-icon">{cr.status === 'passed' ? '✓' : cr.status === 'failed' ? '✗' : '○'}</span>
                  <span class="result-title">{cr.case_title}</span>
                  <span class="result-time">{cr.duration_ms}ms</span>
                  {#if cr.error}
                    <span class="result-err">{cr.error}</span>
                  {/if}
                </div>
              {/each}
            </div>
            {#if lastRunResult.pod_logs}
              <details class="pod-logs">
                <summary>☸ Pod Logs</summary>
                <pre>{lastRunResult.pod_logs}</pre>
              </details>
            {/if}
          </div>
        {/if}
      {:else}
        <p class="empty">Select a test suite to view details, run it, or create a workflow job.</p>
      {/if}
    </div>
  </div>
</div>

<style>
  .panel { padding: 1rem; height: 100%; display: flex; flex-direction: column; overflow: hidden; }
  .header { display: flex; align-items: center; gap: 1rem; margin-bottom: 0.75rem; flex-wrap: wrap; }
  .header h2 { margin: 0; font-size: 1.2rem; color: var(--text-primary, #e2e8f0); }
  .actions { display: flex; gap: 0.4rem; align-items: center; margin-left: auto; }

  .btn { background: var(--bg-secondary, #1e293b); border: 1px solid var(--border, #334155); color: var(--text-secondary, #94a3b8); padding: 0.35rem 0.7rem; border-radius: 4px; cursor: pointer; font-size: 0.8rem; white-space: nowrap; }
  .btn:hover { background: var(--bg-tertiary, #0f172a); }
  .btn.primary { background: #3b82f6; color: white; border-color: #3b82f6; }
  .btn.primary:hover { background: #2563eb; }
  .btn.success { background: #22c55e; color: white; border-color: #22c55e; }
  .btn.success:hover { background: #16a34a; }
  .btn.danger { background: #ef4444; color: white; border-color: #ef4444; }
  .btn.ai { background: linear-gradient(135deg, #8b5cf6, #6366f1); color: white; border-color: #8b5cf6; }
  .btn.ai:hover { background: linear-gradient(135deg, #7c3aed, #4f46e5); }
  .model-select { background: #1e1b4b; color: #c4b5fd; border: 1px solid #6366f1; border-radius: 6px; padding: 0.3rem 0.5rem; font-size: 0.78rem; cursor: pointer; max-width: 160px; }
  .model-select:focus { outline: 1px solid #8b5cf6; }
  .prompt-editor { background: #1e1b4b; border: 1px solid #6366f1; border-radius: 8px; padding: 12px; margin-bottom: 12px; }
  .prompt-editor-header { display: flex; justify-content: space-between; align-items: center; font-size: 0.82rem; color: #c4b5fd; margin-bottom: 8px; font-weight: 600; }
  .prompt-textarea { width: 100%; background: #0f0d2e; color: #e2e8f0; border: 1px solid #4c1d95; border-radius: 6px; padding: 10px; font-size: 0.82rem; font-family: inherit; resize: vertical; line-height: 1.5; }
  .prompt-textarea:focus { outline: 1px solid #8b5cf6; border-color: #8b5cf6; }
  .prompt-textarea::placeholder { color: #6b7280; font-size: 0.78rem; }
  .btn.sm { padding: 0.2rem 0.5rem; font-size: 0.72rem; }
  .btn:disabled { opacity: 0.5; cursor: not-allowed; }

  .filter-select { background: var(--bg-secondary, #1e293b); color: var(--text-primary, #e2e8f0); border: 1px solid var(--border, #334155); border-radius: 4px; padding: 0.35rem 0.5rem; font-size: 0.8rem; cursor: pointer; }
  .input { background: var(--bg-secondary, #1e293b); color: var(--text-primary, #e2e8f0); border: 1px solid var(--border, #334155); border-radius: 4px; padding: 0.4rem 0.6rem; font-size: 0.85rem; width: 100%; }
  .input:focus { outline: 1px solid #3b82f6; }

  .generate-form { background: var(--bg-secondary, #1e293b); border-radius: 8px; padding: 1rem; margin-bottom: 0.75rem; }
  .generate-form h3 { margin: 0 0 0.3rem; font-size: 0.95rem; color: var(--text-primary, #e2e8f0); }
  .hint { font-size: 0.78rem; color: var(--text-secondary, #94a3b8); margin: 0 0 0.6rem; }
  .form-row { display: flex; gap: 0.5rem; align-items: center; }
  .form-row .input { flex: 1; }
  .form-grid { display: grid; grid-template-columns: repeat(3, 1fr); gap: 0.5rem; margin-bottom: 0.5rem; }
  .form-grid label { font-size: 0.78rem; color: var(--text-secondary, #94a3b8); display: flex; flex-direction: column; gap: 0.2rem; }

  .content { display: flex; gap: 0.75rem; flex: 1; overflow: hidden; }

  /* Suite list */
  .suite-list { width: 260px; min-width: 200px; overflow-y: auto; display: flex; flex-direction: column; gap: 0.4rem; flex-shrink: 0; }

  .pagination { display: flex; align-items: center; justify-content: center; gap: 0.5rem; padding: 0.5rem 0; }
  .page-btn { background: #1e293b; border: 1px solid #334155; color: #94a3b8; padding: 0.2rem 0.5rem; border-radius: 4px; cursor: pointer; font-size: 0.72rem; }
  .page-btn:hover:not(:disabled) { background: #3b82f6; color: white; border-color: #3b82f6; }
  .page-btn:disabled { opacity: 0.4; cursor: not-allowed; }
  .page-info { font-size: 0.72rem; color: #94a3b8; }
  .suite-card-wrap { position: relative; }
  .suite-card { background: var(--bg-secondary, #1e293b); border: 1px solid var(--border, #334155); border-radius: 6px; padding: 0.6rem 0.8rem; cursor: pointer; text-align: left; width: 100%; }
  .suite-card:hover { border-color: #3b82f6; }
  .suite-card.selected { border-color: #3b82f6; background: #1e3a5f; }
  .suite-delete-btn { position: absolute; top: 0.35rem; right: 0.35rem; background: transparent; border: none; color: var(--text-secondary, #94a3b8); cursor: pointer; font-size: 0.7rem; padding: 0.15rem 0.3rem; border-radius: 3px; opacity: 0; transition: opacity 0.15s; }
  .suite-card-wrap:hover .suite-delete-btn { opacity: 1; }
  .suite-delete-btn:hover { background: #ef4444; color: white; }
  .delete-confirm { display: flex; align-items: center; gap: 0.4rem; padding: 0.4rem 0.5rem; background: #1e293b; border: 1px solid #ef4444; border-radius: 0 0 6px 6px; font-size: 0.72rem; color: #fca5a5; }
  .inline-confirm { display: flex; align-items: center; gap: 0.3rem; font-size: 0.78rem; color: #fca5a5; }
  .suite-top { display: flex; justify-content: space-between; align-items: center; margin-bottom: 0.3rem; }
  .cat-badge { font-size: 0.65rem; padding: 0.1rem 0.4rem; border-radius: 3px; color: white; text-transform: uppercase; letter-spacing: 0.5px; }
  .status-dot { width: 8px; height: 8px; border-radius: 50%; }
  .suite-name { font-size: 0.85rem; color: var(--text-primary, #e2e8f0); font-weight: 500; line-height: 1.3; }
  .suite-meta { font-size: 0.7rem; color: var(--text-secondary, #94a3b8); margin-top: 0.15rem; }

  /* Suite detail */
  .suite-detail { flex: 1; overflow-y: auto; min-width: 0; }
  .detail-header { display: flex; justify-content: space-between; align-items: flex-start; gap: 1rem; margin-bottom: 0.75rem; flex-wrap: wrap; }
  .detail-header h3 { margin: 0; font-size: 1.05rem; color: var(--text-primary, #e2e8f0); }
  .desc { font-size: 0.82rem; color: var(--text-secondary, #94a3b8); margin: 0.2rem 0 0; }
  .detail-meta { display: flex; gap: 0.5rem; align-items: center; margin-top: 0.4rem; flex-wrap: wrap; font-size: 0.78rem; }
  .status-badge { font-weight: 600; text-transform: uppercase; font-size: 0.72rem; }
  .url { color: #60a5fa; font-size: 0.72rem; }
  .k8s-badge { color: #22d3ee; font-size: 0.72rem; }
  .auth-badge { color: #fbbf24; font-size: 0.72rem; }
  .detail-actions { display: flex; gap: 0.4rem; flex-shrink: 0; flex-wrap: wrap; align-items: center; }

  .k8s-form { background: var(--bg-secondary, #1e293b); border-radius: 6px; padding: 0.8rem; margin-bottom: 0.75rem; }
  .k8s-form h4 { margin: 0 0 0.5rem; font-size: 0.88rem; color: var(--text-primary, #e2e8f0); }

  .auth-form { background: var(--bg-secondary, #1e293b); border-radius: 6px; padding: 0.8rem; margin-bottom: 0.75rem; border-left: 3px solid #fbbf24; }
  .auth-form h4 { margin: 0 0 0.3rem; font-size: 0.88rem; color: var(--text-primary, #e2e8f0); }
  .auth-hint { font-size: 0.75rem; color: var(--text-secondary, #94a3b8); margin: 0 0 0.6rem; }
  .auth-grid { grid-template-columns: 1fr 2fr; }
  .span2 { grid-column: span 2; }
  .field-hint { font-size: 0.68rem; color: var(--text-secondary, #94a3b8); margin-top: 0.15rem; }
  .current-auth { margin-top: 0.6rem; padding-top: 0.6rem; border-top: 1px solid var(--border, #334155); }
  .kv-default { color: #64748b; font-style: italic; }
  .oidc-info-box { padding: 0.5rem; background: rgba(59,130,246,0.06); border-radius: 4px; border: 1px solid rgba(59,130,246,0.15); }
  .dim { color: #475569; font-style: italic; }
  .placeholder-block { color: #64748b; font-style: italic; }

  /* MFA Panel */
  .mfa-panel { background: var(--bg-secondary, #1e293b); border-radius: 6px; padding: 0.8rem; margin-bottom: 0.75rem; border-left: 3px solid #a78bfa; }
  .mfa-header { display: flex; justify-content: space-between; align-items: center; margin-bottom: 0.4rem; }
  .mfa-header h4 { margin: 0; font-size: 0.88rem; color: var(--text-primary, #e2e8f0); }
  .mfa-hint-box { padding: 0.5rem; background: rgba(167,139,250,0.08); border-radius: 4px; }
  .mfa-hint-box .auth-hint { margin-bottom: 0.5rem; }
  .mfa-grid { grid-template-columns: 1fr 1fr; }
  .required { color: #f87171; }
  .mfa-login-form { margin-bottom: 0.8rem; }
  .mfa-login-form h5 { font-size: 0.8rem; color: var(--text-primary, #e2e8f0); margin: 0 0 0.4rem; }
  .mfa-sessions-list h5 { font-size: 0.8rem; color: var(--text-primary, #e2e8f0); margin: 0.5rem 0 0.3rem; }
  .mfa-loading, .mfa-empty { font-size: 0.75rem; color: var(--text-secondary, #94a3b8); font-style: italic; }
  .mfa-session-cards { display: flex; flex-direction: column; gap: 0.4rem; }
  .mfa-session-card { display: flex; justify-content: space-between; align-items: center; padding: 0.5rem 0.6rem; background: rgba(255,255,255,0.03); border-radius: 4px; border: 1px solid var(--border, #334155); }
  .mfa-session-info { display: flex; align-items: center; gap: 0.4rem; flex-wrap: wrap; }
  .mfa-domain { font-size: 0.8rem; font-weight: 600; color: var(--text-primary, #e2e8f0); }
  .mfa-badge { font-size: 0.65rem; padding: 0.1rem 0.35rem; border-radius: 3px; font-weight: 600; text-transform: uppercase; }
  .mfa-badge.provider { background: rgba(59,130,246,0.15); color: #60a5fa; }
  .mfa-badge.type { background: rgba(167,139,250,0.15); color: #a78bfa; }
  .mfa-user { font-size: 0.72rem; color: var(--text-secondary, #94a3b8); }
  .mfa-session-meta { display: flex; align-items: center; gap: 0.4rem; }
  .mfa-time { font-size: 0.7rem; color: var(--text-secondary, #94a3b8); }
  .btn-icon.danger { color: #f87171; }

  /* Multi-User Manager */
  .user-manager { background: rgba(59,130,246,0.04); border: 1px solid rgba(59,130,246,0.15); border-radius: 6px; padding: 0.7rem; margin-top: 0.6rem; }
  .user-manager h5 { font-size: 0.88rem; color: var(--text-primary, #e2e8f0); margin: 0 0 0.3rem; }
  .user-list { display: flex; flex-direction: column; gap: 0.35rem; margin-bottom: 0.6rem; }
  .user-card { display: flex; flex-wrap: wrap; align-items: center; gap: 0.4rem; padding: 0.45rem 0.6rem; background: rgba(255,255,255,0.03); border: 1px solid var(--border, #334155); border-radius: 4px; }
  .user-card.is-default { border-color: rgba(250,204,21,0.3); background: rgba(250,204,21,0.04); }
  .user-card-header { display: flex; align-items: center; gap: 0.4rem; }
  .user-name { font-size: 0.82rem; font-weight: 600; color: var(--text-primary, #e2e8f0); }
  .user-strategy-badge { font-size: 0.62rem; padding: 0.1rem 0.3rem; border-radius: 3px; font-weight: 600; text-transform: uppercase; background: rgba(59,130,246,0.15); color: #60a5fa; }
  .default-badge { font-size: 0.6rem; padding: 0.08rem 0.25rem; border-radius: 3px; background: rgba(250,204,21,0.15); color: #facc15; font-weight: 600; }
  .user-desc { font-size: 0.72rem; color: var(--text-secondary, #94a3b8); width: 100%; }
  .user-detail { font-size: 0.72rem; color: var(--text-secondary, #94a3b8); }
  .user-actions { display: flex; gap: 0.25rem; margin-left: auto; }
  .btn-sm { background: transparent; border: 1px solid #475569; color: #94a3b8; padding: 0.12rem 0.35rem; border-radius: 3px; cursor: pointer; font-size: 0.68rem; }
  .btn-sm:hover { border-color: #3b82f6; color: #3b82f6; }
  .btn-sm.danger:hover { border-color: #f87171; color: #f87171; }
  .user-form { border-top: 1px solid var(--border, #334155); padding-top: 0.5rem; }
  .user-form h6 { font-size: 0.78rem; color: var(--text-primary, #e2e8f0); margin: 0 0 0.3rem; }
  .user-grid { grid-template-columns: 1fr 1fr; }

  /* Per-case user assignment */
  .case-user-row { display: flex; align-items: center; gap: 0.4rem; margin-bottom: 0.5rem; padding: 0.3rem 0.4rem; background: rgba(59,130,246,0.04); border-radius: 4px; }
  .case-user-label { font-size: 0.72rem; color: var(--text-secondary, #94a3b8); white-space: nowrap; }
  .case-user-select { font-size: 0.72rem; padding: 0.15rem 0.3rem; max-width: 200px; }
  .case-user-badge { font-size: 0.62rem; padding: 0.08rem 0.3rem; border-radius: 3px; background: rgba(59,130,246,0.12); color: #60a5fa; font-weight: 500; white-space: nowrap; }

  /* Edit button */
  .btn-edit { background: transparent; border: 1px solid #475569; color: #94a3b8; padding: 0.15rem 0.4rem; border-radius: 3px; cursor: pointer; font-size: 0.68rem; margin-left: auto; }
  .btn-edit:hover { border-color: #3b82f6; color: #3b82f6; }

  /* Edit mode */
  .edit-section { border: 1px solid #3b82f6; }
  .edit-badge { background: #3b82f6; color: white; font-size: 0.6rem; padding: 0.05rem 0.3rem; border-radius: 3px; margin-left: 0.3rem; vertical-align: middle; text-transform: none; letter-spacing: 0; }
  .edit-headers { display: flex; flex-direction: column; gap: 0.3rem; }
  .edit-hdr-row { display: flex; gap: 0.3rem; align-items: center; }
  .hdr-key { width: 35%; font-family: monospace; font-size: 0.78rem; }
  .hdr-val { flex: 1; font-family: monospace; font-size: 0.78rem; }
  .btn-icon { background: transparent; border: none; cursor: pointer; padding: 0.2rem 0.4rem; border-radius: 3px; font-size: 0.72rem; color: var(--text-secondary, #94a3b8); }
  .btn-icon.danger:hover { background: #ef4444; color: white; }
  .edit-payload { width: 100%; background: #0d1117; color: #c9d1d9; border: 1px solid var(--border, #334155); border-radius: 4px; padding: 0.5rem; font-family: monospace; font-size: 0.78rem; resize: vertical; min-height: 80px; }
  .edit-payload:focus { outline: 1px solid #3b82f6; border-color: #3b82f6; }
  .edit-error { color: #ef4444; font-size: 0.7rem; margin-top: 0.2rem; display: block; }
  .edit-actions { display: flex; gap: 0.3rem; margin-top: 0.4rem; }

  /* Test cases */
  .cases-section { margin-top: 0.5rem; }
  .cases-section h4 { font-size: 0.88rem; color: var(--text-primary, #e2e8f0); margin: 0 0 0.4rem; }
  .case-list { display: flex; flex-direction: column; gap: 0.3rem; }

  .case-card { background: var(--bg-secondary, #1e293b); border: 1px solid var(--border, #334155); border-radius: 6px; overflow: hidden; }
  .case-card.expanded { border-color: #475569; }
  .case-header { display: flex; align-items: center; gap: 0.6rem; padding: 0.5rem 0.7rem; cursor: pointer; width: 100%; text-align: left; background: transparent; border: none; color: inherit; }
  .case-header:hover { background: var(--bg-tertiary, #0f172a); }
  .case-num { background: var(--bg-tertiary, #0f172a); color: var(--text-secondary, #94a3b8); width: 1.5rem; height: 1.5rem; border-radius: 50%; display: flex; align-items: center; justify-content: center; font-size: 0.72rem; font-weight: 600; flex-shrink: 0; }
  .case-info { flex: 1; min-width: 0; display: flex; flex-wrap: wrap; gap: 0.3rem; align-items: baseline; }
  .case-title { font-size: 0.82rem; color: var(--text-primary, #e2e8f0); font-weight: 500; }
  .case-method { font-size: 0.72rem; font-weight: 700; font-family: monospace; }
  .case-url { font-size: 0.72rem; color: #60a5fa; font-family: monospace; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .case-action-text { font-size: 0.72rem; color: var(--text-secondary, #94a3b8); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .case-expand-icon { color: var(--text-secondary, #94a3b8); font-size: 0.72rem; flex-shrink: 0; }

  /* Expanded case detail */
  .case-detail { padding: 0.5rem 0.7rem 0.7rem 2.8rem; border-top: 1px solid var(--border, #334155); }

  .step-block { margin-bottom: 0.5rem; }
  .step-row-top { display: flex; align-items: center; gap: 0.5rem; margin-bottom: 0.25rem; flex-wrap: wrap; }
  .step-order { font-size: 0.7rem; color: var(--text-secondary, #94a3b8); font-weight: 600; }
  .step-method { font-size: 0.78rem; font-weight: 700; font-family: monospace; }
  .step-url { font-size: 0.75rem; color: #60a5fa; font-family: monospace; word-break: break-all; }
  .step-agent { font-size: 0.68rem; color: var(--text-secondary, #94a3b8); background: var(--bg-tertiary, #0f172a); padding: 0.1rem 0.4rem; border-radius: 3px; margin-left: auto; }
  .step-detail-row { font-size: 0.78rem; color: var(--text-secondary, #94a3b8); padding: 0.1rem 0; }
  .step-label { font-weight: 600; color: var(--text-primary, #e2e8f0); margin-right: 0.3rem; font-size: 0.72rem; }

  /* Detail sections */
  .detail-section { margin-top: 0.5rem; background: var(--bg-tertiary, #0f172a); border-radius: 5px; padding: 0.5rem 0.6rem; }
  .detail-title { font-size: 0.72rem; font-weight: 600; color: #60a5fa; text-transform: uppercase; letter-spacing: 0.5px; display: block; margin-bottom: 0.3rem; }

  .kv-table { display: grid; grid-template-columns: auto 1fr; gap: 0.15rem 0.6rem; }
  .kv-row { display: contents; }
  .kv-key { font-size: 0.75rem; color: #e2e8f0; font-family: monospace; font-weight: 500; }
  .kv-val { font-size: 0.75rem; color: #94a3b8; font-family: monospace; word-break: break-all; }

  .param-table { font-size: 0.75rem; }
  .param-thead { display: grid; grid-template-columns: 2fr 1fr 1fr 1fr 2fr; gap: 0.3rem; font-weight: 600; color: var(--text-primary, #e2e8f0); padding-bottom: 0.2rem; border-bottom: 1px solid var(--border, #334155); }
  .param-row { display: grid; grid-template-columns: 2fr 1fr 1fr 1fr 2fr; gap: 0.3rem; color: var(--text-secondary, #94a3b8); padding: 0.2rem 0; }
  .param-name { color: #e2e8f0; font-family: monospace; }
  .param-in { color: #60a5fa; }
  .param-example { font-family: monospace; font-size: 0.7rem; word-break: break-all; }

  .code-block { background: #0d1117; color: #c9d1d9; padding: 0.5rem; border-radius: 4px; font-size: 0.72rem; font-family: monospace; overflow-x: auto; white-space: pre-wrap; word-break: break-word; margin: 0.2rem 0 0; max-height: 200px; overflow-y: auto; }

  .case-tags { display: flex; gap: 0.3rem; margin-top: 0.4rem; flex-wrap: wrap; }
  .tag-chip { font-size: 0.65rem; background: var(--bg-secondary, #1e293b); color: var(--text-secondary, #94a3b8); padding: 0.1rem 0.4rem; border-radius: 3px; }

  /* Run result */
  .run-result { background: var(--bg-secondary, #1e293b); border-radius: 8px; padding: 0.8rem; margin-top: 0.75rem; border-left: 3px solid #64748b; }
  .run-result.passed { border-left-color: #22c55e; }
  .run-result.failed { border-left-color: #ef4444; }
  .run-result h4 { margin: 0 0 0.5rem; font-size: 0.88rem; color: var(--text-primary, #e2e8f0); }
  .result-cases { display: flex; flex-direction: column; gap: 0.25rem; }
  .result-case { display: flex; align-items: center; gap: 0.4rem; font-size: 0.8rem; padding: 0.25rem 0; }
  .result-icon { width: 1.2rem; text-align: center; font-weight: 700; }
  .result-case.pass .result-icon { color: #22c55e; }
  .result-case.fail .result-icon { color: #ef4444; }
  .result-title { flex: 1; color: var(--text-primary, #e2e8f0); }
  .result-time { font-size: 0.72rem; color: var(--text-secondary, #94a3b8); }
  .result-err { font-size: 0.72rem; color: #ef4444; display: block; width: 100%; padding-left: 1.6rem; }

  .pod-logs { margin-top: 0.5rem; }
  .pod-logs summary { cursor: pointer; color: #22d3ee; font-size: 0.82rem; }
  .pod-logs pre { background: #0d1117; color: #c9d1d9; padding: 0.5rem; border-radius: 4px; font-size: 0.72rem; max-height: 200px; overflow: auto; margin-top: 0.3rem; }

  /* Run History */
  .btn.active { border-color: #3b82f6; color: #3b82f6; }
  .history-panel { background: var(--bg-secondary, #1e293b); border: 1px solid var(--border, #334155); border-radius: 8px; padding: 0.8rem; margin-bottom: 0.75rem; border-left: 3px solid #8b5cf6; }
  .history-header { display: flex; align-items: center; gap: 0.5rem; margin-bottom: 0.5rem; }
  .history-header h4 { margin: 0; font-size: 0.9rem; color: var(--text-primary, #e2e8f0); }
  .history-count { font-size: 0.72rem; color: var(--text-secondary, #94a3b8); background: var(--bg-tertiary, #0f172a); padding: 0.1rem 0.5rem; border-radius: 10px; }
  .history-loading { font-size: 0.82rem; color: var(--text-secondary, #94a3b8); text-align: center; padding: 1rem; }
  .history-empty { font-size: 0.82rem; color: var(--text-secondary, #94a3b8); text-align: center; padding: 1rem; }
  .history-layout { display: flex; gap: 0.75rem; max-height: 400px; }
  .history-list { width: 260px; min-width: 200px; overflow-y: auto; display: flex; flex-direction: column; gap: 0.3rem; flex-shrink: 0; }
  .history-row { display: flex; align-items: center; gap: 0.5rem; padding: 0.5rem 0.6rem; background: var(--bg-tertiary, #0f172a); border: 1px solid transparent; border-radius: 6px; cursor: pointer; text-align: left; width: 100%; color: inherit; }
  .history-row:hover { border-color: #475569; }
  .history-row.selected { border-color: #8b5cf6; background: #1e1b4b; }
  .history-status { font-size: 1rem; font-weight: 700; flex-shrink: 0; width: 1.2rem; text-align: center; }
  .history-info { flex: 1; display: flex; flex-direction: column; gap: 0.15rem; min-width: 0; }
  .history-date { font-size: 0.78rem; color: var(--text-primary, #e2e8f0); }
  .history-stats { display: flex; gap: 0.5rem; font-size: 0.7rem; }
  .stat-pass { color: #22c55e; }
  .stat-fail { color: #ef4444; }
  .stat-skip { color: #94a3b8; }
  .stat-dur { color: #64748b; }
  .history-del { background: none; border: none; color: #64748b; cursor: pointer; font-size: 0.65rem; padding: 0.15rem 0.3rem; border-radius: 3px; opacity: 0; transition: opacity 0.15s; flex-shrink: 0; }
  .history-row:hover .history-del { opacity: 1; }
  .history-del:hover { background: #7f1d1d; color: #fca5a5; }
  .history-detail { flex: 1; overflow-y: auto; min-width: 0; }
  .run-detail-header { display: flex; align-items: center; gap: 0.6rem; margin-bottom: 0.6rem; padding-bottom: 0.5rem; border-bottom: 1px solid var(--border, #334155); }
  .run-status-lg { font-size: 0.88rem; font-weight: 700; text-transform: uppercase; }
  .run-date-lg { font-size: 0.78rem; color: var(--text-secondary, #94a3b8); }
  .run-dur-lg { font-size: 0.78rem; color: var(--text-secondary, #94a3b8); margin-left: auto; }
  .run-results-list { display: flex; flex-direction: column; gap: 0.2rem; }

  .empty { text-align: center; color: var(--text-secondary, #94a3b8); font-size: 0.85rem; padding: 2rem; }

  /* Toast notifications */
  .toast-container { position: fixed; top: 16px; right: 16px; z-index: 9999; display: flex; flex-direction: column; gap: 8px; max-width: 440px; }
  .toast { display: flex; align-items: center; gap: 8px; padding: 10px 14px; border-radius: 8px; font-size: 0.82rem; color: #fff; cursor: pointer; box-shadow: 0 4px 20px rgba(0,0,0,0.5); animation: toastSlideIn 0.25s ease-out; }
  .toast-success { background: #166534; border: 1px solid #22c55e; }
  .toast-error { background: #7f1d1d; border: 1px solid #ef4444; }
  .toast-info { background: #1e3a5f; border: 1px solid #3b82f6; }
  .toast-icon { font-size: 1rem; font-weight: 700; flex-shrink: 0; }
  .toast-success .toast-icon { color: #4ade80; }
  .toast-error .toast-icon { color: #fca5a5; }
  .toast-info .toast-icon { color: #93c5fd; }
  .toast-msg { flex: 1; line-height: 1.3; }
  .toast-close { background: none; border: none; color: rgba(255,255,255,0.5); cursor: pointer; font-size: 0.9rem; padding: 0 4px; flex-shrink: 0; }
  .toast-close:hover { color: #fff; }
  @keyframes toastSlideIn { from { transform: translateX(100%); opacity: 0; } to { transform: translateX(0); opacity: 1; } }

  /* Run progress bar */
  .run-progress { background: #1e293b; border: 1px solid #334155; border-radius: 8px; padding: 12px 16px; margin-bottom: 12px; }
  .run-progress-header { display: flex; justify-content: space-between; font-size: 0.82rem; color: #94a3b8; margin-bottom: 6px; }
  .run-progress-pct { color: #60a5fa; font-weight: 600; }
  .run-progress-bar { height: 6px; background: #334155; border-radius: 3px; overflow: hidden; }
  .run-progress-fill { height: 100%; background: linear-gradient(90deg, #3b82f6, #8b5cf6); border-radius: 3px; transition: width 0.3s ease; }
  .run-progress-case { margin-top: 6px; font-size: 0.78rem; color: #cbd5e1; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
</style>
