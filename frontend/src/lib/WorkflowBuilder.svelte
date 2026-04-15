<script lang="ts">
  import { onMount, createEventDispatcher } from 'svelte';
  import {
    GetStepPalette, SaveCustomWorkflow, DryRunWorkflow, RunWorkflow,
    GetConfiguredResources, ListEnvProfiles, SaveEnvProfile, DeleteEnvProfile
  } from '../../wailsjs/go/main/App';

  const dispatch = createEventDispatcher();

  // ── Types ──
  interface StepBlock {
    type: string; label: string; icon: string; agent: string; task_type: string;
    category: string; description: string; param_defs: Record<string, string>; color: string;
  }
  interface Assertion {
    field: string; operator: string; value: string; label: string;
  }
  interface BuilderStep {
    id: string; name: string; agent: string; task_type: string; blockType: string;
    params: Record<string, string>; condition: string; on_failure: string;
    assertions: Assertion[]; x: number; y: number; pass_data: Record<string, string>;
    skill_ref?: string;
  }
  interface EnvProfile {
    id: string; name: string; variables: Record<string, string>;
    created_at?: string; updated_at?: string;
  }
  interface Resources {
    databases: { name: string; driver: string; host: string; database: string }[];
    kubernetes: { context: string; namespace: string } | null;
    services: { name: string; base_url: string; health_path: string }[];
    environments: string[];
    agents: string[];
    [key: string]: any;
  }

  // ── workflow we're editing (passed in) ──
  export let editWorkflowId = '';
  export let editWorkflowName = '';
  export let editWorkflowDesc = '';
  export let editStepsJSON: string = '[]';

  // ── State ──
  let palette: StepBlock[] = [];
  let paletteFilter = 'all';
  let steps: BuilderStep[] = [];
  let selectedStepId = '';
  let workflowName = '';
  let workflowDesc = '';
  let workflowCategory = 'custom';
  let error = '';
  let success = '';
  let resources: Resources | null = null;

  // Env profiles
  let envProfiles: EnvProfile[] = [];
  let selectedProfileId = '';
  let showProfileEditor = false;
  let profileEditName = '';
  let profileEditVars: { key: string; value: string }[] = [{ key: '', value: '' }];
  let profileEditId = '';

  // Run
  let environment = 'dev';
  let runLoading = false;
  let validating = false;
  let validationResult: any = null;
  let savedWorkflowId = '';

  // Canvas
  let canvasEl: HTMLDivElement;
  let draggingPaletteBlock: StepBlock | null = null;
  let draggingStepId = '';
  let dragOffsetX = 0;
  let dragOffsetY = 0;
  let canvasScrollX = 0;
  let canvasScrollY = 0;
  let connectingFrom = '';

  // Palette resize
  let paletteWidth = 200;
  let resizing = false;
  function onResizeStart(e: MouseEvent) {
    e.preventDefault();
    resizing = true;
    const startX = e.clientX;
    const startW = paletteWidth;
    function onMove(ev: MouseEvent) {
      paletteWidth = Math.max(160, Math.min(400, startW + (ev.clientX - startX)));
    }
    function onUp() {
      resizing = false;
      window.removeEventListener('mousemove', onMove);
      window.removeEventListener('mouseup', onUp);
    }
    window.addEventListener('mousemove', onMove);
    window.addEventListener('mouseup', onUp);
  }

  const STEP_W = 220;
  const STEP_H = 80;
  const PALETTE_CATEGORIES = [
    { id: 'all', label: 'All', icon: '📦' },
    { id: 'http', label: 'HTTP', icon: '🌐' },
    { id: 'ui', label: 'UI', icon: '🖥' },
    { id: 'db', label: 'Database', icon: '🗄' },
    { id: 'k8s', label: 'K8s', icon: '☸' },
    { id: 'security', label: 'Security', icon: '🔒' },
    { id: 'integration', label: 'Issues', icon: '🎫' },
    { id: 'git', label: 'Git', icon: '📝' },
    { id: 'notify', label: 'Notify', icon: '🔔' },
    { id: 'perf', label: 'Perf', icon: '⚡' },
    { id: 'discovery', label: 'Discover', icon: '🕸' },
    { id: 'skill', label: 'Skills', icon: '⊕' },
  ];
  const OPERATORS = ['==', '!=', '>', '<', '>=', '<=', 'contains', 'not_contains', 'matches', 'exists'];
  const COMMON_FIELDS = [
    'status_code', 'response_time', 'body', 'body.id', 'body.count', 'body.message',
    'row_count', 'latency_ms', 'error', 'checks_passed', 'checks_failed'
  ];

  $: filteredPalette = paletteFilter === 'all' ? palette : palette.filter(b => b.category === paletteFilter);
  $: selectedStep = steps.find(s => s.id === selectedStepId) || null;

  // Auto-fill params from env profile
  $: activeProfile = envProfiles.find(p => p.id === selectedProfileId) || null;

  onMount(async () => {
    try {
      const [p, res, profiles] = await Promise.all([
        GetStepPalette(), GetConfiguredResources(), ListEnvProfiles()
      ]);
      palette = (p || []) as StepBlock[];
      resources = (res || {}) as Resources;
      envProfiles = (profiles || []) as EnvProfile[];
      if (resources.environments?.length) environment = resources.environments[0];
    } catch (e: any) { error = String(e); }

    // Load edit data if provided
    if (editWorkflowName) {
      workflowName = editWorkflowName;
      workflowDesc = editWorkflowDesc;
      try {
        const stepsArr = JSON.parse(editStepsJSON);
        steps = stepsArr.map((s: any, i: number) => ({
          id: s.id || 'step-' + Date.now() + '-' + i,
          name: s.name || '',
          agent: s.agent || '',
          task_type: s.task_type || '',
          blockType: s.task_type || s.agent || '',
          params: s.params || {},
          condition: s.condition || 'prev_success',
          on_failure: s.on_failure || 'stop',
          assertions: s.assertions || [],
          x: (typeof s.x === 'number' && s.x > 0) ? s.x : 120,
          y: (typeof s.y === 'number' && s.y > 0) ? s.y : 40 + i * 130,
          pass_data: s.pass_data || {},
          skill_ref: s.skill_ref || undefined,
        }));
      } catch { /* ignore */ }
    }
  });

  // ── Palette drop ──
  function onPaletteDragStart(e: DragEvent, block: StepBlock) {
    draggingPaletteBlock = block;
    e.dataTransfer?.setData('text/plain', block.type);
  }

  function onCanvasDragOver(e: DragEvent) {
    e.preventDefault();
    if (e.dataTransfer) e.dataTransfer.dropEffect = 'copy';
  }

  function onCanvasDrop(e: DragEvent) {
    e.preventDefault();
    if (!draggingPaletteBlock || !canvasEl) return;
    const rect = canvasEl.getBoundingClientRect();
    const x = e.clientX - rect.left + canvasEl.scrollLeft;
    const y = e.clientY - rect.top + canvasEl.scrollTop;
    addStepFromBlock(draggingPaletteBlock, x, y);
    draggingPaletteBlock = null;
  }

  function addStepFromBlock(block: StepBlock, x: number, y: number) {
    const id = 'step-' + Date.now();
    const params: Record<string, string> = {};
    // Pre-fill params from block definition
    for (const [k, v] of Object.entries(block.param_defs || {})) {
      params[k] = v;
    }
    // If block has an 'action' field (UITester steps), set it
    if (['page_load', 'element_check', 'screenshot', 'playwright_test', 'accessibility_check'].includes(block.type)) {
      params['action'] = block.type;
    }
    const step: BuilderStep = {
      id, name: block.label, agent: block.agent, task_type: block.task_type,
      blockType: block.type, params, condition: steps.length === 0 ? 'always' : 'prev_success',
      on_failure: 'continue', assertions: [], x: Math.max(20, x - STEP_W / 2), y: Math.max(20, y - STEP_H / 2),
      pass_data: {},
      ...(block.type.startsWith('skill_') ? { skill_ref: block.type.replace('skill_', '') } : {}),
    };
    steps = [...steps, step];
    selectedStepId = id;
  }

  // ── Step drag on canvas ──
  function onStepMouseDown(e: MouseEvent, stepId: string) {
    if ((e.target as HTMLElement).closest('.step-actions, .connect-handle')) return;
    draggingStepId = stepId;
    const step = steps.find(s => s.id === stepId);
    if (!step || !canvasEl) return;
    const rect = canvasEl.getBoundingClientRect();
    dragOffsetX = e.clientX - rect.left + canvasEl.scrollLeft - step.x;
    dragOffsetY = e.clientY - rect.top + canvasEl.scrollTop - step.y;
    window.addEventListener('mousemove', onStepMouseMove);
    window.addEventListener('mouseup', onStepMouseUp);
  }

  function onStepMouseMove(e: MouseEvent) {
    if (!draggingStepId || !canvasEl) return;
    const rect = canvasEl.getBoundingClientRect();
    const x = e.clientX - rect.left + canvasEl.scrollLeft - dragOffsetX;
    const y = e.clientY - rect.top + canvasEl.scrollTop - dragOffsetY;
    steps = steps.map(s => s.id === draggingStepId ? { ...s, x: Math.max(0, x), y: Math.max(0, y) } : s);
  }

  function onStepMouseUp() {
    draggingStepId = '';
    window.removeEventListener('mousemove', onStepMouseMove);
    window.removeEventListener('mouseup', onStepMouseUp);
  }

  function selectStep(id: string) {
    selectedStepId = selectedStepId === id ? '' : id;
  }

  function deleteStep(id: string) {
    steps = steps.filter(s => s.id !== id);
    if (selectedStepId === id) selectedStepId = '';
  }

  function duplicateStep(step: BuilderStep) {
    const newStep = { ...JSON.parse(JSON.stringify(step)), id: 'step-' + Date.now(), x: step.x + 40, y: step.y + 40 };
    steps = [...steps, newStep];
  }

  // ── Assertions ──
  function addAssertion(stepId: string) {
    steps = steps.map(s => s.id === stepId
      ? { ...s, assertions: [...s.assertions, { field: 'status_code', operator: '==', value: '200', label: '' }] }
      : s);
  }
  function removeAssertion(stepId: string, idx: number) {
    steps = steps.map(s => s.id === stepId
      ? { ...s, assertions: s.assertions.filter((_, i) => i !== idx) }
      : s);
  }
  function updateAssertion(stepId: string, idx: number, field: string, value: string) {
    steps = steps.map(s => {
      if (s.id !== stepId) return s;
      const asserts = [...s.assertions];
      (asserts[idx] as any)[field] = value;
      return { ...s, assertions: asserts };
    });
  }

  // ── Env Profiles ──
  function openProfileEditor(profile?: EnvProfile) {
    if (profile) {
      profileEditId = profile.id;
      profileEditName = profile.name;
      profileEditVars = Object.entries(profile.variables || {}).map(([key, value]) => ({ key, value }));
      if (profileEditVars.length === 0) profileEditVars = [{ key: '', value: '' }];
    } else {
      profileEditId = '';
      profileEditName = '';
      profileEditVars = [
        { key: 'base_url', value: '' },
        { key: 'db_conn', value: '' },
        { key: 'namespace', value: 'default' },
      ];
    }
    showProfileEditor = true;
  }

  function addProfileVar() {
    profileEditVars = [...profileEditVars, { key: '', value: '' }];
  }
  function removeProfileVar(i: number) {
    profileEditVars = profileEditVars.filter((_, idx) => idx !== i);
  }

  async function saveProfile() {
    const vars: Record<string, string> = {};
    for (const v of profileEditVars) {
      if (v.key.trim()) vars[v.key.trim()] = v.value;
    }
    const profile = { id: profileEditId || '', name: profileEditName.trim(), variables: vars };
    try {
      const saved = await SaveEnvProfile(JSON.stringify(profile));
      envProfiles = (await ListEnvProfiles() || []) as EnvProfile[];
      if (saved?.id) selectedProfileId = saved.id as string;
      showProfileEditor = false;
    } catch (e: any) { error = String(e); }
  }

  async function removeProfile(id: string) {
    try {
      await DeleteEnvProfile(id);
      envProfiles = envProfiles.filter(p => p.id !== id);
      if (selectedProfileId === id) selectedProfileId = '';
    } catch (e: any) { error = String(e); }
  }

  // ── Save / Run ──
  function buildWorkflowJSON(): string {
    const wf: Record<string, any> = {
      name: workflowName.trim(),
      description: workflowDesc.trim(),
      category: workflowCategory,
      steps: steps.map(s => ({
        id: s.id, name: s.name, agent: s.agent, task_type: s.task_type,
        params: resolveParams(s.params),
        condition: s.condition, on_failure: s.on_failure,
        pass_data: s.pass_data,
        assertions: s.assertions.length > 0 ? s.assertions : undefined,
        skill_ref: s.skill_ref || undefined,
        x: s.x, y: s.y,
      })),
      params: extractWorkflowParams(),
    };
    if (editWorkflowId) wf.id = editWorkflowId;
    return JSON.stringify(wf);
  }

  function resolveParams(params: Record<string, string>): Record<string, string> {
    if (!activeProfile) return params;
    const resolved: Record<string, string> = {};
    for (const [k, v] of Object.entries(params)) {
      let val = v;
      // Substitute {{var}} placeholders from the profile
      for (const [pk, pv] of Object.entries(activeProfile.variables)) {
        val = val.replace(new RegExp(`\\{\\{${pk}\\}\\}`, 'g'), pv);
      }
      resolved[k] = val;
    }
    return resolved;
  }

  function extractWorkflowParams(): Record<string, any> {
    const paramDefs: Record<string, any> = {};
    const seen = new Set<string>();
    for (const step of steps) {
      for (const [, v] of Object.entries(step.params)) {
        const matches = String(v).matchAll(/\{\{(\w+)\}\}/g);
        for (const m of matches) {
          const name = m[1];
          if (seen.has(name)) continue;
          seen.add(name);
          paramDefs[name] = {
            label: name.replace(/_/g, ' ').replace(/\b\w/g, c => c.toUpperCase()),
            type: 'string', default: activeProfile?.variables[name] || '', required: true,
            placeholder: '',
          };
        }
      }
    }
    return paramDefs;
  }

  async function saveWorkflow() {
    if (!workflowName.trim()) { error = 'Enter a workflow name.'; return; }
    if (steps.length === 0) { error = 'Add at least one step.'; return; }
    error = ''; success = '';
    try {
      const result = await SaveCustomWorkflow(buildWorkflowJSON());
      savedWorkflowId = result?.id as string || '';
      success = `Workflow "${workflowName}" saved!`;
    } catch (e: any) { error = String(e); }
  }

  async function validateWorkflow() {
    if (!savedWorkflowId) { await saveWorkflow(); if (!savedWorkflowId) return; }
    validating = true; error = '';
    try {
      const params = activeProfile?.variables || {};
      validationResult = await DryRunWorkflow(savedWorkflowId, params);
    } catch (e: any) { error = String(e); }
    validating = false;
  }

  async function runWorkflow() {
    if (!savedWorkflowId) { await saveWorkflow(); if (!savedWorkflowId) return; }
    runLoading = true; error = '';
    try {
      const params = activeProfile?.variables || {};
      const result = await RunWorkflow(savedWorkflowId, environment, params);
      success = `Workflow started! Run ID: ${result?.run_id || 'started'}`;
      dispatch('run', { runId: result?.run_id });
    } catch (e: any) { error = String(e); }
    runLoading = false;
  }

  // ── SVG connection lines ──
  function getStepConnections(): { x1: number; y1: number; x2: number; y2: number; color: string }[] {
    const conns: { x1: number; y1: number; x2: number; y2: number; color: string }[] = [];
    // Sort steps by Y position to infer sequential order
    const sorted = [...steps].sort((a, b) => a.y - b.y);
    for (let i = 0; i < sorted.length - 1; i++) {
      const from = sorted[i];
      const to = sorted[i + 1];
      const condColor = to.condition === 'prev_failed' ? '#ef4444'
        : to.condition === 'always' ? '#64748b' : '#22c55e';
      conns.push({
        x1: from.x + STEP_W / 2, y1: from.y + STEP_H,
        x2: to.x + STEP_W / 2, y2: to.y,
        color: condColor,
      });
    }
    return conns;
  }

  // Explicitly reference `steps` so Svelte tracks it as a reactive dependency
  $: connections = steps.length >= 0 ? getStepConnections() : [];

  // Compute SVG canvas size to cover all steps (with padding)
  $: canvasW = steps.length ? Math.max(...steps.map(s => s.x + STEP_W + 80), 800) : 800;
  $: canvasH = steps.length ? Math.max(...steps.map(s => s.y + STEP_H + 100), 600) : 600;

  // Helper to get block for coloring
  function getBlockColor(step: BuilderStep): string {
    const block = palette.find(b => b.type === step.blockType || (b.agent === step.agent && b.task_type === step.task_type));
    return block?.color || '#64748b';
  }
  function getBlockIcon(step: BuilderStep): string {
    const block = palette.find(b => b.type === step.blockType || (b.agent === step.agent && b.task_type === step.task_type));
    return block?.icon || '⚙';
  }

  function goBack() {
    dispatch('back');
  }
</script>

<div class="wb-container">
  <!-- Top bar -->
  <div class="wb-topbar">
    <button class="btn-back" on:click={goBack}>← Back</button>
    <div class="wb-name-section">
      <input class="wb-name-input" bind:value={workflowName} placeholder="Workflow name..." />
      <select class="wb-cat-select" bind:value={workflowCategory}>
        <option value="custom">Custom</option>
        <option value="e2e">E2E</option>
        <option value="api">API</option>
        <option value="ui">UI</option>
        <option value="smoke">Smoke</option>
        <option value="security">Security</option>
      </select>
    </div>
    <div class="wb-topbar-actions">
      <button class="btn-sm btn-outline" on:click={validateWorkflow} disabled={validating || steps.length === 0}>
        {validating ? '⟳' : '✓'} Validate
      </button>
      <button class="btn-sm btn-primary" on:click={saveWorkflow} disabled={steps.length === 0}>💾 Save</button>
      <button class="btn-sm btn-success" on:click={runWorkflow} disabled={runLoading || steps.length === 0}>
        {runLoading ? '⟳' : '▶'} Run
      </button>
    </div>
  </div>

  {#if error}
    <div class="wb-error">{error} <button class="btn-dismiss" on:click={() => error = ''}>✕</button></div>
  {/if}
  {#if success}
    <div class="wb-success">{success} <button class="btn-dismiss" on:click={() => success = ''}>✕</button></div>
  {/if}
  {#if validationResult}
    <div class="wb-validation" class:valid={validationResult.valid} class:invalid={!validationResult.valid}>
      <strong>{validationResult.valid ? '✓ Valid' : '✕ Issues Found'}</strong>
      {#if validationResult.issues?.length}
        <ul>
          {#each validationResult.issues as issue}
            <li class="issue-{issue.severity}">[{issue.severity}] Step {issue.step_index + 1}: {issue.message}</li>
          {/each}
        </ul>
      {/if}
      <button class="btn-dismiss" on:click={() => validationResult = null}>✕</button>
    </div>
  {/if}

  <div class="wb-body">
    <!-- Left: Step Palette -->
    <div class="wb-palette" style="width:{paletteWidth}px;min-width:{paletteWidth}px;">
      <div class="palette-header">Step Blocks</div>
      <div class="palette-cats">
        {#each PALETTE_CATEGORIES as cat}
          <button class="cat-btn" class:active={paletteFilter === cat.id} on:click={() => paletteFilter = cat.id}>
            {cat.icon}
          </button>
        {/each}
      </div>
      <div class="palette-list">
        {#each filteredPalette as block}
          <div
            class="palette-block"
            draggable="true"
            on:dragstart={(e) => onPaletteDragStart(e, block)}
            title={block.description}
            style="--block-color: {block.color}"
          >
            <span class="block-icon">{block.icon}</span>
            <span class="block-text">
              <span class="block-label">{block.label}</span>
              <span class="block-agent">{block.agent}</span>
            </span>
          </div>
        {/each}
      </div>

      <!-- Env Profiles Section -->
      <div class="palette-section-divider">Environment</div>
      <div class="env-selector">
        <select bind:value={environment} class="env-select">
          {#if resources?.environments}
            {#each resources.environments as env}
              <option value={env}>{env}</option>
            {/each}
          {:else}
            <option value="dev">dev</option>
            <option value="staging">staging</option>
            <option value="production">production</option>
          {/if}
        </select>
      </div>
      <div class="palette-section-divider">
        Profiles
        <button class="btn-xs" on:click={() => openProfileEditor()} title="New profile">+</button>
      </div>
      <div class="profile-list">
        {#each envProfiles as profile}
          <div class="profile-item" class:active={selectedProfileId === profile.id}>
            <button class="profile-btn" on:click={() => selectedProfileId = selectedProfileId === profile.id ? '' : profile.id}>
              {profile.name}
            </button>
            <button class="btn-xs" on:click={() => openProfileEditor(profile)} title="Edit">✎</button>
            <button class="btn-xs btn-danger-xs" on:click={() => removeProfile(profile.id)} title="Delete">✕</button>
          </div>
        {/each}
        {#if envProfiles.length === 0}
          <div class="empty-hint">No profiles yet</div>
        {/if}
      </div>
      {#if activeProfile}
        <div class="profile-vars-preview">
          {#each Object.entries(activeProfile.variables) as [k, v]}
            <div class="var-row"><span class="var-key">{k}</span> <span class="var-val">{v}</span></div>
          {/each}
        </div>
      {/if}
    </div>

    <!-- Resize handle -->
    <div class="palette-resize" on:mousedown={onResizeStart} title="Drag to resize"></div>

    <!-- Center: Canvas -->
    <div class="wb-canvas-wrapper"
      on:dragover={onCanvasDragOver}
      on:drop={onCanvasDrop}
      bind:this={canvasEl}
    >
      <div class="wb-canvas-inner" style="width:{canvasW}px;height:{canvasH}px;position:relative;">
      <svg class="wb-connections" style="position:absolute;top:0;left:0;width:{canvasW}px;height:{canvasH}px;pointer-events:none;z-index:1;">
        {#each connections as conn}
          <line x1={conn.x1} y1={conn.y1} x2={conn.x2} y2={conn.y2}
            stroke={conn.color} stroke-width="2" stroke-dasharray="6,3" />
          <!-- Arrow head -->
          <polygon
            points="{conn.x2},{conn.y2} {conn.x2 - 5},{conn.y2 - 8} {conn.x2 + 5},{conn.y2 - 8}"
            fill={conn.color} />
        {/each}
      </svg>

      {#if steps.length === 0}
        <div class="canvas-empty">
          <div class="empty-icon">🎯</div>
          <div class="empty-title">Drag steps from the palette to build your workflow</div>
          <div class="empty-sub">Drop step blocks here to create your test automation flow</div>
        </div>
      {/if}

      {#each steps as step (step.id)}
        <div
          class="canvas-step"
          class:selected={selectedStepId === step.id}
          style="left:{step.x}px; top:{step.y}px; --step-color:{getBlockColor(step)}"
          on:mousedown={(e) => onStepMouseDown(e, step.id)}
          on:dblclick={() => selectStep(step.id)}
        >
          <div class="step-header" on:click={() => selectStep(step.id)} on:keydown={(e) => { if (e.key === 'Enter') selectStep(step.id); }} role="button" tabindex="0">
            <span class="step-icon">{getBlockIcon(step)}</span>
            <span class="step-name">{step.name}</span>
            <div class="step-actions">
              <button class="step-act-btn" on:click|stopPropagation={() => duplicateStep(step)} title="Duplicate">⧉</button>
              <button class="step-act-btn step-del" on:click|stopPropagation={() => deleteStep(step.id)} title="Delete">✕</button>
            </div>
          </div>
          <div class="step-meta">
            <span class="step-agent">{step.agent}</span>
            <span class="step-cond" title="Condition: {step.condition}">
              {step.condition === 'always' ? '◎' : step.condition === 'prev_success' ? '✓' : step.condition === 'prev_failed' ? '✕' : '★'}
            </span>
          </div>
          {#if step.assertions.length > 0}
            <div class="step-assert-badge" title="{step.assertions.length} assertion(s)">✓ {step.assertions.length}</div>
          {/if}
        </div>
      {/each}
      </div>
    </div>

    <!-- Right: Properties Panel -->
    <div class="wb-properties" class:has-selection={!!selectedStep}>
      {#if selectedStep}
        <div class="props-header">
          <span>{getBlockIcon(selectedStep)} {selectedStep.name}</span>
        </div>

        <div class="props-body">
          <!-- Basic -->
          <div class="prop-group">
            <label class="prop-label">Step Name
            <input class="prop-input" bind:value={selectedStep.name}
              on:input={() => steps = steps} />
            </label>
          </div>

          <div class="prop-row">
            <div class="prop-group" style="flex:1">
              <label class="prop-label">Condition
              <select class="prop-input" bind:value={selectedStep.condition} on:change={() => steps = steps}>
                <option value="always">Always</option>
                <option value="prev_success">Prev Success</option>
                <option value="prev_failed">Prev Failed</option>
                <option value="all_success">All Success</option>
              </select>
              </label>
            </div>
            <div class="prop-group" style="flex:1">
              <label class="prop-label">On Failure
              <select class="prop-input" bind:value={selectedStep.on_failure} on:change={() => steps = steps}>
                <option value="stop">Stop</option>
                <option value="continue">Continue</option>
              </select>
              </label>
            </div>
          </div>

          <!-- Parameters -->
          <div class="prop-section-title">Parameters</div>
          {#each Object.entries(selectedStep.params) as [key, value], i}
            <div class="prop-group">
              <span class="prop-label">{key}</span>
              {#if key.toLowerCase().includes('connection') || key.toLowerCase().includes('db_conn')}
                <select class="prop-input" bind:value={selectedStep.params[key]} on:change={() => steps = steps}>
                  <option value="">— Select DB —</option>
                  {#if resources?.databases}
                    {#each resources.databases as db}
                      <option value={db.name}>{db.name} ({db.driver})</option>
                    {/each}
                  {/if}
                  <option value={'{{db_conn}}'}>{'{{db_conn}}'} (from profile)</option>
                </select>
              {:else if key === 'namespace'}
                <input class="prop-input" bind:value={selectedStep.params[key]}
                  placeholder={resources?.kubernetes?.namespace || 'default'}
                  on:input={() => steps = steps} />
              {:else if key === 'method'}
                <select class="prop-input" bind:value={selectedStep.params[key]} on:change={() => steps = steps}>
                  {#each ['GET', 'POST', 'PUT', 'DELETE', 'PATCH', 'HEAD', 'OPTIONS'] as m}
                    <option value={m}>{m}</option>
                  {/each}
                </select>
              {:else if key === 'platform'}
                <select class="prop-input" bind:value={selectedStep.params[key]} on:change={() => steps = steps}>
                  <option value="github">GitHub</option>
                  <option value="jira">Jira</option>
                </select>
              {:else if key === 'query' || key === 'script' || key === 'body'}
                <textarea class="prop-textarea" bind:value={selectedStep.params[key]}
                  placeholder={palette.find(b => b.type === selectedStep?.blockType)?.param_defs?.[key] || ''}
                  on:input={() => steps = steps} rows="3"></textarea>
              {:else}
                <input class="prop-input" bind:value={selectedStep.params[key]}
                  placeholder={palette.find(b => b.type === selectedStep?.blockType)?.param_defs?.[key] || ''}
                  on:input={() => steps = steps} />
              {/if}
            </div>
          {/each}

          <!-- Assertions -->
          <div class="prop-section-title">
            Assertions
            <button class="btn-xs" on:click={() => addAssertion(selectedStep?.id || '')}>+ Add</button>
          </div>
          {#if selectedStep.assertions.length === 0}
            <div class="empty-hint">No assertions — add one to validate step output</div>
          {/if}
          {#each selectedStep.assertions as assertion, idx}
            <div class="assertion-row">
              <select class="assert-field" bind:value={assertion.field}
                on:change={() => { updateAssertion(selectedStep?.id || '', idx, 'field', assertion.field); }}>
                {#each COMMON_FIELDS as f}
                  <option value={f}>{f}</option>
                {/each}
                <option value="">— custom —</option>
              </select>
              <select class="assert-op" bind:value={assertion.operator}
                on:change={() => { updateAssertion(selectedStep?.id || '', idx, 'operator', assertion.operator); }}>
                {#each OPERATORS as op}
                  <option value={op}>{op}</option>
                {/each}
              </select>
              {#if assertion.operator !== 'exists'}
                <input class="assert-value" bind:value={assertion.value}
                  placeholder="expected"
                  on:input={() => { updateAssertion(selectedStep?.id || '', idx, 'value', assertion.value); }} />
              {/if}
              <button class="btn-xs btn-danger-xs" on:click={() => removeAssertion(selectedStep?.id || '', idx)}>✕</button>
            </div>
          {/each}

          <!-- Description -->
          <div class="prop-group" style="margin-top:12px">
            <label class="prop-label">Description
            <input class="prop-input" bind:value={workflowDesc} placeholder="What does this workflow test?" />
            </label>
          </div>
        </div>
      {:else}
        <div class="props-empty">
          <div class="props-empty-icon">👆</div>
          <div>Click a step to edit its properties</div>
          <div class="props-empty-sub">Or drag blocks from the palette to add steps</div>
        </div>
      {/if}
    </div>
  </div>

  <!-- Profile Editor Modal -->
  {#if showProfileEditor}
    <div class="modal-overlay" on:click={() => showProfileEditor = false} on:keydown={(e) => e.key === 'Escape' && (showProfileEditor = false)}>
      <div class="modal" on:click|stopPropagation on:keydown|stopPropagation>
        <div class="modal-header">
          <span>{profileEditId ? 'Edit' : 'New'} Environment Profile</span>
          <button class="btn-close" on:click={() => showProfileEditor = false}>✕</button>
        </div>
        <div class="modal-body">
          <div class="prop-group">
            <label class="prop-label">Profile Name
            <input class="prop-input" bind:value={profileEditName} placeholder="e.g. SIT, UAT, Production" />
            </label>
          </div>
          <div class="prop-section-title">Variables <button class="btn-xs" on:click={addProfileVar}>+ Add</button></div>
          {#each profileEditVars as v, i}
            <div class="var-edit-row">
              <input class="var-key-input" bind:value={v.key} placeholder="key (e.g. base_url)" />
              <input class="var-val-input" bind:value={v.value} placeholder="value" />
              <button class="btn-xs btn-danger-xs" on:click={() => removeProfileVar(i)}>✕</button>
            </div>
          {/each}
        </div>
        <div class="modal-footer">
          <button class="btn-sm btn-outline" on:click={() => showProfileEditor = false}>Cancel</button>
          <button class="btn-sm btn-primary" on:click={saveProfile} disabled={!profileEditName.trim()}>Save Profile</button>
        </div>
      </div>
    </div>
  {/if}
</div>

<style>
  .wb-container { display: flex; flex-direction: column; height: 100%; background: #0b0f1a; color: #e2e8f0; overflow: hidden; }

  /* Top Bar */
  .wb-topbar {
    display: flex; align-items: center; gap: 12px; padding: 8px 12px;
    background: linear-gradient(180deg, #1e1b4b 0%, #0f172a 100%);
    border-bottom: 1px solid #312e81;
  }
  .btn-back { background: none; border: 1px solid #334155; color: #94a3b8; border-radius: 6px; padding: 4px 10px; cursor: pointer; font-size: 12px; }
  .btn-back:hover { color: #e2e8f0; border-color: #6366f1; }
  .wb-name-section { display: flex; align-items: center; gap: 8px; flex: 1; }
  .wb-name-input {
    background: #1e293b; border: 1px solid #334155; color: #e2e8f0; border-radius: 6px;
    padding: 5px 10px; font-size: 14px; font-weight: 600; min-width: 200px;
  }
  .wb-name-input:focus { outline: none; border-color: #6366f1; }
  .wb-cat-select {
    background: #1e293b; border: 1px solid #334155; color: #e2e8f0; border-radius: 6px;
    padding: 5px 8px; font-size: 12px;
  }
  .wb-topbar-actions { display: flex; gap: 6px; }
  .btn-sm { padding: 5px 12px; border-radius: 6px; font-size: 12px; font-weight: 600; cursor: pointer; border: none; }
  .btn-outline { background: transparent; border: 1px solid #334155; color: #94a3b8; }
  .btn-outline:hover { border-color: #6366f1; color: #e2e8f0; }
  .btn-primary { background: #6366f1; color: white; }
  .btn-primary:hover { background: #818cf8; }
  .btn-success { background: #22c55e; color: white; }
  .btn-success:hover { background: #4ade80; }
  .btn-sm:disabled { opacity: 0.5; cursor: not-allowed; }

  /* Messages */
  .wb-error, .wb-success, .wb-validation {
    padding: 6px 12px; font-size: 12px; display: flex; align-items: center; gap: 8px;
  }
  .wb-error { background: #450a0a; color: #fca5a5; }
  .wb-success { background: #14532d; color: #86efac; }
  .wb-validation { background: #1e293b; color: #94a3b8; flex-direction: column; align-items: flex-start; }
  .wb-validation.valid { border-left: 3px solid #22c55e; }
  .wb-validation.invalid { border-left: 3px solid #ef4444; }
  .wb-validation ul { margin: 4px 0; padding-left: 16px; font-size: 11px; }
  .issue-error { color: #fca5a5; }
  .issue-warning { color: #fbbf24; }
  .btn-dismiss { background: none; border: none; color: inherit; cursor: pointer; margin-left: auto; opacity: 0.6; }

  /* Body = palette + canvas + properties */
  .wb-body { display: flex; flex: 1; overflow: hidden; }

  /* Palette */
  .wb-palette {
    display: flex; flex-direction: column;
    background: #0f172a; border-right: 1px solid #1e293b; overflow-y: auto;
  }
  .palette-resize {
    width: 4px; cursor: col-resize; flex-shrink: 0;
    background: transparent; transition: background 0.15s;
  }
  .palette-resize:hover, .palette-resize:active { background: #6366f1; }
  .palette-header { padding: 8px 10px; font-size: 12px; font-weight: 700; color: #a78bfa; text-transform: uppercase; letter-spacing: 0.05em; }
  .palette-cats { display: flex; gap: 2px; padding: 0 6px 6px; flex-wrap: wrap; }
  .cat-btn {
    background: #1e293b; border: 1px solid transparent; border-radius: 4px; padding: 3px 6px;
    font-size: 13px; cursor: pointer; color: #94a3b8;
  }
  .cat-btn.active { border-color: #6366f1; background: #1e1b4b; }
  .palette-list { flex: 1; overflow-y: auto; padding: 0 6px; display: flex; flex-direction: column; gap: 3px; }
  .palette-block {
    display: flex; align-items: center; gap: 6px; padding: 6px 8px;
    background: #1e293b; border-left: 3px solid var(--block-color); border-radius: 4px;
    cursor: grab; font-size: 12px; transition: all 0.15s;
  }
  .palette-block:hover { background: #334155; }
  .palette-block:active { cursor: grabbing; }
  .block-icon { font-size: 14px; }
  .block-text { display: flex; flex-direction: column; gap: 0; min-width: 0; }
  .block-label { color: #e2e8f0; line-height: 1.2; }
  .block-agent { font-size: 9px; color: #64748b; line-height: 1; }

  .palette-section-divider {
    padding: 8px 10px 4px; font-size: 10px; font-weight: 700; color: #64748b;
    text-transform: uppercase; letter-spacing: 0.05em; border-top: 1px solid #1e293b;
    display: flex; align-items: center; justify-content: space-between;
  }

  .env-selector { padding: 0 8px 6px; }
  .env-select { width: 100%; background: #1e293b; border: 1px solid #334155; color: #e2e8f0; border-radius: 4px; padding: 3px 6px; font-size: 11px; }
  .profile-list { padding: 0 6px; display: flex; flex-direction: column; gap: 2px; }
  .profile-item { display: flex; align-items: center; gap: 2px; }
  .profile-item.active .profile-btn { color: #a78bfa; font-weight: 600; }
  .profile-btn { flex: 1; text-align: left; background: none; border: none; color: #cbd5e1; cursor: pointer; font-size: 11px; padding: 3px 6px; border-radius: 3px; }
  .profile-btn:hover { background: #1e293b; }
  .btn-xs { background: none; border: none; color: #64748b; cursor: pointer; font-size: 11px; padding: 1px 4px; border-radius: 3px; }
  .btn-xs:hover { color: #e2e8f0; background: #1e293b; }
  .btn-danger-xs:hover { color: #fca5a5; }
  .profile-vars-preview { padding: 4px 8px; font-size: 10px; }
  .var-row { display: flex; gap: 4px; padding: 1px 0; }
  .var-key { color: #a78bfa; font-family: monospace; }
  .var-val { color: #94a3b8; font-family: monospace; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .empty-hint { padding: 6px 8px; font-size: 11px; color: #475569; font-style: italic; }

  /* Canvas */
  .wb-canvas-wrapper {
    flex: 1; position: relative; overflow: auto;
    background: #0b0f1a;
    background-image: radial-gradient(circle, #1e293b 1px, transparent 1px);
    background-size: 24px 24px;
  }
  .canvas-empty {
    position: absolute; inset: 0; display: flex; flex-direction: column;
    align-items: center; justify-content: center; color: #475569;
    pointer-events: none;
  }
  .empty-icon { font-size: 48px; margin-bottom: 12px; }
  .empty-title { font-size: 16px; font-weight: 600; }
  .empty-sub { font-size: 12px; margin-top: 4px; }

  .canvas-step {
    position: absolute; width: 220px;
    background: linear-gradient(135deg, #1e1b4b 0%, #0f172a 100%);
    border: 2px solid #312e81; border-radius: 10px;
    cursor: grab; z-index: 2; transition: box-shadow 0.15s;
    user-select: none;
  }
  .canvas-step:hover { border-color: #6366f1; box-shadow: 0 0 12px rgba(99, 102, 241, 0.3); }
  .canvas-step.selected { border-color: #a78bfa; box-shadow: 0 0 16px rgba(167, 139, 250, 0.4); }
  .canvas-step:active { cursor: grabbing; }

  .step-header {
    display: flex; align-items: center; gap: 6px; padding: 8px 10px 4px;
    border-bottom: 1px solid rgba(99, 102, 241, 0.2); cursor: pointer;
  }
  .step-icon { font-size: 16px; }
  .step-name { flex: 1; font-size: 12px; font-weight: 600; color: #e2e8f0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .step-actions { display: flex; gap: 2px; }
  .step-act-btn { background: none; border: none; color: #64748b; cursor: pointer; font-size: 11px; padding: 2px 4px; border-radius: 3px; }
  .step-act-btn:hover { color: #e2e8f0; background: rgba(255,255,255,0.1); }
  .step-del:hover { color: #fca5a5; }
  .step-meta { display: flex; align-items: center; justify-content: space-between; padding: 4px 10px 6px; }
  .step-agent { font-size: 10px; color: #64748b; font-family: monospace; }
  .step-cond { font-size: 12px; }
  .step-assert-badge {
    position: absolute; top: -6px; right: -6px;
    background: #22c55e; color: white; font-size: 10px; font-weight: 700;
    padding: 2px 5px; border-radius: 10px;
  }

  /* Properties Panel */
  .wb-properties {
    width: 0; min-width: 0; overflow: hidden; transition: width 0.2s, min-width 0.2s;
    background: #0f172a; border-left: 1px solid #1e293b;
  }
  .wb-properties.has-selection { width: 300px; min-width: 300px; overflow-y: auto; }
  .props-header {
    padding: 10px 12px; font-size: 13px; font-weight: 700; color: #a78bfa;
    background: #1e1b4b; border-bottom: 1px solid #312e81;
    display: flex; align-items: center; gap: 6px;
  }
  .props-body { padding: 10px 12px; display: flex; flex-direction: column; gap: 8px; }
  .prop-group { display: flex; flex-direction: column; gap: 3px; }
  .prop-row { display: flex; gap: 8px; }
  .prop-label { font-size: 10px; color: #64748b; text-transform: uppercase; letter-spacing: 0.05em; font-weight: 600; }
  .prop-input {
    background: #1e293b; border: 1px solid #334155; color: #e2e8f0; border-radius: 4px;
    padding: 5px 8px; font-size: 12px; width: 100%; box-sizing: border-box;
  }
  .prop-input:focus { outline: none; border-color: #6366f1; }
  .prop-textarea {
    background: #1e293b; border: 1px solid #334155; color: #e2e8f0; border-radius: 4px;
    padding: 5px 8px; font-size: 12px; width: 100%; box-sizing: border-box;
    font-family: 'SF Mono', 'Fira Code', monospace; resize: vertical;
  }
  .prop-textarea:focus { outline: none; border-color: #6366f1; }
  .prop-section-title {
    font-size: 11px; font-weight: 700; color: #a78bfa; margin-top: 8px;
    display: flex; align-items: center; justify-content: space-between;
    border-top: 1px solid #1e293b; padding-top: 8px;
  }

  /* Assertions */
  .assertion-row {
    display: flex; gap: 4px; align-items: center; padding: 3px 0;
  }
  .assert-field {
    background: #1e293b; border: 1px solid #334155; color: #e2e8f0; border-radius: 3px;
    padding: 3px 4px; font-size: 11px; width: 90px;
  }
  .assert-op {
    background: #1e293b; border: 1px solid #334155; color: #e2e8f0; border-radius: 3px;
    padding: 3px 4px; font-size: 11px; width: 65px;
  }
  .assert-value {
    background: #1e293b; border: 1px solid #334155; color: #e2e8f0; border-radius: 3px;
    padding: 3px 4px; font-size: 11px; flex: 1; min-width: 40px;
  }

  .props-empty {
    display: flex; flex-direction: column; align-items: center; justify-content: center;
    height: 100%; color: #475569; text-align: center; padding: 20px; font-size: 12px;
  }
  .props-empty-icon { font-size: 32px; margin-bottom: 8px; }
  .props-empty-sub { font-size: 11px; margin-top: 4px; }

  /* Modal */
  .modal-overlay {
    position: fixed; inset: 0; background: rgba(0,0,0,0.6); z-index: 1000;
    display: flex; align-items: center; justify-content: center;
  }
  .modal {
    background: #0f172a; border: 1px solid #312e81; border-radius: 12px;
    width: 440px; max-height: 80vh; display: flex; flex-direction: column;
  }
  .modal-header {
    display: flex; align-items: center; justify-content: space-between;
    padding: 12px 16px; font-size: 14px; font-weight: 700; color: #a78bfa;
    border-bottom: 1px solid #1e293b;
  }
  .btn-close { background: none; border: none; color: #64748b; cursor: pointer; font-size: 14px; }
  .btn-close:hover { color: #e2e8f0; }
  .modal-body { padding: 12px 16px; overflow-y: auto; display: flex; flex-direction: column; gap: 8px; }
  .modal-footer { padding: 10px 16px; display: flex; gap: 8px; justify-content: flex-end; border-top: 1px solid #1e293b; }
  .var-edit-row { display: flex; gap: 4px; align-items: center; }
  .var-key-input, .var-val-input {
    flex: 1; background: #1e293b; border: 1px solid #334155; color: #e2e8f0;
    border-radius: 4px; padding: 4px 6px; font-size: 12px; font-family: monospace;
  }
</style>
