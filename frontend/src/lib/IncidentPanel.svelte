<script lang="ts">
  import { onMount } from 'svelte';
  import { GetIncidents, GetConfiguredResources, GetDatabaseObservability } from '../../wailsjs/go/main/App';

  let incidents: any[] = [];
  let loading = true;
  let filterSource = '';

  // Pagination
  let page = 1;
  let pageSize = 25;
  let total = 0;
  let stats: any = {};

  // Filter dropdowns
  let clusters: string[] = [];
  let selectedCluster = '';
  let jiraProjects: { name: string; project_key: string }[] = [];
  let selectedJiraProject = '';
  let selectedPriority = '';
  let dbConnections: string[] = [];
  let selectedIncident: any = null;

  const PRIORITIES = ['Highest', 'High', 'Medium', 'Low', 'Lowest'];

  function sourceIcon(source: string): string {
    if (source === 'kubernetes') return '☸';
    if (source === 'jira') return '🎫';
    if (source === 'database') return '🛢';
    return '●';
  }

  function typeColor(type: string): string {
    if (type === 'warning') return '#f97316';
    if (type === 'bug') return '#ef4444';
    if (type === 'database') return '#38bdf8';
    return '#64748b';
  }

  $: totalPages = Math.max(1, Math.ceil(total / pageSize));

  async function loadResources() {
    try {
      const res = await GetConfiguredResources();
      clusters = Array.isArray(res.k8s) ? res.k8s.map((k: any) => k.name || k.context) : (res.kubernetes ? [res.kubernetes.context || 'primary'].filter(Boolean) : []);
      jiraProjects = (res.jira || []).map((j: any) => ({ name: j.name, project_key: j.project_key }));
      dbConnections = (res.databases || []).map((db: any) => db.name);
    } catch (_) {}
  }

  async function load() {
    loading = true;
    try {
      const result = await GetIncidents(filterSource === 'database' ? '' : filterSource, selectedCluster, selectedJiraProject, selectedPriority, 1, 500);
      let merged = result.items || [];
      let dbCount = 0;
      if (filterSource === '' || filterSource === 'database') {
        const dbObs = await GetDatabaseObservability('');
        const dbItems = (dbObs?.connections || []).flatMap((conn: any) => (conn.incidents || []).map((incident: any) => ({ ...incident, source: 'database', connection: conn.name || incident.connection })));
        dbCount = dbItems.length;
        if (filterSource === 'database') {
          merged = dbItems;
        } else {
          merged = [...merged, ...dbItems];
        }
      }
      total = merged.length;
      stats = { ...(result.stats || {}), db_count: dbCount };
      const start = (page - 1) * pageSize;
      incidents = merged.slice(start, start + pageSize);
    } catch (e) {
      console.error('IncidentPanel load error:', e);
    }
    loading = false;
  }

  function onSourceChange(src: string) {
    filterSource = src;
    if (src === 'kubernetes') { selectedJiraProject = ''; selectedPriority = ''; }
    if (src === 'jira') { selectedCluster = ''; }
    if (src === 'database') { selectedCluster = ''; selectedJiraProject = ''; }
    page = 1;
    load();
  }

  function onClusterChange(e: Event) {
    selectedCluster = (e.target as HTMLSelectElement).value;
    page = 1;
    load();
  }

  function onJiraProjectChange(e: Event) {
    selectedJiraProject = (e.target as HTMLSelectElement).value;
    page = 1;
    load();
  }

  function onPriorityChange(e: Event) {
    selectedPriority = (e.target as HTMLSelectElement).value;
    page = 1;
    load();
  }

  function goPage(p: number) {
    if (p < 1 || p > totalPages) return;
    page = p;
    load();
  }

  function openIncident(inc: any) {
    selectedIncident = inc;
  }

  function closeIncident() {
    selectedIncident = null;
  }

  function incidentDetailEntries(inc: any): [string, any][] {
    const skip = new Set(['affected_sessions', 'source']);
    return Object.entries(inc || {})
      .filter(([k, v]) => !skip.has(k) && v !== null && v !== undefined && v !== '')
      .map(([k, v]) => [k, v] as [string, any]);
  }

  function detailLabel(key: string): string {
    return key.replace(/_/g, ' ');
  }

  function detailValue(value: any): string {
    if (value === null || value === undefined || value === '') return '-';
    if (typeof value === 'object') {
      try { return JSON.stringify(value, null, 2); } catch { return String(value); }
    }
    return String(value);
  }

  onMount(async () => {
    await loadResources();
    await load();
  });
</script>

<div class="incident-panel">
  <div class="header">
    <h2>Incidents &amp; Alerts</h2>
    <div class="source-filters">
      <button class:active={filterSource === ''} on:click={() => onSourceChange('')}>All</button>
      <button class:active={filterSource === 'kubernetes'} on:click={() => onSourceChange('kubernetes')}>K8s</button>
      <button class:active={filterSource === 'jira'} on:click={() => onSourceChange('jira')}>Jira Bugs</button>
      <button class:active={filterSource === 'database'} on:click={() => onSourceChange('database')}>Database</button>
    </div>
    <div class="dropdown-filters">
      {#if filterSource !== 'jira' && filterSource !== 'database' && clusters.length > 0}
        <select class="filter-select" value={selectedCluster} on:change={onClusterChange}>
          <option value="">All Clusters</option>
          {#each clusters as c}
            <option value={c}>{c}</option>
          {/each}
        </select>
      {/if}
      {#if filterSource !== 'kubernetes' && filterSource !== 'database' && jiraProjects.length > 0}
        <select class="filter-select" value={selectedJiraProject} on:change={onJiraProjectChange}>
          <option value="">All Jira Projects</option>
          {#each jiraProjects as p}
            <option value={p.project_key}>{p.name || p.project_key}</option>
          {/each}
        </select>
      {/if}
      {#if filterSource !== 'kubernetes' && filterSource !== 'database'}
        <select class="filter-select" value={selectedPriority} on:change={onPriorityChange}>
          <option value="">All Priorities</option>
          {#each PRIORITIES as pr}
            <option value={pr}>{pr}</option>
          {/each}
        </select>
      {/if}
    </div>
    <button class="refresh-btn" on:click={load}>↻</button>
  </div>

  {#if loading}
    <p class="loading">Loading incidents...</p>
  {:else if total === 0}
    <p class="empty">No incidents or alerts found. Connect K8s, Jira, or database resources to see data.</p>
  {:else}
    <div class="stats-row">
      <div class="mini-stat">
        <span class="val">{total}</span>
        <span class="lbl">Total</span>
      </div>
      <div class="mini-stat k8s">
        <span class="val">{stats.k8s_count || 0}</span>
        <span class="lbl">K8s Warnings</span>
      </div>
      <div class="mini-stat jira">
        <span class="val">{stats.jira_count || 0}</span>
        <span class="lbl">Jira Bugs</span>
      </div>
      <div class="mini-stat db">
        <span class="val">{stats.db_count || 0}</span>
        <span class="lbl">DB Incidents</span>
      </div>
    </div>

    <div class="incident-list">
      {#each incidents as inc}
        <div
          class="incident-row clickable"
          style="border-left: 3px solid {typeColor(inc.type)}"
          role="button"
          tabindex="0"
          on:click={() => openIncident(inc)}
          on:keydown={(e) => e.key === 'Enter' && openIncident(inc)}
        >
          <span class="source-icon">{sourceIcon(inc.source)}</span>
          <div class="inc-content">
            {#if inc.source === 'jira'}
              <div class="inc-title">
                <span class="issue-key">{inc.key}</span>
                {inc.summary}
              </div>
              <div class="inc-meta">
                {#if inc.priority}<span class="priority">{inc.priority}</span>{/if}
                {#if inc.status}<span class="status">{inc.status}</span>{/if}
                {#if inc.assignee}<span class="assignee">{inc.assignee}</span>{/if}
                <span class="inst">{inc.instance}</span>
              </div>
            {:else if inc.source === 'database'}
              <div class="inc-title">{inc.title}</div>
              <div class="inc-meta">
                <span class="cluster">DB {inc.connection}</span>
                <span class="type-label">{inc.severity || inc.type}</span>
              </div>
              <div class="inc-meta">
                <span>{inc.message}</span>
              </div>
            {:else}
              <div class="inc-title">{inc.message}</div>
              <div class="inc-meta">
                <span class="cluster">☸ {inc.cluster}</span>
                <span class="type-label">{inc.type}</span>
              </div>
            {/if}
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

  {#if selectedIncident}
    <div
      class="modal-backdrop"
      role="button"
      tabindex="0"
      aria-label="Close incident details"
      on:click|self={closeIncident}
      on:keydown={(e) => (e.key === 'Escape' || e.key === 'Enter') && closeIncident()}
    >
      <div class="modal" role="dialog" aria-modal="true">
        <div class="modal-header">
          <div>
            <h3>{selectedIncident.title || selectedIncident.summary || selectedIncident.message || 'Incident Details'}</h3>
            <div class="modal-source-row">
              <span class="modal-source-badge" style="background: {typeColor(selectedIncident.type)}20; color: {typeColor(selectedIncident.type)}; border: 1px solid {typeColor(selectedIncident.type)}40">
                {sourceIcon(selectedIncident.source)} {selectedIncident.source || 'unknown'}
              </span>
              {#if selectedIncident.severity}
                <span class="modal-severity {selectedIncident.severity}">{selectedIncident.severity}</span>
              {/if}
              {#if selectedIncident.priority}
                <span class="modal-severity">{selectedIncident.priority}</span>
              {/if}
              {#if selectedIncident.type}
                <span class="modal-type-label">{selectedIncident.type}</span>
              {/if}
            </div>
          </div>
          <button class="close-btn" on:click={closeIncident}>✕</button>
        </div>

        <div class="modal-body">
          <div class="modal-grid">
            {#each incidentDetailEntries(selectedIncident) as [key, value]}
              <div class="modal-field">
                <span class="modal-key">{detailLabel(key)}</span>
                <pre class="modal-value">{detailValue(value)}</pre>
              </div>
            {/each}
          </div>

          {#if selectedIncident.affected_sessions?.length}
            <div class="modal-sessions">
              <div class="modal-sessions-header">Affected Sessions ({selectedIncident.affected_sessions.length})</div>
              <div class="modal-sessions-list">
                {#each selectedIncident.affected_sessions as session}
                  <div class="modal-session-card">
                    <div class="modal-session-meta">
                      <strong>{session.username || session.session_id || 'session'}</strong>
                      <span>ID: {session.session_id || '-'}</span>
                      <span>{session.query_age_sec || 0}s</span>
                      <span>{session.state || '-'}</span>
                      <span>{session.client_address || session.client_ip || '-'}</span>
                      {#if session.database_name}<span>DB: {session.database_name}</span>{/if}
                    </div>
                    {#if session.current_query}
                      <pre class="modal-query-text">{session.current_query}</pre>
                    {:else if session.state === 'Sleep' || session.state === 'idle'}
                      <div class="modal-query-hint">Session is idle ({session.state}) — last query not retained by the database engine.</div>
                    {:else}
                      <div class="modal-query-hint">No query text available.</div>
                    {/if}
                  </div>
                {/each}
              </div>
            </div>
          {/if}
        </div>
      </div>
    </div>
  {/if}
</div>

<style>
  .incident-panel { padding: 1rem; height: 100%; display: flex; flex-direction: column; overflow: hidden; }
  .header { display: flex; align-items: center; gap: 1rem; margin-bottom: 1rem; flex-wrap: wrap; }
  .header h2 { margin: 0; font-size: 1.2rem; color: var(--text-primary, #e2e8f0); }
  .source-filters { display: flex; gap: 0.3rem; }
  .source-filters button { background: var(--bg-secondary, #1e293b); border: 1px solid var(--border, #334155); color: var(--text-secondary, #94a3b8); padding: 0.25rem 0.6rem; border-radius: 4px; cursor: pointer; font-size: 0.78rem; }
  .source-filters button.active { background: #3b82f6; color: white; border-color: #3b82f6; }
  .dropdown-filters { display: flex; gap: 0.4rem; align-items: center; }
  .filter-select { background: var(--bg-secondary, #1e293b); color: var(--text-primary, #e2e8f0); border: 1px solid var(--border, #334155); border-radius: 4px; padding: 0.3rem 0.5rem; font-size: 0.8rem; cursor: pointer; }
  .filter-select:focus { outline: 1px solid #3b82f6; }
  .refresh-btn { background: none; border: 1px solid var(--border, #334155); color: var(--text-secondary, #94a3b8); padding: 0.3rem 0.6rem; border-radius: 4px; cursor: pointer; margin-left: auto; }
  .loading, .empty { color: var(--text-secondary, #94a3b8); text-align: center; margin-top: 2rem; }

  .stats-row { display: flex; gap: 0.75rem; margin-bottom: 1rem; }
  .mini-stat { background: var(--bg-secondary, #1e293b); border-radius: 6px; padding: 0.6rem 1rem; text-align: center; flex: 1; }
  .mini-stat .val { display: block; font-size: 1.4rem; font-weight: 700; color: var(--text-primary, #e2e8f0); }
  .mini-stat .lbl { font-size: 0.72rem; color: var(--text-secondary, #94a3b8); }
  .mini-stat.k8s .val { color: #f97316; }
  .mini-stat.jira .val { color: #ef4444; }
  .mini-stat.db .val { color: #38bdf8; }

  .incident-list { flex: 1; overflow-y: auto; display: flex; flex-direction: column; gap: 0.4rem; }
  .incident-row { display: flex; align-items: flex-start; gap: 0.6rem; background: var(--bg-secondary, #1e293b); border-radius: 6px; padding: 0.6rem 0.8rem; }
  .incident-row.clickable { cursor: pointer; transition: background 0.15s ease, border-color 0.15s ease; }
  .incident-row.clickable:hover { background: #253046; }
  .incident-row.clickable:focus-visible { outline: 1px solid #38bdf8; outline-offset: -1px; }
  .source-icon { font-size: 1rem; width: 1.5rem; text-align: center; flex-shrink: 0; margin-top: 0.1rem; }
  .inc-content { flex: 1; min-width: 0; }
  .inc-title { font-size: 0.85rem; color: var(--text-primary, #e2e8f0); line-height: 1.3; }
  .issue-key { color: #60a5fa; font-weight: 600; margin-right: 0.4rem; }
  .inc-meta { display: flex; gap: 0.5rem; font-size: 0.72rem; color: var(--text-secondary, #94a3b8); margin-top: 0.2rem; flex-wrap: wrap; }
  .priority { font-weight: 600; }
  .cluster { color: #60a5fa; }

  .pagination { display: flex; align-items: center; justify-content: center; gap: 1rem; padding: 0.75rem 0 0.25rem; border-top: 1px solid var(--border, #334155); margin-top: 0.5rem; }
  .page-btn { background: var(--bg-secondary, #1e293b); border: 1px solid var(--border, #334155); color: var(--text-secondary, #94a3b8); padding: 0.3rem 0.8rem; border-radius: 4px; cursor: pointer; font-size: 0.78rem; }
  .page-btn:hover:not(:disabled) { background: #3b82f6; color: white; border-color: #3b82f6; }
  .page-btn:disabled { opacity: 0.4; cursor: not-allowed; }
  .page-info { font-size: 0.78rem; color: var(--text-secondary, #94a3b8); }

  /* ── Incident Detail Modal ── */
  .modal-backdrop {
    position: fixed; inset: 0; z-index: 300;
    background: rgba(2, 6, 23, 0.82);
    display: flex; align-items: center; justify-content: center;
    padding: 24px;
  }
  .modal {
    width: min(960px, 100%); max-height: calc(100vh - 48px);
    overflow: auto;
    border: 1px solid #334155; border-radius: 14px;
    background: #0b1220;
    box-shadow: 0 30px 80px rgba(0,0,0,0.5);
  }
  .modal-header {
    display: flex; align-items: flex-start; justify-content: space-between;
    gap: 16px; padding: 18px 20px 14px;
    border-bottom: 1px solid #1e293b;
  }
  .modal-header h3 { margin: 0; font-size: 16px; color: #e2e8f0; line-height: 1.35; }
  .modal-source-row {
    display: flex; gap: 8px; align-items: center; margin-top: 6px; flex-wrap: wrap;
  }
  .modal-source-badge {
    display: inline-block; padding: 2px 10px; border-radius: 10px;
    font-size: 11px; font-weight: 600; text-transform: capitalize;
  }
  .modal-severity {
    font-size: 11px; font-weight: 700; text-transform: uppercase;
    padding: 2px 8px; border-radius: 10px;
    background: #7f1d1d33; color: #fca5a5; border: 1px solid #7f1d1d66;
  }
  .modal-severity.warning { background: #78350f33; color: #fbbf24; border-color: #78350f66; }
  .modal-severity.critical { background: #7f1d1d33; color: #ef4444; border-color: #7f1d1d66; }
  .modal-type-label { font-size: 11px; color: #94a3b8; }
  .close-btn {
    background: none; border: 1px solid #334155; color: #94a3b8;
    width: 28px; height: 28px; border-radius: 6px; cursor: pointer;
    font-size: 14px; display: flex; align-items: center; justify-content: center;
    flex-shrink: 0;
  }
  .close-btn:hover { background: #1e293b; color: #e2e8f0; }
  .modal-body { padding: 16px 20px 20px; }
  .modal-grid {
    display: grid; grid-template-columns: repeat(auto-fit, minmax(240px, 1fr));
    gap: 10px; margin-bottom: 16px;
  }
  .modal-field {
    padding: 10px 12px; border: 1px solid #1e293b; border-radius: 8px;
    background: #111827;
  }
  .modal-key {
    display: block; margin-bottom: 6px; font-size: 10px;
    text-transform: uppercase; letter-spacing: 0.06em; color: #94a3b8;
  }
  .modal-value {
    margin: 0; white-space: pre-wrap; word-break: break-word;
    color: #dbeafe; font-size: 12px; line-height: 1.45;
    font-family: 'SF Mono', 'JetBrains Mono', monospace;
  }
  .modal-sessions { margin-top: 4px; }
  .modal-sessions-header {
    font-size: 12px; text-transform: uppercase; letter-spacing: 0.06em;
    color: #94a3b8; margin-bottom: 10px;
  }
  .modal-sessions-list { display: flex; flex-direction: column; gap: 10px; }
  .modal-session-card {
    border: 1px solid #1e293b; border-radius: 8px; background: #111827;
    padding: 10px 12px;
  }
  .modal-session-meta {
    display: flex; flex-wrap: wrap; gap: 6px 12px;
    font-size: 11px; color: #94a3b8; margin-bottom: 8px;
  }
  .modal-session-meta strong { color: #e2e8f0; }
  .modal-query-text {
    margin: 0; padding: 8px 10px; background: #0b1220;
    border-radius: 6px; color: #93c5fd; font-size: 11px;
    font-family: 'SF Mono', 'JetBrains Mono', monospace;
    white-space: pre-wrap; word-break: break-word;
    max-height: 180px; overflow: auto;
  }
  .modal-query-hint {
    padding: 6px 10px; background: #111827; border-radius: 6px;
    border: 1px dashed #334155; font-size: 11px; color: #94a3b8; font-style: italic;
  }

  @media (max-width: 720px) {
    .modal-backdrop { padding: 12px; }
    .modal { width: 100%; max-height: calc(100vh - 24px); }
    .modal-grid { grid-template-columns: 1fr; }
  }
</style>
