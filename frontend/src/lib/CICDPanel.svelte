<script lang="ts">
  import { onMount } from 'svelte';
  import { GetCICDPipelines, GetConfiguredResources } from '../../wailsjs/go/main/App';
  import { BrowserOpenURL } from '../../wailsjs/runtime/runtime';

  let runs: any[] = [];
  let loading = true;
  let filterStatus = 'all';

  // Pagination
  let page = 1;
  let pageSize = 25;
  let total = 0;
  let stats: any = {};

  // Instance (repo) filter
  let githubInstances: { name: string; repo: string }[] = [];
  let selectedInstance = '';

  const STATUS_ICON: Record<string, string> = {
    completed: '✓',
    in_progress: '⟳',
    queued: '◻',
    action_required: '⚠',
  };

  const CONCLUSION_COLORS: Record<string, string> = {
    success: '#22c55e',
    failure: '#ef4444',
    cancelled: '#64748b',
    skipped: '#94a3b8',
    timed_out: '#f97316',
    action_required: '#eab308',
  };

  function statusColor(run: any): string {
    if (run.status === 'in_progress') return '#3b82f6';
    return CONCLUSION_COLORS[run.conclusion] || '#64748b';
  }

  $: filteredList = filterStatus === 'all' ? runs
    : filterStatus === 'failed' ? runs.filter(r => r.conclusion === 'failure')
    : filterStatus === 'running' ? runs.filter(r => r.status === 'in_progress')
    : filterStatus === 'success' ? runs.filter(r => r.conclusion === 'success')
    : runs;

  $: totalPages = Math.max(1, Math.ceil(total / pageSize));

  function timeAgo(dateStr: string): string {
    const diff = Date.now() - new Date(dateStr).getTime();
    const mins = Math.floor(diff / 60000);
    if (mins < 60) return `${mins}m ago`;
    const hours = Math.floor(mins / 60);
    if (hours < 24) return `${hours}h ago`;
    return `${Math.floor(hours / 24)}d ago`;
  }

  async function loadResources() {
    try {
      const res = await GetConfiguredResources();
      githubInstances = (res.github || []).map((g: any) => ({ name: g.name, repo: g.repo }));
    } catch (_) {}
  }

  async function load() {
    loading = true;
    try {
      const result = await GetCICDPipelines(selectedInstance, page, pageSize);
      runs = result.items || [];
      total = result.total || 0;
      stats = result.stats || {};
    } catch (e) {
      console.error('CICDPanel load error:', e);
    }
    loading = false;
  }

  function goPage(p: number) {
    if (p < 1 || p > totalPages) return;
    page = p;
    load();
  }

  function onInstanceChange(e: Event) {
    selectedInstance = (e.target as HTMLSelectElement).value;
    page = 1;
    load();
  }

  function openUrl(url: string) {
    if (url) BrowserOpenURL(url);
  }

  onMount(async () => {
    await loadResources();
    await load();
  });
</script>

<div class="cicd-panel">
  <div class="header">
    <h2>CI/CD Pipelines</h2>
    <div class="filters">
      <button class:active={filterStatus === 'all'} on:click={() => filterStatus = 'all'}>All</button>
      <button class:active={filterStatus === 'running'} on:click={() => filterStatus = 'running'}>Running</button>
      <button class:active={filterStatus === 'failed'} on:click={() => filterStatus = 'failed'}>Failed</button>
      <button class:active={filterStatus === 'success'} on:click={() => filterStatus = 'success'}>Success</button>
    </div>
    {#if githubInstances.length > 1}
      <select class="filter-select" value={selectedInstance} on:change={onInstanceChange}>
        <option value="">All Repos</option>
        {#each githubInstances as g}
          <option value={g.name}>{g.name} ({g.repo})</option>
        {/each}
      </select>
    {/if}
    <button class="refresh-btn" on:click={load}>↻</button>
  </div>

  {#if loading}
    <p class="loading">Loading pipeline data...</p>
  {:else if total === 0}
    <p class="empty">No CI/CD runs found. Configure GitHub repos to see pipeline data.</p>
  {:else}
    <div class="stats-row">
      <div class="mini-stat">
        <span class="val">{total}</span>
        <span class="lbl">Total Runs</span>
      </div>
      <div class="mini-stat success">
        <span class="val">{stats.success || 0}</span>
        <span class="lbl">Passed</span>
      </div>
      <div class="mini-stat failure">
        <span class="val">{stats.failed || 0}</span>
        <span class="lbl">Failed</span>
      </div>
      <div class="mini-stat running">
        <span class="val">{stats.running || 0}</span>
        <span class="lbl">Running</span>
      </div>
    </div>

    <div class="run-list">
      {#each filteredList as run}
        <div class="run-row" style="border-left: 3px solid {statusColor(run)}" on:click={() => openUrl(run.url)} role="button" tabindex="0" on:keydown={(e) => e.key === 'Enter' && openUrl(run.url)}>
          <div class="run-icon" style="color:{statusColor(run)}">{STATUS_ICON[run.status] || '●'}</div>
          <div class="run-info">
            <div class="run-name">{run.name}</div>
            <div class="run-meta">
              <span class="branch">⎇ {run.branch}</span>
              <span class="event">{run.event}</span>
              {#if run.actor}
                <span class="actor">{run.actor}</span>
              {/if}
              <span class="instance">{run.instance}/{run.repo}</span>
            </div>
          </div>
          <div class="run-right">
            <span class="conclusion" style="color:{statusColor(run)}">{run.conclusion || run.status}</span>
            <span class="time">{timeAgo(run.created_at)}</span>
          </div>
        </div>
      {/each}
    </div>

    <div class="pagination">
      <button class="page-btn" disabled={page <= 1} on:click={() => goPage(page - 1)}>← Prev</button>
      <span class="page-info">Page {page} of {totalPages} ({total} total)</span>
      <button class="page-btn" disabled={page >= totalPages} on:click={() => goPage(page + 1)}>Next →</button>
    </div>
  {/if}
</div>

<style>
  .cicd-panel { padding: 1rem; height: 100%; display: flex; flex-direction: column; overflow: hidden; }
  .header { display: flex; align-items: center; gap: 1rem; margin-bottom: 1rem; flex-wrap: wrap; }
  .header h2 { margin: 0; font-size: 1.2rem; color: var(--text-primary, #e2e8f0); }
  .filters { display: flex; gap: 0.3rem; }
  .filters button { background: var(--bg-secondary, #1e293b); border: 1px solid var(--border, #334155); color: var(--text-secondary, #94a3b8); padding: 0.25rem 0.6rem; border-radius: 4px; cursor: pointer; font-size: 0.78rem; }
  .filters button.active { background: #3b82f6; color: white; border-color: #3b82f6; }
  .filter-select { background: var(--bg-secondary, #1e293b); color: var(--text-primary, #e2e8f0); border: 1px solid var(--border, #334155); border-radius: 4px; padding: 0.25rem 0.5rem; font-size: 0.78rem; cursor: pointer; }
  .filter-select:focus { outline: 1px solid #3b82f6; }
  .refresh-btn { background: none; border: 1px solid var(--border, #334155); color: var(--text-secondary, #94a3b8); padding: 0.3rem 0.6rem; border-radius: 4px; cursor: pointer; margin-left: auto; }
  .loading, .empty { color: var(--text-secondary, #94a3b8); text-align: center; margin-top: 2rem; }

  .stats-row { display: flex; gap: 0.75rem; margin-bottom: 1rem; }
  .mini-stat { background: var(--bg-secondary, #1e293b); border-radius: 6px; padding: 0.6rem 1rem; text-align: center; flex: 1; }
  .mini-stat .val { display: block; font-size: 1.4rem; font-weight: 700; color: var(--text-primary, #e2e8f0); }
  .mini-stat .lbl { font-size: 0.72rem; color: var(--text-secondary, #94a3b8); }
  .mini-stat.success .val { color: #22c55e; }
  .mini-stat.failure .val { color: #ef4444; }
  .mini-stat.running .val { color: #3b82f6; }

  .run-list { flex: 1; overflow-y: auto; display: flex; flex-direction: column; gap: 0.4rem; }
  .run-row { display: flex; align-items: center; gap: 0.75rem; background: var(--bg-secondary, #1e293b); border-radius: 6px; padding: 0.6rem 0.8rem; cursor: pointer; transition: background 0.15s; }
  .run-row:hover { background: var(--bg-hover, #273348); }
  .run-icon { font-size: 1rem; width: 1.5rem; text-align: center; }
  .run-info { flex: 1; min-width: 0; }
  .run-name { font-size: 0.85rem; color: var(--text-primary, #e2e8f0); font-weight: 500; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
  .run-meta { display: flex; gap: 0.5rem; font-size: 0.72rem; color: var(--text-secondary, #94a3b8); margin-top: 0.2rem; flex-wrap: wrap; }
  .branch { color: #60a5fa; }
  .run-right { text-align: right; white-space: nowrap; }
  .conclusion { font-size: 0.78rem; font-weight: 600; display: block; }
  .time { font-size: 0.7rem; color: var(--text-secondary, #94a3b8); }

  .pagination { display: flex; align-items: center; justify-content: center; gap: 1rem; padding: 0.75rem 0 0.25rem; border-top: 1px solid var(--border, #334155); margin-top: 0.5rem; }
  .page-btn { background: var(--bg-secondary, #1e293b); border: 1px solid var(--border, #334155); color: var(--text-secondary, #94a3b8); padding: 0.3rem 0.8rem; border-radius: 4px; cursor: pointer; font-size: 0.78rem; }
  .page-btn:hover:not(:disabled) { background: #3b82f6; color: white; border-color: #3b82f6; }
  .page-btn:disabled { opacity: 0.4; cursor: not-allowed; }
  .page-info { font-size: 0.78rem; color: var(--text-secondary, #94a3b8); }
</style>
