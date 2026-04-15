<script lang="ts">
  import { onMount } from 'svelte';
  import {
    K8sAIAvailable, K8sAIGenerate, K8sAIExplain, K8sAIValidate,
    K8sAISecurityScan, K8sAIOptimize, K8sAITroubleshoot, K8sAIChat,
    K8sAIDiagnoseLogs,
  } from '../../wailsjs/go/main/App';
  import { createEventDispatcher } from 'svelte';

  const dispatch = createEventDispatcher();

  // Props
  export let currentYAML = '';
  export let selectedResource: any = null;
  export let activeKind = '';
  export let selectedNamespace = '';
  export let containers: string[] = [];

  // State
  let aiAvailable = false;
  let loading = false;
  let activeAction: 'none' | 'generate' | 'explain' | 'validate' | 'security' | 'optimize' | 'troubleshoot' | 'diaglogs' | 'chat' = 'none';
  let aiResult = '';
  let aiError = '';

  // Generate mode
  let generatePrompt = '';

  // Diagnose logs mode
  let diagContainer = '__all__';
  let diagTimeRange = '';       // e.g. '5m', '15m', '1h', '4h', '24h', ''
  let diagKeyword = '';
  let diagSpanID = '';
  let diagTraceID = '';

  // Chat mode
  type ChatMsg = { role: 'user' | 'assistant'; content: string };
  let chatMessages: ChatMsg[] = [];
  let chatInput = '';

  // Extracted YAML from AI response (for "Apply" button)
  let extractedYAML = '';

  onMount(async () => {
    try { aiAvailable = await K8sAIAvailable(); } catch { aiAvailable = false; }
  });

  const actions = [
    { id: 'generate', icon: '🪄', label: 'Generate', tip: 'Generate YAML from description' },
    { id: 'explain', icon: '📖', label: 'Explain', tip: 'Explain current YAML' },
    { id: 'validate', icon: '✅', label: 'Validate', tip: 'Validate & fix YAML' },
    { id: 'security', icon: '🔒', label: 'Security', tip: 'Security audit' },
    { id: 'optimize', icon: '⚡', label: 'Optimize', tip: 'Optimize resources' },
    { id: 'troubleshoot', icon: '🩺', label: 'Diagnose', tip: 'Troubleshoot resource' },
    { id: 'diaglogs', icon: '📋', label: 'Log Diagnosis', tip: 'AI-diagnose container logs' },
    { id: 'chat', icon: '💬', label: 'Chat', tip: 'Ask anything about K8s' },
  ] as const;

  function setAction(action: typeof activeAction) {
    activeAction = action;
    aiResult = '';
    aiError = '';
    extractedYAML = '';
  }

  function needsYAML(action: string): boolean {
    return ['explain', 'validate', 'security', 'optimize'].includes(action);
  }

  function needsResource(action: string): boolean {
    return action === 'troubleshoot' || action === 'diaglogs';
  }

  async function runAction() {
    if (loading) return;

    if (needsYAML(activeAction) && !currentYAML.trim()) {
      aiError = 'No YAML available. Select a resource first to view its YAML.';
      return;
    }
    if (needsResource(activeAction) && !selectedResource) {
      aiError = 'No resource selected. Select a resource to diagnose.';
      return;
    }
    if (activeAction === 'generate' && !generatePrompt.trim()) {
      aiError = 'Enter a description of the resource to generate.';
      return;
    }

    loading = true;
    aiError = '';
    aiResult = '';
    extractedYAML = '';

    try {
      switch (activeAction) {
        case 'generate':
          aiResult = await K8sAIGenerate(generatePrompt);
          extractedYAML = aiResult;
          break;
        case 'explain':
          aiResult = await K8sAIExplain(currentYAML);
          break;
        case 'validate':
          aiResult = await K8sAIValidate(currentYAML);
          extractedYAML = extractYAMLBlock(aiResult);
          break;
        case 'security':
          aiResult = await K8sAISecurityScan(currentYAML);
          extractedYAML = extractYAMLBlock(aiResult);
          break;
        case 'optimize':
          aiResult = await K8sAIOptimize(currentYAML);
          extractedYAML = extractYAMLBlock(aiResult);
          break;
        case 'troubleshoot': {
          const kind = singularKind(activeKind);
          const ns = selectedResource?.namespace || selectedNamespace || 'default';
          const name = selectedResource?.name || '';
          aiResult = await K8sAITroubleshoot(kind, ns, name);
          extractedYAML = extractYAMLBlock(aiResult);
          break;
        }
        case 'diaglogs': {
          const ns = selectedResource?.namespace || selectedNamespace || 'default';
          const name = selectedResource?.name || '';
          const ctr = diagContainer || '__all__';
          const since = diagTimeRange || '';
          const sinceTime = '';
          const kw = diagKeyword.trim();
          const span = diagSpanID.trim();
          const trace = diagTraceID.trim();
          aiResult = await K8sAIDiagnoseLogs(ns, name, ctr, since, sinceTime, kw, span, trace);
          break;
        }
      }
    } catch (e: any) {
      aiError = e?.message || String(e);
    } finally {
      loading = false;
    }
  }

  async function sendChat() {
    if (!chatInput.trim() || loading) return;
    const userMsg = chatInput.trim();
    chatInput = '';
    chatMessages = [...chatMessages, { role: 'user', content: userMsg }];

    loading = true;
    aiError = '';
    try {
      const messagesForAPI = chatMessages.map(m => ({ role: m.role, content: m.content }));
      const reply = await K8sAIChat(JSON.stringify(messagesForAPI), currentYAML);
      chatMessages = [...chatMessages, { role: 'assistant', content: reply }];

      // Check if reply contains YAML
      const yaml = extractYAMLBlock(reply);
      if (yaml) extractedYAML = yaml;
    } catch (e: any) {
      aiError = e?.message || String(e);
      chatMessages = [...chatMessages, { role: 'assistant', content: '❌ Error: ' + (e?.message || String(e)) }];
    } finally {
      loading = false;
      // Auto-scroll chat
      setTimeout(() => {
        const el = document.querySelector('.ai-chat-messages');
        if (el) el.scrollTop = el.scrollHeight;
      }, 50);
    }
  }

  function handleChatKeydown(e: KeyboardEvent) {
    if (e.key === 'Enter' && !e.shiftKey) {
      e.preventDefault();
      sendChat();
    }
  }

  function applyToEditor() {
    if (extractedYAML) {
      dispatch('applyYAML', extractedYAML);
    }
  }

  function extractYAMLBlock(text: string): string {
    // Try to extract YAML after common headings
    const patterns = [
      /\*\*(?:Fixed|Hardened|Optimized|Corrected) YAML\*\*:?\s*\n([\s\S]*?)(?:\n\*\*|$)/i,
      /```ya?ml\n([\s\S]*?)```/i,
      /```\n([\s\S]*?)```/i,
    ];
    for (const pat of patterns) {
      const match = text.match(pat);
      if (match && match[1]?.trim()) {
        return match[1].trim();
      }
    }
    return '';
  }

  function singularKind(kind: string): string {
    const map: Record<string, string> = {
      pods: 'pod', deployments: 'deployment', services: 'service',
      configmaps: 'configmap', secrets: 'secret', events: 'event',
      nodes: 'node', statefulsets: 'statefulset', daemonsets: 'daemonset',
      replicasets: 'replicaset', jobs: 'job', cronjobs: 'cronjob',
      ingresses: 'ingress', networkpolicies: 'networkpolicy',
      endpoints: 'endpoints', serviceaccounts: 'serviceaccount',
      persistentvolumes: 'persistentvolume', persistentvolumeclaims: 'persistentvolumeclaim',
      storageclasses: 'storageclass',
    };
    return map[kind] || kind;
  }

  // Simple markdown-ish rendering
  function renderMarkdown(text: string): string {
    return text
      // Bold
      .replace(/\*\*(.+?)\*\*/g, '<strong>$1</strong>')
      // Inline code
      .replace(/`([^`]+)`/g, '<code>$1</code>')
      // Headings
      .replace(/^### (.+)$/gm, '<h4>$1</h4>')
      .replace(/^## (.+)$/gm, '<h3>$1</h3>')
      // Bullets
      .replace(/^- (.+)$/gm, '<li>$1</li>')
      // Numbered list
      .replace(/^\d+\. (.+)$/gm, '<li>$1</li>')
      // Paragraphs
      .replace(/\n\n/g, '</p><p>')
      // Line breaks
      .replace(/\n/g, '<br>');
  }

  function clearChat() {
    chatMessages = [];
    extractedYAML = '';
    aiError = '';
  }
</script>

<div class="ai-panel">
  {#if !aiAvailable}
    <div class="ai-unavailable">
      <div class="ai-unavail-icon">🤖</div>
      <div class="ai-unavail-title">AI Not Configured</div>
      <div class="ai-unavail-sub">Configure an LLM provider in Settings to enable AI-powered Kubernetes assistance.</div>
    </div>
  {:else}
    <!-- Action bar -->
    <div class="ai-actions">
      {#each actions as action}
        <button
          class="ai-action-btn"
          class:active={activeAction === action.id}
          on:click={() => setAction(action.id)}
          title={action.tip}
        >
          <span class="ai-act-icon">{action.icon}</span>
          <span class="ai-act-label">{action.label}</span>
        </button>
      {/each}
    </div>

    <!-- Content area -->
    <div class="ai-content">
      {#if activeAction === 'none'}
        <div class="ai-welcome">
          <div class="ai-welcome-icon">🤖</div>
          <div class="ai-welcome-title">K8s AI Assistant</div>
          <div class="ai-welcome-sub">Select an action above to get started</div>
          <div class="ai-capabilities">
            <div class="ai-cap">
              <span class="ai-cap-icon">🪄</span>
              <div>
                <strong>Generate</strong>
                <span>Create manifests from descriptions</span>
              </div>
            </div>
            <div class="ai-cap">
              <span class="ai-cap-icon">📖</span>
              <div>
                <strong>Explain</strong>
                <span>Understand what a manifest does</span>
              </div>
            </div>
            <div class="ai-cap">
              <span class="ai-cap-icon">✅</span>
              <div>
                <strong>Validate</strong>
                <span>Find issues and get fixes</span>
              </div>
            </div>
            <div class="ai-cap">
              <span class="ai-cap-icon">🔒</span>
              <div>
                <strong>Security</strong>
                <span>Audit for security best practices</span>
              </div>
            </div>
            <div class="ai-cap">
              <span class="ai-cap-icon">⚡</span>
              <div>
                <strong>Optimize</strong>
                <span>Right-size and improve resources</span>
              </div>
            </div>
            <div class="ai-cap">
              <span class="ai-cap-icon">🩺</span>
              <div>
                <strong>Diagnose</strong>
                <span>Auto-gather context and troubleshoot</span>
              </div>
            </div>
            <div class="ai-cap">
              <span class="ai-cap-icon">�</span>
              <div>
                <strong>Log Diagnosis</strong>
                <span>AI-analyze container logs for issues</span>
              </div>
            </div>
            <div class="ai-cap">
              <span class="ai-cap-icon">�💬</span>
              <div>
                <strong>Chat</strong>
                <span>Ask anything about Kubernetes</span>
              </div>
            </div>
          </div>
        </div>

      {:else if activeAction === 'generate'}
        <!-- Generate mode -->
        <div class="ai-generate">
          <div class="ai-section-header">
            <span class="ai-section-icon">🪄</span>
            <span>Describe what you want to create</span>
          </div>
          <textarea
            class="ai-gen-input"
            bind:value={generatePrompt}
            placeholder="e.g., An nginx deployment with 3 replicas, resource limits, and a ClusterIP service on port 80"
            rows="4"
          ></textarea>
          <button class="ai-run-btn" on:click={runAction} disabled={loading || !generatePrompt.trim()}>
            {#if loading}
              <span class="ai-spin">⟳</span> Generating...
            {:else}
              🪄 Generate YAML
            {/if}
          </button>
        </div>

        {#if aiResult}
          <div class="ai-result-section">
            <div class="ai-result-header">
              <span>Generated YAML</span>
              {#if extractedYAML}
                <button class="ai-apply-btn" on:click={applyToEditor}>📋 Apply to Editor</button>
              {/if}
            </div>
            <pre class="ai-yaml-result">{aiResult}</pre>
          </div>
        {/if}

      {:else if activeAction === 'chat'}
        <!-- Chat mode -->
        <div class="ai-chat">
          <div class="ai-chat-header">
            <div class="ai-section-header">
              <span class="ai-section-icon">💬</span>
              <span>K8s AI Chat</span>
            </div>
            {#if chatMessages.length > 0}
              <button class="ai-clear-btn" on:click={clearChat}>Clear</button>
            {/if}
          </div>
          <div class="ai-chat-messages">
            {#if chatMessages.length === 0}
              <div class="ai-chat-empty">
                <p>Ask anything about Kubernetes. The AI knows your current cluster context{#if currentYAML} and the resource you're viewing{/if}.</p>
                <div class="ai-chat-suggestions">
                  <button class="ai-suggest" on:click={() => { chatInput = 'How do I set up a rolling update strategy for zero-downtime?'; sendChat(); }}>Rolling updates for zero downtime</button>
                  <button class="ai-suggest" on:click={() => { chatInput = 'What are the best practices for Kubernetes resource limits?'; sendChat(); }}>Resource limits best practices</button>
                  <button class="ai-suggest" on:click={() => { chatInput = 'How do I debug a CrashLoopBackOff pod?'; sendChat(); }}>Debug CrashLoopBackOff</button>
                  <button class="ai-suggest" on:click={() => { chatInput = 'Explain Kubernetes network policies'; sendChat(); }}>Network policies explained</button>
                </div>
              </div>
            {:else}
              {#each chatMessages as msg}
                <div class="ai-chat-msg" class:ai-msg-user={msg.role === 'user'} class:ai-msg-assistant={msg.role === 'assistant'}>
                  <div class="ai-msg-avatar">{msg.role === 'user' ? '👤' : '🤖'}</div>
                  <div class="ai-msg-content">
                    {#if msg.role === 'assistant'}
                      {@html renderMarkdown(msg.content)}
                    {:else}
                      {msg.content}
                    {/if}
                  </div>
                </div>
              {/each}
              {#if loading}
                <div class="ai-chat-msg ai-msg-assistant">
                  <div class="ai-msg-avatar">🤖</div>
                  <div class="ai-msg-content ai-typing">
                    <span class="ai-typing-dot"></span>
                    <span class="ai-typing-dot"></span>
                    <span class="ai-typing-dot"></span>
                  </div>
                </div>
              {/if}
            {/if}
          </div>
          {#if extractedYAML && chatMessages.length > 0}
            <div class="ai-apply-bar">
              <button class="ai-apply-btn" on:click={applyToEditor}>📋 Apply Suggested YAML to Editor</button>
            </div>
          {/if}
          <div class="ai-chat-input-bar">
            <textarea
              class="ai-chat-input"
              bind:value={chatInput}
              on:keydown={handleChatKeydown}
              placeholder="Ask about Kubernetes..."
              rows="1"
              disabled={loading}
            ></textarea>
            <button class="ai-send-btn" on:click={sendChat} disabled={loading || !chatInput.trim()}>
              {#if loading}<span class="ai-spin">⟳</span>{:else}➤{/if}
            </button>
          </div>
        </div>

      {:else}
        <!-- One-click actions (explain, validate, security, optimize, troubleshoot) -->
        <div class="ai-oneclick">
          <div class="ai-section-header">
            <span class="ai-section-icon">{actions.find(a => a.id === activeAction)?.icon || '🤖'}</span>
            <span>{actions.find(a => a.id === activeAction)?.tip || ''}</span>
          </div>

          {#if needsYAML(activeAction) && !currentYAML.trim()}
            <div class="ai-needs-context">
              <div class="ai-needs-icon">📄</div>
              <p>Select a resource and view its YAML first, then come back here.</p>
            </div>
          {:else if needsResource(activeAction) && !selectedResource}
            <div class="ai-needs-context">
              <div class="ai-needs-icon">🎯</div>
              <p>Select a pod from the table to diagnose it.</p>
            </div>
          {:else if !aiResult && !loading}
            <div class="ai-ready">
              {#if activeAction === 'diaglogs'}
                <div class="ai-diag-filters">
                  <div class="ai-container-select">
                    <span class="ai-filter-label">Container:</span>
                    <select bind:value={diagContainer} class="ai-container-dropdown" aria-label="Container">
                      <option value="__all__">All Containers</option>
                      {#each containers as c}
                        <option value={c}>{c}</option>
                      {/each}
                    </select>
                  </div>
                  <div class="ai-container-select">
                    <span class="ai-filter-label">Time Range:</span>
                    <select bind:value={diagTimeRange} class="ai-container-dropdown" aria-label="Time range">
                      <option value="">All (last 200 lines)</option>
                      <option value="5m">Last 5 minutes</option>
                      <option value="15m">Last 15 minutes</option>
                      <option value="30m">Last 30 minutes</option>
                      <option value="1h">Last 1 hour</option>
                      <option value="4h">Last 4 hours</option>
                      <option value="24h">Last 24 hours</option>
                    </select>
                  </div>
                  <div class="ai-container-select">
                    <span class="ai-filter-label">Keyword:</span>
                    <input type="text" bind:value={diagKeyword} class="ai-filter-input" placeholder="e.g. timeout, error, OOM" aria-label="Keyword filter" />
                  </div>
                  <div class="ai-filter-row">
                    <div class="ai-container-select ai-filter-half">
                      <span class="ai-filter-label">Span ID:</span>
                      <input type="text" bind:value={diagSpanID} class="ai-filter-input" placeholder="span-id" aria-label="Span ID filter" />
                    </div>
                    <div class="ai-container-select ai-filter-half">
                      <span class="ai-filter-label">Trace ID:</span>
                      <input type="text" bind:value={diagTraceID} class="ai-filter-input" placeholder="trace-id" aria-label="Trace ID filter" />
                    </div>
                  </div>
                </div>
              {/if}
              <button class="ai-run-btn" on:click={runAction} disabled={loading}>
                {actions.find(a => a.id === activeAction)?.icon} Run {actions.find(a => a.id === activeAction)?.label}
                {#if activeAction === 'diaglogs'}
                  <span class="ai-run-sub">on {selectedResource?.name || 'pod'} — {diagContainer === '__all__' ? 'all containers' : diagContainer}</span>
                {:else if activeAction !== 'troubleshoot'}
                  <span class="ai-run-sub">on current YAML</span>
                {:else}
                  <span class="ai-run-sub">on {selectedResource?.name || 'resource'}</span>
                {/if}
              </button>
              {#if activeAction === 'troubleshoot' && selectedResource}
                <div class="ai-context-info">
                  Will gather: YAML + describe + events{#if activeKind === 'pods'} + logs{/if}
                </div>
              {/if}
              {#if activeAction === 'diaglogs' && selectedResource}
                <div class="ai-context-info">
                  Will fetch logs{#if diagTimeRange} (last {diagTimeRange}){/if}{#if diagKeyword || diagSpanID || diagTraceID} filtered by{#if diagKeyword} keyword "{diagKeyword}"{/if}{#if diagSpanID} spanID{/if}{#if diagTraceID} traceID{/if}{/if} + pod describe → AI analysis
                </div>
              {/if}
            </div>
          {/if}

          {#if loading}
            <div class="ai-loading">
              <div class="ai-loading-spinner">
                <span class="ai-spin-large">⟳</span>
              </div>
              <div class="ai-loading-text">
                {#if activeAction === 'troubleshoot'}
                  Gathering resource context & analyzing...
                {:else if activeAction === 'diaglogs'}
                  Fetching logs & analyzing with AI...
                {:else if activeAction === 'security'}
                  Running security audit...
                {:else if activeAction === 'validate'}
                  Validating manifest...
                {:else if activeAction === 'explain'}
                  Analyzing manifest...
                {:else}
                  Analyzing...
                {/if}
              </div>
            </div>
          {/if}

          {#if aiResult}
            <div class="ai-result-section">
              {#if extractedYAML}
                <div class="ai-apply-bar">
                  <button class="ai-apply-btn" on:click={applyToEditor}>📋 Apply Fixed YAML to Editor</button>
                </div>
              {/if}
              <div class="ai-result-body">
                {@html renderMarkdown(aiResult)}
              </div>
            </div>
          {/if}
        </div>
      {/if}

      {#if aiError}
        <div class="ai-error">
          <span class="ai-error-icon">⚠️</span> {aiError}
        </div>
      {/if}
    </div>
  {/if}
</div>

<style>
  .ai-panel {
    display: flex; flex-direction: column;
    background: #0a0f1e; color: #e2e8f0;
    flex: 1; min-height: 0; overflow: hidden;
    font-family: -apple-system, BlinkMacSystemFont, 'Segoe UI', system-ui, sans-serif;
  }

  /* Unavailable state */
  .ai-unavailable {
    flex: 1; display: flex; flex-direction: column; align-items: center;
    justify-content: center; padding: 32px; text-align: center; gap: 8px;
  }
  .ai-unavail-icon { font-size: 40px; margin-bottom: 4px; opacity: 0.5; }
  .ai-unavail-title { font-size: 15px; font-weight: 600; color: #94a3b8; }
  .ai-unavail-sub { font-size: 12px; color: #64748b; max-width: 250px; line-height: 1.5; }

  /* Action bar */
  .ai-actions {
    display: flex; flex-wrap: wrap; gap: 4px; padding: 8px 10px;
    border-bottom: 1px solid #1e293b; background: #0c1222;
    flex-shrink: 0;
  }
  .ai-action-btn {
    display: flex; align-items: center; gap: 4px;
    background: #111827; border: 1px solid #1e293b; border-radius: 6px;
    color: #94a3b8; font-size: 11px; padding: 5px 8px; cursor: pointer;
    transition: all 0.15s; white-space: nowrap;
  }
  .ai-action-btn:hover { background: #1e293b; color: #e2e8f0; border-color: #334155; }
  .ai-action-btn.active {
    background: #1e3a5f; color: #60a5fa; border-color: #3b82f6;
    box-shadow: 0 0 8px #3b82f611;
  }
  .ai-act-icon { font-size: 13px; }
  .ai-act-label { font-weight: 500; }

  /* Content */
  .ai-content { flex: 1; display: flex; flex-direction: column; overflow: hidden; min-height: 0; }

  /* Welcome */
  .ai-welcome {
    flex: 1; display: flex; flex-direction: column; align-items: center;
    padding: 24px 16px; overflow-y: auto;
  }
  .ai-welcome-icon { font-size: 36px; margin-bottom: 8px; }
  .ai-welcome-title { font-size: 16px; font-weight: 700; color: #f1f5f9; }
  .ai-welcome-sub { font-size: 12px; color: #64748b; margin-bottom: 20px; }
  .ai-capabilities { display: flex; flex-direction: column; gap: 10px; width: 100%; max-width: 320px; }
  .ai-cap {
    display: flex; gap: 10px; align-items: flex-start; padding: 8px 12px;
    background: #0c1222; border: 1px solid #1e293b; border-radius: 8px;
  }
  .ai-cap-icon { font-size: 18px; flex-shrink: 0; margin-top: 2px; }
  .ai-cap strong { display: block; font-size: 12px; color: #e2e8f0; margin-bottom: 1px; }
  .ai-cap span { font-size: 11px; color: #64748b; }

  /* Section headers */
  .ai-section-header {
    display: flex; align-items: center; gap: 8px;
    font-size: 13px; color: #e2e8f0; font-weight: 600;
    padding: 12px 14px; border-bottom: 1px solid #1e293b11;
    flex-shrink: 0;
  }
  .ai-section-icon { font-size: 16px; }

  /* One-click actions container – MUST be a flex column to pass height constraints to .ai-result-section */
  .ai-oneclick { flex: 1; display: flex; flex-direction: column; overflow: hidden; min-height: 0; }

  /* Generate */
  .ai-generate { padding: 0 14px 14px; flex-shrink: 0; }
  .ai-gen-input {
    width: 100%; box-sizing: border-box; background: #111827; border: 1px solid #334155;
    border-radius: 8px; color: #e2e8f0; padding: 10px 12px; font-size: 12px;
    font-family: inherit; resize: vertical; outline: none; line-height: 1.5;
    margin-top: 8px;
  }
  .ai-gen-input:focus { border-color: #3b82f6; }
  .ai-gen-input::placeholder { color: #475569; }

  /* Run button */
  .ai-run-btn {
    display: flex; align-items: center; gap: 6px; justify-content: center;
    background: linear-gradient(135deg, #2563eb, #7c3aed); border: none;
    border-radius: 8px; color: white; font-size: 13px; font-weight: 600;
    padding: 10px 20px; cursor: pointer; margin-top: 10px; width: 100%;
    transition: all 0.2s; position: relative; overflow: hidden;
  }
  .ai-run-btn:hover:not(:disabled) {
    box-shadow: 0 4px 20px rgba(37, 99, 235, 0.3);
    transform: translateY(-1px);
  }
  .ai-run-btn:disabled { opacity: 0.5; cursor: not-allowed; }
  .ai-run-sub { font-size: 10px; opacity: 0.7; font-weight: 400; }

  /* Loading */
  .ai-loading {
    flex: 1; display: flex; flex-direction: column; align-items: center;
    justify-content: center; gap: 12px; padding: 32px;
  }
  .ai-loading-spinner { animation: spin 1.5s linear infinite; }
  .ai-spin-large { font-size: 32px; color: #3b82f6; }
  .ai-loading-text { font-size: 13px; color: #94a3b8; }
  .ai-spin { display: inline-block; animation: spin 1s linear infinite; }
  @keyframes spin { from { transform: rotate(0); } to { transform: rotate(360deg); } }

  /* Results */
  .ai-result-section {
    flex: 1; display: flex; flex-direction: column; overflow: hidden; min-height: 0;
    border-top: 1px solid #1e293b;
  }
  .ai-result-header {
    display: flex; justify-content: space-between; align-items: center;
    padding: 8px 14px; border-bottom: 1px solid #1e293b; font-size: 12px;
    font-weight: 600; color: #94a3b8; background: #0c1222;
    flex-shrink: 0;
  }
  .ai-result-body {
    flex: 1; height: 0; min-height: 0; overflow-y: auto; padding: 14px; font-size: 12.5px;
    line-height: 1.7; color: #cbd5e1;
    /* Force visible scrollbar on Windows WebView2 (Chromium) via CSS Scrollbars API */
    scrollbar-color: #5b7094 #162032;
    scrollbar-width: auto;
  }
  .ai-result-body :global(h3) { font-size: 14px; color: #f1f5f9; margin: 14px 0 6px; font-weight: 700; }
  .ai-result-body :global(h4) { font-size: 13px; color: #e2e8f0; margin: 10px 0 4px; font-weight: 600; }
  .ai-result-body :global(strong) { color: #f1f5f9; }
  .ai-result-body :global(code) {
    background: #1e293b; padding: 1px 5px; border-radius: 3px;
    font-family: 'JetBrains Mono', 'Fira Code', monospace; font-size: 11px;
    color: #60a5fa;
  }
  .ai-result-body :global(li) {
    margin-left: 16px; padding: 1px 0; list-style-type: disc;
  }
  .ai-yaml-result {
    flex: 1; height: 0; min-height: 0; overflow: auto; margin: 0; padding: 12px;
    font-size: 12px; line-height: 1.6; color: #e2e8f0;
    font-family: 'JetBrains Mono', 'Fira Code', monospace;
    background: #080c18; white-space: pre-wrap;
    scrollbar-color: #5b7094 #162032;
    scrollbar-width: auto;
  }

  /* Apply button */
  .ai-apply-bar {
    padding: 8px 14px; border-bottom: 1px solid #1e293b; background: #0c1222;
    flex-shrink: 0;
  }
  .ai-apply-btn {
    background: #166534; color: #4ade80; border: 1px solid #22c55e33;
    border-radius: 6px; padding: 6px 14px; font-size: 12px; font-weight: 600;
    cursor: pointer; transition: all 0.15s;
  }
  .ai-apply-btn:hover { background: #15803d; box-shadow: 0 2px 10px rgba(34, 197, 94, 0.2); }

  /* Needs context */
  .ai-needs-context {
    flex: 1; display: flex; flex-direction: column; align-items: center;
    justify-content: center; padding: 32px; text-align: center;
  }
  .ai-needs-icon { font-size: 32px; margin-bottom: 8px; opacity: 0.5; }
  .ai-needs-context p { font-size: 13px; color: #64748b; max-width: 240px; line-height: 1.5; }

  /* Ready state */
  .ai-ready { padding: 20px 14px; display: flex; flex-direction: column; align-items: center; }
  .ai-context-info {
    font-size: 11px; color: #64748b; margin-top: 8px;
    background: #111827; padding: 6px 12px; border-radius: 6px; border: 1px solid #1e293b;
  }

  /* Error */
  .ai-error {
    padding: 10px 14px; background: #450a0a; color: #fca5a5; font-size: 12px;
    border-top: 1px solid #7f1d1d; display: flex; align-items: center; gap: 6px;
    flex-shrink: 0;
  }
  .ai-error-icon { font-size: 14px; }

  /* Chat */
  .ai-chat { flex: 1; display: flex; flex-direction: column; overflow: hidden; min-height: 0; }
  .ai-chat-header {
    display: flex; justify-content: space-between; align-items: center;
    padding-right: 10px;
  }
  .ai-clear-btn {
    background: #1e293b; border: 1px solid #334155; color: #94a3b8; border-radius: 5px;
    padding: 3px 10px; font-size: 10px; cursor: pointer;
  }
  .ai-clear-btn:hover { background: #334155; color: #e2e8f0; }

  .ai-chat-messages {
    flex: 1; height: 0; min-height: 0; overflow-y: auto; padding: 12px; display: flex;
    flex-direction: column; gap: 12px;
    scrollbar-color: #5b7094 #162032;
    scrollbar-width: auto;
  }
  .ai-chat-empty { padding: 12px 0; text-align: center; }
  .ai-chat-empty p { font-size: 12px; color: #64748b; margin: 0 0 14px; }
  .ai-chat-suggestions { display: flex; flex-direction: column; gap: 6px; }
  .ai-suggest {
    background: #111827; border: 1px solid #1e293b; border-radius: 8px;
    color: #94a3b8; font-size: 12px; padding: 8px 12px; cursor: pointer;
    text-align: left; transition: all 0.15s;
  }
  .ai-suggest:hover { background: #1e293b; color: #e2e8f0; border-color: #334155; }

  .ai-chat-msg { display: flex; gap: 8px; }
  .ai-msg-user { flex-direction: row-reverse; }
  .ai-msg-avatar { font-size: 16px; flex-shrink: 0; margin-top: 2px; }
  .ai-msg-content {
    padding: 8px 12px; border-radius: 10px; font-size: 12.5px;
    line-height: 1.6; max-width: 85%;
  }
  .ai-msg-user .ai-msg-content {
    background: #1e3a5f; color: #e2e8f0; border-bottom-right-radius: 2px;
  }
  .ai-msg-assistant .ai-msg-content {
    background: #111827; color: #cbd5e1; border: 1px solid #1e293b;
    border-bottom-left-radius: 2px;
  }
  .ai-msg-content :global(strong) { color: #f1f5f9; }
  .ai-msg-content :global(code) {
    background: #0a0f1e; padding: 1px 4px; border-radius: 3px;
    font-family: 'JetBrains Mono', monospace; font-size: 11px; color: #60a5fa;
  }
  .ai-msg-content :global(li) { margin-left: 14px; list-style-type: disc; padding: 1px 0; }

  /* Typing indicator */
  .ai-typing { display: flex; gap: 4px; align-items: center; padding: 12px 16px !important; }
  .ai-typing-dot {
    width: 6px; height: 6px; border-radius: 50%; background: #64748b;
    animation: typingBounce 1.2s ease-in-out infinite;
  }
  .ai-typing-dot:nth-child(2) { animation-delay: 0.2s; }
  .ai-typing-dot:nth-child(3) { animation-delay: 0.4s; }
  @keyframes typingBounce {
    0%, 60%, 100% { transform: translateY(0); opacity: 0.4; }
    30% { transform: translateY(-6px); opacity: 1; }
  }

  /* Chat input */
  .ai-chat-input-bar {
    display: flex; gap: 6px; padding: 8px 12px;
    border-top: 1px solid #1e293b; background: #0c1222; align-items: flex-end;
    flex-shrink: 0;
  }
  .ai-chat-input {
    flex: 1; background: #111827; border: 1px solid #334155; border-radius: 8px;
    color: #e2e8f0; padding: 8px 12px; font-size: 12px; font-family: inherit;
    resize: none; outline: none; line-height: 1.4; min-height: 18px; max-height: 80px;
  }
  .ai-chat-input:focus { border-color: #3b82f6; }
  .ai-chat-input::placeholder { color: #475569; }
  .ai-send-btn {
    background: #2563eb; border: none; border-radius: 8px; color: white;
    width: 36px; height: 36px; font-size: 16px; cursor: pointer;
    display: flex; align-items: center; justify-content: center;
    transition: all 0.15s; flex-shrink: 0;
  }
  .ai-send-btn:hover:not(:disabled) { background: #1d4ed8; }
  .ai-send-btn:disabled { opacity: 0.4; cursor: not-allowed; }

  /* Container / filter selectors */
  .ai-container-select {
    display: flex; align-items: center; gap: 8px;
    margin-bottom: 10px; padding: 8px 10px;
    background: #0f172a; border: 1px solid #1e293b; border-radius: 8px;
  }
  .ai-filter-label {
    font-size: 12px; color: #94a3b8; white-space: nowrap; font-weight: 600;
    min-width: 70px;
  }
  .ai-container-dropdown {
    flex: 1; background: #1e293b; border: 1px solid #334155;
    border-radius: 6px; color: #e2e8f0; font-size: 12px;
    padding: 5px 8px; cursor: pointer; outline: none;
  }
  .ai-container-dropdown:hover { border-color: #3b82f6; }
  .ai-container-dropdown:focus { border-color: #3b82f6; box-shadow: 0 0 0 2px rgba(59, 130, 246, 0.15); }
  .ai-filter-input {
    flex: 1; background: #1e293b; border: 1px solid #334155;
    border-radius: 6px; color: #e2e8f0; font-size: 12px;
    padding: 5px 8px; outline: none;
  }
  .ai-filter-input::placeholder { color: #475569; }
  .ai-filter-input:hover { border-color: #3b82f6; }
  .ai-filter-input:focus { border-color: #3b82f6; box-shadow: 0 0 0 2px rgba(59, 130, 246, 0.15); }
  .ai-filter-row {
    display: flex; gap: 8px;
  }
  .ai-filter-half {
    flex: 1;
  }
  .ai-diag-filters {
    margin-bottom: 6px;
  }

  /* Scrollbar */
  .ai-panel ::-webkit-scrollbar { width: 12px; height: 12px; background: #0a0f1e; }
  .ai-panel ::-webkit-scrollbar-track { background: #111827; border-radius: 6px; border: 1px solid #1e293b; }
  .ai-panel ::-webkit-scrollbar-thumb { background: linear-gradient(180deg, #5b7094, #3e5577); border-radius: 6px; border: 2px solid #111827; min-height: 40px; }
  .ai-panel ::-webkit-scrollbar-thumb:hover { background: linear-gradient(180deg, #7d9dc0, #5b7094); }
</style>
