<script lang="ts">
  import { onMount } from 'svelte';
  import { GetTestCasesSummary } from '../../wailsjs/go/main/App';

  let total = 0;
  let passed = 0;
  let failed = 0;
  let skipped = 0;
  let suites: any[] = [];
  let loading = true;
  let tmPage = 1; const tmPageSize = 20;

  function passRate(): string {
    if (total === 0) return '—';
    return Math.round((passed / total) * 100) + '%';
  }

  async function load() {
    loading = true;
    try {
      const data = await GetTestCasesSummary();
      total = data.total || 0;
      passed = data.passed || 0;
      failed = data.failed || 0;
      skipped = data.skipped || 0;
      suites = data.test_suites || [];
    } catch (e) {
      console.error('TestManager load error:', e);
    }
    loading = false;
  }

  onMount(load);
  $: tmTotalPages = Math.max(1, Math.ceil(suites.length / tmPageSize));
  $: paginatedSuites = suites.slice((tmPage - 1) * tmPageSize, tmPage * tmPageSize);
</script>

<div class="test-manager">
  <div class="header">
    <h2>Test Case Manager</h2>
    <button class="refresh-btn" on:click={load}>↻</button>
  </div>

  {#if loading}
    <p class="loading">Loading test data...</p>
  {:else if total === 0 && suites.length === 0}
    <p class="empty">No test results available yet. Run workflows to generate test data.</p>
  {:else}
    <div class="stats-row">
      <div class="stat-card">
        <span class="val">{total}</span>
        <span class="lbl">Total</span>
      </div>
      <div class="stat-card success">
        <span class="val">{passed}</span>
        <span class="lbl">Passed</span>
      </div>
      <div class="stat-card failure">
        <span class="val">{failed}</span>
        <span class="lbl">Failed</span>
      </div>
      <div class="stat-card skip">
        <span class="val">{skipped}</span>
        <span class="lbl">Skipped</span>
      </div>
      <div class="stat-card rate">
        <span class="val">{passRate()}</span>
        <span class="lbl">Pass Rate</span>
      </div>
    </div>

    {#if suites.length > 0}
      <div class="section">
        <h3>Test Suites</h3>
        <div class="suite-list">
          {#each paginatedSuites as suite}
            <div class="suite-row" class:has-failures={suite.failed > 0}>
              <div class="suite-info">
                <span class="suite-name">{suite.name}</span>
                <span class="suite-meta">
                  {suite.steps} steps • {suite.status}
                  {#if suite.duration}
                    • {Math.round(suite.duration / 1000)}s
                  {/if}
                </span>
              </div>
              <div class="suite-results">
                {#if suite.passed > 0}
                  <span class="badge pass">{suite.passed} ✓</span>
                {/if}
                {#if suite.failed > 0}
                  <span class="badge fail">{suite.failed} ✗</span>
                {/if}
              </div>
            </div>
          {/each}
          {#if suites.length > tmPageSize}
            <div class="pagination">
              <button class="page-btn" disabled={tmPage <= 1} on:click={() => tmPage--}>← Prev</button>
              <span class="page-info">Page {tmPage} of {tmTotalPages} ({suites.length} total)</span>
              <button class="page-btn" disabled={tmPage >= tmTotalPages} on:click={() => tmPage++}>Next →</button>
            </div>
          {/if}
        </div>
      </div>
    {/if}
  {/if}
</div>

<style>
  .test-manager { padding: 1rem; height: 100%; display: flex; flex-direction: column; overflow: hidden; }
  .header { display: flex; align-items: center; gap: 1rem; margin-bottom: 1rem; }
  .header h2 { margin: 0; font-size: 1.2rem; color: var(--text-primary, #e2e8f0); }
  .refresh-btn { background: none; border: 1px solid var(--border, #334155); color: var(--text-secondary, #94a3b8); padding: 0.3rem 0.6rem; border-radius: 4px; cursor: pointer; margin-left: auto; }
  .loading, .empty { color: var(--text-secondary, #94a3b8); text-align: center; margin-top: 2rem; }

  .stats-row { display: flex; gap: 0.75rem; margin-bottom: 1rem; flex-wrap: wrap; }
  .stat-card { background: var(--bg-secondary, #1e293b); border-radius: 6px; padding: 0.8rem 1rem; text-align: center; flex: 1; min-width: 80px; }
  .stat-card .val { display: block; font-size: 1.5rem; font-weight: 700; color: var(--text-primary, #e2e8f0); }
  .stat-card .lbl { font-size: 0.72rem; color: var(--text-secondary, #94a3b8); }
  .stat-card.success .val { color: #22c55e; }
  .stat-card.failure .val { color: #ef4444; }
  .stat-card.skip .val { color: #94a3b8; }
  .stat-card.rate .val { color: #60a5fa; }

  .section { margin-top: 0.5rem; flex: 1; overflow-y: auto; }
  .section h3 { font-size: 0.9rem; color: var(--text-primary, #e2e8f0); margin: 0 0 0.5rem; }
  .suite-list { display: flex; flex-direction: column; gap: 0.4rem; }
  .suite-row { display: flex; align-items: center; justify-content: space-between; background: var(--bg-secondary, #1e293b); border-radius: 6px; padding: 0.6rem 0.8rem; border-left: 3px solid #22c55e; }
  .suite-row.has-failures { border-left-color: #ef4444; }
  .suite-name { font-size: 0.85rem; color: var(--text-primary, #e2e8f0); font-weight: 500; }
  .suite-meta { display: block; font-size: 0.72rem; color: var(--text-secondary, #94a3b8); margin-top: 0.15rem; }
  .suite-results { display: flex; gap: 0.4rem; }
  .badge { font-size: 0.72rem; padding: 0.15rem 0.5rem; border-radius: 10px; font-weight: 600; }
  .badge.pass { background: rgba(34, 197, 94, 0.15); color: #22c55e; }
  .badge.fail { background: rgba(239, 68, 68, 0.15); color: #ef4444; }
  .pagination { display: flex; align-items: center; justify-content: center; gap: 0.75rem; padding: 0.75rem 0 0.25rem; border-top: 1px solid var(--border-color, #334155); margin-top: 0.5rem; }
  .page-btn { background: var(--bg-tertiary, #1e293b); border: 1px solid var(--border-color, #334155); color: var(--text-primary, #e2e8f0); padding: 0.25rem 0.6rem; border-radius: 4px; font-size: 0.72rem; cursor: pointer; }
  .page-btn:disabled { opacity: 0.4; cursor: not-allowed; }
  .page-btn:hover:not(:disabled) { background: var(--bg-secondary, #334155); }
  .page-info { font-size: 0.72rem; color: var(--text-secondary, #94a3b8); }
</style>
