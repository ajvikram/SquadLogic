<script lang="ts">
  import { onMount } from 'svelte';
  import { GetSprintBoard, GetConfiguredResources } from '../../wailsjs/go/main/App';

  let columns: string[] = ['To Do', 'In Progress', 'In Review', 'Done'];
  let issues: any[] = [];
  let sprintName = '';
  let loading = true;

  // Filter state
  let projects: { name: string; project_key: string }[] = [];
  let selectedProject = '';
  let assignees: string[] = [];
  let selectedAssignee = '';

  // Sprint selection state
  let sprints: { id: number; name: string; state: string }[] = [];
  let selectedSprintId = 0;

  const STATUS_MAP: Record<string, string> = {
    'to do': 'To Do',
    'open': 'To Do',
    'backlog': 'To Do',
    'in progress': 'In Progress',
    'in development': 'In Progress',
    'in review': 'In Review',
    'code review': 'In Review',
    'done': 'Done',
    'closed': 'Done',
    'resolved': 'Done',
  };

  function mapColumn(status: string): string {
    return STATUS_MAP[status.toLowerCase()] || 'In Progress';
  }

  function issuesForColumn(col: string): any[] {
    return issues.filter(i => mapColumn(i.status) === col);
  }

  const PRIORITY_COLORS: Record<string, string> = {
    'Highest': '#ef4444',
    'High': '#f97316',
    'Medium': '#eab308',
    'Low': '#22c55e',
    'Lowest': '#64748b',
  };

  function sprintLabel(s: { name: string; state: string }): string {
    const badge = s.state === 'active' ? ' ●' : s.state === 'future' ? ' ○' : '';
    return s.name + badge;
  }

  async function loadResources() {
    try {
      const res = await GetConfiguredResources();
      projects = (res.jira || []).map((j: any) => ({ name: j.name, project_key: j.project_key }));
    } catch (_) {}
  }

  async function load() {
    loading = true;
    try {
      const data = await GetSprintBoard(selectedProject, selectedAssignee, selectedSprintId);
      columns = data.columns || columns;
      issues = data.issues || [];
      sprintName = data.sprint || '';
      assignees = data.assignees || [];
      sprints = data.sprints || [];
    } catch (e) {
      console.error('SprintBoard load error:', e);
    }
    loading = false;
  }

  function onProjectChange(e: Event) {
    const target = e.target as HTMLSelectElement;
    selectedProject = target.value;
    selectedAssignee = '';
    selectedSprintId = 0;
    load();
  }

  function onAssigneeChange(e: Event) {
    const target = e.target as HTMLSelectElement;
    selectedAssignee = target.value;
    load();
  }

  function onSprintChange(e: Event) {
    const target = e.target as HTMLSelectElement;
    selectedSprintId = parseInt(target.value, 10) || 0;
    load();
  }

  onMount(async () => {
    await loadResources();
    await load();
  });
</script>

<div class="sprint-board">
  <div class="header">
    <h2>Sprint Board</h2>
    {#if sprintName}
      <span class="sprint-name">{sprintName}</span>
    {/if}
    <div class="filters">
      {#if projects.length > 1}
        <select class="filter-select" value={selectedProject} on:change={onProjectChange}>
          <option value="">All Projects</option>
          {#each projects as p}
            <option value={p.project_key}>{p.name || p.project_key}</option>
          {/each}
        </select>
      {/if}
      {#if sprints.length > 0}
        <select class="filter-select" value={selectedSprintId} on:change={onSprintChange}>
          <option value={0}>Active Sprint</option>
          {#each sprints as s}
            <option value={s.id}>{sprintLabel(s)}</option>
          {/each}
        </select>
      {/if}
      <select class="filter-select" value={selectedAssignee} on:change={onAssigneeChange}>
        <option value="">All Assignees</option>
        {#each assignees as a}
          <option value={a}>{a}</option>
        {/each}
      </select>
    </div>
    <button class="refresh-btn" on:click={load}>↻</button>
  </div>

  {#if loading}
    <p class="loading">Loading sprint data...</p>
  {:else if issues.length === 0}
    <p class="empty">No sprint issues found. Configure a Jira project to see sprint data.</p>
  {:else}
    <div class="board">
      {#each columns as col}
        <div class="column">
          <div class="col-header">
            <span>{col}</span>
            <span class="count">{issuesForColumn(col).length}</span>
          </div>
          <div class="cards">
            {#each issuesForColumn(col) as issue}
              <div class="card">
                <div class="card-key">{issue.key}</div>
                <div class="card-summary">{issue.summary}</div>
                <div class="card-meta">
                  {#if issue.priority}
                    <span class="priority" style="color:{PRIORITY_COLORS[issue.priority] || '#64748b'}">{issue.priority}</span>
                  {/if}
                  {#if issue.assignee}
                    <span class="assignee">{issue.assignee}</span>
                  {/if}
                  {#if issue.type}
                    <span class="type">{issue.type}</span>
                  {/if}
                </div>
              </div>
            {/each}
          </div>
        </div>
      {/each}
    </div>
  {/if}
</div>

<style>
  .sprint-board { padding: 1rem; height: 100%; display: flex; flex-direction: column; }
  .header { display: flex; align-items: center; gap: 1rem; margin-bottom: 1rem; }
  .header h2 { margin: 0; font-size: 1.2rem; color: var(--text-primary, #e2e8f0); }
  .sprint-name { font-size: 0.85rem; color: var(--text-secondary, #94a3b8); background: var(--bg-secondary, #1e293b); padding: 0.2rem 0.6rem; border-radius: 4px; }
  .filters { display: flex; gap: 0.5rem; align-items: center; }
  .filter-select { background: var(--bg-secondary, #1e293b); color: var(--text-primary, #e2e8f0); border: 1px solid var(--border, #334155); border-radius: 4px; padding: 0.3rem 0.5rem; font-size: 0.8rem; cursor: pointer; }
  .filter-select:focus { outline: 1px solid #3b82f6; }
  .refresh-btn { background: none; border: 1px solid var(--border, #334155); color: var(--text-secondary, #94a3b8); padding: 0.3rem 0.6rem; border-radius: 4px; cursor: pointer; margin-left: auto; }
  .refresh-btn:hover { background: var(--bg-secondary, #1e293b); }
  .loading, .empty { color: var(--text-secondary, #94a3b8); text-align: center; margin-top: 2rem; }
  .board { display: flex; gap: 0.75rem; flex: 1; overflow-x: auto; min-height: 0; }
  .column { flex: 1; min-width: 200px; background: var(--bg-secondary, #1e293b); border-radius: 8px; display: flex; flex-direction: column; min-height: 0; overflow: hidden; }
  .col-header { display: flex; justify-content: space-between; align-items: center; padding: 0.6rem 0.8rem; border-bottom: 1px solid var(--border, #334155); font-weight: 600; font-size: 0.85rem; color: var(--text-primary, #e2e8f0); }
  .count { background: var(--bg-tertiary, #0f172a); padding: 0.1rem 0.5rem; border-radius: 10px; font-size: 0.75rem; color: var(--text-secondary, #94a3b8); }
  .cards { padding: 0.5rem; flex: 1; overflow-y: auto; display: flex; flex-direction: column; gap: 0.5rem; }
  .card { background: var(--bg-primary, #0f172a); border: 1px solid var(--border, #334155); border-radius: 6px; padding: 0.6rem 0.8rem; }
  .card-key { font-size: 0.75rem; color: #60a5fa; font-weight: 600; margin-bottom: 0.2rem; }
  .card-summary { font-size: 0.82rem; color: var(--text-primary, #e2e8f0); line-height: 1.3; }
  .card-meta { display: flex; gap: 0.5rem; margin-top: 0.4rem; font-size: 0.7rem; flex-wrap: wrap; }
  .priority { font-weight: 600; }
  .assignee { color: var(--text-secondary, #94a3b8); }
  .type { color: var(--text-secondary, #94a3b8); background: var(--bg-secondary, #1e293b); padding: 0.1rem 0.4rem; border-radius: 3px; }
</style>
