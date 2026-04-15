<script lang="ts">
  import { onMount } from 'svelte';
  import { ListSkills, ListAgents, AddSkill, UpdateSkill, DeleteSkill, PickFile, PickFolder, GenerateSkillWithAI, ExecuteSkill } from '../../wailsjs/go/main/App';

  interface SkillInput {
    name: string;
    type: string;
    required: boolean;
    ref: string;
  }

  interface Skill {
    id: string;
    name: string;
    description: string;
    agent_name: string;
    version: string;
    inputs: SkillInput[];
    config: Record<string, any>;
  }

  let skills: Skill[] = [];
  let agents: { name: string }[] = [];
  let filter = '';
  let view: 'list' | 'form' | 'generate' | 'execute' = 'list';
  let editId = '';
  let error = '';

  // Manual create/edit form
  let form = {
    name: '',
    description: '',
    agent_name: '',
    version: '1.0',
    inputs: [] as SkillInput[],
    config: {} as Record<string, any>,
    configJson: '{}',
  };

  // AI generate state
  let aiPrompt = '';
  let aiTargetAgent = '';
  let aiGenerating = false;
  let aiResult: Record<string, any> | null = null;
  let aiSkillJson = '';

  // Execute state
  let execSkill: Skill | null = null;
  let execInputs: Record<string, string> = {};
  let execEnv = 'dev';
  let execRunning = false;
  let execResult: Record<string, any> | null = null;

  $: filtered = filter
    ? skills.filter(s =>
        s.name.toLowerCase().includes(filter.toLowerCase()) ||
        (s.agent_name || '').toLowerCase().includes(filter.toLowerCase())
      )
    : skills;

  // Pagination
  let skillPage = 1; const skillPageSize = 20;
  $: skillTotalPages = Math.max(1, Math.ceil(filtered.length / skillPageSize));
  $: paginatedSkills = filtered.slice((skillPage - 1) * skillPageSize, skillPage * skillPageSize);
  $: filter, skillPage = 1;

  async function refresh() {
    try {
      const [sk, ag] = await Promise.all([ListSkills(), ListAgents()]);
      skills = (sk || []).map((s: any) => ({
        id: s.id || '',
        name: s.name || '',
        description: s.description || '',
        agent_name: s.agent_name || '',
        version: s.version || '1.0',
        inputs: s.inputs || [],
        config: s.config || {},
      }));
      agents = ((ag || []) as { name: string }[]).filter((a) => a.name !== 'SkillBuilder');
      if (!form.agent_name && agents.length > 0) form.agent_name = agents[0].name;
      if (!aiTargetAgent && agents.length > 0) aiTargetAgent = agents[0].name;
    } catch (e) {
      console.error('Skills load error:', e);
    }
  }

  function resetForm() {
    form = { name: '', description: '', agent_name: agents[0]?.name || '', version: '1.0', inputs: [], config: {}, configJson: '{}' };
    editId = '';
    view = 'list';
    error = '';
  }

  function startCreate() {
    resetForm();
    view = 'form';
  }

  function startEdit(skill: Skill) {
    editId = skill.id;
    form = {
      name: skill.name,
      description: skill.description,
      agent_name: skill.agent_name,
      version: skill.version,
      inputs: [...(skill.inputs || [])],
      config: { ...(skill.config || {}) },
      configJson: JSON.stringify(skill.config || {}, null, 2),
    };
    view = 'form';
  }

  function startGenerate() {
    aiPrompt = '';
    aiResult = null;
    aiSkillJson = '';
    aiGenerating = false;
    error = '';
    view = 'generate';
  }

  function startExecute(skill: Skill) {
    execSkill = skill;
    execInputs = {};
    execResult = null;
    execRunning = false;
    error = '';
    if (skill.inputs) {
      for (const inp of skill.inputs) {
        execInputs[inp.name] = '';
      }
    }
    view = 'execute';
  }

  function addInput() {
    form.inputs = [...form.inputs, { name: '', type: 'string', required: false, ref: '' }];
  }

  function removeInput(idx: number) {
    form.inputs = form.inputs.filter((_, i) => i !== idx);
  }

  async function handlePickInputFile(idx: number) {
    try {
      const path = await PickFile('Select input file', []);
      if (path) {
        form.inputs[idx].ref = path;
        form.inputs = form.inputs;
      }
    } catch (e: any) { error = e?.message || String(e); }
  }

  async function handlePickInputFolder(idx: number) {
    try {
      const path = await PickFolder('Select folder');
      if (path) {
        form.inputs[idx].ref = path;
        form.inputs = form.inputs;
      }
    } catch (e: any) { error = e?.message || String(e); }
  }

  async function handleSave() {
    error = '';
    if (!form.name.trim()) { error = 'Name is required'; return; }
    try {
      form.config = JSON.parse(form.configJson);
    } catch {
      error = 'Config must be valid JSON';
      return;
    }
    const inputs = form.inputs.map(i => ({ name: i.name, type: i.type, required: i.required, ref: i.ref }));
    try {
      if (editId) {
        await UpdateSkill(editId, form.name, form.description, form.agent_name, form.version, inputs, form.config);
      } else {
        await AddSkill(form.name, form.description, form.agent_name, form.version, inputs, form.config);
      }
      resetForm();
      await refresh();
    } catch (e: any) {
      error = e?.message || String(e);
    }
  }

  async function handleDelete(id: string) {
    try {
      await DeleteSkill(id);
      await refresh();
    } catch (e: any) {
      error = e?.message || String(e);
    }
  }

  // --- AI Generate ---
  async function handleGenerate() {
    if (!aiPrompt.trim()) { error = 'Please describe what the skill should do.'; return; }
    error = '';
    aiGenerating = true;
    aiResult = null;
    aiSkillJson = '';
    try {
      const result = await GenerateSkillWithAI(aiPrompt, aiTargetAgent);
      aiResult = result;
      if (result?.skill_json) {
        aiSkillJson = result.skill_json;
      } else if (result?.skill) {
        aiSkillJson = JSON.stringify(result.skill, null, 2);
      } else if (result?.raw_response) {
        aiSkillJson = result.raw_response;
      }
    } catch (e: any) {
      error = e?.message || String(e);
    } finally {
      aiGenerating = false;
    }
  }

  function acceptAISkill() {
    try {
      const parsed = JSON.parse(aiSkillJson);
      form = {
        name: parsed.name || '',
        description: parsed.description || '',
        agent_name: parsed.agent_name || aiTargetAgent || agents[0]?.name || '',
        version: parsed.version || '1.0',
        inputs: (parsed.inputs || []).map((i: any) => ({
          name: i.name || '',
          type: i.type || 'string',
          required: !!i.required,
          ref: i.ref || '',
        })),
        config: parsed.config || {},
        configJson: JSON.stringify(parsed.config || {}, null, 2),
      };
      editId = '';
      view = 'form';
    } catch (e: any) {
      error = 'Could not parse AI result as valid JSON. Edit it above and try again.';
    }
  }

  // --- Execute ---
  async function handleExecute() {
    if (!execSkill) return;
    error = '';
    execRunning = true;
    execResult = null;
    try {
      // Check required inputs
      if (execSkill.inputs) {
        for (const inp of execSkill.inputs) {
          if (inp.required && !execInputs[inp.name]?.trim() && inp.type !== 'secret') {
            error = `"${inp.name}" is required.`;
            execRunning = false;
            return;
          }
        }
      }
      execResult = await ExecuteSkill(execSkill.id, execInputs as any, execEnv);
    } catch (e: any) {
      error = e?.message || String(e);
    } finally {
      execRunning = false;
    }
  }

  function backToList() {
    view = 'list';
    error = '';
    aiResult = null;
    execResult = null;
  }

  onMount(refresh);
</script>

<div class="panel">
  <div class="panel-header">
    <h2>
      {#if view === 'list'}Skills
      {:else if view === 'form'}{editId ? 'Edit Skill' : 'Create Skill'}
      {:else if view === 'generate'}AI Skill Generator
      {:else if view === 'execute'}Execute: {execSkill?.name}
      {/if}
    </h2>
    <div class="header-right">
      {#if view === 'list'}
        <input class="search" bind:value={filter} placeholder="Filter skills..." />
        <button class="btn-ai" on:click={startGenerate}>✦ AI Generate</button>
        <button class="btn-primary" on:click={startCreate}>+ Create Skill</button>
      {:else}
        <button class="btn-back" on:click={backToList}>← Back</button>
      {/if}
    </div>
  </div>

  {#if error}
    <div class="error-bar">{error}</div>
  {/if}

  <!-- ====== AI GENERATE VIEW ====== -->
  {#if view === 'generate'}
    <div class="ai-section">
      <div class="ai-intro">
        <h3>Generate a Skill with AI</h3>
        <p class="hint">Describe what you want the skill to do in plain English. The SkillBuilder agent will use your configured LLM to generate a complete skill definition.</p>
      </div>

      <div class="form-grid">
        <label class="full-width">What should this skill do?
          <textarea bind:value={aiPrompt} rows="4" placeholder="e.g. Check the health of all REST API endpoints listed in config, verify response time is under 500ms, and report any that are down or slow. Include inputs for base URL, timeout threshold, and auth token."></textarea>
        </label>
        <label>Target Agent
          <select bind:value={aiTargetAgent}>
            {#each agents as ag}<option value={ag.name}>{ag.name}</option>{/each}
          </select>
        </label>
      </div>

      <button class="btn-ai btn-lg" on:click={handleGenerate} disabled={aiGenerating}>
        {aiGenerating ? '⏳ Generating...' : '✦ Generate Skill'}
      </button>

      {#if aiSkillJson}
        <div class="ai-result">
          <div class="ai-result-header">
            <h4>Generated Skill Definition</h4>
            <span class="hint">Review and edit, then accept to save.</span>
          </div>
          <textarea class="json-editor" bind:value={aiSkillJson} rows="16"></textarea>
          {#if aiResult?.tokens}
            <span class="token-info">Tokens used: {aiResult.tokens}</span>
          {/if}
          {#if aiResult?.parse_error}
            <div class="warn-bar">⚠ LLM output wasn't valid JSON — edit above before accepting.</div>
          {/if}
          <div class="ai-actions">
            <button class="btn-primary" on:click={acceptAISkill}>Accept & Edit</button>
            <button class="btn-secondary" on:click={handleGenerate} disabled={aiGenerating}>↻ Regenerate</button>
          </div>
        </div>
      {/if}
    </div>

  <!-- ====== EXECUTE VIEW ====== -->
  {:else if view === 'execute' && execSkill}
    <div class="exec-section">
      <div class="exec-info">
        <div class="exec-meta">
          <span class="skill-agent">{execSkill.agent_name}</span>
          <span class="skill-ver">v{execSkill.version}</span>
        </div>
        <p class="skill-desc">{execSkill.description}</p>
      </div>

      <div class="form-grid">
        <label>Environment
          <select bind:value={execEnv}>
            <option value="dev">dev</option>
            <option value="staging">staging</option>
            <option value="production">production</option>
          </select>
        </label>
      </div>

      {#if execSkill.inputs && execSkill.inputs.length > 0}
        <h4>Inputs</h4>
        {#each execSkill.inputs as inp}
          <div class="exec-input-row">
            <label>
              <span>{inp.name} <span class="inp-type">({inp.type})</span>{inp.required ? ' *' : ''}</span>
              {#if inp.type === 'boolean'}
                <select bind:value={execInputs[inp.name]}>
                  <option value="">— select —</option>
                  <option value="true">true</option>
                  <option value="false">false</option>
                </select>
              {:else if inp.type === 'secret'}
                <input value={inp.ref ? `vault:${inp.ref}` : '(auto-resolved from vault)'} disabled />
              {:else}
                <input bind:value={execInputs[inp.name]} placeholder={inp.ref || ''} />
              {/if}
            </label>
          </div>
        {/each}
      {:else}
        <p class="hint" style="margin-top:12px">This skill has no input parameters.</p>
      {/if}

      <button class="btn-primary btn-lg" on:click={handleExecute} disabled={execRunning}>
        {execRunning ? '⏳ Running...' : '▶ Execute Skill'}
      </button>

      {#if execResult}
        <div class="exec-result" class:exec-success={execResult.status === 'success'} class:exec-fail={execResult.status !== 'success'}>
          <div class="exec-result-header">
            <h4>Result</h4>
            <span class="exec-status" class:success={execResult.status === 'success'} class:failed={execResult.status !== 'success'}>
              {execResult.status}
            </span>
          </div>
          <div class="exec-agent">Agent: <strong>{execResult.agent}</strong></div>
          {#if execResult.error}
            <div class="exec-error">{execResult.error}</div>
          {/if}
          {#if execResult.data}
            <pre class="exec-data">{JSON.stringify(execResult.data, null, 2)}</pre>
          {/if}
        </div>
      {/if}
    </div>

  <!-- ====== CREATE / EDIT FORM ====== -->
  {:else if view === 'form'}
    <form class="skill-form" on:submit|preventDefault={handleSave}>
      <div class="form-row">
        <label>Name <input bind:value={form.name} placeholder="e.g. api-health-probe" /></label>
        <label>Agent
          <select bind:value={form.agent_name}>
            {#each agents as ag}<option value={ag.name}>{ag.name}</option>{/each}
          </select>
        </label>
        <label>Version <input bind:value={form.version} placeholder="1.0" /></label>
      </div>
      <label class="full-width">Description <input bind:value={form.description} placeholder="What this skill does..." /></label>

      <h4>Inputs <button type="button" class="btn-small" on:click={addInput}>+ Add</button></h4>
      {#each form.inputs as inp, i}
        <div class="input-row">
          <input bind:value={inp.name} placeholder="param name" />
          <select bind:value={inp.type}>
            <option value="string">string</option>
            <option value="secret">secret (vault)</option>
            <option value="file">file</option>
            <option value="folder">folder</option>
            <option value="number">number</option>
            <option value="boolean">boolean</option>
          </select>
          <label class="cb"><input type="checkbox" bind:checked={inp.required} /> req</label>
          <input bind:value={inp.ref} placeholder="vault:ref or path" class="ref-input" />
          {#if inp.type === 'file'}
            <button type="button" class="btn-small" on:click={() => handlePickInputFile(i)}>Browse</button>
          {:else if inp.type === 'folder'}
            <button type="button" class="btn-small" on:click={() => handlePickInputFolder(i)}>Browse</button>
          {/if}
          <button type="button" class="btn-x" on:click={() => removeInput(i)}>x</button>
        </div>
      {/each}

      <label class="full-width">Config (JSON)
        <textarea bind:value={form.configJson} rows="3"></textarea>
      </label>
      <button type="submit" class="btn-primary">{editId ? 'Update Skill' : 'Create Skill'}</button>
    </form>

  <!-- ====== SKILL LIST ====== -->
  {:else}
    <div class="skill-list">
      {#each paginatedSkills as skill}
        <div class="skill-card">
          <div class="skill-top">
            <span class="skill-name">{skill.name}</span>
            <div class="skill-actions">
              <span class="skill-agent">{skill.agent_name}</span>
              <button class="btn-run" on:click={() => startExecute(skill)} title="Execute this skill">▶ Run</button>
              <button class="btn-small" on:click={() => startEdit(skill)}>Edit</button>
              <button class="btn-x" on:click={() => handleDelete(skill.id)}>Delete</button>
            </div>
          </div>
          <p class="skill-desc">{skill.description}</p>
          {#if skill.inputs && skill.inputs.length > 0}
            <div class="params">
              {#each skill.inputs as inp}
                <span class="param">{inp.name} ({inp.type}){inp.required ? ' *' : ''}{inp.ref ? ` → ${inp.ref}` : ''}</span>
              {/each}
            </div>
          {/if}
        </div>
      {/each}
      {#if filtered.length === 0}
        <div class="empty-state">
          <div class="empty-icon">✦</div>
          <p class="empty-title">No skills yet</p>
          <p class="empty-hint">Create skills manually or let AI generate them from a description.</p>
          <div class="empty-actions">
            <button class="btn-ai" on:click={startGenerate}>✦ AI Generate</button>
            <button class="btn-primary" on:click={startCreate}>+ Create Manually</button>
          </div>
        </div>
      {/if}
      {#if filtered.length > skillPageSize}
        <div class="pagination">
          <button class="page-btn" disabled={skillPage <= 1} on:click={() => skillPage--}>← Prev</button>
          <span class="page-info">Page {skillPage} of {skillTotalPages} ({filtered.length} total)</span>
          <button class="page-btn" disabled={skillPage >= skillTotalPages} on:click={() => skillPage++}>Next →</button>
        </div>
      {/if}
    </div>
  {/if}
</div>

<style>
  .panel { height: 100%; display: flex; flex-direction: column; overflow: hidden; }
  .panel-header {
    display: flex; justify-content: space-between; align-items: center;
    padding: 16px 20px; border-bottom: 1px solid #1e293b; gap: 16px;
  }
  .panel-header h2 { margin: 0; font-size: 18px; color: #f1f5f9; white-space: nowrap; }
  .header-right { display: flex; gap: 10px; align-items: center; }
  .search {
    background: #0f172a; border: 1px solid #334155; border-radius: 6px;
    padding: 8px 12px; color: #e2e8f0; font-size: 13px; width: 180px;
  }
  .search:focus { outline: none; border-color: #3b82f6; }
  .error-bar { padding: 10px 20px; background: #7f1d1d; color: #fca5a5; font-size: 13px; border-bottom: 1px solid #991b1b; }
  .hint { color: #64748b; font-size: 13px; margin: 4px 0 12px; line-height: 1.5; }
  .btn-back {
    background: #334155; color: #e2e8f0; border: none; border-radius: 6px;
    padding: 8px 14px; font-size: 13px; cursor: pointer;
  }
  .btn-back:hover { background: #475569; }

  /* Buttons */
  .btn-primary {
    background: #2563eb; color: white; border: none; border-radius: 6px;
    padding: 8px 16px; font-size: 13px; cursor: pointer; font-weight: 600;
    white-space: nowrap;
  }
  .btn-primary:hover { background: #1d4ed8; }
  .btn-primary:disabled { opacity: 0.5; cursor: not-allowed; }
  .btn-secondary {
    background: #334155; color: #e2e8f0; border: none; border-radius: 6px;
    padding: 8px 16px; font-size: 13px; cursor: pointer;
  }
  .btn-secondary:hover { background: #475569; }
  .btn-ai {
    background: linear-gradient(135deg, #7c3aed, #6366f1); color: white;
    border: none; border-radius: 6px; padding: 8px 16px; font-size: 13px;
    cursor: pointer; font-weight: 600; white-space: nowrap;
  }
  .btn-ai:hover { filter: brightness(1.1); }
  .btn-ai:disabled { opacity: 0.5; cursor: not-allowed; }
  .btn-lg { padding: 12px 24px; font-size: 14px; margin-top: 12px; align-self: flex-start; }
  .btn-small {
    background: #334155; color: #e2e8f0; border: none; border-radius: 4px;
    padding: 4px 10px; font-size: 11px; cursor: pointer;
  }
  .btn-small:hover { background: #475569; }
  .btn-run {
    background: #14532d; color: #4ade80; border: 1px solid #22c55e;
    border-radius: 4px; padding: 4px 10px; font-size: 11px; cursor: pointer; font-weight: 600;
  }
  .btn-run:hover { background: #166534; }
  .btn-x {
    background: transparent; color: #f87171; border: 1px solid #7f1d1d;
    border-radius: 4px; padding: 2px 8px; font-size: 11px; cursor: pointer;
  }
  .btn-x:hover { background: #7f1d1d; }

  /* Form */
  .form-grid { display: grid; grid-template-columns: repeat(auto-fill, minmax(260px, 1fr)); gap: 12px; }
  .skill-form {
    padding: 16px 20px; display: flex; flex-direction: column; gap: 10px;
    overflow-y: auto; flex: 1;
  }
  .skill-form h4 { margin: 8px 0 4px; font-size: 13px; color: #94a3b8; display: flex; align-items: center; gap: 10px; }
  .form-row { display: flex; gap: 12px; }
  .form-row label, .full-width { flex: 1; display: flex; flex-direction: column; gap: 4px; font-size: 12px; color: #94a3b8; }
  input, select, textarea {
    background: #0f172a; border: 1px solid #334155; border-radius: 6px;
    padding: 8px 12px; color: #e2e8f0; font-size: 13px; font-family: inherit;
  }
  input:focus, select:focus, textarea:focus { outline: none; border-color: #3b82f6; }
  .input-row {
    display: flex; gap: 8px; align-items: center; padding: 6px 0;
  }
  .input-row input { flex: 1; }
  .input-row select { width: 110px; }
  .ref-input { min-width: 140px; }
  .cb { display: flex; align-items: center; gap: 4px; font-size: 12px; color: #94a3b8; white-space: nowrap; }
  .cb input { width: 14px; height: 14px; }

  /* AI Generate */
  .ai-section { padding: 20px; display: flex; flex-direction: column; gap: 16px; overflow-y: auto; flex: 1; }
  .ai-intro h3 { margin: 0 0 4px; color: #f1f5f9; font-size: 16px; }
  .ai-result {
    background: #1e293b; border: 1px solid #334155; border-radius: 8px;
    padding: 16px; display: flex; flex-direction: column; gap: 10px;
  }
  .ai-result-header { display: flex; justify-content: space-between; align-items: center; }
  .ai-result-header h4 { margin: 0; font-size: 14px; color: #e2e8f0; }
  .json-editor {
    font-family: 'SF Mono', 'Fira Code', monospace; font-size: 12px;
    background: #0f172a; border: 1px solid #334155; border-radius: 6px;
    padding: 12px; color: #a5f3fc; resize: vertical; line-height: 1.5;
  }
  .token-info { font-size: 11px; color: #64748b; }
  .warn-bar { padding: 8px 12px; background: #78350f; color: #fbbf24; border-radius: 6px; font-size: 12px; }
  .ai-actions { display: flex; gap: 10px; }

  /* Execute */
  .exec-section { padding: 20px; display: flex; flex-direction: column; gap: 14px; overflow-y: auto; flex: 1; }
  .exec-info { margin-bottom: 4px; }
  .exec-meta { display: flex; gap: 10px; align-items: center; margin-bottom: 8px; }
  .skill-ver { font-size: 11px; color: #64748b; }
  .exec-input-row label {
    display: flex; flex-direction: column; gap: 4px; font-size: 12px; color: #94a3b8; margin-bottom: 8px;
  }
  .exec-input-row label span { display: flex; gap: 6px; align-items: center; }
  .inp-type { color: #64748b; font-size: 11px; }
  .exec-result {
    background: #1e293b; border-radius: 8px; padding: 16px; margin-top: 8px;
    border: 1px solid #334155;
  }
  .exec-result.exec-success { border-color: #22c55e; }
  .exec-result.exec-fail { border-color: #ef4444; }
  .exec-result-header { display: flex; justify-content: space-between; align-items: center; margin-bottom: 10px; }
  .exec-result-header h4 { margin: 0; color: #e2e8f0; font-size: 14px; }
  .exec-status { font-size: 12px; padding: 2px 10px; border-radius: 10px; font-weight: 600; }
  .exec-status.success { color: #4ade80; background: #14532d; }
  .exec-status.failed { color: #f87171; background: #7f1d1d; }
  .exec-agent { font-size: 12px; color: #94a3b8; margin-bottom: 8px; }
  .exec-error { background: #450a0a; color: #fca5a5; padding: 8px 12px; border-radius: 6px; font-size: 12px; }
  .exec-data {
    background: #0f172a; color: #a5f3fc; padding: 12px; border-radius: 6px;
    font-size: 12px; font-family: monospace; overflow-x: auto; max-height: 300px;
    overflow-y: auto; margin: 0; white-space: pre-wrap; word-break: break-word;
  }

  /* Skill list */
  .skill-list { flex: 1; overflow-y: auto; padding: 16px; display: flex; flex-direction: column; gap: 8px; }
  .pagination { display: flex; align-items: center; justify-content: center; gap: 1rem; padding: 0.75rem 0 0.25rem; border-top: 1px solid #334155; margin-top: 0.5rem; }
  .page-btn { background: #1e293b; border: 1px solid #334155; color: #94a3b8; padding: 0.3rem 0.8rem; border-radius: 4px; cursor: pointer; font-size: 0.78rem; }
  .page-btn:hover:not(:disabled) { background: #3b82f6; color: white; border-color: #3b82f6; }
  .page-btn:disabled { opacity: 0.4; cursor: not-allowed; }
  .page-info { font-size: 0.78rem; color: #94a3b8; }
  .skill-card {
    background: #1e293b; border-radius: 8px; padding: 14px; border: 1px solid #334155;
  }
  .skill-card:hover { border-color: #475569; }
  .skill-top { display: flex; justify-content: space-between; align-items: center; margin-bottom: 6px; }
  .skill-name { font-size: 14px; font-weight: 600; color: #e2e8f0; }
  .skill-actions { display: flex; gap: 8px; align-items: center; }
  .skill-agent {
    font-size: 11px; color: #60a5fa; background: #1e3a5f;
    padding: 2px 8px; border-radius: 4px;
  }
  .skill-desc { font-size: 13px; color: #94a3b8; margin: 0 0 8px; line-height: 1.5; }
  .params { display: flex; flex-wrap: wrap; gap: 6px; }
  .param {
    font-size: 11px; padding: 2px 8px; border-radius: 4px;
    background: #0f172a; color: #64748b; border: 1px solid #334155;
    font-family: monospace;
  }

  /* Empty state */
  .empty-state { display: flex; flex-direction: column; align-items: center; justify-content: center; padding: 60px 20px; gap: 12px; }
  .empty-icon { font-size: 40px; opacity: 0.4; }
  .empty-title { color: #94a3b8; font-size: 16px; font-weight: 600; margin: 0; }
  .empty-hint { color: #64748b; font-size: 13px; margin: 0; text-align: center; }
  .empty-actions { display: flex; gap: 12px; margin-top: 8px; }
</style>
