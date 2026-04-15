<script lang="ts">
  import { createEventDispatcher } from 'svelte';
  import { UpdateConfig, SaveLLMAPIKey, AddCredential, PickFolder } from '../../wailsjs/go/main/App';
  import type { ViewName } from '../types';

  const dispatch = createEventDispatcher<{ complete: void; navigate: ViewName }>();

  let step = 0;
  let error = '';

  const steps = ['LLM', 'Proxy', 'Auth', 'Credentials', 'Done'];

  let llm = { provider: 'openai', model: 'gpt-4', base_url: '', api_key: '' };
  let proxy = { url: '', insecure: false };
  let auth = { provider: 'none', entra_tenant: '', entra_client: '', kc_url: '', kc_realm: '', kc_client: '' };
  let cred = { name: '', type: 'api_key', env: '', value: '' };

  function next() { if (step < steps.length - 1) { error = ''; step++; } }
  function prev() { if (step > 0) { error = ''; step--; } }
  function skip() { dispatch('complete'); }

  async function finish() {
    error = '';
    try {
      // Save LLM config
      await UpdateConfig({
        llm: { provider: llm.provider, model: llm.model, base_url: llm.base_url, api_key_ref: llm.api_key ? 'llm-api-key' : '' },
        proxy: { url: proxy.url, insecure_skip_tls: proxy.insecure },
        auth: {
          default_provider: auth.provider === 'none' ? 'entra' : auth.provider,
          ...(auth.provider === 'entra' ? { entra: { tenant_id: auth.entra_tenant, client_id: auth.entra_client, redirect_uri: '', scopes: [] } } : {}),
          ...(auth.provider === 'keycloak' ? { keycloak: { server_url: auth.kc_url, realm: auth.kc_realm, client_id: auth.kc_client, redirect_uri: '', scopes: [] } } : {}),
        },
      });
      // Save LLM API key to vault if provided
      if (llm.api_key) {
        await SaveLLMAPIKey('llm-api-key', llm.api_key);
      }
      // Save initial credential if provided
      if (cred.name && cred.value) {
        await AddCredential(cred.name, cred.type, cred.value, cred.env);
      }
    } catch (e: any) {
      error = String(e);
      return;
    }
    dispatch('complete');
  }
</script>

<div class="wizard-overlay">
  <div class="wizard">
    <div class="wizard-header">
      <h2>Welcome to SquadLogic</h2>
      <p>Let's set up your environment. You can change everything later in Settings.</p>
    </div>

    <div class="stepper">
      {#each steps as s, i}
        <span class="step-dot" class:active={i === step} class:done={i < step}>{i < step ? '✓' : i + 1}</span>
        {#if i < steps.length - 1}<span class="step-line" class:done={i < step}></span>{/if}
      {/each}
    </div>
    <div class="step-labels">
      {#each steps as s, i}
        <span class="step-label" class:active={i === step}>{s}</span>
      {/each}
    </div>

    {#if error}
      <div class="error-bar">{error}</div>
    {/if}

    <div class="wizard-body">
      {#if step === 0}
        <h3>AI Model Configuration</h3>
        <p class="hint">Set up which LLM the agents will use. API key is stored encrypted on your machine.</p>
        <div class="form-grid">
          <label>Provider
            <select bind:value={llm.provider}>
              <option value="openai">OpenAI</option>
              <option value="azure-openai">Azure OpenAI</option>
              <option value="ollama">Ollama (local)</option>
              <option value="anthropic">Anthropic</option>
              <option value="custom">Custom</option>
            </select>
          </label>
          <label>Model
            <input bind:value={llm.model} placeholder="gpt-4o" />
          </label>
          <label>Base URL <input bind:value={llm.base_url} placeholder="(leave blank for default)" /></label>
          <label>API Key <input type="password" bind:value={llm.api_key} placeholder="sk-..." /></label>
        </div>
      {:else if step === 1}
        <h3>Corporate Proxy</h3>
        <p class="hint">If you're behind a corporate proxy, set it here. All agent HTTP traffic will route through it.</p>
        <div class="form-grid">
          <label>Proxy URL <input bind:value={proxy.url} placeholder="http://proxy:8080" /></label>
          <label class="toggle-label">
            <input type="checkbox" bind:checked={proxy.insecure} />
            Skip TLS verification
          </label>
        </div>
      {:else if step === 2}
        <h3>Authentication</h3>
        <p class="hint">How agents authenticate with your services.</p>
        <div class="form-grid">
          <label>Provider
            <select bind:value={auth.provider}>
              <option value="none">None (setup later)</option>
              <option value="entra">Microsoft Entra ID</option>
              <option value="keycloak">Keycloak</option>
              <option value="basic">Basic Auth</option>
            </select>
          </label>
        </div>
        {#if auth.provider === 'entra'}
          <div class="form-grid" style="margin-top:12px">
            <label>Tenant ID <input bind:value={auth.entra_tenant} placeholder="xxxxxxxx-xxxx-..." /></label>
            <label>Client ID <input bind:value={auth.entra_client} placeholder="your-client-id" /></label>
          </div>
        {/if}
        {#if auth.provider === 'keycloak'}
          <div class="form-grid" style="margin-top:12px">
            <label>Server URL <input bind:value={auth.kc_url} placeholder="https://keycloak.example.com" /></label>
            <label>Realm <input bind:value={auth.kc_realm} placeholder="your-realm" /></label>
            <label>Client ID <input bind:value={auth.kc_client} placeholder="your-client-id" /></label>
          </div>
        {/if}
      {:else if step === 3}
        <h3>Initial Credential (optional)</h3>
        <p class="hint">Add credentials agents need, e.g. API keys, DB passwords. You can always add more from the Credentials panel.</p>
        <div class="form-grid">
          <label>Name <input bind:value={cred.name} placeholder="e.g. jira-api-key" /></label>
          <label>Type
            <select bind:value={cred.type}>
              <option value="api_key">API Key</option>
              <option value="token">Bearer Token</option>
              <option value="username_password">Username/Password</option>
              <option value="connection_string">Connection String</option>
              <option value="kubeconfig">Kubeconfig</option>
            </select>
          </label>
          <label>Environment <input bind:value={cred.env} placeholder="(optional)" /></label>
          <label>Value <input type="password" bind:value={cred.value} placeholder="secret value" /></label>
        </div>
      {:else if step === 4}
        <h3>Ready to Go!</h3>
        <p class="hint">Your settings will be saved. You can adjust everything in Settings at any time.</p>
        <div class="summary">
          <div class="sum-row"><span class="sum-key">AI:</span> {llm.provider} / {llm.model}</div>
          <div class="sum-row"><span class="sum-key">Proxy:</span> {proxy.url || '(none)'}</div>
          <div class="sum-row"><span class="sum-key">Auth:</span> {auth.provider}</div>
          {#if cred.name}<div class="sum-row"><span class="sum-key">Credential:</span> {cred.name} ({cred.type})</div>{/if}
        </div>
      {/if}
    </div>

    <div class="wizard-footer">
      <button class="btn-ghost" on:click={skip}>Skip Setup</button>
      <div class="nav-buttons">
        {#if step > 0}
          <button class="btn-secondary" on:click={prev}>Back</button>
        {/if}
        {#if step < steps.length - 1}
          <button class="btn-primary" on:click={next}>Next</button>
        {:else}
          <button class="btn-primary" on:click={finish}>Complete Setup</button>
        {/if}
      </div>
    </div>
  </div>
</div>

<style>
  .wizard-overlay {
    position: fixed; inset: 0; background: rgba(0,0,0,0.7);
    display: flex; align-items: center; justify-content: center; z-index: 100;
  }
  .wizard {
    background: #0f172a; border: 1px solid #334155; border-radius: 12px;
    width: 640px; max-height: 90vh; display: flex; flex-direction: column;
    box-shadow: 0 20px 60px rgba(0,0,0,0.5);
  }
  .wizard-header { padding: 24px 28px 0; }
  .wizard-header h2 { margin: 0; font-size: 22px; color: #f1f5f9; }
  .wizard-header p { margin: 6px 0 0; font-size: 14px; color: #64748b; }
  .stepper {
    display: flex; align-items: center; justify-content: center;
    padding: 20px 28px 0; gap: 0;
  }
  .step-dot {
    width: 28px; height: 28px; border-radius: 50%; display: flex; align-items: center;
    justify-content: center; font-size: 12px; font-weight: 600;
    background: #1e293b; color: #64748b; border: 2px solid #334155;
    flex-shrink: 0;
  }
  .step-dot.active { background: #2563eb; color: white; border-color: #2563eb; }
  .step-dot.done { background: #14532d; color: #4ade80; border-color: #22c55e; }
  .step-line { flex: 1; height: 2px; background: #334155; margin: 0 4px; }
  .step-line.done { background: #22c55e; }
  .step-labels {
    display: flex; justify-content: space-between; padding: 6px 20px 0; 
  }
  .step-label { font-size: 10px; color: #475569; text-align: center; flex: 1; }
  .step-label.active { color: #60a5fa; }
  .error-bar { margin: 12px 28px 0; padding: 10px; background: #7f1d1d; color: #fca5a5; font-size: 13px; border-radius: 6px; }
  .wizard-body { padding: 20px 28px; flex: 1; overflow-y: auto; }
  .wizard-body h3 { margin: 0 0 4px; font-size: 16px; color: #f1f5f9; }
  .hint { font-size: 13px; color: #64748b; margin: 0 0 16px; }
  .form-grid { display: grid; grid-template-columns: 1fr 1fr; gap: 14px; }
  .form-grid label { display: flex; flex-direction: column; gap: 4px; font-size: 12px; color: #94a3b8; }
  input, select {
    background: #1e293b; border: 1px solid #334155; border-radius: 6px;
    padding: 8px 12px; color: #e2e8f0; font-size: 13px;
  }
  input:focus, select:focus { outline: none; border-color: #3b82f6; }
  .toggle-label {
    display: flex; align-items: center; gap: 8px; font-size: 13px; color: #94a3b8; cursor: pointer;
  }
  .toggle-label input { width: 16px; height: 16px; accent-color: #3b82f6; }
  .summary { display: flex; flex-direction: column; gap: 8px; margin-top: 8px; }
  .sum-row { font-size: 14px; color: #e2e8f0; padding: 8px 12px; background: #1e293b; border-radius: 6px; }
  .sum-key { color: #64748b; margin-right: 8px; }
  .wizard-footer {
    display: flex; justify-content: space-between; align-items: center;
    padding: 16px 28px; border-top: 1px solid #1e293b;
  }
  .nav-buttons { display: flex; gap: 10px; }
  .btn-primary {
    background: #2563eb; color: white; border: none; border-radius: 6px;
    padding: 10px 20px; font-size: 14px; cursor: pointer; font-weight: 600;
  }
  .btn-primary:hover { background: #1d4ed8; }
  .btn-secondary {
    background: #334155; color: #e2e8f0; border: none; border-radius: 6px;
    padding: 10px 16px; font-size: 14px; cursor: pointer;
  }
  .btn-secondary:hover { background: #475569; }
  .btn-ghost {
    background: transparent; color: #64748b; border: none; font-size: 13px;
    cursor: pointer; padding: 8px 12px;
  }
  .btn-ghost:hover { color: #94a3b8; }
</style>
