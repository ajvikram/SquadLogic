<script lang="ts">
  import { onMount } from 'svelte';
  import { ListCredentials, AddCredential, DeleteCredential } from '../../wailsjs/go/main/App';
  import type { Credential } from '../types';

  let credentials: Credential[] = [];
  let showForm = false;
  let form = { name: '', type: 'api_key', value: '', environment: '', description: '' };
  let error = '';

  async function refresh() {
    try {
      credentials = (await ListCredentials()) || [];
    } catch (e) {
      console.error('Credential list error:', e);
    }
  }

  async function handleAdd() {
    error = '';
    if (!form.name.trim() || !form.value.trim()) {
      error = 'Name and value are required.';
      return;
    }
    try {
      await AddCredential(form.name, form.type, form.environment, form.description, form.value);
      form = { name: '', type: 'api_key', value: '', environment: '', description: '' };
      showForm = false;
      await refresh();
    } catch (e: any) {
      error = e?.message || String(e);
    }
  }

  async function handleDelete(name: string) {
    try {
      await DeleteCredential(name);
      await refresh();
    } catch (e: any) {
      error = e?.message || String(e);
    }
  }

  onMount(refresh);
</script>

<div class="panel">
  <div class="panel-header">
    <h2>Credentials</h2>
    <button class="btn-primary" on:click={() => (showForm = !showForm)}>
      {showForm ? 'Cancel' : '+ Add'}
    </button>
  </div>

  {#if error}
    <div class="error-bar">{error}</div>
  {/if}

  {#if showForm}
    <form class="cred-form" on:submit|preventDefault={handleAdd}>
      <div class="form-row">
        <label>
          Name
          <input bind:value={form.name} placeholder="my-api-key" />
        </label>
        <label>
          Type
          <select bind:value={form.type}>
            <option value="api_key">API Key</option>
            <option value="token">Token / PAT</option>
            <option value="username_password">Username &amp; Password</option>
            <option value="connection_string">Connection String</option>
            <option value="kubeconfig">Kubeconfig</option>
            <option value="certificate">Certificate</option>
          </select>
        </label>
      </div>
      <div class="form-row">
        <label>
          Value
          <input type="password" bind:value={form.value} placeholder="••••••••" />
        </label>
        <label>
          Environment
          <input bind:value={form.environment} placeholder="(optional)" />
        </label>
      </div>
      <label class="full-width">
        Description
        <input bind:value={form.description} placeholder="(optional)" />
      </label>
      <button type="submit" class="btn-primary">Save Credential</button>
    </form>
  {/if}

  <div class="cred-list">
    {#each credentials as cred}
      <div class="cred-card">
        <div class="cred-top">
          <span class="cred-name">{cred.name}</span>
          <span class="cred-type">{cred.type}</span>
        </div>
        {#if cred.description}
          <p class="cred-desc">{cred.description}</p>
        {/if}
        <div class="cred-meta">
          {#if cred.environment}
            <span class="meta-tag">{cred.environment}</span>
          {/if}
          <button class="btn-danger" on:click={() => handleDelete(cred.name)}>Delete</button>
        </div>
      </div>
    {/each}
    {#if credentials.length === 0 && !showForm}
      <p class="empty">No credentials stored. Click + Add to create one.</p>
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
  .cred-form {
    padding: 16px 20px; background: #1e293b;
    border-bottom: 1px solid #334155; display: flex; flex-direction: column; gap: 12px;
  }
  .form-row { display: flex; gap: 12px; }
  .form-row label, .full-width { flex: 1; display: flex; flex-direction: column; gap: 4px; font-size: 12px; color: #94a3b8; }
  input, select {
    background: #0f172a; border: 1px solid #334155; border-radius: 6px;
    padding: 8px 12px; color: #e2e8f0; font-size: 13px;
  }
  input:focus, select:focus { outline: none; border-color: #3b82f6; }
  .btn-primary {
    background: #2563eb; color: white; border: none; border-radius: 6px;
    padding: 8px 16px; font-size: 13px; cursor: pointer; font-weight: 600;
    align-self: flex-start;
  }
  .btn-primary:hover { background: #1d4ed8; }
  .btn-danger {
    background: transparent; color: #f87171; border: 1px solid #7f1d1d;
    border-radius: 4px; padding: 4px 10px; font-size: 11px; cursor: pointer;
  }
  .btn-danger:hover { background: #7f1d1d; }
  .cred-list { flex: 1; overflow-y: auto; padding: 16px; display: flex; flex-direction: column; gap: 8px; }
  .cred-card {
    background: #1e293b; border-radius: 8px; padding: 14px;
    border: 1px solid #334155;
  }
  .cred-top { display: flex; justify-content: space-between; align-items: center; margin-bottom: 6px; }
  .cred-name { font-size: 14px; font-weight: 600; color: #e2e8f0; }
  .cred-type {
    font-size: 11px; color: #94a3b8; background: #0f172a;
    padding: 2px 8px; border-radius: 4px; border: 1px solid #334155;
  }
  .cred-desc { font-size: 13px; color: #94a3b8; margin: 0 0 8px; }
  .cred-meta { display: flex; justify-content: space-between; align-items: center; }
  .meta-tag {
    font-size: 11px; padding: 2px 8px; border-radius: 4px;
    background: #1e3a5f; color: #60a5fa;
  }
  .empty { color: #64748b; text-align: center; padding: 40px; }
</style>
