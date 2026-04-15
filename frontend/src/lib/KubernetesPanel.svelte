<script lang="ts">
  import { onMount, onDestroy } from 'svelte';
  import {
    GetK8sContexts, GetK8sCurrentContext, SetK8sContext,
    GetK8sNamespaces, GetK8sPods, GetK8sPodLogs,
    GetK8sPodMetrics, GetK8sNodeMetrics,
    ExecInPod,
    K8sGetResource, K8sGetResourceYAML, K8sApplyYAML,
    K8sDeleteResource, K8sScaleDeployment, K8sRestartDeployment,
    K8sGetCRDs, K8sGetCRDResources, K8sGetAPIResources,
    K8sDescribeResource, K8sGetContainers, K8sGetEvents,
    K8sStartPortForward, K8sStopPortForward, K8sListPortForwards,
  } from '../../wailsjs/go/main/App';
  import K8sAIPanel from './K8sAIPanel.svelte';

  // --- State ---
  let contexts: string[] = [];
  let selectedContext = '';
  let namespaces: string[] = [];
  let selectedNamespace = '';
  let error = '';
  let loading = false;
  let initialLoad = true;

  // Toast notifications
  let toasts: { id: number; message: string; type: 'success' | 'error' | 'info' }[] = [];
  let toastId = 0;
  function toast(message: string, type: 'success' | 'error' | 'info' = 'info') {
    const id = ++toastId;
    toasts = [...toasts, { id, message, type }];
    setTimeout(() => { toasts = toasts.filter(t => t.id !== id); }, 4000);
  }

  // Resource navigation
  type ResourceKind = 'overview' | 'pods' | 'deployments' | 'statefulsets' | 'daemonsets' | 'replicasets' | 'jobs' | 'cronjobs'
    | 'services' | 'ingresses' | 'networkpolicies' | 'endpoints'
    | 'configmaps' | 'secrets' | 'serviceaccounts' | 'resourcequotas' | 'limitranges' | 'hpa'
    | 'persistentvolumes' | 'persistentvolumeclaims' | 'storageclasses'
    | 'roles' | 'rolebindings' | 'clusterroles' | 'clusterrolebindings'
    | 'events' | 'nodes' | 'crds' | 'crd-instances';
  let activeKind: ResourceKind = 'overview';
  let resources: any[] = [];
  let selectedResource: any = null;

  // Search / filter
  let searchQuery = '';
  let searchFocused = false;

  // Sorting
  let sortKey = '';
  let sortAsc = true;

  $: filteredResources = (() => {
    let list = searchQuery
      ? resources.filter(r => Object.values(r).some(v => typeof v === 'string' && v.toLowerCase().includes(searchQuery.toLowerCase())))
      : resources;
    if (sortKey) {
      list = [...list].sort((a, b) => {
        const av = a[sortKey] ?? '';
        const bv = b[sortKey] ?? '';
        const cmp = typeof av === 'number' && typeof bv === 'number' ? av - bv : String(av).localeCompare(String(bv));
        return sortAsc ? cmp : -cmp;
      });
    }
    return list;
  })();

  function toggleSort(key: string) {
    if (sortKey === key) { sortAsc = !sortAsc; }
    else { sortKey = key; sortAsc = true; }
  }

  // Auto-refresh for resource list
  let autoRefreshEnabled = false;
  let autoRefreshInterval: ReturnType<typeof setInterval> | null = null;
  function toggleAutoRefresh() {
    autoRefreshEnabled = !autoRefreshEnabled;
    if (autoRefreshEnabled) {
      autoRefreshInterval = setInterval(() => {
        if (activeKind === 'overview') loadOverview();
        else loadResources();
      }, 10000);
    } else if (autoRefreshInterval) {
      clearInterval(autoRefreshInterval);
      autoRefreshInterval = null;
    }
  }

  // Sidebar collapsed groups
  let collapsedGroups: Record<string, boolean> = {};

  // Panel collapse/expand
  let sidebarCollapsed = false;
  let detailExpanded = false;

  // Panel resize widths
  let k8sSidebarWidth = 190;
  let k8sDetailWidth = 500;
  let k8sAIWidth = 420;
  let k8sResizing: '' | 'sidebar' | 'detail' | 'ai' = '';

  // CRD support
  let crdList: any[] = [];
  let selectedCRD = '';

  // Right panel modes
  type PanelMode = 'none' | 'properties' | 'yaml' | 'describe' | 'logs' | 'shell' | 'metrics' | 'ai';
  let panelMode: PanelMode = 'none';
  let yamlContent = '';
  let describeContent = '';
  let applyStatus = '';

  // Properties tab state
  let resourceEvents: any[] = [];
  let secretVisible: Record<string, boolean> = {};
  let propertiesLoading = false;

  // Derived: pod phase CSS class for Properties tab
  $: podPhaseClass = selectedResource?._raw?.status?.phase
    ? 'props-status-' + (selectedResource._raw.status.phase as string).toLowerCase()
    : '';
  $: podIsReady = (selectedResource?._raw?.status?.conditions || []).some(
    (c: any) => c.type === 'Ready' && c.status === 'True'
  );

  // AI panel
  let showAIPanel = false;

  function toggleAIPanel() {
    showAIPanel = !showAIPanel;
    // If detail panel is open with AI, close it when toggling standalone
    if (showAIPanel && panelMode === 'ai') panelMode = 'none';
  }

  function startK8sResize(which: 'sidebar' | 'detail' | 'ai', e: MouseEvent) {
    e.preventDefault();
    k8sResizing = which;
    const startX = e.clientX;
    const startW = which === 'sidebar' ? k8sSidebarWidth : which === 'detail' ? k8sDetailWidth : k8sAIWidth;

    function onMove(ev: MouseEvent) {
      const delta = ev.clientX - startX;
      if (which === 'sidebar') {
        k8sSidebarWidth = Math.max(120, Math.min(350, startW + delta));
      } else if (which === 'detail') {
        // detail panel grows leftward, so subtract delta
        k8sDetailWidth = Math.max(300, Math.min(900, startW - delta));
      } else {
        // AI panel grows leftward
        k8sAIWidth = Math.max(280, Math.min(700, startW - delta));
      }
    }

    function onUp() {
      k8sResizing = '';
      window.removeEventListener('mousemove', onMove);
      window.removeEventListener('mouseup', onUp);
    }

    window.addEventListener('mousemove', onMove);
    window.addEventListener('mouseup', onUp);
  }

  function handleAIApplyYAML(e: CustomEvent<string>) {
    const yaml = e.detail;
    if (yaml) {
      yamlContent = yaml;
      panelMode = 'yaml';
      showAIPanel = false;
      toast('YAML loaded from AI — review and click Apply', 'info');
    }
  }

  // Logs
  let logContent = '';
  let logContainer = '';
  let logContainers: string[] = [];
  let logTailLines = 200;
  let logAutoRefresh = false;
  let logInterval: ReturnType<typeof setInterval> | null = null;
  let logSearch = '';

  // Shell
  let shellCommand = '';
  let shellOutput = '';
  let shellHistory: { cmd: string; out: string }[] = [];
  let shellContainer = '';
  let shellContainers: string[] = [];

  // Scale dialog
  let showScaleDialog = false;
  let scaleTarget = '';
  let scaleReplicas = 1;

  // Port forwarding
  let showPortForwardDialog = false;
  let pfResource = '';
  let pfResourceType = 'pod';
  let pfLocalPort = 8080;
  let pfRemotePort = 80;
  let activePortForwards: any[] = [];
  let showPortForwards = false;
  let pfRefreshInterval: ReturnType<typeof setInterval> | null = null;

  // Overview / metrics
  let overviewData: { podCount: number; deployCount: number; svcCount: number; nodeCount: number; nsCount: number; eventWarnings: number; podMetrics: any[]; nodeMetrics: any[] } = {
    podCount: 0, deployCount: 0, svcCount: 0, nodeCount: 0, nsCount: 0, eventWarnings: 0, podMetrics: [], nodeMetrics: [],
  };
  let metricsData: { podMetrics: any[]; nodeMetrics: any[] } = { podMetrics: [], nodeMetrics: [] };

  // --- Resource sidebar groups ---
  const resourceGroups = [
    { label: 'Cluster', items: [
      { kind: 'overview' as ResourceKind, label: 'Overview', icon: '◎' },
      { kind: 'nodes' as ResourceKind, label: 'Nodes', icon: '◉' },
      { kind: 'events' as ResourceKind, label: 'Events', icon: '⚡' },
    ]},
    { label: 'Workloads', items: [
      { kind: 'pods' as ResourceKind, label: 'Pods', icon: '⊡' },
      { kind: 'deployments' as ResourceKind, label: 'Deployments', icon: '⟐' },
      { kind: 'statefulsets' as ResourceKind, label: 'StatefulSets', icon: '⊟' },
      { kind: 'daemonsets' as ResourceKind, label: 'DaemonSets', icon: '⊠' },
      { kind: 'replicasets' as ResourceKind, label: 'ReplicaSets', icon: '⊞' },
      { kind: 'jobs' as ResourceKind, label: 'Jobs', icon: '▷' },
      { kind: 'cronjobs' as ResourceKind, label: 'CronJobs', icon: '⏱' },
    ]},
    { label: 'Network', items: [
      { kind: 'services' as ResourceKind, label: 'Services', icon: '⊛' },
      { kind: 'ingresses' as ResourceKind, label: 'Ingresses', icon: '⇥' },
      { kind: 'endpoints' as ResourceKind, label: 'Endpoints', icon: '⊙' },
      { kind: 'networkpolicies' as ResourceKind, label: 'NetworkPolicies', icon: '⛔' },
    ]},
    { label: 'Config', items: [
      { kind: 'configmaps' as ResourceKind, label: 'ConfigMaps', icon: '⊞' },
      { kind: 'secrets' as ResourceKind, label: 'Secrets', icon: '⊘' },
      { kind: 'serviceaccounts' as ResourceKind, label: 'ServiceAccounts', icon: '👤' },
      { kind: 'hpa' as ResourceKind, label: 'HPA', icon: '↕' },
      { kind: 'resourcequotas' as ResourceKind, label: 'ResourceQuotas', icon: '⊜' },
      { kind: 'limitranges' as ResourceKind, label: 'LimitRanges', icon: '⊝' },
    ]},
    { label: 'Storage', items: [
      { kind: 'persistentvolumes' as ResourceKind, label: 'PersistentVolumes', icon: '💾' },
      { kind: 'persistentvolumeclaims' as ResourceKind, label: 'PVCs', icon: '📀' },
      { kind: 'storageclasses' as ResourceKind, label: 'StorageClasses', icon: '🗄' },
    ]},
    { label: 'RBAC', items: [
      { kind: 'roles' as ResourceKind, label: 'Roles', icon: '🔑' },
      { kind: 'rolebindings' as ResourceKind, label: 'RoleBindings', icon: '🔗' },
      { kind: 'clusterroles' as ResourceKind, label: 'ClusterRoles', icon: '🔐' },
      { kind: 'clusterrolebindings' as ResourceKind, label: 'ClusterRoleBindings', icon: '⛓' },
    ]},
    { label: 'Custom Resources', items: [
      { kind: 'crds' as ResourceKind, label: 'CRDs', icon: '⧉' },
    ]},
  ];

  // --- Init ---
  onMount(async () => {
    await loadContexts();
    await loadNamespaces();
    await loadOverview();
    initialLoad = false;
    document.addEventListener('keydown', handleGlobalKeydown);
  });

  onDestroy(() => {
    if (logInterval) clearInterval(logInterval);
    if (pfRefreshInterval) clearInterval(pfRefreshInterval);
    if (autoRefreshInterval) clearInterval(autoRefreshInterval);
    document.removeEventListener('keydown', handleGlobalKeydown);
  });

  function handleGlobalKeydown(e: KeyboardEvent) {
    if ((e.metaKey || e.ctrlKey) && e.key === 'k') {
      e.preventDefault();
      const el = document.querySelector('.search-input') as HTMLInputElement;
      if (el) { el.focus(); searchFocused = true; }
    }
    if (e.key === 'Escape') {
      if (showPortForwardDialog) { showPortForwardDialog = false; return; }
      if (showScaleDialog) { showScaleDialog = false; return; }
      if (detailExpanded) { detailExpanded = false; return; }
      if (panelMode !== 'none') { panelMode = 'none'; return; }
      if (showAIPanel) { showAIPanel = false; return; }
      if (searchQuery) { searchQuery = ''; return; }
    }
    if (e.key === 'b' && !e.metaKey && !e.ctrlKey && !e.altKey && document.activeElement?.tagName !== 'INPUT' && document.activeElement?.tagName !== 'TEXTAREA' && document.activeElement?.tagName !== 'SELECT') {
      sidebarCollapsed = !sidebarCollapsed;
    }
    if (e.key === 'r' && !e.metaKey && !e.ctrlKey && !e.altKey && document.activeElement?.tagName !== 'INPUT' && document.activeElement?.tagName !== 'TEXTAREA' && document.activeElement?.tagName !== 'SELECT') {
      if (activeKind === 'overview') loadOverview();
      else loadResources();
    }
  }

  // --- Context ---
  async function loadContexts() {
    try {
      const [ctxList, current] = await Promise.all([
        GetK8sContexts(),
        GetK8sCurrentContext(),
      ]);
      contexts = ctxList || [];
      selectedContext = current || '';
      if (contexts.length > 0 && !contexts.includes(selectedContext)) {
        selectedContext = contexts[0];
        await SetK8sContext(selectedContext);
      }
    } catch { /* not available */ }
  }

  async function switchContext() {
    if (!selectedContext) return;
    await SetK8sContext(selectedContext);
    await loadNamespaces();
    if (activeKind === 'overview') await loadOverview();
    else await loadResources();
  }

  async function loadNamespaces() {
    try {
      namespaces = (await GetK8sNamespaces()) || [];
      if (namespaces.length > 0 && !namespaces.includes(selectedNamespace)) {
        selectedNamespace = namespaces[0];
      }
    } catch (e: any) {
      error = 'Failed to load namespaces: ' + (e?.message || String(e));
    }
  }

  // --- Cluster Overview ---
  async function loadOverview() {
    loading = true;
    error = '';
    const ns = selectedNamespace || '__all__';
    try {
      const [podData, depData, svcData, nodeData, evtData] = await Promise.all([
        K8sGetResource('pods', ns, '').catch(() => ({ items: [] })),
        K8sGetResource('deployments', ns, '').catch(() => ({ items: [] })),
        K8sGetResource('services', ns, '').catch(() => ({ items: [] })),
        K8sGetResource('nodes', '', '').catch(() => ({ items: [] })),
        K8sGetResource('events', ns, '').catch(() => ({ items: [] })),
      ]);
      const pods = (podData as any)?.items || [];
      const events = (evtData as any)?.items || [];
      overviewData = {
        podCount: pods.length,
        deployCount: ((depData as any)?.items || []).length,
        svcCount: ((svcData as any)?.items || []).length,
        nodeCount: ((nodeData as any)?.items || []).length,
        nsCount: namespaces.length,
        eventWarnings: events.filter((e: any) => e.type === 'Warning').length,
        podMetrics: [],
        nodeMetrics: [],
      };
      // Try loading metrics (non-blocking)
      try {
        const [pm, nm] = await Promise.all([
          GetK8sPodMetrics(ns),
          GetK8sNodeMetrics(),
        ]);
        overviewData.podMetrics = pm || [];
        overviewData.nodeMetrics = nm || [];
      } catch { /* metrics-server not available */ }
    } catch (e: any) {
      error = e?.message || String(e);
    } finally {
      loading = false;
    }
  }

  // --- Resource Loading ---
  async function loadResources() {
    loading = true;
    error = '';
    resources = [];
    selectedResource = null;
    panelMode = 'none';
    const ns = selectedNamespace || '__all__';
    try {
      switch (activeKind) {
        case 'pods': {
          const podList: any = await K8sGetResource('pods', ns, '');
          resources = (podList?.items || []).map((p: any) => ({
            name: p.metadata?.name,
            namespace: p.metadata?.namespace,
            status: p.status?.phase,
            ready: formatReady(p),
            restarts: countRestarts(p),
            node: p.spec?.nodeName || '',
            age: relativeAge(p.metadata?.creationTimestamp),
            _raw: p,
          }));
          break;
        }
        case 'deployments': {
          const depList: any = await K8sGetResource('deployments', ns, '');
          resources = (depList?.items || []).map((d: any) => ({
            name: d.metadata?.name,
            namespace: d.metadata?.namespace,
            ready: `${d.status?.readyReplicas || 0}/${d.spec?.replicas || 0}`,
            upToDate: d.status?.updatedReplicas || 0,
            available: d.status?.availableReplicas || 0,
            age: relativeAge(d.metadata?.creationTimestamp),
            _raw: d,
          }));
          break;
        }
        case 'services': {
          const svcList: any = await K8sGetResource('services', ns, '');
          resources = (svcList?.items || []).map((s: any) => ({
            name: s.metadata?.name,
            namespace: s.metadata?.namespace,
            type: s.spec?.type || '',
            clusterIP: s.spec?.clusterIP || '',
            ports: (s.spec?.ports || []).map((p: any) => `${p.port}/${p.protocol}`).join(', '),
            age: relativeAge(s.metadata?.creationTimestamp),
            _raw: s,
          }));
          break;
        }
        case 'configmaps': {
          const cmList: any = await K8sGetResource('configmaps', ns, '');
          resources = (cmList?.items || []).map((c: any) => ({
            name: c.metadata?.name,
            namespace: c.metadata?.namespace,
            dataKeys: Object.keys(c.data || {}).length,
            age: relativeAge(c.metadata?.creationTimestamp),
            _raw: c,
          }));
          break;
        }
        case 'secrets': {
          const secList: any = await K8sGetResource('secrets', ns, '');
          resources = (secList?.items || []).map((s: any) => ({
            name: s.metadata?.name,
            namespace: s.metadata?.namespace,
            type: s.type || '',
            dataKeys: Object.keys(s.data || {}).length,
            age: relativeAge(s.metadata?.creationTimestamp),
            _raw: s,
          }));
          break;
        }
        case 'events': {
          const evList: any = await K8sGetResource('events', ns, '');
          resources = (evList?.items || []).map((e: any) => ({
            name: e.metadata?.name,
            type: e.type || '',
            reason: e.reason || '',
            object: `${e.involvedObject?.kind || ''}/${e.involvedObject?.name || ''}`,
            message: e.message || '',
            count: e.count || 1,
            lastSeen: relativeAge(e.lastTimestamp || e.metadata?.creationTimestamp),
            _raw: e,
          }));
          break;
        }
        case 'nodes': {
          const nodeList: any = await K8sGetResource('nodes', '', '');
          resources = (nodeList?.items || []).map((n: any) => {
            const conditions = n.status?.conditions || [];
            const ready = conditions.find((c: any) => c.type === 'Ready');
            return {
              name: n.metadata?.name,
              status: ready?.status === 'True' ? 'Ready' : 'NotReady',
              roles: Object.keys(n.metadata?.labels || {})
                .filter((l: string) => l.startsWith('node-role.kubernetes.io/'))
                .map((l: string) => l.replace('node-role.kubernetes.io/', ''))
                .join(', ') || '<none>',
              version: n.status?.nodeInfo?.kubeletVersion || '',
              os: n.status?.nodeInfo?.osImage || '',
              age: relativeAge(n.metadata?.creationTimestamp),
              _raw: n,
            };
          });
          break;
        }
        case 'crds': {
          const crdData: any = await K8sGetCRDs();
          crdList = crdData?.items || [];
          resources = crdList.map((c: any) => ({
            name: c.metadata?.name,
            group: c.spec?.group || '',
            kind: c.spec?.names?.kind || '',
            scope: c.spec?.scope || '',
            versions: (c.spec?.versions || []).map((v: any) => v.name).join(', '),
            _raw: c,
          }));
          break;
        }
        case 'statefulsets': {
          const ssList: any = await K8sGetResource('statefulsets', ns, '');
          resources = (ssList?.items || []).map((s: any) => ({
            name: s.metadata?.name, namespace: s.metadata?.namespace,
            ready: `${s.status?.readyReplicas || 0}/${s.spec?.replicas || 0}`,
            age: relativeAge(s.metadata?.creationTimestamp), _raw: s,
          }));
          break;
        }
        case 'daemonsets': {
          const dsList: any = await K8sGetResource('daemonsets', ns, '');
          resources = (dsList?.items || []).map((d: any) => ({
            name: d.metadata?.name, namespace: d.metadata?.namespace,
            desired: d.status?.desiredNumberScheduled || 0,
            current: d.status?.currentNumberScheduled || 0,
            ready: d.status?.numberReady || 0,
            age: relativeAge(d.metadata?.creationTimestamp), _raw: d,
          }));
          break;
        }
        case 'replicasets': {
          const rsList: any = await K8sGetResource('replicasets', ns, '');
          resources = (rsList?.items || []).map((r: any) => ({
            name: r.metadata?.name, namespace: r.metadata?.namespace,
            desired: r.spec?.replicas || 0,
            current: r.status?.replicas || 0,
            ready: r.status?.readyReplicas || 0,
            age: relativeAge(r.metadata?.creationTimestamp), _raw: r,
          }));
          break;
        }
        case 'jobs': {
          const jobList: any = await K8sGetResource('jobs', ns, '');
          resources = (jobList?.items || []).map((j: any) => ({
            name: j.metadata?.name, namespace: j.metadata?.namespace,
            completions: `${j.status?.succeeded || 0}/${j.spec?.completions || 1}`,
            duration: j.status?.completionTime && j.status?.startTime
              ? relativeAge(j.status.startTime)
              : (j.status?.startTime ? 'Running' : 'Pending'),
            age: relativeAge(j.metadata?.creationTimestamp), _raw: j,
          }));
          break;
        }
        case 'cronjobs': {
          const cjList: any = await K8sGetResource('cronjobs', ns, '');
          resources = (cjList?.items || []).map((c: any) => ({
            name: c.metadata?.name, namespace: c.metadata?.namespace,
            schedule: c.spec?.schedule || '',
            suspend: c.spec?.suspend ? 'Yes' : 'No',
            active: (c.status?.active || []).length,
            lastSchedule: relativeAge(c.status?.lastScheduleTime),
            age: relativeAge(c.metadata?.creationTimestamp), _raw: c,
          }));
          break;
        }
        case 'ingresses': {
          const ingList: any = await K8sGetResource('ingresses', ns, '');
          resources = (ingList?.items || []).map((i: any) => ({
            name: i.metadata?.name, namespace: i.metadata?.namespace,
            hosts: (i.spec?.rules || []).map((r: any) => r.host || '*').join(', '),
            address: (i.status?.loadBalancer?.ingress || []).map((lb: any) => lb.ip || lb.hostname).join(', ') || '-',
            class: i.spec?.ingressClassName || i.metadata?.annotations?.['kubernetes.io/ingress.class'] || '-',
            age: relativeAge(i.metadata?.creationTimestamp), _raw: i,
          }));
          break;
        }
        case 'networkpolicies': {
          const npList: any = await K8sGetResource('networkpolicies', ns, '');
          resources = (npList?.items || []).map((n: any) => ({
            name: n.metadata?.name, namespace: n.metadata?.namespace,
            podSelector: JSON.stringify(n.spec?.podSelector?.matchLabels || {}),
            policyTypes: (n.spec?.policyTypes || []).join(', '),
            age: relativeAge(n.metadata?.creationTimestamp), _raw: n,
          }));
          break;
        }
        case 'endpoints': {
          const epList: any = await K8sGetResource('endpoints', ns, '');
          resources = (epList?.items || []).map((e: any) => ({
            name: e.metadata?.name, namespace: e.metadata?.namespace,
            endpoints: (e.subsets || []).reduce((acc: number, s: any) => acc + (s.addresses || []).length, 0),
            age: relativeAge(e.metadata?.creationTimestamp), _raw: e,
          }));
          break;
        }
        case 'serviceaccounts': {
          const saList: any = await K8sGetResource('serviceaccounts', ns, '');
          resources = (saList?.items || []).map((s: any) => ({
            name: s.metadata?.name, namespace: s.metadata?.namespace,
            secrets: (s.secrets || []).length,
            age: relativeAge(s.metadata?.creationTimestamp), _raw: s,
          }));
          break;
        }
        case 'resourcequotas': {
          const rqList: any = await K8sGetResource('resourcequotas', ns, '');
          resources = (rqList?.items || []).map((r: any) => ({
            name: r.metadata?.name, namespace: r.metadata?.namespace,
            age: relativeAge(r.metadata?.creationTimestamp), _raw: r,
          }));
          break;
        }
        case 'limitranges': {
          const lrList: any = await K8sGetResource('limitranges', ns, '');
          resources = (lrList?.items || []).map((l: any) => ({
            name: l.metadata?.name, namespace: l.metadata?.namespace,
            age: relativeAge(l.metadata?.creationTimestamp), _raw: l,
          }));
          break;
        }
        case 'hpa': {
          const hpaList: any = await K8sGetResource('horizontalpodautoscalers', ns, '');
          resources = (hpaList?.items || []).map((h: any) => ({
            name: h.metadata?.name, namespace: h.metadata?.namespace,
            reference: `${h.spec?.scaleTargetRef?.kind || ''}/${h.spec?.scaleTargetRef?.name || ''}`,
            minReplicas: h.spec?.minReplicas || 0,
            maxReplicas: h.spec?.maxReplicas || 0,
            replicas: h.status?.currentReplicas || 0,
            age: relativeAge(h.metadata?.creationTimestamp), _raw: h,
          }));
          break;
        }
        case 'persistentvolumes': {
          const pvList: any = await K8sGetResource('persistentvolumes', '', '');
          resources = (pvList?.items || []).map((p: any) => ({
            name: p.metadata?.name,
            capacity: p.spec?.capacity?.storage || '',
            accessModes: (p.spec?.accessModes || []).join(', '),
            reclaimPolicy: p.spec?.persistentVolumeReclaimPolicy || '',
            status: p.status?.phase || '',
            claim: p.spec?.claimRef ? `${p.spec.claimRef.namespace}/${p.spec.claimRef.name}` : '',
            storageClass: p.spec?.storageClassName || '',
            age: relativeAge(p.metadata?.creationTimestamp), _raw: p,
          }));
          break;
        }
        case 'persistentvolumeclaims': {
          const pvcList: any = await K8sGetResource('persistentvolumeclaims', ns, '');
          resources = (pvcList?.items || []).map((p: any) => ({
            name: p.metadata?.name, namespace: p.metadata?.namespace,
            status: p.status?.phase || '',
            volume: p.spec?.volumeName || '',
            capacity: p.status?.capacity?.storage || '',
            storageClass: p.spec?.storageClassName || '',
            accessModes: (p.spec?.accessModes || []).join(', '),
            age: relativeAge(p.metadata?.creationTimestamp), _raw: p,
          }));
          break;
        }
        case 'storageclasses': {
          const scList: any = await K8sGetResource('storageclasses', '', '');
          resources = (scList?.items || []).map((s: any) => ({
            name: s.metadata?.name,
            provisioner: s.provisioner || '',
            reclaimPolicy: s.reclaimPolicy || '',
            volumeBindingMode: s.volumeBindingMode || '',
            allowExpansion: s.allowVolumeExpansion ? 'Yes' : 'No',
            age: relativeAge(s.metadata?.creationTimestamp), _raw: s,
          }));
          break;
        }
        case 'roles': {
          const roleList: any = await K8sGetResource('roles', ns, '');
          resources = (roleList?.items || []).map((r: any) => ({
            name: r.metadata?.name, namespace: r.metadata?.namespace,
            rules: (r.rules || []).length,
            age: relativeAge(r.metadata?.creationTimestamp), _raw: r,
          }));
          break;
        }
        case 'rolebindings': {
          const rbList: any = await K8sGetResource('rolebindings', ns, '');
          resources = (rbList?.items || []).map((r: any) => ({
            name: r.metadata?.name, namespace: r.metadata?.namespace,
            role: `${r.roleRef?.kind || ''}/${r.roleRef?.name || ''}`,
            subjects: (r.subjects || []).map((s: any) => `${s.kind}:${s.name}`).join(', '),
            age: relativeAge(r.metadata?.creationTimestamp), _raw: r,
          }));
          break;
        }
        case 'clusterroles': {
          const crList: any = await K8sGetResource('clusterroles', '', '');
          resources = (crList?.items || []).map((r: any) => ({
            name: r.metadata?.name,
            rules: (r.rules || []).length,
            age: relativeAge(r.metadata?.creationTimestamp), _raw: r,
          }));
          break;
        }
        case 'clusterrolebindings': {
          const crbList: any = await K8sGetResource('clusterrolebindings', '', '');
          resources = (crbList?.items || []).map((r: any) => ({
            name: r.metadata?.name,
            role: `${r.roleRef?.kind || ''}/${r.roleRef?.name || ''}`,
            subjects: (r.subjects || []).map((s: any) => `${s.kind}:${s.name}`).join(', '),
            age: relativeAge(r.metadata?.creationTimestamp), _raw: r,
          }));
          break;
        }
        case 'crd-instances': {
          if (!selectedCRD) break;
          const instances: any = await K8sGetCRDResources(selectedCRD, ns);
          resources = (instances?.items || []).map((i: any) => ({
            name: i.metadata?.name,
            namespace: i.metadata?.namespace || '',
            age: relativeAge(i.metadata?.creationTimestamp),
            _raw: i,
          }));
          break;
        }
      }
    } catch (e: any) {
      error = e?.message || String(e);
    } finally {
      loading = false;
    }
  }

  // --- Resource Actions ---
  async function selectResource(res: any) {
    selectedResource = res;
    panelMode = 'properties';   // default to Properties tab (Lens-style)
    yamlContent = '';
    applyStatus = '';
    resourceEvents = [];
    secretVisible = {};
    // Fetch container names for pods (used by logs and AI panel)
    if (activeKind === 'pods') {
      try {
        logContainers = await K8sGetContainers(res.namespace || selectedNamespace, res.name) || [];
        if (logContainers.length > 0 && !logContainer) logContainer = logContainers[0];
      } catch (_) { logContainers = []; }
    }
    // Load events for this resource (non-blocking)
    loadResourceEvents(res);
  }

  async function switchToYAML(res: any) {
    panelMode = 'yaml';
    if (!yamlContent) {
      try {
        const kind = activeKind === 'crd-instances' ? selectedCRD : singularKind(activeKind);
        const ns = res.namespace || selectedNamespace;
        yamlContent = await K8sGetResourceYAML(kind, ns, res.name);
      } catch (e: any) {
        error = e?.message || String(e);
      }
    }
  }

  async function loadResourceEvents(res: any) {
    propertiesLoading = true;
    try {
      const ns = res.namespace || selectedNamespace || '__all__';
      const evtData: any = await K8sGetResource('events', ns, '');
      const name = res.name;
      resourceEvents = (evtData?.items || []).filter((e: any) =>
        e.involvedObject?.name === name
      );
    } catch { resourceEvents = []; }
    finally { propertiesLoading = false; }
  }

  function toggleSecretKey(key: string) {
    secretVisible = { ...secretVisible, [key]: !secretVisible[key] };
  }

  function decodeBase64(val: string): string {
    try { return atob(val); } catch { return val; }
  }

  async function applyYAML() {
    if (!yamlContent.trim()) return;
    applyStatus = '';
    try {
      const result = await K8sApplyYAML(yamlContent);
      applyStatus = result || 'Applied successfully';
      toast('YAML applied successfully', 'success');
      await loadResources();
    } catch (e: any) {
      applyStatus = 'Error: ' + (e?.message || String(e));
      toast('Apply failed: ' + (e?.message || String(e)), 'error');
    }
  }

  async function deleteResource(res: any) {
    if (!confirm(`Delete ${singularKind(activeKind)} "${res.name}" in ${res.namespace || selectedNamespace}?`)) return;
    try {
      const kind = activeKind === 'crd-instances' ? selectedCRD : singularKind(activeKind);
      await K8sDeleteResource(kind, res.namespace || selectedNamespace, res.name);
      toast(`Deleted ${res.name}`, 'success');
      await loadResources();
    } catch (e: any) {
      toast('Delete failed: ' + (e?.message || String(e)), 'error');
    }
  }

  async function describeResource(res: any) {
    selectedResource = res;
    panelMode = 'describe';
    describeContent = '';
    try {
      const kind = activeKind === 'crd-instances' ? selectedCRD : singularKind(activeKind);
      describeContent = await K8sDescribeResource(kind, res.namespace || selectedNamespace, res.name);
    } catch (e: any) {
      describeContent = 'Error: ' + (e?.message || String(e));
    }
  }

  // --- Deployment actions ---
  function openScaleDialog(res: any) {
    scaleTarget = res.name;
    const match = (res.ready || '').match(/\d+\/(\d+)/);
    scaleReplicas = match ? parseInt(match[1]) : 1;
    showScaleDialog = true;
  }

  async function doScale() {
    showScaleDialog = false;
    try {
      await K8sScaleDeployment(selectedNamespace, scaleTarget, scaleReplicas);
      toast(`Scaled ${scaleTarget} to ${scaleReplicas} replicas`, 'success');
      await loadResources();
    } catch (e: any) {
      toast('Scale failed: ' + (e?.message || String(e)), 'error');
    }
  }

  async function restartDeployment(res: any) {
    if (!confirm(`Rolling restart deployment "${res.name}"?`)) return;
    try {
      await K8sRestartDeployment(selectedNamespace, res.name);
      toast(`Restarting ${res.name}`, 'success');
      await loadResources();
    } catch (e: any) {
      toast('Restart failed: ' + (e?.message || String(e)), 'error');
    }
  }

  // --- Pod Logs ---
  async function openLogs(res: any) {
    selectedResource = res;
    panelMode = 'logs';
    logContent = '';
    logContainer = '';
    logContainers = [];
    try {
      logContainers = await K8sGetContainers(selectedNamespace, res.name) || [];
      if (logContainers.length > 0) logContainer = logContainers[0];
    } catch (_) {}
    await fetchLogs();
  }

  async function fetchLogs() {
    if (!selectedResource) return;
    try {
      logContent = await GetK8sPodLogs(selectedNamespace, selectedResource.name, logContainer, logTailLines) || '';
    } catch (e: any) {
      logContent = 'Error: ' + (e?.message || String(e));
    }
  }

  function toggleLogAutoRefresh() {
    logAutoRefresh = !logAutoRefresh;
    if (logAutoRefresh) {
      logInterval = setInterval(fetchLogs, 5000);
    } else if (logInterval) {
      clearInterval(logInterval);
      logInterval = null;
    }
  }

  // --- Pod Shell ---
  async function openShell(res: any) {
    selectedResource = res;
    panelMode = 'shell';
    shellOutput = '';
    shellHistory = [];
    shellCommand = '';
    shellContainer = '';
    shellContainers = [];
    try {
      shellContainers = await K8sGetContainers(selectedNamespace, res.name) || [];
      if (shellContainers.length > 0) shellContainer = shellContainers[0];
    } catch { /* ignore */ }
  }

  async function execCommand() {
    if (!shellCommand.trim() || !selectedResource) return;
    const cmd = shellCommand;
    shellCommand = '';
    try {
      const out = await ExecInPod(selectedNamespace, selectedResource.name, shellContainer, cmd);
      shellHistory = [...shellHistory, { cmd, out: out || '(no output)' }];
    } catch (e: any) {
      shellHistory = [...shellHistory, { cmd, out: 'Error: ' + (e?.message || String(e)) }];
    }
    // Auto-scroll
    setTimeout(() => {
      const el = document.querySelector('.shell-output');
      if (el) el.scrollTop = el.scrollHeight;
    }, 50);
  }

  function handleShellKeydown(e: KeyboardEvent) {
    if (e.key === 'Enter') {
      e.preventDefault();
      execCommand();
    }
  }

  // --- Port Forwarding ---
  function openPortForwardDialog(res: any) {
    pfResource = res.name;
    pfResourceType = (activeKind === 'services') ? 'svc' : 'pod';
    pfLocalPort = 8080;
    pfRemotePort = 80;
    showPortForwardDialog = true;
  }

  async function startPortForward() {
    showPortForwardDialog = false;
    try {
      await K8sStartPortForward(selectedNamespace, pfResourceType, pfResource, pfLocalPort, pfRemotePort);
      toast(`Port forward started: localhost:${pfLocalPort} → ${pfRemotePort}`, 'success');
      await refreshPortForwards();
      showPortForwards = true;
    } catch (e: any) {
      toast('Port forward failed: ' + (e?.message || String(e)), 'error');
    }
  }

  async function stopPortForward(id: string) {
    try {
      await K8sStopPortForward(id);
      await refreshPortForwards();
    } catch (e: any) {
      error = e?.message || String(e);
    }
  }

  async function refreshPortForwards() {
    try {
      activePortForwards = (await K8sListPortForwards()) || [];
    } catch { activePortForwards = []; }
  }

  function togglePortForwardsPanel() {
    showPortForwards = !showPortForwards;
    if (showPortForwards) {
      refreshPortForwards();
      if (!pfRefreshInterval) pfRefreshInterval = setInterval(refreshPortForwards, 5000);
    } else if (pfRefreshInterval) {
      clearInterval(pfRefreshInterval);
      pfRefreshInterval = null;
    }
  }

  // --- CRD drill-down ---
  function openCRDInstances(res: any) {
    selectedCRD = res._raw?.spec?.names?.plural || res.name.split('.')[0];
    activeKind = 'crd-instances';
    loadResources();
  }

  // --- Nav ---
  function selectKind(kind: ResourceKind) {
    activeKind = kind;
    selectedResource = null;
    panelMode = 'none';
    searchQuery = '';
    sortKey = '';
    sortAsc = true;
    if (kind === 'overview') loadOverview();
    else loadResources();
  }

  // --- Helpers ---
  function singularKind(kind: string): string {
    const map: Record<string, string> = {
      pods: 'pod', deployments: 'deployment', services: 'service',
      configmaps: 'configmap', secrets: 'secret', events: 'event',
      nodes: 'node', crds: 'crd',
      statefulsets: 'statefulset', daemonsets: 'daemonset', replicasets: 'replicaset',
      jobs: 'job', cronjobs: 'cronjob',
      ingresses: 'ingress', networkpolicies: 'networkpolicy', endpoints: 'endpoints',
      serviceaccounts: 'serviceaccount', resourcequotas: 'resourcequota', limitranges: 'limitrange',
      hpa: 'horizontalpodautoscaler',
      persistentvolumes: 'persistentvolume', persistentvolumeclaims: 'persistentvolumeclaim',
      storageclasses: 'storageclass',
      roles: 'role', rolebindings: 'rolebinding',
      clusterroles: 'clusterrole', clusterrolebindings: 'clusterrolebinding',
    };
    return map[kind] || kind;
  }

  function formatReady(pod: any): string {
    const containers = pod.status?.containerStatuses || [];
    const ready = containers.filter((c: any) => c.ready).length;
    return `${ready}/${containers.length}`;
  }

  function countRestarts(pod: any): number {
    return (pod.status?.containerStatuses || []).reduce(
      (sum: number, c: any) => sum + (c.restartCount || 0), 0
    );
  }

  function relativeAge(timestamp: string): string {
    if (!timestamp) return '';
    const diff = Date.now() - new Date(timestamp).getTime();
    const minutes = Math.floor(diff / 60000);
    if (minutes < 60) return `${minutes}m`;
    const hours = Math.floor(minutes / 60);
    if (hours < 24) return `${hours}h`;
    const days = Math.floor(hours / 24);
    return `${days}d`;
  }

  // Table columns per resource type
  function getColumns(): { key: string; label: string }[] {
    switch (activeKind) {
      case 'pods': return [
        { key: 'name', label: 'Name' }, { key: 'status', label: 'Status' },
        { key: 'ready', label: 'Ready' }, { key: 'restarts', label: 'Restarts' },
        { key: 'node', label: 'Node' }, { key: 'age', label: 'Age' },
      ];
      case 'deployments': return [
        { key: 'name', label: 'Name' }, { key: 'ready', label: 'Ready' },
        { key: 'upToDate', label: 'Up-to-date' }, { key: 'available', label: 'Available' },
        { key: 'age', label: 'Age' },
      ];
      case 'statefulsets': return [
        { key: 'name', label: 'Name' }, { key: 'ready', label: 'Ready' },
        { key: 'age', label: 'Age' },
      ];
      case 'daemonsets': return [
        { key: 'name', label: 'Name' }, { key: 'desired', label: 'Desired' },
        { key: 'current', label: 'Current' }, { key: 'ready', label: 'Ready' },
        { key: 'age', label: 'Age' },
      ];
      case 'replicasets': return [
        { key: 'name', label: 'Name' }, { key: 'desired', label: 'Desired' },
        { key: 'current', label: 'Current' }, { key: 'ready', label: 'Ready' },
        { key: 'age', label: 'Age' },
      ];
      case 'jobs': return [
        { key: 'name', label: 'Name' }, { key: 'completions', label: 'Completions' },
        { key: 'duration', label: 'Duration' }, { key: 'age', label: 'Age' },
      ];
      case 'cronjobs': return [
        { key: 'name', label: 'Name' }, { key: 'schedule', label: 'Schedule' },
        { key: 'suspend', label: 'Suspend' }, { key: 'active', label: 'Active' },
        { key: 'lastSchedule', label: 'Last Schedule' }, { key: 'age', label: 'Age' },
      ];
      case 'services': return [
        { key: 'name', label: 'Name' }, { key: 'type', label: 'Type' },
        { key: 'clusterIP', label: 'Cluster IP' }, { key: 'ports', label: 'Ports' },
        { key: 'age', label: 'Age' },
      ];
      case 'ingresses': return [
        { key: 'name', label: 'Name' }, { key: 'class', label: 'Class' },
        { key: 'hosts', label: 'Hosts' }, { key: 'address', label: 'Address' },
        { key: 'age', label: 'Age' },
      ];
      case 'networkpolicies': return [
        { key: 'name', label: 'Name' }, { key: 'podSelector', label: 'Pod Selector' },
        { key: 'policyTypes', label: 'Policy Types' }, { key: 'age', label: 'Age' },
      ];
      case 'endpoints': return [
        { key: 'name', label: 'Name' }, { key: 'endpoints', label: 'Endpoints' },
        { key: 'age', label: 'Age' },
      ];
      case 'configmaps': return [
        { key: 'name', label: 'Name' }, { key: 'dataKeys', label: 'Data Keys' },
        { key: 'age', label: 'Age' },
      ];
      case 'secrets': return [
        { key: 'name', label: 'Name' }, { key: 'type', label: 'Type' },
        { key: 'dataKeys', label: 'Data Keys' }, { key: 'age', label: 'Age' },
      ];
      case 'serviceaccounts': return [
        { key: 'name', label: 'Name' }, { key: 'secrets', label: 'Secrets' },
        { key: 'age', label: 'Age' },
      ];
      case 'hpa': return [
        { key: 'name', label: 'Name' }, { key: 'reference', label: 'Reference' },
        { key: 'minReplicas', label: 'Min' }, { key: 'maxReplicas', label: 'Max' },
        { key: 'replicas', label: 'Current' }, { key: 'age', label: 'Age' },
      ];
      case 'resourcequotas': return [
        { key: 'name', label: 'Name' }, { key: 'age', label: 'Age' },
      ];
      case 'limitranges': return [
        { key: 'name', label: 'Name' }, { key: 'age', label: 'Age' },
      ];
      case 'persistentvolumes': return [
        { key: 'name', label: 'Name' }, { key: 'capacity', label: 'Capacity' },
        { key: 'accessModes', label: 'Access Modes' }, { key: 'reclaimPolicy', label: 'Reclaim' },
        { key: 'status', label: 'Status' }, { key: 'claim', label: 'Claim' },
        { key: 'storageClass', label: 'StorageClass' }, { key: 'age', label: 'Age' },
      ];
      case 'persistentvolumeclaims': return [
        { key: 'name', label: 'Name' }, { key: 'status', label: 'Status' },
        { key: 'volume', label: 'Volume' }, { key: 'capacity', label: 'Capacity' },
        { key: 'storageClass', label: 'StorageClass' }, { key: 'accessModes', label: 'Access' },
        { key: 'age', label: 'Age' },
      ];
      case 'storageclasses': return [
        { key: 'name', label: 'Name' }, { key: 'provisioner', label: 'Provisioner' },
        { key: 'reclaimPolicy', label: 'Reclaim' }, { key: 'volumeBindingMode', label: 'Binding' },
        { key: 'allowExpansion', label: 'Expansion' }, { key: 'age', label: 'Age' },
      ];
      case 'roles': return [
        { key: 'name', label: 'Name' }, { key: 'rules', label: 'Rules' },
        { key: 'age', label: 'Age' },
      ];
      case 'rolebindings': return [
        { key: 'name', label: 'Name' }, { key: 'role', label: 'Role' },
        { key: 'subjects', label: 'Subjects' }, { key: 'age', label: 'Age' },
      ];
      case 'clusterroles': return [
        { key: 'name', label: 'Name' }, { key: 'rules', label: 'Rules' },
        { key: 'age', label: 'Age' },
      ];
      case 'clusterrolebindings': return [
        { key: 'name', label: 'Name' }, { key: 'role', label: 'Role' },
        { key: 'subjects', label: 'Subjects' }, { key: 'age', label: 'Age' },
      ];
      case 'events': return [
        { key: 'type', label: 'Type' }, { key: 'reason', label: 'Reason' },
        { key: 'object', label: 'Object' }, { key: 'message', label: 'Message' },
        { key: 'count', label: 'Count' }, { key: 'lastSeen', label: 'Last Seen' },
      ];
      case 'nodes': return [
        { key: 'name', label: 'Name' }, { key: 'status', label: 'Status' },
        { key: 'roles', label: 'Roles' }, { key: 'version', label: 'Version' },
        { key: 'age', label: 'Age' },
      ];
      case 'crds': return [
        { key: 'name', label: 'Name' }, { key: 'group', label: 'Group' },
        { key: 'kind', label: 'Kind' }, { key: 'scope', label: 'Scope' },
        { key: 'versions', label: 'Versions' },
      ];
      case 'crd-instances': return [
        { key: 'name', label: 'Name' }, { key: 'namespace', label: 'Namespace' },
        { key: 'age', label: 'Age' },
      ];
      default: return [{ key: 'name', label: 'Name' }];
    }
  }

  $: if (selectedNamespace !== undefined) {
    // Trigger reload on any namespace change (including "All Namespaces" = "")
    void selectedNamespace;
    if (activeKind === 'overview') loadOverview();
    else loadResources();
  }
</script>

<div class="k8s-panel">
  <!-- Toast notifications -->
  {#if toasts.length > 0}
    <div class="toast-container">
      {#each toasts as t (t.id)}
        <div class="toast toast-{t.type}">
          <span class="toast-icon">{t.type === 'success' ? '✓' : t.type === 'error' ? '✕' : 'ℹ'}</span>
          {t.message}
        </div>
      {/each}
    </div>
  {/if}

  <!-- Top bar -->
  <div class="top-bar">
    <div class="top-left">
      <h2>☸ Kubernetes</h2>
      <div class="breadcrumb">
        {#if activeKind === 'crd-instances'}
          <button class="bc-link" on:click={() => selectKind('crds')}>CRDs</button>
          <span class="bc-sep">›</span>
          <span class="bc-current">{selectedCRD}</span>
        {:else}
          <span class="bc-current">{activeKind === 'overview' ? 'Cluster Overview' : activeKind.charAt(0).toUpperCase() + activeKind.slice(1)}</span>
        {/if}
      </div>
    </div>
    <div class="top-controls">
      {#if contexts.length > 0}
        <div class="ctrl-group">
          <span class="ctrl-label">Context</span>
          <select bind:value={selectedContext} on:change={switchContext}>
            {#each contexts as ctx}
              <option value={ctx}>{ctx}</option>
            {/each}
          </select>
        </div>
      {/if}
      <div class="ctrl-group">
        <span class="ctrl-label">Namespace</span>
        <select bind:value={selectedNamespace}>
          <option value="">All Namespaces</option>
          {#each namespaces as ns}
            <option value={ns}>{ns}</option>
          {/each}
        </select>
      </div>
      <div class="top-actions">
        <button class="btn-icon" on:click={() => { if (activeKind === 'overview') loadOverview(); else loadResources(); }} title="Refresh (R)">
          <span class="icon-spin" class:spinning={loading}>⟳</span>
        </button>
        <button class="btn-icon" class:toggled={autoRefreshEnabled} on:click={toggleAutoRefresh} title="Auto-refresh every 10s">
          {autoRefreshEnabled ? '⏸' : '▶'}
        </button>
        <button class="btn-icon pf-btn" class:pf-active={activePortForwards.length > 0} on:click={togglePortForwardsPanel} title="Port Forwards ({activePortForwards.length} active)">
          🔀 {#if activePortForwards.length > 0}<span class="pf-badge">{activePortForwards.length}</span>{/if}
        </button>
        <button class="btn-icon ai-toggle-btn" class:toggled={showAIPanel} on:click={toggleAIPanel} title="AI Assistant">
          🤖
        </button>
      </div>
    </div>
  </div>

  <!-- Port Forwards Panel -->
  {#if showPortForwards}
    <div class="pf-panel">
      <div class="pf-header">
        <h4>🔀 Active Port Forwards</h4>
        <button class="btn-sm" on:click={() => showPortForwards = false}>✕</button>
      </div>
      {#if activePortForwards.length === 0}
        <div class="pf-empty">No active port-forwards</div>
      {:else}
        <div class="pf-list">
          {#each activePortForwards as pf}
            <div class="pf-item">
              <div class="pf-info">
                <span class="pf-resource">{pf.resource}</span>
                <span class="pf-ns">{pf.namespace}</span>
                <span class="pf-ports">localhost:{pf.localPort} → {pf.remotePort}</span>
              </div>
              <button class="btn-sm btn-danger" on:click={() => stopPortForward(pf.id)} title="Stop">⏹</button>
            </div>
          {/each}
        </div>
      {/if}
    </div>
  {/if}

  {#if error}
    <div class="error-bar">{error} <button class="btn-dismiss" on:click={() => error = ''}>✕</button></div>
  {/if}

  <div class="main-area" class:k8s-resizing={k8sResizing !== ''}>
    <!-- Left: Resource sidebar -->
    <div class="resource-sidebar" class:sidebar-collapsed={sidebarCollapsed} style={!sidebarCollapsed ? `width:${k8sSidebarWidth}px;min-width:${k8sSidebarWidth}px` : ''}>
      <button class="sidebar-toggle" on:click={() => sidebarCollapsed = !sidebarCollapsed} title={sidebarCollapsed ? 'Expand sidebar (B)' : 'Collapse sidebar (B)'}>
        <span class="sidebar-toggle-icon" class:flipped={sidebarCollapsed}>‹</span>
      </button>
      {#if !sidebarCollapsed}
        {#each resourceGroups as group}
          <button class="res-group-label" on:click={() => collapsedGroups[group.label] = !collapsedGroups[group.label]}>
            <span class="res-group-arrow" class:collapsed={collapsedGroups[group.label]}>▾</span>
            {group.label}
          </button>
          {#if !collapsedGroups[group.label]}
            {#each group.items as item}
              <button
                class="res-item"
                class:active={activeKind === item.kind}
                on:click={() => selectKind(item.kind)}
              >
                <span class="res-icon">{item.icon}</span>
                <span class="res-label">{item.label}</span>
                {#if activeKind === item.kind && !loading && resources.length > 0 && item.kind !== 'overview'}
                  <span class="res-count">{resources.length}</span>
                {/if}
              </button>
            {/each}
          {/if}
        {/each}
        {#if activeKind === 'crd-instances'}
          <div class="res-group-label" on:click={() => {}} on:keydown={() => {}}>CRD: {selectedCRD}</div>
          <button class="res-item" on:click={() => selectKind('crds')}>← Back to CRDs</button>
        {/if}
        <div class="sidebar-footer">
          <span class="kbd-hint">⌘K search · R refresh · B sidebar</span>
        </div>
      {:else}
        <!-- Collapsed: icons only -->
        {#each resourceGroups as group}
          {#each group.items as item}
            <button
              class="res-item-mini"
              class:active={activeKind === item.kind}
              on:click={() => selectKind(item.kind)}
              title={item.label}
            >
              {item.icon}
            </button>
          {/each}
        {/each}
      {/if}
    </div>

    <!-- Resize handle: sidebar ↔ resource-list -->
    {#if !sidebarCollapsed}
      <!-- svelte-ignore a11y-no-static-element-interactions -->
      <div class="k8s-resize-handle" on:mousedown={(e) => startK8sResize('sidebar', e)}></div>
    {/if}

    <!-- Center: Resource list -->
    <div class="resource-list">
      {#if activeKind === 'overview'}
        <!-- Cluster Overview Dashboard -->
        <div class="list-header">
          <h3>Cluster Overview</h3>
          {#if loading}<span class="header-spinner">⟳</span>{/if}
        </div>
        {#if loading && initialLoad}
          <div class="skeleton-grid">
            {#each Array(6) as _}
              <div class="skeleton-card"><div class="skel-pulse"></div></div>
            {/each}
          </div>
        {:else}
          <div class="overview-grid">
            <button class="overview-card" on:click={() => selectKind('nodes')}>
              <div class="ov-icon">◉</div>
              <div class="ov-value">{overviewData.nodeCount}</div>
              <div class="ov-label">Nodes</div>
            </button>
            <div class="overview-card">
              <div class="ov-icon">📁</div>
              <div class="ov-value">{overviewData.nsCount}</div>
              <div class="ov-label">Namespaces</div>
            </div>
            <button class="overview-card" on:click={() => selectKind('pods')}>
              <div class="ov-icon">⊡</div>
              <div class="ov-value" class:ov-healthy={overviewData.podCount > 0}>{overviewData.podCount}</div>
              <div class="ov-label">Pods</div>
            </button>
            <button class="overview-card" on:click={() => selectKind('deployments')}>
              <div class="ov-icon">⟐</div>
              <div class="ov-value">{overviewData.deployCount}</div>
              <div class="ov-label">Deployments</div>
            </button>
            <button class="overview-card" on:click={() => selectKind('services')}>
              <div class="ov-icon">⊛</div>
              <div class="ov-value">{overviewData.svcCount}</div>
              <div class="ov-label">Services</div>
            </button>
            <button class="overview-card" class:warning-card={overviewData.eventWarnings > 0} on:click={() => selectKind('events')}>
              <div class="ov-icon">⚡</div>
              <div class="ov-value">{overviewData.eventWarnings}</div>
              <div class="ov-label">Warning Events</div>
            </button>
          </div>
          {#if overviewData.nodeMetrics.length > 0}
            <div class="metrics-section">
              <h4>Node Metrics</h4>
              <div class="metrics-table">
                <table>
                  <thead>
                    <tr><th>Node</th><th>CPU</th><th>Memory</th></tr>
                  </thead>
                  <tbody>
                    {#each overviewData.nodeMetrics as nm}
                      <tr>
                        <td>{nm.name || nm.metadata?.name || ''}</td>
                        <td><span class="metric-val">{nm.cpu || nm.usage?.cpu || ''}</span></td>
                        <td><span class="metric-val">{nm.memory || nm.usage?.memory || ''}</span></td>
                      </tr>
                    {/each}
                  </tbody>
                </table>
              </div>
            </div>
          {/if}
          {#if overviewData.podMetrics.length > 0}
            <div class="metrics-section">
              <h4>Pod Metrics <span class="metrics-count">({overviewData.podMetrics.length})</span></h4>
              <div class="metrics-table">
                <table>
                  <thead>
                    <tr><th>Pod</th><th>CPU</th><th>Memory</th></tr>
                  </thead>
                  <tbody>
                    {#each overviewData.podMetrics.slice(0, 20) as pm}
                      <tr>
                        <td class="pod-metric-name">{pm.name || pm.metadata?.name || ''}</td>
                        <td><span class="metric-val">{pm.cpu || pm.usage?.cpu || ''}</span></td>
                        <td><span class="metric-val">{pm.memory || pm.usage?.memory || ''}</span></td>
                      </tr>
                    {/each}
                  </tbody>
                </table>
              </div>
            </div>
          {/if}
        {/if}
      {:else}
        <!-- Resource table view -->
        <div class="list-header">
          <h3>
            {#if activeKind === 'crd-instances'}
              {selectedCRD}
            {:else}
              {activeKind.charAt(0).toUpperCase() + activeKind.slice(1)}
            {/if}
            <span class="count">({filteredResources.length})</span>
            {#if loading}<span class="header-spinner">⟳</span>{/if}
          </h3>
          <div class="list-controls">
            <div class="search-wrap" class:search-active={searchFocused || searchQuery}>
              <span class="search-icon">🔍</span>
              <input class="search-input" type="text" bind:value={searchQuery}
                on:focus={() => searchFocused = true} on:blur={() => searchFocused = false}
                placeholder="Filter... (⌘K)" />
              {#if searchQuery}
                <button class="search-clear" on:click={() => searchQuery = ''}>✕</button>
              {/if}
            </div>
          </div>
        </div>
        {#if loading && resources.length === 0}
          <div class="skeleton-rows">
            {#each Array(8) as _}
              <div class="skeleton-row"><div class="skel-pulse"></div></div>
            {/each}
          </div>
        {:else if filteredResources.length === 0}
          <div class="empty-state">
            <div class="empty-icon">📭</div>
            <div class="empty-title">No {activeKind} found</div>
            <div class="empty-sub">{searchQuery ? `No results matching "${searchQuery}"` : `in ${selectedNamespace || 'all namespaces'}`}</div>
          </div>
        {:else}
          <div class="table-wrap">
            <table>
              <thead>
                <tr>
                  {#if !selectedNamespace}
                    <th class="sortable" on:click={() => toggleSort('namespace')}>
                      Namespace {#if sortKey === 'namespace'}<span class="sort-arrow">{sortAsc ? '▲' : '▼'}</span>{/if}
                    </th>
                  {/if}
                  {#each getColumns() as col}
                    <th class="sortable" on:click={() => toggleSort(col.key)}>
                      {col.label}
                      {#if sortKey === col.key}<span class="sort-arrow">{sortAsc ? '▲' : '▼'}</span>{/if}
                    </th>
                  {/each}
                  <th>Actions</th>
                </tr>
              </thead>
              <tbody>
                {#each filteredResources as res, i}
                  <tr
                    class:selected={selectedResource?.name === res.name && selectedResource?.namespace === res.namespace}
                    class:alt-row={i % 2 === 0}
                    on:click={() => selectResource(res)}
                  >
                    {#if !selectedNamespace}
                      <td class="ns-cell"><span class="ns-badge">{res.namespace || '-'}</span></td>
                    {/if}
                    {#each getColumns() as col}
                      <td
                        class:status-cell={col.key === 'status'}
                        class:running={col.key === 'status' && (res[col.key] === 'Running' || res[col.key] === 'Ready' || res[col.key] === 'Bound' || res[col.key] === 'Active' || res[col.key] === 'Succeeded')}
                        class:warning-status={col.key === 'status' && (res[col.key] === 'Pending' || res[col.key] === 'Terminating' || res[col.key] === 'ContainerCreating')}
                        class:error-status={col.key === 'status' && res[col.key] !== 'Running' && res[col.key] !== 'Ready' && res[col.key] !== 'Active' && res[col.key] !== 'Bound' && res[col.key] !== 'Succeeded' && res[col.key] !== 'Pending' && res[col.key] !== 'Terminating' && res[col.key] !== 'ContainerCreating' && res[col.key]}
                      >
                        {#if col.key === 'status' && res[col.key]}
                          <span class="status-badge" class:status-ok={res[col.key] === 'Running' || res[col.key] === 'Ready' || res[col.key] === 'Bound' || res[col.key] === 'Active' || res[col.key] === 'Succeeded'} class:status-warn={res[col.key] === 'Pending' || res[col.key] === 'Terminating' || res[col.key] === 'ContainerCreating'} class:status-err={res[col.key] !== 'Running' && res[col.key] !== 'Ready' && res[col.key] !== 'Active' && res[col.key] !== 'Bound' && res[col.key] !== 'Succeeded' && res[col.key] !== 'Pending' && res[col.key] !== 'Terminating' && res[col.key] !== 'ContainerCreating'}>
                            <span class="status-dot"></span>{res[col.key]}
                          </span>
                        {:else if col.key === 'name'}
                          <span class="res-name-cell">{res[col.key] ?? ''}</span>
                        {:else if col.key === 'type' && activeKind === 'events'}
                          <span class="event-type" class:event-warn={res[col.key] === 'Warning'} class:event-normal={res[col.key] === 'Normal'}>{res[col.key] ?? ''}</span>
                        {:else}
                          {res[col.key] ?? ''}
                        {/if}
                      </td>
                    {/each}
                    <td class="actions-cell">
                      <button class="btn-action" on:click|stopPropagation={() => describeResource(res)} title="Describe">📋</button>
                      {#if activeKind === 'pods'}
                        <button class="btn-action" on:click|stopPropagation={() => openLogs(res)} title="Logs">📜</button>
                        <button class="btn-action" on:click|stopPropagation={() => openShell(res)} title="Shell">⌨</button>
                        <button class="btn-action" on:click|stopPropagation={() => openPortForwardDialog(res)} title="Port Forward">🔀</button>
                      {/if}
                      {#if activeKind === 'services'}
                        <button class="btn-action" on:click|stopPropagation={() => openPortForwardDialog(res)} title="Port Forward">🔀</button>
                      {/if}
                      {#if activeKind === 'deployments' || activeKind === 'statefulsets'}
                        <button class="btn-action" on:click|stopPropagation={() => openScaleDialog(res)} title="Scale">⚖</button>
                        <button class="btn-action" on:click|stopPropagation={() => restartDeployment(res)} title="Restart">🔄</button>
                      {/if}
                      {#if activeKind === 'crds'}
                        <button class="btn-action" on:click|stopPropagation={() => openCRDInstances(res)} title="View Instances">📂</button>
                      {/if}
                      <button class="btn-action btn-danger" on:click|stopPropagation={() => deleteResource(res)} title="Delete">🗑</button>
                    </td>
                  </tr>
                {/each}
              </tbody>
            </table>
          </div>
        {/if}
      {/if}
    </div>

    <!-- Resize handle: resource-list ↔ detail-panel -->
    {#if panelMode !== 'none'}
      <!-- svelte-ignore a11y-no-static-element-interactions -->
      <div class="k8s-resize-handle" on:mousedown={(e) => startK8sResize('detail', e)}></div>
    {/if}

    <!-- Right: Detail panel -->
    <div class="detail-panel" class:open={panelMode !== 'none'} class:detail-expanded={detailExpanded} style={panelMode !== 'none' && !detailExpanded ? `width:${k8sDetailWidth}px;min-width:${k8sDetailWidth}px` : ''}>
      {#if selectedResource && panelMode !== 'none'}
        <div class="detail-header">
          <div class="detail-title">
            <span class="detail-kind">{singularKind(activeKind)}</span>
            <h4>{selectedResource.name}</h4>
          </div>
          <div class="detail-header-actions">
            <button class="btn-close" on:click={() => { detailExpanded = !detailExpanded; }} title={detailExpanded ? 'Collapse panel' : 'Expand panel'}>
              {detailExpanded ? '⇥' : '⇤'}
            </button>
            <button class="btn-close" on:click={() => { panelMode = 'none'; detailExpanded = false; }} title="Close (Esc)">✕</button>
          </div>
        </div>
        <!-- Tab bar -->
        <div class="detail-tabs">
          <button class="dtab" class:active={panelMode === 'properties'} on:click={() => { panelMode = 'properties'; loadResourceEvents(selectedResource); }}>Properties</button>
          <button class="dtab" class:active={panelMode === 'yaml'} on:click={() => switchToYAML(selectedResource)}>YAML</button>
          <button class="dtab" class:active={panelMode === 'describe'} on:click={() => { describeResource(selectedResource); }}>Describe</button>
          {#if activeKind === 'pods'}
            <button class="dtab" class:active={panelMode === 'logs'} on:click={() => openLogs(selectedResource)}>Logs</button>
            <button class="dtab" class:active={panelMode === 'shell'} on:click={() => openShell(selectedResource)}>Shell</button>
          {/if}
          <button class="dtab dtab-ai" class:active={panelMode === 'ai'} on:click={() => { panelMode = 'ai'; showAIPanel = false; }}>🤖 AI</button>
        </div>
        <!-- Tab content -->
        {#if panelMode === 'properties'}
          <div class="props-panel">
            <!-- Common metadata -->
            <div class="props-section">
              <div class="props-row"><span class="props-key">Created</span><span class="props-val">{relativeAge(selectedResource._raw?.metadata?.creationTimestamp)} ago &nbsp;<span class="props-ts">{selectedResource._raw?.metadata?.creationTimestamp || ''}</span></span></div>
              <div class="props-row"><span class="props-key">Name</span><span class="props-val">{selectedResource.name}</span></div>
              {#if selectedResource.namespace}
                <div class="props-row"><span class="props-key">Namespace</span><span class="props-val props-link">{selectedResource.namespace}</span></div>
              {/if}
              <!-- Labels -->
              {#if Object.keys(selectedResource._raw?.metadata?.labels || {}).length > 0}
                <div class="props-row props-row-top">
                  <span class="props-key">Labels</span>
                  <span class="props-val">
                    {#each Object.entries(selectedResource._raw?.metadata?.labels || {}) as [k, v]}
                      <span class="label-chip">{k}={String(v)}</span>
                    {/each}
                  </span>
                </div>
              {/if}
              <!-- Annotations count -->
              {#if Object.keys(selectedResource._raw?.metadata?.annotations || {}).length > 0}
                <div class="props-row"><span class="props-key">Annotations</span><span class="props-val">{Object.keys(selectedResource._raw?.metadata?.annotations || {}).length} annotations</span></div>
              {/if}
              <!-- Owner references -->
              {#if (selectedResource._raw?.metadata?.ownerReferences || []).length > 0}
                <div class="props-row">
                  <span class="props-key">Controlled By</span>
                  <span class="props-val">
                    {#each (selectedResource._raw?.metadata?.ownerReferences || []) as owner}
                      <span class="props-link">{owner.kind} {owner.name}</span>
                    {/each}
                  </span>
                </div>
              {/if}
            </div>

            <!-- === POD SPECIFICS === -->
            {#if activeKind === 'pods'}
              {@const raw = selectedResource._raw}
              <div class="props-section">
                <div class="props-row"><span class="props-key">Status</span><span class="props-val {podPhaseClass}">{raw?.status?.phase || ''}{#if podIsReady}, <span class="props-ready">ready</span>{/if}</span></div>
                <div class="props-row"><span class="props-key">Node</span><span class="props-val props-link">{raw?.spec?.nodeName || '-'}</span></div>
                {#if raw?.status?.podIP}
                  <div class="props-row"><span class="props-key">Pod IP</span><span class="props-val props-mono">{raw.status.podIP}</span></div>
                {/if}
                {#if (raw?.status?.podIPs || []).length > 1}
                  <div class="props-row"><span class="props-key">Pod IPs</span><span class="props-val props-mono">{(raw?.status?.podIPs || []).map(p => p.ip).join('  ')}</span></div>
                {/if}
                <div class="props-row"><span class="props-key">Restarts</span><span class="props-val">{selectedResource.restarts ?? 0}</span></div>
                <div class="props-row"><span class="props-key">Ready</span><span class="props-val">{selectedResource.ready}</span></div>
                {#if raw?.spec?.serviceAccountName}
                  <div class="props-row"><span class="props-key">Service Account</span><span class="props-val props-link">{raw.spec.serviceAccountName}</span></div>
                {/if}
                {#if raw?.spec?.priority !== undefined}
                  <div class="props-row"><span class="props-key">Priority</span><span class="props-val">{raw.spec.priority}</span></div>
                {/if}
              </div>
              <!-- Containers -->
              {#each (raw?.spec?.containers || []) as ctr}
                <div class="props-container-section">
                  <div class="props-container-title">📦 {ctr.name}</div>
                  <div class="props-row"><span class="props-key">Image</span><span class="props-val props-mono props-image">{ctr.image}</span></div>
                  {#if (ctr.env || []).length > 0}
                    <div class="props-row props-row-top">
                      <span class="props-key">Environment</span>
                      <span class="props-val">
                        {#each (ctr.env || []) as env}
                          <div class="env-row"><span class="env-key">{env.name}</span> : <span class="env-val">{env.value || (env.valueFrom ? `fieldRef(${env.valueFrom?.fieldRef?.fieldPath || 'ref'})` : '')}</span></div>
                        {/each}
                      </span>
                    </div>
                  {/if}
                  {#if (ctr.volumeMounts || []).length > 0}
                    <div class="props-row"><span class="props-key">Mounts</span><span class="props-val">{(ctr.volumeMounts || []).length} Mounts</span></div>
                  {/if}
                  {#if ctr.resources?.requests}
                    <div class="props-row"><span class="props-key">Requests</span><span class="props-val props-mono">CPU: {ctr.resources.requests.cpu || '-'}, Memory: {ctr.resources.requests.memory || '-'}</span></div>
                  {/if}
                  {#if ctr.resources?.limits}
                    <div class="props-row"><span class="props-key">Limits</span><span class="props-val props-mono">CPU: {ctr.resources.limits.cpu || '-'}, Memory: {ctr.resources.limits.memory || '-'}</span></div>
                  {/if}
                  {#if (ctr.ports || []).length > 0}
                    <div class="props-row"><span class="props-key">Ports</span><span class="props-val props-mono">{(ctr.ports||[]).map(p =>`${p.containerPort}/${p.protocol||'TCP'}`).join(', ')}</span></div>
                  {/if}
                </div>
              {/each}
            {/if}

            <!-- === DEPLOYMENT SPECIFICS === -->
            {#if activeKind === 'deployments'}
              {@const raw = selectedResource._raw}
              <div class="props-section">
                <div class="props-row"><span class="props-key">Replicas</span><span class="props-val">{raw?.spec?.replicas || 0} desired / {raw?.status?.readyReplicas || 0} ready / {raw?.status?.availableReplicas || 0} available</span></div>
                <div class="props-row"><span class="props-key">Strategy</span><span class="props-val">{raw?.spec?.strategy?.type || '-'}</span></div>
                {#if raw?.spec?.strategy?.rollingUpdate}
                  <div class="props-row"><span class="props-key">Rolling Update</span><span class="props-val props-mono">maxSurge: {raw.spec.strategy.rollingUpdate.maxSurge}, maxUnavailable: {raw.spec.strategy.rollingUpdate.maxUnavailable}</span></div>
                {/if}
                <div class="props-row"><span class="props-key">Selector</span><span class="props-val">{JSON.stringify(raw?.spec?.selector?.matchLabels || {})}</span></div>
                {#if raw?.spec?.template?.spec?.containers?.[0]}
                  <div class="props-row"><span class="props-key">Image</span><span class="props-val props-mono props-image">{raw.spec.template.spec.containers[0].image}</span></div>
                {/if}
                <div class="props-row"><span class="props-key">Conditions</span><span class="props-val">
                  {#each (raw?.status?.conditions || []) as cond}
                    <span class="label-chip" class:chip-ok={cond.status==='True'}>{cond.type}: {cond.status}</span>
                  {/each}
                </span></div>
              </div>
            {/if}

            <!-- === STATEFULSET SPECIFICS === -->
            {#if activeKind === 'statefulsets'}
              {@const raw = selectedResource._raw}
              <div class="props-section">
                <div class="props-row"><span class="props-key">Replicas</span><span class="props-val">{raw?.spec?.replicas || 0} desired / {raw?.status?.readyReplicas || 0} ready</span></div>
                <div class="props-row"><span class="props-key">Service Name</span><span class="props-val props-link">{raw?.spec?.serviceName || '-'}</span></div>
                <div class="props-row"><span class="props-key">Update Strategy</span><span class="props-val">{raw?.spec?.updateStrategy?.type || '-'}</span></div>
                {#if raw?.spec?.template?.spec?.containers?.[0]}
                  <div class="props-row"><span class="props-key">Image</span><span class="props-val props-mono props-image">{raw.spec.template.spec.containers[0].image}</span></div>
                {/if}
              </div>
            {/if}

            <!-- === DAEMONSET SPECIFICS === -->
            {#if activeKind === 'daemonsets'}
              {@const raw = selectedResource._raw}
              <div class="props-section">
                <div class="props-row"><span class="props-key">Desired</span><span class="props-val">{raw?.status?.desiredNumberScheduled || 0}</span></div>
                <div class="props-row"><span class="props-key">Current</span><span class="props-val">{raw?.status?.currentNumberScheduled || 0}</span></div>
                <div class="props-row"><span class="props-key">Ready</span><span class="props-val">{raw?.status?.numberReady || 0}</span></div>
                <div class="props-row"><span class="props-key">Up to Date</span><span class="props-val">{raw?.status?.updatedNumberScheduled || 0}</span></div>
                <div class="props-row"><span class="props-key">Update Strategy</span><span class="props-val">{raw?.spec?.updateStrategy?.type || '-'}</span></div>
                {#if raw?.spec?.template?.spec?.containers?.[0]}
                  <div class="props-row"><span class="props-key">Image</span><span class="props-val props-mono props-image">{raw.spec.template.spec.containers[0].image}</span></div>
                {/if}
              </div>
            {/if}

            <!-- === REPLICASET SPECIFICS === -->
            {#if activeKind === 'replicasets'}
              {@const raw = selectedResource._raw}
              <div class="props-section">
                <div class="props-row"><span class="props-key">Desired</span><span class="props-val">{raw?.spec?.replicas || 0}</span></div>
                <div class="props-row"><span class="props-key">Current</span><span class="props-val">{raw?.status?.replicas || 0}</span></div>
                <div class="props-row"><span class="props-key">Ready</span><span class="props-val">{raw?.status?.readyReplicas || 0}</span></div>
                {#if raw?.metadata?.ownerReferences?.[0]}
                  <div class="props-row"><span class="props-key">Owned By</span><span class="props-val props-link">{raw.metadata.ownerReferences[0].kind}/{raw.metadata.ownerReferences[0].name}</span></div>
                {/if}
              </div>
            {/if}

            <!-- === JOB SPECIFICS === -->
            {#if activeKind === 'jobs'}
              {@const raw = selectedResource._raw}
              <div class="props-section">
                <div class="props-row"><span class="props-key">Completions</span><span class="props-val">{raw?.status?.succeeded || 0} / {raw?.spec?.completions || 1}</span></div>
                <div class="props-row"><span class="props-key">Parallelism</span><span class="props-val">{raw?.spec?.parallelism || 1}</span></div>
                {#if raw?.status?.startTime}
                  <div class="props-row"><span class="props-key">Started</span><span class="props-val">{relativeAge(raw.status.startTime)} ago</span></div>
                {/if}
                {#if raw?.status?.completionTime}
                  <div class="props-row"><span class="props-key">Completed</span><span class="props-val">{relativeAge(raw.status.completionTime)} ago</span></div>
                {/if}
                <div class="props-row"><span class="props-key">Active Pods</span><span class="props-val">{raw?.status?.active || 0}</span></div>
                <div class="props-row"><span class="props-key">Failed Pods</span><span class="props-val">{raw?.status?.failed || 0}</span></div>
              </div>
            {/if}

            <!-- === CRONJOB SPECIFICS === -->
            {#if activeKind === 'cronjobs'}
              {@const raw = selectedResource._raw}
              <div class="props-section">
                <div class="props-row"><span class="props-key">Schedule</span><span class="props-val props-mono">{raw?.spec?.schedule || '-'}</span></div>
                <div class="props-row"><span class="props-key">Suspended</span><span class="props-val">{raw?.spec?.suspend ? 'Yes' : 'No'}</span></div>
                <div class="props-row"><span class="props-key">Active Jobs</span><span class="props-val">{(raw?.status?.active || []).length}</span></div>
                {#if raw?.status?.lastScheduleTime}
                  <div class="props-row"><span class="props-key">Last Schedule</span><span class="props-val">{relativeAge(raw.status.lastScheduleTime)} ago</span></div>
                {/if}
                <div class="props-row"><span class="props-key">Concurrency Policy</span><span class="props-val">{raw?.spec?.concurrencyPolicy || '-'}</span></div>
                <div class="props-row"><span class="props-key">Starting Deadline</span><span class="props-val">{raw?.spec?.startingDeadlineSeconds || 'None'}s</span></div>
              </div>
            {/if}

            <!-- === SERVICE SPECIFICS === -->
            {#if activeKind === 'services'}
              {@const raw = selectedResource._raw}
              <div class="props-section">
                <div class="props-row"><span class="props-key">Type</span><span class="props-val">{raw?.spec?.type || '-'}</span></div>
                <div class="props-row"><span class="props-key">Cluster IP</span><span class="props-val props-mono">{raw?.spec?.clusterIP || '-'}</span></div>
                {#if (raw?.spec?.clusterIPs || []).length > 1}
                  <div class="props-row"><span class="props-key">Cluster IPs</span><span class="props-val props-mono">{(raw?.spec?.clusterIPs || []).join(', ')}</span></div>
                {/if}
                {#if raw?.spec?.externalIPs?.length}
                  <div class="props-row"><span class="props-key">External IPs</span><span class="props-val props-mono">{raw.spec.externalIPs.join(', ')}</span></div>
                {/if}
                {#if (raw?.status?.loadBalancer?.ingress || []).length > 0}
                  <div class="props-row"><span class="props-key">Load Balancer</span><span class="props-val props-mono">{(raw.status.loadBalancer.ingress || []).map(lb =>lb.ip||lb.hostname).join(', ')}</span></div>
                {/if}
                <div class="props-row"><span class="props-key">Session Affinity</span><span class="props-val">{raw?.spec?.sessionAffinity || 'None'}</span></div>
                <div class="props-row props-row-top"><span class="props-key">Ports</span>
                  <span class="props-val">
                    {#each (raw?.spec?.ports || []) as p}
                      <div class="props-mono">{p.name ? p.name+': ':''}{p.port}/{p.protocol||'TCP'} → {p.targetPort}</div>
                    {/each}
                  </span>
                </div>
                <div class="props-row"><span class="props-key">Selector</span><span class="props-val">{JSON.stringify(raw?.spec?.selector || {})}</span></div>
              </div>
            {/if}

            <!-- === INGRESS SPECIFICS === -->
            {#if activeKind === 'ingresses'}
              {@const raw = selectedResource._raw}
              <div class="props-section">
                <div class="props-row"><span class="props-key">Class</span><span class="props-val">{raw?.spec?.ingressClassName || raw?.metadata?.annotations?.['kubernetes.io/ingress.class'] || '-'}</span></div>
                {#each (raw?.spec?.rules || []) as rule}
                  <div class="props-row props-row-top"><span class="props-key">Host</span>
                    <span class="props-val">
                      <div class="props-mono props-link">{rule.host || '*'}</div>
                      {#each (rule.http?.paths || []) as path}
                        <div class="props-mono">{path.path || '/'} → {path.backend?.service?.name || ''}:{path.backend?.service?.port?.number || ''}</div>
                      {/each}
                    </span>
                  </div>
                {/each}
                {#if (raw?.spec?.tls || []).length > 0}
                  <div class="props-row"><span class="props-key">TLS</span><span class="props-val">{(raw?.spec?.tls || []).map(t =>t.hosts?.join(', ')).join(', ')}</span></div>
                {/if}
              </div>
            {/if}

            <!-- === NETWORK POLICY SPECIFICS === -->
            {#if activeKind === 'networkpolicies'}
              {@const raw = selectedResource._raw}
              <div class="props-section">
                <div class="props-row"><span class="props-key">Pod Selector</span><span class="props-val props-mono">{JSON.stringify(raw?.spec?.podSelector?.matchLabels || {})}</span></div>
                <div class="props-row"><span class="props-key">Policy Types</span><span class="props-val">{(raw?.spec?.policyTypes || []).join(', ')}</span></div>
                {#if (raw?.spec?.ingress || []).length > 0}
                  <div class="props-row"><span class="props-key">Ingress Rules</span><span class="props-val">{(raw?.spec?.ingress || []).length} rule(s)</span></div>
                {/if}
                {#if (raw?.spec?.egress || []).length > 0}
                  <div class="props-row"><span class="props-key">Egress Rules</span><span class="props-val">{(raw?.spec?.egress || []).length} rule(s)</span></div>
                {/if}
              </div>
            {/if}

            <!-- === CONFIGMAP SPECIFICS === -->
            {#if activeKind === 'configmaps'}
              {@const raw = selectedResource._raw}
              {#if Object.keys(raw?.data || {}).length > 0}
                <div class="props-section-title">Data</div>
                <div class="props-section">
                  {#each Object.entries(raw?.data || {}) as [key, val]}
                    <div class="cm-entry">
                      <div class="cm-key">{key}</div>
                      <pre class="cm-val">{String(val)}</pre>
                    </div>
                  {/each}
                </div>
              {/if}
              {#if Object.keys(raw?.binaryData || {}).length > 0}
                <div class="props-section-title">Binary Data</div>
                <div class="props-section">
                  {#each Object.keys(raw?.binaryData || {}) as key}
                    <div class="props-row"><span class="props-key">{key}</span><span class="props-val props-sub">(binary data)</span></div>
                  {/each}
                </div>
              {/if}
            {/if}

            <!-- === SECRET SPECIFICS (with show/hide) === -->
            {#if activeKind === 'secrets'}
              {@const raw = selectedResource._raw}
              <div class="props-section">
                <div class="props-row"><span class="props-key">Type</span><span class="props-val">{raw?.type || '-'}</span></div>
              </div>
              {#if Object.keys(raw?.data || {}).length > 0}
                <div class="props-section-title">Data</div>
                <div class="props-section">
                  {#each Object.entries(raw?.data || {}) as [key, val]}
                    <div class="secret-entry">
                      <div class="secret-key">{key}</div>
                      <div class="secret-row">
                        <input
                          type={secretVisible[key] ? 'text' : 'password'}
                          class="secret-input"
                          value={secretVisible[key] ? decodeBase64(String(val)) : String(val)}
                          readonly
                        />
                        <button class="btn-eye" on:click={() => toggleSecretKey(key)} title={secretVisible[key] ? 'Hide' : 'Show decoded'}>
                          {secretVisible[key] ? '👁' : '🙈'}
                        </button>
                      </div>
                    </div>
                  {/each}
                </div>
              {/if}
            {/if}

            <!-- === SERVICE ACCOUNT SPECIFICS === -->
            {#if activeKind === 'serviceaccounts'}
              {@const raw = selectedResource._raw}
              <div class="props-section">
                {#if (raw?.secrets || []).length > 0}
                  <div class="props-row"><span class="props-key">Secrets</span><span class="props-val">{(raw?.secrets || []).map(s =>s.name).join(', ')}</span></div>
                {/if}
                {#if (raw?.imagePullSecrets || []).length > 0}
                  <div class="props-row"><span class="props-key">Image Pull Secrets</span><span class="props-val">{(raw?.imagePullSecrets || []).map(s =>s.name).join(', ')}</span></div>
                {/if}
                <div class="props-row"><span class="props-key">Automount Token</span><span class="props-val">{raw?.automountServiceAccountToken !== false ? 'Yes' : 'No'}</span></div>
              </div>
            {/if}

            <!-- === HPA SPECIFICS === -->
            {#if activeKind === 'hpa'}
              {@const raw = selectedResource._raw}
              <div class="props-section">
                <div class="props-row"><span class="props-key">Target</span><span class="props-val props-link">{raw?.spec?.scaleTargetRef?.kind}/{raw?.spec?.scaleTargetRef?.name}</span></div>
                <div class="props-row"><span class="props-key">Min Replicas</span><span class="props-val">{raw?.spec?.minReplicas || 1}</span></div>
                <div class="props-row"><span class="props-key">Max Replicas</span><span class="props-val">{raw?.spec?.maxReplicas || '-'}</span></div>
                <div class="props-row"><span class="props-key">Current Replicas</span><span class="props-val">{raw?.status?.currentReplicas || 0}</span></div>
                <div class="props-row"><span class="props-key">Desired Replicas</span><span class="props-val">{raw?.status?.desiredReplicas || 0}</span></div>
                {#if (raw?.spec?.metrics || []).length > 0}
                  <div class="props-row props-row-top"><span class="props-key">Metrics</span><span class="props-val">
                    {#each (raw?.spec?.metrics || []) as m}
                      <div class="props-mono">{m.type}: {m.resource?.name || m.external?.metric?.name || m.pods?.metric?.name || ''}</div>
                    {/each}
                  </span></div>
                {/if}
              </div>
            {/if}

            <!-- === PV SPECIFICS === -->
            {#if activeKind === 'persistentvolumes'}
              {@const raw = selectedResource._raw}
              <div class="props-section">
                <div class="props-row"><span class="props-key">Capacity</span><span class="props-val props-mono">{raw?.spec?.capacity?.storage || '-'}</span></div>
                <div class="props-row"><span class="props-key">Access Modes</span><span class="props-val">{(raw?.spec?.accessModes || []).join(', ')}</span></div>
                <div class="props-row"><span class="props-key">Reclaim Policy</span><span class="props-val">{raw?.spec?.persistentVolumeReclaimPolicy || '-'}</span></div>
                <div class="props-row"><span class="props-key">Storage Class</span><span class="props-val props-link">{raw?.spec?.storageClassName || '-'}</span></div>
                <div class="props-row"><span class="props-key">Volume Mode</span><span class="props-val">{raw?.spec?.volumeMode || 'Filesystem'}</span></div>
                <div class="props-row"><span class="props-key">Status</span><span class="props-val props-status-{(raw?.status?.phase||'').toLowerCase()}">{raw?.status?.phase || '-'}</span></div>
                {#if raw?.spec?.claimRef}
                  <div class="props-row"><span class="props-key">Claim</span><span class="props-val props-link">{raw.spec.claimRef.namespace}/{raw.spec.claimRef.name}</span></div>
                {/if}
              </div>
            {/if}

            <!-- === PVC SPECIFICS === -->
            {#if activeKind === 'persistentvolumeclaims'}
              {@const raw = selectedResource._raw}
              <div class="props-section">
                <div class="props-row"><span class="props-key">Status</span><span class="props-val props-status-{(raw?.status?.phase||'').toLowerCase()}">{raw?.status?.phase || '-'}</span></div>
                <div class="props-row"><span class="props-key">Volume</span><span class="props-val props-link">{raw?.spec?.volumeName || '-'}</span></div>
                <div class="props-row"><span class="props-key">Capacity</span><span class="props-val props-mono">{raw?.status?.capacity?.storage || '-'}</span></div>
                <div class="props-row"><span class="props-key">Access Modes</span><span class="props-val">{(raw?.spec?.accessModes || []).join(', ')}</span></div>
                <div class="props-row"><span class="props-key">Storage Class</span><span class="props-val props-link">{raw?.spec?.storageClassName || '-'}</span></div>
                <div class="props-row"><span class="props-key">Volume Mode</span><span class="props-val">{raw?.spec?.volumeMode || 'Filesystem'}</span></div>
              </div>
            {/if}

            <!-- === STORAGECLASS SPECIFICS === -->
            {#if activeKind === 'storageclasses'}
              {@const raw = selectedResource._raw}
              <div class="props-section">
                <div class="props-row"><span class="props-key">Provisioner</span><span class="props-val props-mono">{raw?.provisioner || '-'}</span></div>
                <div class="props-row"><span class="props-key">Reclaim Policy</span><span class="props-val">{raw?.reclaimPolicy || '-'}</span></div>
                <div class="props-row"><span class="props-key">Volume Binding Mode</span><span class="props-val">{raw?.volumeBindingMode || '-'}</span></div>
                <div class="props-row"><span class="props-key">Allow Expansion</span><span class="props-val">{raw?.allowVolumeExpansion ? 'Yes' : 'No'}</span></div>
                {#if raw?.parameters && Object.keys(raw.parameters).length > 0}
                  <div class="props-row props-row-top"><span class="props-key">Parameters</span><span class="props-val">
                    {#each Object.entries(raw.parameters) as [k, v]}
                      <div class="props-mono">{k}: {String(v)}</div>
                    {/each}
                  </span></div>
                {/if}
              </div>
            {/if}

            <!-- === NODE SPECIFICS === -->
            {#if activeKind === 'nodes'}
              {@const raw = selectedResource._raw}
              <div class="props-section">
                <div class="props-row"><span class="props-key">Status</span><span class="props-val">{selectedResource.status}</span></div>
                <div class="props-row"><span class="props-key">Roles</span><span class="props-val">{selectedResource.roles}</span></div>
                <div class="props-row"><span class="props-key">OS</span><span class="props-val">{raw?.status?.nodeInfo?.osImage || '-'}</span></div>
                <div class="props-row"><span class="props-key">Architecture</span><span class="props-val">{raw?.status?.nodeInfo?.architecture || '-'}</span></div>
                <div class="props-row"><span class="props-key">Kubelet Version</span><span class="props-val props-mono">{raw?.status?.nodeInfo?.kubeletVersion || '-'}</span></div>
                <div class="props-row"><span class="props-key">Container Runtime</span><span class="props-val props-mono">{raw?.status?.nodeInfo?.containerRuntimeVersion || '-'}</span></div>
                <div class="props-row"><span class="props-key">Kernel</span><span class="props-val props-mono">{raw?.status?.nodeInfo?.kernelVersion || '-'}</span></div>
                {#if (raw?.status?.addresses || []).length > 0}
                  <div class="props-row props-row-top"><span class="props-key">Addresses</span><span class="props-val">
                    {#each (raw?.status?.addresses || []) as addr}
                      <div class="props-mono">{addr.type}: {addr.address}</div>
                    {/each}
                  </span></div>
                {/if}
                {#if raw?.status?.allocatable}
                  <div class="props-row"><span class="props-key">CPU Allocatable</span><span class="props-val props-mono">{raw.status.allocatable.cpu}</span></div>
                  <div class="props-row"><span class="props-key">Memory Allocatable</span><span class="props-val props-mono">{raw.status.allocatable.memory}</span></div>
                {/if}
                <div class="props-row props-row-top"><span class="props-key">Conditions</span><span class="props-val">
                  {#each (raw?.status?.conditions || []) as cond}
                    <span class="label-chip" class:chip-ok={cond.status==='True' && cond.type==='Ready'} class:chip-warn={cond.status!=='False' && cond.type!=='Ready'}>{cond.type}: {cond.status}</span>
                  {/each}
                </span></div>
              </div>
            {/if}

            <!-- === ROLE / CLUSTERROLE SPECIFICS === -->
            {#if activeKind === 'roles' || activeKind === 'clusterroles'}
              {@const raw = selectedResource._raw}
              {#if (raw?.rules || []).length > 0}
                <div class="props-section-title">Rules</div>
                <div class="props-section">
                  {#each (raw?.rules || []) as rule, ri}
                    <div class="rbac-rule">
                      <div class="rbac-rule-num">Rule {ri+1}</div>
                      <div class="props-row"><span class="props-key">API Groups</span><span class="props-val props-mono">{(rule.apiGroups||[]).map(g =>g||'(core)').join(', ')}</span></div>
                      <div class="props-row"><span class="props-key">Resources</span><span class="props-val props-mono">{(rule.resources||[]).join(', ')}</span></div>
                      <div class="props-row"><span class="props-key">Verbs</span><span class="props-val">{(rule.verbs||[]).map(v =>`<span class="verb-chip">${v}</span>`).join(' ')}</span></div>
                    </div>
                  {/each}
                </div>
              {/if}
            {/if}

            <!-- === ROLEBINDING / CLUSTERROLEBINDING SPECIFICS === -->
            {#if activeKind === 'rolebindings' || activeKind === 'clusterrolebindings'}
              {@const raw = selectedResource._raw}
              <div class="props-section">
                <div class="props-row"><span class="props-key">Role</span><span class="props-val props-link">{raw?.roleRef?.kind}/{raw?.roleRef?.name}</span></div>
                {#if (raw?.subjects || []).length > 0}
                  <div class="props-row props-row-top"><span class="props-key">Subjects</span><span class="props-val">
                    {#each (raw?.subjects || []) as sub}
                      <div class="props-row-inner">
                        <span class="label-chip">{sub.kind}: {sub.name}</span>
                        {#if sub.namespace}<span class="props-sub">ns: {sub.namespace}</span>{/if}
                      </div>
                    {/each}
                  </span></div>
                {/if}
              </div>
            {/if}

            <!-- === RESOURCE QUOTA SPECIFICS === -->
            {#if activeKind === 'resourcequotas'}
              {@const raw = selectedResource._raw}
              {#if raw?.status?.hard}
                <div class="props-section-title">Quota</div>
                <div class="props-section">
                  {#each Object.entries(raw.status.hard) as [key, hard]}
                    <div class="props-row">
                      <span class="props-key">{key}</span>
                      <span class="props-val props-mono">{raw?.status?.used?.[key] || '0'} / {String(hard)}</span>
                    </div>
                  {/each}
                </div>
              {/if}
            {/if}

            <!-- === LIMIT RANGE SPECIFICS === -->
            {#if activeKind === 'limitranges'}
              {@const raw = selectedResource._raw}
              {#if (raw?.spec?.limits || []).length > 0}
                <div class="props-section-title">Limits</div>
                <div class="props-section">
                  {#each (raw?.spec?.limits || []) as limit}
                    <div class="rbac-rule">
                      <div class="props-row"><span class="props-key">Type</span><span class="props-val">{limit.type}</span></div>
                      {#if limit.default}<div class="props-row"><span class="props-key">Default</span><span class="props-val props-mono">CPU: {limit.default.cpu||'-'}, Memory: {limit.default.memory||'-'}</span></div>{/if}
                      {#if limit.defaultRequest}<div class="props-row"><span class="props-key">Default Request</span><span class="props-val props-mono">CPU: {limit.defaultRequest.cpu||'-'}, Memory: {limit.defaultRequest.memory||'-'}</span></div>{/if}
                      {#if limit.max}<div class="props-row"><span class="props-key">Max</span><span class="props-val props-mono">CPU: {limit.max.cpu||'-'}, Memory: {limit.max.memory||'-'}</span></div>{/if}
                      {#if limit.min}<div class="props-row"><span class="props-key">Min</span><span class="props-val props-mono">CPU: {limit.min.cpu||'-'}, Memory: {limit.min.memory||'-'}</span></div>{/if}
                    </div>
                  {/each}
                </div>
              {/if}
            {/if}

            <!-- === EVENTS (all resource types) === -->
            <div class="props-section-title">Events</div>
            <div class="events-section">
              {#if propertiesLoading}
                <div class="props-sub">Loading events...</div>
              {:else if resourceEvents.length === 0}
                <div class="props-sub">No events found</div>
              {:else}
                <table class="events-table">
                  <thead><tr><th>Summary</th><th>Count</th><th>Age</th></tr></thead>
                  <tbody>
                    {#each resourceEvents.slice(0, 20) as ev}
                      <tr class:event-warn-row={ev.type === 'Warning'}>
                        <td class="ev-msg">{ev.reason ? `[${ev.reason}] `:''}{ev.message || ''}</td>
                        <td class="ev-count">{ev.count || 1}</td>
                        <td class="ev-age">{relativeAge(ev.lastTimestamp || ev.metadata?.creationTimestamp)}</td>
                      </tr>
                    {/each}
                  </tbody>
                </table>
              {/if}
            </div>
          </div>
        {:else if panelMode === 'yaml'}
          <div class="detail-toolbar">
            <button class="btn-primary" on:click={applyYAML}>💾 Apply</button>
          </div>
          {#if applyStatus}
            <div class="apply-status" class:apply-error={applyStatus.startsWith('Error')}>{applyStatus}</div>
          {/if}
          <textarea class="yaml-editor" bind:value={yamlContent} spellcheck="false"></textarea>
        {:else if panelMode === 'describe'}
          <pre class="describe-content">{describeContent}</pre>
        {:else if panelMode === 'logs'}
          <div class="log-controls">
            <select bind:value={logContainer} class="log-input" title="Container">
              {#if logContainers.length === 0}
                <option value="">All</option>
              {:else}
                {#each logContainers as c}
                  <option value={c}>{c}</option>
                {/each}
              {/if}
            </select>
            <input type="number" bind:value={logTailLines} min="10" max="5000" class="log-input log-lines" title="Tail lines" />
            <button class="btn-sm" on:click={fetchLogs}>Fetch</button>
            <button class="btn-sm" class:active={logAutoRefresh} on:click={toggleLogAutoRefresh}>
              {logAutoRefresh ? '⏸ Stop' : '▶ Auto'}
            </button>
            <button class="btn-sm" on:click={() => {
              const blob = new Blob([logContent], { type: 'text/plain' });
              const a = document.createElement('a');
              a.href = URL.createObjectURL(blob);
              a.download = `${selectedResource?.name || 'pod'}-logs.txt`;
              a.click();
              URL.revokeObjectURL(a.href);
            }} title="Download logs">⬇</button>
          </div>
          <div class="log-search-bar">
            <input class="log-input log-search" type="text" bind:value={logSearch} placeholder="Search in logs..." />
          </div>
          <pre class="log-content">{#if logSearch}{@html (logContent || '').replace(new RegExp(`(${logSearch.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')})`, 'gi'), '<mark>$1</mark>')}{:else}{logContent || 'Click Fetch to load logs.'}{/if}</pre>
        {:else if panelMode === 'shell'}
          {#if shellContainers.length > 1}
            <div class="shell-container-select">
              <label>Container:
                <select bind:value={shellContainer}>
                  {#each shellContainers as c}
                    <option value={c}>{c}</option>
                  {/each}
                </select>
              </label>
            </div>
          {/if}
          <div class="shell-output">
            {#each shellHistory as entry}
              <div class="shell-entry">
                <span class="shell-prompt">$ {entry.cmd}</span>
                <pre class="shell-result">{entry.out}</pre>
              </div>
            {/each}
          </div>
          <div class="shell-input-bar">
            <span class="prompt-symbol">$</span>
            <input
              bind:value={shellCommand}
              on:keydown={handleShellKeydown}
              placeholder="Type command and press Enter..."
              class="shell-input"
            />
          </div>
        {:else if panelMode === 'ai'}
          <div class="ai-tab-wrap">
            <K8sAIPanel
              currentYAML={yamlContent}
              {selectedResource}
              {activeKind}
              {selectedNamespace}
              containers={logContainers}
              on:applyYAML={handleAIApplyYAML}
            />
          </div>
        {/if}
      {/if}
    </div>

    <!-- Standalone AI Panel (when no resource detail open) -->
    {#if showAIPanel}
      <!-- svelte-ignore a11y-no-static-element-interactions -->
      <div class="k8s-resize-handle" on:mousedown={(e) => startK8sResize('ai', e)}></div>
      <div class="ai-standalone-panel" style="width:{k8sAIWidth}px;min-width:{k8sAIWidth}px">
        <div class="ai-standalone-header">
          <h4>🤖 K8s AI Assistant</h4>
          <button class="btn-close" on:click={() => showAIPanel = false} title="Close">✕</button>
        </div>
        <K8sAIPanel
          currentYAML={yamlContent}
          {selectedResource}
          {activeKind}
          {selectedNamespace}
          containers={logContainers}
          on:applyYAML={handleAIApplyYAML}
        />
      </div>
    {/if}
  </div>

  <!-- Port Forward dialog -->
  {#if showPortForwardDialog}
    <div class="modal-overlay" on:click={() => showPortForwardDialog = false} on:keydown={(e) => { if (e.key === 'Escape') showPortForwardDialog = false; }}>
      <div class="modal" on:click|stopPropagation on:keydown|stopPropagation>
        <h3>🔀 Port Forward</h3>
        <p>Resource: <strong>{pfResourceType}/{pfResource}</strong></p>
        <label>
          Local Port:
          <input type="number" bind:value={pfLocalPort} min="1" max="65535" />
        </label>
        <label>
          Remote Port:
          <input type="number" bind:value={pfRemotePort} min="1" max="65535" />
        </label>
        <div class="modal-actions">
          <button class="btn-primary" on:click={startPortForward}>▶ Start</button>
          <button class="btn-sm" on:click={() => showPortForwardDialog = false}>Cancel</button>
        </div>
      </div>
    </div>
  {/if}

  <!-- Scale dialog -->
  {#if showScaleDialog}
    <div class="modal-overlay" on:click={() => showScaleDialog = false} on:keydown={(e) => { if (e.key === 'Escape') showScaleDialog = false; }}>
      <div class="modal" on:click|stopPropagation on:keydown|stopPropagation>
        <h3>Scale Deployment</h3>
        <p>Deployment: <strong>{scaleTarget}</strong></p>
        <label>
          Replicas:
          <input type="number" bind:value={scaleReplicas} min="0" max="100" />
        </label>
        <div class="modal-actions">
          <button class="btn-primary" on:click={doScale}>Scale</button>
          <button class="btn-sm" on:click={() => showScaleDialog = false}>Cancel</button>
        </div>
      </div>
    </div>
  {/if}
</div>

<style>
  /* ===== Base ===== */
  .k8s-panel {
    height: 100%; display: flex; flex-direction: column;
    background: #0a0f1e; color: #e2e8f0; position: relative;
    font-family: -apple-system, BlinkMacSystemFont, 'Segoe UI', system-ui, sans-serif;
  }

  /* ===== Toast Notifications ===== */
  .toast-container {
    position: fixed; top: 16px; right: 16px; z-index: 200;
    display: flex; flex-direction: column; gap: 8px; pointer-events: none;
  }
  .toast {
    padding: 10px 16px; border-radius: 8px; font-size: 13px; font-weight: 500;
    box-shadow: 0 8px 24px rgba(0,0,0,0.4); pointer-events: auto;
    animation: toastSlideIn 0.3s ease-out;
    backdrop-filter: blur(12px); display: flex; align-items: center; gap: 8px;
  }
  .toast-success { background: rgba(22, 101, 52, 0.9); color: #bbf7d0; border: 1px solid #22c55e33; }
  .toast-error { background: rgba(127, 29, 29, 0.9); color: #fecaca; border: 1px solid #ef444433; }
  .toast-info { background: rgba(30, 58, 138, 0.9); color: #bfdbfe; border: 1px solid #3b82f633; }
  .toast-icon { font-size: 14px; font-weight: 700; }
  @keyframes toastSlideIn { from { opacity: 0; transform: translateX(40px); } to { opacity: 1; transform: translateX(0); } }

  /* ===== Top Bar ===== */
  .top-bar {
    display: flex; justify-content: space-between; align-items: center;
    padding: 10px 20px; border-bottom: 1px solid #1e293b;
    background: linear-gradient(180deg, #0f172a 0%, #0a0f1e 100%);
  }
  .top-left { display: flex; align-items: center; gap: 16px; }
  .top-bar h2 { margin: 0; font-size: 17px; color: #f1f5f9; letter-spacing: -0.02em; }
  .breadcrumb { display: flex; align-items: center; gap: 6px; font-size: 12px; }
  .bc-link { background: none; border: none; color: #60a5fa; cursor: pointer; padding: 0; font-size: 12px; }
  .bc-link:hover { text-decoration: underline; }
  .bc-sep { color: #475569; }
  .bc-current { color: #94a3b8; }
  .top-controls { display: flex; gap: 12px; align-items: center; }
  .ctrl-group { display: flex; align-items: center; gap: 6px; }
  .ctrl-label { font-size: 10px; color: #64748b; text-transform: uppercase; letter-spacing: 0.05em; }
  .top-actions { display: flex; gap: 4px; align-items: center; }
  .btn-icon {
    background: #1e293b; border: 1px solid #334155; color: #94a3b8; border-radius: 6px;
    padding: 5px 10px; cursor: pointer; font-size: 15px; transition: all 0.15s;
  }
  .btn-icon:hover { background: #334155; color: #e2e8f0; border-color: #475569; }
  .btn-icon.toggled { background: #166534; color: #4ade80; border-color: #22c55e44; }
  .icon-spin { display: inline-block; transition: none; }
  .icon-spin.spinning { animation: spin 1s linear infinite; }
  @keyframes spin { from { transform: rotate(0deg); } to { transform: rotate(360deg); } }

  /* ===== Error Bar ===== */
  .error-bar {
    padding: 8px 20px; background: #450a0a; color: #fca5a5; border-bottom: 1px solid #7f1d1d;
    font-size: 13px; display: flex; justify-content: space-between; align-items: center;
  }
  .btn-dismiss { background: none; border: none; color: #fca5a5; cursor: pointer; font-size: 14px; }

  .main-area { display: flex; flex: 1; overflow: hidden; min-height: 0; }
  .main-area.k8s-resizing { cursor: col-resize; user-select: none; }

  /* ===== K8s Resize Handles ===== */
  .k8s-resize-handle {
    width: 4px; flex-shrink: 0; cursor: col-resize;
    background: transparent; transition: background 0.15s;
    position: relative; z-index: 5;
  }
  .k8s-resize-handle:hover,
  .k8s-resizing .k8s-resize-handle { background: #3b82f6; }

  /* ===== Resource Sidebar ===== */
  .resource-sidebar {
    width: 190px; min-width: 190px; border-right: 1px solid #1e293b;
    overflow-y: auto; padding: 4px 0; display: flex; flex-direction: column;
    background: #0c1222;
    position: relative;
  }
  .k8s-resizing .resource-sidebar { transition: none; }
  .resource-sidebar.sidebar-collapsed {
    width: 44px; min-width: 44px; overflow-x: hidden;
  }
  .sidebar-toggle {
    background: none; border: none; border-bottom: 1px solid #1e293b;
    color: #64748b; cursor: pointer; padding: 6px 0; font-size: 14px;
    display: flex; align-items: center; justify-content: center;
    transition: color 0.15s;
  }
  .sidebar-toggle:hover { color: #e2e8f0; background: #1e293b33; }
  .sidebar-toggle-icon { display: inline-block; transition: transform 0.2s; }
  .sidebar-toggle-icon.flipped { transform: rotate(180deg); }
  .res-item-mini {
    background: none; border: none; color: #94a3b8;
    font-size: 14px; padding: 6px 0; cursor: pointer;
    display: flex; align-items: center; justify-content: center;
    width: 100%; transition: all 0.12s; border-left: 2px solid transparent;
  }
  .res-item-mini:hover { background: #1e293b; color: #e2e8f0; }
  .res-item-mini.active { background: #1e3a5f44; color: #60a5fa; border-left-color: #3b82f6; }
  .res-group-label {
    display: flex; align-items: center; gap: 6px;
    font-size: 10px; color: #64748b; text-transform: uppercase; letter-spacing: 0.06em;
    padding: 12px 14px 4px; cursor: pointer; background: none; border: none; width: 100%; text-align: left;
    user-select: none;
  }
  .res-group-label:hover { color: #94a3b8; }
  .res-group-arrow { font-size: 10px; transition: transform 0.2s; display: inline-block; }
  .res-group-arrow.collapsed { transform: rotate(-90deg); }
  .res-item {
    display: flex; align-items: center; gap: 8px; width: 100%;
    background: none; border: none; color: #94a3b8; font-size: 12.5px;
    padding: 5px 14px 5px 20px; cursor: pointer; text-align: left;
    transition: all 0.12s; border-left: 2px solid transparent;
  }
  .res-item:hover { background: #1e293b; color: #e2e8f0; }
  .res-item.active { background: #1e3a5f44; color: #60a5fa; border-left-color: #3b82f6; }
  .res-icon { font-size: 13px; width: 18px; text-align: center; flex-shrink: 0; }
  .res-label { flex: 1; }
  .res-count {
    background: #334155; color: #94a3b8; font-size: 10px; padding: 1px 6px;
    border-radius: 10px; font-weight: 600; min-width: 18px; text-align: center;
  }
  .sidebar-footer {
    margin-top: auto; padding: 12px 14px; border-top: 1px solid #1e293b;
  }
  .kbd-hint { font-size: 10px; color: #475569; line-height: 1.5; }

  /* ===== Resource List ===== */
  .resource-list {
    flex: 1; display: flex; flex-direction: column; overflow: hidden; min-width: 0; min-height: 0;
  }
  .list-header {
    padding: 10px 16px; border-bottom: 1px solid #1e293b;
    display: flex; justify-content: space-between; align-items: center; gap: 12px;
    background: #0c1222;
  }
  .list-header h3 { margin: 0; font-size: 14px; color: #f1f5f9; white-space: nowrap; display: flex; align-items: center; gap: 8px; }
  .count { color: #64748b; font-weight: 400; font-size: 12px; }
  .header-spinner { display: inline-block; animation: spin 1s linear infinite; color: #3b82f6; font-size: 14px; }
  .list-controls { display: flex; gap: 8px; align-items: center; }

  /* Search */
  .search-wrap {
    display: flex; align-items: center; gap: 6px;
    background: #0a0f1e; border: 1px solid #334155; border-radius: 8px;
    padding: 0 10px; transition: all 0.2s; width: 220px;
  }
  .search-wrap:focus-within, .search-wrap.search-active { border-color: #3b82f6; box-shadow: 0 0 0 2px #3b82f611; }
  .search-icon { font-size: 12px; color: #64748b; flex-shrink: 0; }
  .search-input {
    background: transparent; border: none; color: #e2e8f0; font-size: 12px;
    padding: 6px 0; flex: 1; outline: none; min-width: 0;
  }
  .search-clear {
    background: none; border: none; color: #64748b; cursor: pointer; font-size: 12px;
    padding: 2px; line-height: 1;
  }
  .search-clear:hover { color: #e2e8f0; }

  /* Skeleton loading */
  .skeleton-grid {
    display: grid; grid-template-columns: repeat(auto-fill, minmax(160px, 1fr));
    gap: 16px; padding: 20px;
  }
  .skeleton-card {
    background: #1e293b; border-radius: 10px; height: 100px;
    border: 1px solid #334155; overflow: hidden;
  }
  .skeleton-rows { padding: 0; }
  .skeleton-row {
    height: 40px; border-bottom: 1px solid #1e293b; overflow: hidden;
  }
  .skel-pulse {
    width: 100%; height: 100%;
    background: linear-gradient(90deg, transparent 0%, #1e293b55 50%, transparent 100%);
    animation: skelPulse 1.5s ease-in-out infinite;
  }
  @keyframes skelPulse { 0% { transform: translateX(-100%); } 100% { transform: translateX(100%); } }

  /* Empty state */
  .empty-state { padding: 60px 20px; text-align: center; }
  .empty-icon { font-size: 40px; margin-bottom: 12px; }
  .empty-title { font-size: 16px; color: #94a3b8; font-weight: 600; }
  .empty-sub { font-size: 13px; color: #64748b; margin-top: 4px; }

  /* ===== Overview Dashboard ===== */
  .overview-grid {
    display: grid; grid-template-columns: repeat(auto-fill, minmax(155px, 1fr));
    gap: 14px; padding: 20px;
  }
  .overview-card {
    background: #111827; border-radius: 12px; padding: 20px 16px; text-align: center;
    border: 1px solid #1e293b; transition: all 0.2s; cursor: pointer;
    position: relative; overflow: hidden;
  }
  .overview-card::before {
    content: ''; position: absolute; top: 0; left: 0; right: 0; height: 2px;
    background: #3b82f6; opacity: 0; transition: opacity 0.2s;
  }
  .overview-card:hover { border-color: #334155; transform: translateY(-2px); box-shadow: 0 4px 16px rgba(0,0,0,0.3); }
  .overview-card:hover::before { opacity: 1; }
  .overview-card.warning-card { border-color: #92400e; }
  .overview-card.warning-card::before { background: #f59e0b; opacity: 1; }
  .ov-icon { font-size: 20px; margin-bottom: 6px; }
  .ov-value { font-size: 30px; font-weight: 700; color: #e2e8f0; line-height: 1.2; }
  .ov-value.ov-healthy { color: #4ade80; }
  .warning-card .ov-value { color: #fbbf24; }
  .ov-label { font-size: 11px; color: #64748b; margin-top: 4px; text-transform: uppercase; letter-spacing: 0.05em; }
  .metrics-section { padding: 0 20px 20px; }
  .metrics-section h4 { margin: 16px 0 8px; font-size: 13px; color: #94a3b8; font-weight: 600; display: flex; align-items: center; gap: 6px; }
  .metrics-count { color: #64748b; font-weight: 400; font-size: 11px; }
  .metrics-table { overflow: auto; border-radius: 8px; border: 1px solid #1e293b; }
  .metric-val { font-family: 'JetBrains Mono', 'Fira Code', monospace; font-size: 11px; color: #60a5fa; }
  .pod-metric-name { font-family: 'JetBrains Mono', 'Fira Code', monospace; font-size: 11px; max-width: 250px; overflow: hidden; text-overflow: ellipsis; }

  /* ===== Table ===== */
  .table-wrap { flex: 1; overflow: scroll; }
  table { width: 100%; border-collapse: collapse; font-size: 12px; }
  thead { position: sticky; top: 0; z-index: 1; }
  th {
    background: #111827; color: #64748b; font-weight: 600; text-align: left;
    padding: 8px 12px; border-bottom: 1px solid #1e293b; white-space: nowrap;
    font-size: 11px; text-transform: uppercase; letter-spacing: 0.04em;
  }
  th.sortable { cursor: pointer; user-select: none; }
  th.sortable:hover { color: #94a3b8; }
  .sort-arrow { font-size: 9px; margin-left: 3px; color: #3b82f6; }
  td {
    padding: 7px 12px; border-bottom: 1px solid #111827; color: #cbd5e1;
    white-space: nowrap; overflow: hidden; text-overflow: ellipsis; max-width: 300px;
  }
  tr { cursor: pointer; transition: background 0.1s; }
  tr:hover { background: #1e293b44; }
  tr.selected { background: #1e3a5f66; }
  tr.alt-row { background: #0c122233; }
  tr.alt-row:hover { background: #1e293b44; }

  /* Status badges */
  .status-badge {
    display: inline-flex; align-items: center; gap: 5px;
    padding: 2px 8px; border-radius: 12px; font-size: 11px; font-weight: 500;
  }
  .status-dot {
    width: 6px; height: 6px; border-radius: 50%; display: inline-block;
  }
  .status-ok { background: #052e16; color: #4ade80; }
  .status-ok .status-dot { background: #4ade80; box-shadow: 0 0 4px #4ade80; }
  .status-warn { background: #422006; color: #fbbf24; }
  .status-warn .status-dot { background: #fbbf24; }
  .status-err { background: #450a0a; color: #f87171; }
  .status-err .status-dot { background: #f87171; }

  .res-name-cell { color: #e2e8f0; font-weight: 500; font-family: 'JetBrains Mono', 'Fira Code', monospace; font-size: 11.5px; }
  .ns-badge { background: #1e293b; color: #64748b; padding: 2px 7px; border-radius: 4px; font-size: 10px; font-family: monospace; }
  .event-type { padding: 2px 8px; border-radius: 4px; font-size: 11px; font-weight: 500; }
  .event-warn { background: #422006; color: #fbbf24; }
  .event-normal { background: #052e16; color: #4ade80; }

  .actions-cell { white-space: nowrap; }
  .btn-action {
    background: transparent; color: #94a3b8; border: 1px solid transparent; border-radius: 5px;
    padding: 3px 6px; cursor: pointer; font-size: 12px; margin: 0 1px; transition: all 0.12s;
  }
  .btn-action:hover { background: #1e293b; border-color: #334155; color: #e2e8f0; }
  .btn-action.btn-danger:hover { background: #450a0a; border-color: #7f1d1d; color: #f87171; }
  .btn-sm {
    background: #1e293b; color: #94a3b8; border: 1px solid #334155; border-radius: 5px;
    padding: 3px 8px; cursor: pointer; font-size: 11px; margin: 0 1px; transition: all 0.12s;
  }
  .btn-sm:hover { background: #334155; color: #e2e8f0; }
  .btn-sm.active { background: #166534; color: #4ade80; border-color: #22c55e44; }
  .btn-sm.btn-danger:hover { background: #450a0a; color: #fca5a5; }

  /* ===== Detail Panel ===== */
  .detail-panel {
    width: 0; overflow: hidden; transition: width 0.25s ease, min-width 0.25s ease, flex 0.25s ease;
    border-left: 1px solid #1e293b; display: flex; flex-direction: column;
    background: #0c1222; min-height: 0;
  }
  .detail-panel.open { width: 500px; min-width: 400px; overflow: hidden; }
  .detail-panel.detail-expanded { width: auto; min-width: 0; flex: 1; overflow: hidden; }
  .k8s-resizing .detail-panel { transition: none; }
  .detail-header {
    display: flex; justify-content: space-between; align-items: center;
    padding: 10px 14px; border-bottom: 1px solid #1e293b;
    flex-shrink: 0;
  }
  .detail-header-actions { display: flex; gap: 4px; align-items: center; }
  .detail-title { overflow: hidden; }
  .detail-kind {
    font-size: 10px; color: #64748b; text-transform: uppercase; letter-spacing: 0.05em;
    display: block; margin-bottom: 2px;
  }
  .detail-header h4 { margin: 0; font-size: 13px; color: #f1f5f9; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .btn-close {
    background: #1e293b; border: 1px solid #334155; color: #94a3b8; border-radius: 6px;
    padding: 4px 8px; cursor: pointer; font-size: 12px; transition: all 0.12s;
  }
  .btn-close:hover { background: #334155; color: #e2e8f0; }

  /* Detail tabs */
  .detail-tabs {
    display: flex; border-bottom: 1px solid #1e293b; background: #0a0f1e;
    flex-shrink: 0;
  }
  .dtab {
    background: none; border: none; color: #64748b; font-size: 12px;
    padding: 8px 16px; cursor: pointer; border-bottom: 2px solid transparent;
    transition: all 0.15s; font-weight: 500;
  }
  .dtab:hover { color: #94a3b8; background: #1e293b33; }
  .dtab.active { color: #60a5fa; border-bottom-color: #3b82f6; }

  .detail-toolbar {
    padding: 8px 14px; border-bottom: 1px solid #1e293b; display: flex; gap: 6px;
    flex-shrink: 0;
  }
  .btn-primary {
    background: #2563eb; color: white; border: none; border-radius: 6px;
    padding: 5px 14px; font-size: 12px; cursor: pointer; font-weight: 600;
    transition: background 0.15s;
  }
  .btn-primary:hover { background: #1d4ed8; }

  .apply-status {
    padding: 6px 14px; font-size: 12px; color: #4ade80; background: #052e16;
    border-bottom: 1px solid #1e293b; flex-shrink: 0;
  }
  .apply-status.apply-error { color: #fca5a5; background: #450a0a; }

  .yaml-editor {
    flex: 1; height: 0; min-height: 0; background: #080c18; color: #e2e8f0; border: none; padding: 12px;
    font-family: 'JetBrains Mono', 'Fira Code', 'Consolas', monospace;
    font-size: 12px; line-height: 1.6; resize: none; outline: none;
    tab-size: 2; white-space: pre; overflow: auto;
    scrollbar-color: #5b7094 #162032;
    scrollbar-width: auto;
  }
  .describe-content {
    flex: 1; height: 0; min-height: 0; overflow: auto; margin: 0; padding: 12px;
    font-size: 12px; line-height: 1.5; color: #cbd5e1;
    font-family: 'JetBrains Mono', 'Fira Code', 'Consolas', monospace;
    white-space: pre-wrap; word-break: break-word;
    scrollbar-color: #5b7094 #162032;
    scrollbar-width: auto;
  }

  /* ===== Logs ===== */
  .log-controls {
    display: flex; gap: 6px; padding: 8px 14px; border-bottom: 1px solid #1e293b;
    align-items: center; flex-wrap: wrap; flex-shrink: 0;
  }
  .log-input {
    background: #0a0f1e; border: 1px solid #334155; border-radius: 5px;
    color: #e2e8f0; padding: 4px 8px; font-size: 11px;
  }
  .log-input:focus { outline: none; border-color: #3b82f6; }
  .log-lines { width: 60px; }
  .log-search-bar { padding: 4px 14px; border-bottom: 1px solid #1e293b; flex-shrink: 0; }
  .log-search { width: 100%; box-sizing: border-box; }
  .log-content {
    flex: 1; height: 0; min-height: 0; overflow: auto; margin: 0; padding: 12px;
    font-size: 12px; line-height: 1.5; color: #94a3b8;
    font-family: 'JetBrains Mono', 'Fira Code', 'Consolas', monospace;
    white-space: pre-wrap; word-break: break-word; background: #080c18;
    scrollbar-color: #5b7094 #162032;
    scrollbar-width: auto;
  }

  /* ===== Shell ===== */
  .shell-container-select {
    padding: 6px 14px; border-bottom: 1px solid #1e293b; font-size: 12px;
  }
  .shell-container-select select {
    background: #0a0f1e; border: 1px solid #334155; border-radius: 4px;
    color: #e2e8f0; padding: 3px 6px; font-size: 11px;
  }
  .shell-output {
    flex: 1; height: 0; min-height: 0; overflow: auto; padding: 12px; background: #080c18;
    font-family: 'JetBrains Mono', 'Fira Code', 'Consolas', monospace;
    scrollbar-color: #5b7094 #162032;
    scrollbar-width: auto;
  }
  .shell-entry { margin-bottom: 8px; }
  .shell-prompt { color: #4ade80; font-size: 12px; }
  .shell-result {
    margin: 2px 0 0; padding: 0; font-size: 12px; line-height: 1.4;
    color: #cbd5e1; white-space: pre-wrap; word-break: break-word;
  }
  .shell-input-bar {
    display: flex; align-items: center; gap: 6px;
    padding: 8px 12px; border-top: 1px solid #1e293b; background: #080c18;
    flex-shrink: 0;
  }
  .prompt-symbol { color: #4ade80; font-family: monospace; font-size: 13px; }
  .shell-input {
    flex: 1; background: transparent; border: none; outline: none;
    color: #e2e8f0; font-family: 'JetBrains Mono', 'Fira Code', 'Consolas', monospace;
    font-size: 12px;
  }

  /* ===== Modal ===== */
  .modal-overlay {
    position: fixed; inset: 0; background: rgba(0,0,0,0.65); z-index: 100;
    display: flex; align-items: center; justify-content: center;
    backdrop-filter: blur(4px);
  }
  .modal {
    background: #111827; border-radius: 14px; padding: 24px; width: 340px;
    box-shadow: 0 24px 64px rgba(0,0,0,0.5); border: 1px solid #1e293b;
  }
  .modal h3 { margin: 0 0 14px; font-size: 16px; color: #f1f5f9; }
  .modal p { margin: 4px 0; font-size: 13px; color: #94a3b8; }
  .modal label {
    display: flex; align-items: center; gap: 8px; margin-top: 12px;
    font-size: 13px; color: #e2e8f0;
  }
  .modal input {
    background: #0a0f1e; border: 1px solid #334155; border-radius: 6px;
    color: #e2e8f0; padding: 6px 10px; font-size: 13px; width: 80px;
  }
  .modal input:focus { outline: none; border-color: #3b82f6; }
  .modal-actions { display: flex; gap: 8px; margin-top: 18px; justify-content: flex-end; }

  select, input:not(.shell-input):not(.log-input):not(.search-input) {
    background: #0a0f1e; border: 1px solid #334155; border-radius: 6px;
    padding: 5px 10px; color: #e2e8f0; font-size: 12px; transition: border-color 0.15s;
  }
  select:focus, input:focus { outline: none; border-color: #3b82f6; }

  /* ===== Port Forward Panel ===== */
  .pf-btn { position: relative; }
  .pf-active { color: #4ade80 !important; border-color: #22c55e33 !important; }
  .pf-badge {
    background: #22c55e; color: #0a0f1e; font-size: 9px; font-weight: 700;
    border-radius: 50%; width: 15px; height: 15px; display: inline-flex;
    align-items: center; justify-content: center; margin-left: 2px;
  }
  .pf-panel {
    border-bottom: 1px solid #1e293b; background: #0c1222;
    padding: 0; max-height: 200px; overflow-y: auto;
    animation: slideDown 0.2s ease-out;
  }
  @keyframes slideDown { from { max-height: 0; opacity: 0; } to { max-height: 200px; opacity: 1; } }
  .pf-header {
    display: flex; justify-content: space-between; align-items: center;
    padding: 8px 16px; border-bottom: 1px solid #1e293b;
  }
  .pf-header h4 { margin: 0; font-size: 13px; color: #f1f5f9; }
  .pf-empty { padding: 16px; text-align: center; color: #64748b; font-size: 12px; }
  .pf-list { padding: 4px 12px; }
  .pf-item {
    display: flex; justify-content: space-between; align-items: center;
    padding: 6px 10px; border-radius: 6px; margin: 2px 0;
    background: #111827; border: 1px solid #1e293b;
  }
  .pf-info { display: flex; gap: 12px; align-items: center; font-size: 12px; }
  .pf-resource { color: #60a5fa; font-weight: 600; font-family: monospace; font-size: 11px; }
  .pf-ns { color: #64748b; font-size: 11px; }
  .pf-ports { color: #4ade80; font-family: monospace; font-size: 11px; }

  /* ===== Scrollbar ===== */
  ::-webkit-scrollbar { width: 12px; height: 12px; background: #0f172a; }
  ::-webkit-scrollbar-track { background: #162032; border-radius: 6px; border: 1px solid #1e293b; }
  ::-webkit-scrollbar-thumb { background: linear-gradient(180deg, #5b7094, #3e5577); border-radius: 6px; border: 2px solid #162032; min-height: 40px; }
  ::-webkit-scrollbar-thumb:hover { background: linear-gradient(180deg, #7d9dc0, #5b7094); }

  /* ===== AI Integration ===== */
  .ai-toggle-btn.toggled {
    background: linear-gradient(135deg, #1e3a5f, #312e81) !important;
    color: #a5b4fc !important;
    border-color: #6366f1 !important;
    box-shadow: 0 0 10px rgba(99, 102, 241, 0.2);
  }
  .dtab-ai { color: #a78bfa !important; }
  .dtab-ai.active { color: #a5b4fc !important; border-bottom-color: #7c3aed !important; }
  .ai-tab-wrap { flex: 1; display: flex; flex-direction: column; overflow: hidden; min-height: 0; }

  .ai-standalone-panel {
    width: 420px; min-width: 360px; border-left: 1px solid #1e293b;
    display: flex; flex-direction: column; background: #0a0f1e;
    overflow: hidden; min-height: 0;
  }
  .k8s-resizing .ai-standalone-panel { transition: none; }
  .ai-standalone-header {
    display: flex; justify-content: space-between; align-items: center;
    padding: 10px 14px; border-bottom: 1px solid #1e293b;
    background: linear-gradient(135deg, #0f172a, #1e1b4b);
    flex-shrink: 0;
  }
  .ai-standalone-header h4 { margin: 0; font-size: 14px; color: #e2e8f0; }

  /* ===== Properties Panel ===== */
  .props-panel {
    overflow-y: auto;
    flex: 1;
    padding: 0 0 24px 0;
  }
  .props-section {
    border-bottom: 1px solid #1e293b;
    padding: 4px 0;
    margin-bottom: 0;
  }
  .props-section-title {
    font-size: 11px; font-weight: 700; text-transform: uppercase;
    letter-spacing: 0.08em; color: #64748b;
    padding: 10px 16px 4px 16px;
  }
  .props-row {
    display: flex; align-items: baseline; gap: 12px;
    padding: 6px 16px; border-bottom: 1px solid #0f172a;
    min-height: 32px;
  }
  .props-row:last-child { border-bottom: none; }
  .props-row-top { align-items: flex-start; }
  .props-key {
    min-width: 130px; max-width: 130px; font-size: 12px;
    color: #64748b; flex-shrink: 0;
  }
  .props-val {
    font-size: 12px; color: #e2e8f0; flex: 1;
    word-break: break-word; line-height: 1.5;
  }
  .props-link { color: #60a5fa; }
  .props-mono { font-family: 'SF Mono', 'Fira Code', monospace; font-size: 11px; }
  .props-image { color: #a78bfa; }
  .props-ts { font-size: 11px; color: #475569; margin-left: 4px; }
  .props-sub { font-size: 11px; color: #475569; font-style: italic; }
  .props-ready { color: #4ade80; }
  .props-status-running { color: #4ade80; }
  .props-status-bound { color: #4ade80; }
  .props-status-active { color: #4ade80; }
  .props-status-available { color: #4ade80; }
  .props-status-pending { color: #fbbf24; }
  .props-status-terminating { color: #f87171; }
  .props-status-failed { color: #f87171; }
  .props-status-unknown { color: #94a3b8; }
  .props-row-inner { display: flex; align-items: center; gap: 8px; margin-bottom: 4px; }

  /* Label chips */
  .label-chip {
    display: inline-block; background: #1e293b; color: #94a3b8;
    border-radius: 4px; padding: 2px 8px; font-size: 10px;
    margin: 2px 4px 2px 0; border: 1px solid #334155;
    font-family: 'SF Mono', monospace;
  }
  .label-chip.chip-ok { background: #052e16; color: #4ade80; border-color: #166534; }
  .label-chip.chip-warn { background: #422006; color: #fbbf24; border-color: #92400e; }

  /* Container section */
  .props-container-section {
    border: 1px solid #1e293b; margin: 8px 16px;
    border-radius: 8px; background: #0c1222;
  }
  .props-container-title {
    padding: 8px 14px; font-size: 12px; font-weight: 600;
    color: #a5b4fc; border-bottom: 1px solid #1e293b;
    background: #0f1629; border-radius: 8px 8px 0 0;
  }
  .props-container-section .props-row { padding: 5px 14px; }

  /* Env vars */
  .env-row { margin-bottom: 2px; font-size: 11px; font-family: 'SF Mono', monospace; }
  .env-key { color: #fbbf24; }
  .env-val { color: #94a3b8; }

  /* Secret data */
  .secret-entry { padding: 8px 16px; border-bottom: 1px solid #0f172a; }
  .secret-key { font-size: 11px; color: #94a3b8; margin-bottom: 4px; font-family: 'SF Mono', monospace; }
  .secret-row { display: flex; align-items: center; gap: 8px; }
  .secret-input {
    flex: 1; background: #1e293b; border: 1px solid #334155;
    border-radius: 6px; padding: 6px 10px; color: #e2e8f0;
    font-size: 12px; font-family: 'SF Mono', monospace;
    letter-spacing: 0.05em;
  }
  .btn-eye {
    background: #1e293b; border: 1px solid #334155; border-radius: 6px;
    padding: 4px 10px; cursor: pointer; font-size: 14px; flex-shrink: 0;
  }
  .btn-eye:hover { background: #334155; }

  /* ConfigMap data */
  .cm-entry { padding: 8px 16px; border-bottom: 1px solid #0f172a; }
  .cm-key { font-size: 11px; color: #fbbf24; font-family: 'SF Mono', monospace; margin-bottom: 4px; }
  .cm-val {
    font-size: 11px; font-family: 'SF Mono', monospace; color: #94a3b8;
    background: #0a0f1e; border: 1px solid #1e293b; border-radius: 6px;
    padding: 8px; margin: 0; white-space: pre-wrap; word-break: break-word;
    max-height: 150px; overflow-y: auto;
  }

  /* RBAC rules */
  .rbac-rule {
    border: 1px solid #1e293b; border-radius: 6px;
    margin: 4px 16px; background: #0a0f1e; overflow: hidden;
  }
  .rbac-rule .props-row { padding: 5px 12px; }
  .rbac-rule-num {
    font-size: 10px; color: #64748b; font-weight: 600;
    padding: 4px 12px; background: #0f172a; border-bottom: 1px solid #1e293b;
    text-transform: uppercase; letter-spacing: 0.06em;
  }
  .verb-chip {
    display: inline-block; background: #1e3a5f; color: #60a5fa;
    border-radius: 3px; padding: 1px 6px; font-size: 10px; margin: 2px 2px 2px 0;
    font-family: 'SF Mono', monospace;
  }

  /* Events table */
  .events-section { padding: 4px 16px 16px 16px; }
  .events-table {
    width: 100%; border-collapse: collapse; font-size: 11px;
  }
  .events-table th {
    text-align: left; color: #64748b; font-weight: 600;
    padding: 6px 8px; border-bottom: 1px solid #1e293b;
    text-transform: uppercase; letter-spacing: 0.05em; font-size: 10px;
  }
  .events-table td { padding: 6px 8px; border-bottom: 1px solid #0f172a; color: #94a3b8; vertical-align: top; }
  .events-table tr:last-child td { border-bottom: none; }
  .events-table tr.event-warn-row td { color: #fbbf24; background: #1c1400; }
  .ev-msg { max-width: 340px; word-break: break-word; line-height: 1.4; }
  .ev-count { text-align: center; color: #64748b; min-width: 40px; }
  .ev-age { white-space: nowrap; color: #475569; min-width: 40px; }
</style>
