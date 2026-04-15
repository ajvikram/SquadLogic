<script lang="ts">
  import { onMount } from 'svelte';
  import { GetK8sNamespaces, GetK8sPods, GetK8sPodLogs, GetK8sContexts, GetK8sCurrentContext, SetK8sContext } from '../../wailsjs/go/main/App';
  import type { K8sPod } from '../types';

  let contexts: string[] = [];
  let selectedContext = '';
  let namespaces: string[] = [];
  let pods: K8sPod[] = [];
  let selectedNamespace = 'default';
  let selectedPod = '';
  let container = '';
  let tailLines = 200;
  let logs = '';
  let loading = false;
  let error = '';
  let autoRefresh = false;
  let refreshInterval: ReturnType<typeof setInterval> | null = null;

  async function loadContexts() {
    try {
      const [ctxList, current] = await Promise.all([
        GetK8sContexts(),
        GetK8sCurrentContext(),
      ]);
      contexts = ctxList || [];
      selectedContext = current || '';
      // If current not in list but list has items, show first
      if (contexts.length > 0 && !contexts.includes(selectedContext)) {
        selectedContext = contexts[0];
        await switchContext();
      }
    } catch {
      // contexts not available — that's ok
    }
  }

  async function switchContext() {
    if (!selectedContext) return;
    await SetK8sContext(selectedContext);
    // Reload namespaces + pods for new context
    namespaces = [];
    pods = [];
    selectedPod = '';
    logs = '';
    error = '';
    await loadNamespaces();
    if (namespaces.length > 0) await loadPods();
  }

  async function loadNamespaces() {
    try {
      namespaces = await GetK8sNamespaces() || [];
      if (namespaces.length > 0 && !namespaces.includes(selectedNamespace)) {
        selectedNamespace = namespaces[0];
      }
    } catch (e: any) {
      error = 'kubectl not available: ' + (e?.message || String(e));
    }
  }

  async function loadPods() {
    pods = [];
    selectedPod = '';
    logs = '';
    error = '';
    try {
      pods = ((await GetK8sPods(selectedNamespace)) as K8sPod[]) || [];
      if (pods.length > 0) selectedPod = pods[0].name;
    } catch (e: any) {
      error = e?.message || String(e);
    }
  }

  async function fetchLogs() {
    if (!selectedPod) return;
    loading = true;
    error = '';
    try {
      logs = await GetK8sPodLogs(selectedNamespace, selectedPod, container, tailLines) || '';
    } catch (e: any) {
      error = e?.message || String(e);
      logs = '';
    } finally {
      loading = false;
    }
  }

  function toggleAutoRefresh() {
    autoRefresh = !autoRefresh;
    if (autoRefresh) {
      refreshInterval = setInterval(fetchLogs, 5000);
    } else if (refreshInterval) {
      clearInterval(refreshInterval);
      refreshInterval = null;
    }
  }

  $: if (selectedNamespace) loadPods();

  onMount(async () => {
    await loadContexts();
    await loadNamespaces();
    if (namespaces.length > 0) await loadPods();
    return () => { if (refreshInterval) clearInterval(refreshInterval); };
  });
</script>

<div class="panel">
  <div class="panel-header">
    <h2>Kubernetes Logs</h2>
  </div>

  {#if error}
    <div class="error-bar">{error}</div>
  {/if}

  <div class="controls">
    {#if contexts.length > 0}
      <label>
        Context
        <select bind:value={selectedContext} on:change={switchContext}>
          {#each contexts as ctx}
            <option value={ctx}>{ctx}</option>
          {/each}
        </select>
      </label>
    {/if}
    <label>
      Namespace
      <select bind:value={selectedNamespace}>
        {#each namespaces as ns}
          <option value={ns}>{ns}</option>
        {/each}
      </select>
    </label>
    <label>
      Pod
      <select bind:value={selectedPod}>
        {#each pods as pod}
          <option value={pod.name}>
            {pod.name} ({pod.status}{pod.restarts > 0 ? `, ${pod.restarts} restarts` : ''})
          </option>
        {/each}
      </select>
    </label>
    <label>
      Container
      <input bind:value={container} placeholder="(default)" />
    </label>
    <label>
      Tail Lines
      <input type="number" bind:value={tailLines} min="10" max="5000" />
    </label>
    <div class="btn-group">
      <button class="btn-primary" on:click={fetchLogs} disabled={!selectedPod || loading}>
        {loading ? 'Loading...' : 'Fetch Logs'}
      </button>
      <button class="btn-toggle" class:active={autoRefresh} on:click={toggleAutoRefresh} disabled={!selectedPod}>
        {autoRefresh ? '⏸ Stop' : '▶ Auto (5s)'}
      </button>
    </div>
  </div>

  {#if pods.length > 0}
    <div class="pod-status-bar">
      {#each pods as pod}
        <span class="pod-chip" class:healthy={pod.status === 'Running'} class:error={pod.status !== 'Running'}>
          {pod.name}: {pod.status}
        </span>
      {/each}
    </div>
  {/if}

  <div class="log-area">
    {#if logs}
      <pre>{logs}</pre>
    {:else if !loading}
      <p class="empty">Select a pod and click Fetch Logs.</p>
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
  .controls {
    display: flex; gap: 12px; padding: 14px 20px; border-bottom: 1px solid #1e293b;
    align-items: flex-end; flex-wrap: wrap;
  }
  .controls label {
    display: flex; flex-direction: column; gap: 4px; font-size: 11px;
    color: #94a3b8; min-width: 120px;
  }
  select, input {
    background: #0f172a; border: 1px solid #334155; border-radius: 6px;
    padding: 6px 10px; color: #e2e8f0; font-size: 12px;
  }
  select:focus, input:focus { outline: none; border-color: #3b82f6; }
  input[type="number"] { width: 80px; }
  .btn-group { display: flex; gap: 6px; align-items: flex-end; }
  .btn-primary {
    background: #2563eb; color: white; border: none; border-radius: 6px;
    padding: 6px 14px; font-size: 12px; cursor: pointer; font-weight: 600;
  }
  .btn-primary:hover { background: #1d4ed8; }
  .btn-primary:disabled { opacity: 0.5; cursor: default; }
  .btn-toggle {
    background: #334155; color: #e2e8f0; border: none; border-radius: 6px;
    padding: 6px 14px; font-size: 12px; cursor: pointer;
  }
  .btn-toggle.active { background: #166534; color: #4ade80; }
  .btn-toggle:disabled { opacity: 0.5; cursor: default; }
  .pod-status-bar {
    display: flex; gap: 8px; padding: 8px 20px; border-bottom: 1px solid #1e293b;
    flex-wrap: wrap;
  }
  .pod-chip {
    font-size: 11px; padding: 2px 8px; border-radius: 10px; font-weight: 500;
  }
  .pod-chip.healthy { color: #4ade80; background: #14532d; }
  .pod-chip.error { color: #f87171; background: #7f1d1d; }
  .log-area {
    flex: 1; overflow: auto; padding: 12px 20px; min-height: 0;
  }
  .log-area pre {
    margin: 0; font-size: 12px; line-height: 1.6; color: #cbd5e1;
    font-family: 'JetBrains Mono', 'Fira Code', 'Consolas', monospace;
    white-space: pre-wrap; word-break: break-word;
  }
  .empty { color: #64748b; text-align: center; padding: 40px; }
</style>
