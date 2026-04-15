<script lang="ts">
  import { onMount } from 'svelte';
  import {
    GitHubListPRs,
    GitHubPRBlastRadius,
  } from '../../wailsjs/go/main/App';

  // --- State ---
  let error = '';
  let loading = false;
  let repo = '';
  let prNumber = 0;
  let prs: any[] = [];
  let blastResult: any = null;
  let view: 'select' | 'result' = 'select';
  let prState = 'open';
  let prPage = 1;
  const prPageSize = 20;
  let authorFilter = '';

  $: filteredPRs = prs.filter((pr: any) => {
    if (authorFilter && !pr.author?.toLowerCase().includes(authorFilter.toLowerCase())) return false;
    return true;
  });
  $: prTotalPages = Math.max(1, Math.ceil(filteredPRs.length / prPageSize));
  $: paginatedPRs = filteredPRs.slice((prPage - 1) * prPageSize, prPage * prPageSize);

  // --- Load PRs ---
  async function loadPRs() {
    if (!repo.trim()) { error = 'Enter a repository (owner/repo)'; return; }
    error = '';
    loading = true;
    prPage = 1;
    try {
      prs = (await GitHubListPRs(repo.trim(), prState, 100)) || [];
    } catch (e) { error = String(e); }
    loading = false;
  }

  // --- Analyze a PR ---
  async function analyze(num: number) {
    error = '';
    loading = true;
    prNumber = num;
    try {
      blastResult = await GitHubPRBlastRadius(repo.trim(), num);
      view = 'result';
    } catch (e) { error = String(e); }
    loading = false;
  }

  function back() {
    view = 'select';
    blastResult = null;
  }

  function riskColor(level: string): string {
    switch (level) {
      case 'critical': return '#ef4444';
      case 'high': return '#f97316';
      case 'medium': return '#eab308';
      case 'low': return '#22c55e';
      default: return '#64748b';
    }
  }

  function statusIcon(status: string): string {
    switch (status) {
      case 'added': return '+';
      case 'removed': return '−';
      case 'modified': return '~';
      case 'renamed': return '→';
      default: return '·';
    }
  }

  function statusColor(status: string): string {
    switch (status) {
      case 'added': return '#22c55e';
      case 'removed': return '#ef4444';
      case 'modified': return '#eab308';
      case 'renamed': return '#38bdf8';
      default: return '#94a3b8';
    }
  }

  function catIcon(cat: string): string {
    switch (cat) {
      case 'backend': return '⚙';
      case 'frontend': return '◧';
      case 'infra': return '☁';
      case 'config': return '⊙';
      case 'test': return '✓';
      case 'docs': return '📄';
      case 'ci': return '⟳';
      default: return '·';
    }
  }

  function depIcon(type: string): string {
    switch (type) {
      case 'import': return '→';
      case 'config': return '⊙';
      case 'deployment': return '☁';
      case 'migration': return '⛁';
      case 'api': return '⌘';
      default: return '·';
    }
  }
</script>

<div class="impact-panel">
  <div class="impact-header">
    <h2>⊛ PR Impact / Blast Radius</h2>
    {#if view === 'result'}
      <button class="back-btn" on:click={back}>← Back to PRs</button>
    {/if}
  </div>

  {#if error}
    <div class="error-banner">{error}
      <button class="dismiss" on:click={() => error = ''}>✕</button>
    </div>
  {/if}

  {#if view === 'select'}
    <!-- PR Selection -->
    <div class="select-section">
      <div class="repo-row">
        <input class="repo-input" type="text" bind:value={repo} placeholder="owner/repo" on:keydown={(e) => e.key === 'Enter' && loadPRs()} />
        <select class="state-select" bind:value={prState}>
          <option value="open">Open</option>
          <option value="closed">Closed</option>
          <option value="all">All</option>
        </select>
        <button class="load-btn" on:click={loadPRs} disabled={loading}>
          {loading ? 'Loading…' : 'Load PRs'}
        </button>
      </div>

      <div class="pr-hint">Or enter a PR number directly:</div>
      <div class="direct-row">
        <input class="pr-input" type="number" bind:value={prNumber} placeholder="PR #" min="1" />
        <button class="analyze-btn" on:click={() => analyze(prNumber)} disabled={loading || !prNumber || !repo.trim()}>
          {loading ? 'Analyzing…' : 'Analyze Blast Radius'}
        </button>
      </div>

      {#if prs.length > 0}
        <div class="pr-filter-row">
          <input class="filter-input" type="text" bind:value={authorFilter} placeholder="Filter by author..." on:input={() => prPage = 1} />
          <span class="pr-count">{filteredPRs.length} of {prs.length} PRs</span>
        </div>
        <div class="pr-list">
          <div class="pr-list-header">
            <span class="pr-col-num">#</span>
            <span class="pr-col-status">Status</span>
            <span class="pr-col-title">Title</span>
            <span class="pr-col-author">Author</span>
            <span class="pr-col-branch">Branch</span>
            <span class="pr-col-action"></span>
          </div>
          {#each paginatedPRs as pr}
            <div class="pr-row">
              <span class="pr-col-num">#{pr.number}</span>
              <span class="pr-col-status">
                <span class="pr-state-badge" class:pr-open={pr.state === 'open'} class:pr-closed={pr.state === 'closed'} class:pr-merged={pr.state === 'merged'}>
                  {pr.state === 'open' ? '● Open' : pr.state === 'merged' ? '◆ Merged' : '○ Closed'}
                </span>
              </span>
              <span class="pr-col-title" title={pr.title}>{pr.title}</span>
              <span class="pr-col-author">{pr.author}</span>
              <span class="pr-col-branch">{pr.head} → {pr.base}</span>
              <button class="pr-analyze-btn" on:click={() => analyze(pr.number)} disabled={loading}>
                Analyze
              </button>
            </div>
          {/each}
          {#if filteredPRs.length > prPageSize}
            <div class="pagination">
              <button class="page-btn" disabled={prPage <= 1} on:click={() => prPage--}>← Prev</button>
              <span class="page-info">Page {prPage} of {prTotalPages} ({filteredPRs.length} PRs)</span>
              <button class="page-btn" disabled={prPage >= prTotalPages} on:click={() => prPage++}>Next →</button>
            </div>
          {/if}
        </div>
      {/if}
    </div>

  {:else if view === 'result' && blastResult}
    <!-- Blast Radius Result -->
    <div class="blast-result">

      <!-- Risk Banner -->
      <div class="risk-banner" style="border-left-color: {riskColor(blastResult.risk_level)}">
        <div class="risk-score" style="color: {riskColor(blastResult.risk_level)}">
          {blastResult.risk_score}
        </div>
        <div class="risk-info">
          <div class="risk-level" style="color: {riskColor(blastResult.risk_level)}">
            {blastResult.risk_level.toUpperCase()} RISK
          </div>
          <div class="risk-pr-title">
            PR #{blastResult.pr.number}: {blastResult.pr.title}
          </div>
          <div class="risk-meta">
            {blastResult.pr.author} · {blastResult.pr.head} → {blastResult.pr.base}
          </div>
        </div>
        <a class="pr-link" href={blastResult.pr.url} target="_blank" rel="noopener">View on GitHub ↗</a>
      </div>

      <!-- Stats Row -->
      <div class="stats-row">
        <div class="stat-card">
          <span class="stat-value">{blastResult.stats.total_files}</span>
          <span class="stat-label">Files Changed</span>
        </div>
        <div class="stat-card stat-add">
          <span class="stat-value">+{blastResult.stats.total_additions}</span>
          <span class="stat-label">Additions</span>
        </div>
        <div class="stat-card stat-del">
          <span class="stat-value">-{blastResult.stats.total_deletions}</span>
          <span class="stat-label">Deletions</span>
        </div>
        <div class="stat-card">
          <span class="stat-value">{blastResult.dependencies?.length || 0}</span>
          <span class="stat-label">Dependencies</span>
        </div>
        <div class="stat-card">
          <span class="stat-value">{blastResult.impact_areas?.length || 0}</span>
          <span class="stat-label">Impact Areas</span>
        </div>
      </div>

      <!-- Category Breakdown -->
      {#if blastResult.stats.by_category}
        <div class="section">
          <h3>Category Breakdown</h3>
          <div class="cat-bar">
            {#each Object.entries(blastResult.stats.by_category) as [cat, count]}
              <div class="cat-segment" title="{cat}: {count} files">
                <span class="cat-icon">{catIcon(cat)}</span>
                <span class="cat-name">{cat}</span>
                <span class="cat-count">{count}</span>
              </div>
            {/each}
          </div>
        </div>
      {/if}

      <!-- Language Breakdown -->
      {#if blastResult.stats.language_breakdown && Object.keys(blastResult.stats.language_breakdown).length > 0}
        <div class="section">
          <h3>Languages</h3>
          <div class="lang-chips">
            {#each Object.entries(blastResult.stats.language_breakdown) as [lang, count]}
              <span class="lang-chip">{lang}: {count}</span>
            {/each}
          </div>
        </div>
      {/if}

      <!-- Impact Areas -->
      {#if blastResult.impact_areas && blastResult.impact_areas.length > 0}
        <div class="section">
          <h3>Impact Areas</h3>
          <div class="impact-areas">
            {#each blastResult.impact_areas as area}
              <div class="area-card" class:high={area.risk_factor === 'high'} class:medium={area.risk_factor === 'medium'}>
                <div class="area-header">
                  <span class="area-icon">{catIcon(area.category)}</span>
                  <span class="area-name">{area.name}</span>
                  <span class="area-cat">{area.category}</span>
                  <span class="area-risk" style="color: {riskColor(area.risk_factor === 'high' ? 'high' : area.risk_factor === 'medium' ? 'medium' : 'low')}">
                    {area.risk_factor.toUpperCase()}
                  </span>
                </div>
                <div class="area-stats">
                  {area.file_count} files · +{area.additions} / -{area.deletions}
                </div>
                <div class="area-files">
                  {#each area.files as file}
                    <span class="area-file">{file}</span>
                  {/each}
                </div>
              </div>
            {/each}
          </div>
        </div>
      {/if}

      <!-- Dependencies / Blast View -->
      {#if blastResult.dependencies && blastResult.dependencies.length > 0}
        <div class="section">
          <h3>Dependency Blast View</h3>
          <div class="dep-legend">
            <span class="dep-legend-item"><span class="dep-type-badge import">→ import</span></span>
            <span class="dep-legend-item"><span class="dep-type-badge config">⊙ config</span></span>
            <span class="dep-legend-item"><span class="dep-type-badge deployment">☁ deployment</span></span>
            <span class="dep-legend-item"><span class="dep-type-badge migration">⛁ migration</span></span>
            <span class="dep-legend-item"><span class="dep-type-badge api">⌘ api</span></span>
          </div>
          <div class="dep-graph">
            {#each blastResult.dependencies as dep}
              <div class="dep-edge">
                <span class="dep-source" title={dep.source}>{dep.source.split('/').pop()}</span>
                <span class="dep-arrow">
                  <span class="dep-type-badge {dep.type}">{depIcon(dep.type)} {dep.type}</span>
                  {#if dep.direction === 'upstream'}
                    ←
                  {:else if dep.direction === 'downstream'}
                    →
                  {:else}
                    ↔
                  {/if}
                </span>
                <span class="dep-target" title={dep.target}>{dep.target.split('/').pop()}</span>
              </div>
            {/each}
          </div>
        </div>
      {/if}

      <!-- File Tree -->
      {#if blastResult.file_tree && blastResult.file_tree.length > 0}
        <div class="section">
          <h3>Changed Files</h3>
          <div class="file-tree">
            {#each blastResult.file_tree as node}
              <div class="tree-node">
                {#if node.type === 'dir'}
                  <div class="tree-dir">
                    <span class="tree-dir-icon">📂</span>
                    <span class="tree-dir-name">{node.name}</span>
                    <span class="tree-dir-changes">({node.changes} changes)</span>
                  </div>
                  {#if node.children}
                    {#each node.children as child}
                      <div class="tree-file">
                        <span class="tree-status" style="color: {statusColor(child.status)}">{statusIcon(child.status)}</span>
                        <span class="tree-file-name">{child.name}</span>
                        <span class="tree-file-cat">{catIcon(child.category)}</span>
                        <span class="tree-file-changes">±{child.changes}</span>
                      </div>
                    {/each}
                  {/if}
                {:else}
                  <div class="tree-file root-file">
                    <span class="tree-status" style="color: {statusColor(node.status)}">{statusIcon(node.status)}</span>
                    <span class="tree-file-name">{node.name}</span>
                    <span class="tree-file-cat">{catIcon(node.category)}</span>
                    <span class="tree-file-changes">±{node.changes}</span>
                  </div>
                {/if}
              </div>
            {/each}
          </div>
        </div>
      {/if}

    </div>
  {/if}

  {#if loading}
    <div class="loading-overlay">
      <div class="spinner"></div>
      <span>Analyzing PR impact…</span>
    </div>
  {/if}
</div>

<style>
  .impact-panel {
    height: 100%;
    overflow-y: auto;
    padding: 24px 32px;
    background: #0f172a;
    color: #e2e8f0;
  }
  .impact-header {
    display: flex;
    align-items: center;
    justify-content: space-between;
    margin-bottom: 20px;
  }
  .impact-header h2 { margin: 0; font-size: 20px; font-weight: 600; }
  .back-btn {
    padding: 6px 16px; border-radius: 8px; border: 1px solid #334155;
    background: transparent; color: #94a3b8; cursor: pointer; font-size: 13px;
  }
  .back-btn:hover { border-color: #3b82f6; color: #60a5fa; }
  .error-banner {
    background: #7f1d1d22; border: 1px solid #7f1d1d; border-radius: 8px;
    padding: 10px 16px; color: #fca5a5; margin-bottom: 16px; display: flex;
    justify-content: space-between; align-items: center; font-size: 13px;
  }
  .dismiss { background: none; border: none; color: #fca5a5; cursor: pointer; font-size: 16px; }

  /* PR Selection */
  .repo-row { display: flex; gap: 8px; margin-bottom: 12px; }
  .repo-input {
    flex: 1; padding: 8px 12px; border-radius: 8px; border: 1px solid #334155;
    background: #1e293b; color: #e2e8f0; font-size: 14px;
  }
  .state-select {
    padding: 8px 12px; border-radius: 8px; border: 1px solid #334155;
    background: #1e293b; color: #e2e8f0; font-size: 13px;
  }
  .load-btn, .analyze-btn {
    padding: 8px 20px; border-radius: 8px; border: none;
    background: #3b82f6; color: #fff; font-size: 13px; cursor: pointer; font-weight: 500;
  }
  .load-btn:hover, .analyze-btn:hover { background: #2563eb; }
  .load-btn:disabled, .analyze-btn:disabled { opacity: 0.5; cursor: not-allowed; }
  .pr-hint { color: #64748b; font-size: 12px; margin: 12px 0 6px; }
  .direct-row { display: flex; gap: 8px; margin-bottom: 20px; }
  .pr-input {
    width: 100px; padding: 8px 12px; border-radius: 8px; border: 1px solid #334155;
    background: #1e293b; color: #e2e8f0; font-size: 14px;
  }

  /* PR List */
  .pr-filter-row { display: flex; align-items: center; gap: 12px; margin-bottom: 8px; }
  .filter-input {
    flex: 1; max-width: 260px; padding: 6px 12px; border-radius: 8px; border: 1px solid #334155;
    background: #1e293b; color: #e2e8f0; font-size: 13px;
  }
  .pr-count { font-size: 12px; color: #64748b; }
  .pr-list { border: 1px solid #1e293b; border-radius: 10px; overflow: hidden; }
  .pr-list-header {
    display: grid; grid-template-columns: 60px 80px 1fr 120px 180px 80px;
    padding: 10px 16px; background: #1e293b; font-size: 11px; color: #64748b;
    text-transform: uppercase; font-weight: 600; letter-spacing: 0.5px;
  }
  .pr-row {
    display: grid; grid-template-columns: 60px 80px 1fr 120px 180px 80px;
    padding: 10px 16px; border-top: 1px solid #1e293b44; align-items: center; font-size: 13px;
  }
  .pr-row:hover { background: #1e293b55; }
  .pr-state-badge {
    font-size: 11px; font-weight: 600; padding: 2px 8px; border-radius: 10px;
    white-space: nowrap;
  }
  .pr-state-badge.pr-open { background: rgba(34,197,94,0.15); color: #22c55e; }
  .pr-state-badge.pr-closed { background: rgba(239,68,68,0.15); color: #ef4444; }
  .pr-state-badge.pr-merged { background: rgba(168,85,247,0.15); color: #a855f7; }
  .pr-col-title { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .pr-col-author { color: #94a3b8; }
  .pr-col-branch { color: #64748b; font-size: 12px; font-family: monospace; }
  .pr-analyze-btn {
    padding: 4px 12px; border-radius: 6px; border: 1px solid #334155;
    background: transparent; color: #38bdf8; font-size: 12px; cursor: pointer;
  }
  .pr-analyze-btn:hover { background: #1e293b; border-color: #38bdf8; }
  .pr-analyze-btn:disabled { opacity: 0.5; }

  /* Pagination */
  .pagination { display: flex; align-items: center; justify-content: center; gap: 0.75rem; padding: 0.75rem 0 0.25rem; border-top: 1px solid #334155; margin-top: 0.5rem; }
  .page-btn { background: #1e293b; border: 1px solid #334155; color: #e2e8f0; padding: 0.25rem 0.6rem; border-radius: 4px; font-size: 0.72rem; cursor: pointer; }
  .page-btn:disabled { opacity: 0.4; cursor: not-allowed; }
  .page-btn:hover:not(:disabled) { background: #334155; }
  .page-info { font-size: 0.72rem; color: #94a3b8; }

  /* Blast Result */
  .blast-result { display: flex; flex-direction: column; gap: 20px; }

  /* Risk Banner */
  .risk-banner {
    display: flex; align-items: center; gap: 16px; padding: 16px 20px;
    background: #1e293b; border-radius: 12px; border-left: 4px solid;
  }
  .risk-score { font-size: 36px; font-weight: 700; min-width: 60px; text-align: center; }
  .risk-info { flex: 1; }
  .risk-level { font-size: 13px; font-weight: 700; letter-spacing: 1px; }
  .risk-pr-title { font-size: 15px; margin-top: 4px; }
  .risk-meta { font-size: 12px; color: #64748b; margin-top: 2px; }
  .pr-link {
    padding: 6px 14px; border-radius: 8px; border: 1px solid #334155;
    color: #38bdf8; text-decoration: none; font-size: 12px; white-space: nowrap;
  }
  .pr-link:hover { background: #334155; }

  /* Stats Row */
  .stats-row { display: flex; gap: 12px; flex-wrap: wrap; }
  .stat-card {
    flex: 1; min-width: 100px; padding: 14px 16px; background: #1e293b;
    border-radius: 10px; text-align: center;
  }
  .stat-value { display: block; font-size: 22px; font-weight: 700; color: #e2e8f0; }
  .stat-label { display: block; font-size: 11px; color: #64748b; margin-top: 4px; text-transform: uppercase; }
  .stat-add .stat-value { color: #22c55e; }
  .stat-del .stat-value { color: #ef4444; }

  /* Section */
  .section { background: #1e293b; border-radius: 12px; padding: 16px 20px; }
  .section h3 { margin: 0 0 12px; font-size: 14px; font-weight: 600; color: #94a3b8; }

  /* Category Breakdown */
  .cat-bar { display: flex; gap: 8px; flex-wrap: wrap; }
  .cat-segment {
    display: flex; align-items: center; gap: 6px; padding: 6px 12px;
    background: #0f172a; border-radius: 8px; font-size: 13px;
  }
  .cat-icon { font-size: 14px; }
  .cat-name { color: #94a3b8; }
  .cat-count { color: #e2e8f0; font-weight: 600; }

  /* Language chips */
  .lang-chips { display: flex; gap: 6px; flex-wrap: wrap; }
  .lang-chip {
    padding: 4px 10px; background: #0f172a; border-radius: 6px;
    font-size: 12px; color: #94a3b8;
  }

  /* Impact Areas */
  .impact-areas { display: flex; flex-direction: column; gap: 10px; }
  .area-card {
    padding: 12px 16px; background: #0f172a; border-radius: 10px;
    border-left: 3px solid #334155;
  }
  .area-card.high { border-left-color: #ef4444; }
  .area-card.medium { border-left-color: #eab308; }
  .area-header { display: flex; align-items: center; gap: 8px; margin-bottom: 6px; }
  .area-icon { font-size: 14px; }
  .area-name { font-weight: 600; font-size: 14px; }
  .area-cat { color: #64748b; font-size: 12px; padding: 2px 8px; background: #1e293b; border-radius: 4px; }
  .area-risk { font-size: 11px; font-weight: 700; letter-spacing: 0.5px; margin-left: auto; }
  .area-stats { font-size: 12px; color: #64748b; margin-bottom: 6px; }
  .area-files { display: flex; flex-wrap: wrap; gap: 4px; }
  .area-file {
    font-size: 11px; color: #94a3b8; padding: 2px 6px;
    background: #1e293b; border-radius: 4px; font-family: monospace;
  }

  /* Dependency Blast View */
  .dep-legend { display: flex; gap: 10px; margin-bottom: 12px; flex-wrap: wrap; }
  .dep-legend-item { font-size: 12px; }
  .dep-graph { display: flex; flex-direction: column; gap: 6px; }
  .dep-edge {
    display: flex; align-items: center; gap: 8px; padding: 6px 10px;
    background: #0f172a; border-radius: 8px; font-size: 12px;
  }
  .dep-source, .dep-target {
    font-family: monospace; color: #94a3b8; max-width: 200px;
    overflow: hidden; text-overflow: ellipsis; white-space: nowrap;
  }
  .dep-arrow { display: flex; align-items: center; gap: 4px; color: #64748b; }
  .dep-type-badge {
    padding: 2px 8px; border-radius: 4px; font-size: 11px; font-weight: 500;
  }
  .dep-type-badge.import { background: #1e3a5f; color: #38bdf8; }
  .dep-type-badge.config { background: #3b2f1f; color: #eab308; }
  .dep-type-badge.deployment { background: #1f2f3b; color: #60a5fa; }
  .dep-type-badge.migration { background: #2f1f3b; color: #c084fc; }
  .dep-type-badge.api { background: #1f3b2f; color: #4ade80; }

  /* File Tree */
  .file-tree { font-size: 13px; }
  .tree-node { margin-bottom: 2px; }
  .tree-dir {
    display: flex; align-items: center; gap: 6px; padding: 6px 8px;
    font-weight: 600; color: #e2e8f0;
  }
  .tree-dir-icon { font-size: 14px; }
  .tree-dir-changes { color: #64748b; font-size: 11px; font-weight: 400; }
  .tree-file {
    display: flex; align-items: center; gap: 6px; padding: 4px 8px 4px 32px;
    font-family: monospace; font-size: 12px;
  }
  .tree-file.root-file { padding-left: 8px; }
  .tree-status { font-weight: 700; width: 14px; text-align: center; }
  .tree-file-name { flex: 1; color: #94a3b8; }
  .tree-file-cat { font-size: 12px; }
  .tree-file-changes { color: #64748b; font-size: 11px; min-width: 40px; text-align: right; }

  /* Loading */
  .loading-overlay {
    display: flex; align-items: center; justify-content: center; gap: 12px;
    padding: 40px; color: #64748b; font-size: 14px;
  }
  .spinner {
    width: 20px; height: 20px; border: 2px solid #334155;
    border-top-color: #3b82f6; border-radius: 50%;
    animation: spin 0.8s linear infinite;
  }
  @keyframes spin { to { transform: rotate(360deg); } }
</style>
