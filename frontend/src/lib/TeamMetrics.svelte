<script lang="ts">
  import { onMount } from 'svelte';
  import { GetTeamMetrics, GetConfiguredResources, GetK8sClusters } from '../../wailsjs/go/main/App';

  let jira: Record<string, any> = {};
  let github: Record<string, any> = {};
  let k8s: Record<string, any> = {};
  let loading = true;

  // Filter options
  let jiraProjects: { name: string; project_key: string }[] = [];
  let githubInstances: { name: string; repo: string }[] = [];
  let k8sClusters: { name: string }[] = [];

  // Selected filters
  let selectedJiraProject = '';
  let selectedGitHub = '';
  let selectedCluster = '';

  async function loadResources() {
    try {
      const res = await GetConfiguredResources();
      jiraProjects = (res.jira || []).map((j: any) => ({ name: j.name, project_key: j.project_key }));
      githubInstances = (res.github || []).map((g: any) => ({ name: g.name, repo: g.repo }));
    } catch (_) {}
    try {
      const clusters = await GetK8sClusters();
      k8sClusters = (clusters || []).map((c: any) => ({ name: c.name }));
    } catch (_) {}
  }

  async function load() {
    loading = true;
    try {
      const data = await GetTeamMetrics(selectedJiraProject, selectedGitHub, selectedCluster);
      jira = data.jira || {};
      github = data.github || {};
      k8s = data.k8s || {};
    } catch (e) {
      console.error('TeamMetrics load error:', e);
    }
    loading = false;
  }

  function onJiraChange(e: Event) { selectedJiraProject = (e.target as HTMLSelectElement).value; load(); }
  function onGitHubChange(e: Event) { selectedGitHub = (e.target as HTMLSelectElement).value; load(); }
  function onClusterChange(e: Event) { selectedCluster = (e.target as HTMLSelectElement).value; load(); }

  onMount(async () => {
    await loadResources();
    await load();
  });
</script>

<div class="metrics-panel">
  <div class="header">
    <h2>Team Metrics</h2>
    <button class="refresh-btn" on:click={load}>↻</button>
  </div>

  {#if loading}
    <p class="loading">Loading metrics...</p>
  {:else}
    <!-- Jira Metrics -->
    <div class="section">
      <div class="section-header">
        <h3>🎫 Jira — Project Velocity</h3>
        {#if jiraProjects.length > 1}
          <select class="filter-select" value={selectedJiraProject} on:change={onJiraChange}>
            <option value="">All Projects</option>
            {#each jiraProjects as p}
              <option value={p.project_key}>{p.name || p.project_key}</option>
            {/each}
          </select>
        {/if}
      </div>
      {#if Object.keys(jira).length === 0}
        <p class="empty-section">No Jira data available.</p>
      {:else}
        <div class="metric-grid">
          {#if jira.completed_7d !== undefined}
            <div class="metric-card success">
              <span class="val">{jira.completed_7d}</span>
              <span class="lbl">Completed (7d)</span>
            </div>
          {/if}
          {#if jira.created_7d !== undefined}
            <div class="metric-card">
              <span class="val">{jira.created_7d}</span>
              <span class="lbl">Created (7d)</span>
            </div>
          {/if}
          {#if jira.in_progress !== undefined}
            <div class="metric-card accent">
              <span class="val">{jira.in_progress}</span>
              <span class="lbl">In Progress</span>
            </div>
          {/if}
          {#if jira.open_total !== undefined}
            <div class="metric-card">
              <span class="val">{jira.open_total}</span>
              <span class="lbl">Open Total</span>
            </div>
          {/if}
          {#if jira.open_bugs !== undefined}
            <div class="metric-card danger">
              <span class="val">{jira.open_bugs}</span>
              <span class="lbl">Open Bugs</span>
            </div>
          {/if}
        </div>
      {/if}
    </div>

    <!-- GitHub Metrics -->
    <div class="section">
      <div class="section-header">
        <h3>🐙 GitHub — Code Throughput</h3>
        {#if githubInstances.length > 1}
          <select class="filter-select" value={selectedGitHub} on:change={onGitHubChange}>
            <option value="">All Instances</option>
            {#each githubInstances as g}
              <option value={g.name}>{g.name} ({g.repo})</option>
            {/each}
          </select>
        {/if}
      </div>
      {#if Object.keys(github).length === 0}
        <p class="empty-section">No GitHub data available.</p>
      {:else}
        <div class="metric-grid">
          {#if github.closed_prs_recent !== undefined}
            <div class="metric-card success">
              <span class="val">{github.closed_prs_recent}</span>
              <span class="lbl">Closed PRs (recent)</span>
            </div>
          {/if}
          {#if github.open_prs !== undefined}
            <div class="metric-card accent">
              <span class="val">{github.open_prs}</span>
              <span class="lbl">Open PRs</span>
            </div>
          {/if}
          {#if github.recent_commits !== undefined}
            <div class="metric-card">
              <span class="val">{github.recent_commits}</span>
              <span class="lbl">Commits (30d)</span>
            </div>
          {/if}
          {#if github.ci_success_rate !== undefined}
            <div class="metric-card" class:success={github.ci_success_rate >= 80} class:warning={github.ci_success_rate >= 50 && github.ci_success_rate < 80} class:danger={github.ci_success_rate < 50}>
              <span class="val">{Math.round(github.ci_success_rate)}%</span>
              <span class="lbl">CI Success Rate ({github.ci_total_runs} runs)</span>
            </div>
          {/if}
        </div>
      {/if}
    </div>

    <!-- K8s Metrics -->
    <div class="section">
      <div class="section-header">
        <h3>☸ Kubernetes — Cluster Health</h3>
        {#if k8sClusters.length > 1}
          <select class="filter-select" value={selectedCluster} on:change={onClusterChange}>
            <option value="">All Clusters</option>
            {#each k8sClusters as c}
              <option value={c.name}>{c.name}</option>
            {/each}
          </select>
        {/if}
      </div>
      {#if Object.keys(k8s).length === 0}
        <p class="empty-section">No K8s data available.</p>
      {:else}
        <div class="metric-grid">
          {#if k8s.total_pods !== undefined}
            <div class="metric-card">
              <span class="val">{k8s.total_pods}</span>
              <span class="lbl">Total Pods</span>
            </div>
          {/if}
          {#if k8s.running !== undefined}
            <div class="metric-card success">
              <span class="val">{k8s.running}</span>
              <span class="lbl">Running</span>
            </div>
          {/if}
          {#if k8s.pending !== undefined}
            <div class="metric-card warning">
              <span class="val">{k8s.pending}</span>
              <span class="lbl">Pending</span>
            </div>
          {/if}
          {#if k8s.failed !== undefined}
            <div class="metric-card danger">
              <span class="val">{k8s.failed}</span>
              <span class="lbl">Failed</span>
            </div>
          {/if}
          {#if k8s.total_restarts !== undefined}
            <div class="metric-card">
              <span class="val">{k8s.total_restarts}</span>
              <span class="lbl">Total Restarts</span>
            </div>
          {/if}
          {#if k8s.node_count !== undefined}
            <div class="metric-card">
              <span class="val">{k8s.node_count}</span>
              <span class="lbl">Nodes</span>
            </div>
          {/if}
        </div>
      {/if}
    </div>
  {/if}
</div>

<style>
  .metrics-panel { padding: 1rem; height: 100%; display: flex; flex-direction: column; overflow-y: auto; }
  .header { display: flex; align-items: center; gap: 1rem; margin-bottom: 1rem; }
  .header h2 { margin: 0; font-size: 1.2rem; color: var(--text-primary, #e2e8f0); }
  .refresh-btn { background: none; border: 1px solid var(--border, #334155); color: var(--text-secondary, #94a3b8); padding: 0.3rem 0.6rem; border-radius: 4px; cursor: pointer; margin-left: auto; }
  .loading { color: var(--text-secondary, #94a3b8); text-align: center; margin-top: 2rem; }

  .section { margin-bottom: 1.2rem; }
  .section-header { display: flex; align-items: center; justify-content: space-between; margin-bottom: 0.6rem; }
  .section-header h3 { font-size: 0.95rem; color: var(--text-primary, #e2e8f0); margin: 0; }
  .filter-select { background: var(--bg-secondary, #1e293b); color: var(--text-primary, #e2e8f0); border: 1px solid var(--border, #334155); border-radius: 4px; padding: 0.25rem 0.5rem; font-size: 0.78rem; cursor: pointer; }
  .filter-select:focus { outline: 1px solid #3b82f6; }
  .empty-section { font-size: 0.82rem; color: var(--text-secondary, #94a3b8); margin: 0.3rem 0; }

  .metric-grid { display: flex; gap: 0.6rem; flex-wrap: wrap; }
  .metric-card { background: var(--bg-secondary, #1e293b); border-radius: 8px; padding: 0.8rem 1rem; text-align: center; min-width: 100px; flex: 1; }
  .metric-card .val { display: block; font-size: 1.6rem; font-weight: 700; color: var(--text-primary, #e2e8f0); }
  .metric-card .lbl { font-size: 0.72rem; color: var(--text-secondary, #94a3b8); }
  .metric-card.success .val { color: #22c55e; }
  .metric-card.accent .val { color: #3b82f6; }
  .metric-card.warning .val { color: #eab308; }
  .metric-card.danger .val { color: #ef4444; }
</style>
