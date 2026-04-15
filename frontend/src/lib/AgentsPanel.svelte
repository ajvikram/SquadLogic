<script lang="ts">
  import { onMount, onDestroy } from 'svelte';
  import { EventsOn, EventsOff } from '../../wailsjs/runtime/runtime';
  import { ListAgents, GetAgentStatuses } from '../../wailsjs/go/main/App';
  import type { AgentInfo } from '../types';

  let agents: AgentInfo[] = [];
  let statuses: Record<string, string> = {};

  const STATUS_BADGES: Record<string, { color: string; bg: string }> = {
    idle: { color: '#94a3b8', bg: '#1e293b' },
    running: { color: '#60a5fa', bg: '#1e3a5f' },
    success: { color: '#4ade80', bg: '#14532d' },
    failed: { color: '#f87171', bg: '#7f1d1d' },
    waiting: { color: '#fbbf24', bg: '#78350f' },
  };

  async function refresh() {
    try {
      const [a, s] = await Promise.all([ListAgents(), GetAgentStatuses()]);
      agents = (a as AgentInfo[]) || [];
      statuses = s || {};
    } catch (e) {
      console.error('Agent refresh error:', e);
    }
  }

  onMount(() => {
    refresh();
    EventsOn('squad:event', (ev: any) => {
      if (ev?.type?.startsWith('agent.')) refresh();
    });
  });

  onDestroy(() => {
    EventsOff('squad:event');
  });
</script>

<div class="panel">
  <div class="panel-header">
    <h2>Agents</h2>
    <span class="count">{agents.length} registered</span>
  </div>
  <div class="agent-grid">
    {#each agents as agent}
      {@const status = statuses[agent.name] || agent.status || 'idle'}
      {@const badge = STATUS_BADGES[status] || STATUS_BADGES.idle}
      <div class="agent-card">
        <div class="agent-top">
          <span class="agent-name">{agent.name}</span>
          <span class="status-badge" style="color:{badge.color};background:{badge.bg}">
            {status}
          </span>
        </div>
        <p class="agent-desc">{agent.description}</p>
        {#if agent.capabilities && agent.capabilities.length > 0}
          <div class="caps">
            {#each agent.capabilities as cap}
              <span class="cap-tag">{cap}</span>
            {/each}
          </div>
        {/if}
      </div>
    {/each}
    {#if agents.length === 0}
      <p class="empty">No agents registered.</p>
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
  .count { font-size: 13px; color: #64748b; }
  .agent-grid {
    flex: 1; overflow-y: auto; padding: 16px;
    display: grid; grid-template-columns: repeat(auto-fill, minmax(320px, 1fr));
    gap: 12px; align-content: start;
  }
  .agent-card {
    background: #1e293b; border-radius: 8px; padding: 16px;
    border: 1px solid #334155;
  }
  .agent-top { display: flex; justify-content: space-between; align-items: center; margin-bottom: 8px; }
  .agent-name { font-size: 15px; font-weight: 600; color: #e2e8f0; }
  .status-badge {
    font-size: 11px; padding: 2px 8px; border-radius: 10px;
    text-transform: uppercase; font-weight: 600; letter-spacing: 0.5px;
  }
  .agent-desc { font-size: 13px; color: #94a3b8; margin: 0 0 10px; line-height: 1.5; }
  .caps { display: flex; flex-wrap: wrap; gap: 6px; }
  .cap-tag {
    font-size: 11px; padding: 2px 8px; border-radius: 4px;
    background: #0f172a; color: #64748b; border: 1px solid #334155;
  }
  .empty { color: #64748b; text-align: center; padding: 40px; }
</style>
