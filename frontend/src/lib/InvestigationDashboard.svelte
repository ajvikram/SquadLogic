<script lang="ts">
  import { onMount, onDestroy } from 'svelte';
  import { EventsOn, EventsOff } from '../../wailsjs/runtime/runtime';
  import { ListInvestigations, StartInvestigation, ListAgents, GetInvestigationDetail } from '../../wailsjs/go/main/App';
  import type { Investigation, AgentInfo, JobDef, InvestigationDetail } from '../types';

  let investigations: Investigation[] = [];
  let agents: AgentInfo[] = [];
  let showForm = false;
  let error = '';
  let selectedDetail: InvestigationDetail | null = null;
  let invPage = 1;
  const invPageSize = 20;

  let form = {
    title: '',
    environment: 'dev',
    agent: '',
    taskType: 'scan',
    params: '',
  };

  const STATUS_STYLES: Record<string, { color: string; bg: string }> = {
    running: { color: '#60a5fa', bg: '#1e3a5f' },
    completed: { color: '#4ade80', bg: '#14532d' },
    failed: { color: '#f87171', bg: '#7f1d1d' },
    pending: { color: '#fbbf24', bg: '#78350f' },
  };

  async function refresh() {
    try {
      const [inv, ag] = await Promise.all([ListInvestigations(), ListAgents()]);
      investigations = (inv || []) as Investigation[];
      agents = (ag || []) as AgentInfo[];
      if (!form.agent && agents.length > 0) form.agent = agents[0].name;
    } catch (e) {
      console.error('Investigation refresh error:', e);
    }
  }

  async function handleStart() {
    error = '';
    if (!form.title.trim()) { error = 'Title is required.'; return; }
    if (!form.agent) { error = 'Select an agent.'; return; }

    let params: Record<string, any> = {};
    if (form.params.trim()) {
      try {
        params = JSON.parse(form.params);
      } catch {
        error = 'Params must be valid JSON.';
        return;
      }
    }

    const jobs: JobDef[] = [{ agent: form.agent, task_type: form.taskType, params }];
    try {
      await StartInvestigation(form.title, '', form.environment, jobs);
      form = { title: '', environment: 'dev', agent: agents[0]?.name || '', taskType: 'scan', params: '' };
      showForm = false;
      await refresh();
    } catch (e: any) {
      error = e?.message || String(e);
    }
  }

  async function openDetail(invId: string) {
    try {
      const d = await GetInvestigationDetail(invId);
      if (!d) {
        error = 'Investigation detail not found';
        return;
      }
      selectedDetail = d as InvestigationDetail;
    } catch (e: any) {
      error = e?.message || String(e);
    }
  }

  function closeDetail() {
    selectedDetail = null;
  }

  onMount(() => {
    refresh();
    EventsOn('squad:event', (ev: any) => {
      if (ev?.type?.startsWith('investigation.') || ev?.type?.startsWith('job.')) refresh();
    });
  });

  onDestroy(() => { EventsOff('squad:event'); });

  $: invTotalPages = Math.max(1, Math.ceil(investigations.length / invPageSize));
  $: paginatedInvestigations = investigations.slice((invPage - 1) * invPageSize, invPage * invPageSize);
  function invGoPage(p: number) { if (p >= 1 && p <= invTotalPages) invPage = p; }
</script>

<div class="panel">
  <div class="panel-header">
    <h2>Investigations</h2>
    <button class="btn-primary" on:click={() => (showForm = !showForm)}>
      {showForm ? 'Cancel' : '+ New'}
    </button>
  </div>

  {#if error}
    <div class="error-bar">{error}</div>
  {/if}

  {#if showForm}
    <form class="inv-form" on:submit|preventDefault={handleStart}>
      <div class="form-row">
        <label>
          Title
          <input bind:value={form.title} placeholder="e.g. API health check" />
        </label>
        <label>
          Environment
          <select bind:value={form.environment}>
            <option value="dev">dev</option>
            <option value="staging">staging</option>
            <option value="production">production</option>
          </select>
        </label>
      </div>
      <div class="form-row">
        <label>
          Agent
          <select bind:value={form.agent}>
            {#each agents as ag}
              <option value={ag.name}>{ag.name}</option>
            {/each}
          </select>
        </label>
        <label>
          Task Type
          <input bind:value={form.taskType} placeholder="scan, test, probe..." />
        </label>
      </div>
      <label class="full-width">
        Parameters (JSON)
        <textarea bind:value={form.params} rows="3" placeholder="Optional JSON parameters"></textarea>
      </label>
      <button type="submit" class="btn-primary">Start Investigation</button>
    </form>
  {/if}

  <div class="inv-list">
    {#if selectedDetail}
      <!-- Detail View -->
      <div class="detail-header">
        <button class="btn-back" on:click={closeDetail}>← Back</button>
        <h3>{selectedDetail.title}</h3>
        <span class="inv-status" style="color:{(STATUS_STYLES[selectedDetail.status] || STATUS_STYLES.pending).color};background:{(STATUS_STYLES[selectedDetail.status] || STATUS_STYLES.pending).bg}">{selectedDetail.status}</span>
      </div>
      <div class="detail-meta">
        <span>Environment: <strong>{selectedDetail.environment}</strong></span>
        <span>Created: {new Date(selectedDetail.created_at).toLocaleString()}</span>
        {#if selectedDetail.description}
          <span>Description: {selectedDetail.description}</span>
        {/if}
      </div>

      <h4 class="detail-section-title">Jobs ({selectedDetail.jobs?.length || 0})</h4>
      {#each (selectedDetail.jobs || []) as job}
        <div class="detail-card">
          <div class="detail-card-header">
            <span class="agent-badge">{job.agent_name}</span>
            <span class="task-badge">{job.task_type}</span>
          </div>
          {#if job.params && Object.keys(job.params).length > 0}
            <pre class="detail-json">{JSON.stringify(job.params, null, 2)}</pre>
          {/if}
        </div>
      {/each}

      <h4 class="detail-section-title">Results ({selectedDetail.results?.length || 0})</h4>
      {#each (selectedDetail.results || []) as result}
        {@const rst = STATUS_STYLES[result.status] || STATUS_STYLES.pending}
        <div class="detail-card">
          <div class="detail-card-header">
            <span class="agent-badge">{result.agent_name}</span>
            <span class="inv-status" style="color:{rst.color};background:{rst.bg}">{result.status}</span>
            <span class="duration">{result.duration_ms}ms</span>
          </div>
          {#if result.error}
            <div class="result-error">{result.error}</div>
          {/if}
          {#if result.data && Object.keys(result.data).length > 0}
            <pre class="detail-json">{JSON.stringify(result.data, null, 2)}</pre>
          {/if}
        </div>
      {/each}
      {#if !selectedDetail.results || selectedDetail.results.length === 0}
        <p class="empty">No results yet. Investigation may still be running.</p>
      {/if}
    {:else}
      <!-- List View -->
      {#each paginatedInvestigations as inv}
        {@const st = STATUS_STYLES[inv.status] || STATUS_STYLES.pending}
        <div class="inv-card clickable" on:click={() => openDetail(inv.id)} on:keypress={() => openDetail(inv.id)}>
          <div class="inv-top">
            <span class="inv-title">{inv.title}</span>
            <span class="inv-status" style="color:{st.color};background:{st.bg}">{inv.status}</span>
          </div>
          <div class="inv-meta">
            <span class="meta-item">Env: {inv.environment}</span>
            <span class="meta-item">Jobs: {inv.job_count}</span>
            <span class="meta-item">Results: {inv.result_count}</span>
            <span class="meta-item date">{new Date(inv.created_at).toLocaleString()}</span>
          </div>
        </div>
      {/each}
      {#if investigations.length === 0 && !showForm}
        <p class="empty">No investigations yet. Click + New to start one.</p>
      {/if}
      {#if investigations.length > invPageSize}
        <div class="pagination">
          <button class="page-btn" disabled={invPage <= 1} on:click={() => invGoPage(invPage - 1)}>← Prev</button>
          <span class="page-info">Page {invPage} of {invTotalPages} ({investigations.length} total)</span>
          <button class="page-btn" disabled={invPage >= invTotalPages} on:click={() => invGoPage(invPage + 1)}>Next →</button>
        </div>
      {/if}
    {/if}
  </div>
</div>

<style>
  .panel { height: 100%; display: flex; flex-direction: column; overflow: hidden; }
  .panel-header {
    display: flex; justify-content: space-between; align-items: center;
    padding: 16px 20px; border-bottom: 1px solid #1e293b;
  }
  .panel-header h2 { margin: 0; font-size: 18px; color: #f1f5f9; }
  .error-bar {
    padding: 10px 20px; background: #7f1d1d; color: #fca5a5;
    font-size: 13px; border-bottom: 1px solid #991b1b;
  }
  .inv-form {
    padding: 16px 20px; background: #1e293b;
    border-bottom: 1px solid #334155; display: flex; flex-direction: column; gap: 12px;
  }
  .form-row { display: flex; gap: 12px; }
  .form-row label, .full-width { flex: 1; display: flex; flex-direction: column; gap: 4px; font-size: 12px; color: #94a3b8; }
  input, select, textarea {
    background: #0f172a; border: 1px solid #334155; border-radius: 6px;
    padding: 8px 12px; color: #e2e8f0; font-size: 13px; font-family: inherit;
  }
  input:focus, select:focus, textarea:focus { outline: none; border-color: #3b82f6; }
  .btn-primary {
    background: #2563eb; color: white; border: none; border-radius: 6px;
    padding: 8px 16px; font-size: 13px; cursor: pointer; font-weight: 600;
    align-self: flex-start;
  }
  .btn-primary:hover { background: #1d4ed8; }
  .inv-list { flex: 1; overflow-y: auto; padding: 16px; display: flex; flex-direction: column; gap: 8px; }
  .inv-card {
    background: #1e293b; border-radius: 8px; padding: 14px; border: 1px solid #334155;
  }
  .inv-top { display: flex; justify-content: space-between; align-items: center; margin-bottom: 8px; }
  .inv-title { font-size: 14px; font-weight: 600; color: #e2e8f0; }
  .inv-status {
    font-size: 11px; padding: 2px 8px; border-radius: 10px;
    text-transform: uppercase; font-weight: 600; letter-spacing: 0.5px;
  }
  .inv-meta { display: flex; gap: 16px; flex-wrap: wrap; }
  .meta-item { font-size: 12px; color: #64748b; }
  .date { margin-left: auto; }
  .empty { color: #64748b; text-align: center; padding: 40px; }
  .clickable { cursor: pointer; transition: border-color 0.15s; }
  .clickable:hover { border-color: #3b82f6; }
  .detail-header { display: flex; align-items: center; gap: 12px; margin-bottom: 12px; }
  .detail-header h3 { margin: 0; font-size: 16px; color: #f1f5f9; flex: 1; }
  .btn-back {
    background: #334155; color: #e2e8f0; border: none; border-radius: 6px;
    padding: 6px 14px; font-size: 12px; cursor: pointer;
  }
  .btn-back:hover { background: #475569; }
  .detail-meta { display: flex; gap: 20px; flex-wrap: wrap; font-size: 12px; color: #94a3b8; margin-bottom: 16px; }
  .detail-meta strong { color: #e2e8f0; }
  .detail-section-title { font-size: 13px; color: #94a3b8; margin: 16px 0 8px; border-top: 1px solid #1e293b; padding-top: 12px; }
  .detail-card {
    background: #1e293b; border-radius: 6px; padding: 12px; margin-bottom: 8px; border: 1px solid #334155;
  }
  .detail-card-header { display: flex; align-items: center; gap: 10px; margin-bottom: 6px; }
  .agent-badge { font-size: 12px; font-weight: 600; color: #60a5fa; background: #1e3a5f; padding: 2px 8px; border-radius: 4px; }
  .task-badge { font-size: 11px; color: #94a3b8; background: #0f172a; padding: 2px 8px; border-radius: 4px; }
  .duration { font-size: 11px; color: #64748b; margin-left: auto; }
  .result-error { font-size: 12px; color: #f87171; background: #7f1d1d22; padding: 6px 10px; border-radius: 4px; margin-bottom: 6px; }
  .detail-json {
    margin: 0; font-size: 11px; color: #94a3b8; background: #0f172a;
    padding: 8px 10px; border-radius: 4px; overflow-x: auto; max-height: 200px; overflow-y: auto;
    white-space: pre-wrap; word-break: break-word;
  }
  .pagination { display: flex; align-items: center; justify-content: center; gap: 1rem; padding: 0.75rem 0 0.25rem; border-top: 1px solid #334155; margin-top: 0.5rem; }
  .page-btn { background: #1e293b; border: 1px solid #334155; color: #94a3b8; padding: 0.3rem 0.8rem; border-radius: 4px; cursor: pointer; font-size: 0.78rem; }
  .page-btn:hover:not(:disabled) { background: #3b82f6; color: white; border-color: #3b82f6; }
  .page-btn:disabled { opacity: 0.4; cursor: not-allowed; }
  .page-info { font-size: 0.78rem; color: #94a3b8; }
</style>
