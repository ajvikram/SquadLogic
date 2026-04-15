<script lang="ts">
  import { onMount, onDestroy, SvelteComponent } from 'svelte';
  import { EventsOn, EventsOff } from '../wailsjs/runtime/runtime';
  // Eagerly load only what's needed at startup
  import Sidebar from './lib/Sidebar.svelte';
  import Dashboard from './lib/Dashboard.svelte';
  import SetupWizard from './lib/SetupWizard.svelte';
  import { IsFirstRun } from '../wailsjs/go/main/App';
  import type { ViewName } from './types';

  // Lazy-load map: view name → dynamic import function
  const lazyPanels: Record<string, () => Promise<{ default: typeof SvelteComponent }>> = {
    chat:           () => import('./lib/ChatPanel.svelte'),
    flow:           () => import('./lib/FlowGraph.svelte'),
    mindmap:        () => import('./lib/MindMap.svelte'),
    agents:         () => import('./lib/AgentsPanel.svelte'),
    investigations: () => import('./lib/InvestigationDashboard.svelte'),
    workflows:      () => import('./lib/WorkflowPanel.svelte'),
    discovery:      () => import('./lib/DiscoveryPanel.svelte'),
    primpact:       () => import('./lib/PRImpactPanel.svelte'),
    logs:           () => import('./lib/LogViewer.svelte'),
    kubernetes:     () => import('./lib/KubernetesPanel.svelte'),
    credentials:    () => import('./lib/CredentialManager.svelte'),
    skills:         () => import('./lib/SkillsPanel.svelte'),
    settings:       () => import('./lib/SettingsPanel.svelte'),
    guide:          () => import('./lib/UserGuide.svelte'),
    sprint:         () => import('./lib/SprintBoard.svelte'),
    cicd:           () => import('./lib/CICDPanel.svelte'),
    testmanager:    () => import('./lib/TestManager.svelte'),
    testsuites:     () => import('./lib/TestSuitePanel.svelte'),
    incidents:      () => import('./lib/IncidentPanel.svelte'),
    metrics:        () => import('./lib/TeamMetrics.svelte'),
    dataexplorer:   () => import('./lib/DataExplorerPanel.svelte'),
    workspaces:     () => import('./lib/WorkspacePanel.svelte'),
  };

  // Keep-alive: track which panels have been visited and their resolved components.
  // Once mounted, panels stay in the DOM (hidden via display:none) so background
  // operations continue — AI queries, chat streams, polling, event listeners, etc.
  let visitedPanels: Record<string, typeof SvelteComponent> = {};
  let lazyLoading = false;

  let currentView: ViewName = 'dashboard';
  let showWizard = false;
  let sidebarCollapsed = false;
  let sidebarWidth = 220;
  let resizing = false;

  const SIDEBAR_MIN = 140;
  const SIDEBAR_MAX = 400;
  const SIDEBAR_COLLAPSED_WIDTH = 48;

  function handleNavigate(e: CustomEvent<ViewName>) {
    currentView = e.detail;
    loadLazyPanel(e.detail);
  }

  async function loadLazyPanel(view: ViewName) {
    if (view === 'dashboard') {
      lazyLoading = false;
      return;
    }
    // Already loaded and mounted — just switch visibility
    if (visitedPanels[view]) {
      lazyLoading = false;
      return;
    }
    const loader = lazyPanels[view];
    if (!loader) {
      lazyLoading = false;
      return;
    }
    lazyLoading = true;
    try {
      const mod = await loader();
      // Mount this panel (it will stay alive from now on)
      visitedPanels[view] = mod.default;
      visitedPanels = visitedPanels; // trigger reactivity
      if (currentView === view) {
        lazyLoading = false;
      }
    } catch (err) {
      console.error(`Failed to load panel ${view}:`, err);
      lazyLoading = false;
    }
  }

  function handleCollapse(e: CustomEvent<boolean>) {
    sidebarCollapsed = e.detail;
  }

  function handleWizardComplete() {
    showWizard = false;
  }

  function startResize(e: MouseEvent) {
    if (sidebarCollapsed) return;
    e.preventDefault();
    resizing = true;
    const startX = e.clientX;
    const startWidth = sidebarWidth;

    function onMove(ev: MouseEvent) {
      const delta = ev.clientX - startX;
      const newW = Math.max(SIDEBAR_MIN, Math.min(SIDEBAR_MAX, startWidth + delta));
      sidebarWidth = newW;
    }

    function onUp() {
      resizing = false;
      window.removeEventListener('mousemove', onMove);
      window.removeEventListener('mouseup', onUp);
    }

    window.addEventListener('mousemove', onMove);
    window.addEventListener('mouseup', onUp);
  }

  onMount(async () => {
    try {
      showWizard = await IsFirstRun();
    } catch {
      showWizard = false;
    }
    EventsOn('app:navigate', (view: string) => {
      if (view) {
        currentView = view as ViewName;
        loadLazyPanel(view as ViewName);
      }
    });
  });

  onDestroy(() => {
    EventsOff('app:navigate');
  });
</script>

{#if showWizard}
  <SetupWizard on:complete={handleWizardComplete} />
{/if}

<div class="app-shell" class:resizing>
  <div class="sidebar-wrapper" style="width: {sidebarCollapsed ? SIDEBAR_COLLAPSED_WIDTH : sidebarWidth}px">
    <Sidebar active={currentView} collapsed={sidebarCollapsed} on:navigate={handleNavigate} on:collapse={handleCollapse} />
  </div>
  <!-- svelte-ignore a11y-no-static-element-interactions -->
  <div class="resize-handle" on:mousedown={startResize}></div>
  <main class="main-content">
    <!-- Dashboard is always mounted (eagerly loaded) -->
    <div class="panel-slot" class:panel-active={currentView === 'dashboard'}>
      <Dashboard />
    </div>

    <!-- Keep-alive lazy panels: once visited, they stay mounted but hidden -->
    {#each Object.entries(visitedPanels) as [view, component] (view)}
      <div class="panel-slot" class:panel-active={currentView === view}>
        <svelte:component this={component} />
      </div>
    {/each}

    <!-- Loading spinner for panels being fetched for the first time -->
    {#if lazyLoading}
      <div class="lazy-loading">
        <div class="lazy-spinner">⟳</div>
        <div class="lazy-text">Loading...</div>
      </div>
    {/if}
  </main>
</div>

<style>
  .app-shell {
    display: flex;
    height: 100vh;
    width: 100vw;
    overflow: hidden;
    background: #0f172a;
    color: #e2e8f0;
    font-family: -apple-system, BlinkMacSystemFont, 'Segoe UI', Roboto, sans-serif;
  }
  .app-shell.resizing {
    cursor: col-resize;
    user-select: none;
  }
  .sidebar-wrapper {
    flex-shrink: 0;
    height: 100%;
    transition: width 0.2s ease;
    overflow: hidden;
  }
  .app-shell.resizing .sidebar-wrapper {
    transition: none;
  }
  .resize-handle {
    width: 4px;
    flex-shrink: 0;
    cursor: col-resize;
    background: transparent;
    transition: background 0.15s;
    position: relative;
    z-index: 10;
  }
  .resize-handle:hover,
  .app-shell.resizing .resize-handle {
    background: #3b82f6;
  }
  .main-content {
    flex: 1;
    overflow: hidden;
    background: #0f172a;
    min-height: 0;
    position: relative;
  }
  /* Keep-alive panel slots: inactive panels stay mounted but hidden */
  .panel-slot {
    display: none;
    width: 100%;
    height: 100%;
    overflow: hidden;
  }
  .panel-slot.panel-active {
    display: flex;
    flex-direction: column;
  }
  .lazy-loading {
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    height: 100%;
    gap: 12px;
    color: #64748b;
  }
  .lazy-spinner {
    font-size: 32px;
    animation: spin 0.8s linear infinite;
  }
  .lazy-text {
    font-size: 13px;
    font-weight: 500;
  }
  @keyframes spin { from { transform: rotate(0); } to { transform: rotate(360deg); } }
</style>
