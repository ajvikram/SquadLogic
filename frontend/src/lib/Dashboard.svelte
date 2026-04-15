<script lang="ts">
  import { onMount, onDestroy } from 'svelte';
  import { EventsOn, EventsOff } from '../../wailsjs/runtime/runtime';
  import { GetAgentStatuses, ListInvestigations, GetEvents } from '../../wailsjs/go/main/App';
  import type { SquadEvent } from '../types';

  let agentStatuses: Record<string, string> = {};
  let invCount = 0;
  let runningCount = 0;
  let recentEvents: SquadEvent[] = [];

  const STATUS_COLORS: Record<string, string> = {
    idle: '#64748b',
    running: '#3b82f6',
    success: '#22c55e',
    failed: '#ef4444',
    waiting: '#f59e0b',
  };

  async function refresh() {
    try {
      const [st, inv, ev] = await Promise.all([
        GetAgentStatuses(),
        ListInvestigations(),
        GetEvents('', 100),
      ]);
      agentStatuses = st || {};
      const invList = inv || [];
      invCount = invList.length;
      runningCount = invList.filter((i: any) => i.status === 'running').length;
      recentEvents = (ev || []).slice(-30).reverse();
    } catch (e) {
      console.error('Dashboard refresh error:', e);
    }
  }

  onMount(() => {
    refresh();
    EventsOn('squad:event', () => refresh());
  });
  onDestroy(() => { EventsOff('squad:event'); });
</script>

<div class="dashboard">
  <div class="stats">
    <div class="stat-card">
      <span class="stat-val">{Object.keys(agentStatuses).length}</span>
      <span class="stat-label">Agents</span>
    </div>
    <div class="stat-card">
      <span class="stat-val">{invCount}</span>
      <span class="stat-label">Investigations</span>
    </div>
    <div class="stat-card accent">
      <span class="stat-val">{runningCount}</span>
      <span class="stat-label">Running</span>
    </div>
  </div>

  <div class="section">
    <h3>Agent Status</h3>
    <div class="agent-row-list">
      {#each Object.entries(agentStatuses) as [name, status]}
        <div class="agent-row">
          <span class="dot" style="background:{STATUS_COLORS[status] || '#64748b'}"></span>
          <span class="agent-label">{name}</span>
          <span class="agent-status" style="color:{STATUS_COLORS[status] || '#64748b'}">{status}</span>
        </div>
      {/each}
      {#if Object.keys(agentStatuses).length === 0}
        <p class="empty">Waiting for agents...</p>
      {/if}
    </div>
  </div>

  <div class="section events-section">
    <h3>Recent Events</h3>
    <div class="event-list">
      {#each recentEvents as ev}
        <div class="event-row">
          <span class="ev-type">{ev.type}</span>
          <span class="ev-source">{ev.source}</span>
          <span class="ev-time">{new Date(ev.timestamp).toLocaleTimeString()}</span>
        </div>
      {/each}
      {#if recentEvents.length === 0}
        <p class="empty">No events yet.</p>
      {/if}
    </div>
  </div>
</div>

<style>
  .dashboard { height: 100%; overflow-y: scroll; padding: 20px; display: flex; flex-direction: column; gap: 20px; }
  .stats { display: flex; gap: 16px; }
  .stat-card {
    flex: 1; background: #1e293b; border-radius: 8px; padding: 20px;
    text-align: center; border: 1px solid #334155;
  }
  .stat-card.accent { border-color: #2563eb; }
  .stat-val { display: block; font-size: 32px; font-weight: 700; color: #f1f5f9; }
  .stat-label { display: block; font-size: 13px; color: #64748b; margin-top: 4px; }
  .section h3 { font-size: 15px; color: #94a3b8; margin: 0 0 12px; }
  .agent-row-list { display: flex; flex-direction: column; gap: 4px; }
  .agent-row {
    display: flex; align-items: center; gap: 10px;
    padding: 8px 12px; background: #1e293b; border-radius: 6px;
  }
  .dot { width: 8px; height: 8px; border-radius: 50%; flex-shrink: 0; }
  .agent-label { flex: 1; font-size: 13px; color: #e2e8f0; }
  .agent-status { font-size: 12px; text-transform: capitalize; }
  .events-section { flex: 1; min-height: 0; display: flex; flex-direction: column; }
  .event-list { flex: 1; overflow-y: auto; display: flex; flex-direction: column; gap: 2px; }
  .event-row {
    display: flex; gap: 12px; padding: 6px 12px; background: #1e293b;
    border-radius: 4px; font-size: 12px;
  }
  .ev-type { color: #60a5fa; font-weight: 600; min-width: 160px; }
  .ev-source { color: #94a3b8; flex: 1; }
  .ev-time { color: #475569; white-space: nowrap; }
  .empty { color: #475569; font-size: 13px; text-align: center; padding: 20px; }
</style>
