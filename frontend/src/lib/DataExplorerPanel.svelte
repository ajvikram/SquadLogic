<script lang="ts">
  import { onMount, afterUpdate, tick } from 'svelte';
  import * as d3 from 'd3';
  import * as dagre from 'dagre';
  import {
    ListDBConnections,
    ListDBSchemas,
    ListDBTables,
    DescribeDBTable,
    GetDatabaseObservability,
    RunSafeQuery,
    SearchRepoCode,
    SearchRepoFiles,
    BrowseRepoTree,
    GetRepoFileContent,
    GetConfiguredResources,
    AIGenerateSQL,
    AIExplainQuery,
    AIAnalyzeResults,
    AIAnalyzeSchema,
    AIExplainCode,
    AIOptimizeQuery,
    ExportQueryCSV,
    AIReviewCode,
    AIGenerateTests,
    AIDocumentCode,
    AIFindPatterns,
    AIRefactorSuggestions,
    AISuggestIndexes,
    AIGenerateMockData,
    AIGenerateERDiagram,
    AIDataLineage,
    AICompareSchemas,
  } from '../../wailsjs/go/main/App';
  import { BrowserOpenURL } from '../../wailsjs/runtime/runtime';

  // ── Tab state ──
  type Tab = 'code' | 'database';
  let activeTab: Tab = 'code';
  let error = '';

  // ── Code Search ──
  let codeQuery = '';
  let codeResults: any[] = [];
  let codeTotalCount = 0;
  let codePage = 1;
  let codeLoading = false;
  let codeRepo = '';

  // File search
  let fileQuery = '';
  let fileResults: any[] = [];
  let fileTotalCount = 0;
  let fileLoading = false;

  // Repo tree browser
  let treePath = '';
  let treeRef = '';
  let treeEntries: any[] = [];
  let treeLoading = false;
  let breadcrumbs: string[] = [];

  // File viewer
  let viewingFile: any = null;
  let fileContent = '';
  let fileLoading2 = false;

  // GitHub instances
  let githubInstances: { name: string; repo: string }[] = [];

  // ── Database ──
  let dbConnections: any[] = [];
  let selectedConn = '';
  let dbSchemas: string[] = [];
  let selectedSchema = '';
  let dbTables: string[] = [];
  let dbLoading = false;
  let observabilityLoading = false;
  let observability: any = null;
  let observabilityMapMermaid = '';
  let observabilityMapRendered = false;
  let observabilityMapSvg = '';
  let observabilityMapError = '';
  let observabilityMapFullscreen = false;
  let selectedSessionDetail: any = null;
  let selectedIncidentDetail: any = null;
  let mapZoom = 1;
  let d3MapContainer: HTMLDivElement | null = null;
  let d3MiniContainer: HTMLDivElement | null = null;
  let d3MapSvg: any = null;
  let d3MapZoomBehavior: any = null;
  let d3MapInitialTransform: any = null;

  // Query Performance panel
  let sqFilter = '';
  let sqPage = 1;
  let sqPageSize = 10;
  let sqExpanded: string | null = null;
  let sqChartContainer: HTMLDivElement | null = null;
  let sqChartRendered = false;

  // Sessions pagination
  let sessPage = 1;
  let sessPageSize = 25;

  // Incident sessions pagination
  let incSessPage = 1;
  let incSessPageSize = 5;

  // Table detail
  let selectedTable = '';
  let tableColumns: any[] = [];

  // Query runner
  let queryText = '';
  let queryResult: any = null;
  let queryLoading = false;
  let queryMaxRows = 200;

  // AI features
  let aiLoading = false;
  let aiResult = '';
  let aiError = '';
  let aiMode: '' | 'generate' | 'explain' | 'optimize' | 'analyzeResults' | 'analyzeSchema' | 'explainCode'
    | 'reviewCode' | 'generateTests' | 'documentCode' | 'findPatterns' | 'refactorCode'
    | 'suggestIndexes' | 'mockData' | 'erDiagram' | 'dataLineage' | 'compareSchemas' = '';
  let aiGeneratePrompt = '';
  let mockDataRowCount = 10;

  // Schema comparison
  let compareConn2 = '';
  let compareSchema2 = '';

  // Mermaid rendering
  let mermaidReady = false;
  let mermaidRenderCounter = 0;

  // Query history (in-memory, max 20)
  let queryHistory: { query: string; connName: string; ts: number }[] = [];
  let showHistory = false;

  // ── Mermaid loader ──
  async function ensureMermaid(): Promise<void> {
    if (mermaidReady) return;
    if ((window as any).mermaid) { mermaidReady = true; return; }
    return new Promise((resolve, reject) => {
      const existing = document.getElementById('mermaid-cdn');
      if (existing) {
        existing.addEventListener('load', () => { mermaidReady = true; resolve(); });
        return;
      }
      const script = document.createElement('script');
      script.id = 'mermaid-cdn';
      script.src = 'https://cdn.jsdelivr.net/npm/mermaid@11/dist/mermaid.min.js';
      script.onload = () => {
        (window as any).mermaid.initialize({ startOnLoad: false, theme: 'dark', themeVariables: {
          primaryColor: '#1e293b', primaryTextColor: '#e2e8f0', primaryBorderColor: '#6366f1',
          lineColor: '#6366f1', secondaryColor: '#312e81', tertiaryColor: '#0f172a',
          background: '#0f172a', mainBkg: '#1e293b', nodeBorder: '#6366f1',
          clusterBkg: '#1e1b4b', clusterBorder: '#312e81', titleColor: '#a78bfa',
          edgeLabelBackground: '#1e293b',
        }});
        mermaidReady = true;
        resolve();
      };
      script.onerror = () => reject(new Error('Failed to load Mermaid'));
      document.head.appendChild(script);
    });
  }

  async function renderMermaidDiagrams() {
    try {
      await ensureMermaid();
    } catch {
      return; // silently fail if CDN unreachable
    }
    const mm = (window as any).mermaid;
    if (!mm) return;
    const containers = document.querySelectorAll('.mermaid-pending');
    for (const el of containers) {
      let code = el.getAttribute('data-mermaid') || '';
      if (!code) continue;
      // Decode HTML entities back
      code = code.replace(/&lt;/g, '<').replace(/&gt;/g, '>').replace(/&quot;/g, '"').replace(/&amp;/g, '&');
      code = sanitizeMermaid(code);
      try {
        const id = 'mermaid-' + (++mermaidRenderCounter);
        const { svg } = await mm.render(id, code);
        el.innerHTML = svg;
        el.classList.remove('mermaid-pending');
        el.classList.add('mermaid-rendered');
      } catch (err: any) {
        el.innerHTML = '<pre class="ai-code-block">' + code.replace(/</g, '&lt;') + '</pre><div class="mermaid-error">Diagram render error: ' + String(err?.message || err).replace(/</g, '&lt;') + '</div>';
        el.classList.remove('mermaid-pending');
      }
    }
  }

  async function renderConnectionMap(): Promise<void> {
  observabilityMapSvg = '';
  observabilityMapError = '';
  if (!observabilityMapMermaid) return;
  try {
    await ensureMermaid();
    const mm = (window as any).mermaid;
    if (!mm) {
      observabilityMapError = 'Mermaid runtime unavailable';
      return;
    }
    const code = sanitizeMermaid(observabilityMapMermaid);
    const { svg } = await mm.render('db-topology-' + (++mermaidRenderCounter), code);
    observabilityMapSvg = normalizeMapSvg(svg);
    observabilityMapRendered = true;
  } catch (err: any) {
    observabilityMapRendered = false;
    observabilityMapError = String(err?.message || err);
  }
  }

  function normalizeMapSvg(svgMarkup: string): string {
    const rootMatch = svgMarkup.match(/<svg\b[^>]*>/i);
    if (!rootMatch) return svgMarkup;

    const rootTag = rootMatch[0];
    const viewBoxMatch = rootTag.match(/viewBox="([^"]+)"/i);
    let width = '';
    let height = '';

    if (viewBoxMatch?.[1]) {
      const parts = viewBoxMatch[1].trim().split(/\s+/).map(Number);
      if (parts.length === 4 && Number.isFinite(parts[2]) && Number.isFinite(parts[3])) {
        width = String(parts[2]);
        height = String(parts[3]);
      }
    }

    let nextRootTag = rootTag
      .replace(/\sstyle="[^"]*"/gi, '')
      .replace(/\swidth="[^"]*"/gi, '')
      .replace(/\sheight="[^"]*"/gi, '')
      .replace(/\spreserveAspectRatio="[^"]*"/gi, '');

    nextRootTag = nextRootTag.replace(
      /^<svg/i,
      `<svg preserveAspectRatio="xMinYMin meet"${width ? ` width="${width}"` : ''}${height ? ` height="${height}"` : ''}`
    );

    return svgMarkup.replace(rootTag, nextRootTag);
  }

  function mermaidNodeId(raw: string): string {
    return raw.replace(/[^a-zA-Z0-9_]/g, '_');
  }

  function buildConnectionMapMermaid(topology: any): string {
    const nodes = topology?.nodes || [];
    const edges = topology?.edges || [];
    if (!nodes.length) return '';
    const lines = [
      'flowchart LR',
      'classDef database fill:#1f2937,stroke:#fbbf24,stroke-width:3px,color:#f8fafc',
      'classDef session fill:#111827,stroke:#fbbf24,stroke-width:2px,color:#f8fafc',
      'classDef client fill:#1e293b,stroke:#fbbf24,stroke-width:2px,color:#e2e8f0',
      'classDef host fill:#172554,stroke:#60a5fa,stroke-width:2px,color:#dbeafe',
      'classDef connection fill:#0f172a,stroke:#38bdf8,stroke-width:2px,color:#e2e8f0',
      'classDef schema fill:#1f2937,stroke:#6366f1,stroke-width:1px,color:#e2e8f0',
      'classDef table fill:#111827,stroke:#64748b,stroke-width:1px,color:#cbd5e1',
      'classDef chat_session fill:#3f1d2e,stroke:#fb7185,stroke-width:2px,color:#ffe4e6',
      'classDef environment fill:#0f172a,stroke:#34d399,stroke-width:2px,color:#d1fae5',
    ];
    for (const node of nodes) {
      const id = mermaidNodeId(String(node.id || 'node'));
      const label = String(node.label || node.id || '')
        .replace(/&/g, '&amp;')
        .replace(/"/g, '&quot;')
        .replace(/\n/g, '<br/>');
      lines.push(`${id}["${label}"]`);
      if (node.type) {
        lines.push(`class ${id} ${String(node.type)};`);
      }
    }
    for (const edge of edges) {
      const from = mermaidNodeId(String(edge.from || ''));
      const to = mermaidNodeId(String(edge.to || ''));
      const label = String(edge.label || '')
        .replace(/&/g, '&amp;')
        .replace(/"/g, '&quot;')
        .replace(/\n/g, '<br/>');
      if (from && to) {
        lines.push(label ? `${from} -->|${label}| ${to}` : `${from} --> ${to}`);
      }
    }
    return lines.join('\n');
  }

  function metricEntries(stats: any): [string, any][] {
    const preferred = ['open_connections', 'active_sessions', 'waiting_sessions', 'long_running_sessions', 'max_query_age_sec', 'deadlocks', 'commits', 'rollbacks', 'temp_files'];
    const entries = Object.entries(stats || {}).filter(([key]) => key !== 'supported' && key !== 'top_queries' && stats[key] !== null && stats[key] !== '');
    entries.sort((a, b) => {
      const ai = preferred.indexOf(a[0]);
      const bi = preferred.indexOf(b[0]);
      return (ai === -1 ? 999 : ai) - (bi === -1 ? 999 : bi);
    });
    return entries.slice(0, 8) as [string, any][];
  }

  function detailEntries(record: any, preferred: string[] = []): [string, any][] {
    const entries = Object.entries(record || {}).filter(([, value]) => value !== null && value !== undefined && value !== '');
    entries.sort((a, b) => {
      const ai = preferred.indexOf(a[0]);
      const bi = preferred.indexOf(b[0]);
      return (ai === -1 ? 999 : ai) - (bi === -1 ? 999 : bi);
    });
    return entries as [string, any][];
  }

  function incidentDetailEntries(record: any): [string, any][] {
    return detailEntries(record, ['title', 'severity', 'type', 'message', 'connection', 'detected_at', 'resource', 'recommendation'])
      .filter(([key]) => key !== 'affected_sessions');
  }

  function detailLabel(key: string): string {
    return key.replace(/_/g, ' ');
  }

  function detailValue(value: any): string {
    if (value === null || value === undefined || value === '') return '-';
    if (typeof value === 'object') {
      try {
        return JSON.stringify(value, null, 2);
      } catch {
        return String(value);
      }
    }
    return String(value);
  }

  function openSessionDetail(session: any) {
    selectedSessionDetail = session;
  }

  function closeSessionDetail() {
    selectedSessionDetail = null;
  }

  function openIncidentDetail(incident: any) {
    selectedIncidentDetail = incident;
    incSessPage = 1;
  }

  function closeIncidentDetail() {
    selectedIncidentDetail = null;
  }

  function openTopologyFullscreen() {
    observabilityMapFullscreen = true;
    tick().then(() => renderFullscreenConnectionMap());
  }

  function closeTopologyFullscreen() {
    observabilityMapFullscreen = false;
    d3MapSvg = null;
    d3MapZoomBehavior = null;
    d3MapInitialTransform = null;
  }

  function resetMapView() {
    if (d3MapSvg && d3MapZoomBehavior && d3MapInitialTransform) {
      d3MapSvg.transition().duration(180).call(d3MapZoomBehavior.transform, d3MapInitialTransform);
    }
  }

  function zoomMap(delta: number) {
    if (d3MapSvg && d3MapZoomBehavior) {
      d3MapSvg.transition().duration(140).call(d3MapZoomBehavior.scaleBy, delta > 0 ? 1.2 : 1 / 1.2);
    }
  }

  // ── Query Performance helpers ──
  $: allSlowQueries = (observability?.connections?.[0]?.slow_queries || []) as any[];
  $: filteredSlowQueries = (() => {
    if (!sqFilter.trim()) return allSlowQueries;
    const f = sqFilter.toLowerCase();
    return allSlowQueries.filter((q: any) =>
      (q.query_text || '').toLowerCase().includes(f) ||
      (q.operation || '').toLowerCase().includes(f) ||
      (q.database_name || '').toLowerCase().includes(f)
    );
  })();
  $: sqTotalPages = Math.max(1, Math.ceil(filteredSlowQueries.length / sqPageSize));
  $: pagedSlowQueries = filteredSlowQueries.slice((sqPage - 1) * sqPageSize, sqPage * sqPageSize);

  // Sessions pagination reactive
  $: allSessions = (observability?.connections?.[0]?.sessions || []) as any[];
  $: sessTotalPages = Math.max(1, Math.ceil(allSessions.length / sessPageSize));
  $: pagedSessions = allSessions.slice((sessPage - 1) * sessPageSize, sessPage * sessPageSize);

  // Incident sessions pagination reactive
  $: incAffectedSessions = (selectedIncidentDetail?.affected_sessions || []) as any[];
  $: incSessTotalPages = Math.max(1, Math.ceil(incAffectedSessions.length / incSessPageSize));
  $: pagedIncSessions = incAffectedSessions.slice((incSessPage - 1) * incSessPageSize, incSessPage * incSessPageSize);

  function sqRiskColor(risk: string): string {
    switch (risk) {
      case 'HIGH': return '#ef4444';
      case 'MEDIUM': return '#f59e0b';
      default: return '#22c55e';
    }
  }

  function sqFilterChanged() {
    sqPage = 1;
    sqExpanded = null;
  }

  function getSlowQueries(): any[] {
    return observability?.connections?.[0]?.slow_queries || [];
  }

  function renderSQChart() {
    if (!sqChartContainer) return;
    const sq = getSlowQueries().slice(0, 10);
    if (!sq.length) { sqChartContainer.innerHTML = ''; return; }

    sqChartContainer.innerHTML = '';
    const margin = { top: 10, right: 80, bottom: 30, left: 260 };
    const cw = sqChartContainer.clientWidth || 600;
    const width = Math.max(200, cw - margin.left - margin.right);
    const height = Math.max(150, sq.length * 34);

    const svg = d3.select(sqChartContainer)
      .append('svg')
      .attr('width', cw)
      .attr('height', height + margin.top + margin.bottom);

    const g = svg.append('g')
      .attr('transform', `translate(${margin.left},${margin.top})`);

    const y = d3.scaleBand()
      .domain(sq.map((_: any, i: number) => `${i}`))
      .range([0, height])
      .padding(0.25);

    const maxVal = d3.max(sq, (d: any) => d.avg_ms as number) || 1;
    const x = d3.scaleLinear().domain([0, maxVal]).range([0, width]);

    g.selectAll('.sq-bar')
      .data(sq)
      .enter()
      .append('rect')
      .attr('class', 'sq-bar')
      .attr('y', (_: any, i: number) => y(`${i}`) || 0)
      .attr('height', y.bandwidth())
      .attr('x', 0)
      .attr('width', (d: any) => Math.max(2, x(d.avg_ms || 0)))
      .attr('fill', (d: any) => sqRiskColor(d.risk))
      .attr('rx', 3);

    g.selectAll('.sq-label')
      .data(sq)
      .enter()
      .append('text')
      .attr('y', (_: any, i: number) => (y(`${i}`) || 0) + y.bandwidth() / 2)
      .attr('x', -8)
      .attr('dy', '0.35em')
      .attr('text-anchor', 'end')
      .attr('fill', '#94a3b8')
      .attr('font-size', '11px')
      .attr('font-family', "'JetBrains Mono', 'SF Mono', monospace")
      .text((d: any) => {
        const qt = (d.query_text || 'Unknown').replace(/\s+/g, ' ');
        return qt.length > 35 ? qt.substring(0, 35) + '…' : qt;
      });

    g.selectAll('.sq-val')
      .data(sq)
      .enter()
      .append('text')
      .attr('y', (_: any, i: number) => (y(`${i}`) || 0) + y.bandwidth() / 2)
      .attr('x', (d: any) => Math.max(2, x(d.avg_ms || 0)) + 6)
      .attr('dy', '0.35em')
      .attr('fill', '#e2e8f0')
      .attr('font-size', '11px')
      .attr('font-family', "'JetBrains Mono', 'SF Mono', monospace")
      .text((d: any) => `${(d.avg_ms || 0).toFixed(1)} ms`);

    const xAxis = g.append('g')
      .attr('transform', `translate(0,${height})`)
      .call(d3.axisBottom(x).ticks(5));
    xAxis.selectAll('text').attr('fill', '#64748b').attr('font-size', '10px');
    xAxis.selectAll('.domain, line').attr('stroke', '#334155');

    sqChartRendered = true;
  }

  function nodeStrokeForType(type: string): string {
    switch (type) {
      case 'database': return '#fbbf24';
      case 'session': return '#fbbf24';
      case 'client': return '#fbbf24';
      case 'host': return '#60a5fa';
      case 'connection': return '#38bdf8';
      case 'chat_session': return '#fb7185';
      case 'environment': return '#34d399';
      default: return '#64748b';
    }
  }

  function nodeFillForType(type: string): string {
    switch (type) {
      case 'database': return '#1f2937';
      case 'session': return '#111827';
      case 'client': return '#253046';
      case 'host': return '#172554';
      case 'connection': return '#0f172a';
      case 'chat_session': return '#3f1d2e';
      case 'environment': return '#0f172a';
      default: return '#111827';
    }
  }

  function nodeIcon(type: string): string {
    switch (type) {
      case 'database': return '🗄';
      case 'session': return '◉';
      case 'client': return '🖥';
      case 'host': return '⬡';
      case 'connection': return '⬡';
      case 'chat_session': return '💬';
      case 'environment': return '☁';
      default: return '●';
    }
  }

  function nodeTypeLabel(type: string): string {
    switch (type) {
      case 'database': return 'DATABASE';
      case 'session': return 'SESSION';
      case 'client': return 'CLIENT';
      case 'host': return 'HOST';
      case 'connection': return 'CONNECTION';
      case 'chat_session': return 'CHAT';
      case 'environment': return 'ENV';
      default: return '';
    }
  }

  function nodeAccentColor(type: string): string {
    switch (type) {
      case 'database': return '#fbbf24';
      case 'session': return '#818cf8';
      case 'client': return '#fbbf24';
      case 'host': return '#60a5fa';
      case 'connection': return '#38bdf8';
      case 'chat_session': return '#fb7185';
      case 'environment': return '#34d399';
      default: return '#64748b';
    }
  }

  function renderFullscreenConnectionMap() {
    if (!observabilityMapFullscreen || !d3MapContainer) return;
    const topology = observability?.connections?.[0]?.connection_map;
    const nodes = topology?.nodes || [];
    const edges = topology?.edges || [];
    d3.select(d3MapContainer).selectAll('*').remove();
    if (!nodes.length) return;

    const graph = new dagre.graphlib.Graph();
    graph.setGraph({ rankdir: 'LR', nodesep: 40, ranksep: 180, marginx: 40, marginy: 40 });
    graph.setDefaultEdgeLabel(() => ({}));

    const PAD_X = 32;
    const PAD_Y = 16;
    const LINE_HEIGHT = 20;
    const HEADER_HEIGHT = 28;

    for (const node of nodes) {
      const type = String(node.type || 'default');
      const lines = String(node.label || node.id || '').split('\n').filter(Boolean);
      const longest = lines.reduce((max: number, line: string) => Math.max(max, line.length), 0);
      const width = Math.max(200, Math.min(420, PAD_X * 2 + longest * 7.5 + 30));
      const height = Math.max(80, HEADER_HEIGHT + PAD_Y + lines.length * LINE_HEIGHT + PAD_Y);
      graph.setNode(String(node.id), { ...node, labelLines: lines, width, height, nodeType: type });
    }
    for (const edge of edges) {
      graph.setEdge(String(edge.from), String(edge.to), { label: String(edge.label || '') });
    }
    dagre.layout(graph);

    const graphWidth = Math.max(1200, (graph.graph().width || 0) + 120);
    const graphHeight = Math.max(700, (graph.graph().height || 0) + 120);
    const viewportWidth = Math.max(d3MapContainer.clientWidth, 800);
    const viewportHeight = Math.max(d3MapContainer.clientHeight, 500);

    const svg = d3.select(d3MapContainer)
      .append('svg')
      .attr('class', 'd3-map-svg');

    const root = svg.append('g');

    const lineBuilder = d3.line<{ x: number; y: number }>()
      .x((p) => p.x).y((p) => p.y)
      .curve(d3.curveBasis);

    const edgeGroup = root.append('g').attr('class', 'd3-map-edges');
    const edgeLabelGroup = root.append('g').attr('class', 'd3-map-edge-labels');
    const nodeGroup = root.append('g').attr('class', 'd3-map-nodes');

    // --- Edges ---
    for (const edgeRef of graph.edges()) {
      const edgeData: any = graph.edge(edgeRef);
      const pathPoints = edgeData.points.map((p: any) => ({ x: p.x, y: p.y }));

      edgeGroup.append('path')
        .attr('d', lineBuilder(pathPoints) || '')
        .attr('fill', 'none')
        .attr('stroke', '#4f46e5')
        .attr('stroke-width', 1.6)
        .attr('opacity', 0.85);

      // small dots at edge endpoints
      const first = pathPoints[0];
      const last = pathPoints[pathPoints.length - 1];
      if (first) edgeGroup.append('circle').attr('cx', first.x).attr('cy', first.y).attr('r', 4).attr('fill', '#818cf8');
      if (last) edgeGroup.append('circle').attr('cx', last.x).attr('cy', last.y).attr('r', 4).attr('fill', '#fbbf24');

      const midPoint = pathPoints[Math.floor(pathPoints.length / 2)] || pathPoints[0];
      if (edgeData.label && midPoint) {
        const lw = Math.max(50, edgeData.label.length * 6.5 + 16);
        const label = edgeLabelGroup.append('g').attr('transform', `translate(${midPoint.x},${midPoint.y - 8})`);
        label.append('rect')
          .attr('x', -lw / 2).attr('y', -11).attr('width', lw).attr('height', 22)
          .attr('rx', 4).attr('fill', '#1e293b').attr('stroke', '#334155').attr('stroke-width', 0.5).attr('opacity', 0.95);
        label.append('text')
          .attr('text-anchor', 'middle').attr('dominant-baseline', 'middle')
          .attr('fill', '#94a3b8').attr('font-size', 10).attr('font-weight', 500)
          .text(edgeData.label);
      }
    }

    // --- Nodes ---
    for (const nodeId of graph.nodes()) {
      const nd: any = graph.node(nodeId);
      const type = String(nd.nodeType || nd.type || 'default');
      const strokeColor = nodeStrokeForType(type);
      const fillColor = nodeFillForType(type);
      const accent = nodeAccentColor(type);
      const isDB = type === 'database';
      const w = nd.width;
      const h = nd.height;

      const g = nodeGroup.append('g')
        .attr('class', `d3-map-node ${type}`)
        .attr('transform', `translate(${nd.x - w / 2},${nd.y - h / 2})`);

      // shadow
      g.append('rect')
        .attr('x', 3).attr('y', 3).attr('width', w).attr('height', h)
        .attr('rx', 12).attr('fill', 'rgba(0,0,0,0.25)');

      // main box
      g.append('rect')
        .attr('width', w).attr('height', h).attr('rx', 12)
        .attr('fill', fillColor).attr('stroke', strokeColor)
        .attr('stroke-width', isDB ? 2.8 : 2);

      // Type header row
      const headerLabel = nodeTypeLabel(type);
      const icon = nodeIcon(type);
      if (headerLabel) {
        g.append('text')
          .attr('x', PAD_X).attr('y', 22)
          .attr('fill', accent).attr('font-size', 10).attr('font-weight', 700)
          .attr('letter-spacing', '0.5px')
          .text(`${icon}  ${headerLabel}`);
      }

      // Content lines
      const lines = nd.labelLines || [];
      const startY = HEADER_HEIGHT + PAD_Y;
      lines.forEach((line: string, index: number) => {
        const isFirst = index === 0;
        const truncated = line.length > 42 ? line.slice(0, 40) + '...' : line;
        g.append('text')
          .attr('x', PAD_X)
          .attr('y', startY + index * LINE_HEIGHT)
          .attr('fill', isFirst ? '#f1f5f9' : '#94a3b8')
          .attr('font-size', isFirst ? 14 : 11.5)
          .attr('font-weight', isFirst ? 700 : 400)
          .text(truncated);
      });

      // Connection dots (port indicators)
      // right dot
      g.append('circle')
        .attr('cx', w - 1).attr('cy', h / 2)
        .attr('r', 5).attr('fill', accent).attr('opacity', 0.9);
      // left dot
      g.append('circle')
        .attr('cx', 1).attr('cy', h / 2)
        .attr('r', 5).attr('fill', '#818cf8').attr('opacity', 0.9);
      // top-right small accent dot
      g.append('circle')
        .attr('cx', w - 12).attr('cy', 12)
        .attr('r', 3.5).attr('fill', accent).attr('opacity', 0.6);
    }

    // --- Zoom ---
    const zoom = d3.zoom<SVGSVGElement, unknown>()
      .scaleExtent([0.1, 4])
      .on('zoom', (event) => {
        root.attr('transform', event.transform.toString());
        mapZoom = Number(event.transform.k.toFixed(2));
      });

    svg.call(zoom as any);

    const initialScale = Math.min((viewportWidth - 60) / graphWidth, (viewportHeight - 60) / graphHeight, 1);
    const initialX = Math.max(20, (viewportWidth - graphWidth * initialScale) / 2);
    const initialY = Math.max(20, (viewportHeight - graphHeight * initialScale) / 2);
    d3MapInitialTransform = d3.zoomIdentity.translate(initialX, initialY).scale(initialScale);
    svg.call((zoom as any).transform, d3MapInitialTransform);

    d3MapSvg = svg;
    d3MapZoomBehavior = zoom;
  }

  function renderCompactConnectionMap() {
    if (!d3MiniContainer) return;
    const grouped = observability?.connections?.[0]?.connection_map_grouped;
    const nodes = grouped?.nodes || [];
    const edges = grouped?.edges || [];
    d3.select(d3MiniContainer).selectAll('*').remove();
    if (!nodes.length) return;

    const graph = new dagre.graphlib.Graph();
    graph.setGraph({ rankdir: 'LR', nodesep: 24, ranksep: 100, marginx: 20, marginy: 20 });
    graph.setDefaultEdgeLabel(() => ({}));

    const LINE_H = 16;
    const HDR_H = 22;
    const PX = 20;
    const PY = 10;

    for (const node of nodes) {
      const type = String(node.type || 'default');
      const lines = String(node.label || node.id || '').split('\n').filter(Boolean);
      const longest = lines.reduce((m: number, l: string) => Math.max(m, l.length), 0);
      const w = Math.max(140, Math.min(300, PX * 2 + longest * 6.5 + 20));
      const h = Math.max(52, HDR_H + PY + lines.length * LINE_H + PY);
      graph.setNode(String(node.id), { ...node, labelLines: lines, width: w, height: h, nodeType: type });
    }
    for (const edge of edges) {
      graph.setEdge(String(edge.from), String(edge.to), { label: String(edge.label || '') });
    }
    dagre.layout(graph);

    const gw = Math.max(400, (graph.graph().width || 0) + 40);
    const gh = Math.max(200, (graph.graph().height || 0) + 40);
    const cw = d3MiniContainer.clientWidth || 400;
    const ch = d3MiniContainer.clientHeight || 280;

    const svg = d3.select(d3MiniContainer)
      .append('svg')
      .attr('class', 'd3-mini-svg')
      .attr('viewBox', `0 0 ${gw} ${gh}`)
      .attr('preserveAspectRatio', 'xMidYMid meet');

    const root = svg.append('g');

    const lineBuilder = d3.line<{ x: number; y: number }>()
      .x((p) => p.x).y((p) => p.y).curve(d3.curveBasis);

    // edges
    for (const edgeRef of graph.edges()) {
      const ed: any = graph.edge(edgeRef);
      const pts = ed.points.map((p: any) => ({ x: p.x, y: p.y }));
      root.append('path')
        .attr('d', lineBuilder(pts) || '')
        .attr('fill', 'none').attr('stroke', '#4f46e5').attr('stroke-width', 1.2).attr('opacity', 0.8);
      // dots
      const first = pts[0]; const last = pts[pts.length - 1];
      if (first) root.append('circle').attr('cx', first.x).attr('cy', first.y).attr('r', 3).attr('fill', '#818cf8');
      if (last) root.append('circle').attr('cx', last.x).attr('cy', last.y).attr('r', 3).attr('fill', '#fbbf24');
      // label
      const mp = pts[Math.floor(pts.length / 2)] || pts[0];
      if (ed.label && mp) {
        const lw = Math.max(40, ed.label.length * 5.5 + 12);
        const lg = root.append('g').attr('transform', `translate(${mp.x},${mp.y - 6})`);
        lg.append('rect').attr('x', -lw / 2).attr('y', -9).attr('width', lw).attr('height', 18)
          .attr('rx', 3).attr('fill', '#1e293b').attr('stroke', '#334155').attr('stroke-width', 0.5);
        lg.append('text').attr('text-anchor', 'middle').attr('dominant-baseline', 'middle')
          .attr('fill', '#94a3b8').attr('font-size', 8.5).text(ed.label);
      }
    }

    // nodes
    for (const nodeId of graph.nodes()) {
      const nd: any = graph.node(nodeId);
      const type = String(nd.nodeType || nd.type || 'default');
      const accent = nodeAccentColor(type);
      const w = nd.width; const h = nd.height;

      const g = root.append('g')
        .attr('transform', `translate(${nd.x - w / 2},${nd.y - h / 2})`);

      g.append('rect').attr('x', 2).attr('y', 2).attr('width', w).attr('height', h)
        .attr('rx', 8).attr('fill', 'rgba(0,0,0,0.2)');
      g.append('rect').attr('width', w).attr('height', h).attr('rx', 8)
        .attr('fill', nodeFillForType(type)).attr('stroke', nodeStrokeForType(type))
        .attr('stroke-width', type === 'database' ? 2.2 : 1.6);

      // header
      g.append('text').attr('x', PX).attr('y', 16)
        .attr('fill', accent).attr('font-size', 8).attr('font-weight', 700)
        .attr('letter-spacing', '0.4px')
        .text(`${nodeIcon(type)}  ${nodeTypeLabel(type)}`);

      // content
      const lines = nd.labelLines || [];
      lines.forEach((line: string, i: number) => {
        const trunc = line.length > 36 ? line.slice(0, 34) + '…' : line;
        g.append('text').attr('x', PX).attr('y', HDR_H + PY + i * LINE_H)
          .attr('fill', i === 0 ? '#f1f5f9' : '#94a3b8')
          .attr('font-size', i === 0 ? 11 : 9).attr('font-weight', i === 0 ? 700 : 400)
          .text(trunc);
      });

      // dots
      g.append('circle').attr('cx', w - 1).attr('cy', h / 2).attr('r', 3.5).attr('fill', accent).attr('opacity', 0.9);
      g.append('circle').attr('cx', 1).attr('cy', h / 2).attr('r', 3.5).attr('fill', '#818cf8').attr('opacity', 0.9);
      g.append('circle').attr('cx', w - 8).attr('cy', 8).attr('r', 2.5).attr('fill', accent).attr('opacity', 0.5);
    }

    // fit to viewport
    const scale = Math.min(cw / gw, ch / gh, 1);
    const tx = (cw - gw * scale) / 2;
    const ty = (ch - gh * scale) / 2;
    root.attr('transform', `translate(${tx},${ty}) scale(${scale})`);
  }

  async function refreshObservability() {
    if (!selectedConn) {
      observability = null;
      observabilityMapMermaid = '';
      observabilityMapFullscreen = false;
      selectedSessionDetail = null;
      selectedIncidentDetail = null;
      return;
    }
    observabilityLoading = true;
    try {
      observability = await GetDatabaseObservability(selectedConn);
      const topology = observability?.connections?.[0]?.connection_map;
      const grouped = observability?.connections?.[0]?.connection_map_grouped;
      observabilityMapMermaid = topology?.nodes?.length ? 'has_data' : '';
      observabilityMapRendered = false;
      observabilityMapSvg = '';
      observabilityMapError = '';
      observabilityMapFullscreen = false;
      selectedSessionDetail = null;
      selectedIncidentDetail = null;
      sqPage = 1;
      sqFilter = '';
      sqExpanded = null;
      sqChartRendered = false;
      sessPage = 1;
      incSessPage = 1;
      if (grouped?.nodes?.length) {
        await tick();
        renderCompactConnectionMap();
      }
      if (observability?.connections?.[0]?.slow_queries?.length) {
        await tick();
        renderSQChart();
      }
    } catch (e: any) {
      observability = null;
      observabilityMapMermaid = '';
      observabilityMapRendered = false;
      observabilityMapSvg = '';
      observabilityMapError = '';
      observabilityMapFullscreen = false;
      selectedSessionDetail = null;
      selectedIncidentDetail = null;
      error = e?.message || String(e);
    }
    observabilityLoading = false;
  }

  /** Sanitize LLM-generated Mermaid erDiagram code to fix common syntax errors. */
  function sanitizeMermaid(code: string): string {
    const lines = code.split('\n');
    const out: string[] = [];
    let inBlock = false;
    for (const raw of lines) {
      let line = raw;
      // Strip inline comments (// or -- but not ||-- relationship syntax)
      line = line.replace(/\/\/.*$/, '').replace(/\s--\s.*$/, '');
      // Remove ellipsis lines
      if (/^\s*\.\.\.\s*$/.test(line)) continue;
      // Detect block open/close
      if (/\{\s*$/.test(line)) { inBlock = true; out.push(line); continue; }
      if (/^\s*\}/.test(line)) { inBlock = false; out.push(line); continue; }
      if (inBlock) {
        // Inside entity block: each line should be "type name [PK|FK]"
        const trimmed = line.trim();
        if (!trimmed) continue;
        // Remove any trailing words after PK/FK (e.g. "int id PK "primary key"")
        const attrMatch = trimmed.match(/^(\S+)\s+(\S+)(?:\s+(PK|FK))?/);
        if (attrMatch) {
          const [, dtype, cname, marker] = attrMatch;
          line = '        ' + dtype + ' ' + cname + (marker ? ' ' + marker : '');
        }
      } else {
        // Outside blocks: relationship lines — ensure labels are single word
        const relMatch = line.match(/^(\s*\S+\s+\S+\s+\S+\s*:\s*)(.+)$/);
        if (relMatch) {
          const label = relMatch[2].trim().replace(/\s+/g, '_').replace(/[^a-zA-Z0-9_]/g, '');
          line = relMatch[1] + label;
        }
      }
      out.push(line);
    }
    return out.join('\n');
  }

  afterUpdate(() => {
    if ((aiMode === 'erDiagram' || aiMode === 'dataLineage') && aiResult && !aiLoading) {
      tick().then(() => renderMermaidDiagrams());
    }
    if (activeTab === 'database' && observabilityMapMermaid && !observabilityLoading && !observabilityMapRendered && d3MiniContainer) {
      observabilityMapRendered = true;
      tick().then(() => {
        renderCompactConnectionMap();
      });
    }
    if (activeTab === 'database' && !observabilityLoading && !sqChartRendered && sqChartContainer && getSlowQueries().length) {
      sqChartRendered = true;
      tick().then(() => renderSQChart());
    }
  });

  // ── Init ──
  onMount(async () => {
    try {
      const res = await GetConfiguredResources();
      githubInstances = (res?.github || []).map((g: any) => ({ name: g.name, repo: g.repo }));
      if (githubInstances.length > 0) {
        codeRepo = githubInstances[0].repo;
      }
    } catch {}
    try {
      dbConnections = (await ListDBConnections()) || [];
      if (dbConnections.length > 0) {
        selectedConn = dbConnections[0].name;
        await loadSchemas();
      }
    } catch {}
  });

  // ── Code Methods ──
  async function searchCode() {
    if (!codeQuery.trim()) return;
    codeLoading = true;
    error = '';
    try {
      const res = await SearchRepoCode(codeRepo, codeQuery, codePage);
      codeResults = res?.items || [];
      codeTotalCount = res?.totalCount || 0;
    } catch (e: any) {
      error = String(e);
      codeResults = [];
    }
    codeLoading = false;
  }

  async function searchFiles() {
    if (!fileQuery.trim()) return;
    fileLoading = true;
    error = '';
    try {
      const res = await SearchRepoFiles(codeRepo, fileQuery);
      fileResults = res?.items || [];
      fileTotalCount = res?.totalCount || 0;
    } catch (e: any) {
      error = String(e);
      fileResults = [];
    }
    fileLoading = false;
  }

  async function browseTree(path: string = '') {
    treeLoading = true;
    error = '';
    treePath = path;
    breadcrumbs = path ? path.split('/') : [];
    try {
      treeEntries = (await BrowseRepoTree(codeRepo, path, treeRef)) || [];
      // Sort: directories first, then files
      treeEntries.sort((a: any, b: any) => {
        if (a.type === 'tree' && b.type !== 'tree') return -1;
        if (a.type !== 'tree' && b.type === 'tree') return 1;
        return (a.path || '').localeCompare(b.path || '');
      });
    } catch (e: any) {
      error = String(e);
      treeEntries = [];
    }
    treeLoading = false;
  }

  async function viewFile(path: string) {
    fileLoading2 = true;
    error = '';
    try {
      const res = await GetRepoFileContent(codeRepo, path, treeRef);
      viewingFile = res;
      fileContent = res?.content || '';
    } catch (e: any) {
      error = String(e);
    }
    fileLoading2 = false;
  }

  function closeFileViewer() {
    viewingFile = null;
    fileContent = '';
  }

  function navigateBreadcrumb(index: number) {
    const path = breadcrumbs.slice(0, index + 1).join('/');
    browseTree(path);
  }

  function entryName(fullPath: string): string {
    const parts = fullPath.split('/');
    return parts[parts.length - 1];
  }

  // ── Database Methods ──
  async function loadSchemas() {
    if (!selectedConn) return;
    dbLoading = true;
    try {
      dbSchemas = (await ListDBSchemas(selectedConn)) || [];
      selectedSchema = '';
      dbTables = [];
      selectedTable = '';
      tableColumns = [];
    } catch { dbSchemas = []; }

    // Auto-load tables if no schemas
    if (dbSchemas.length === 0) {
      await loadTables();
    }
    dbLoading = false;
    await refreshObservability();
  }

  async function loadTables() {
    if (!selectedConn) return;
    dbLoading = true;
    try {
      dbTables = (await ListDBTables(selectedConn, selectedSchema)) || [];
    } catch (e: any) {
      error = String(e);
      dbTables = [];
    }
    dbLoading = false;
  }

  async function describeTable(table: string) {
    selectedTable = table;
    dbLoading = true;
    try {
      tableColumns = (await DescribeDBTable(selectedConn, table, selectedSchema)) || [];
    } catch (e: any) {
      error = String(e);
      tableColumns = [];
    }
    dbLoading = false;
  }

  async function runQuery() {
    if (!queryText.trim() || !selectedConn) return;
    queryLoading = true;
    error = '';
    queryResult = null;
    clearAI();
    try {
      queryResult = await RunSafeQuery(selectedConn, queryText, queryMaxRows);
      addToHistory(queryText);
    } catch (e: any) {
      error = String(e);
    }
    queryLoading = false;
  }

  function insertTableQuery(table: string) {
    queryText = `SELECT * FROM ${table} WHERE 1=1 LIMIT 50`;
  }

  // ── AI Methods ──
  function clearAI() { aiResult = ''; aiError = ''; aiMode = ''; }

  async function aiGenerateSQL() {
    if (!aiGeneratePrompt.trim() || !selectedConn) return;
    aiLoading = true; aiError = ''; aiResult = ''; aiMode = 'generate';
    try {
      aiResult = await AIGenerateSQL(selectedConn, selectedSchema, aiGeneratePrompt);
      // Extract SQL from code block if present
      const match = aiResult.match(/```(?:sql)?\n([\s\S]*?)```/);
      if (match) queryText = match[1].trim();
    } catch (e: any) { aiError = e?.message || String(e); }
    aiLoading = false;
  }

  async function aiExplainQuery() {
    if (!queryText.trim()) return;
    aiLoading = true; aiError = ''; aiResult = ''; aiMode = 'explain';
    try { aiResult = await AIExplainQuery(queryText); }
    catch (e: any) { aiError = e?.message || String(e); }
    aiLoading = false;
  }

  async function aiOptimizeQuery() {
    if (!queryText.trim() || !selectedConn) return;
    aiLoading = true; aiError = ''; aiResult = ''; aiMode = 'optimize';
    try {
      aiResult = await AIOptimizeQuery(selectedConn, selectedSchema, queryText);
      // Extract optimized SQL from code block
      const match = aiResult.match(/```(?:sql)?\n([\s\S]*?)```/);
      if (match) queryText = match[1].trim();
    } catch (e: any) { aiError = e?.message || String(e); }
    aiLoading = false;
  }

  async function aiAnalyzeResults() {
    if (!queryResult?.rows?.length) return;
    aiLoading = true; aiError = ''; aiResult = ''; aiMode = 'analyzeResults';
    try {
      const sample = queryResult.rows.slice(0, 50);
      aiResult = await AIAnalyzeResults(queryResult.query || queryText, JSON.stringify(sample), queryResult.rowCount);
    } catch (e: any) { aiError = e?.message || String(e); }
    aiLoading = false;
  }

  async function aiAnalyzeSchema() {
    if (!selectedTable || tableColumns.length === 0) return;
    aiLoading = true; aiError = ''; aiResult = ''; aiMode = 'analyzeSchema';
    try {
      aiResult = await AIAnalyzeSchema(selectedConn, selectedTable, selectedSchema, JSON.stringify(tableColumns));
    } catch (e: any) { aiError = e?.message || String(e); }
    aiLoading = false;
  }

  async function aiExplainCode() {
    if (!fileContent) return;
    aiLoading = true; aiError = ''; aiResult = ''; aiMode = 'explainCode';
    try { aiResult = await AIExplainCode(fileContent, viewingFile?.path || ''); }
    catch (e: any) { aiError = e?.message || String(e); }
    aiLoading = false;
  }

  async function aiReviewCode() {
    if (!fileContent) return;
    aiLoading = true; aiError = ''; aiResult = ''; aiMode = 'reviewCode';
    try { aiResult = await AIReviewCode(fileContent, viewingFile?.path || ''); }
    catch (e: any) { aiError = e?.message || String(e); }
    aiLoading = false;
  }

  async function aiGenerateTests() {
    if (!fileContent) return;
    aiLoading = true; aiError = ''; aiResult = ''; aiMode = 'generateTests';
    try { aiResult = await AIGenerateTests(fileContent, viewingFile?.path || ''); }
    catch (e: any) { aiError = e?.message || String(e); }
    aiLoading = false;
  }

  async function aiDocumentCode() {
    if (!fileContent) return;
    aiLoading = true; aiError = ''; aiResult = ''; aiMode = 'documentCode';
    try { aiResult = await AIDocumentCode(fileContent, viewingFile?.path || ''); }
    catch (e: any) { aiError = e?.message || String(e); }
    aiLoading = false;
  }

  async function aiFindPatterns() {
    if (!fileContent) return;
    aiLoading = true; aiError = ''; aiResult = ''; aiMode = 'findPatterns';
    try { aiResult = await AIFindPatterns(fileContent, viewingFile?.path || ''); }
    catch (e: any) { aiError = e?.message || String(e); }
    aiLoading = false;
  }

  async function aiRefactorCode() {
    if (!fileContent) return;
    aiLoading = true; aiError = ''; aiResult = ''; aiMode = 'refactorCode';
    try { aiResult = await AIRefactorSuggestions(fileContent, viewingFile?.path || ''); }
    catch (e: any) { aiError = e?.message || String(e); }
    aiLoading = false;
  }

  async function aiSuggestIndexes() {
    if (!queryText.trim() || !selectedConn) return;
    aiLoading = true; aiError = ''; aiResult = ''; aiMode = 'suggestIndexes';
    try { aiResult = await AISuggestIndexes(selectedConn, selectedSchema, queryText); }
    catch (e: any) { aiError = e?.message || String(e); }
    aiLoading = false;
  }

  async function aiGenerateMockData() {
    if (!selectedTable || !selectedConn) return;
    aiLoading = true; aiError = ''; aiResult = ''; aiMode = 'mockData';
    try { aiResult = await AIGenerateMockData(selectedConn, selectedTable, selectedSchema, mockDataRowCount); }
    catch (e: any) { aiError = e?.message || String(e); }
    aiLoading = false;
  }

  async function aiGenerateERDiagram() {
    if (!selectedConn) return;
    aiLoading = true; aiError = ''; aiResult = ''; aiMode = 'erDiagram';
    try { aiResult = await AIGenerateERDiagram(selectedConn, selectedSchema); }
    catch (e: any) { aiError = e?.message || String(e); }
    aiLoading = false;
  }

  async function aiDataLineage() {
    if (!selectedTable || !selectedConn) return;
    aiLoading = true; aiError = ''; aiResult = ''; aiMode = 'dataLineage';
    try { aiResult = await AIDataLineage(selectedConn, selectedSchema, selectedTable); }
    catch (e: any) { aiError = e?.message || String(e); }
    aiLoading = false;
  }

  async function aiCompareSchemas() {
    if (!selectedConn || !compareConn2) return;
    aiLoading = true; aiError = ''; aiResult = ''; aiMode = 'compareSchemas';
    try { aiResult = await AICompareSchemas(selectedConn, selectedSchema, compareConn2, compareSchema2); }
    catch (e: any) { aiError = e?.message || String(e); }
    aiLoading = false;
  }

  async function exportCSV() {
    if (!queryText.trim() || !selectedConn) return;
    try {
      const csv = await ExportQueryCSV(selectedConn, queryText, queryMaxRows);
      const blob = new Blob([csv], { type: 'text/csv' });
      const url = URL.createObjectURL(blob);
      const a = document.createElement('a');
      a.href = url; a.download = 'query_results.csv'; a.click();
      URL.revokeObjectURL(url);
    } catch (e: any) { error = e?.message || String(e); }
  }

  function addToHistory(q: string) {
    queryHistory = [{ query: q, connName: selectedConn, ts: Date.now() }, ...queryHistory.filter(h => h.query !== q)].slice(0, 20);
  }

  function renderAIMarkdown(text: string): string {
    // Extract mermaid blocks first, replace with placeholder divs
    let mermaidIdx = 0;
    const mermaidBlocks: string[] = [];
    let processed = text.replace(/```mermaid\n([\s\S]*?)```/g, (_match, code) => {
      const idx = mermaidIdx++;
      mermaidBlocks.push(code.trim());
      return `<MERMAID_PLACEHOLDER_${idx}>`;
    });

    // Standard markdown rendering
    processed = processed
      .replace(/\*\*(.+?)\*\*/g, '<strong>$1</strong>')
      .replace(/`([^`]+)`/g, '<code>$1</code>')
      .replace(/^### (.+)$/gm, '<h4>$1</h4>')
      .replace(/^## (.+)$/gm, '<h3>$1</h3>')
      .replace(/^- (.+)$/gm, '<li>$1</li>')
      .replace(/^\d+\. (.+)$/gm, '<li>$1</li>')
      .replace(/```(?:sql)?\n([\s\S]*?)```/g, '<pre class="ai-code-block">$1</pre>')
      .replace(/\n\n/g, '</p><p>')
      .replace(/\n/g, '<br>');

    // Replace mermaid placeholders with renderable containers
    for (let i = 0; i < mermaidBlocks.length; i++) {
      const escaped = mermaidBlocks[i].replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;');
      processed = processed.replace(
        `<MERMAID_PLACEHOLDER_${i}>`,
        `<div class="mermaid-container"><div class="mermaid-pending" data-mermaid="${escaped}"><div class="mermaid-loading">Loading diagram...</div></div></div>`
      );
    }
    return processed;
  }
</script>

<div class="explorer-panel">
  <!-- Tab Bar -->
  <div class="tab-bar">
    <button class="tab" class:active={activeTab === 'code'} on:click={() => activeTab = 'code'}>
      ⌘ Code Search
    </button>
    <button class="tab" class:active={activeTab === 'database'} on:click={() => activeTab = 'database'}>
      ⊟ Database Explorer
    </button>
  </div>

  {#if error}
    <div class="error-banner">{error} <button class="dismiss" on:click={() => error = ''}>✕</button></div>
  {/if}

  <!-- ═══════════════════════════════════════════════════════════════════ -->
  <!-- CODE TAB -->
  <!-- ═══════════════════════════════════════════════════════════════════ -->
  {#if activeTab === 'code'}
    <div class="code-tab">
      <!-- Repo selector -->
      <div class="toolbar">
        <label>
          <span class="label-text">Repository</span>
          <select bind:value={codeRepo}>
            {#each githubInstances as inst}
              <option value={inst.repo}>{inst.repo}</option>
            {/each}
          </select>
        </label>
        <label>
          <span class="label-text">Branch/Ref</span>
          <input type="text" bind:value={treeRef} placeholder="HEAD" class="ref-input" />
        </label>
      </div>

      <!-- Search modes -->
      <div class="search-section">
        <div class="search-row">
          <input
            type="text" bind:value={codeQuery}
            placeholder="Search code content... (e.g. func handleAuth)"
            on:keydown={(e) => e.key === 'Enter' && searchCode()}
          />
          <button class="btn-primary" on:click={searchCode} disabled={codeLoading}>
            {codeLoading ? '⟳' : '⌕'} Search Code
          </button>
        </div>
        <div class="search-row">
          <input
            type="text" bind:value={fileQuery}
            placeholder="Search files by name... (e.g. config.go)"
            on:keydown={(e) => e.key === 'Enter' && searchFiles()}
          />
          <button class="btn-secondary" on:click={searchFiles} disabled={fileLoading}>
            {fileLoading ? '⟳' : '◉'} Find Files
          </button>
        </div>
      </div>

      <!-- Code search results -->
      {#if codeResults.length > 0}
        <div class="results-header">
          Code Results: <strong>{codeTotalCount}</strong> matches
          {#if codeTotalCount > 30}
            <span class="page-info">Page {codePage}</span>
            <button class="btn-sm" disabled={codePage <= 1} on:click={() => { codePage--; searchCode(); }}>←</button>
            <button class="btn-sm" disabled={codePage * 30 >= codeTotalCount} on:click={() => { codePage++; searchCode(); }}>→</button>
          {/if}
        </div>
        <div class="results-list">
          {#each codeResults as r}
            <div class="result-item" role="button" tabindex="0" on:click={() => viewFile(r.path)} on:keydown={(e) => e.key === 'Enter' && viewFile(r.path)}>
              <div class="result-path">
                <span class="file-icon">📄</span>
                <span class="path-text">{r.path}</span>
                {#if r.htmlUrl}
                  <button class="link-btn" on:click|stopPropagation={() => BrowserOpenURL(r.htmlUrl)} title="Open on GitHub">↗</button>
                {/if}
              </div>
              {#if r.textMatch}
                <pre class="text-match">{r.textMatch}</pre>
              {/if}
            </div>
          {/each}
        </div>
      {/if}

      <!-- File search results -->
      {#if fileResults.length > 0}
        <div class="results-header">Files: <strong>{fileTotalCount}</strong> matches</div>
        <div class="results-list">
          {#each fileResults as f}
            <div class="result-item" role="button" tabindex="0" on:click={() => viewFile(f.path)} on:keydown={(e) => e.key === 'Enter' && viewFile(f.path)}>
              <span class="file-icon">📄</span>
              <span class="path-text">{f.path}</span>
              {#if f.htmlUrl}
                <button class="link-btn" on:click|stopPropagation={() => BrowserOpenURL(f.htmlUrl)} title="Open on GitHub">↗</button>
              {/if}
            </div>
          {/each}
        </div>
      {/if}

      <!-- Tree browser -->
      <div class="tree-section">
        <div class="tree-header">
          <strong>Browse Files</strong>
          <button class="btn-sm" on:click={() => browseTree('')}>Load Tree</button>
        </div>
        {#if breadcrumbs.length > 0}
          <div class="breadcrumbs">
            <button class="bc-link" on:click={() => browseTree('')}>root</button>
            {#each breadcrumbs as bc, i}
              <span class="bc-sep">/</span>
              <button class="bc-link" on:click={() => navigateBreadcrumb(i)}>{bc}</button>
            {/each}
          </div>
        {/if}
        {#if treeLoading}
          <div class="loading">Loading tree...</div>
        {:else if treeEntries.length > 0}
          <div class="tree-list">
            {#if treePath}
              <div class="tree-item dir" role="button" tabindex="0" on:click={() => {
                const parent = treePath.split('/').slice(0, -1).join('/');
                browseTree(parent);
              }} on:keydown={(e) => { if (e.key === 'Enter') { const parent = treePath.split('/').slice(0, -1).join('/'); browseTree(parent); } }}>
                <span class="tree-icon">📁</span> ..
              </div>
            {/if}
            {#each treeEntries as entry}
              <div class="tree-item" class:dir={entry.type === 'tree'} role="button" tabindex="0"
                   on:click={() => entry.type === 'tree' ? browseTree(entry.path) : viewFile(entry.path)}
                   on:keydown={(e) => e.key === 'Enter' && (entry.type === 'tree' ? browseTree(entry.path) : viewFile(entry.path))}>
                <span class="tree-icon">{entry.type === 'tree' ? '📁' : '📄'}</span>
                <span class="tree-name">{entryName(entry.path)}</span>
                {#if entry.type !== 'tree' && entry.size}
                  <span class="tree-size">{(entry.size / 1024).toFixed(1)}KB</span>
                {/if}
              </div>
            {/each}
          </div>
        {/if}
      </div>

      <!-- File viewer overlay -->
      {#if viewingFile}
        <div class="file-viewer">
          <div class="fv-header">
            <span class="fv-path">{viewingFile.path}</span>
            <span class="fv-size">{viewingFile.size ? `${(viewingFile.size / 1024).toFixed(1)}KB` : ''}</span>
            <button class="btn-close" on:click={closeFileViewer}>✕</button>
          </div>
          <!-- AI Action Bar -->
          <div class="fv-ai-bar">
            <span class="ai-bar-label">🤖 AI Actions</span>
            <button class="btn-ai-sm" on:click={aiExplainCode} disabled={aiLoading || !fileContent} title="AI Explain Code">
              {aiLoading && aiMode === 'explainCode' ? '⟳' : '📖'} Explain
            </button>
            <button class="btn-ai-sm" on:click={aiReviewCode} disabled={aiLoading || !fileContent} title="AI Code Review">
              {aiLoading && aiMode === 'reviewCode' ? '⟳' : '🔍'} Review
            </button>
            <button class="btn-ai-sm" on:click={aiGenerateTests} disabled={aiLoading || !fileContent} title="AI Generate Tests">
              {aiLoading && aiMode === 'generateTests' ? '⟳' : '🧪'} Tests
            </button>
            <button class="btn-ai-sm" on:click={aiDocumentCode} disabled={aiLoading || !fileContent} title="AI Generate Documentation">
              {aiLoading && aiMode === 'documentCode' ? '⟳' : '📝'} Document
            </button>
            <button class="btn-ai-sm" on:click={aiFindPatterns} disabled={aiLoading || !fileContent} title="Find Design Patterns & Code Smells">
              {aiLoading && aiMode === 'findPatterns' ? '⟳' : '🔬'} Patterns
            </button>
            <button class="btn-ai-sm" on:click={aiRefactorCode} disabled={aiLoading || !fileContent} title="AI Refactoring Suggestions">
              {aiLoading && aiMode === 'refactorCode' ? '⟳' : '♻️'} Refactor
            </button>
          </div>
          {#if fileLoading2}
            <div class="loading">Loading file...</div>
          {:else}
            <pre class="file-content">{fileContent}</pre>
          {/if}
          {#if ['explainCode', 'reviewCode', 'generateTests', 'documentCode', 'findPatterns', 'refactorCode'].includes(aiMode) && (aiResult || aiError || aiLoading)}
            <div class="ai-result-overlay">
              <div class="ai-result-header">
                <span>🤖 AI {aiMode === 'explainCode' ? 'Code Explanation' : aiMode === 'reviewCode' ? 'Code Review' : aiMode === 'generateTests' ? 'Generated Tests' : aiMode === 'documentCode' ? 'Documentation' : aiMode === 'findPatterns' ? 'Pattern Analysis' : 'Refactoring Suggestions'}</span>
                <button class="btn-close" on:click={clearAI}>✕</button>
              </div>
              {#if aiLoading}
                <div class="ai-loading-indicator">⟳ AI is thinking...</div>
              {:else if aiError}
                <div class="ai-error">{aiError}</div>
              {:else}
                <div class="ai-result-body">{@html renderAIMarkdown(aiResult)}</div>
              {/if}
            </div>
          {/if}
        </div>
      {/if}
    </div>

  <!-- ═══════════════════════════════════════════════════════════════════ -->
  <!-- DATABASE TAB -->
  <!-- ═══════════════════════════════════════════════════════════════════ -->
  {:else if activeTab === 'database'}
    <div class="db-tab">
      <div class="db-layout">
        <!-- Left: Schema browser -->
        <div class="db-sidebar">
          <div class="db-conn-select">
            <label>
              <span class="label-text">Connection</span>
              <select bind:value={selectedConn} on:change={loadSchemas}>
                {#each dbConnections as conn}
                  <option value={conn.name}>{conn.name} ({conn.driver})</option>
                {/each}
              </select>
            </label>
          </div>

          {#if dbSchemas.length > 0}
            <div class="db-schema-select">
              <label>
                <span class="label-text">Schema</span>
                <select bind:value={selectedSchema} on:change={loadTables}>
                  <option value="">All schemas</option>
                  {#each dbSchemas as s}
                    <option value={s}>{s}</option>
                  {/each}
                </select>
              </label>
            </div>
          {/if}

          <!-- Schema-level AI actions -->
          {#if selectedConn}
            <div class="db-schema-ai">
              <button class="btn-ai-sm" on:click={aiGenerateERDiagram} disabled={aiLoading} title="Generate ER Diagram for this schema">
                {aiLoading && aiMode === 'erDiagram' ? '⟳' : '🗺️'} ER Diagram
              </button>
              {#if dbConnections.length > 1}
                <div class="compare-section">
                  <select bind:value={compareConn2} class="compare-select">
                    <option value="">Compare with...</option>
                    {#each dbConnections.filter(c => c.name !== selectedConn) as conn}
                      <option value={conn.name}>{conn.name}</option>
                    {/each}
                  </select>
                  {#if compareConn2}
                    <button class="btn-ai-sm" on:click={aiCompareSchemas} disabled={aiLoading} title="Compare schemas between connections">
                      {aiLoading && aiMode === 'compareSchemas' ? '⟳' : '⚖️'} Compare
                    </button>
                  {/if}
                </div>
              {/if}
            </div>
          {/if}

          {#if dbLoading}
            <div class="loading">Loading...</div>
          {:else if dbTables.length > 0}
            <div class="table-list-section">
              <div class="section-title">Tables ({dbTables.length})</div>
              <div class="table-list">
                {#each dbTables as table}
                  <div class="table-item" class:active={selectedTable === table}>
                    <button class="table-btn" on:click={() => describeTable(table)}>{table}</button>
                    <button class="query-btn" title="Generate SELECT query" on:click={() => insertTableQuery(table)}>⌕</button>
                  </div>
                {/each}
              </div>
            </div>
          {:else if selectedConn}
            <div class="empty-state">No tables found. Check connection.</div>
          {:else}
            <div class="empty-state">No database connections configured.</div>
          {/if}
        </div>

        <!-- Right: Details + Query -->
        <div class="db-main">
          {#if selectedConn}
            <div class="obs-panel">
              <div class="obs-header">
                <strong>Operational Database Snapshot</strong>
                <button class="btn-sm" on:click={refreshObservability} disabled={observabilityLoading}>
                  {observabilityLoading ? '⟳ Loading...' : '↻ Refresh'}
                </button>
              </div>
              {#if observabilityLoading}
                <div class="loading">Loading sessions, performance, anomalies, and topology...</div>
              {:else if observability?.connections?.length}
                {@const obs = observability.connections[0]}
                <div class="obs-summary-grid">
                  <div class="obs-stat">
                    <span class="obs-stat-value">{obs.metrics?.total_sessions || 0}</span>
                    <span class="obs-stat-label">Open Sessions</span>
                  </div>
                  <div class="obs-stat">
                    <span class="obs-stat-value">{obs.metrics?.active_sessions || 0}</span>
                    <span class="obs-stat-label">Active</span>
                  </div>
                  <div class="obs-stat">
                    <span class="obs-stat-value">{obs.metrics?.waiting_sessions || 0}</span>
                    <span class="obs-stat-label">Waiting</span>
                  </div>
                  <div class="obs-stat">
                    <span class="obs-stat-value">{obs.metrics?.long_running_sessions || 0}</span>
                    <span class="obs-stat-label">Slow Queries</span>
                  </div>
                  <div class="obs-stat" class:critical={obs.metrics?.health === 'critical'} class:warning={obs.metrics?.health === 'warning'}>
                    <span class="obs-stat-value">{obs.metrics?.health || 'healthy'}</span>
                    <span class="obs-stat-label">Health</span>
                  </div>
                </div>

                {#if obs.anomalies?.length}
                  <div class="obs-anomaly-list">
                    {#each obs.anomalies as anomaly}
                      <div class="obs-anomaly {anomaly.severity}">
                        <strong>{anomaly.title || anomaly.code}</strong>
                        <span>{anomaly.detail}</span>
                      </div>
                    {/each}
                  </div>
                {/if}

                <div class="obs-grid">
                  <div class="obs-card">
                    <div class="obs-card-header-row">
                      <div class="obs-card-header">All Open Sessions</div>
                      <span class="obs-hint" style="margin:0">{obs.sessions?.length || 0} total</span>
                    </div>
                    {#if obs.sessions?.length}
                      <div class="obs-hint">Select a row to inspect the full session payload.</div>
                      <div class="obs-table-wrap">
                        <table class="obs-table">
                          <thead>
                            <tr>
                              <th>Session</th>
                              <th>User</th>
                              <th>Subnet</th>
                              <th>State</th>
                              <th>Wait</th>
                              <th>Query Age</th>
                              <th>App</th>
                              <th>DB</th>
                              <th>Client</th>
                              <th>Query</th>
                            </tr>
                          </thead>
                          <tbody>
                            {#each pagedSessions as session}
                              <tr
                                class:session-alert={session.subnet_alert}
                                class="interactive-row"
                                role="button"
                                tabindex="0"
                                on:click={() => openSessionDetail(session)}
                                on:keydown={(e) => e.key === 'Enter' && openSessionDetail(session)}
                              >
                                <td>{session.session_id || '-'}</td>
                                <td>{session.username || '-'}</td>
                                <td>
                                  <div class="session-subnet-cell">
                                    <span>{session.subnet || '-'}</span>
                                    {#if session.subnet_alert}
                                      <span class="session-flag" title={session.subnet_alert_reason || 'Same user seen across multiple subnets'}>multi-subnet</span>
                                    {/if}
                                  </div>
                                </td>
                                <td>{session.state || '-'}</td>
                                <td>{session.wait_event_type || session.wait_event || '-'}</td>
                                <td>{session.query_age_sec || 0}s</td>
                                <td>{session.application_name || '-'}</td>
                                <td>{session.database_name || '-'}</td>
                                <td>{session.client_address || '-'}</td>
                                <td class="truncate">{session.current_query || '-'}</td>
                              </tr>
                            {/each}
                          </tbody>
                        </table>
                      </div>
                      {#if sessTotalPages > 1}
                        <div class="pagination-bar">
                          <button class="btn-page" disabled={sessPage <= 1} on:click={() => { sessPage = sessPage - 1; }}>‹ Prev</button>
                          <span class="page-info">Page {sessPage} of {sessTotalPages}</span>
                          <button class="btn-page" disabled={sessPage >= sessTotalPages} on:click={() => { sessPage = sessPage + 1; }}>Next ›</button>
                        </div>
                      {/if}
                    {:else}
                      <div class="empty-state">No active or idle sessions reported.</div>
                    {/if}
                  </div>

                  <div class="obs-card obs-card-scroll">
                    <div class="obs-card-header">Performance Metrics</div>
                    <div class="perf-metric-list">
                      {#each metricEntries(obs.performance) as [key, value]}
                        <div class="perf-metric-row">
                          <span>{key.replace(/_/g, ' ')}</span>
                          <strong>{value}</strong>
                        </div>
                      {/each}
                    </div>
                    {#if obs.performance?.top_queries?.length}
                      <div class="mini-list-title">Top Long-Running Sessions</div>
                      <div class="mini-list">
                        {#each obs.performance.top_queries as item}
                          <div class="mini-list-item">
                            <span>{item.username || 'session'} · {item.query_age_sec || 0}s</span>
                            <code>{item.current_query || '-'}</code>
                          </div>
                        {/each}
                      </div>
                    {/if}
                  </div>
                </div>

                <!-- Query Performance Panel -->
                {#if obs.slow_queries?.length}
                  <div class="obs-card obs-card-full">
                    <div class="obs-card-header-row">
                      <div class="obs-card-header">Query Performance</div>
                      <span class="obs-hint" style="margin:0">{filteredSlowQueries.length} queries from performance_schema</span>
                    </div>

                    <div class="sq-chart-section">
                      <div class="sq-chart-title">Top Queries by Execution Time (ms)</div>
                      <div class="sq-chart" bind:this={sqChartContainer}></div>
                    </div>

                    <div class="sq-filter-bar">
                      <input
                        type="text"
                        class="sq-filter-input"
                        placeholder="Filter by query text, operation, or database…"
                        bind:value={sqFilter}
                        on:input={sqFilterChanged}
                      />
                    </div>

                    <div class="obs-table-wrap sq-table-wrap">
                      <table class="obs-table sq-table">
                        <thead>
                          <tr>
                            <th style="min-width:240px">Query</th>
                            <th>Op</th>
                            <th>Calls</th>
                            <th>Avg (ms)</th>
                            <th>Min</th>
                            <th>Max</th>
                            <th>Full Scans</th>
                            <th>Risk</th>
                            <th>Last Seen</th>
                          </tr>
                        </thead>
                        <tbody>
                          {#each pagedSlowQueries as q}
                            <tr
                              class="interactive-row"
                              role="button"
                              tabindex="0"
                              on:click={() => sqExpanded = sqExpanded === q.digest ? null : q.digest}
                              on:keydown={(e) => e.key === 'Enter' && (sqExpanded = sqExpanded === q.digest ? null : q.digest)}
                            >
                              <td class="truncate sq-query-cell">{q.query_text || '-'}</td>
                              <td><span class="sq-op-badge">{q.operation || '-'}</span></td>
                              <td>{q.calls || 0}</td>
                              <td class="sq-num" style="color: {sqRiskColor(q.risk)}">{(q.avg_ms || 0).toFixed(1)}</td>
                              <td class="sq-num">{(q.min_ms || 0).toFixed(1)}</td>
                              <td class="sq-num">{(q.max_ms || 0).toFixed(1)}</td>
                              <td>{q.full_scans || 0}</td>
                              <td><span class="sq-risk-badge" style="background: {sqRiskColor(q.risk)}20; color: {sqRiskColor(q.risk)}; border: 1px solid {sqRiskColor(q.risk)}40">{q.risk || 'LOW'}</span></td>
                              <td class="sq-last-seen">{q.last_seen || '-'}</td>
                            </tr>
                            {#if sqExpanded === q.digest}
                              <tr class="sq-expanded-row">
                                <td colspan="9">
                                  <div class="sq-expanded-content">
                                    <div class="sq-expanded-label">Full Query Text</div>
                                    <pre class="sq-expanded-query">{q.query_text || '-'}</pre>
                                    <div class="sq-expanded-meta">
                                      <span>Database: <strong>{q.database_name || '-'}</strong></span>
                                      <span>Rows Sent: <strong>{q.rows_sent || 0}</strong></span>
                                      <span>Rows Examined: <strong>{q.rows_examined || 0}</strong></span>
                                      <span>Digest: <code>{q.digest || '-'}</code></span>
                                    </div>
                                  </div>
                                </td>
                              </tr>
                            {/if}
                          {/each}
                        </tbody>
                      </table>
                    </div>
                    {#if sqTotalPages > 1}
                      <div class="pagination-bar">
                        <button class="btn-page" disabled={sqPage <= 1} on:click={() => { sqPage = sqPage - 1; }}>‹ Prev</button>
                        <span class="page-info">Page {sqPage} of {sqTotalPages}</span>
                        <button class="btn-page" disabled={sqPage >= sqTotalPages} on:click={() => { sqPage = sqPage + 1; }}>Next ›</button>
                      </div>
                    {/if}
                  </div>
                {/if}

                <div class="obs-grid obs-grid-bottom">
                  <div class="obs-card">
                    <div class="obs-card-header">Derived Incidents</div>
                    {#if obs.incidents?.length}
                      <div class="obs-hint">Select an incident to see the full derived details.</div>
                      <div class="mini-list">
                        {#each obs.incidents as incident}
                          <div
                            class="mini-list-item {incident.severity} interactive-card"
                            role="button"
                            tabindex="0"
                            on:click={() => openIncidentDetail(incident)}
                            on:keydown={(e) => e.key === 'Enter' && openIncidentDetail(incident)}
                          >
                            <strong>{incident.title}</strong>
                            <span>{incident.message}</span>
                          </div>
                        {/each}
                      </div>
                    {:else}
                      <div class="empty-state">No database incidents detected.</div>
                    {/if}
                  </div>

                  <div class="obs-card">
                    <div class="obs-card-header-row">
                      <div class="obs-card-header">Connection Map</div>
                      {#if observabilityMapMermaid}
                        <button class="btn-sm" on:click={openTopologyFullscreen}>Fullscreen</button>
                      {/if}
                    </div>
                    {#if observabilityMapMermaid}
                      <div class="topology-meta">
                        <span>{obs.connection_map_grouped?.nodes?.length || 0} clients</span>
                        <span>{obs.connection_map?.nodes?.length || 0} nodes total</span>
                        <span>{obs.connection_map?.edges?.length || 0} edges</span>
                      </div>
                      <div class="d3-mini-map" bind:this={d3MiniContainer}></div>
                    {:else}
                      <div class="empty-state">Topology data is not available for this connection.</div>
                    {/if}
                  </div>
                </div>
              {:else}
                <div class="empty-state">No observability data available for this connection.</div>
              {/if}
            </div>
          {/if}

          <!-- Table detail -->
          {#if selectedTable && tableColumns.length > 0}
            <div class="table-detail">
              <div class="table-detail-header">
                <h3>{selectedTable}</h3>
                <div class="table-ai-actions">
                  <button class="btn-ai-sm" on:click={aiAnalyzeSchema} disabled={aiLoading} title="AI Schema Analysis">
                    {aiLoading && aiMode === 'analyzeSchema' ? '⟳' : '🤖'} Analyze
                  </button>
                  <button class="btn-ai-sm" on:click={aiDataLineage} disabled={aiLoading} title="AI Data Lineage">
                    {aiLoading && aiMode === 'dataLineage' ? '⟳' : '🔗'} Lineage
                  </button>
                  <div class="mock-data-row">
                    <button class="btn-ai-sm" on:click={aiGenerateMockData} disabled={aiLoading} title="Generate test data INSERTs">
                      {aiLoading && aiMode === 'mockData' ? '⟳' : '🎲'} Mock Data
                    </button>
                    <input type="number" bind:value={mockDataRowCount} min="1" max="50" class="mock-rows-input" title="Number of rows to generate" />
                  </div>
                </div>
              </div>
              <div class="col-grid header">
                <span>Column</span><span>Type</span><span>Nullable</span><span>Default</span>
              </div>
              {#each tableColumns as col}
                <div class="col-grid">
                  <span class="col-name">{col.column_name || col.Field || col.COLUMN_NAME || Object.values(col)[0]}</span>
                  <span class="col-type">{col.data_type || col.Type || col.DATA_TYPE || Object.values(col)[1] || ''}</span>
                  <span class="col-null">{col.is_nullable || col.Null || col.NULLABLE || Object.values(col)[2] || ''}</span>
                  <span class="col-default">{col.column_default || col.Default || Object.values(col)[3] || ''}</span>
                </div>
              {/each}
            </div>
          {/if}

          <!-- AI Generate SQL -->
          <div class="ai-generate-section">
            <div class="ai-gen-header">
              <span class="ai-gen-icon">🤖</span>
              <strong>AI SQL Assistant</strong>
            </div>
            <div class="ai-gen-row">
              <input
                type="text"
                bind:value={aiGeneratePrompt}
                placeholder="Describe the query you need... (e.g. 'top 10 users by order count')"
                class="ai-gen-input"
                on:keydown={(e) => e.key === 'Enter' && aiGenerateSQL()}
              />
              <button class="btn-ai" on:click={aiGenerateSQL} disabled={aiLoading || !selectedConn || !aiGeneratePrompt.trim()}>
                {aiLoading && aiMode === 'generate' ? '⟳' : '🪄'} Generate
              </button>
            </div>
          </div>

          <!-- Query runner -->
          <div class="query-section">
            <div class="query-header">
              <strong>Safe Query Runner</strong>
              <span class="guardrails-badge" title="Read-only • WHERE/LIMIT required • Row limit enforced • Timeout 30s">🛡️ Guardrails Active</span>
              {#if queryHistory.length > 0}
                <button class="btn-sm" on:click={() => showHistory = !showHistory} title="Query history">
                  🕐 History ({queryHistory.length})
                </button>
              {/if}
              <label class="max-rows-label">
                Max rows:
                <input type="number" bind:value={queryMaxRows} min="1" max="1000" class="max-rows-input" />
              </label>
            </div>
            {#if showHistory}
              <div class="query-history">
                {#each queryHistory as h}
                  <button class="history-item" on:click={() => { queryText = h.query; showHistory = false; }} title={h.query}>
                    <span class="history-query">{h.query.length > 80 ? h.query.slice(0, 80) + '...' : h.query}</span>
                    <span class="history-meta">{h.connName} · {new Date(h.ts).toLocaleTimeString()}</span>
                  </button>
                {/each}
              </div>
            {/if}
            <textarea
              bind:value={queryText}
              placeholder="SELECT column1, column2 FROM table_name WHERE condition LIMIT 100"
              rows="4"
              class="query-input"
              on:keydown={(e) => { if (e.key === 'Enter' && (e.metaKey || e.ctrlKey)) runQuery(); }}
            ></textarea>
            <div class="query-actions">
              <button class="btn-primary" on:click={runQuery} disabled={queryLoading || !selectedConn}>
                {queryLoading ? '⟳ Running...' : '▶ Execute'} <kbd>⌘↵</kbd>
              </button>
              <button class="btn-ai-sm" on:click={aiExplainQuery} disabled={aiLoading || !queryText.trim()} title="AI Explain Query">
                {aiLoading && aiMode === 'explain' ? '⟳' : '📖'} Explain
              </button>
              <button class="btn-ai-sm" on:click={aiOptimizeQuery} disabled={aiLoading || !queryText.trim() || !selectedConn} title="AI Optimize Query">
                {aiLoading && aiMode === 'optimize' ? '⟳' : '⚡'} Optimize
              </button>
              <button class="btn-ai-sm" on:click={aiSuggestIndexes} disabled={aiLoading || !queryText.trim() || !selectedConn} title="AI Suggest Indexes">
                {aiLoading && aiMode === 'suggestIndexes' ? '⟳' : '📊'} Indexes
              </button>
              <button class="btn-secondary" on:click={() => { queryText = ''; queryResult = null; clearAI(); }}>Clear</button>
            </div>

            {#if queryResult}
              <div class="query-result">
                <div class="result-meta">
                  <span>{queryResult.rowCount} rows</span>
                  <span>{queryResult.executionMs}ms</span>
                  {#if queryResult.truncated}
                    <span class="warning-badge">⚠ Truncated</span>
                  {/if}
                  <button class="btn-ai-sm" on:click={aiAnalyzeResults} disabled={aiLoading || !queryResult.rows?.length} title="AI Analyze Results">
                    {aiLoading && aiMode === 'analyzeResults' ? '⟳' : '🔍'} Analyze
                  </button>
                  <button class="btn-sm" on:click={exportCSV} title="Export results as CSV">
                    📥 CSV
                  </button>
                </div>
                {#if queryResult.warnings?.length}
                  <div class="warnings">
                    {#each queryResult.warnings as w}
                      <div class="warning-item">⚠ {w}</div>
                    {/each}
                  </div>
                {/if}
                {#if queryResult.columns?.length && queryResult.rows?.length}
                  <div class="result-table-wrapper">
                    <table class="result-table">
                      <thead>
                        <tr>
                          {#each queryResult.columns as col}
                            <th>{col}</th>
                          {/each}
                        </tr>
                      </thead>
                      <tbody>
                        {#each queryResult.rows as row}
                          <tr>
                            {#each queryResult.columns as col}
                              <td>{row[col] ?? ''}</td>
                            {/each}
                          </tr>
                        {/each}
                      </tbody>
                    </table>
                  </div>
                {:else}
                  <div class="empty-state">No rows returned.</div>
                {/if}
              </div>
            {/if}
          </div>

          <!-- AI Results Panel -->
          {#if (aiResult || aiError || aiLoading) && !['explainCode', 'reviewCode', 'generateTests', 'documentCode', 'findPatterns', 'refactorCode'].includes(aiMode)}
            <div class="ai-results-panel" class:diagram-mode={aiMode === 'erDiagram' || aiMode === 'dataLineage'}>
              <div class="ai-results-header">
                <span>🤖 AI {aiMode === 'generate' ? 'Generated SQL' : aiMode === 'explain' ? 'Query Explanation' : aiMode === 'optimize' ? 'Query Optimization' : aiMode === 'analyzeResults' ? 'Data Analysis' : aiMode === 'analyzeSchema' ? 'Schema Analysis' : aiMode === 'suggestIndexes' ? 'Index Suggestions' : aiMode === 'mockData' ? 'Mock Data' : aiMode === 'erDiagram' ? 'ER Diagram' : aiMode === 'dataLineage' ? 'Data Lineage' : aiMode === 'compareSchemas' ? 'Schema Comparison' : 'Result'}</span>
                <div class="ai-header-actions">
                  {#if (aiMode === 'erDiagram' || aiMode === 'dataLineage') && aiResult && !aiLoading}
                    <button class="btn-sm" on:click={() => renderMermaidDiagrams()} title="Re-render diagrams">⟳ Re-render</button>
                  {/if}
                  <button class="btn-close" on:click={clearAI}>✕</button>
                </div>
              </div>
              {#if aiLoading}
                <div class="ai-loading-indicator">⟳ AI is thinking...</div>
              {:else if aiError}
                <div class="ai-error">{aiError}</div>
              {:else}
                <div class="ai-results-body" class:diagram-body={aiMode === 'erDiagram' || aiMode === 'dataLineage'}>{@html renderAIMarkdown(aiResult)}</div>
              {/if}
            </div>
          {/if}
        </div>
      </div>
    </div>
  {/if}

  {#if observabilityMapFullscreen}
    <div
      class="detail-modal-backdrop"
      role="button"
      tabindex="0"
      aria-label="Close connection map dialog"
      on:click|self={closeTopologyFullscreen}
      on:keydown={(e) => (e.key === 'Enter' || e.key === ' ') && closeTopologyFullscreen()}
    >
      <div
        class="detail-modal detail-modal-map"
        role="dialog"
        aria-modal="true"
      >
        <div class="detail-modal-header">
          <div>
            <h3>Connection Map</h3>
            <p>{selectedConn || 'Database topology'}</p>
          </div>
          <button class="btn-close" on:click={closeTopologyFullscreen}>✕</button>
        </div>
        <div class="topology-meta topology-meta-modal">
          <span>{observability?.connections?.[0]?.connection_map?.nodes?.length || 0} nodes</span>
          <span>{observability?.connections?.[0]?.connection_map?.edges?.length || 0} edges</span>
          <div class="map-controls">
            <button class="btn-sm" on:click={() => zoomMap(-0.1)} disabled={mapZoom <= 0.5}>-</button>
            <span class="map-zoom-label">{Math.round(mapZoom * 100)}%</span>
            <button class="btn-sm" on:click={() => zoomMap(0.1)} disabled={mapZoom >= 2.5}>+</button>
            <button class="btn-sm" on:click={resetMapView}>Reset</button>
          </div>
        </div>
        {#if observability?.connections?.[0]?.connection_map?.nodes?.length}
          <div class="detail-map-frame">
            <div class="detail-d3-map" bind:this={d3MapContainer}></div>
          </div>
        {:else if observabilityMapError}
          <div class="mermaid-error">Render error: {observabilityMapError}</div>
          <pre class="detail-json-block">{observabilityMapMermaid}</pre>
        {:else}
          <div class="mermaid-loading">Rendering topology...</div>
        {/if}
      </div>
    </div>
  {/if}

  {#if selectedSessionDetail}
    <div
      class="detail-modal-backdrop"
      role="button"
      tabindex="0"
      aria-label="Close session details dialog"
      on:click|self={closeSessionDetail}
      on:keydown={(e) => (e.key === 'Enter' || e.key === ' ') && closeSessionDetail()}
    >
      <div
        class="detail-modal"
        role="dialog"
        aria-modal="true"
      >
        <div class="detail-modal-header">
          <div>
            <h3>Session Details</h3>
            <p>{selectedSessionDetail.username || 'Unknown user'} · {selectedSessionDetail.session_id || 'No session id'}</p>
          </div>
          <button class="btn-close" on:click={closeSessionDetail}>✕</button>
        </div>
        <div class="detail-grid">
          {#each detailEntries(selectedSessionDetail, ['session_id', 'username', 'database_name', 'state', 'query_age_sec', 'wait_event_type', 'wait_event', 'application_name', 'client_address', 'client_ip', 'subnet', 'subnet_alert_reason', 'current_query']) as [key, value]}
            <div class="detail-item">
              <span class="detail-key">{detailLabel(key)}</span>
              <pre class="detail-value">{detailValue(value)}</pre>
            </div>
          {/each}
        </div>
      </div>
    </div>
  {/if}

  {#if selectedIncidentDetail}
    <div
      class="detail-modal-backdrop"
      role="button"
      tabindex="0"
      aria-label="Close incident details dialog"
      on:click|self={closeIncidentDetail}
      on:keydown={(e) => (e.key === 'Enter' || e.key === ' ') && closeIncidentDetail()}
    >
      <div
        class="detail-modal"
        role="dialog"
        aria-modal="true"
      >
        <div class="detail-modal-header">
          <div>
            <h3>Incident Details</h3>
            <p>{selectedIncidentDetail.title || 'Derived database incident'}</p>
          </div>
          <button class="btn-close" on:click={closeIncidentDetail}>✕</button>
        </div>
        <div class="detail-grid">
          {#each incidentDetailEntries(selectedIncidentDetail) as [key, value]}
            <div class="detail-item">
              <span class="detail-key">{detailLabel(key)}</span>
              <pre class="detail-value">{detailValue(value)}</pre>
            </div>
          {/each}
        </div>
        {#if selectedIncidentDetail.affected_sessions?.length}
          <div class="issue-query-section">
            <div class="issue-query-header">Affected Sessions and Queries <span class="obs-hint" style="display:inline; margin-left:8px">{selectedIncidentDetail.affected_sessions.length} sessions</span></div>
            <div class="issue-query-list">
              {#each pagedIncSessions as session}
                <div
                  class="issue-query-card interactive-card"
                  role="button"
                  tabindex="0"
                  on:click={() => openSessionDetail(session)}
                  on:keydown={(e) => e.key === 'Enter' && openSessionDetail(session)}
                >
                  <div class="issue-query-meta">
                    <strong>{session.username || session.session_id || 'session'}</strong>
                    <span>{session.session_id || '-'}</span>
                    <span>{session.query_age_sec || 0}s</span>
                    <span>{session.state || '-'}</span>
                    <span>{session.client_address || session.client_ip || '-'}</span>
                    <span class="issue-query-click-hint">Click for details →</span>
                  </div>
                  {#if session.current_query}
                    <pre class="detail-value issue-query-text">{session.current_query}</pre>
                  {:else if session.state === 'Sleep' || session.state === 'idle'}
                    <div class="issue-query-none">Session is idle ({session.state}) — last executed query is not retained by the database engine. Check the Query Performance panel for historical query statistics.</div>
                  {:else}
                    <div class="issue-query-none">No query text available for this session.</div>
                  {/if}
                </div>
              {/each}
            </div>
            {#if incSessTotalPages > 1}
              <div class="pagination-bar">
                <button class="btn-page" disabled={incSessPage <= 1} on:click={() => { incSessPage = incSessPage - 1; }}>‹ Prev</button>
                <span class="page-info">Page {incSessPage} of {incSessTotalPages}</span>
                <button class="btn-page" disabled={incSessPage >= incSessTotalPages} on:click={() => { incSessPage = incSessPage + 1; }}>Next ›</button>
              </div>
            {/if}
          </div>
        {/if}
      </div>
    </div>
  {/if}
</div>

<style>
  .explorer-panel {
    display: flex;
    flex-direction: column;
    height: 100%;
    overflow: hidden;
    background: #0f172a;
    color: #e2e8f0;
  }

  /* ── Tabs ── */
  .tab-bar {
    display: flex;
    gap: 2px;
    padding: 12px 16px 0;
    border-bottom: 1px solid #1e293b;
    background: #0f172a;
  }
  .tab {
    padding: 8px 20px;
    background: #1e293b;
    color: #94a3b8;
    border: none;
    border-radius: 6px 6px 0 0;
    cursor: pointer;
    font-size: 13px;
    font-weight: 500;
    transition: all 0.2s;
  }
  .tab:hover { color: #e2e8f0; background: #334155; }
  .tab.active { color: #38bdf8; background: #1e293b; border-bottom: 2px solid #38bdf8; }

  /* ── Error ── */
  .error-banner {
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 8px 16px;
    background: #7f1d1d;
    color: #fecaca;
    font-size: 12px;
  }
  .dismiss {
    margin-left: auto;
    background: none;
    border: none;
    color: #fecaca;
    cursor: pointer;
    font-size: 14px;
  }

  /* ── Toolbar ── */
  .toolbar {
    display: flex;
    gap: 16px;
    padding: 12px 16px;
    border-bottom: 1px solid #1e293b;
  }
  .toolbar label {
    display: flex;
    align-items: center;
    gap: 8px;
  }
  .label-text {
    font-size: 11px;
    color: #94a3b8;
    text-transform: uppercase;
    letter-spacing: 0.05em;
  }
  select, .ref-input {
    background: #1e293b;
    color: #e2e8f0;
    border: 1px solid #334155;
    border-radius: 4px;
    padding: 4px 8px;
    font-size: 12px;
  }

  /* ── Search ── */
  .search-section { padding: 12px 16px; display: flex; flex-direction: column; gap: 8px; }
  .search-row { display: flex; gap: 8px; }
  .search-row input {
    flex: 1;
    background: #1e293b;
    color: #e2e8f0;
    border: 1px solid #334155;
    border-radius: 6px;
    padding: 8px 12px;
    font-size: 13px;
  }
  .search-row input:focus { border-color: #38bdf8; outline: none; }

  /* ── Buttons ── */
  .btn-primary {
    padding: 6px 16px;
    background: #2563eb;
    color: white;
    border: none;
    border-radius: 6px;
    cursor: pointer;
    font-size: 12px;
    font-weight: 500;
    white-space: nowrap;
  }
  .btn-primary:hover { background: #1d4ed8; }
  .btn-primary:disabled { opacity: 0.5; cursor: not-allowed; }

  .btn-secondary {
    padding: 6px 16px;
    background: #334155;
    color: #e2e8f0;
    border: none;
    border-radius: 6px;
    cursor: pointer;
    font-size: 12px;
    white-space: nowrap;
  }
  .btn-secondary:hover { background: #475569; }
  .btn-secondary:disabled { opacity: 0.5; }

  .btn-sm {
    padding: 2px 8px;
    background: #334155;
    color: #94a3b8;
    border: none;
    border-radius: 4px;
    cursor: pointer;
    font-size: 11px;
  }
  .btn-sm:hover { background: #475569; }
  .btn-sm:disabled { opacity: 0.4; }

  .btn-close {
    background: none;
    border: none;
    color: #94a3b8;
    cursor: pointer;
    font-size: 16px;
    padding: 4px;
  }
  .btn-close:hover { color: #ef4444; }

  .link-btn {
    background: none;
    border: none;
    color: #38bdf8;
    cursor: pointer;
    font-size: 12px;
    padding: 2px 4px;
  }
  .link-btn:hover { color: #7dd3fc; }

  /* ── Code Tab ── */
  .code-tab {
    flex: 1;
    overflow-y: auto;
    display: flex;
    flex-direction: column;
  }

  .results-header {
    padding: 8px 16px;
    font-size: 12px;
    color: #94a3b8;
    display: flex;
    align-items: center;
    gap: 8px;
    border-top: 1px solid #1e293b;
  }
  .results-header strong { color: #38bdf8; }
  .page-info { color: #64748b; font-size: 11px; }

  .results-list { padding: 0 16px 12px; }
  .result-item {
    padding: 8px 12px;
    border: 1px solid #1e293b;
    border-radius: 6px;
    margin-bottom: 6px;
    cursor: pointer;
    transition: border-color 0.2s;
  }
  .result-item:hover { border-color: #334155; background: #1e293b; }

  .result-path { display: flex; align-items: center; gap: 6px; font-size: 13px; }
  .file-icon { font-size: 14px; }
  .path-text { color: #38bdf8; font-family: monospace; font-size: 12px; }

  .text-match {
    margin: 6px 0 0;
    padding: 6px 8px;
    background: #1e293b;
    border-radius: 4px;
    font-size: 11px;
    color: #cbd5e1;
    overflow-x: auto;
    white-space: pre-wrap;
    max-height: 80px;
  }

  /* ── Tree ── */
  .tree-section { padding: 0 16px 16px; border-top: 1px solid #1e293b; }
  .tree-header {
    display: flex;
    align-items: center;
    gap: 12px;
    padding: 12px 0 8px;
    font-size: 13px;
  }

  .breadcrumbs { display: flex; align-items: center; gap: 2px; padding-bottom: 8px; font-size: 12px; }
  .bc-link {
    background: none;
    border: none;
    color: #38bdf8;
    cursor: pointer;
    padding: 0;
    font-size: 12px;
  }
  .bc-link:hover { text-decoration: underline; }
  .bc-sep { color: #475569; }

  .tree-list {
    border: 1px solid #1e293b;
    border-radius: 6px;
    max-height: 300px;
    overflow-y: auto;
  }
  .tree-item {
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 6px 12px;
    cursor: pointer;
    font-size: 12px;
    font-family: monospace;
    border-bottom: 1px solid #0f172a;
  }
  .tree-item:hover { background: #1e293b; }
  .tree-item.dir { color: #38bdf8; }
  .tree-icon { font-size: 14px; }
  .tree-name { flex: 1; }
  .tree-size { color: #64748b; font-size: 11px; }

  /* ── File Viewer ── */
  .file-viewer {
    position: absolute;
    top: 0;
    left: 0;
    right: 0;
    bottom: 0;
    background: #0f172a;
    display: flex;
    flex-direction: column;
    z-index: 100;
  }
  .fv-header {
    display: flex;
    align-items: center;
    gap: 12px;
    padding: 12px 16px;
    border-bottom: 1px solid #1e293b;
    background: #1e293b;
  }
  .fv-path { font-family: monospace; font-size: 12px; color: #38bdf8; flex: 1; }
  .fv-size { font-size: 11px; color: #64748b; }

  .file-content {
    flex: 1;
    overflow: auto;
    padding: 16px;
    font-family: 'SF Mono', 'Fira Code', monospace;
    font-size: 12px;
    line-height: 1.5;
    color: #cbd5e1;
    background: #0f172a;
    margin: 0;
    white-space: pre;
    tab-size: 4;
  }

  /* ── Database Tab ── */
  .db-tab { flex: 1; overflow: hidden; }
  .db-layout { display: flex; height: 100%; }

  .db-sidebar {
    width: 260px;
    min-width: 200px;
    border-right: 1px solid #1e293b;
    overflow-y: auto;
    padding: 12px;
    display: flex;
    flex-direction: column;
    gap: 12px;
  }

  .db-conn-select label, .db-schema-select label {
    display: flex;
    flex-direction: column;
    gap: 4px;
  }
  .db-conn-select select, .db-schema-select select { width: 100%; }

  .section-title {
    font-size: 11px;
    color: #64748b;
    text-transform: uppercase;
    letter-spacing: 0.05em;
    margin-bottom: 4px;
  }

  .table-list-section { flex: 1; overflow: hidden; display: flex; flex-direction: column; }
  .table-list { flex: 1; overflow-y: auto; }
  .table-item {
    display: flex;
    align-items: center;
    gap: 4px;
    padding: 2px 0;
  }
  .table-item.active .table-btn { color: #38bdf8; font-weight: 600; }
  .table-btn {
    flex: 1;
    text-align: left;
    background: none;
    border: none;
    color: #cbd5e1;
    cursor: pointer;
    font-size: 12px;
    font-family: monospace;
    padding: 4px 6px;
    border-radius: 4px;
  }
  .table-btn:hover { background: #1e293b; }
  .query-btn {
    background: none;
    border: none;
    color: #64748b;
    cursor: pointer;
    font-size: 12px;
    padding: 2px 4px;
    border-radius: 3px;
  }
  .query-btn:hover { color: #38bdf8; background: #1e293b; }

  /* ── DB Main ── */
  .db-main {
    flex: 1;
    overflow-y: auto;
    padding: 12px 16px;
    display: flex;
    flex-direction: column;
    gap: 16px;
  }

  .obs-panel {
    border: 1px solid #1e293b;
    border-radius: 8px;
    padding: 12px;
    display: flex;
    flex-direction: column;
    gap: 12px;
    background: linear-gradient(180deg, rgba(30,41,59,0.7), rgba(15,23,42,0.95));
  }
  .obs-header {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    font-size: 13px;
  }
  .obs-summary-grid {
    display: grid;
    grid-template-columns: repeat(5, minmax(0, 1fr));
    gap: 10px;
  }
  .obs-stat {
    background: #111827;
    border: 1px solid #1f2937;
    border-radius: 8px;
    padding: 10px;
    display: flex;
    flex-direction: column;
    gap: 4px;
  }
  .obs-stat.warning { border-color: #d97706; }
  .obs-stat.critical { border-color: #dc2626; }
  .obs-stat-value {
    font-size: 18px;
    font-weight: 700;
    color: #f8fafc;
    text-transform: capitalize;
  }
  .obs-stat-label {
    font-size: 11px;
    text-transform: uppercase;
    letter-spacing: 0.06em;
    color: #94a3b8;
  }
  .obs-anomaly-list {
    display: flex;
    flex-wrap: wrap;
    gap: 8px;
  }
  .obs-anomaly {
    min-width: 220px;
    flex: 1;
    display: flex;
    flex-direction: column;
    gap: 4px;
    border: 1px solid #334155;
    border-radius: 8px;
    padding: 8px 10px;
    font-size: 12px;
    background: #0f172a;
  }
  .obs-anomaly.warning { border-color: #d97706; }
  .obs-anomaly.critical { border-color: #dc2626; }
  .obs-grid {
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: 12px;
  }
  .obs-grid-bottom {
    align-items: start;
  }
  .obs-card {
    border: 1px solid #1f2937;
    border-radius: 8px;
    padding: 10px;
    background: #0b1220;
    min-height: 180px;
  }
  .obs-card-scroll {
    max-height: 360px;
    overflow-y: auto;
  }
  .obs-card-header {
    font-size: 12px;
    text-transform: uppercase;
    letter-spacing: 0.06em;
    color: #94a3b8;
    margin-bottom: 10px;
  }
  .obs-card-header-row {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 10px;
    margin-bottom: 10px;
  }
  .obs-card-header-row .obs-card-header {
    margin-bottom: 0;
  }
  .obs-hint {
    margin-bottom: 8px;
    font-size: 11px;
    color: #64748b;
  }
  .topology-meta {
    display: flex;
    gap: 12px;
    margin-bottom: 10px;
    font-size: 11px;
    color: #94a3b8;
    align-items: center;
    flex-wrap: wrap;
  }
  .map-controls {
    display: flex;
    align-items: center;
    gap: 8px;
    margin-left: auto;
  }
  .map-zoom-label {
    min-width: 52px;
    text-align: center;
    color: #cbd5e1;
  }
  .rendered-map {
    min-height: 260px;
    overflow: auto;
  }
  .d3-mini-map {
    width: 100%;
    min-height: 280px;
    max-height: 400px;
    border: 1px solid #1e293b;
    border-radius: 8px;
    background: #0a1120;
    overflow: hidden;
    margin-top: 8px;
  }
  .d3-mini-map :global(svg) {
    width: 100%;
    height: 100%;
    display: block;
  }
  .d3-mini-map :global(text) {
    font-family: 'JetBrains Mono', 'SF Mono', 'Cascadia Code', monospace;
    pointer-events: none;
  }
  .obs-table-wrap {
    max-height: 220px;
    overflow: auto;
    border: 1px solid #1e293b;
    border-radius: 6px;
  }
  .obs-table {
    width: 100%;
    border-collapse: collapse;
    font-size: 11px;
  }
  .obs-table th,
  .obs-table td {
    padding: 6px 8px;
    text-align: left;
    border-bottom: 1px solid #0f172a;
  }
  .obs-table th {
    position: sticky;
    top: 0;
    background: #111827;
    color: #94a3b8;
    text-transform: uppercase;
    font-size: 10px;
  }
  .obs-table tbody tr:hover { background: #1e293b; }
  .obs-table tbody tr.session-alert { background: rgba(217, 119, 6, 0.12); }
  .interactive-row {
    cursor: pointer;
  }
  .session-subnet-cell {
    display: flex;
    flex-direction: column;
    gap: 2px;
  }
  .session-flag {
    color: #f59e0b;
    font-size: 10px;
    text-transform: uppercase;
    letter-spacing: 0.04em;
  }
  .truncate {
    max-width: 280px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .perf-metric-list {
    display: flex;
    flex-direction: column;
    gap: 6px;
  }
  .perf-metric-row {
    display: flex;
    justify-content: space-between;
    gap: 10px;
    font-size: 12px;
    padding: 6px 0;
    border-bottom: 1px solid #111827;
  }
  .mini-list-title {
    margin-top: 10px;
    margin-bottom: 6px;
    font-size: 11px;
    color: #94a3b8;
    text-transform: uppercase;
    letter-spacing: 0.05em;
  }
  .mini-list {
    display: flex;
    flex-direction: column;
    gap: 8px;
  }
  .mini-list-item {
    display: flex;
    flex-direction: column;
    gap: 3px;
    padding: 8px;
    border-radius: 6px;
    background: #111827;
    font-size: 12px;
  }
  .interactive-card {
    cursor: pointer;
    transition: border-color 0.2s ease, background 0.2s ease;
  }
  .interactive-card:hover,
  .interactive-card:focus-visible,
  .interactive-row:focus-visible {
    outline: none;
    border-color: #38bdf8;
    background: #172033;
  }
  .mini-list-item.warning { border-left: 3px solid #d97706; }
  .mini-list-item.critical { border-left: 3px solid #dc2626; }
  .mini-list-item code {
    font-size: 11px;
    color: #93c5fd;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .mermaid-container.compact {
    min-height: 240px;
    overflow: auto;
  }
  .detail-modal-backdrop {
    position: fixed;
    inset: 0;
    z-index: 220;
    background: rgba(2, 6, 23, 0.82);
    display: flex;
    align-items: center;
    justify-content: center;
    padding: 24px;
  }
  .detail-modal {
    width: min(960px, 100%);
    max-height: calc(100vh - 48px);
    overflow: auto;
    border: 1px solid #334155;
    border-radius: 14px;
    background: #0b1220;
    box-shadow: 0 30px 80px rgba(0, 0, 0, 0.5);
  }
  .detail-modal-map {
    width: min(98vw, 100%);
    height: calc(100vh - 48px);
    max-height: calc(100vh - 48px);
    display: flex;
    flex-direction: column;
  }
  .detail-modal-header {
    display: flex;
    align-items: flex-start;
    justify-content: space-between;
    gap: 16px;
    padding: 18px 20px 12px;
    border-bottom: 1px solid #1e293b;
  }
  .detail-modal-header h3 {
    margin: 0;
    font-size: 18px;
    color: #e2e8f0;
  }
  .detail-modal-header p {
    margin: 4px 0 0;
    color: #94a3b8;
    font-size: 12px;
  }
  .topology-meta-modal {
    padding: 12px 20px 0;
  }
  .detail-map-frame {
    flex: 1;
    overflow: hidden;
    padding: 16px 20px 20px;
    position: relative;
  }
  .detail-d3-map {
    width: 100%;
    height: 100%;
    min-height: 560px;
    border: 1px solid #1e293b;
    border-radius: 10px;
    background: #0a1120;
    overflow: hidden;
  }
  .detail-d3-map :global(svg) {
    width: 100%;
    height: 100%;
    display: block;
    cursor: grab;
  }
  .detail-d3-map :global(svg:active) {
    cursor: grabbing;
  }
  .detail-d3-map :global(.d3-map-node) {
    cursor: default;
  }
  .detail-d3-map :global(.d3-map-node text) {
    pointer-events: none;
    font-family: 'JetBrains Mono', 'SF Mono', 'Cascadia Code', monospace;
  }
  .detail-d3-map :global(.d3-map-edge-labels text) {
    pointer-events: none;
    font-family: 'JetBrains Mono', 'SF Mono', 'Cascadia Code', monospace;
  }
  .detail-grid {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(260px, 1fr));
    gap: 12px;
    padding: 20px;
  }
  .detail-item {
    padding: 12px;
    border: 1px solid #1e293b;
    border-radius: 10px;
    background: #111827;
  }
  .detail-key {
    display: block;
    margin-bottom: 8px;
    font-size: 11px;
    text-transform: uppercase;
    letter-spacing: 0.05em;
    color: #94a3b8;
  }
  .detail-value,
  .detail-json-block {
    margin: 0;
    white-space: pre-wrap;
    word-break: break-word;
    color: #dbeafe;
    font-size: 12px;
    line-height: 1.45;
    font-family: 'SF Mono', 'Fira Code', monospace;
  }
  .detail-json-block {
    padding: 0 20px 20px;
  }
  .issue-query-section {
    padding: 0 20px 20px;
  }
  .issue-query-header {
    margin-bottom: 10px;
    font-size: 12px;
    text-transform: uppercase;
    letter-spacing: 0.06em;
    color: #94a3b8;
  }
  .issue-query-list {
    display: flex;
    flex-direction: column;
    gap: 12px;
  }
  .issue-query-card {
    border: 1px solid #1e293b;
    border-radius: 10px;
    background: #111827;
    padding: 12px;
  }
  .issue-query-meta {
    display: flex;
    flex-wrap: wrap;
    gap: 8px 12px;
    margin-bottom: 10px;
    font-size: 11px;
    color: #94a3b8;
  }
  .issue-query-meta strong {
    color: #e2e8f0;
  }
  .issue-query-text {
    max-height: 220px;
    overflow: auto;
    background: #0b1220;
    border-radius: 8px;
    padding: 10px;
  }

  @media (max-width: 1200px) {
    .obs-summary-grid,
    .obs-grid {
      grid-template-columns: 1fr;
    }
  }

  @media (max-width: 720px) {
    .detail-modal-backdrop {
      padding: 12px;
    }
    .detail-modal,
    .detail-modal-map {
      width: 100%;
      height: calc(100vh - 24px);
      max-height: calc(100vh - 24px);
    }
    .detail-grid {
      grid-template-columns: 1fr;
      padding: 16px;
    }
  }

  .table-detail {
    border: 1px solid #1e293b;
    border-radius: 8px;
    padding: 12px;
  }
  .table-detail h3 {
    margin: 0 0 8px;
    font-size: 14px;
    color: #38bdf8;
    font-family: monospace;
  }

  .col-grid {
    display: grid;
    grid-template-columns: 1fr 1fr 80px 1fr;
    gap: 8px;
    padding: 4px 0;
    font-size: 12px;
    border-bottom: 1px solid #0f172a;
  }
  .col-grid.header {
    color: #64748b;
    text-transform: uppercase;
    font-size: 10px;
    letter-spacing: 0.05em;
    border-bottom: 1px solid #1e293b;
  }
  .col-name { color: #38bdf8; font-family: monospace; }
  .col-type { color: #a78bfa; font-family: monospace; }
  .col-null { color: #94a3b8; }
  .col-default { color: #64748b; font-family: monospace; font-size: 11px; }

  /* ── Query Runner ── */
  .query-section {
    border: 1px solid #1e293b;
    border-radius: 8px;
    padding: 12px;
  }
  .query-header {
    display: flex;
    align-items: center;
    gap: 12px;
    margin-bottom: 8px;
    font-size: 13px;
  }
  .guardrails-badge {
    font-size: 11px;
    color: #22c55e;
    background: #14532d;
    padding: 2px 8px;
    border-radius: 10px;
  }
  .max-rows-label {
    margin-left: auto;
    font-size: 11px;
    color: #94a3b8;
    display: flex;
    align-items: center;
    gap: 4px;
  }
  .max-rows-input {
    width: 60px;
    background: #1e293b;
    color: #e2e8f0;
    border: 1px solid #334155;
    border-radius: 4px;
    padding: 2px 6px;
    font-size: 11px;
    text-align: center;
  }

  .query-input {
    width: 100%;
    background: #1e293b;
    color: #e2e8f0;
    border: 1px solid #334155;
    border-radius: 6px;
    padding: 10px 12px;
    font-family: 'SF Mono', 'Fira Code', monospace;
    font-size: 12px;
    resize: vertical;
    box-sizing: border-box;
  }
  .query-input:focus { border-color: #38bdf8; outline: none; }

  .query-actions {
    display: flex;
    gap: 8px;
    margin-top: 8px;
  }
  .query-actions kbd {
    font-size: 10px;
    color: #94a3b8;
    margin-left: 4px;
  }

  /* ── Query Results ── */
  .query-result { margin-top: 12px; }
  .result-meta {
    display: flex;
    gap: 16px;
    font-size: 12px;
    color: #94a3b8;
    margin-bottom: 8px;
  }
  .warning-badge { color: #f59e0b; }

  .warnings { margin-bottom: 8px; }
  .warning-item {
    font-size: 11px;
    color: #f59e0b;
    padding: 2px 0;
  }

  .result-table-wrapper { overflow-x: auto; border-radius: 6px; border: 1px solid #1e293b; }
  .result-table {
    width: 100%;
    border-collapse: collapse;
    font-size: 12px;
    font-family: monospace;
  }
  .result-table th {
    background: #1e293b;
    color: #94a3b8;
    text-align: left;
    padding: 6px 10px;
    font-weight: 500;
    font-size: 11px;
    text-transform: uppercase;
    letter-spacing: 0.03em;
    position: sticky;
    top: 0;
  }
  .result-table td {
    padding: 5px 10px;
    color: #cbd5e1;
    border-bottom: 1px solid #0f172a;
    white-space: nowrap;
    max-width: 300px;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .result-table tbody tr:hover { background: #1e293b; }

  /* ── Shared ── */
  .loading { padding: 12px; color: #64748b; font-size: 12px; text-align: center; }
  .empty-state { padding: 12px; color: #475569; font-size: 12px; text-align: center; }

  /* ── AI Buttons ── */
  .btn-ai {
    padding: 6px 14px;
    background: linear-gradient(135deg, #6366f1, #8b5cf6);
    color: white;
    border: none;
    border-radius: 6px;
    cursor: pointer;
    font-size: 12px;
    font-weight: 500;
    white-space: nowrap;
    transition: all 0.2s;
  }
  .btn-ai:hover { background: linear-gradient(135deg, #4f46e5, #7c3aed); }
  .btn-ai:disabled { opacity: 0.5; cursor: not-allowed; }

  .btn-ai-sm {
    padding: 3px 10px;
    background: #1e1b4b;
    color: #a78bfa;
    border: 1px solid #312e81;
    border-radius: 5px;
    cursor: pointer;
    font-size: 11px;
    font-weight: 500;
    white-space: nowrap;
    transition: all 0.2s;
  }
  .btn-ai-sm:hover { background: #312e81; border-color: #6366f1; color: #c4b5fd; }
  .btn-ai-sm:disabled { opacity: 0.4; cursor: not-allowed; }

  /* ── AI Generate SQL ── */
  .ai-generate-section {
    border: 1px solid #312e81;
    border-radius: 8px;
    padding: 10px 12px;
    background: linear-gradient(180deg, #0f0a2e 0%, #0f172a 100%);
  }
  .ai-gen-header {
    display: flex;
    align-items: center;
    gap: 8px;
    margin-bottom: 8px;
    font-size: 13px;
  }
  .ai-gen-icon { font-size: 16px; }
  .ai-gen-row {
    display: flex;
    gap: 8px;
  }
  .ai-gen-input {
    flex: 1;
    background: #1e293b;
    color: #e2e8f0;
    border: 1px solid #334155;
    border-radius: 6px;
    padding: 8px 12px;
    font-size: 12px;
  }
  .ai-gen-input:focus { border-color: #6366f1; outline: none; }
  .ai-gen-input::placeholder { color: #475569; }

  /* ── Query History ── */
  .query-history {
    border: 1px solid #1e293b;
    border-radius: 6px;
    max-height: 160px;
    overflow-y: auto;
    margin-bottom: 8px;
    background: #0f172a;
  }
  .history-item {
    display: flex;
    flex-direction: column;
    width: 100%;
    text-align: left;
    padding: 6px 10px;
    background: none;
    border: none;
    border-bottom: 1px solid #1e293b;
    cursor: pointer;
    color: #cbd5e1;
    transition: background 0.15s;
  }
  .history-item:hover { background: #1e293b; }
  .history-query {
    font-family: 'SF Mono', 'Fira Code', monospace;
    font-size: 11px;
    color: #38bdf8;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .history-meta {
    font-size: 10px;
    color: #475569;
    margin-top: 2px;
  }

  /* ── Table Detail Header ── */
  .table-detail-header {
    display: flex;
    align-items: center;
    justify-content: space-between;
    margin-bottom: 8px;
  }
  .table-detail-header h3 {
    margin: 0;
    font-size: 14px;
    color: #38bdf8;
    font-family: monospace;
  }

  /* ── AI Results Panel ── */
  .ai-results-panel {
    border: 1px solid #312e81;
    border-radius: 8px;
    background: linear-gradient(180deg, #0f0a2e 0%, #0f172a 100%);
    overflow: hidden;
  }
  .ai-results-header {
    display: flex;
    align-items: center;
    justify-content: space-between;
    padding: 8px 12px;
    background: #1e1b4b;
    font-size: 13px;
    font-weight: 600;
    color: #c4b5fd;
  }
  .ai-results-body {
    padding: 12px;
    font-size: 13px;
    line-height: 1.6;
    color: #e2e8f0;
    max-height: 400px;
    overflow-y: auto;
  }
  .ai-results-body :global(h3) { color: #a78bfa; margin: 12px 0 4px; font-size: 14px; }
  .ai-results-body :global(h4) { color: #a78bfa; margin: 10px 0 4px; font-size: 13px; }
  .ai-results-body :global(strong) { color: #c4b5fd; }
  .ai-results-body :global(code) {
    background: #1e293b; padding: 1px 5px; border-radius: 3px; font-size: 12px; color: #38bdf8;
  }
  .ai-results-body :global(li) { margin: 2px 0; padding-left: 8px; }
  .ai-results-body :global(.ai-code-block) {
    background: #1e293b;
    padding: 10px 12px;
    border-radius: 6px;
    font-family: 'SF Mono', 'Fira Code', monospace;
    font-size: 12px;
    overflow-x: auto;
    color: #e2e8f0;
    margin: 8px 0;
    border: 1px solid #334155;
  }
  .ai-loading-indicator {
    padding: 20px;
    text-align: center;
    color: #a78bfa;
    font-size: 13px;
    animation: pulse 1.5s infinite;
  }
  @keyframes pulse { 0%,100% { opacity: 1; } 50% { opacity: 0.5; } }
  .ai-error {
    padding: 12px;
    color: #fca5a5;
    background: #450a0a;
    font-size: 12px;
    border-radius: 6px;
    margin: 8px;
  }

  /* ── Code File Viewer AI Overlay ── */
  .ai-result-overlay {
    border-top: 1px solid #312e81;
    background: #0f0a2e;
    max-height: 40%;
    overflow-y: auto;
  }
  .ai-result-header {
    display: flex;
    align-items: center;
    justify-content: space-between;
    padding: 8px 12px;
    background: #1e1b4b;
    font-size: 13px;
    font-weight: 600;
    color: #c4b5fd;
    position: sticky;
    top: 0;
  }
  .ai-result-body {
    padding: 12px;
    font-size: 13px;
    line-height: 1.6;
    color: #e2e8f0;
  }
  .ai-result-body :global(strong) { color: #c4b5fd; }
  .ai-result-body :global(code) {
    background: #1e293b; padding: 1px 5px; border-radius: 3px; font-size: 12px; color: #38bdf8;
  }

  /* ── File Viewer AI Action Bar ── */
  .fv-ai-bar {
    display: flex;
    align-items: center;
    gap: 6px;
    padding: 6px 16px;
    background: linear-gradient(180deg, #1e1b4b 0%, #0f172a 100%);
    border-bottom: 1px solid #312e81;
    flex-wrap: wrap;
  }
  .ai-bar-label {
    font-size: 11px;
    color: #a78bfa;
    font-weight: 600;
    margin-right: 4px;
  }

  /* ── Schema-level AI actions ── */
  .db-schema-ai {
    display: flex;
    flex-direction: column;
    gap: 6px;
    padding: 8px 0;
    border-top: 1px solid #1e293b;
  }
  .compare-section {
    display: flex;
    gap: 4px;
    align-items: center;
  }
  .compare-select {
    flex: 1;
    background: #1e293b;
    color: #e2e8f0;
    border: 1px solid #334155;
    border-radius: 4px;
    padding: 3px 6px;
    font-size: 11px;
  }

  /* ── Table AI Actions ── */
  .table-ai-actions {
    display: flex;
    align-items: center;
    gap: 6px;
    flex-wrap: wrap;
  }
  .mock-data-row {
    display: flex;
    align-items: center;
    gap: 4px;
  }
  .mock-rows-input {
    width: 44px;
    background: #1e293b;
    color: #e2e8f0;
    border: 1px solid #334155;
    border-radius: 4px;
    padding: 2px 4px;
    font-size: 11px;
    text-align: center;
  }

  /* ── Mermaid / Diagram Rendering ── */
  .ai-results-panel.diagram-mode {
    min-height: 400px;
    display: flex;
    flex-direction: column;
  }
  .ai-results-body.diagram-body {
    max-height: none;
    overflow: auto;
    flex: 1;
  }
  .ai-results-panel.diagram-mode :global(.mermaid-container) {
    margin: 12px 0;
    padding: 16px;
    background: #0f172a;
    border: 1px solid #312e81;
    border-radius: 8px;
    overflow: auto;
    text-align: center;
  }
  .ai-results-panel.diagram-mode :global(.mermaid-rendered) {
    min-height: 200px;
  }
  .ai-results-panel.diagram-mode :global(.mermaid-rendered svg) {
    max-width: 100%;
    height: auto;
  }
  .ai-results-panel :global(.mermaid-loading) {
    padding: 20px;
    color: #a78bfa;
    font-size: 13px;
    animation: pulse 1.5s infinite;
  }
  .ai-results-panel :global(.mermaid-error) {
    padding: 8px;
    color: #fca5a5;
    font-size: 12px;
    margin-top: 8px;
  }
  .ai-header-actions {
    display: flex;
    align-items: center;
    gap: 6px;
  }

  /* ── Query Performance Panel ── */
  .obs-card-full {
    border: 1px solid #1f2937;
    border-radius: 8px;
    padding: 10px;
    background: #0b1220;
    margin-top: 12px;
  }
  .sq-chart-section {
    margin-bottom: 14px;
  }
  .sq-chart-title {
    font-size: 12px;
    text-transform: uppercase;
    letter-spacing: 0.06em;
    color: #94a3b8;
    margin-bottom: 8px;
  }
  .sq-chart {
    width: 100%;
    min-height: 120px;
    overflow-x: auto;
    background: #0a1120;
    border: 1px solid #1e293b;
    border-radius: 8px;
    padding: 8px 0;
  }
  .sq-chart :global(svg) {
    display: block;
  }
  .sq-filter-bar {
    margin-bottom: 10px;
  }
  .sq-filter-input {
    width: 100%;
    padding: 8px 12px;
    font-size: 12px;
    border: 1px solid #334155;
    border-radius: 6px;
    background: #1e293b;
    color: #e2e8f0;
    outline: none;
    transition: border-color 0.2s;
  }
  .sq-filter-input:focus {
    border-color: #38bdf8;
  }
  .sq-filter-input::placeholder {
    color: #64748b;
  }
  .sq-table-wrap {
    max-height: 400px;
  }
  .sq-table th {
    white-space: nowrap;
  }
  .sq-query-cell {
    max-width: 320px;
    font-family: 'JetBrains Mono', 'SF Mono', monospace;
    font-size: 11px;
  }
  .sq-op-badge {
    display: inline-block;
    padding: 1px 6px;
    border-radius: 3px;
    font-size: 10px;
    font-weight: 600;
    text-transform: uppercase;
    background: #1e293b;
    color: #93c5fd;
    border: 1px solid #334155;
  }
  .sq-num {
    font-family: 'JetBrains Mono', 'SF Mono', monospace;
    text-align: right;
  }
  .sq-risk-badge {
    display: inline-block;
    padding: 2px 8px;
    border-radius: 10px;
    font-size: 10px;
    font-weight: 700;
    text-transform: uppercase;
    letter-spacing: 0.04em;
  }
  .sq-last-seen {
    white-space: nowrap;
    font-size: 10px;
    color: #94a3b8;
  }
  .sq-expanded-row td {
    background: #111827;
    padding: 0;
  }
  .sq-expanded-content {
    padding: 12px 14px;
  }
  .sq-expanded-label {
    font-size: 10px;
    text-transform: uppercase;
    letter-spacing: 0.05em;
    color: #94a3b8;
    margin-bottom: 6px;
  }
  .sq-expanded-query {
    margin: 0;
    padding: 10px;
    background: #0b1220;
    border-radius: 6px;
    color: #93c5fd;
    font-size: 11px;
    font-family: 'JetBrains Mono', 'SF Mono', monospace;
    white-space: pre-wrap;
    word-break: break-word;
    max-height: 200px;
    overflow: auto;
  }
  .sq-expanded-meta {
    margin-top: 10px;
    display: flex;
    flex-wrap: wrap;
    gap: 8px 16px;
    font-size: 11px;
    color: #94a3b8;
  }
  .sq-expanded-meta strong {
    color: #e2e8f0;
  }
  .sq-expanded-meta code {
    font-size: 10px;
    color: #64748b;
  }

  /* ── Pagination ── */
  .pagination-bar {
    display: flex;
    align-items: center;
    justify-content: center;
    gap: 12px;
    padding: 10px 0 4px;
  }
  .btn-page {
    padding: 4px 12px;
    font-size: 12px;
    border: 1px solid #334155;
    border-radius: 6px;
    background: #1e293b;
    color: #e2e8f0;
    cursor: pointer;
    transition: all 0.15s;
  }
  .btn-page:hover:not(:disabled) {
    background: #334155;
    border-color: #38bdf8;
  }
  .btn-page:disabled {
    opacity: 0.35;
    cursor: default;
  }
  .page-info {
    font-size: 11px;
    color: #94a3b8;
  }

  /* ── Incident no-query hint ── */
  .issue-query-none {
    padding: 8px 10px;
    background: #111827;
    border-radius: 6px;
    border: 1px dashed #334155;
    font-size: 11px;
    color: #94a3b8;
    font-style: italic;
  }
  .issue-query-card.interactive-card {
    cursor: pointer;
    transition: border-color 0.2s ease, background 0.2s ease;
  }
  .issue-query-card.interactive-card:hover {
    border-color: #38bdf8;
    background: #172033;
  }
  .issue-query-click-hint {
    margin-left: auto;
    color: #38bdf8;
    font-size: 10px;
    opacity: 0.6;
    transition: opacity 0.15s;
  }
  .issue-query-card.interactive-card:hover .issue-query-click-hint {
    opacity: 1;
  }
</style>
