<script lang="ts">
  import { onMount, onDestroy } from 'svelte';
  import { EventsOn, EventsOff } from '../../wailsjs/runtime/runtime';
  import { GetFlowGraph, ListWorkflowRuns, GetWorkflowRun } from '../../wailsjs/go/main/App';
  import type { FlowGraph, FlowNode, FlowEdge } from '../types';

  // ── Types ──
  interface RunSummary {
    id: string; workflow_id: string; workflow_name: string; status: string;
    environment: string; current_step: number; total_steps: number;
    started_at: string; completed_at?: string; duration_ms: number;
  }
  interface StepResult {
    step_id: string; step_name: string; agent: string; status: string;
    data: Record<string, any>; error: string;
    started_at: string; completed_at: string; duration_ms: number;
  }
  interface RunDetail extends RunSummary {
    step_results: StepResult[];
    params?: Record<string, any>;
  }

  // ── State ──
  let runs: RunSummary[] = [];
  let selectedRunId = '';
  let runDetail: RunDetail | null = null;
  let selectedStep: StepResult | null = null;
  let liveGraph: FlowGraph = { nodes: {}, edges: [] };
  let mode: 'live' | 'history' = 'history';
  let pollTimer: ReturnType<typeof setInterval>;
  let detailTimer: ReturnType<typeof setInterval> | null = null;

  const STATUS_COLORS: Record<string, string> = {
    idle: '#64748b', running: '#3b82f6', success: '#22c55e',
    failed: '#ef4444', waiting: '#f59e0b', skipped: '#64748b',
    completed: '#22c55e', pending: '#94a3b8', stopped: '#f59e0b',
  };
  const STATUS_BG: Record<string, string> = {
    idle: '#1e293b', running: '#1e3a5f', success: '#14532d',
    failed: '#7f1d1d', waiting: '#78350f', skipped: '#1e293b',
    completed: '#14532d', pending: '#1e293b', stopped: '#78350f',
  };
  const STATUS_ICONS: Record<string, string> = {
    success: '✓', completed: '✓', failed: '✕', running: '◉',
    skipped: '○', pending: '◌', idle: '◌', waiting: '◎', stopped: '■',
  };

  // ── Data loading ──
  async function loadRuns() {
    try {
      const list = await ListWorkflowRuns();
      runs = (list || []).sort((a: any, b: any) =>
        new Date(b.started_at).getTime() - new Date(a.started_at).getTime()
      );
      // Auto-select first run if none selected
      if (!selectedRunId && runs.length > 0) {
        selectRun(runs[0].id);
      }
    } catch (e) { console.error('FlowGraph loadRuns:', e); }
  }

  async function selectRun(runId: string) {
    selectedRunId = runId;
    selectedStep = null;
    await refreshRunDetail();
    // Poll running workflows
    if (detailTimer) clearInterval(detailTimer);
    if (runDetail && (runDetail.status === 'running' || runDetail.status === 'pending')) {
      detailTimer = setInterval(refreshRunDetail, 1500);
    }
  }

  async function refreshRunDetail() {
    if (!selectedRunId) return;
    try {
      const detail = await GetWorkflowRun(selectedRunId);
      if (detail) {
        runDetail = detail as any;
        // Stop polling if run completed
        if (runDetail && runDetail.status !== 'running' && runDetail.status !== 'pending') {
          if (detailTimer) { clearInterval(detailTimer); detailTimer = null; }
        }
      }
    } catch (e) { console.error('FlowGraph refreshRunDetail:', e); }
  }

  async function refreshLiveGraph() {
    try {
      const fg = await GetFlowGraph();
      if (fg) liveGraph = fg;
    } catch (e) { console.error('FlowGraph live refresh:', e); }
  }

  function selectStep(step: StepResult) {
    selectedStep = selectedStep?.step_id === step.step_id ? null : step;
  }

  // ── Helpers ──
  function fmtDuration(ms: number): string {
    if (!ms || ms <= 0) return '—';
    if (ms < 1000) return ms + 'ms';
    return (ms / 1000).toFixed(1) + 's';
  }
  function fmtDate(iso: string): string {
    if (!iso) return '—';
    try { return new Date(iso).toLocaleString(undefined, { month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit', second: '2-digit' }); }
    catch { return iso; }
  }
  function fmtShortDate(iso: string): string {
    if (!iso) return '';
    try { return new Date(iso).toLocaleString(undefined, { month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit' }); }
    catch { return iso; }
  }
  function statusColor(s: string): string { return STATUS_COLORS[s] || STATUS_COLORS.idle; }
  function statusBg(s: string): string { return STATUS_BG[s] || STATUS_BG.idle; }
  function statusIcon(s: string): string { return STATUS_ICONS[s] || '◌'; }

  function truncateJson(data: any, maxLen = 500): string {
    if (!data || (typeof data === 'object' && Object.keys(data).length === 0)) return '';
    const s = typeof data === 'string' ? data : JSON.stringify(data, null, 2);
    return s.length > maxLen ? s.slice(0, maxLen) + '\n…' : s;
  }

  // ── Lifecycle ──
  onMount(() => {
    loadRuns();
    pollTimer = setInterval(() => {
      loadRuns();
      if (mode === 'live') refreshLiveGraph();
    }, 3000);
    EventsOn('squad:event', (ev: any) => {
      if (ev?.type?.startsWith('workflow.') || ev?.type?.startsWith('job.')) {
        loadRuns();
        if (runDetail && (runDetail.status === 'running' || runDetail.status === 'pending')) {
          refreshRunDetail();
        }
      }
      if (mode === 'live') refreshLiveGraph();
    });
  });

  onDestroy(() => {
    clearInterval(pollTimer);
    if (detailTimer) clearInterval(detailTimer);
    EventsOff('squad:event');
  });
</script>

<div class="fg-root">
  <!-- ═══ HEADER ═══ -->
  <div class="fg-header">
    <h2>Agent Flow Graph</h2>
    <div class="fg-tabs">
      <button class="fg-tab" class:active={mode === 'history'} on:click={() => mode = 'history'}>
        Run History
      </button>
      <button class="fg-tab" class:active={mode === 'live'} on:click={() => { mode = 'live'; refreshLiveGraph(); }}>
        Live View
      </button>
    </div>
    <div class="legend">
      {#each [['success', 'Success'], ['failed', 'Failed'], ['running', 'Running'], ['skipped', 'Skipped']] as [key, label]}
        <span class="legend-item">
          <span class="legend-dot" style="background:{STATUS_COLORS[key]}"></span>
          {label}
        </span>
      {/each}
    </div>
  </div>

  <div class="fg-body">
    {#if mode === 'history'}
      <!-- ═══ RUN HISTORY SIDEBAR ═══ -->
      <div class="fg-sidebar">
        <div class="sidebar-title">Workflow Runs</div>
        {#if runs.length === 0}
          <div class="sidebar-empty">No runs yet. Execute a workflow to see its flow graph here.</div>
        {:else}
          <div class="run-list">
            {#each runs as run}
              <button
                class="run-item" class:selected={selectedRunId === run.id}
                on:click={() => selectRun(run.id)}
              >
                <div class="run-item-top">
                  <span class="run-status-badge" style="color:{statusColor(run.status)};background:{statusBg(run.status)}">
                    {statusIcon(run.status)} {run.status}
                  </span>
                  <span class="run-env">{run.environment || 'dev'}</span>
                </div>
                <div class="run-item-name">{run.workflow_name}</div>
                <div class="run-item-meta">
                  <span>{fmtShortDate(run.started_at)}</span>
                  <span>{fmtDuration(run.duration_ms)}</span>
                  <span>{run.current_step}/{run.total_steps} steps</span>
                </div>
              </button>
            {/each}
          </div>
        {/if}
      </div>

      <!-- ═══ FLOW GRAPH AREA ═══ -->
      <div class="fg-main">
        {#if !runDetail}
          <div class="fg-empty">
            <div class="fg-empty-icon">⟐</div>
            <h3>Select a run to view its flow graph</h3>
            <p>Pick a workflow run from the sidebar to visualize the agent execution flow</p>
          </div>
        {:else}
          <!-- Run header -->
          <div class="run-header">
            <div class="run-header-left">
              <h3>{runDetail.workflow_name}</h3>
              <span class="run-status-badge lg" style="color:{statusColor(runDetail.status)};background:{statusBg(runDetail.status)}">
                {statusIcon(runDetail.status)} {runDetail.status}
              </span>
            </div>
            <div class="run-header-meta">
              <span>🕐 {fmtDate(runDetail.started_at)}</span>
              <span>⏱ {fmtDuration(runDetail.duration_ms)}</span>
              <span>🌐 {runDetail.environment || 'dev'}</span>
            </div>
          </div>

          <!-- Step flow graph (vertical pipeline) -->
          <div class="step-flow">
            {#each (runDetail.step_results || []) as step, i}
              <div class="step-flow-row">
                <!-- Connection line from previous step -->
                {#if i > 0}
                  <div class="step-connector">
                    <div class="connector-line" style="background:{statusColor((runDetail.step_results || [])[i - 1].status)}"></div>
                    <div class="connector-arrow" style="border-top-color:{statusColor((runDetail.step_results || [])[i - 1].status)}"></div>
                  </div>
                {/if}

                <!-- Step node -->
                <button
                  class="step-node" class:selected={selectedStep?.step_id === step.step_id}
                  style="border-color:{statusColor(step.status)};box-shadow:0 0 12px {statusColor(step.status)}33"
                  on:click={() => selectStep(step)}
                >
                  <div class="step-node-header">
                    <span class="step-num" style="background:{statusColor(step.status)}">{i + 1}</span>
                    <span class="step-name">{step.step_name}</span>
                    <span class="step-status-icon" style="color:{statusColor(step.status)}">{statusIcon(step.status)}</span>
                  </div>
                  <div class="step-node-body">
                    <span class="step-agent">{step.agent}</span>
                    <span class="step-duration">{fmtDuration(step.duration_ms)}</span>
                  </div>
                  {#if step.status === 'running'}
                    <div class="step-pulse-bar">
                      <div class="pulse-bar-inner"></div>
                    </div>
                  {/if}
                </button>
              </div>
            {/each}

            {#if runDetail.status === 'running' && (runDetail.step_results || []).length < runDetail.total_steps}
              <!-- Pending steps placeholder -->
              {#each Array(runDetail.total_steps - (runDetail.step_results || []).length) as _, j}
                <div class="step-flow-row">
                  <div class="step-connector">
                    <div class="connector-line dashed"></div>
                    <div class="connector-arrow" style="border-top-color:#475569"></div>
                  </div>
                  <div class="step-node pending">
                    <div class="step-node-header">
                      <span class="step-num" style="background:#475569">{(runDetail.step_results || []).length + j + 1}</span>
                      <span class="step-name" style="color:#64748b">Pending…</span>
                    </div>
                  </div>
                </div>
              {/each}
            {/if}
          </div>

          <!-- Step detail panel -->
          {#if selectedStep}
            <div class="step-detail-panel">
              <div class="step-detail-header">
                <h4>
                  <span class="step-status-icon" style="color:{statusColor(selectedStep.status)}">{statusIcon(selectedStep.status)}</span>
                  {selectedStep.step_name}
                </h4>
                <button class="btn-close" on:click={() => selectedStep = null}>✕</button>
              </div>
              <div class="step-detail-grid">
                <div class="detail-field">
                  <span class="detail-label">Agent</span>
                  <span class="detail-value">{selectedStep.agent}</span>
                </div>
                <div class="detail-field">
                  <span class="detail-label">Status</span>
                  <span class="detail-value" style="color:{statusColor(selectedStep.status)}">{selectedStep.status}</span>
                </div>
                <div class="detail-field">
                  <span class="detail-label">Duration</span>
                  <span class="detail-value">{fmtDuration(selectedStep.duration_ms)}</span>
                </div>
                <div class="detail-field">
                  <span class="detail-label">Started</span>
                  <span class="detail-value">{fmtDate(selectedStep.started_at)}</span>
                </div>
                {#if selectedStep.completed_at}
                  <div class="detail-field">
                    <span class="detail-label">Completed</span>
                    <span class="detail-value">{fmtDate(selectedStep.completed_at)}</span>
                  </div>
                {/if}
              </div>
              {#if selectedStep.error}
                <div class="detail-section">
                  <div class="detail-section-title error-title">Error</div>
                  <pre class="detail-pre error-pre">{selectedStep.error}</pre>
                </div>
              {/if}
              {#if selectedStep.data && Object.keys(selectedStep.data).length > 0}
                <div class="detail-section">
                  <div class="detail-section-title">Output Data</div>
                  <pre class="detail-pre">{truncateJson(selectedStep.data)}</pre>
                </div>
              {/if}
            </div>
          {/if}
        {/if}
      </div>

    {:else}
      <!-- ═══ LIVE VIEW ═══ -->
      <div class="fg-main live-mode">
        {#if Object.keys(liveGraph.nodes).length === 0}
          <div class="fg-empty">
            <div class="fg-empty-icon">◉</div>
            <h3>No active agents</h3>
            <p>Run a workflow or chat task to see live agent activity</p>
          </div>
        {:else}
          <div class="live-flow">
            {#each Object.values(liveGraph.nodes) as node}
              <div class="live-node" style="border-color:{statusColor(node.status)}">
                <div class="live-node-status" style="background:{statusColor(node.status)}">
                  {statusIcon(node.status)}
                </div>
                <div class="live-node-info">
                  <span class="live-node-name">{node.label}</span>
                  <span class="live-node-stat" style="color:{statusColor(node.status)}">{node.status}</span>
                </div>
                {#if node.progress > 0 && node.progress < 100}
                  <div class="live-progress">
                    <div class="live-progress-bar" style="width:{node.progress}%;background:{statusColor(node.status)}"></div>
                  </div>
                {/if}
              </div>
            {/each}
            {#if liveGraph.edges.length > 0}
              <div class="live-edges">
                {#each liveGraph.edges as edge}
                  <div class="live-edge">
                    <span>{edge.source}</span>
                    <span class="edge-arrow">→</span>
                    <span>{edge.target}</span>
                    {#if edge.label}<span class="edge-label">({edge.label})</span>{/if}
                  </div>
                {/each}
              </div>
            {/if}
          </div>
        {/if}
      </div>
    {/if}
  </div>
</div>

<style>
  /* ── Root Layout ── */
  .fg-root {
    display: flex; flex-direction: column; height: 100%;
    background: #0f172a; border-radius: 8px; overflow: hidden;
  }
  .fg-header {
    display: flex; align-items: center; gap: 16px;
    padding: 14px 20px; border-bottom: 1px solid #1e293b;
  }
  .fg-header h2 { margin: 0; font-size: 18px; color: #f1f5f9; white-space: nowrap; }
  .fg-tabs { display: flex; gap: 4px; margin-left: 8px; }
  .fg-tab {
    padding: 5px 14px; border-radius: 6px; border: 1px solid #334155;
    background: transparent; color: #94a3b8; font-size: 12px; cursor: pointer;
    transition: all 0.15s;
  }
  .fg-tab:hover { border-color: #475569; color: #cbd5e1; }
  .fg-tab.active { background: #1e293b; border-color: #3b82f6; color: #60a5fa; }
  .legend { display: flex; gap: 14px; margin-left: auto; }
  .legend-item { display: flex; align-items: center; gap: 5px; font-size: 11px; color: #94a3b8; }
  .legend-dot { width: 8px; height: 8px; border-radius: 50%; }

  /* ── Body Layout ── */
  .fg-body { display: flex; flex: 1; overflow: hidden; }

  /* ── Sidebar ── */
  .fg-sidebar {
    width: 280px; min-width: 280px; border-right: 1px solid #1e293b;
    display: flex; flex-direction: column; overflow: hidden;
  }
  .sidebar-title {
    padding: 12px 16px; font-size: 12px; font-weight: 600; color: #94a3b8;
    text-transform: uppercase; letter-spacing: 0.5px; border-bottom: 1px solid #1e293b;
  }
  .sidebar-empty {
    padding: 32px 16px; text-align: center; color: #475569; font-size: 13px; line-height: 1.5;
  }
  .run-list { overflow-y: auto; flex: 1; padding: 4px; }
  .run-item {
    display: block; width: 100%; text-align: left; padding: 10px 12px;
    background: transparent; border: 1px solid transparent; border-radius: 8px;
    cursor: pointer; transition: all 0.15s; margin-bottom: 2px;
    color: inherit; font: inherit;
  }
  .run-item:hover { background: #1e293b; border-color: #334155; }
  .run-item.selected { background: #1e293b; border-color: #3b82f6; }
  .run-item-top { display: flex; align-items: center; justify-content: space-between; margin-bottom: 4px; }
  .run-status-badge {
    display: inline-flex; align-items: center; gap: 4px;
    padding: 2px 8px; border-radius: 4px; font-size: 11px; font-weight: 600;
    text-transform: uppercase; letter-spacing: 0.3px;
  }
  .run-status-badge.lg { font-size: 12px; padding: 3px 10px; }
  .run-env { font-size: 11px; color: #64748b; }
  .run-item-name { font-size: 13px; font-weight: 600; color: #e2e8f0; margin-bottom: 4px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .run-item-meta { display: flex; gap: 8px; font-size: 11px; color: #64748b; }

  /* ── Main Area ── */
  .fg-main { flex: 1; overflow-y: auto; padding: 20px; display: flex; flex-direction: column; gap: 16px; }
  .fg-main.live-mode { padding: 24px; }
  .fg-empty { display: flex; flex-direction: column; align-items: center; justify-content: center; flex: 1; color: #475569; }
  .fg-empty-icon { font-size: 48px; margin-bottom: 12px; opacity: 0.5; }
  .fg-empty h3 { margin: 0 0 6px; font-size: 18px; color: #64748b; }
  .fg-empty p { margin: 0; font-size: 13px; }

  /* ── Run Header ── */
  .run-header {
    display: flex; align-items: flex-start; justify-content: space-between;
    padding: 14px 18px; background: #1e293b; border-radius: 10px; border: 1px solid #334155;
  }
  .run-header-left { display: flex; align-items: center; gap: 12px; }
  .run-header-left h3 { margin: 0; font-size: 16px; color: #f1f5f9; }
  .run-header-meta { display: flex; gap: 16px; font-size: 12px; color: #94a3b8; align-items: center; }

  /* ── Step Flow Graph ── */
  .step-flow {
    display: flex; flex-direction: column; align-items: center;
    padding: 8px 0; flex: 1;
  }
  .step-flow-row { display: flex; flex-direction: column; align-items: center; width: 100%; max-width: 520px; }
  .step-connector { display: flex; flex-direction: column; align-items: center; height: 36px; }
  .connector-line { width: 2px; flex: 1; }
  .connector-line.dashed { background: repeating-linear-gradient(to bottom, #475569 0, #475569 4px, transparent 4px, transparent 8px) !important; }
  .connector-arrow {
    width: 0; height: 0; border-left: 6px solid transparent; border-right: 6px solid transparent;
    border-top: 7px solid #475569;
  }

  /* ── Step Node ── */
  .step-node {
    display: block; width: 100%; padding: 14px 16px; background: #1e293b;
    border: 2px solid #334155; border-radius: 12px; cursor: pointer;
    transition: all 0.2s; position: relative; overflow: hidden;
    text-align: left; color: inherit; font: inherit;
  }
  .step-node:hover { background: #253348; transform: translateY(-1px); }
  .step-node.selected { background: #1e3a5f; }
  .step-node.pending { opacity: 0.4; cursor: default; border-style: dashed; }
  .step-node-header { display: flex; align-items: center; gap: 10px; margin-bottom: 6px; }
  .step-num {
    width: 24px; height: 24px; border-radius: 50%; display: flex;
    align-items: center; justify-content: center; font-size: 12px;
    font-weight: 700; color: #fff; flex-shrink: 0;
  }
  .step-name { font-size: 14px; font-weight: 600; color: #f1f5f9; flex: 1; }
  .step-status-icon { font-size: 16px; font-weight: 700; }
  .step-node-body { display: flex; align-items: center; justify-content: space-between; padding-left: 34px; }
  .step-agent {
    font-size: 12px; color: #94a3b8; background: #0f172a; padding: 2px 8px;
    border-radius: 4px; font-family: 'SF Mono', monospace;
  }
  .step-duration { font-size: 12px; color: #64748b; }

  /* Running pulse bar */
  .step-pulse-bar {
    position: absolute; bottom: 0; left: 0; right: 0; height: 3px;
    background: #0f172a; overflow: hidden;
  }
  .pulse-bar-inner {
    height: 100%; width: 40%; background: #3b82f6; border-radius: 2px;
    animation: pulseSlide 1.5s ease-in-out infinite;
  }
  @keyframes pulseSlide {
    0% { transform: translateX(-100%); }
    100% { transform: translateX(350%); }
  }

  /* ── Step Detail Panel ── */
  .step-detail-panel {
    background: #1e293b; border: 1px solid #334155; border-radius: 10px;
    padding: 16px; margin-top: 4px;
  }
  .step-detail-header {
    display: flex; align-items: center; justify-content: space-between; margin-bottom: 12px;
  }
  .step-detail-header h4 { margin: 0; font-size: 15px; color: #f1f5f9; display: flex; align-items: center; gap: 8px; }
  .btn-close {
    background: none; border: none; color: #64748b; cursor: pointer; font-size: 16px;
    padding: 4px 8px; border-radius: 4px;
  }
  .btn-close:hover { background: #334155; color: #e2e8f0; }
  .step-detail-grid { display: grid; grid-template-columns: repeat(auto-fit, minmax(140px, 1fr)); gap: 10px; margin-bottom: 12px; }
  .detail-field { display: flex; flex-direction: column; gap: 2px; }
  .detail-label { font-size: 11px; color: #64748b; text-transform: uppercase; letter-spacing: 0.3px; }
  .detail-value { font-size: 13px; color: #e2e8f0; }
  .detail-section { margin-top: 10px; }
  .detail-section-title { font-size: 12px; font-weight: 600; color: #94a3b8; margin-bottom: 6px; }
  .detail-section-title.error-title { color: #f87171; }
  .detail-pre {
    background: #0f172a; border: 1px solid #1e293b; border-radius: 6px;
    padding: 10px 12px; font-size: 12px; line-height: 1.5; color: #cbd5e1;
    overflow-x: auto; white-space: pre-wrap; word-break: break-word;
    max-height: 300px; overflow-y: auto; margin: 0;
    font-family: 'SF Mono', 'Fira Code', monospace;
  }
  .detail-pre.error-pre { border-color: #7f1d1d; color: #fca5a5; }

  /* ── Live View ── */
  .live-flow { display: flex; flex-direction: column; gap: 16px; }
  .live-node {
    display: flex; align-items: center; gap: 12px; padding: 14px 18px;
    background: #1e293b; border: 2px solid #334155; border-radius: 10px;
    position: relative; overflow: hidden;
  }
  .live-node-status {
    width: 32px; height: 32px; border-radius: 50%; display: flex;
    align-items: center; justify-content: center; color: #fff; font-size: 14px; font-weight: 700;
    flex-shrink: 0;
  }
  .live-node-info { display: flex; flex-direction: column; gap: 2px; }
  .live-node-name { font-size: 14px; font-weight: 600; color: #f1f5f9; }
  .live-node-stat { font-size: 12px; text-transform: capitalize; }
  .live-progress { position: absolute; bottom: 0; left: 0; right: 0; height: 3px; background: #0f172a; }
  .live-progress-bar { height: 100%; border-radius: 2px; transition: width 0.3s; }
  .live-edges { padding: 8px 0; display: flex; flex-direction: column; gap: 6px; }
  .live-edge { font-size: 12px; color: #94a3b8; display: flex; align-items: center; gap: 6px; }
  .edge-arrow { color: #3b82f6; font-weight: 700; }
  .edge-label { color: #64748b; font-size: 11px; }
</style>
