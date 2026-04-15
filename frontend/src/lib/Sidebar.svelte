<script lang="ts">
  import { createEventDispatcher, onMount } from 'svelte';
  import type { ViewName } from '../types';
  import { GetConfig, UpdateConfig, GetAppVersion } from '../../wailsjs/go/main/App';

  export let active: ViewName = 'dashboard';
  export let collapsed: boolean = false;

  const dispatch = createEventDispatcher<{ navigate: ViewName; persona: string; collapse: boolean }>();

  function toggleCollapse() {
    collapsed = !collapsed;
    dispatch('collapse', collapsed);
  }

  type NavItem = { id: ViewName; label: string; icon: string };
  type NavGroup = { label: string; items: NavItem[]; expanded: boolean };

  type Persona = 'all' | 'developer' | 'tester' | 'scrummaster' | 'devops' | 'techlead' | 'productowner';

  const personaLabels: Record<Persona, string> = {
    all:          'All Capabilities',
    developer:    'Developer',
    tester:       'Tester / QA',
    scrummaster:  'Scrum Master',
    devops:       'DevOps / SRE',
    techlead:     'Tech Lead',
    productowner: 'Product Owner',
  };

  const personaIcons: Record<Persona, string> = {
    all:          '◈',
    developer:    '⌨',
    tester:       '⚑',
    scrummaster:  '⊞',
    devops:       '⚙',
    techlead:     '★',
    productowner: '◎',
  };

  // Views each persona can access (Configure group always visible for all).
  const personaViews: Record<Persona, Set<ViewName>> = {
    all:          new Set<ViewName>(['dashboard','chat','flow','mindmap','agents','investigations','workflows','workspaces','discovery','dataexplorer','primpact','kubernetes','logs','sprint','cicd','testmanager','testsuites','incidents','metrics','credentials','skills','settings','guide']),
    developer:    new Set<ViewName>(['dashboard','chat','flow','mindmap','agents','investigations','workflows','workspaces','discovery','dataexplorer','primpact','kubernetes','logs','cicd','testmanager','testsuites','metrics','credentials','skills','settings','guide']),
    tester:       new Set<ViewName>(['dashboard','chat','flow','investigations','workflows','workspaces','discovery','dataexplorer','primpact','kubernetes','logs','testmanager','testsuites','metrics','credentials','skills','settings','guide']),
    scrummaster:  new Set<ViewName>(['dashboard','chat','flow','mindmap','workflows','workspaces','discovery','sprint','testmanager','incidents','metrics','credentials','skills','settings','guide']),
    devops:       new Set<ViewName>(['dashboard','chat','flow','mindmap','agents','investigations','workflows','workspaces','discovery','dataexplorer','primpact','kubernetes','logs','cicd','incidents','metrics','credentials','skills','settings','guide']),
    techlead:     new Set<ViewName>(['dashboard','chat','flow','mindmap','agents','investigations','workflows','workspaces','discovery','dataexplorer','primpact','kubernetes','logs','sprint','cicd','testmanager','testsuites','incidents','metrics','credentials','skills','settings','guide']),
    productowner: new Set<ViewName>(['dashboard','chat','mindmap','workflows','workspaces','discovery','sprint','incidents','metrics','credentials','skills','settings','guide']),
  };

  let selectedPersona: Persona = 'all';
  let appVersion = '';

  const allGroups: NavGroup[] = [
    {
      label: 'Main',
      expanded: true,
      items: [
        { id: 'dashboard', label: 'Dashboard', icon: '◉' },
        { id: 'chat', label: 'Chat', icon: '◆' },
      ],
    },
    {
      label: 'Visualize',
      expanded: true,
      items: [
        { id: 'flow', label: 'Flow Graph', icon: '⟁' },
        { id: 'mindmap', label: 'Mind Map', icon: '⊛' },
      ],
    },
    {
      label: 'Automation',
      expanded: true,
      items: [
        { id: 'agents', label: 'Agents', icon: '⊡' },
        { id: 'investigations', label: 'Investigations', icon: '⊞' },
        { id: 'workflows', label: 'Workflows', icon: '⟐' },
        { id: 'workspaces', label: 'Workspaces', icon: '📁' },
      ],
    },
    {
      label: 'Discover',
      expanded: true,
      items: [
        { id: 'discovery', label: 'Discovery', icon: '⊜' },
        { id: 'dataexplorer', label: 'Data Explorer', icon: '⊞' },
        { id: 'primpact', label: 'PR Impact', icon: '⊛' },
        { id: 'kubernetes', label: 'Kubernetes', icon: '☸' },
        { id: 'logs', label: 'K8s Logs', icon: '⊟' },
      ],
    },
    {
      label: 'Operate',
      expanded: true,
      items: [
        { id: 'sprint', label: 'Sprint Board', icon: '⊞' },
        { id: 'cicd', label: 'CI/CD Pipelines', icon: '⟳' },
        { id: 'testmanager', label: 'Test Cases', icon: '⚑' },
        { id: 'testsuites', label: 'Test Suites', icon: '⧉' },
        { id: 'incidents', label: 'Incidents', icon: '⚠' },
        { id: 'metrics', label: 'Team Metrics', icon: '◈' },
      ],
    },
    {
      label: 'Configure',
      expanded: true,
      items: [
        { id: 'credentials', label: 'Credentials', icon: '⊘' },
        { id: 'skills', label: 'Skills', icon: '⊕' },
        { id: 'settings', label: 'Settings', icon: '⊙' },
        { id: 'guide', label: 'User Guide', icon: '?' },
      ],
    },
  ];

  // Filtered groups based on selected persona
  let groups: NavGroup[] = allGroups;
  $: {
    const allowed = personaViews[selectedPersona];
    groups = allGroups
      .map(g => ({
        ...g,
        items: g.items.filter(item => allowed.has(item.id)),
      }))
      .filter(g => g.items.length > 0);
  }

  onMount(async () => {
    try {
      const cfg = await GetConfig();
      if (cfg && cfg.persona && cfg.persona in personaLabels) {
        selectedPersona = cfg.persona as Persona;
        dispatch('persona', selectedPersona);
      }
    } catch (_) {}
    try {
      const v = await GetAppVersion();
      if (v?.version) appVersion = `v${v.version}`;
    } catch (_) {}
  });

  async function setPersona(p: Persona) {
    selectedPersona = p;
    dispatch('persona', p);
    // If current active view is not allowed in new persona, navigate to dashboard
    if (!personaViews[p].has(active)) {
      go('dashboard');
    }
    try { await UpdateConfig({ persona: p }); } catch (_) {}
  }

  function go(id: ViewName) {
    active = id;
    dispatch('navigate', id);
  }

  function toggle(index: number) {
    groups[index].expanded = !groups[index].expanded;
  }

  // Auto-expand group containing active item
  $: {
    for (let i = 0; i < groups.length; i++) {
      if (groups[i].items.some(item => item.id === active)) {
        groups[i].expanded = true;
      }
    }
  }
</script>

<aside class="sidebar" class:sidebar-collapsed={collapsed}>
  <div class="brand">
    <span class="brand-icon">◈</span>
    {#if !collapsed}<span class="brand-text">SquadLogic</span>{/if}
  </div>
  <button class="collapse-toggle" on:click={toggleCollapse} title={collapsed ? 'Expand sidebar' : 'Collapse sidebar'}>
    <span class="collapse-chevron" class:flipped={collapsed}>‹</span>
  </button>
  <nav>
    {#each groups as group, gi}
      <div class="nav-group">
        {#if !collapsed}
          <button class="group-header" on:click={() => toggle(gi)}>
            <span class="chevron" class:collapsed={!group.expanded}>›</span>
            <span class="group-label">{group.label}</span>
          </button>
          {#if group.expanded}
            <div class="group-items">
              {#each group.items as item}
                <button
                  class="nav-item"
                  class:active={active === item.id}
                  on:click={() => go(item.id)}
                >
                  <span class="nav-icon">{item.icon}</span>
                  <span class="nav-label">{item.label}</span>
                </button>
              {/each}
            </div>
          {/if}
        {:else}
          {#each group.items as item}
            <button
              class="nav-item-mini"
              class:active={active === item.id}
              on:click={() => go(item.id)}
              title={item.label}
            >
              <span class="nav-icon">{item.icon}</span>
            </button>
          {/each}
        {/if}
      </div>
    {/each}
  </nav>
  {#if !collapsed}
    <div class="sidebar-footer">
      <div class="persona-selector">
        <span class="persona-label">Persona</span>
        <div class="persona-dropdown">
          <select bind:value={selectedPersona} on:change={() => setPersona(selectedPersona)}>
            {#each Object.entries(personaLabels) as [key, label]}
              <option value={key}>{personaIcons[key]}  {label}</option>
            {/each}
          </select>
        </div>
      </div>
      <span class="version">{appVersion || 'v0.9.1'}</span>
    </div>
  {:else}
    <div class="sidebar-footer-mini">
      <span class="persona-icon-mini" title={personaLabels[selectedPersona]}>{personaIcons[selectedPersona]}</span>
    </div>
  {/if}
</aside>

<style>
  .sidebar {
    width: 100%;
    min-width: 0;
    background: #0f172a;
    border-right: 1px solid #1e293b;
    display: flex;
    flex-direction: column;
    height: 100%;
    overflow: hidden;
  }
  .brand {
    display: flex;
    align-items: center;
    gap: 10px;
    padding: 20px 18px;
    border-bottom: 1px solid #1e293b;
  }
  .sidebar-collapsed .brand {
    justify-content: center;
    padding: 20px 0;
  }
  .brand-icon {
    font-size: 22px;
    color: #3b82f6;
  }
  .brand-text {
    font-size: 18px;
    font-weight: 700;
    color: #f1f5f9;
    letter-spacing: -0.3px;
  }
  .collapse-toggle {
    background: none;
    border: none;
    border-bottom: 1px solid #1e293b;
    color: #64748b;
    cursor: pointer;
    padding: 5px 0;
    font-size: 14px;
    display: flex;
    align-items: center;
    justify-content: center;
    transition: color 0.15s;
  }
  .collapse-toggle:hover {
    color: #e2e8f0;
    background: #1e293b33;
  }
  .collapse-chevron {
    display: inline-block;
    transition: transform 0.2s;
    font-size: 16px;
    font-weight: 700;
  }
  .collapse-chevron.flipped {
    transform: rotate(180deg);
  }
  nav {
    flex: 1;
    padding: 8px 8px;
    display: flex;
    flex-direction: column;
    gap: 2px;
    overflow-y: auto;
  }
  .sidebar-collapsed nav {
    padding: 8px 0;
    align-items: center;
  }
  .nav-group {
    display: flex;
    flex-direction: column;
  }
  .group-header {
    display: flex;
    align-items: center;
    gap: 6px;
    padding: 6px 10px;
    border: none;
    background: transparent;
    color: #64748b;
    font-size: 11px;
    font-weight: 600;
    text-transform: uppercase;
    letter-spacing: 0.6px;
    cursor: pointer;
    transition: color 0.15s;
    text-align: left;
    margin-top: 4px;
  }
  .group-header:first-child {
    margin-top: 0;
  }
  .group-header:hover {
    color: #94a3b8;
  }
  .chevron {
    font-size: 14px;
    font-weight: 700;
    transition: transform 0.15s ease;
    transform: rotate(90deg);
    width: 12px;
    text-align: center;
  }
  .chevron.collapsed {
    transform: rotate(0deg);
  }
  .group-items {
    display: flex;
    flex-direction: column;
    gap: 1px;
  }
  .nav-item {
    display: flex;
    align-items: center;
    gap: 10px;
    padding: 8px 12px 8px 28px;
    border: none;
    border-radius: 6px;
    background: transparent;
    color: #94a3b8;
    font-size: 13.5px;
    cursor: pointer;
    transition: all 0.15s;
    text-align: left;
  }
  .nav-item:hover {
    background: #1e293b;
    color: #e2e8f0;
  }
  .nav-item.active {
    background: #1e3a5f;
    color: #60a5fa;
  }
  .nav-icon {
    font-size: 15px;
    width: 20px;
    text-align: center;
  }
  .nav-item-mini {
    display: flex;
    align-items: center;
    justify-content: center;
    width: 100%;
    padding: 7px 0;
    border: none;
    background: transparent;
    color: #94a3b8;
    font-size: 15px;
    cursor: pointer;
    transition: all 0.12s;
    border-left: 2px solid transparent;
  }
  .nav-item-mini:hover {
    background: #1e293b;
    color: #e2e8f0;
  }
  .nav-item-mini.active {
    background: #1e3a5f44;
    color: #60a5fa;
    border-left-color: #3b82f6;
  }
  .sidebar-footer {
    padding: 12px 18px;
    border-top: 1px solid #1e293b;
    display: flex;
    flex-direction: column;
    gap: 8px;
  }
  .sidebar-footer-mini {
    padding: 10px 0;
    border-top: 1px solid #1e293b;
    display: flex;
    align-items: center;
    justify-content: center;
  }
  .persona-icon-mini {
    font-size: 16px;
    color: #64748b;
  }
  .persona-selector {
    display: flex;
    flex-direction: column;
    gap: 4px;
  }
  .persona-label {
    font-size: 10px;
    font-weight: 600;
    text-transform: uppercase;
    letter-spacing: 0.5px;
    color: #64748b;
  }
  .persona-dropdown select {
    width: 100%;
    background: #1e293b;
    border: 1px solid #334155;
    border-radius: 6px;
    color: #e2e8f0;
    font-size: 12px;
    padding: 6px 8px;
    cursor: pointer;
    outline: none;
    transition: border-color 0.15s;
  }
  .persona-dropdown select:hover {
    border-color: #3b82f6;
  }
  .persona-dropdown select:focus {
    border-color: #3b82f6;
    box-shadow: 0 0 0 2px rgba(59, 130, 246, 0.15);
  }
  .version {
    font-size: 11px;
    color: #475569;
  }
</style>
