<script lang="ts">
  import { onMount } from 'svelte';
  import * as d3 from 'd3';
  import { GetDiscoverySnapshot, ListWorkflowRuns, GetWorkflowRun, GetTestCaseMindMap, DiscoverDatabaseSchemas, DiscoverDatabaseTables } from '../../wailsjs/go/main/App';
  import type { TestCase } from '../types';

  let workflowContainer: HTMLDivElement;
  let integrationContainer: HTMLDivElement;
  let activeTab: 'workflow' | 'integration' = 'workflow';

  // ── State ──
  let workflowRuns: any[] = [];
  let runDetail: any = null;
  let testCaseTree: TestCase | null = null;
  let workflowLoading = false;
  let workflowError = '';

  let snapshot: any = null;
  let integrationLoading = false;
  let integrationError = '';

  // ── Filters (integration tab) ──
  let filters: Record<string, boolean> = { jira: true, confluence: true, github: true, database: true, kubernetes: true };

  // ── Colors ──
  const STATUS_COLORS: Record<string, string> = {
    passed: '#22c55e', completed: '#22c55e', success: '#22c55e',
    running: '#3b82f6', 'in-progress': '#3b82f6', active: '#3b82f6',
    failed: '#ef4444', error: '#ef4444',
    pending: '#f59e0b', queued: '#f59e0b',
    cancelled: '#6b7280', unknown: '#64748b',
  };

  const INTEGRATION_COLORS: Record<string, string> = {
    root: '#f1f5f9',
    jira: '#2684ff', confluence: '#1868db', github: '#8b5cf6',
    database: '#f59e0b', kubernetes: '#326ce5',
    project: '#3b82f6', space: '#06b6d4', repo: '#a78bfa',
    connection: '#fbbf24', schema: '#e8a317', namespace: '#60a5fa',
    table: '#fb923c', column: '#fdba74', deployment: '#34d399',
    service: '#f472b6', pod: '#a3e635',
  };

  const WORKFLOW_COLORS: Record<string, string> = {
    root: '#f1f5f9', workflow: '#8b5cf6', step: '#3b82f6',
    agent: '#06b6d4', result: '#22c55e', error: '#ef4444',
    test_category: '#f59e0b', test_case: '#06b6d4',
    auth: '#8b5cf6', api: '#3b82f6', ui: '#06b6d4',
    infrastructure: '#f59e0b', security: '#ef4444', e2e: '#22c55e',
  };

  // ── Tree node with collapse support ──
  interface TreeNode {
    name: string;
    category: string;
    detail?: string;
    badge?: string;
    badgeColor?: string;
    children?: TreeNode[];
    _children?: TreeNode[];  // collapsed children
    _lazyKey?: string;       // key for lazy loading (e.g. "db:connName:schema")
    _loading?: boolean;
  }

  // ═════════════════════════════════════════
  //  WORKFLOW MIND MAP
  // ═════════════════════════════════════════

  function buildWorkflowTree(runs: any[], detail: any | null, testCase: TestCase | null): TreeNode {
    const root: TreeNode = { name: 'SquadLogic Workflows', category: 'root', children: [] };

    if (runs.length > 0) {
      const runsNode: TreeNode = { name: `Workflow Runs (${runs.length})`, category: 'workflow', children: [] };
      for (const run of runs.slice(0, 20)) {
        const status = run.status || 'unknown';
        const runNode: TreeNode = {
          name: run.workflow_name || run.id?.slice(0, 8),
          category: 'workflow',
          badge: status,
          badgeColor: STATUS_COLORS[status] || '#64748b',
          detail: `${run.current_step ?? '?'}/${run.total_steps ?? '?'} steps`,
          children: [],
        };
        if (detail && detail.id === run.id && detail.step_results) {
          for (const sr of detail.step_results) {
            const stepStatus = sr.status || 'pending';
            const stepNode: TreeNode = {
              name: sr.step_name || sr.step_id, category: 'step',
              badge: stepStatus, badgeColor: STATUS_COLORS[stepStatus] || '#64748b',
              detail: sr.agent ? `Agent: ${sr.agent}` : '', children: [],
            };
            if (sr.error) {
              stepNode.children!.push({ name: `⚠ ${sr.error.slice(0, 80)}`, category: 'error' });
            } else if (sr.data && Object.keys(sr.data).length > 0) {
              for (const [k, v] of Object.entries(sr.data).slice(0, 5)) {
                stepNode.children!.push({ name: `${k}: ${typeof v === 'string' ? v.slice(0, 60) : JSON.stringify(v).slice(0, 60)}`, category: 'result' });
              }
            }
            // Start collapsed if >3 children
            if ((stepNode.children?.length || 0) > 3) {
              stepNode._children = stepNode.children;
              stepNode.children = undefined;
            }
            runNode.children!.push(stepNode);
          }
        }
        // Collapse runs by default if many
        if (runs.length > 5 && !detail?.id) {
          runNode._children = runNode.children;
          runNode.children = undefined;
        }
        runsNode.children!.push(runNode);
      }
      root.children!.push(runsNode);
    }

    if (testCase) root.children!.push(testCaseToTreeNode(testCase));

    if (root.children!.length === 0) {
      root.children!.push({ name: 'No workflow runs or test cases yet', category: 'root', detail: 'Run a workflow or start an investigation' });
    }
    return root;
  }

  function testCaseToTreeNode(tc: TestCase): TreeNode {
    const node: TreeNode = {
      name: tc.title, category: tc.category || 'test_category',
      badge: tc.status || undefined, badgeColor: tc.status ? (STATUS_COLORS[tc.status] || '#64748b') : undefined,
      detail: tc.description || '', children: [],
    };
    if (tc.steps?.length) {
      for (const s of tc.steps) {
        node.children!.push({ name: s.action, category: 'step', detail: `Expected: ${s.expected}`, badge: s.status || undefined, badgeColor: s.status ? (STATUS_COLORS[s.status] || '#64748b') : undefined });
      }
    }
    if (tc.children?.length) {
      for (const child of tc.children) node.children!.push(testCaseToTreeNode(child));
    }
    // Auto-collapse large branches
    if ((node.children?.length || 0) > 8) {
      node._children = node.children;
      node.children = undefined;
    }
    return node;
  }

  // ═════════════════════════════════════════
  //  INTEGRATION DISCOVERY MIND MAP
  // ═════════════════════════════════════════

  function buildIntegrationTree(snap: any): TreeNode {
    const root: TreeNode = { name: 'Integration Resources', category: 'root', children: [] };

    // ── Jira ──
    if (filters.jira && snap?.jira?.projects?.length > 0) {
      const totalOpen = snap.jira.projects.reduce((s: number, p: any) => s + (p.open_count || 0), 0);
      const jiraNode: TreeNode = {
        name: `Jira (${snap.jira.projects.length} project${snap.jira.projects.length > 1 ? 's' : ''})`,
        category: 'jira', badge: totalOpen > 0 ? `${totalOpen} open total` : undefined,
        badgeColor: totalOpen > 0 ? '#f59e0b' : undefined, children: [],
      };
      for (const proj of snap.jira.projects) {
        const pNode: TreeNode = {
          name: `${proj.key} — ${proj.name}`, category: 'project',
          badge: `${proj.open_count ?? 0} open`, badgeColor: (proj.open_count || 0) > 0 ? '#f59e0b' : '#22c55e',
          _children: [],
        };
        // Issue types as individual children
        if (proj.issue_types?.length > 0) {
          const typesNode: TreeNode = { name: `Issue Types (${proj.issue_types.length})`, category: 'project', _children: [] };
          for (const t of proj.issue_types) typesNode._children!.push({ name: `🏷️ ${t}`, category: 'project' });
          pNode._children!.push(typesNode);
        }
        // Statuses as individual children
        if (proj.statuses?.length > 0) {
          const statusNode: TreeNode = { name: `Statuses (${proj.statuses.length})`, category: 'project', _children: [] };
          for (const s of proj.statuses) statusNode._children!.push({ name: `📊 ${s}`, category: 'project' });
          pNode._children!.push(statusNode);
        }
        jiraNode.children!.push(pNode);
      }
      root.children!.push(jiraNode);
    }

    // ── Confluence ──
    if (filters.confluence && snap?.confluence?.spaces?.length > 0) {
      const totalPages = snap.confluence.spaces.reduce((s: number, sp: any) => s + (sp.page_count || 0), 0);
      const confNode: TreeNode = {
        name: `Confluence (${snap.confluence.spaces.length} space${snap.confluence.spaces.length > 1 ? 's' : ''})`,
        category: 'confluence', badge: `${totalPages} pages total`, badgeColor: '#06b6d4', children: [],
      };
      for (const sp of snap.confluence.spaces) {
        confNode.children!.push({
          name: `${sp.key} — ${sp.name}`, category: 'space',
          badge: `${sp.page_count ?? 0} pages`, badgeColor: '#06b6d4',
          detail: sp.type ? `Type: ${sp.type}` : '',
        });
      }
      root.children!.push(confNode);
    }

    // ── GitHub ──
    if (filters.github && snap?.github?.repos?.length > 0) {
      const totalIssues = snap.github.repos.reduce((s: number, r: any) => s + (r.open_issues || 0), 0);
      const totalPRs = snap.github.repos.reduce((s: number, r: any) => s + (r.open_pr_count || 0), 0);
      const ghNode: TreeNode = {
        name: `GitHub (${snap.github.repos.length} repo${snap.github.repos.length > 1 ? 's' : ''})`,
        category: 'github', badge: `${totalIssues} issues · ${totalPRs} PRs`, badgeColor: '#a78bfa', children: [],
      };
      for (const repo of snap.github.repos) {
        const rNode: TreeNode = {
          name: repo.full_name || 'repo', category: 'repo',
          badge: repo.language || '', badgeColor: '#a78bfa',
          detail: repo.description || '', _children: [],
        };
        // Branches as expandable group
        if (repo.branches?.length > 0) {
          const brNode: TreeNode = { name: `Branches (${repo.branches.length})`, category: 'repo', _children: [] };
          for (const br of repo.branches) {
            brNode._children!.push({
              name: `${br === repo.default_branch ? '★ ' : ''}${br}`,
              category: 'repo', badge: br === repo.default_branch ? 'default' : undefined, badgeColor: '#22c55e',
            });
          }
          rNode._children!.push(brNode);
        }
        rNode._children!.push({
          name: `Issues: ${repo.open_issues ?? 0} open · PRs: ${repo.open_pr_count ?? 0} open`,
          category: 'repo',
        });
        if (repo.default_branch) {
          rNode._children!.push({ name: `Default: ${repo.default_branch}`, category: 'repo' });
        }
        ghNode.children!.push(rNode);
      }
      root.children!.push(ghNode);
    }

    // ── Database ──
    if (filters.database && snap?.database?.connections?.length > 0) {
      const dbNode: TreeNode = { name: `Database (${snap.database.connections.length} conn.)`, category: 'database', children: [] };
      for (const conn of snap.database.connections) {
        const cNode: TreeNode = { name: `${conn.name} (${conn.driver})`, category: 'connection', children: [] };

        if (conn.schemas?.length > 0) {
          cNode.badge = `${conn.schemas.length} schemas`;
          cNode.badgeColor = '#e8a317';
          for (const schema of conn.schemas) {
            const sNode: TreeNode = {
              name: schema.name, category: 'schema',
              badge: `${schema.table_count ?? 0} tables`, badgeColor: '#e8a317',
            };
            if (schema.tables?.length > 0) {
              sNode._children = [];
              for (const tbl of schema.tables) {
                const tNode: TreeNode = {
                  name: tbl.name, category: 'table',
                  badge: `${(tbl.columns || []).length} cols`, badgeColor: '#fb923c',
                  _children: (tbl.columns || []).map((col: any) => ({
                    name: `${col.is_pk ? '🔑 ' : ''}${col.name} (${col.data_type})${col.nullable === 'YES' ? ' NULL' : ''}`,
                    category: 'column',
                  })),
                };
                sNode._children.push(tNode);
              }
            } else {
              sNode._children = [{ name: '⏳ Click to load tables…', category: 'table', _lazyKey: `db:${conn.name}:${schema.name}` }];
            }
            cNode.children!.push(sNode);
          }
        } else if (conn.tables?.length > 0) {
          cNode.badge = `${conn.tables.length} tables`;
          cNode.badgeColor = '#fbbf24';
          cNode._children = [];
          for (const tbl of conn.tables) {
            const tNode: TreeNode = {
              name: tbl.name, category: 'table',
              badge: `${(tbl.columns || []).length} cols`, badgeColor: '#fb923c',
              _children: (tbl.columns || []).map((col: any) => ({
                name: `${col.is_pk ? '🔑 ' : ''}${col.name} (${col.data_type})${col.nullable === 'YES' ? ' NULL' : ''}`,
                category: 'column',
              })),
            };
            cNode._children.push(tNode);
          }
        } else {
          cNode.badge = 'not discovered';
          cNode.badgeColor = '#64748b';
          cNode._children = [{ name: '⏳ Click to discover schemas…', category: 'schema', _lazyKey: `dbschema:${conn.name}` }];
        }
        dbNode.children!.push(cNode);
      }
      root.children!.push(dbNode);
    }

    // ── Kubernetes ──
    if (filters.kubernetes && snap?.kubernetes?.namespaces?.length > 0) {
      const totalPods = snap.kubernetes.namespaces.reduce((s: number, n: any) => s + (n.pod_count || 0), 0);
      const k8sNode: TreeNode = {
        name: `Kubernetes${snap.kubernetes.context ? ' (' + snap.kubernetes.context + ')' : ''}`,
        category: 'kubernetes', badge: `${totalPods} pods total`, badgeColor: '#60a5fa', children: [],
      };
      for (const ns of snap.kubernetes.namespaces) {
        const nsNode: TreeNode = {
          name: ns.name, category: 'namespace', badge: `${ns.pod_count ?? 0} pods`, badgeColor: '#60a5fa',
          _children: [],
        };
        // Deployments as expandable group
        if (ns.deployments?.length > 0) {
          const depNode: TreeNode = { name: `Deployments (${ns.deployments.length})`, category: 'deployment', _children: [] };
          for (const d of ns.deployments) depNode._children!.push({ name: `🚀 ${d}`, category: 'deployment' });
          nsNode._children!.push(depNode);
        }
        // Services as expandable group
        if (ns.services?.length > 0) {
          const svcNode: TreeNode = { name: `Services (${ns.services.length})`, category: 'service', _children: [] };
          for (const s of ns.services) svcNode._children!.push({ name: `🌐 ${s}`, category: 'service' });
          nsNode._children!.push(svcNode);
        }
        // ConfigMaps as expandable group
        if (ns.configmaps?.length > 0) {
          const cmNode: TreeNode = { name: `ConfigMaps (${ns.configmaps.length})`, category: 'namespace', _children: [] };
          for (const c of ns.configmaps) cmNode._children!.push({ name: `⚙️ ${c}`, category: 'namespace' });
          nsNode._children!.push(cmNode);
        }
        k8sNode.children!.push(nsNode);
      }
      root.children!.push(k8sNode);
    }

    if (root.children!.length === 0) {
      root.children!.push({ name: 'No integrations discovered yet', category: 'root', detail: 'Use Settings → Discover to scan Jira, Git, DB, K8s, Wiki' });
    }
    return root;
  }

  // ═════════════════════════════════════════
  //  D3 COLLAPSIBLE TREE RENDERER
  // ═════════════════════════════════════════

  function resolveColor(category: string): string {
    if (activeTab === 'workflow') return WORKFLOW_COLORS[category] || '#64748b';
    return INTEGRATION_COLORS[category] || '#64748b';
  }

  // Store current root for re-render on toggle
  let currentTreeRoot: TreeNode | null = null;
  let currentContainer: HTMLDivElement | null = null;

  async function handleNodeClick(d: d3.HierarchyPointNode<TreeNode>) {
    const node = d.data;

    // Lazy load: schema discovery
    if (node._lazyKey?.startsWith('dbschema:')) {
      const connName = node._lazyKey.replace('dbschema:', '');
      node.name = '⏳ Discovering schemas…';
      node._loading = true;
      rerender();
      try {
        await DiscoverDatabaseSchemas(connName);
        snapshot = await GetDiscoverySnapshot();
        rebuildIntegration();
        return;
      } catch (e) {
        node.name = `⚠ ${String(e).slice(0, 60)}`;
        node._loading = false;
        node._lazyKey = undefined;
        rerender();
        return;
      }
    }

    // Lazy load: table discovery for a schema
    if (node._lazyKey?.startsWith('db:')) {
      const parts = node._lazyKey.replace('db:', '').split(':');
      const connName = parts[0], schemaName = parts[1];
      node.name = '⏳ Discovering tables…';
      node._loading = true;
      rerender();
      try {
        await DiscoverDatabaseTables(connName, schemaName);
        snapshot = await GetDiscoverySnapshot();
        rebuildIntegration();
        return;
      } catch (e) {
        node.name = `⚠ ${String(e).slice(0, 60)}`;
        node._loading = false;
        node._lazyKey = undefined;
        rerender();
        return;
      }
    }

    // Toggle expand/collapse
    if (node.children) {
      node._children = node.children;
      node.children = undefined;
    } else if (node._children) {
      node.children = node._children;
      node._children = undefined;
    }
    rerender();
  }

  function rebuildIntegration() {
    if (!integrationContainer) return;
    currentTreeRoot = buildIntegrationTree(snapshot);
    currentContainer = integrationContainer;
    renderCollapsibleTree(integrationContainer, currentTreeRoot);
  }

  function rerender() {
    if (currentTreeRoot && currentContainer) {
      renderCollapsibleTree(currentContainer, currentTreeRoot);
    }
  }

  function renderCollapsibleTree(container: HTMLDivElement, tree: TreeNode) {
    if (!container) return;
    d3.select(container).selectAll('*').remove();

    const width = 1400;
    const margin = { top: 40, right: 260, bottom: 40, left: 160 };

    const hierarchy = d3.hierarchy<TreeNode>(tree, d => d.children);
    const treeLayout = d3.tree<TreeNode>().nodeSize([32, 260]);
    treeLayout(hierarchy);

    const nodes = hierarchy.descendants();
    const links = hierarchy.links();

    let minX = Infinity, maxX = -Infinity, maxDepth = 0;
    nodes.forEach(n => {
      if (n.x < minX) minX = n.x;
      if (n.x > maxX) maxX = n.x;
      if (n.depth > maxDepth) maxDepth = n.depth;
    });
    const height = Math.max(400, maxX - minX + margin.top + margin.bottom + 80);
    const totalWidth = Math.max(width, maxDepth * 260 + margin.left + margin.right + 200);

    const svg = d3.select(container)
      .append('svg')
      .attr('width', totalWidth)
      .attr('height', height)
      .attr('viewBox', `0 0 ${totalWidth} ${height}`);

    const g = svg.append('g')
      .attr('transform', `translate(${margin.left},${-minX + margin.top + 40})`);

    // Links
    g.selectAll('.link')
      .data(links)
      .enter()
      .append('path')
      .attr('class', 'link')
      .attr('d', d3.linkHorizontal<d3.HierarchyLink<TreeNode>, d3.HierarchyPointNode<TreeNode>>()
        .x(d => d.y).y(d => d.x) as any)
      .attr('fill', 'none')
      .attr('stroke', d => resolveColor((d.target as any).data?.category || 'root') + '44')
      .attr('stroke-width', 1.6);

    // Node groups
    const nodeG = g.selectAll('.node')
      .data(nodes)
      .enter()
      .append('g')
      .attr('class', 'node')
      .attr('transform', d => `translate(${d.y},${d.x})`)
      .style('cursor', d => (d.data.children || d.data._children || d.data._lazyKey) ? 'pointer' : 'default')
      .on('click', (_event: any, d: any) => handleNodeClick(d));

    // Node circle — filled if has hidden children, hollow if expanded
    nodeG.append('circle')
      .attr('r', d => d.depth === 0 ? 10 : (d.data._children || d.data.children) ? 7 : 4.5)
      .attr('fill', d => {
        if (d.data._loading) return '#f59e0b';
        if (d.data._children) return resolveColor(d.data.category); // collapsed = filled
        if (d.data.children) return '#0f172a'; // expanded = hollow
        return resolveColor(d.data.category);
      })
      .attr('stroke', d => resolveColor(d.data.category))
      .attr('stroke-width', 2);

    // Collapse indicator (+/-)
    nodeG.filter(d => !!(d.data._children || (d.data.children && d.data.children.length > 0)))
      .append('text')
      .attr('x', 0).attr('y', 1)
      .attr('text-anchor', 'middle')
      .attr('fill', d => d.data._children ? '#fff' : resolveColor(d.data.category))
      .attr('font-size', '10px')
      .attr('font-weight', 'bold')
      .attr('pointer-events', 'none')
      .text(d => d.data._children ? '+' : '−');

    // Label
    nodeG.append('text')
      .attr('dx', d => d.children ? -14 : 14)
      .attr('dy', 4)
      .attr('text-anchor', d => d.children ? 'end' : 'start')
      .attr('fill', d => d.data._loading ? '#f59e0b' : '#e2e8f0')
      .attr('font-size', d => d.depth === 0 ? '14px' : d.depth === 1 ? '12px' : '11px')
      .attr('font-weight', d => d.depth < 2 ? '600' : '400')
      .attr('pointer-events', 'none')
      .text(d => d.data.name.length > 55 ? d.data.name.slice(0, 55) + '…' : d.data.name);

    // Badge
    nodeG.filter(d => !!d.data.badge)
      .append('text')
      .attr('dx', d => d.children ? -14 : 14)
      .attr('dy', 17)
      .attr('text-anchor', d => d.children ? 'end' : 'start')
      .attr('fill', d => d.data.badgeColor || '#94a3b8')
      .attr('font-size', '9px')
      .attr('font-weight', '500')
      .attr('pointer-events', 'none')
      .text(d => d.data.badge!);

    // Tooltip
    nodeG.filter(d => !!d.data.detail)
      .append('title')
      .text(d => d.data.detail!);

    // Zoom & pan
    const zoom = d3.zoom<SVGSVGElement, unknown>()
      .scaleExtent([0.2, 4])
      .on('zoom', (event) => g.attr('transform', event.transform));
    svg.call(zoom);
    svg.call(zoom.transform, d3.zoomIdentity.translate(margin.left, -minX + margin.top + 40));
  }

  // ═════════════════════════════════════════
  //  DATA LOADING
  // ═════════════════════════════════════════

  async function loadWorkflowData() {
    workflowLoading = true;
    workflowError = '';
    try {
      const [runs, tc] = await Promise.all([
        ListWorkflowRuns().catch(() => []),
        GetTestCaseMindMap().catch(() => null),
      ]);
      workflowRuns = runs || [];
      testCaseTree = tc;

      if (workflowRuns.length > 0) {
        try { runDetail = await GetWorkflowRun(workflowRuns[0].id); } catch { runDetail = null; }
      }

      currentTreeRoot = buildWorkflowTree(workflowRuns, runDetail, testCaseTree);
      currentContainer = workflowContainer;
      requestAnimationFrame(() => renderCollapsibleTree(workflowContainer, currentTreeRoot!));
    } catch (e) {
      workflowError = String(e);
    }
    workflowLoading = false;
  }

  async function loadIntegrationData() {
    integrationLoading = true;
    integrationError = '';
    try {
      snapshot = await GetDiscoverySnapshot();
      currentTreeRoot = buildIntegrationTree(snapshot);
      currentContainer = integrationContainer;
      requestAnimationFrame(() => renderCollapsibleTree(integrationContainer, currentTreeRoot!));
    } catch (e) {
      integrationError = String(e);
    }
    integrationLoading = false;
  }

  function toggleFilter(key: string) {
    filters[key] = !filters[key];
    filters = { ...filters }; // trigger reactivity
    if (snapshot) rebuildIntegration();
  }

  function switchTab(tab: 'workflow' | 'integration') {
    activeTab = tab;
    requestAnimationFrame(() => {
      if (tab === 'workflow') loadWorkflowData();
      else loadIntegrationData();
    });
  }

  onMount(() => { loadWorkflowData(); });
</script>

<div class="mindmap-container">
  <div class="mindmap-header">
    <div class="tab-bar">
      <button class="tab" class:active={activeTab === 'workflow'} on:click={() => switchTab('workflow')}>
        🔄 Workflow & E2E
      </button>
      <button class="tab" class:active={activeTab === 'integration'} on:click={() => switchTab('integration')}>
        🔗 Integration Discovery
      </button>
    </div>
    <button class="btn-refresh" on:click={() => activeTab === 'workflow' ? loadWorkflowData() : loadIntegrationData()}>
      ↻ Refresh
    </button>
  </div>

  {#if activeTab === 'workflow'}
    <div class="mindmap-subtitle">
      <span>Workflow runs, step results, logs & E2E test cases · <em>Click nodes to expand/collapse</em></span>
      <div class="legend">
        <span class="legend-item"><span class="legend-dot" style="background:#8b5cf6"></span>Workflow</span>
        <span class="legend-item"><span class="legend-dot" style="background:#3b82f6"></span>Step</span>
        <span class="legend-item"><span class="legend-dot" style="background:#22c55e"></span>Result</span>
        <span class="legend-item"><span class="legend-dot" style="background:#ef4444"></span>Error</span>
        <span class="legend-item"><span class="legend-dot" style="background:#f59e0b"></span>Test Suite</span>
      </div>
    </div>
    <div class="mindmap-canvas" bind:this={workflowContainer}>
      {#if workflowLoading}<p class="placeholder">Loading workflow data…</p>
      {:else if workflowError}<p class="placeholder error">⚠ {workflowError}</p>{/if}
    </div>

  {:else}
    <div class="mindmap-subtitle">
      <div class="filter-bar">
        {#each Object.entries(filters) as [key, on]}
          <button class="filter-chip" class:filter-on={on} style="--chip-color: {INTEGRATION_COLORS[key]}"
            on:click={() => toggleFilter(key)}>
            {on ? '●' : '○'} {key}
          </button>
        {/each}
      </div>
      <span class="hint">Click nodes to expand/collapse · DB schemas load lazily</span>
    </div>
    <div class="mindmap-canvas" bind:this={integrationContainer}>
      {#if integrationLoading}<p class="placeholder">Loading discovery data…</p>
      {:else if integrationError}<p class="placeholder error">⚠ {integrationError}</p>{/if}
    </div>
  {/if}
</div>

<style>
  .mindmap-container { display: flex; flex-direction: column; height: 100%; background: #0f172a; border-radius: 8px; overflow: hidden; }
  .mindmap-header { display: flex; justify-content: space-between; align-items: center; padding: 10px 20px; border-bottom: 1px solid #1e293b; gap: 12px; }
  .tab-bar { display: flex; gap: 4px; background: #1e293b; border-radius: 8px; padding: 3px; }
  .tab { padding: 7px 16px; border: none; background: transparent; color: #94a3b8; font-size: 13px; font-weight: 500; border-radius: 6px; cursor: pointer; transition: all 0.2s; white-space: nowrap; }
  .tab:hover { color: #e2e8f0; background: #334155; }
  .tab.active { background: #3b82f6; color: #fff; }
  .btn-refresh { padding: 5px 12px; border: 1px solid #334155; background: #1e293b; color: #94a3b8; font-size: 12px; border-radius: 6px; cursor: pointer; }
  .btn-refresh:hover { background: #334155; color: #e2e8f0; }
  .mindmap-subtitle { display: flex; justify-content: space-between; align-items: center; padding: 8px 20px; border-bottom: 1px solid #1e293b44; flex-wrap: wrap; gap: 8px; }
  .mindmap-subtitle > span, .hint { font-size: 11px; color: #64748b; }
  .hint em { font-style: italic; }
  .legend { display: flex; gap: 12px; flex-wrap: wrap; }
  .legend-item { display: flex; align-items: center; gap: 5px; font-size: 11px; color: #94a3b8; }
  .legend-dot { width: 8px; height: 8px; border-radius: 50%; flex-shrink: 0; }

  /* Filter chips */
  .filter-bar { display: flex; gap: 6px; flex-wrap: wrap; }
  .filter-chip {
    padding: 4px 12px; border: 1px solid #334155; background: #1e293b;
    color: #64748b; font-size: 11px; border-radius: 12px; cursor: pointer;
    transition: all 0.15s; text-transform: capitalize;
  }
  .filter-chip:hover { border-color: var(--chip-color, #3b82f6); color: #e2e8f0; }
  .filter-chip.filter-on { border-color: var(--chip-color, #3b82f6); color: var(--chip-color, #3b82f6); background: #1e293b; }

  .mindmap-canvas { flex: 1; overflow: auto; padding: 16px; min-height: 300px; }
  .mindmap-canvas :global(svg) { display: block; }
  .mindmap-canvas :global(.node) { transition: opacity 0.2s; }
  .mindmap-canvas :global(.node:hover circle) { filter: brightness(1.3); }
  .placeholder { color: #64748b; text-align: center; margin-top: 80px; font-size: 14px; }
  .placeholder.error { color: #ef4444; }
</style>
