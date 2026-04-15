<script lang="ts">
  import { onMount } from 'svelte';
  import {
    ListWorkspaces, GetActiveWorkspace, SetActiveWorkspace,
    CreateWorkspace, LinkExternalWorkspace, RenameWorkspace, DeleteWorkspace,
    ListWorkspaceTemplates, ListWorkspaceWorkflows, LoadWorkspaceWorkflow, ExportWorkflowToWorkspace,
    ExportWorkflowToFile, ImportWorkflowFromFile, DeleteWorkspaceWorkflow,
    ListWorkspaceJobs, SaveWorkspaceJob, LoadWorkspaceJob, DeleteWorkspaceJob,
    GetWorkspaceGitStatus, PickFolder,
    ListWorkflows, GetWorkflowDetail, SaveCustomWorkflow
  } from '../../wailsjs/go/main/App';

  // ── Types ──
  interface Workspace {
    id: string; name: string; path: string;
    is_default: boolean; is_git_repo: boolean;
    created_at: string; updated_at: string;
  }
  interface TemplateFile {
    id: string; name: string; description: string; category: string;
    step_count: number; filename: string; modified_at: string;
  }
  interface JobFile {
    id: string; name: string; template_file: string; template_name: string;
    environment: string; params: Record<string, any>; tags: string[];
    filename: string; created_at: string; updated_at: string;
    last_run_at: string; last_status: string; run_count: number;
  }

  // ── State ──
  type View = 'list' | 'create' | 'link' | 'browse';
  type BrowseTab = 'templates' | 'jobs';
  let view: View = 'list';
  let browseTab: BrowseTab = 'templates';
  let error = '';
  let success = '';
  let loading = false;

  let workspaces: Workspace[] = [];
  let activeWsId = '';
  let selectedWs: Workspace | null = null;
  let wsTemplates: TemplateFile[] = [];
  let wsJobs: JobFile[] = [];
  let gitStatus: any = null;

  // Create form
  let newWsName = '';

  // Link form
  let linkName = '';
  let linkPath = '';

  // Rename state
  let renamingId = '';
  let renameValue = '';

  // Runner workflows (available to export into workspace)
  let runnerWorkflows: { id: string; name: string }[] = [];

  // Create-job form
  let showCreateJob = false;
  let jobName = '';
  let jobEnv = '';
  let jobTags = '';
  let selectedTemplateForJob: TemplateFile | null = null;
  let jobParams: Record<string, string> = {};
  let templateParamDefs: { key: string; label: string; default_value: string }[] = [];

  // ── Lifecycle ──
  onMount(async () => {
    await loadAll();
  });

  async function loadAll() {
    loading = true;
    error = '';
    try {
      const [wsList, active] = await Promise.all([
        ListWorkspaces(),
        GetActiveWorkspace(),
      ]);
      workspaces = (wsList || []) as Workspace[];
      activeWsId = active?.id || 'default';

      selectedWs = workspaces.find(w => w.id === activeWsId) || workspaces[0] || null;
      if (selectedWs) {
        await browseWorkspace(selectedWs);
      }
    } catch (e: any) {
      error = e?.message || String(e);
    }
    loading = false;
  }

  async function browseWorkspace(ws: Workspace) {
    selectedWs = ws;
    view = 'browse';
    error = '';
    try {
      const [tpls, jobs, git] = await Promise.all([
        ListWorkspaceTemplates(ws.id),
        ListWorkspaceJobs(ws.id),
        GetWorkspaceGitStatus(ws.id),
      ]);
      wsTemplates = (tpls || []) as TemplateFile[];
      wsJobs = (jobs || []) as JobFile[];
      gitStatus = git;
    } catch (e: any) {
      error = e?.message || String(e);
    }
  }

  async function switchActive(wsId: string) {
    try {
      await SetActiveWorkspace(wsId);
      activeWsId = wsId;
      const ws = workspaces.find(w => w.id === wsId);
      if (ws) await browseWorkspace(ws);
    } catch (e: any) {
      error = e?.message || String(e);
    }
  }

  // ── Create Workspace ──
  async function doCreate() {
    if (!newWsName.trim()) return;
    error = '';
    try {
      const result = await CreateWorkspace(newWsName.trim());
      newWsName = '';
      view = 'list';
      await loadAll();
      success = `Workspace "${result.name}" created`;
      setTimeout(() => success = '', 3000);
    } catch (e: any) {
      error = e?.message || String(e);
    }
  }

  // ── Link External ──
  async function pickExternalDir() {
    try {
      const dir = await PickFolder('Select Workspace Directory (e.g. git repo)');
      if (dir) linkPath = dir;
    } catch (_) {}
  }

  async function doLink() {
    if (!linkName.trim() || !linkPath.trim()) return;
    error = '';
    try {
      const result = await LinkExternalWorkspace(linkName.trim(), linkPath.trim());
      linkName = '';
      linkPath = '';
      view = 'list';
      await loadAll();
      const gitLabel = result.is_git_repo ? ' (git repo detected)' : '';
      success = `Workspace "${result.name}" linked${gitLabel}`;
      setTimeout(() => success = '', 3000);
    } catch (e: any) {
      error = e?.message || String(e);
    }
  }

  // ── Rename ──
  function startRename(ws: Workspace) {
    renamingId = ws.id;
    renameValue = ws.name;
  }
  async function doRename() {
    if (!renameValue.trim() || !renamingId) return;
    try {
      await RenameWorkspace(renamingId, renameValue.trim());
      renamingId = '';
      renameValue = '';
      await loadAll();
    } catch (e: any) {
      error = e?.message || String(e);
    }
  }

  // ── Delete Workspace ──
  async function doDelete(ws: Workspace) {
    if (ws.is_default) return;
    if (!confirm(`Delete workspace "${ws.name}"? ${ws.path.includes('.squad_logic') ? 'Directory will be removed.' : 'Linked directory will NOT be deleted.'}`)) return;
    try {
      await DeleteWorkspace(ws.id);
      if (selectedWs?.id === ws.id) {
        selectedWs = null;
        wsTemplates = [];
        wsJobs = [];
        view = 'list';
      }
      await loadAll();
      success = `Workspace "${ws.name}" deleted`;
      setTimeout(() => success = '', 3000);
    } catch (e: any) {
      error = e?.message || String(e);
    }
  }

  // ── Template: Import from file ──
  async function importFromFile() {
    error = '';
    try {
      const workflowJSON = await ImportWorkflowFromFile();
      if (!workflowJSON) return;

      const saved = await SaveCustomWorkflow(workflowJSON);

      if (selectedWs) {
        await ExportWorkflowToWorkspace(selectedWs.id, workflowJSON);
        await browseWorkspace(selectedWs);
      }

      success = `Template "${saved.name}" imported`;
      setTimeout(() => success = '', 3000);
    } catch (e: any) {
      error = e?.message || String(e);
    }
  }

  // ── Template: Export to file ──
  async function exportToFile(tpl: TemplateFile) {
    if (!selectedWs) return;
    error = '';
    try {
      const data = await LoadWorkspaceWorkflow(selectedWs.id, tpl.filename);
      const path = await ExportWorkflowToFile(data);
      if (path) {
        success = `Exported to ${path}`;
        setTimeout(() => success = '', 3000);
      }
    } catch (e: any) {
      error = e?.message || String(e);
    }
  }

  // ── Template: Save runner workflow to workspace ──
  async function exportRunnerWorkflowToWs(workflowId: string) {
    if (!selectedWs) return;
    error = '';
    try {
      const detail = await GetWorkflowDetail(workflowId);
      if (!detail) throw new Error('Workflow not found');
      const jsonStr = JSON.stringify(detail);
      const filename = await ExportWorkflowToWorkspace(selectedWs.id, jsonStr);
      await browseWorkspace(selectedWs);
      success = `Saved "${detail.name}" → ${filename}`;
      setTimeout(() => success = '', 3000);
    } catch (e: any) {
      error = e?.message || String(e);
    }
  }

  // ── Template: Load to runner ──
  async function loadToRunner(tpl: TemplateFile) {
    if (!selectedWs) return;
    error = '';
    try {
      const data = await LoadWorkspaceWorkflow(selectedWs.id, tpl.filename);
      await SaveCustomWorkflow(data);
      success = `"${tpl.name}" loaded into workflow runner`;
      setTimeout(() => success = '', 3000);
    } catch (e: any) {
      error = e?.message || String(e);
    }
  }

  // ── Template: Delete ──
  async function deleteTemplate(tpl: TemplateFile) {
    if (!selectedWs) return;
    if (!confirm(`Delete template "${tpl.name}" from workspace "${selectedWs.name}"?`)) return;
    try {
      await DeleteWorkspaceWorkflow(selectedWs.id, tpl.filename);
      await browseWorkspace(selectedWs);
    } catch (e: any) {
      error = e?.message || String(e);
    }
  }

  // ── Job: Create from template ──
  async function startCreateJob(tpl: TemplateFile) {
    selectedTemplateForJob = tpl;
    jobName = tpl.name + ' Job';
    jobEnv = '';
    jobTags = '';
    jobParams = {};
    templateParamDefs = [];

    // Load template to extract param definitions
    if (selectedWs) {
      try {
        const data = await LoadWorkspaceWorkflow(selectedWs.id, tpl.filename);
        const def = JSON.parse(data);
        if (def.params && typeof def.params === 'object') {
          templateParamDefs = Object.entries(def.params).map(([key, val]: [string, any]) => ({
            key,
            label: val?.label || key,
            default_value: val?.default_value || val?.default || '',
          }));
          for (const p of templateParamDefs) {
            jobParams[p.key] = p.default_value;
          }
        }
      } catch (_) {}
    }

    showCreateJob = true;
    browseTab = 'jobs';
  }

  async function doSaveJob() {
    if (!selectedWs || !selectedTemplateForJob || !jobName.trim()) return;
    error = '';
    try {
      const job = {
        name: jobName.trim(),
        template_file: selectedTemplateForJob.filename,
        template_name: selectedTemplateForJob.name,
        environment: jobEnv.trim(),
        params: jobParams,
        tags: jobTags.split(',').map(t => t.trim()).filter(Boolean),
      };
      await SaveWorkspaceJob(selectedWs.id, JSON.stringify(job));
      showCreateJob = false;
      selectedTemplateForJob = null;
      await browseWorkspace(selectedWs);
      success = `Job "${job.name}" created`;
      setTimeout(() => success = '', 3000);
    } catch (e: any) {
      error = e?.message || String(e);
    }
  }

  // ── Job: Run (load template into runner with job params) ──
  async function runJob(job: JobFile) {
    if (!selectedWs) return;
    error = '';
    try {
      // Load the source template
      const data = await LoadWorkspaceWorkflow(selectedWs.id, job.template_file);
      const def = JSON.parse(data);

      // Merge job params into template
      def.params_values = job.params;
      def.environment = job.environment;

      await SaveCustomWorkflow(JSON.stringify(def));
      success = `"${job.name}" loaded to runner — switch to Workflows to execute`;
      setTimeout(() => success = '', 4000);
    } catch (e: any) {
      error = e?.message || String(e);
    }
  }

  // ── Job: Delete ──
  async function deleteJob(job: JobFile) {
    if (!selectedWs) return;
    if (!confirm(`Delete job "${job.name}"?`)) return;
    try {
      await DeleteWorkspaceJob(selectedWs.id, job.filename);
      await browseWorkspace(selectedWs);
    } catch (e: any) {
      error = e?.message || String(e);
    }
  }

  // ── Runner workflow export picker ──
  let showExportPicker = false;
  async function loadRunnerWorkflows() {
    try {
      const list = await ListWorkflows();
      runnerWorkflows = (list || []).map((w: any) => ({ id: w.id, name: w.name }));
    } catch (_) {
      runnerWorkflows = [];
    }
  }
  function toggleExportPicker() {
    showExportPicker = !showExportPicker;
    if (showExportPicker) loadRunnerWorkflows();
  }

  function truncPath(p: string, max = 45) {
    return p.length > max ? '…' + p.slice(-max) : p;
  }

  function statusColor(s: string): string {
    if (s === 'completed' || s === 'success') return '#4c4';
    if (s === 'failed' || s === 'error') return '#f44';
    if (s === 'running') return '#ff0';
    return 'rgba(255,255,255,0.5)';
  }

  function relativeTime(dateStr: string): string {
    if (!dateStr || dateStr.startsWith('0001')) return '—';
    const d = new Date(dateStr);
    const diff = Date.now() - d.getTime();
    if (diff < 60000) return 'just now';
    if (diff < 3600000) return Math.floor(diff / 60000) + 'm ago';
    if (diff < 86400000) return Math.floor(diff / 3600000) + 'h ago';
    return d.toLocaleDateString();
  }
</script>

<section class="workspace-panel">
  <!-- Header -->
  <div class="panel-header">
    <h2>📁 Workspaces</h2>
    <div class="header-actions">
      <button class="btn btn-sm" on:click={() => { view = 'create'; error=''; }}>+ New</button>
      <button class="btn btn-sm" on:click={() => { view = 'link'; error=''; }}>🔗 Link</button>
    </div>
  </div>

  {#if error}<div class="msg msg-error">{error}</div>{/if}
  {#if success}<div class="msg msg-success">{success}</div>{/if}

  <!-- Create Form -->
  {#if view === 'create'}
    <div class="form-card">
      <h3>Create Workspace</h3>
      <div class="form-row">
        <input type="text" bind:value={newWsName} placeholder="Workspace name" class="input" on:keydown={e => e.key === 'Enter' && doCreate()} />
        <button class="btn btn-primary" on:click={doCreate} disabled={!newWsName.trim()}>Create</button>
        <button class="btn" on:click={() => { view = 'list'; }}>Cancel</button>
      </div>
      <p class="hint">Creates a local directory with templates/ and jobs/ for storing workflow files.</p>
    </div>
  {/if}

  <!-- Link External Form -->
  {#if view === 'link'}
    <div class="form-card">
      <h3>Link External Directory</h3>
      <p class="hint">Point to an existing directory — great for git repos with shared workflows.</p>
      <div class="form-row">
        <input type="text" bind:value={linkName} placeholder="Workspace name" class="input" />
      </div>
      <div class="form-row">
        <input type="text" bind:value={linkPath} placeholder="Directory path" class="input" readonly />
        <button class="btn" on:click={pickExternalDir}>Browse…</button>
      </div>
      <div class="form-row">
        <button class="btn btn-primary" on:click={doLink} disabled={!linkName.trim() || !linkPath.trim()}>Link</button>
        <button class="btn" on:click={() => { view = 'list'; }}>Cancel</button>
      </div>
    </div>
  {/if}

  <!-- Workspace Selector -->
  <div class="ws-selector">
    <div class="ws-chips">
      {#each workspaces as ws}
        <button
          class="ws-chip" class:ws-chip-active={selectedWs?.id === ws.id}
          on:click={() => browseWorkspace(ws)}
          title={ws.path}
        >
          {#if renamingId === ws.id}
            <input type="text" bind:value={renameValue} class="input input-sm rename-input" on:click|stopPropagation on:keydown|stopPropagation={e => { if (e.key === 'Enter') doRename(); if (e.key === 'Escape') renamingId = ''; }} on:blur={doRename} />
          {:else}
            <span class="ws-chip-name">{ws.name}</span>
          {/if}
          {#if ws.is_git_repo}<span class="chip-icon" title="Git repo">⎇</span>{/if}
          {#if ws.id === activeWsId}<span class="chip-dot" title="Active workspace"></span>{/if}
        </button>
      {/each}
    </div>
    {#if workspaces.length === 0 && !loading}
      <p class="empty">No workspaces found.</p>
    {/if}
  </div>

  <!-- Selected workspace info bar -->
  {#if selectedWs}
    <div class="ws-info-bar">
      <div class="ws-info-left">
        <span class="ws-info-name">{selectedWs.name}</span>
        <span class="ws-info-path" title={selectedWs.path}>{truncPath(selectedWs.path, 50)}</span>
      </div>
      <div class="ws-info-actions">
        {#if selectedWs.id !== activeWsId}
          <button class="btn btn-xs" on:click={() => switchActive(selectedWs.id)} title="Set as active workspace">⚡ Activate</button>
        {:else}
          <span class="badge badge-active">active</span>
        {/if}
        {#if !selectedWs.is_default}
          <button class="btn btn-xs" on:click={() => startRename(selectedWs)} title="Rename">✏️</button>
          <button class="btn btn-xs btn-danger" on:click={() => doDelete(selectedWs)} title="Delete">🗑</button>
        {/if}
      </div>
    </div>
  {/if}

  <!-- Browse Workspace -->
  {#if view === 'browse' && selectedWs}
    <div class="browse-section">
      <!-- Git info bar -->
      {#if gitStatus?.is_git_repo}
        <div class="git-info">
          <span class="badge badge-git">⎇ {gitStatus.branch || 'unknown'}</span>
          <span class="git-path" title={gitStatus.path}>{truncPath(gitStatus.path, 60)}</span>
          <span class="hint">git add/commit/push from terminal to share</span>
        </div>
      {/if}

      <!-- Tab bar -->
      <div class="tab-bar">
        <button class="tab-btn" class:tab-active={browseTab === 'templates'} on:click={() => browseTab = 'templates'}>
          📄 Templates <span class="tab-count">{wsTemplates.length}</span>
        </button>
        <button class="tab-btn" class:tab-active={browseTab === 'jobs'} on:click={() => browseTab = 'jobs'}>
          🚀 Jobs <span class="tab-count">{wsJobs.length}</span>
        </button>
        <div class="tab-spacer"></div>
        {#if browseTab === 'templates'}
          <button class="btn btn-sm" on:click={toggleExportPicker}>📤 Save to Workspace</button>
          <button class="btn btn-sm" on:click={importFromFile}>📥 Import File</button>
        {/if}
      </div>

      <!-- Export picker dropdown -->
      {#if showExportPicker}
        <div class="export-picker">
          <p class="hint">Select a runner workflow to save as a template:</p>
          {#if runnerWorkflows.length === 0}
            <p class="empty">No runner workflows available.</p>
          {:else}
            <div class="export-list">
              {#each runnerWorkflows as rw}
                <button class="export-item" on:click={() => { exportRunnerWorkflowToWs(rw.id); showExportPicker = false; }}>
                  {rw.name}
                </button>
              {/each}
            </div>
          {/if}
          <button class="btn btn-xs" on:click={() => showExportPicker = false}>Close</button>
        </div>
      {/if}

      <!-- Templates Tab -->
      {#if browseTab === 'templates'}
        {#if wsTemplates.length > 0}
          <table class="wf-table">
            <thead>
              <tr>
                <th>Template</th>
                <th>Category</th>
                <th>Steps</th>
                <th>Modified</th>
                <th>Actions</th>
              </tr>
            </thead>
            <tbody>
              {#each wsTemplates as tpl}
                <tr>
                  <td>
                    <strong>{tpl.name}</strong>
                    {#if tpl.description}<br/><span class="wf-desc">{tpl.description}</span>{/if}
                  </td>
                  <td><span class="badge">{tpl.category || '—'}</span></td>
                  <td>{tpl.step_count}</td>
                  <td>{new Date(tpl.modified_at).toLocaleDateString()}</td>
                  <td class="action-cell">
                    <button class="btn btn-xs btn-primary" on:click={() => startCreateJob(tpl)} title="Create a job from this template">+ Job</button>
                    <button class="btn btn-xs" on:click={() => loadToRunner(tpl)} title="Load into workflow runner">▶ Load</button>
                    <button class="btn btn-xs" on:click={() => exportToFile(tpl)} title="Export to file">📤</button>
                    <button class="btn btn-xs btn-danger" on:click={() => deleteTemplate(tpl)} title="Delete">🗑</button>
                  </td>
                </tr>
              {/each}
            </tbody>
          </table>
        {:else}
          <div class="empty-browse">
            <p>No templates in this workspace yet.</p>
            <p class="hint">Use "Save to Workspace" to export workflows here, or import a .json file.<br/>
            Templates dir: <code>{selectedWs.path}/templates/</code></p>
          </div>
        {/if}
      {/if}

      <!-- Jobs Tab -->
      {#if browseTab === 'jobs'}
        <!-- Create Job Form -->
        {#if showCreateJob && selectedTemplateForJob}
          <div class="form-card job-form">
            <h3>Create Job from "{selectedTemplateForJob.name}"</h3>
            <div class="form-row">
              <label class="form-label">Job Name
              <input type="text" bind:value={jobName} placeholder="e.g. Staging Smoke Test" class="input" />
              </label>
            </div>
            <div class="form-row">
              <label class="form-label">Environment
              <input type="text" bind:value={jobEnv} placeholder="e.g. staging, production" class="input" />
              </label>
            </div>
            <div class="form-row">
              <label class="form-label">Tags
              <input type="text" bind:value={jobTags} placeholder="comma-separated, e.g. nightly, critical" class="input" />
              </label>
            </div>
            {#if templateParamDefs.length > 0}
              <div class="param-section">
                <h4>Parameters</h4>
                {#each templateParamDefs as p}
                  <div class="form-row">
                    <label class="form-label">{p.label}
                    <input type="text" bind:value={jobParams[p.key]} placeholder={p.default_value || p.key} class="input" />
                    </label>
                  </div>
                {/each}
              </div>
            {/if}
            <div class="form-row form-actions">
              <button class="btn btn-primary" on:click={doSaveJob} disabled={!jobName.trim()}>Save Job</button>
              <button class="btn" on:click={() => { showCreateJob = false; selectedTemplateForJob = null; }}>Cancel</button>
            </div>
          </div>
        {/if}

        {#if wsJobs.length > 0}
          <div class="jobs-list">
            {#each wsJobs as job}
              <div class="job-card">
                <div class="job-header">
                  <div class="job-title">
                    <strong>{job.name}</strong>
                    {#if job.last_status}
                      <span class="status-dot" style="color:{statusColor(job.last_status)}" title={job.last_status}>●</span>
                    {/if}
                  </div>
                  <div class="job-meta">
                    <span class="badge">{job.template_name || job.template_file}</span>
                    {#if job.environment}<span class="badge badge-env">{job.environment}</span>{/if}
                  </div>
                </div>
                <div class="job-details">
                  {#if job.tags && job.tags.length > 0}
                    <span class="job-tags">{job.tags.join(', ')}</span>
                  {/if}
                  <span class="job-stats">
                    Runs: {job.run_count || 0}
                    {#if job.last_run_at && !job.last_run_at.startsWith('0001')}
                      · Last: {relativeTime(job.last_run_at)}
                    {/if}
                  </span>
                </div>
                {#if job.params && Object.keys(job.params).length > 0}
                  <div class="job-params">
                    {#each Object.entries(job.params) as [k, v]}
                      <span class="param-chip" title="{k}={v}">{k}: {v}</span>
                    {/each}
                  </div>
                {/if}
                <div class="job-actions">
                  <button class="btn btn-xs btn-primary" on:click={() => runJob(job)} title="Load template + params into runner">▶ Run</button>
                  <button class="btn btn-xs btn-danger" on:click={() => deleteJob(job)} title="Delete job">🗑</button>
                </div>
              </div>
            {/each}
          </div>
        {:else if !showCreateJob}
          <div class="empty-browse">
            <p>No jobs yet.</p>
            <p class="hint">Go to the Templates tab and click "+ Job" on a template to create a configured job.<br/>
            Jobs dir: <code>{selectedWs.path}/jobs/</code></p>
          </div>
        {/if}
      {/if}
    </div>
  {/if}
</section>

<style>
  .workspace-panel {
    display: flex;
    flex-direction: column;
    height: 100%;
    overflow-y: auto;
    padding: 1rem;
    gap: 1rem;
  }
  .panel-header {
    display: flex;
    align-items: center;
    justify-content: space-between;
    flex-shrink: 0;
  }
  .panel-header h2 { margin: 0; font-size: 1.15rem; }
  .header-actions { display: flex; gap: 0.35rem; }

  .msg { padding: 0.5rem 0.75rem; border-radius: 6px; font-size: 0.82rem; }
  .msg-error { background: rgba(220,50,50,0.12); color: #f44; border: 1px solid rgba(220,50,50,0.25); }
  .msg-success { background: rgba(40,180,80,0.12); color: #4c4; border: 1px solid rgba(40,180,80,0.25); }

  .form-card {
    background: rgba(255,255,255,0.03);
    border: 1px solid rgba(255,255,255,0.08);
    border-radius: 8px;
    padding: 1rem;
  }
  .form-card h3 { margin: 0 0 0.5rem; font-size: 0.95rem; }
  .form-card h4 { margin: 0.6rem 0 0.3rem; font-size: 0.85rem; color: rgba(255,255,255,0.6); }
  .form-row { display: flex; gap: 0.4rem; align-items: center; margin-top: 0.4rem; }
  .form-label { font-size: 0.78rem; min-width: 80px; color: rgba(255,255,255,0.6); }
  .form-actions { margin-top: 0.6rem; }
  .input {
    flex: 1;
    background: rgba(0,0,0,0.2);
    border: 1px solid rgba(255,255,255,0.1);
    border-radius: 6px;
    padding: 0.4rem 0.6rem;
    color: inherit;
    font-size: 0.85rem;
  }
  .input-sm { font-size: 0.8rem; padding: 0.25rem 0.4rem; }
  .hint { font-size: 0.75rem; color: rgba(255,255,255,0.45); margin-top: 0.35rem; }

  /* Buttons */
  .btn {
    padding: 0.35rem 0.65rem;
    border-radius: 6px;
    border: 1px solid rgba(255,255,255,0.12);
    background: rgba(255,255,255,0.06);
    color: inherit;
    cursor: pointer;
    font-size: 0.8rem;
    white-space: nowrap;
    transition: background 0.15s;
  }
  .btn:hover { background: rgba(255,255,255,0.1); }
  .btn:disabled { opacity: 0.4; cursor: default; }
  .btn-sm { font-size: 0.78rem; padding: 0.25rem 0.5rem; }
  .btn-xs { font-size: 0.72rem; padding: 0.2rem 0.4rem; }
  .btn-primary { background: rgba(76,175,80,0.2); border-color: rgba(76,175,80,0.35); }
  .btn-primary:hover { background: rgba(76,175,80,0.3); }
  .btn-danger:hover { background: rgba(220,50,50,0.2); border-color: rgba(220,50,50,0.3); }

  /* Workspace selector */
  .ws-selector { flex-shrink: 0; }
  .ws-chips {
    display: flex;
    gap: 0.35rem;
    flex-wrap: wrap;
  }
  .ws-chip {
    display: flex;
    align-items: center;
    gap: 0.3rem;
    padding: 0.3rem 0.65rem;
    border-radius: 20px;
    border: 1px solid rgba(255,255,255,0.1);
    background: rgba(255,255,255,0.04);
    color: rgba(255,255,255,0.6);
    cursor: pointer;
    font-size: 0.8rem;
    transition: all 0.15s;
  }
  .ws-chip:hover { background: rgba(255,255,255,0.08); color: rgba(255,255,255,0.85); }
  .ws-chip.ws-chip-active {
    background: rgba(76,175,80,0.12);
    border-color: rgba(76,175,80,0.4);
    color: #8fd694;
  }
  .ws-chip-name { font-weight: 500; }
  .chip-icon { font-size: 0.72rem; opacity: 0.7; }
  .chip-dot {
    width: 6px; height: 6px;
    border-radius: 50%;
    background: #6c6;
    flex-shrink: 0;
  }
  .rename-input { max-width: 120px; }

  /* Selected workspace info bar */
  .ws-info-bar {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 0.5rem;
    padding: 0.4rem 0.7rem;
    background: rgba(255,255,255,0.025);
    border: 1px solid rgba(255,255,255,0.06);
    border-radius: 8px;
    flex-shrink: 0;
  }
  .ws-info-left { display: flex; align-items: center; gap: 0.5rem; min-width: 0; }
  .ws-info-name { font-weight: 600; font-size: 0.85rem; white-space: nowrap; }
  .ws-info-path {
    font-size: 0.7rem; color: rgba(255,255,255,0.35);
    font-family: monospace;
    overflow: hidden; text-overflow: ellipsis; white-space: nowrap;
  }
  .ws-info-actions { display: flex; gap: 0.3rem; align-items: center; flex-shrink: 0; }

  /* Badges */
  .badge {
    font-size: 0.65rem;
    padding: 0.1rem 0.35rem;
    border-radius: 4px;
    background: rgba(255,255,255,0.08);
    color: rgba(255,255,255,0.6);
  }
  .badge-git { background: rgba(240,80,50,0.15); color: #f07040; }
  .badge-active { background: rgba(76,175,80,0.2); color: #6c6; }
  .badge-env { background: rgba(180,130,255,0.15); color: #b488ff; }

  /* Browse section */
  .browse-section {
    margin-top: 0.5rem;
    border-top: 1px solid rgba(255,255,255,0.06);
    padding-top: 0.75rem;
  }

  .git-info {
    display: flex; align-items: center; gap: 0.5rem; flex-wrap: wrap;
    padding: 0.4rem 0.6rem;
    background: rgba(240,80,50,0.06);
    border: 1px solid rgba(240,80,50,0.15);
    border-radius: 6px;
    margin-bottom: 0.6rem;
    font-size: 0.78rem;
  }
  .git-path { font-family: monospace; font-size: 0.72rem; color: rgba(255,255,255,0.4); }

  /* Tab bar */
  .tab-bar {
    display: flex; align-items: center; gap: 0.3rem;
    border-bottom: 1px solid rgba(255,255,255,0.08);
    padding-bottom: 0.4rem;
    margin-bottom: 0.6rem;
  }
  .tab-btn {
    padding: 0.35rem 0.7rem;
    border: none;
    border-bottom: 2px solid transparent;
    background: transparent;
    color: rgba(255,255,255,0.5);
    cursor: pointer;
    font-size: 0.82rem;
    transition: color 0.15s, border-color 0.15s;
  }
  .tab-btn:hover { color: rgba(255,255,255,0.8); }
  .tab-btn.tab-active {
    color: #6c6;
    border-bottom-color: #6c6;
  }
  .tab-count {
    font-size: 0.68rem;
    background: rgba(255,255,255,0.08);
    padding: 0.05rem 0.3rem;
    border-radius: 8px;
    margin-left: 0.2rem;
  }
  .tab-spacer { flex: 1; }

  /* Export picker */
  .export-picker {
    background: rgba(0,0,0,0.3);
    border: 1px solid rgba(255,255,255,0.1);
    border-radius: 8px;
    padding: 0.6rem;
    margin-bottom: 0.6rem;
  }
  .export-list {
    display: flex; flex-wrap: wrap; gap: 0.3rem; margin: 0.4rem 0;
  }
  .export-item {
    padding: 0.3rem 0.6rem;
    border-radius: 6px;
    border: 1px solid rgba(255,255,255,0.1);
    background: rgba(255,255,255,0.04);
    color: inherit;
    cursor: pointer;
    font-size: 0.78rem;
    transition: background 0.15s;
  }
  .export-item:hover { background: rgba(76,175,80,0.15); }

  /* Template table */
  .wf-table {
    width: 100%;
    border-collapse: collapse;
    font-size: 0.82rem;
  }
  .wf-table th {
    text-align: left;
    padding: 0.4rem 0.5rem;
    border-bottom: 1px solid rgba(255,255,255,0.1);
    font-size: 0.72rem;
    text-transform: uppercase;
    color: rgba(255,255,255,0.5);
  }
  .wf-table td {
    padding: 0.45rem 0.5rem;
    border-bottom: 1px solid rgba(255,255,255,0.04);
  }
  .wf-table tr:hover td { background: rgba(255,255,255,0.03); }
  .wf-desc { font-size: 0.72rem; color: rgba(255,255,255,0.45); }
  .action-cell { white-space: nowrap; display: flex; gap: 0.25rem; }

  /* Job cards */
  .jobs-list { display: flex; flex-direction: column; gap: 0.5rem; }
  .job-card {
    background: rgba(255,255,255,0.03);
    border: 1px solid rgba(255,255,255,0.08);
    border-radius: 8px;
    padding: 0.65rem 0.8rem;
    transition: border-color 0.15s;
  }
  .job-card:hover { border-color: rgba(255,255,255,0.15); }
  .job-header { display: flex; align-items: center; justify-content: space-between; gap: 0.5rem; flex-wrap: wrap; }
  .job-title { display: flex; align-items: center; gap: 0.4rem; font-size: 0.9rem; }
  .job-meta { display: flex; gap: 0.25rem; flex-wrap: wrap; }
  .job-details { display: flex; align-items: center; gap: 0.6rem; margin-top: 0.3rem; font-size: 0.75rem; color: rgba(255,255,255,0.45); }
  .job-tags { font-style: italic; }
  .job-params { display: flex; flex-wrap: wrap; gap: 0.25rem; margin-top: 0.3rem; }
  .param-chip {
    font-size: 0.68rem;
    padding: 0.1rem 0.35rem;
    border-radius: 4px;
    background: rgba(100,180,255,0.1);
    color: rgba(255,255,255,0.6);
    font-family: monospace;
  }
  .job-actions { display: flex; gap: 0.3rem; margin-top: 0.4rem; }
  .status-dot { font-size: 0.7rem; }

  /* Create-job form */
  .job-form { margin-bottom: 0.8rem; }
  .param-section { margin-top: 0.4rem; padding-top: 0.3rem; border-top: 1px solid rgba(255,255,255,0.06); }

  .empty { text-align: center; padding: 1rem; color: rgba(255,255,255,0.35); font-size: 0.85rem; }
  .empty-browse { text-align: center; padding: 1.5rem; color: rgba(255,255,255,0.35); }
  .empty-browse code { font-size: 0.75rem; color: rgba(255,255,255,0.5); }
</style>
