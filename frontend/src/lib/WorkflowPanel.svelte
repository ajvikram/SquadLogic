<script lang="ts">
  import { onMount, onDestroy } from 'svelte';
  import { EventsOn, EventsOff } from '../../wailsjs/runtime/runtime';
  import {
    ListWorkflows, GetWorkflowDetail, RunWorkflow, DryRunWorkflow,
    ListWorkflowRuns, GetWorkflowRun,
    SaveCustomWorkflow, DeleteWorkflow,
    GenerateWorkflowFromIntent, GetConfiguredResources,
    ListWorkflowJobs, SaveWorkflowJob, RunWorkflowJob, DeleteWorkflowJob
  } from '../../wailsjs/go/main/App';
  import WorkflowBuilder from './WorkflowBuilder.svelte';

  // ── Types ──
  interface ParamDef {
    label: string; type: string; default: string;
    required: boolean; options?: string[]; placeholder: string;
  }
  interface WorkflowDef {
    id: string; name: string; description: string; category: string;
    step_count: number; steps: string[];
    params: Record<string, ParamDef>;
  }
  interface StepDef {
    id: string; name: string; agent: string; task_type: string;
    params: Record<string, any>; condition: string; on_failure: string;
    pass_data?: Record<string, string>;
  }
  interface WorkflowRun {
    id: string; workflow_id: string; workflow_name: string; status: string;
    environment: string; current_step: number; total_steps: number;
    started_at: string; completed_at?: string; duration_ms: number;
  }
  interface StepResult {
    step_id: string; step_name: string; agent: string; status: string;
    data: Record<string, any>; error: string;
    started_at: string; completed_at: string; duration_ms: number;
  }
  interface WorkflowJob {
    id: string; name: string; workflow_id: string; workflow_name: string;
    environment: string; params: Record<string, any>;
    created_at: string; updated_at: string;
    last_run_id: string; last_run_at: string; last_status: string;
    run_count: number;
  }
  interface Resources {
    databases: { name: string; driver: string; host: string; database: string }[];
    jira: { name: string; url: string; project_key: string }[];
    github: { name: string; repo: string }[];
    confluence: { name: string; url: string; space_key: string }[];
    kubernetes: { context: string; namespace: string } | null;
    prometheus: { url: string } | null;
    services: { name: string; base_url: string; health_path: string }[];
    environments: string[];
    agents: string[];
  }

  // ── State ──
  type View = 'list' | 'run_form' | 'run_detail' | 'create' | 'intent' | 'builder';
  let view: View = 'list';
  let error = '';
  let workflows: WorkflowDef[] = [];
  let runs: WorkflowRun[] = [];
  let resources: Resources | null = null;
  let filterCat = 'all';
  let filterText = '';
  let runsTab: 'templates' | 'history' | 'jobs' = 'templates';
  let jobs: WorkflowJob[] = [];
  let jobName = '';
  let savingJob = false;
  let rerunningJobId = '';

  // Builder state (passed to WorkflowBuilder component)
  let builderEditId = '';
  let builderEditName = '';
  let builderEditDesc = '';
  let builderEditSteps = '[]';

  // Run form
  let selectedWorkflow: WorkflowDef | null = null;
  let paramValues: Record<string, string> = {};
  let environment = 'dev';
  let runLoading = false;
  let validating = false;
  let validationResult: any = null;

  // Run detail
  let selectedRun: (WorkflowRun & { step_results?: StepResult[]; params?: Record<string, any> }) | null = null;
  let detailRefreshTimer: ReturnType<typeof setInterval> | null = null;

  // Intent-based creation
  let intentText = '';
  let intentLoading = false;
  let generatedDef: any = null;

  // Manual creation / editor
  let editDef = makeEmptyDef();
  let editSteps: StepDef[] = [];
  let editingId = '';  // non-empty when editing an existing workflow

  function makeEmptyDef() {
    return { name: '', description: '', category: 'custom', params: {} as Record<string, ParamDef> };
  }
  function makeEmptyStep(): StepDef {
    return {
      id: 'step-' + Date.now(),
      name: '', agent: '', task_type: '', params: {},
      condition: 'prev_success', on_failure: 'stop',
    };
  }

  const CAT_COLORS: Record<string, string> = {
    e2e: '#8b5cf6', api: '#3b82f6', ui: '#06b6d4', smoke: '#22c55e',
    security: '#ef4444', custom: '#f59e0b',
  };
  const CAT_ICONS: Record<string, string> = {
    e2e: '🔄', api: '🔌', ui: '🖥', smoke: '💨', security: '🔒', custom: '⚙',
  };
  const STATUS_COLORS: Record<string, { color: string; bg: string }> = {
    running:   { color: '#60a5fa', bg: '#1e3a5f' },
    completed: { color: '#4ade80', bg: '#14532d' },
    failed:    { color: '#f87171', bg: '#7f1d1d' },
    stopped:   { color: '#fbbf24', bg: '#78350f' },
    pending:   { color: '#94a3b8', bg: '#334155' },
    success:   { color: '#4ade80', bg: '#14532d' },
    skipped:   { color: '#94a3b8', bg: '#1e293b' },
  };
  const AGENT_TASKS: Record<string, string[]> = {
    UITester:          ['ui_test', 'page_load', 'element_check', 'accessibility_check', 'screenshot', 'playwright_test'],
    APIProbe:          ['http_request', 'http_test'],
    TestRunner:        ['http_test', 'smoke_test'],
    EnvManager:        ['health_check'],
    OpsGuard:          ['k8s_logs', 'pod_status', 'event_watch', 'deployment_health'],
    SecurityScanner:   ['check_secrets', 'check_csp'],
    DataTrace:         ['sql_query'],
    MetricsCollector:  ['prometheus_query'],
    TaskMaster:        ['create_issue'],
    SkillBuilder:      ['generate_skill'],
  };

  // ── Resource-param detection ──
  // Keys that map to specific resource types for smart dropdowns
  const DB_KEYS = ['db_conn', 'connection', 'db_connection', 'db_name', 'database'];
  const NS_KEYS = ['namespace', 'k8s_namespace'];
  const URL_KEYS = ['url', 'target_url', 'app_url', 'page_url', 'service_url'];

  function getResourceType(paramKey: string): 'db' | 'namespace' | 'service' | null {
    const k = paramKey.toLowerCase();
    if (DB_KEYS.includes(k)) return 'db';
    if (NS_KEYS.includes(k)) return 'namespace';
    if (URL_KEYS.includes(k)) return 'service';
    return null;
  }

  // Track which params are using custom (typed) values instead of dropdown
  let customMode: Record<string, boolean> = {};

  // ── Data loading ──
  async function loadAll() {
    try {
      const [w, r, res] = await Promise.all([
        ListWorkflows(), ListWorkflowRuns(), GetConfiguredResources()
      ]);
      workflows = (w || []) as WorkflowDef[];
      runs = ((r || []) as WorkflowRun[]).sort((a, b) => b.started_at.localeCompare(a.started_at));
      resources = (res || {}) as Resources;
      if (resources.environments?.length) environment = resources.environments[0];
    } catch (e: any) { error = String(e); }
    // Load jobs
    try {
      jobs = ((await ListWorkflowJobs()) || []) as WorkflowJob[];
      jobs.sort((a, b) => (b.updated_at || '').localeCompare(a.updated_at || ''));
    } catch { jobs = []; }
  }

  $: categories = ['all', ...new Set(workflows.map(w => w.category))];
  $: filteredWorkflows = workflows.filter(w => {
    if (filterCat !== 'all' && w.category !== filterCat) return false;
    if (filterText && !w.name.toLowerCase().includes(filterText.toLowerCase()) &&
        !w.description.toLowerCase().includes(filterText.toLowerCase())) return false;
    return true;
  });

  // Pagination state
  let wfPage = 1; const wfPageSize = 20;
  let runPage = 1; const runPageSize = 20;
  let jobPage = 1; const jobPageSize = 20;
  $: wfTotalPages = Math.max(1, Math.ceil(filteredWorkflows.length / wfPageSize));
  $: paginatedWorkflows = filteredWorkflows.slice((wfPage - 1) * wfPageSize, wfPage * wfPageSize);
  $: runTotalPages = Math.max(1, Math.ceil(runs.length / runPageSize));
  $: paginatedRuns = runs.slice((runPage - 1) * runPageSize, runPage * runPageSize);
  $: jobTotalPages = Math.max(1, Math.ceil(jobs.length / jobPageSize));
  $: paginatedJobs = jobs.slice((jobPage - 1) * jobPageSize, jobPage * jobPageSize);
  // Reset page when filters change
  $: filterCat, filterText, wfPage = 1;

  // ── Intent-based workflow generation ──
  async function generateFromIntent() {
    if (!intentText.trim()) return;
    intentLoading = true; error = '';
    try {
      generatedDef = await GenerateWorkflowFromIntent(intentText.trim());
      // Load into editor
      editingId = '';
      editDef = {
        name: generatedDef.name || '',
        description: generatedDef.description || '',
        category: generatedDef.category || 'custom',
        params: generatedDef.params || {},
      };
      editSteps = (generatedDef.steps || []).map((s: any, i: number) => ({
        id: s.id || `step-${i + 1}`,
        name: s.name || '',
        agent: s.agent || '',
        task_type: s.task_type || '',
        params: s.params || {},
        condition: s.condition || 'prev_success',
        on_failure: s.on_failure || 'stop',
      }));
      view = 'create';
    } catch (e: any) { error = String(e); }
    intentLoading = false;
  }

  // ── Create / save workflow ──
  function openCreateBlank() {
    editDef = makeEmptyDef();
    editSteps = [makeEmptyStep()];
    editingId = '';
    generatedDef = null;
    view = 'create';
  }
  function addStep() { editSteps = [...editSteps, makeEmptyStep()]; }
  function removeStep(i: number) { editSteps = editSteps.filter((_, idx) => idx !== i); }
  function moveStep(i: number, dir: -1 | 1) {
    const j = i + dir;
    if (j < 0 || j >= editSteps.length) return;
    const arr = [...editSteps];
    [arr[i], arr[j]] = [arr[j], arr[i]];
    editSteps = arr;
  }

  async function saveWorkflow() {
    if (!editDef.name.trim()) { error = 'Workflow name is required.'; return; }
    if (editSteps.length === 0) { error = 'Add at least one step.'; return; }
    for (const s of editSteps) {
      if (!s.name.trim() || !s.agent) { error = `Step "${s.name || '(unnamed)'}" needs a name and agent.`; return; }
    }
    error = '';
    try {
      const wf: Record<string, any> = {
        name: editDef.name.trim(),
        description: editDef.description.trim(),
        category: editDef.category || 'custom',
        steps: editSteps.map(s => ({
          id: s.id, name: s.name, agent: s.agent, task_type: s.task_type,
          params: s.params, condition: s.condition, on_failure: s.on_failure,
        })),
        params: editDef.params,
      };
      if (editingId) wf.id = editingId;
      await SaveCustomWorkflow(JSON.stringify(wf));
      editingId = '';
      view = 'list';
      await loadAll();
    } catch (e: any) { error = String(e); }
  }

  // ── Clone workflow ──
  async function cloneWorkflow(wf: WorkflowDef) {
    try {
      const detail = await GetWorkflowDetail(wf.id);
      if (!detail) return;
      editingId = '';
      editDef = {
        name: wf.name + ' (copy)',
        description: wf.description,
        category: 'custom',
        params: detail.params || {},
      };
      editSteps = (detail.steps || []).map((s: any) => ({
        id: 'step-' + Date.now() + '-' + Math.random().toString(36).slice(2, 6),
        name: s.name, agent: s.agent, task_type: s.task_type,
        params: s.params || {}, condition: s.condition || 'prev_success',
        on_failure: s.on_failure || 'stop',
      }));
      generatedDef = null;
      view = 'create';
    } catch (e: any) { error = String(e); }
  }

  // ── Edit existing workflow ──
  async function editWorkflow(wf: WorkflowDef) {
    try {
      const detail = await GetWorkflowDetail(wf.id);
      if (!detail) return;
      editingId = wf.id;
      editDef = {
        name: wf.name,
        description: wf.description,
        category: wf.category || 'custom',
        params: detail.params || {},
      };
      editSteps = (detail.steps || []).map((s: any) => ({
        id: s.id || 'step-' + Date.now() + '-' + Math.random().toString(36).slice(2, 6),
        name: s.name, agent: s.agent, task_type: s.task_type,
        params: s.params || {}, condition: s.condition || 'prev_success',
        on_failure: s.on_failure || 'stop',
      }));
      generatedDef = null;
      view = 'create';
    } catch (e: any) { error = String(e); }
  }

  // ── Jobs ──
  async function saveAsJob() {
    if (!selectedWorkflow || !jobName.trim()) return;
    savingJob = true; error = '';
    try {
      await SaveWorkflowJob(JSON.stringify({
        name: jobName.trim(),
        workflow_id: selectedWorkflow.id,
        environment,
        params: paramValues,
      }));
      jobName = '';
      await loadAll();
    } catch (e) { error = String(e); }
    savingJob = false;
  }

  async function rerunJob(jobId: string) {
    rerunningJobId = jobId; error = '';
    try {
      const result = await RunWorkflowJob(jobId);
      await loadAll();
      if (result?.run_id) openRunDetail(result.run_id);
    } catch (e) { error = String(e); }
    rerunningJobId = '';
  }

  async function editJob(job: WorkflowJob) {
    // Load the parent workflow and open run form pre-filled with job data
    const wf = workflows.find(w => w.id === job.workflow_id);
    if (!wf) { error = 'Workflow "' + job.workflow_name + '" no longer exists.'; return; }
    selectedWorkflow = wf;
    paramValues = { ...job.params };
    customMode = {};
    environment = job.environment || 'dev';
    jobName = job.name;
    view = 'run_form';
  }

  async function deleteJob(jobId: string) {
    error = '';
    try { await DeleteWorkflowJob(jobId); await loadAll(); } catch (e) { error = String(e); }
  }

  // ── Rerun with edit ──
  function rerunWithEdit(workflowId: string, workflowName: string, prevParams: Record<string, any>, prevEnv: string) {
    const wf = workflows.find(w => w.id === workflowId);
    if (!wf) { error = `Workflow "${workflowName}" no longer exists.`; return; }

    // If workflow has editable params (template workflows), open run form
    const hasParams = wf.params && Object.keys(wf.params).length > 0;
    if (hasParams) {
      selectedWorkflow = wf;
      paramValues = {};
      customMode = {};
      for (const [k, p] of Object.entries(wf.params)) {
        paramValues[k] = prevParams?.[k] != null ? String(prevParams[k]) : (p.default || '');
        const rt = getResourceType(k);
        if (rt && paramValues[k]) customMode[k] = true;
      }
      environment = prevEnv || 'dev';
      view = 'run_form';
    } else {
      // Custom / builder workflows — open in visual builder so step params are editable
      openBuilderWithWorkflow(wf);
    }
  }

  async function rerunSame() {
    if (!selectedRun) return;
    runLoading = true; error = '';
    try {
      const result = await RunWorkflow(selectedRun.workflow_id, selectedRun.environment, selectedRun.params || {});
      await loadAll();
      if (result?.run_id) openRunDetail(result.run_id);
    } catch (e: any) { error = String(e); }
    runLoading = false;
  }

  // ── Run form ──
  function openRunForm(wf: WorkflowDef) {
    selectedWorkflow = wf;
    paramValues = {};
    customMode = {};
    if (wf.params) {
      for (const [k, p] of Object.entries(wf.params)) {
        paramValues[k] = p.default || '';
        // Auto-detect if default value matches a resource; if not, set custom mode
        const rt = getResourceType(k);
        if (rt && p.default) customMode[k] = true; // has a typed default, show input
      }
    }
    view = 'run_form';
  }
  async function startRun() {
    if (!selectedWorkflow) return;
    error = ''; runLoading = true; validationResult = null;
    if (selectedWorkflow.params) {
      for (const [k, p] of Object.entries(selectedWorkflow.params)) {
        if (p.required && !paramValues[k]?.trim()) {
          error = `"${p.label}" is required.`; runLoading = false; return;
        }
      }
    }
    try {
      const result = await RunWorkflow(selectedWorkflow.id, environment, paramValues as any);
      await loadAll();
      if (result?.run_id) openRunDetail(result.run_id);
      else { view = 'list'; selectedWorkflow = null; }
    } catch (e: any) { error = String(e); }
    runLoading = false;
  }

  // ── Run detail ──
  async function openRunDetail(runId: string) {
    try {
      const detail = await GetWorkflowRun(runId);
      selectedRun = detail as any;
      view = 'run_detail';
      if (selectedRun?.status === 'running') {
        detailRefreshTimer = setInterval(refreshRunDetail, 2000);
      }
    } catch (e: any) { error = String(e); }
  }
  async function refreshRunDetail() {
    if (!selectedRun) return;
    try {
      const detail = await GetWorkflowRun(selectedRun.id);
      selectedRun = detail as any;
      if (selectedRun?.status !== 'running' && detailRefreshTimer) {
        clearInterval(detailRefreshTimer); detailRefreshTimer = null;
      }
    } catch {}
  }

  // ── Delete ──
  async function handleDelete(id: string) {
    error = '';
    try { await DeleteWorkflow(id); await loadAll(); } catch (e: any) { error = String(e); }
  }

  // ── Navigation ──
  function backToList() {
    view = 'list'; selectedWorkflow = null; selectedRun = null; editingId = '';
    builderEditId = ''; builderEditName = ''; builderEditDesc = ''; builderEditSteps = '[]';
    if (detailRefreshTimer) { clearInterval(detailRefreshTimer); detailRefreshTimer = null; }
    loadAll();
  }

  function openVisualBuilder() {
    builderEditId = ''; builderEditName = ''; builderEditDesc = ''; builderEditSteps = '[]';
    view = 'builder';
  }

  async function openBuilderWithWorkflow(wf: WorkflowDef, clone = false) {
    try {
      const detail = await GetWorkflowDetail(wf.id);
      if (!detail) return;
      builderEditId = clone ? '' : wf.id;
      builderEditName = clone ? wf.name + ' (copy)' : wf.name;
      builderEditDesc = wf.description;
      builderEditSteps = JSON.stringify(detail.steps || []);
      view = 'builder';
    } catch (e: any) { error = String(e); }
  }

  function handleBuilderRun(e: CustomEvent) {
    if (e.detail?.runId) {
      loadAll();
    }
  }

  function fmtDuration(ms: number): string {
    if (ms <= 0) return '...';
    if (ms < 1000) return ms + 'ms';
    return (ms / 1000).toFixed(1) + 's';
  }
  function fmtDate(iso: string): string {
    try { return new Date(iso).toLocaleString(undefined, { month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit' }); }
    catch { return iso; }
  }

  onMount(() => {
    loadAll();
    EventsOn('squad:event', (ev: any) => {
      if (ev?.type?.startsWith('workflow.')) {
        loadAll();
        if (selectedRun && view === 'run_detail') refreshRunDetail();
      }
    });
  });
  onDestroy(() => {
    EventsOff('squad:event');
    if (detailRefreshTimer) clearInterval(detailRefreshTimer);
  });
</script>

<div class="wf-panel">
  <!-- ═══ HEADER (hidden in builder view) ═══ -->
  {#if view !== 'builder'}
  <div class="wf-header">
    {#if view === 'list'}
      <h2>Workflows</h2>
      <div class="header-actions">
        <button class="btn-accent" on:click={openVisualBuilder}>🎨 Visual Builder</button>
        <button class="btn-accent" on:click={() => { intentText = ''; generatedDef = null; view = 'intent'; }}>✨ Create from Intent</button>
        <button class="btn-secondary" on:click={openCreateBlank}>+ New Workflow</button>
      </div>
    {:else}
      <button class="btn-ghost" on:click={backToList}>← Back</button>
      <h2>
        {#if view === 'intent'}Create from Intent
        {:else if view === 'create'}{editingId ? 'Edit Workflow' : 'Workflow Builder'}
        {:else if view === 'run_form'}Configure Run
        {:else}Run Details
        {/if}
      </h2>
      <div style="flex:1"></div>
    {/if}
  </div>
  {/if}

  {#if error && view !== 'builder'}
    <div class="error-bar">
      <span>{error}</span>
      <button class="error-dismiss" on:click={() => error = ''}>✕</button>
    </div>
  {/if}

  <!-- ═══ LIST VIEW ═══ -->
  {#if view === 'list'}
    <div class="wf-body">
      <!-- Tabs: Templates / History -->
      <div class="tabs-row">
        <button class="tab" class:active={runsTab === 'templates'} on:click={() => runsTab = 'templates'}>
          Templates <span class="tab-count">{workflows.length}</span>
        </button>
        <button class="tab" class:active={runsTab === 'history'} on:click={() => runsTab = 'history'}>
          Run History <span class="tab-count">{runs.length}</span>
        </button>
        <button class="tab" class:active={runsTab === 'jobs'} on:click={() => runsTab = 'jobs'}>
          Saved Jobs <span class="tab-count">{jobs.length}</span>
        </button>
      </div>

      {#if runsTab === 'templates'}
        <!-- Filter bar -->
        <div class="filter-bar">
          <div class="cat-pills">
            {#each categories as cat}
              <button class="cat-pill" class:active={filterCat === cat}
                on:click={() => filterCat = cat}>
                {#if cat !== 'all'}<span class="cat-dot" style="background:{CAT_COLORS[cat] || '#64748b'}"></span>{/if}
                {cat}
              </button>
            {/each}
          </div>
          <input class="search-input" type="text" placeholder="Search workflows…" bind:value={filterText} />
        </div>

        <!-- Workflow cards -->
        {#if filteredWorkflows.length === 0}
          <div class="empty-state">
            <div class="empty-icon">⟐</div>
            <h3>No workflows found</h3>
            <p>Create one using natural language or build from scratch</p>
            <div style="display:flex;gap:8px;margin-top:12px">
              <button class="btn-accent" on:click={() => { intentText = ''; view = 'intent'; }}>✨ Create from Intent</button>
              <button class="btn-secondary" on:click={openCreateBlank}>+ Blank Workflow</button>
            </div>
          </div>
        {:else}
          <div class="wf-grid">
            {#each paginatedWorkflows as wf}
              <div class="wf-card">
                <div class="wf-card-top">
                  <span class="wf-cat-badge" style="background:{CAT_COLORS[wf.category] || '#64748b'}">
                    {CAT_ICONS[wf.category] || '⊡'} {wf.category}
                  </span>
                  <span class="wf-step-count">{wf.step_count} steps</span>
                </div>
                <h4 class="wf-card-title">{wf.name}</h4>
                <p class="wf-card-desc">{wf.description}</p>
                <div class="wf-steps-chips">
                  {#each wf.steps.slice(0, 5) as stepName, i}
                    <span class="step-chip"><span class="step-num">{i + 1}</span>{stepName}</span>
                  {/each}
                  {#if wf.steps.length > 5}
                    <span class="step-chip more">+{wf.steps.length - 5} more</span>
                  {/if}
                </div>
                <div class="wf-card-actions">
                  <button class="btn-run" on:click={() => openRunForm(wf)}>▶ Run</button>
                  <button class="btn-ghost-sm" on:click={() => openBuilderWithWorkflow(wf)} title="Open in Visual Builder">🎨 Builder</button>
                  {#if wf.category === 'custom'}
                    <button class="btn-ghost-sm" on:click={() => editWorkflow(wf)} title="Edit">✎ Edit</button>
                  {/if}
                  <button class="btn-ghost-sm" on:click={() => cloneWorkflow(wf)} title="Clone">⧉ Clone</button>
                  {#if wf.category === 'custom'}
                    <button class="btn-ghost-sm btn-danger" on:click={() => handleDelete(wf.id)} title="Delete">✕</button>
                  {/if}
                </div>
              </div>
            {/each}
          </div>
          {#if filteredWorkflows.length > wfPageSize}
            <div class="pagination">
              <button class="page-btn" disabled={wfPage <= 1} on:click={() => wfPage--}>← Prev</button>
              <span class="page-info">Page {wfPage} of {wfTotalPages} ({filteredWorkflows.length} total)</span>
              <button class="page-btn" disabled={wfPage >= wfTotalPages} on:click={() => wfPage++}>Next →</button>
            </div>
          {/if}
        {/if}

      {:else if runsTab === 'history'}
        <!-- Run History -->
        {#if runs.length === 0}
          <div class="empty-state">
            <div class="empty-icon">📋</div>
            <h3>No runs yet</h3>
            <p>Run a workflow to see execution history here</p>
          </div>
        {:else}
          <div class="run-table">
            <div class="run-table-header">
              <span class="rt-name">Workflow</span>
              <span class="rt-status">Status</span>
              <span class="rt-progress">Progress</span>
              <span class="rt-env">Env</span>
              <span class="rt-duration">Duration</span>
              <span class="rt-date">Started</span>
              <span class="rt-actions"></span>
            </div>
            {#each paginatedRuns as run}
              <div class="run-table-row" on:click={() => openRunDetail(run.id)} on:keypress={() => openRunDetail(run.id)}>
                <span class="rt-name">{run.workflow_name}</span>
                <span class="rt-status">
                  <span class="status-badge" style="color:{(STATUS_COLORS[run.status] || STATUS_COLORS.pending).color};background:{(STATUS_COLORS[run.status] || STATUS_COLORS.pending).bg}">
                    {#if run.status === 'running'}<span class="pulse-dot"></span>{/if}
                    {run.status}
                  </span>
                </span>
                <span class="rt-progress">{run.current_step}/{run.total_steps}</span>
                <span class="rt-env"><span class="env-chip">{run.environment}</span></span>
                <span class="rt-duration">{fmtDuration(run.duration_ms)}</span>
                <span class="rt-date">{fmtDate(run.started_at)}</span>
                <span class="rt-actions" on:click|stopPropagation on:keypress|stopPropagation>
                  <button class="btn-ghost-sm" on:click={() => rerunWithEdit(run.workflow_id, run.workflow_name, {}, run.environment)} title="Rerun with edit">✏️</button>
                </span>
              </div>
            {/each}
          </div>
          {#if runs.length > runPageSize}
            <div class="pagination">
              <button class="page-btn" disabled={runPage <= 1} on:click={() => runPage--}>← Prev</button>
              <span class="page-info">Page {runPage} of {runTotalPages} ({runs.length} total)</span>
              <button class="page-btn" disabled={runPage >= runTotalPages} on:click={() => runPage++}>Next →</button>
            </div>
          {/if}
        {/if}

      {:else if runsTab === 'jobs'}
        <!-- Saved Jobs -->
        {#if jobs.length === 0}
          <div class="empty-state">
            <div class="empty-icon">💼</div>
            <h3>No saved jobs</h3>
            <p>Run a workflow and click "Save as Job" to save it with pre-filled parameters for easy rerun</p>
          </div>
        {:else}
          <div class="jobs-grid">
            {#each paginatedJobs as job}
              <div class="job-card">
                <div class="job-card-top">
                  <h4 class="job-name">{job.name}</h4>
                  <span class="env-chip">{job.environment}</span>
                </div>
                <div class="job-meta">
                  <span class="job-wf-name">⟐ {job.workflow_name}</span>
                  <span class="job-runs">{job.run_count} run{job.run_count !== 1 ? 's' : ''}</span>
                </div>
                {#if Object.keys(job.params || {}).length > 0}
                  <div class="job-params">
                    {#each Object.entries(job.params).slice(0, 4) as [k, v]}
                      <span class="job-param-chip" title="{k}: {v}">{k}: {v}</span>
                    {/each}
                    {#if Object.keys(job.params).length > 4}
                      <span class="job-param-chip more">+{Object.keys(job.params).length - 4} more</span>
                    {/if}
                  </div>
                {/if}
                {#if job.last_status}
                  <div class="job-last-run">
                    <span class="status-badge" style="color:{(STATUS_COLORS[job.last_status] || STATUS_COLORS.pending).color};background:{(STATUS_COLORS[job.last_status] || STATUS_COLORS.pending).bg}">
                      {job.last_status}
                    </span>
                    {#if job.last_run_at}
                      <span class="job-date">{fmtDate(job.last_run_at)}</span>
                    {/if}
                  </div>
                {/if}
                <div class="job-actions">
                  <button class="btn-run" on:click={() => rerunJob(job.id)} disabled={rerunningJobId === job.id}>
                    {rerunningJobId === job.id ? '⏳ Running…' : '▶ Rerun'}
                  </button>
                  <button class="btn-ghost-sm" on:click={() => editJob(job)} title="Edit & Run">✎ Edit</button>
                  {#if job.last_run_id}
                    <button class="btn-ghost-sm" on:click={() => openRunDetail(job.last_run_id)} title="View Last Run">📋</button>
                  {/if}
                  <button class="btn-ghost-sm btn-danger" on:click={() => deleteJob(job.id)} title="Delete Job">✕</button>
                </div>
              </div>
            {/each}
          </div>
          {#if jobs.length > jobPageSize}
            <div class="pagination">
              <button class="page-btn" disabled={jobPage <= 1} on:click={() => jobPage--}>← Prev</button>
              <span class="page-info">Page {jobPage} of {jobTotalPages} ({jobs.length} total)</span>
              <button class="page-btn" disabled={jobPage >= jobTotalPages} on:click={() => jobPage++}>Next →</button>
            </div>
          {/if}
        {/if}
      {/if}
    </div>

  <!-- ═══ VISUAL BUILDER VIEW (takes full panel space) ═══ -->
  {:else if view === 'builder'}
    <div class="wf-builder-container">
      <WorkflowBuilder
        editWorkflowId={builderEditId}
        editWorkflowName={builderEditName}
        editWorkflowDesc={builderEditDesc}
        editStepsJSON={builderEditSteps}
        on:back={backToList}
        on:run={handleBuilderRun}
      />
    </div>

  <!-- ═══ INTENT VIEW ═══ -->
  {:else if view === 'intent'}
    <div class="intent-view">
      <div class="intent-card">
        <div class="intent-icon">✨</div>
        <h3>Describe what you want to automate</h3>
        <p class="intent-hint">Use natural language — SquadLogic AI will generate a workflow with the right agents and steps.</p>
        <div class="intent-examples">
          <span class="intent-tag" on:click={() => intentText = 'Health check all services, then run API smoke tests, and create a Jira ticket if anything fails'} on:keypress={() => {}}>Health check + smoke test</span>
          <span class="intent-tag" on:click={() => intentText = 'Check Kubernetes pod status, collect logs from failing pods, and query Prometheus for error rate metrics'} on:keypress={() => {}}>K8s health + metrics</span>
          <span class="intent-tag" on:click={() => intentText = 'Run a security audit on all configured services — check headers, TLS, and exposed secrets'} on:keypress={() => {}}>Security audit</span>
          <span class="intent-tag" on:click={() => intentText = 'Verify database schema, run a test query, and compare results across environments'} on:keypress={() => {}}>DB verification</span>
        </div>
        <textarea
          class="intent-textarea"
          bind:value={intentText}
          placeholder="e.g. Run a smoke test on our staging API, check Kubernetes pods are healthy, then create a Jira ticket with the results…"
          rows="4"
        ></textarea>

        {#if resources}
          <div class="resource-summary">
            <span class="rs-label">Available resources:</span>
            {#if resources.databases?.length}<span class="rs-chip">🗄 {resources.databases.length} DB{resources.databases.length > 1 ? 's' : ''}</span>{/if}
            {#if resources.kubernetes}<span class="rs-chip">☸ K8s</span>{/if}
            {#if resources.jira?.length}<span class="rs-chip">📋 {resources.jira.length} Jira</span>{/if}
            {#if resources.github?.length}<span class="rs-chip">🐙 {resources.github.length} GitHub</span>{/if}
            {#if resources.confluence?.length}<span class="rs-chip">📝 {resources.confluence.length} Wiki</span>{/if}
            {#if resources.prometheus}<span class="rs-chip">📊 Prometheus</span>{/if}
            {#if resources.services?.length}<span class="rs-chip">🔌 {resources.services.length} Service{resources.services.length > 1 ? 's' : ''}</span>{/if}
          </div>
        {/if}

        <button class="btn-accent btn-lg" on:click={generateFromIntent} disabled={intentLoading || !intentText.trim()}>
          {#if intentLoading}
            <span class="spinner"></span> Generating…
          {:else}
            ✨ Generate Workflow
          {/if}
        </button>
        <button class="btn-ghost" style="margin-top:8px" on:click={openCreateBlank}>or build manually →</button>
      </div>
    </div>

  <!-- ═══ CREATE / EDIT VIEW ═══ -->
  {:else if view === 'create'}
    <div class="create-view">
      <div class="create-section">
        <h3>Workflow Details</h3>
        <div class="form-row">
          <label class="form-label">
            Name *
            <input bind:value={editDef.name} placeholder="e.g. API Smoke Test" />
          </label>
          <label class="form-label" style="max-width:180px">
            Category
            <select bind:value={editDef.category}>
              <option value="e2e">E2E</option>
              <option value="api">API</option>
              <option value="ui">UI</option>
              <option value="smoke">Smoke</option>
              <option value="security">Security</option>
              <option value="custom">Custom</option>
            </select>
          </label>
        </div>
        <label class="form-label">
          Description
          <input bind:value={editDef.description} placeholder="What does this workflow do?" />
        </label>
      </div>

      <!-- Steps -->
      <div class="create-section">
        <div class="section-header-row">
          <h3>Steps ({editSteps.length})</h3>
          <button class="btn-secondary btn-sm" on:click={addStep}>+ Add Step</button>
        </div>

        {#each editSteps as step, i}
          <div class="step-editor">
            <div class="step-editor-head">
              <span class="step-num">{i + 1}</span>
              <input class="step-name-input" bind:value={step.name} placeholder="Step name…" />
              <div class="step-editor-actions">
                <button class="btn-icon" on:click={() => moveStep(i, -1)} disabled={i === 0} title="Move up">↑</button>
                <button class="btn-icon" on:click={() => moveStep(i, 1)} disabled={i === editSteps.length - 1} title="Move down">↓</button>
                <button class="btn-icon btn-danger" on:click={() => removeStep(i)} title="Remove step">✕</button>
              </div>
            </div>
            <div class="step-editor-body">
              <label class="form-label">
                Agent
                <select bind:value={step.agent}>
                  <option value="">Select agent…</option>
                  {#each (resources?.agents || Object.keys(AGENT_TASKS)) as ag}
                    <option value={ag}>{ag}</option>
                  {/each}
                </select>
              </label>
              <label class="form-label">
                Task Type
                <select bind:value={step.task_type}>
                  <option value="">Select task…</option>
                  {#if step.agent && AGENT_TASKS[step.agent]}
                    {#each AGENT_TASKS[step.agent] as tt}
                      <option value={tt}>{tt}</option>
                    {/each}
                  {/if}
                </select>
              </label>
              <label class="form-label">
                Condition
                <select bind:value={step.condition}>
                  <option value="always">Always run</option>
                  <option value="prev_success">If previous succeeded</option>
                  <option value="prev_failed">If previous failed</option>
                  <option value="all_success">If all prior succeeded</option>
                </select>
              </label>
              <label class="form-label">
                On Failure
                <select bind:value={step.on_failure}>
                  <option value="stop">Stop workflow</option>
                  <option value="continue">Continue anyway</option>
                </select>
              </label>

              <!-- Resource dropdowns for common params -->
              {#if step.agent === 'DataTrace' && resources?.databases?.length}
                <label class="form-label">
                  Database
                  <select on:change={(e) => { step.params = { ...step.params, db_name: e.currentTarget.value }; editSteps = editSteps; }}>
                    <option value="">Select database…</option>
                    {#each resources.databases as db}
                      <option value={db.name} selected={step.params.db_name === db.name}>{db.name} ({db.driver} — {db.host}/{db.database})</option>
                    {/each}
                  </select>
                </label>
              {/if}
              {#if step.agent === 'OpsGuard' && resources?.kubernetes}
                <label class="form-label">
                  K8s Namespace
                  <input value={step.params.namespace || resources.kubernetes.namespace || 'default'}
                    on:input={(e) => { step.params = { ...step.params, namespace: e.currentTarget.value }; editSteps = editSteps; }}
                    placeholder="default" />
                </label>
              {/if}
              {#if (step.agent === 'APIProbe' || step.agent === 'TestRunner' || step.agent === 'EnvManager') && resources?.services?.length}
                <label class="form-label">
                  Target Service
                  <select on:change={(e) => {
                    const svc = resources?.services?.find(s => s.name === e.currentTarget.value);
                    if (svc) { step.params = { ...step.params, url: svc.base_url, health_path: svc.health_path }; editSteps = editSteps; }
                  }}>
                    <option value="">Select service…</option>
                    {#each resources.services as svc}
                      <option value={svc.name} selected={step.params.url === svc.base_url}>{svc.name} ({svc.base_url})</option>
                    {/each}
                  </select>
                </label>
              {/if}
              {#if step.agent === 'TaskMaster' && (resources?.jira?.length || resources?.github?.length)}
                <label class="form-label">
                  Issue Target
                  <select on:change={(e) => { step.params = { ...step.params, target: e.currentTarget.value }; editSteps = editSteps; }}>
                    <option value="">Select target…</option>
                    {#if resources?.jira?.length}
                      {#each resources.jira as j}
                        <option value={'jira:' + j.name} selected={step.params.target === 'jira:' + j.name}>Jira: {j.name} ({j.project_key})</option>
                      {/each}
                    {/if}
                    {#if resources?.github?.length}
                      {#each resources.github as g}
                        <option value={'github:' + g.name} selected={step.params.target === 'github:' + g.name}>GitHub: {g.name} ({g.repo})</option>
                      {/each}
                    {/if}
                  </select>
                </label>
              {/if}
              {#if step.agent === 'MetricsCollector' && resources?.prometheus}
                <label class="form-label">
                  PromQL Query
                  <input value={step.params.query || ''} placeholder="up{{}}, rate(http_requests_total[5m]), …"
                    on:input={(e) => { step.params = { ...step.params, query: e.currentTarget.value }; editSteps = editSteps; }} />
                </label>
              {/if}
            </div>
          </div>
        {/each}

        {#if editSteps.length === 0}
          <div class="empty-steps">
            <p>No steps yet. Click <strong>+ Add Step</strong> to begin building your workflow.</p>
          </div>
        {/if}
      </div>

      <div class="create-actions">
        <button class="btn-accent btn-lg" on:click={saveWorkflow}>💾 {editingId ? 'Update Workflow' : 'Save Workflow'}</button>
        <button class="btn-ghost" on:click={backToList}>Cancel</button>
      </div>
    </div>

  <!-- ═══ RUN FORM ═══ -->
  {:else if view === 'run_form' && selectedWorkflow}
    <div class="run-form-view">
      <div class="run-form-card">
        <div class="rfc-header">
          <span class="wf-cat-badge" style="background:{CAT_COLORS[selectedWorkflow.category] || '#64748b'}">
            {CAT_ICONS[selectedWorkflow.category] || '⊡'} {selectedWorkflow.category}
          </span>
          <h3>{selectedWorkflow.name}</h3>
        </div>
        <p class="rfc-desc">{selectedWorkflow.description}</p>

        <!-- Environment -->
        <label class="form-label">
          Environment
          <select bind:value={environment}>
            {#each (resources?.environments || ['dev', 'staging', 'production']) as env}
              <option value={env}>{env}</option>
            {/each}
          </select>
        </label>

        <!-- Params -->
        {#if selectedWorkflow.params && Object.keys(selectedWorkflow.params).length > 0}
          <div class="params-section">
            <h4>Parameters</h4>
            {#each Object.entries(selectedWorkflow.params) as [key, param]}
              <label class="form-label">
                {param.label} {param.required ? '*' : ''}

                <!-- Already a select type from definition -->
                {#if param.type === 'select' && param.options}
                  <select bind:value={paramValues[key]}>
                    {#each param.options as opt}
                      <option value={opt}>{opt}</option>
                    {/each}
                  </select>

                {:else if param.type === 'boolean'}
                  <select bind:value={paramValues[key]}>
                    <option value="true">Yes</option>
                    <option value="false">No</option>
                  </select>

                <!-- DB Connection dropdown -->
                {:else if getResourceType(key) === 'db' && resources?.databases?.length}
                  {#if !customMode[key]}
                    <select on:change={(e) => {
                      if (e.currentTarget.value === '__custom__') { customMode[key] = true; customMode = customMode; paramValues[key] = ''; }
                      else { paramValues[key] = e.currentTarget.value; }
                    }}>
                      <option value="">Select database…</option>
                      {#each resources.databases as db}
                        <option value={db.name} selected={paramValues[key] === db.name}>
                          {db.name} ({db.driver} — {db.host}/{db.database})
                        </option>
                      {/each}
                      <option value="__custom__">✏ Custom value…</option>
                    </select>
                  {:else}
                    <div class="custom-input-row">
                      <input bind:value={paramValues[key]} placeholder={param.placeholder || 'Enter connection string…'} />
                      <button class="btn-icon btn-sm" title="Pick from list" on:click={() => { customMode[key] = false; customMode = customMode; paramValues[key] = ''; }}>▼</button>
                    </div>
                  {/if}

                <!-- K8s Namespace dropdown -->
                {:else if getResourceType(key) === 'namespace' && resources?.kubernetes}
                  {#if !customMode[key]}
                    <select on:change={(e) => {
                      if (e.currentTarget.value === '__custom__') { customMode[key] = true; customMode = customMode; paramValues[key] = ''; }
                      else { paramValues[key] = e.currentTarget.value; }
                    }}>
                      <option value="default" selected={paramValues[key] === 'default'}>default</option>
                      {#if resources.kubernetes.namespace && resources.kubernetes.namespace !== 'default'}
                        <option value={resources.kubernetes.namespace} selected={paramValues[key] === resources.kubernetes.namespace}>
                          {resources.kubernetes.namespace} (configured)
                        </option>
                      {/if}
                      <option value="__custom__">✏ Custom namespace…</option>
                    </select>
                  {:else}
                    <div class="custom-input-row">
                      <input bind:value={paramValues[key]} placeholder="Enter namespace…" />
                      <button class="btn-icon btn-sm" title="Pick from list" on:click={() => { customMode[key] = false; customMode = customMode; paramValues[key] = resources?.kubernetes?.namespace || 'default'; }}>▼</button>
                    </div>
                  {/if}

                <!-- Service URL dropdown -->
                {:else if getResourceType(key) === 'service' && resources?.services?.length}
                  {#if !customMode[key]}
                    <select on:change={(e) => {
                      if (e.currentTarget.value === '__custom__') { customMode[key] = true; customMode = customMode; paramValues[key] = ''; }
                      else { paramValues[key] = e.currentTarget.value; }
                    }}>
                      <option value="">Select service…</option>
                      {#each resources.services as svc}
                        <option value={svc.base_url} selected={paramValues[key] === svc.base_url}>
                          {svc.name} ({svc.base_url})
                        </option>
                      {/each}
                      <option value="__custom__">✏ Custom URL…</option>
                    </select>
                  {:else}
                    <div class="custom-input-row">
                      <input bind:value={paramValues[key]} placeholder={param.placeholder || 'https://…'} />
                      <button class="btn-icon btn-sm" title="Pick from list" on:click={() => { customMode[key] = false; customMode = customMode; paramValues[key] = ''; }}>▼</button>
                    </div>
                  {/if}

                <!-- Default text input -->
                {:else}
                  <input bind:value={paramValues[key]} placeholder={param.placeholder || ''} />
                {/if}
              </label>
            {/each}
          </div>
        {/if}

        <!-- Steps preview -->
        <div class="steps-preview">
          <h4>Execution Plan ({selectedWorkflow.steps.length} steps)</h4>
          <div class="steps-flow">
            {#each selectedWorkflow.steps as stepName, i}
              <div class="flow-step">
                <span class="step-num">{i + 1}</span>
                <span class="flow-step-name">{stepName}</span>
              </div>
              {#if i < selectedWorkflow.steps.length - 1}
                <div class="flow-arrow">→</div>
              {/if}
            {/each}
          </div>
        </div>

        <div style="display:flex;gap:10px;align-items:center">
          <button class="btn-secondary btn-lg" on:click={async () => {
              if (!selectedWorkflow) return;
              validating = true; validationResult = null; error = '';
              try {
                const res = await DryRunWorkflow(selectedWorkflow.id, paramValues);
                validationResult = res;
              } catch (e) { error = String(e); }
              validating = false;
            }} disabled={validating}>
            {validating ? '⏳ Validating…' : '✅ Validate'}
          </button>
          <button class="btn-accent btn-lg" on:click={startRun} disabled={runLoading}>
            {#if runLoading}
              <span class="spinner"></span> Starting…
            {:else}
              ▶ Run Workflow
            {/if}
          </button>
        </div>

        <!-- Save as Job -->
        <div class="save-job-section">
          <h4>💼 Save as Job</h4>
          <p class="save-job-hint">Save this workflow with the current parameters for easy rerun later.</p>
          <div class="save-job-row">
            <input class="save-job-input" bind:value={jobName} placeholder="Job name, e.g. &quot;Nightly smoke test staging&quot;" />
            <button class="btn-secondary" on:click={saveAsJob} disabled={savingJob || !jobName.trim()}>
              {savingJob ? '⏳ Saving…' : '💾 Save Job'}
            </button>
          </div>
        </div>

        {#if validationResult}
          <div class="validation-result" style="margin-top:12px;padding:12px;border-radius:8px;background:{validationResult.valid ? '#f0fdf4' : '#fef2f2'};border:1px solid {validationResult.valid ? '#86efac' : '#fca5a5'}">
            <strong style="color:{validationResult.valid ? '#16a34a' : '#dc2626'}">
              {validationResult.valid ? '✅ Workflow is valid' : '❌ Validation failed'}
            </strong>
            <span style="margin-left:8px;font-size:12px;color:#64748b">{validationResult.issues?.length || 0} issue(s) found</span>
            {#if validationResult.issues?.length > 0}
              <ul style="margin:8px 0 0 16px;font-size:13px;list-style:none;padding:0">
                {#each validationResult.issues as issue}
                  <li style="padding:4px 0;color:{issue.severity === 'error' ? '#dc2626' : '#d97706'}">
                    {issue.severity === 'error' ? '🔴' : '🟡'}
                    <strong>Step {issue.step_index >= 0 ? issue.step_index + 1 : ''} {issue.step_name}:</strong>
                    {issue.message}
                  </li>
                {/each}
              </ul>
            {/if}
          </div>
        {/if}
      </div>
    </div>

  <!-- ═══ RUN DETAIL ═══ -->
  {:else if view === 'run_detail' && selectedRun}
    <div class="detail-view">
      <div class="detail-header">
        <div class="detail-title-row">
          <h3>{selectedRun.workflow_name}</h3>
          <span class="status-badge" style="color:{(STATUS_COLORS[selectedRun.status] || STATUS_COLORS.pending).color};background:{(STATUS_COLORS[selectedRun.status] || STATUS_COLORS.pending).bg}">
            {#if selectedRun.status === 'running'}<span class="pulse-dot"></span>{/if}
            {selectedRun.status}
          </span>
          <div class="detail-actions">
            <button class="btn-accent btn-sm" on:click={() => rerunWithEdit(selectedRun.workflow_id, selectedRun.workflow_name, selectedRun.params || {}, selectedRun.environment)}>
              ✏️ Rerun with Edit
            </button>
            <button class="btn-run btn-sm" on:click={rerunSame} disabled={runLoading || selectedRun.status === 'running'}>
              {runLoading ? '⏳ Running…' : '▶ Rerun Same'}
            </button>
          </div>
        </div>
        <div class="detail-meta">
          <div class="meta-item"><span class="meta-label">Environment</span><span class="env-chip">{selectedRun.environment}</span></div>
          <div class="meta-item"><span class="meta-label">Progress</span><span>{selectedRun.current_step} / {selectedRun.total_steps}</span></div>
          <div class="meta-item"><span class="meta-label">Duration</span><span>{fmtDuration(selectedRun.duration_ms)}</span></div>
          <div class="meta-item"><span class="meta-label">Started</span><span>{fmtDate(selectedRun.started_at)}</span></div>
        </div>
        <!-- Progress bar -->
        <div class="progress-bar-wrap">
          <div class="progress-bar"
            style="width:{selectedRun.total_steps > 0 ? Math.round((selectedRun.current_step / selectedRun.total_steps) * 100) : 0}%;
                   background:{selectedRun.status === 'failed' ? '#ef4444' : selectedRun.status === 'completed' ? '#22c55e' : '#3b82f6'}">
          </div>
        </div>
      </div>

      <!-- Step Timeline -->
      <div class="timeline">
        {#each (selectedRun.step_results || []) as sr, i}
          <div class="tl-step" class:success={sr.status === 'success'} class:failed={sr.status === 'failed'} class:skipped={sr.status === 'skipped'}>
            <div class="tl-connector">
              <div class="tl-dot" style="background:{(STATUS_COLORS[sr.status] || STATUS_COLORS.pending).color}"></div>
              {#if i < (selectedRun.step_results || []).length - 1}<div class="tl-line"></div>{/if}
            </div>
            <div class="tl-content">
              <div class="tl-header">
                <span class="tl-name">{sr.step_name}</span>
                <span class="agent-badge">{sr.agent}</span>
                <span class="status-badge sm" style="color:{(STATUS_COLORS[sr.status] || STATUS_COLORS.pending).color};background:{(STATUS_COLORS[sr.status] || STATUS_COLORS.pending).bg}">{sr.status}</span>
                <span class="tl-time">{fmtDuration(sr.duration_ms)}</span>
              </div>
              {#if sr.error}
                <div class="tl-error">{sr.error}</div>
              {/if}
              {#if sr.data && Object.keys(sr.data).length > 0}
                <details class="tl-data">
                  <summary>View output</summary>
                  <pre>{JSON.stringify(sr.data, null, 2)}</pre>
                </details>
              {/if}
            </div>
          </div>
        {/each}
        {#if (selectedRun.step_results || []).length === 0}
          <div class="empty-state" style="padding:32px">
            <span class="spinner" style="margin:0 auto 12px"></span>
            <p>Waiting for step results…</p>
          </div>
        {/if}
      </div>
    </div>
  {/if}
</div>

<style>
  /* ─── Layout ─── */
  .wf-panel { height: 100%; display: flex; flex-direction: column; overflow: hidden; background: #0f172a; }
  .wf-builder-container { flex: 1; overflow: hidden; display: flex; flex-direction: column; }
  .wf-header {
    display: flex; align-items: center; gap: 12px;
    padding: 14px 20px; border-bottom: 1px solid #1e293b; flex-shrink: 0;
  }
  .wf-header h2 { margin: 0; font-size: 17px; color: #f1f5f9; flex: 1; }
  .header-actions { display: flex; gap: 8px; }
  .wf-body { flex: 1; overflow-y: auto; padding: 16px 20px; }

  /* ─── Buttons ─── */
  .btn-accent {
    background: linear-gradient(135deg, #3b82f6, #6366f1); color: white; border: none;
    border-radius: 7px; padding: 8px 16px; font-size: 13px; cursor: pointer; font-weight: 600;
    transition: opacity 0.15s;
  }
  .btn-accent:hover { opacity: 0.9; }
  .btn-accent:disabled { opacity: 0.5; cursor: not-allowed; }
  .btn-accent.btn-lg { padding: 12px 24px; font-size: 14px; }
  .btn-secondary {
    background: #1e293b; color: #e2e8f0; border: 1px solid #334155;
    border-radius: 7px; padding: 8px 16px; font-size: 13px; cursor: pointer; transition: background 0.15s;
  }
  .btn-secondary:hover { background: #334155; }
  .btn-secondary.btn-sm { padding: 5px 12px; font-size: 12px; }
  .btn-ghost {
    background: none; color: #94a3b8; border: none; font-size: 13px;
    cursor: pointer; padding: 6px 12px; border-radius: 6px; transition: color 0.15s;
  }
  .btn-ghost:hover { color: #e2e8f0; }
  .btn-ghost-sm { background: none; color: #64748b; border: none; font-size: 12px; cursor: pointer; padding: 4px 8px; border-radius: 4px; }
  .btn-ghost-sm:hover { color: #e2e8f0; }
  .btn-ghost-sm.btn-danger:hover { color: #f87171; }
  .btn-run {
    background: #22c55e22; color: #4ade80; border: 1px solid #22c55e44;
    border-radius: 6px; padding: 5px 14px; font-size: 12px; cursor: pointer; font-weight: 600;
  }
  .btn-run:hover { background: #22c55e33; }
  .btn-icon {
    background: #1e293b; border: 1px solid #334155; color: #94a3b8;
    border-radius: 5px; width: 28px; height: 28px; font-size: 14px;
    cursor: pointer; display: inline-flex; align-items: center; justify-content: center;
  }
  .btn-icon:hover { background: #334155; color: #e2e8f0; }
  .btn-icon:disabled { opacity: 0.3; cursor: not-allowed; }
  .btn-icon.btn-danger:hover { color: #f87171; border-color: #7f1d1d; }

  /* ─── Error bar ─── */
  .error-bar {
    display: flex; align-items: center; justify-content: space-between;
    padding: 10px 20px; background: #7f1d1d; color: #fca5a5;
    font-size: 13px; border-bottom: 1px solid #991b1b; flex-shrink: 0;
  }
  .error-dismiss { background: none; border: none; color: #fca5a5; cursor: pointer; font-size: 14px; padding: 2px 6px; }

  /* ─── Tabs ─── */
  .tabs-row { display: flex; gap: 4px; margin-bottom: 16px; }
  .tab {
    background: none; border: none; color: #64748b; font-size: 13px; font-weight: 600;
    padding: 8px 16px; border-radius: 6px; cursor: pointer; transition: all 0.15s;
  }
  .tab:hover { color: #e2e8f0; }
  .tab.active { background: #1e293b; color: #f1f5f9; }
  .tab-count {
    font-size: 10px; background: #334155; color: #94a3b8;
    padding: 1px 6px; border-radius: 10px; margin-left: 4px;
  }
  .tab.active .tab-count { background: #334155; color: #e2e8f0; }

  /* ─── Filter bar ─── */
  .filter-bar { display: flex; align-items: center; gap: 12px; margin-bottom: 16px; flex-wrap: wrap; }
  .cat-pills { display: flex; gap: 4px; flex-wrap: wrap; }
  .cat-pill {
    background: #1e293b; border: 1px solid #334155; color: #94a3b8;
    font-size: 11px; padding: 4px 10px; border-radius: 20px; cursor: pointer;
    display: flex; align-items: center; gap: 4px; text-transform: capitalize;
    transition: all 0.15s;
  }
  .cat-pill:hover { border-color: #475569; color: #e2e8f0; }
  .cat-pill.active { background: #334155; color: #f1f5f9; border-color: #475569; }
  .cat-dot { width: 8px; height: 8px; border-radius: 50%; flex-shrink: 0; }
  .search-input {
    background: #1e293b; border: 1px solid #334155; border-radius: 6px;
    padding: 6px 12px; color: #e2e8f0; font-size: 12px; width: 180px;
    margin-left: auto;
  }
  .search-input:focus { outline: none; border-color: #3b82f6; }

  /* ─── Empty State ─── */
  .empty-state { text-align: center; padding: 48px 20px; color: #64748b; }
  .empty-icon { font-size: 40px; margin-bottom: 12px; opacity: 0.5; }
  .empty-state h3 { margin: 0 0 6px; color: #94a3b8; font-size: 15px; }
  .empty-state p { margin: 0; font-size: 13px; }

  /* ─── Workflow Cards Grid ─── */
  .wf-grid { display: grid; grid-template-columns: repeat(auto-fill, minmax(300px, 1fr)); gap: 12px; }
  .wf-card {
    background: #1e293b; border: 1px solid #334155; border-radius: 10px;
    padding: 16px; transition: border-color 0.15s, box-shadow 0.15s;
  }
  .wf-card:hover { border-color: #475569; box-shadow: 0 2px 12px #0003; }
  .wf-card-top { display: flex; align-items: center; gap: 8px; margin-bottom: 8px; }
  .wf-cat-badge {
    font-size: 10px; padding: 2px 8px; border-radius: 10px;
    color: white; text-transform: uppercase; font-weight: 700; letter-spacing: 0.5px;
  }
  .wf-step-count { font-size: 11px; color: #64748b; margin-left: auto; }
  .wf-card-title { margin: 0 0 4px; font-size: 14px; color: #f1f5f9; }
  .wf-card-desc { margin: 0 0 10px; font-size: 12px; color: #94a3b8; line-height: 1.5; display: -webkit-box; -webkit-line-clamp: 2; line-clamp: 2; -webkit-box-orient: vertical; overflow: hidden; }
  .wf-steps-chips { display: flex; flex-wrap: wrap; gap: 4px; margin-bottom: 12px; }
  .step-chip {
    font-size: 10px; padding: 2px 8px; border-radius: 4px;
    background: #0f172a; color: #94a3b8; display: inline-flex; align-items: center; gap: 4px;
  }
  .step-chip.more { color: #64748b; font-style: italic; }
  .step-num {
    display: inline-flex; align-items: center; justify-content: center;
    min-width: 16px; height: 16px; border-radius: 50%; background: #334155;
    color: #e2e8f0; font-size: 9px; font-weight: 700; flex-shrink: 0;
  }
  .wf-card-actions { display: flex; align-items: center; gap: 6px; padding-top: 10px; border-top: 1px solid #334155; }

  /* ─── Run History Table ─── */
  .run-table { border: 1px solid #1e293b; border-radius: 8px; overflow: hidden; }
  .run-table-header, .run-table-row {
    display: grid; grid-template-columns: 2fr 100px 80px 80px 80px 140px 40px;
    gap: 8px; padding: 10px 14px; align-items: center;
  }
  .run-table-header {
    background: #1e293b; font-size: 11px; color: #64748b; font-weight: 600; text-transform: uppercase; letter-spacing: 0.5px;
  }
  .run-table-row {
    font-size: 12px; color: #e2e8f0; border-top: 1px solid #1e293b;
    cursor: pointer; transition: background 0.12s;
  }
  .run-table-row:hover { background: #1e293b88; }
  .rt-name { font-weight: 600; }
  .status-badge {
    font-size: 10px; padding: 2px 8px; border-radius: 10px;
    text-transform: uppercase; font-weight: 600; letter-spacing: 0.5px;
    display: inline-flex; align-items: center; gap: 4px;
  }
  .status-badge.sm { font-size: 9px; padding: 1px 6px; }
  .env-chip {
    font-size: 10px; padding: 2px 8px; border-radius: 4px;
    background: #1e293b; color: #94a3b8; border: 1px solid #334155;
  }
  .rt-duration, .rt-date { color: #64748b; font-size: 11px; }

  /* ─── Intent View ─── */
  .intent-view { flex: 1; overflow-y: auto; display: flex; justify-content: center; padding: 32px 20px; }
  .intent-card {
    background: #1e293b; border: 1px solid #334155; border-radius: 14px;
    padding: 32px; max-width: 640px; width: 100%; text-align: center;
    display: flex; flex-direction: column; align-items: center;
  }
  .intent-icon { font-size: 36px; margin-bottom: 8px; }
  .intent-card h3 { margin: 0 0 6px; color: #f1f5f9; font-size: 18px; }
  .intent-hint { color: #94a3b8; font-size: 13px; margin: 0 0 16px; }
  .intent-examples { display: flex; flex-wrap: wrap; gap: 6px; justify-content: center; margin-bottom: 16px; }
  .intent-tag {
    font-size: 11px; padding: 4px 12px; border-radius: 20px;
    background: #0f172a; color: #60a5fa; border: 1px solid #1e3a5f;
    cursor: pointer; transition: all 0.15s;
  }
  .intent-tag:hover { background: #1e3a5f; color: #93bbfd; }
  .intent-textarea {
    width: 100%; background: #0f172a; border: 1px solid #334155; border-radius: 8px;
    padding: 12px 14px; color: #e2e8f0; font-size: 13px; line-height: 1.6;
    resize: vertical; min-height: 80px; margin-bottom: 12px; font-family: inherit;
  }
  .intent-textarea:focus { outline: none; border-color: #3b82f6; }
  .intent-textarea::placeholder { color: #475569; }
  .resource-summary {
    display: flex; flex-wrap: wrap; gap: 6px; justify-content: center;
    margin-bottom: 16px; align-items: center;
  }
  .rs-label { font-size: 11px; color: #64748b; }
  .rs-chip {
    font-size: 11px; padding: 2px 10px; border-radius: 4px;
    background: #0f172a; color: #94a3b8; border: 1px solid #334155;
  }

  /* ─── Create / Edit View ─── */
  .create-view { flex: 1; overflow-y: auto; padding: 20px; }
  .create-section {
    background: #1e293b; border: 1px solid #334155; border-radius: 10px;
    padding: 20px; margin-bottom: 16px;
  }
  .create-section h3 { margin: 0 0 14px; font-size: 14px; color: #94a3b8; }
  .section-header-row { display: flex; justify-content: space-between; align-items: center; margin-bottom: 14px; }
  .section-header-row h3 { margin: 0; }
  .form-row { display: flex; gap: 12px; }
  .form-label {
    display: flex; flex-direction: column; gap: 4px; font-size: 12px; color: #94a3b8;
    margin-bottom: 10px; flex: 1;
  }
  .form-label input, .form-label select, select, input:not([type="checkbox"]) {
    background: #0f172a; border: 1px solid #334155; border-radius: 6px;
    padding: 8px 12px; color: #e2e8f0; font-size: 13px; width: 100%; box-sizing: border-box;
  }
  .form-label input:focus, .form-label select:focus, select:focus, input:focus { outline: none; border-color: #3b82f6; }

  /* Step Editor */
  .step-editor {
    background: #0f172a; border: 1px solid #334155; border-radius: 8px;
    margin-bottom: 10px; overflow: hidden;
  }
  .step-editor-head {
    display: flex; align-items: center; gap: 10px;
    padding: 10px 14px; background: #0f172a; border-bottom: 1px solid #334155;
  }
  .step-name-input {
    flex: 1; background: transparent !important; border: none !important;
    color: #f1f5f9; font-size: 13px; font-weight: 600; padding: 0 !important;
  }
  .step-name-input:focus { outline: none; }
  .step-editor-actions { display: flex; gap: 4px; }
  .step-editor-body { padding: 14px; display: grid; grid-template-columns: 1fr 1fr; gap: 10px; }
  .step-editor-body .form-label { margin-bottom: 0; }
  .empty-steps { padding: 24px; text-align: center; color: #64748b; font-size: 13px; }
  .empty-steps strong { color: #94a3b8; }
  .create-actions { display: flex; gap: 10px; align-items: center; }

  /* ─── Run Form View ─── */
  .run-form-view { flex: 1; overflow-y: auto; display: flex; justify-content: center; padding: 24px 20px; }
  .run-form-card {
    background: #1e293b; border: 1px solid #334155; border-radius: 12px;
    padding: 24px; max-width: 600px; width: 100%;
  }
  .rfc-header { display: flex; align-items: center; gap: 10px; margin-bottom: 8px; }
  .rfc-header h3 { margin: 0; color: #f1f5f9; font-size: 16px; }
  .rfc-desc { margin: 0 0 16px; font-size: 13px; color: #94a3b8; }
  .params-section { margin: 16px 0; }
  .params-section h4 { margin: 0 0 10px; font-size: 13px; color: #94a3b8; }
  .steps-preview { margin: 16px 0; }
  .steps-preview h4 { margin: 0 0 10px; font-size: 13px; color: #94a3b8; }
  .steps-flow { display: flex; flex-wrap: wrap; align-items: center; gap: 4px; }
  .flow-step {
    display: flex; align-items: center; gap: 6px; background: #0f172a;
    padding: 6px 12px; border-radius: 6px; font-size: 12px; color: #e2e8f0;
  }
  .flow-step-name { white-space: nowrap; }
  .flow-arrow { color: #475569; font-size: 14px; }

  /* ─── Run Detail View ─── */
  .detail-view { flex: 1; overflow-y: auto; padding: 20px; }
  .detail-header {
    background: #1e293b; border: 1px solid #334155; border-radius: 10px;
    padding: 20px; margin-bottom: 16px;
  }
  .detail-title-row { display: flex; align-items: center; gap: 12px; margin-bottom: 12px; flex-wrap: wrap; }
  .detail-title-row h3 { margin: 0; font-size: 16px; color: #f1f5f9; flex: 1; }
  .detail-actions { display: flex; gap: 8px; flex-shrink: 0; }
  .btn-sm { padding: 5px 12px; font-size: 12px; }
  .rt-actions { display: flex; justify-content: center; }
  .detail-meta { display: flex; gap: 24px; flex-wrap: wrap; margin-bottom: 14px; }
  .meta-item { display: flex; flex-direction: column; gap: 2px; }
  .meta-label { font-size: 10px; color: #64748b; text-transform: uppercase; letter-spacing: 0.5px; }
  .meta-item span:last-child { font-size: 13px; color: #e2e8f0; }
  .progress-bar-wrap { height: 4px; background: #334155; border-radius: 2px; overflow: hidden; }
  .progress-bar { height: 100%; border-radius: 2px; transition: width 0.5s ease; }

  /* ─── Timeline ─── */
  .timeline { display: flex; flex-direction: column; }
  .tl-step { display: flex; gap: 14px; }
  .tl-connector { display: flex; flex-direction: column; align-items: center; width: 20px; flex-shrink: 0; }
  .tl-dot { width: 12px; height: 12px; border-radius: 50%; flex-shrink: 0; margin-top: 4px; }
  .tl-line { width: 2px; flex: 1; background: #334155; margin: 4px 0; }
  .tl-content {
    background: #1e293b; border: 1px solid #334155; border-radius: 8px;
    padding: 12px 14px; flex: 1; margin-bottom: 8px;
  }
  .tl-header { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; }
  .tl-name { font-size: 13px; font-weight: 600; color: #e2e8f0; flex: 1; }
  .agent-badge { font-size: 10px; color: #60a5fa; background: #1e3a5f; padding: 2px 8px; border-radius: 4px; }
  .tl-time { font-size: 11px; color: #64748b; }
  .tl-error {
    font-size: 12px; color: #f87171; background: #7f1d1d22;
    padding: 6px 10px; border-radius: 4px; margin-top: 8px;
  }
  .tl-data { margin-top: 8px; }
  .tl-data summary { font-size: 11px; color: #60a5fa; cursor: pointer; padding: 4px 0; }
  .tl-data pre {
    margin: 4px 0 0; font-size: 11px; color: #94a3b8; background: #0f172a;
    padding: 8px 10px; border-radius: 4px; overflow-x: auto; max-height: 200px;
    overflow-y: auto; white-space: pre-wrap; word-break: break-word;
  }

  /* ─── Utilities ─── */
  .spinner {
    display: inline-block; width: 16px; height: 16px;
    border: 2px solid #ffffff44; border-top-color: white;
    border-radius: 50%; animation: spin 0.6s linear infinite;
  }
  .pulse-dot {
    width: 6px; height: 6px; border-radius: 50%; background: currentColor;
    animation: pulse 1.2s ease-in-out infinite;
  }
  /* ─── Custom Input Row ─── */
  .custom-input-row { display: flex; gap: 4px; align-items: center; }
  .custom-input-row input { flex: 1; }
  .btn-icon.btn-sm { width: 32px; height: 32px; font-size: 11px; flex-shrink: 0; }

  @keyframes spin { to { transform: rotate(360deg); } }
  @keyframes pulse { 0%, 100% { opacity: 1; } 50% { opacity: 0.3; } }

  /* ─── Jobs ─── */
  .jobs-grid { display: grid; grid-template-columns: repeat(auto-fill, minmax(320px, 1fr)); gap: 16px; padding: 4px 0; }

  /* ─── Pagination ─── */
  .pagination { display: flex; align-items: center; justify-content: center; gap: 1rem; padding: 0.75rem 0 0.25rem; border-top: 1px solid #334155; margin-top: 0.5rem; }
  .page-btn { background: #1e293b; border: 1px solid #334155; color: #94a3b8; padding: 0.3rem 0.8rem; border-radius: 4px; cursor: pointer; font-size: 0.78rem; }
  .page-btn:hover:not(:disabled) { background: #3b82f6; color: white; border-color: #3b82f6; }
  .page-btn:disabled { opacity: 0.4; cursor: not-allowed; }
  .page-info { font-size: 0.78rem; color: #94a3b8; }

  .job-card {
    background: #1e293b; border-radius: 12px; padding: 16px; border: 1px solid #334155;
    display: flex; flex-direction: column; gap: 10px; transition: border-color 0.2s;
  }
  .job-card:hover { border-color: #475569; }
  .job-card-top { display: flex; align-items: center; justify-content: space-between; gap: 8px; }
  .job-name { margin: 0; font-size: 15px; color: #e2e8f0; font-weight: 600; }
  .job-meta { display: flex; align-items: center; gap: 12px; font-size: 12px; color: #94a3b8; }
  .job-wf-name { color: #818cf8; }
  .job-runs { color: #64748b; }
  .job-params { display: flex; flex-wrap: wrap; gap: 4px; }
  .job-param-chip {
    font-size: 11px; padding: 2px 8px; border-radius: 6px;
    background: #0f172a; color: #94a3b8; border: 1px solid #334155;
    max-width: 180px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap;
  }
  .job-param-chip.more { color: #64748b; font-style: italic; }
  .job-last-run { display: flex; align-items: center; gap: 8px; }
  .job-date { font-size: 11px; color: #64748b; }
  .job-actions { display: flex; gap: 6px; margin-top: 4px; }

  /* ─── Save as Job ─── */
  .save-job-section {
    margin-top: 16px; padding: 14px; border-radius: 10px;
    background: #1e293b; border: 1px dashed #334155;
  }
  .save-job-section h4 { margin: 0 0 4px; font-size: 14px; color: #e2e8f0; }
  .save-job-hint { margin: 0 0 10px; font-size: 12px; color: #94a3b8; }
  .save-job-row { display: flex; gap: 8px; align-items: center; }
  .save-job-input {
    flex: 1; padding: 8px 12px; border-radius: 8px;
    background: #0f172a; border: 1px solid #334155; color: #e2e8f0;
    font-size: 13px;
  }
  .save-job-input::placeholder { color: #475569; }
</style>
