<script lang="ts">
  import { onMount, onDestroy, tick } from 'svelte';
  import {
    ChatCreateSession,
    ChatListSessions,
    ChatGetSession,
    ChatDeleteSession,
    ChatRenameSession,
    ChatUpdateSkills,
    ChatSendMessage,
    ChatSendUnified,
    ChatRoutePrompt,
    ChatGetSkills,
    ChatPickAttachment,
    ChatReadAttachment,
    ChatSaveFileBlob,
    ChatGetResourceSummary,
    ChatInvalidateCache,
    ChatCancelSend,
    ChatSetContext,
    ChatGetContext,
    ChatGetTokenUsage,
    LLMGetProfiles,
    LLMTestProfile,
    GetK8sNamespaces,
    GetK8sClusters,
    GetK8sNamespacesForCluster,
    GetK8sContexts,
    MediaTranscribeAudio,
    MediaTextToSpeech,
    MediaStartRecording,
    MediaStopRecording,
    MediaRecordingAvailable,
  } from '../../wailsjs/go/main/App';
  import { EventsOn, EventsOff } from '../../wailsjs/runtime/runtime';
  import type { chat } from '../../wailsjs/go/models';

  // --- State ---
  let sessions: chat.Session[] = [];
  let filteredSessions: chat.Session[] = [];
  let activeSessionId = '';
  let activeSession: chat.Session | null = null;
  let allSkills: { id: string; label: string; description: string }[] = [];
  let selectedSkills: Set<string> = new Set();
  let mode: 'ask' | 'plan' | 'act' = 'ask';
  let agentSteps: { index: number; thought: string; action: string; action_input: string; observation: string; is_final: boolean }[] = [];
  let input = '';
  let sending = false;
  let error = '';
  let renamingId = '';
  let renameValue = '';
  let messagesEl: HTMLElement;
  let textareaEl: HTMLTextAreaElement;
  let pendingAttachments: chat.Attachment[] = [];
  let attachmentPreviews: Record<string, string> = {}; // id -> data URL
  let dragOver = false; // drag-and-drop visual feedback
  let thinkingStep = ''; // live progress from backend
  let models: { id: string; name: string }[] = [];
  let selectedModel = '';
  let llmProfiles: { name: string; provider: string; model: string; base_url?: string }[] = [];
  let selectedProviderName = ''; // '' = use default config
  // Cache of fetched model lists per profile name, populated on-demand when user switches profile
  let profileModels: Record<string, { id: string; name: string }[]> = {};
  let modelsLoading = false; // true while fetching models for the selected profile
  let sessionFilter = '';
  let streamingContent = ''; // live streaming content from backend
  let resourceSummary: Record<string, any> = {};
  let copiedMsgId = ''; // flash "Copied!" state
  let showMetaId = ''; // toggle metadata display
  let sessionTokens = 0; // cumulative token count for active session

  // --- Response timer state ---
  let sendStartTime = 0; // performance.now() when send() started
  let elapsedSeconds = 0; // live elapsed seconds while sending
  let lastResponseTime = 0; // total seconds for the last completed response
  let elapsedTimer: ReturnType<typeof setInterval> | null = null;

  // --- Media state ---
  // Speech-to-Text (mic recording)
  let isRecording = false;
  let mediaRecorder: MediaRecorder | null = null;
  let recordedChunks: Blob[] = [];
  let micError = '';
  let micAvailable = true; // set to false when ffmpeg not found (native) and no browser mediaDevices
  // Text-to-Speech (playing audio)
  let ttsAudio: HTMLAudioElement | null = null;
  let ttsPlayingMsgId = '';
  // Speech model/voice overrides (auto-detected from active LLM profile)
  let sttModel = ''; // whisper model for transcription
  let ttsModel = ''; // TTS model override
  let ttsVoice = 'alloy'; // TTS voice: alloy/echo/fable/onyx/nova/shimmer

  // --- Router Agent state ---
  type IntentType = 'text' | 'image' | 'video' | 'audio' | 'docx' | 'pptx';
  let detectedIntent: IntentType = 'text';
  let intentConfidence = 0;
  let intentModels: { id: string; name: string; provider: string; capabilities: string[] }[] = [];
  let intentAvailable = true;
  let intentDefaults: Record<string, string> = {};
  let intentOverride: IntentType | '' = ''; // user can override the detected intent
  let showMediaOpts = false; // toggles the media options form
  let routeDebounceTimer: ReturnType<typeof setTimeout> | null = null;
  // Media generation options (shared across intents)
  let imgModel = '';
  let imgSize = '1024x1024';
  let imgQuality = 'standard';
  let imgStyle = 'vivid';
  let vidModel = '';
  let vidDuration = '5';
  let vidAspect = '16:9';
  let audModel = '';
  let audVoice = 'alloy';
  let audSpeed = '1';
  let audFormat = 'mp3';

  // Context bar state
  let chatContext: Record<string, string> = {};
  let k8sClusters: string[] = [];
  let k8sNamespaces: string[] = [];
  let dbConnections: { name: string; driver: string; host: string; database: string }[] = [];
  let githubInstances: { name: string; repo: string }[] = [];
  let jiraInstances: { name: string }[] = [];
  let confluenceInstances: { name: string }[] = [];

  // Skill icon map
  const skillIcons: Record<string, string> = {
    kubernetes: '⎈', database: '⛁', github: '', jira: '◐',
    confluence: '◉', api: '⌘', security: '⛨', metrics: '◎', general: '◆',
  };

  // --- Lifecycle ---
  onMount(async () => {
    // 1. Register event listeners immediately — zero cost, no waiting
    EventsOn('chat:thinking', (data: any) => {
      thinkingStep = data?.step || '';
    });
    EventsOn('chat:stream', (data: any) => {
      if (data?.session_id === activeSessionId || !activeSessionId) {
        streamingContent += data?.content || '';
        scrollToBottom();
      }
    });
    EventsOn('chat:stream:done', () => {
      streamingContent = '';
    });
    EventsOn('chat:agent:step', (data: any) => {
      if (data?.session_id === activeSessionId || !activeSessionId) {
        agentSteps = [...agentSteps, data.step];
        scrollToBottom();
      }
    });
    window.addEventListener('keydown', handleGlobalKeydown);

    // 2. Load sessions immediately — this is what the user sees first
    await loadSessions();

    // 3. Check mic availability (no browser mediaDevices in WKWebView — needs ffmpeg)
    if (!navigator.mediaDevices || !navigator.mediaDevices.getUserMedia) {
      try {
        micAvailable = await MediaRecordingAvailable();
      } catch {
        micAvailable = false;
      }
    }

    // 4. Load all metadata in the background — toolbar populates as data arrives
    loadMetadata();
  });

  async function loadMetadata() {
    const [skillsRaw, resSummary, profilesRaw] = await Promise.all([
      ChatGetSkills().catch(() => null),
      ChatGetResourceSummary().catch(() => null),
      LLMGetProfiles().catch(() => null),
    ]);
    // No standalone model list — models are enumerated per-profile via LLMTestProfile
    models = [];
    selectedModel = '';
    resourceSummary = resSummary || {};
    const rawSkills = (skillsRaw || []).map((s: any) => ({
      id: s.id || '',
      label: s.label || s.id || '',
      description: s.description || '',
    }));
    const seenSk = new Set<string>();
    allSkills = rawSkills.filter(s => { if (!s.id || seenSk.has(s.id)) return false; seenSk.add(s.id); return true; });
    llmProfiles = (profilesRaw || []).map((p: any) => ({ name: p.name || '', provider: p.provider || '', model: p.model || '', base_url: p.base_url || '' }));
    // Context bar depends on resource data — load after metadata resolves
    loadContextBar();
  }

  // Reactive: refresh model list whenever the active provider profile changes
  $: onProviderChange(selectedProviderName);

  function onProviderChange(profileName: string) {
    if (!profileName) {
      // Back to Default — restore the main model list and reset selection to first
      if (models.length > 0) selectedModel = models[0].id;
      return;
    }
    const profile = llmProfiles.find(p => p.name === profileName);
    if (!profile) return;

    // If we already have a real cached list (>1 model) use it immediately
    if (profileModels[profileName]?.length > 1) {
      selectedModel = profileModels[profileName][0].id;
      return;
    }

    // Set the profile's configured model right away so the dropdown isn't blank
    if (profile.model) selectedModel = profile.model;

    // Then fetch the full model list in the background
    fetchProfileModels(profileName, profile);  }

  async function fetchProfileModels(profileName: string, profile: { provider: string; model: string; base_url?: string }) {
    modelsLoading = true;
    try {
      const result = await LLMTestProfile({
        profile_name: profileName,
        provider: profile.provider,
        model: profile.model,
        base_url: profile.base_url || '',
        api_key: '', // key is already in vault — backend resolves it via profile_name
      });
      const fetched: { id: string; name: string }[] = (result?.models || []).map((m: any) => ({ id: m.id || '', name: m.name || m.id || '' }));
      // Deduplicate by id — some providers (LiteLLM/CDOLab) return the same model multiple times
      const seen = new Set<string>();
      const dedupedFetched = fetched.filter(m => { if (seen.has(m.id)) return false; seen.add(m.id); return true; });
      if (dedupedFetched.length > 0) {
        profileModels = { ...profileModels, [profileName]: dedupedFetched };
        // Only update selectedModel if we're still on this profile
        if (selectedProviderName === profileName) {
          selectedModel = dedupedFetched[0].id;
        }
      } else if (profile.model) {
        // Provider didn't return a list — synthesize a single entry from the stored model
        profileModels = { ...profileModels, [profileName]: [{ id: profile.model, name: profile.model }] };
      }
    } catch {
      // silently keep whatever model was already set
    }
    modelsLoading = false;
  }

  onDestroy(() => {
    EventsOff('chat:thinking');
    EventsOff('chat:stream');
    EventsOff('chat:stream:done');
    EventsOff('chat:agent:step');
    window.removeEventListener('keydown', handleGlobalKeydown);
    ttsAudio?.pause();
    if (elapsedTimer) { clearInterval(elapsedTimer); elapsedTimer = null; }
  });

  // Auto-detect STT/TTS models from the active profile's model list
  $: detectSpeechModels(selectedProviderName, profileModels, models);
  function detectSpeechModels(
    provName: string,
    profMods: Record<string, { id: string; name: string }[]>,
    allMods: { id: string; name: string }[]
  ) {
    const src = provName && profMods[provName] ? profMods[provName] : allMods;
    const sttM = src.find(m => /whisper|transcri/i.test(m.id));
    if (sttM) sttModel = sttM.id;
    const ttsM = src.find(m => /\btts\b|speech/i.test(m.id));
    if (ttsM) { ttsModel = ttsM.id; audModel = ttsM.id; }
  }

  // --- Media: Speech-to-Text (microphone) ---
  // nativeRecording = true when using Go/ffmpeg fallback (WKWebView has no mediaDevices)
  let nativeRecording = false;

  async function startRecording() {
    micError = '';
    // Not available at all (no ffmpeg on desktop, no mediaDevices in browser)
    if (!micAvailable) {
      micError = 'Microphone unavailable — install ffmpeg to enable recording: brew install ffmpeg';
      return;
    }
    // Check if browser MediaDevices API is available (not available in Wails WKWebView)
    if (navigator.mediaDevices && navigator.mediaDevices.getUserMedia) {
      // Browser / server mode — use WebRTC MediaRecorder
      try {
        const stream = await navigator.mediaDevices.getUserMedia({ audio: true });
        const mimeType = MediaRecorder.isTypeSupported('audio/webm') ? 'audio/webm' : 'audio/ogg';
        mediaRecorder = new MediaRecorder(stream, { mimeType });
        recordedChunks = [];
        mediaRecorder.ondataavailable = (e) => {
          if (e.data.size > 0) recordedChunks.push(e.data);
        };
        mediaRecorder.onstop = async () => {
          stream.getTracks().forEach(t => t.stop());
          const blob = new Blob(recordedChunks, { type: mimeType });
          const ext = mimeType.includes('webm') ? 'webm' : 'ogg';
          const fileName = `recording.${ext}`;
          const reader = new FileReader();
          reader.onload = async () => {
            const dataUrl = reader.result as string;
            const b64 = dataUrl.split(',')[1];
            if (!b64) { micError = 'Audio encoding failed'; return; }
            try {
              const text = await MediaTranscribeAudio(b64, fileName, { model: sttModel, profile_name: selectedProviderName || '' });
              if (text) {
                input = (input ? input + ' ' : '') + text;
                await tick();
                autoGrow();
                textareaEl?.focus();
              }
            } catch (e: any) {
              micError = 'Transcription failed: ' + String(e);
            }
          };
          reader.readAsDataURL(blob);
        };
        mediaRecorder.start();
        isRecording = true;
      } catch (e: any) {
        micError = 'Mic access denied: ' + String(e);
      }
    } else {
      // Desktop / WKWebView mode — use native Go ffmpeg recording
      nativeRecording = true;
      try {
        await MediaStartRecording();
        isRecording = true;
      } catch (e: any) {
        nativeRecording = false;
        micError = String(e);
      }
    }
  }

  async function stopRecording() {
    if (nativeRecording && isRecording) {
      isRecording = false;
      nativeRecording = false;
      try {
        const b64 = await MediaStopRecording();
        if (b64) {
          const text = await MediaTranscribeAudio(b64, 'recording.wav', { model: sttModel, profile_name: selectedProviderName || '' });
          if (text) {
            input = (input ? input + ' ' : '') + text;
            await tick();
            autoGrow();
            textareaEl?.focus();
          }
        }
      } catch (e: any) {
        micError = 'Recording failed: ' + String(e);
      }
    } else if (mediaRecorder && isRecording) {
      mediaRecorder.stop();
      isRecording = false;
    }
  }

  function toggleMic() {
    if (isRecording) {
      stopRecording();
    } else {
      startRecording();
    }
  }

  // --- Media: Text-to-Speech ---
  async function speakMessage(msgId: string, text: string) {
    // Stop currently playing audio
    if (ttsAudio) {
      ttsAudio.pause();
      ttsAudio = null;
      if (ttsPlayingMsgId === msgId) {
        ttsPlayingMsgId = '';
        return; // toggle off
      }
    }
    ttsPlayingMsgId = msgId;
    try {
      const result = await MediaTextToSpeech(text, { voice: ttsVoice, model: ttsModel, profile_name: selectedProviderName || '' });
      if (!result?.audio_base64) return;
      const audio = new Audio(`data:${result.mime_type};base64,${result.audio_base64}`);
      ttsAudio = audio;
      audio.onended = () => { ttsPlayingMsgId = ''; ttsAudio = null; };
      audio.play();
    } catch (e: any) {
      error = 'TTS failed: ' + String(e);
      ttsPlayingMsgId = '';
    }
  }

  // --- Router Agent: intent detection ---
  function routePromptDebounced() {
    if (routeDebounceTimer) clearTimeout(routeDebounceTimer);
    const text = input.trim();
    // Reset override when user types new content (fresh detection)
    if (intentOverride) intentOverride = '';
    if (!text || text.length < 5) {
      detectedIntent = 'text';
      intentConfidence = 0;
      intentModels = [];
      intentAvailable = true;
      intentDefaults = {};
      showMediaOpts = false;
      return;
    }
    routeDebounceTimer = setTimeout(async () => {
      try {
        const result = await ChatRoutePrompt(text, selectedProviderName);
        detectedIntent = (result?.intent || 'text') as IntentType;
        intentConfidence = result?.confidence || 0;
        intentModels = result?.models || [];
        intentAvailable = result?.available ?? true;
        intentDefaults = result?.defaults || {};
        // Auto-apply defaults for media intents
        if (detectedIntent !== 'text') {
          applyIntentDefaults(detectedIntent, intentDefaults);
          // Auto-select first available model for this intent
          if (intentModels.length > 0) {
            if (detectedIntent === 'image') imgModel = intentModels[0].id;
            else if (detectedIntent === 'video') vidModel = intentModels[0].id;
            else if (detectedIntent === 'audio') audModel = intentModels[0].id;
          }
        }
      } catch {
        detectedIntent = 'text';
      }
    }, 300);
  }

  // Effective intent: auto-detected by router (dismiss overrides to 'text')
  $: effectiveIntent = (intentOverride || detectedIntent) as IntentType;
  $: isMediaIntent = effectiveIntent !== 'text';

  function applyIntentDefaults(intent: IntentType, defaults: Record<string, string>) {
    if (intent === 'image') {
      if (defaults.size) imgSize = defaults.size;
      if (defaults.quality) imgQuality = defaults.quality;
      if (defaults.style) imgStyle = defaults.style;
    } else if (intent === 'video') {
      if (defaults.duration) vidDuration = defaults.duration;
      if (defaults.aspect_ratio) vidAspect = defaults.aspect_ratio;
    } else if (intent === 'audio') {
      if (defaults.voice) audVoice = defaults.voice;
      if (defaults.speed) audSpeed = defaults.speed;
      if (defaults.format) audFormat = defaults.format;
    }
  }

  // Build media options map for the current intent
  function buildMediaOpts(): Record<string, any> {
    const intent = effectiveIntent;
    if (intent === 'image') {
      return { size: imgSize, quality: imgQuality, style: imgStyle, n: 1, model: imgModel || selectedModel };
    } else if (intent === 'video') {
      return { duration: vidDuration, aspect_ratio: vidAspect, model: vidModel || selectedModel };
    } else if (intent === 'audio') {
      return { voice: audVoice, speed: parseFloat(audSpeed), format: audFormat, model: audModel || selectedModel };
    }
    return {};
  }

  // Reactive: trigger routing when input changes
  $: routeOnInput(input);
  function routeOnInput(_input: string) {
    routePromptDebounced();
  }

  function handleGlobalKeydown(e: KeyboardEvent) {
    if ((e.metaKey || e.ctrlKey) && e.key === 'n') {
      e.preventDefault();
      newSession();
    }
  }

  // --- Session Management ---
  async function loadSessions() {
    try {
      sessions = (await ChatListSessions()) || [];
    } catch { sessions = []; }
  }

  async function newSession() {
    error = '';
    try {
      const skillIds = selectedSkills.size > 0
        ? Array.from(selectedSkills)
        : allSkills.map(s => s.id);
      const sess = await ChatCreateSession(skillIds);
      await loadSessions();
      await selectSession(sess.id);
    } catch (e: any) { error = String(e); }
  }

  async function selectSession(id: string) {
    error = '';
    if (activeSessionId === id && activeSession) return;
    try {
      activeSession = await ChatGetSession(id);
      activeSessionId = id;
      selectedSkills = new Set(activeSession.active_skills || []);
      streamingContent = '';
      sessionTokens = activeSession.token_usage?.total_tokens || 0;
      await loadContextBar();
      await scrollToBottom();
    } catch (e: any) { error = String(e); }
  }

  async function deleteSession(id: string) {
    error = '';
    try {
      await ChatDeleteSession(id);
      if (activeSessionId === id) {
        activeSession = null;
        activeSessionId = '';
      }
      await loadSessions();
    } catch (e: any) { error = String(e); }
  }

  function startRename(id: string, title: string) {
    renamingId = id;
    renameValue = title;
  }

  async function confirmRename() {
    if (!renamingId || !renameValue.trim()) { renamingId = ''; return; }
    try {
      await ChatRenameSession(renamingId, renameValue.trim());
      if (activeSessionId === renamingId && activeSession) {
        activeSession.title = renameValue.trim();
      }
      await loadSessions();
    } catch (e: any) { error = String(e); }
    renamingId = '';
  }

  // --- Skills ---
  function toggleSkill(skillId: string) {
    if (selectedSkills.has(skillId)) {
      selectedSkills.delete(skillId);
    } else {
      selectedSkills.add(skillId);
    }
    selectedSkills = selectedSkills;
    if (activeSessionId) {
      ChatUpdateSkills(activeSessionId, Array.from(selectedSkills)).catch(() => {});
    }
    loadContextBar();
  }

  // --- Context Bar ---
  async function loadContextBar() {
    // Load saved session context
    if (activeSessionId) {
      try {
        chatContext = (await ChatGetContext(activeSessionId)) || {};
      } catch { chatContext = {}; }
    } else {
      chatContext = {};
    }
    // Load available K8s clusters and namespaces in parallel
    if (selectedSkills.has('kubernetes')) {
      const selCluster = chatContext['k8s_cluster'] || '';
      const [clusters, namespaces] = await Promise.all([
        GetK8sContexts().catch(() => []),
        selCluster
          ? GetK8sNamespacesForCluster(selCluster).catch(() => [])
          : GetK8sNamespaces().catch(() => []),
      ]);
      k8sClusters = clusters || [];
      k8sNamespaces = namespaces || [];
    }
    // Load available DB connections from resource summary
    if (selectedSkills.has('database') && resourceSummary.database?.connection_list) {
      dbConnections = resourceSummary.database.connection_list;
    } else if (selectedSkills.has('database')) {
      try {
        const res = (await ChatGetResourceSummary()) || {};
        if (res.database?.connection_list) {
          dbConnections = res.database.connection_list;
        }
      } catch { dbConnections = []; }
    }
    // Load GitHub instances
    if (selectedSkills.has('github')) {
      const ghInst = resourceSummary.github?.instances;
      if (ghInst && ghInst.length > 0) {
        githubInstances = ghInst.map((i: any) => ({ name: i.name, repo: i.repo || '' }));
      } else {
        githubInstances = [];
      }
    }
    // Load Jira instances
    if (selectedSkills.has('jira')) {
      const jiInst = resourceSummary.jira?.instances;
      if (jiInst && jiInst.length > 0) {
        jiraInstances = jiInst.map((i: any) => ({ name: i.name }));
      } else {
        jiraInstances = [];
      }
    }
    // Load Confluence instances
    if (selectedSkills.has('confluence')) {
      const cfInst = resourceSummary.confluence?.instances;
      if (cfInst && cfInst.length > 0) {
        confluenceInstances = cfInst.map((i: any) => ({ name: i.name }));
      } else {
        confluenceInstances = [];
      }
    }
  }

  async function setContext(key: string, value: string) {
    chatContext = { ...chatContext, [key]: value };
    if (activeSessionId) {
      try {
        await ChatSetContext(activeSessionId, { [key]: value });
      } catch (e: any) { error = String(e); }
    }
  }

  $: showContextBar =
    (selectedSkills.has('kubernetes') && (k8sNamespaces.length > 0 || k8sClusters.length > 0)) ||
    (selectedSkills.has('database') && dbConnections.length > 1) ||
    (selectedSkills.has('github') && githubInstances.length > 1) ||
    (selectedSkills.has('jira') && jiraInstances.length > 1) ||
    (selectedSkills.has('confluence') && confluenceInstances.length > 1);

  // --- Messaging ---
  async function send() {
    if (!input.trim() || sending) return;
    error = '';

    // Auto-create session if none active
    if (!activeSessionId) {
      try {
        const skillIds = selectedSkills.size > 0
          ? Array.from(selectedSkills)
          : allSkills.map(s => s.id);
        const sess = await ChatCreateSession(skillIds);
        activeSessionId = sess.id;
        activeSession = sess;
        await loadSessions();
      } catch (e: any) { error = String(e); return; }
    }

    const msg = input.trim();
    const currentIntent = effectiveIntent;
    const currentMediaOpts = isMediaIntent ? buildMediaOpts() : {};
    input = '';
    sending = true;
    streamingContent = '';
    agentSteps = [];
    // Start response timer
    sendStartTime = performance.now();
    elapsedSeconds = 0;
    elapsedTimer = setInterval(() => {
      elapsedSeconds = Math.round((performance.now() - sendStartTime) / 1000);
    }, 1000);
    // Reset router state
    detectedIntent = 'text';
    intentOverride = '';
    intentConfidence = 0;
    showMediaOpts = false;
    resetTextareaHeight();

    // Optimistically add user message to display
    if (activeSession) {
      activeSession.messages = [
        ...(activeSession.messages || []),
        { id: 'pending-user-' + Date.now(), role: 'user', content: msg, mode: mode, attachments: [...pendingAttachments], timestamp: new Date().toISOString(), metadata: currentIntent !== 'text' ? { intent: currentIntent } : undefined } as any,
      ];
    }
    const atts = [...pendingAttachments];
    pendingAttachments = [];
    attachmentPreviews = {};
    await scrollToBottom();

    try {
      // Use ChatSendUnified which handles both text and media intents
      const intentStr = currentIntent !== 'text' ? currentIntent : '';
      await ChatSendUnified(activeSessionId, msg, mode, selectedModel, selectedProviderName, atts, intentStr, currentMediaOpts);
      // Reload the full session to get all messages (including plan steps)
      activeSession = await ChatGetSession(activeSessionId);
      sessionTokens = activeSession.token_usage?.total_tokens || 0;
      await loadSessions();
      await scrollToBottom();
    } catch (e: any) {
      error = String(e);
    } finally {
      // Stop timer and record total response time
      if (elapsedTimer) { clearInterval(elapsedTimer); elapsedTimer = null; }
      lastResponseTime = Math.round((performance.now() - sendStartTime) / 100) / 10; // 1 decimal
      sending = false;
      thinkingStep = '';
      streamingContent = '';
    }
  }

  // Stop / cancel the active chat send
  async function stopSend() {
    try {
      await ChatCancelSend();
    } catch { /* ignore */ }
  }

  async function retryLast() {
    if (sending || !activeSession) return;
    const msgs = activeSession.messages || [];
    // Find last user message
    for (let i = msgs.length - 1; i >= 0; i--) {
      if (msgs[i].role === 'user') {
        input = msgs[i].content || '';
        await tick();
        autoGrow();
        break;
      }
    }
  }

  function handleKeydown(e: KeyboardEvent) {
    if (e.key === 'Enter' && !e.shiftKey) {
      e.preventDefault();
      send();
    }
  }

  // --- Auto-grow textarea ---
  function autoGrow() {
    if (!textareaEl) return;
    textareaEl.style.height = 'auto';
    textareaEl.style.height = Math.min(textareaEl.scrollHeight, 200) + 'px';
  }

  function resetTextareaHeight() {
    if (textareaEl) textareaEl.style.height = 'auto';
  }

  // --- Copy to clipboard ---
  async function copyMessage(msgId: string, content: string) {
    try {
      await navigator.clipboard.writeText(content);
      copiedMsgId = msgId;
      setTimeout(() => { copiedMsgId = ''; }, 1500);
    } catch { /* clipboard might not be available */ }
  }

  async function copyCodeBlock(text: string, btn: HTMLButtonElement) {
    try {
      await navigator.clipboard.writeText(text);
      btn.textContent = 'Copied!';
      setTimeout(() => { btn.textContent = 'Copy'; }, 1500);
    } catch { /* clipboard might not be available */ }
  }

  // --- Quick Starter ---
  function useStarter(query: string) {
    input = query;
    tick().then(() => {
      autoGrow();
      textareaEl?.focus();
    });
  }

  // --- Attachments ---
  async function pickAttachment() {
    try {
      const att = await ChatPickAttachment();
      if (!att || !att.id) return;
      pendingAttachments = [...pendingAttachments, att];
      if (att.mime_type?.startsWith('image/')) {
        try {
          const b64 = await ChatReadAttachment(att.path);
          if (b64) {
            attachmentPreviews = { ...attachmentPreviews, [att.id]: `data:${att.mime_type};base64,${b64}` };
          }
        } catch { /* preview not critical */ }
      }
    } catch (e: any) { error = String(e); }
  }

  function removeAttachment(id: string) {
    pendingAttachments = pendingAttachments.filter(a => a.id !== id);
    const { [id]: _, ...rest } = attachmentPreviews;
    attachmentPreviews = rest;
  }

  // --- Clipboard paste (images) ---
  async function handlePaste(e: ClipboardEvent) {
    const items = e.clipboardData?.items;
    if (!items) return;
    for (const item of Array.from(items)) {
      if (item.type.startsWith('image/')) {
        e.preventDefault();
        const blob = item.getAsFile();
        if (!blob) continue;
        const reader = new FileReader();
        reader.onload = async () => {
          const dataUrl = reader.result as string;
          const base64 = dataUrl.split(',')[1];
          if (!base64) return;
          try {
            const att = await ChatSaveFileBlob(base64, `pasted-image.${item.type.split('/')[1] || 'png'}`, item.type);
            if (att?.id) {
              pendingAttachments = [...pendingAttachments, att];
              attachmentPreviews = { ...attachmentPreviews, [att.id]: dataUrl };
            }
          } catch (err) { /* non-critical */ }
        };
        reader.readAsDataURL(blob);
      }
    }
  }

  // --- Drag-and-drop ---
  function handleDragOver(e: DragEvent) {
    e.preventDefault();
    if (e.dataTransfer) e.dataTransfer.dropEffect = 'copy';
    dragOver = true;
  }

  function handleDragLeave(e: DragEvent) {
    // Only clear when leaving the entire input-area, not child elements
    const related = e.relatedTarget as Node | null;
    if (!(e.currentTarget as HTMLElement)?.contains(related)) {
      dragOver = false;
    }
  }

  async function handleDrop(e: DragEvent) {
    e.preventDefault();
    dragOver = false;
    const files = e.dataTransfer?.files;
    if (!files?.length) return;
    for (const file of Array.from(files)) {
      const mimeType = file.type || 'application/octet-stream';
      const reader = new FileReader();
      reader.onload = async () => {
        const dataUrl = reader.result as string;
        const base64 = dataUrl.split(',')[1];
        if (!base64) return;
        try {
          const att = await ChatSaveFileBlob(base64, file.name, mimeType);
          if (att?.id) {
            pendingAttachments = [...pendingAttachments, att];
            if (mimeType.startsWith('image/')) {
              attachmentPreviews = { ...attachmentPreviews, [att.id]: dataUrl };
            }
          }
        } catch (err) { /* non-critical */ }
      };
      reader.readAsDataURL(file);
    }
  }

  function formatFileSize(bytes: number): string {
    if (bytes < 1024) return bytes + ' B';
    if (bytes < 1024 * 1024) return (bytes / 1024).toFixed(1) + ' KB';
    return (bytes / (1024 * 1024)).toFixed(1) + ' MB';
  }

  function isImage(mime: string): boolean {
    return mime?.startsWith('image/') ?? false;
  }

  async function scrollToBottom() {
    await tick();
    if (messagesEl) {
      messagesEl.scrollTop = messagesEl.scrollHeight;
    }
  }

  // --- Helpers ---
  function formatTime(ts: any): string {
    if (!ts) return '';
    const d = new Date(ts);
    if (isNaN(d.getTime())) return '';
    const now = new Date();
    if (d.toDateString() === now.toDateString()) {
      return d.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' });
    }
    return d.toLocaleDateString([], { month: 'short', day: 'numeric' }) + ' ' +
      d.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' });
  }

  function sessionPreview(sess: chat.Session): string {
    const msgs = sess.messages || [];
    if (msgs.length === 0) return 'New conversation';
    return msgs[msgs.length - 1].content?.slice(0, 80) || 'New conversation';
  }

  function roleIcon(role: string): string {
    switch (role) {
      case 'user': return '●';
      case 'assistant': return '◈';
      case 'plan': return '◇';
      case 'system': return '⊙';
      default: return '○';
    }
  }

  function roleLabel(role: string): string {
    switch (role) {
      case 'user': return 'You';
      case 'assistant': return 'SquadLogic';
      case 'plan': return 'Research Plan';
      case 'system': return 'System';
      default: return role;
    }
  }

  function metaLabel(meta: any): string {
    if (!meta) return '';
    const parts: string[] = [];
    if (meta.model) parts.push(meta.model);
    if (meta.tokens) parts.push(meta.tokens + ' tokens');
    if (meta.latency_ms) parts.push(meta.latency_ms + 'ms');
    return parts.join(' · ');
  }

  // Build starter suggestions based on available resources
  function getStarters(): { icon: string; text: string; query: string }[] {
    const s: { icon: string; text: string; query: string }[] = [];
    if (resourceSummary.database) {
      s.push({ icon: '⛁', text: 'Explore database schemas', query: 'Show me the database schemas and tables available' });
    }
    if (resourceSummary.kubernetes) {
      s.push({ icon: '⎈', text: 'K8s cluster overview', query: 'Give me an overview of the Kubernetes cluster — namespaces, pods, and services' });
    }
    if (resourceSummary.github) {
      s.push({ icon: '', text: 'Open issues & PRs', query: 'Show me the open GitHub issues and pull requests' });
    }
    if (resourceSummary.jira) {
      s.push({ icon: '◐', text: 'Jira project summary', query: 'Summarize the Jira projects and recent issues' });
    }
    if (resourceSummary.confluence) {
      s.push({ icon: '◉', text: 'Search wiki', query: 'What Confluence spaces are available and what topics do they cover?' });
    }
    if (s.length === 0) {
      s.push(
        { icon: '◆', text: 'General help', query: 'What can you help me with?' },
        { icon: '⌘', text: 'Code review tips', query: 'What are best practices for code review in a team setting?' },
      );
    }
    return s;
  }

  $: messages = activeSession?.messages || [];
  $: {
    const _seenS = new Set<string>();
    filteredSessions = (sessionFilter
      ? sessions.filter(s =>
          (s.title || '').toLowerCase().includes(sessionFilter.toLowerCase()) ||
          sessionPreview(s).toLowerCase().includes(sessionFilter.toLowerCase())
        )
      : sessions
    ).filter(s => { if (_seenS.has(s.id)) return false; _seenS.add(s.id); return true; });
  }
</script>

<div class="chat-panel">
  <!-- Session Sidebar -->
  <aside class="chat-sidebar">
    <button class="new-chat-btn" on:click={newSession} title="Ctrl/Cmd+N">+ New Chat</button>
    {#if sessions.length > 3}
      <div class="session-search">
        <input type="text" class="session-search-input" bind:value={sessionFilter} placeholder="Search chats…" />
      </div>
    {/if}
    <div class="session-list">
      {#each filteredSessions as sess (sess.id)}
        <div
          class="session-item"
          class:active={sess.id === activeSessionId}
          on:click={() => selectSession(sess.id)}
          on:keydown={(e) => e.key === 'Enter' && selectSession(sess.id)}
          role="button"
          tabindex="0"
        >
          {#if renamingId === sess.id}
            <input
              class="rename-input"
              bind:value={renameValue}
              on:blur={confirmRename}
              on:keydown={(e) => { if (e.key === 'Enter') confirmRename(); if (e.key === 'Escape') renamingId = ''; }}
            />
          {:else}
            <div class="session-title">{sess.title || 'New Chat'}</div>
            <div class="session-preview">{sessionPreview(sess)}</div>
            <div class="session-meta">{formatTime(sess.updated_at)}</div>
          {/if}
          <div class="session-actions">
            <button class="icon-btn" title="Rename" on:click|stopPropagation={() => startRename(sess.id, sess.title)}>✎</button>
            <button class="icon-btn danger" title="Delete" on:click|stopPropagation={() => deleteSession(sess.id)}>✕</button>
          </div>
        </div>
      {/each}
      {#if filteredSessions.length === 0}
        <div class="empty-hint">{sessionFilter ? 'No matches' : 'No conversations yet'}</div>
      {/if}
    </div>
  </aside>

  <!-- Main Chat Area -->
  <div class="chat-main">
    <!-- Toolbar: Skills + Mode + Model -->
    <div class="chat-toolbar">
      <div class="skill-pills">
        {#each allSkills as skill (skill.id)}
          <button
            class="skill-pill"
            class:active={selectedSkills.has(skill.id)}
            title={skill.description}
            on:click={() => toggleSkill(skill.id)}
          >
            <span class="skill-icon">{skillIcons[skill.id] || '◆'}</span>
            {skill.label}
          </button>
        {/each}
      </div>
      <div class="toolbar-right">
        <div class="mode-toggle">
          <button class="mode-btn" class:active={mode === 'ask'} on:click={() => mode = 'ask'} title="Single-shot answer">
            Ask
          </button>
          <button class="mode-btn" class:active={mode === 'plan'} on:click={() => mode = 'plan'} title="Multi-step research plan">
            Deep Research
          </button>
          <button class="mode-btn mode-btn-act" class:active={mode === 'act'} on:click={() => mode = 'act'} title="Autonomous agent: reasons and calls tools in a loop">
            ⚡ Agent
          </button>
        </div>
        {#if modelsLoading}
          <span class="model-loading" title="Loading models for selected provider…">⟳ models…</span>
        {:else}
          {@const activeModels = selectedProviderName && profileModels[selectedProviderName]?.length
            ? profileModels[selectedProviderName]
            : models}
          {#if activeModels.length > 0}
            <select class="model-select" bind:value={selectedModel} title="Select LLM model">
              {#each activeModels as m, mi (m.id ? m.id + '|' + mi : mi)}
                <option value={m.id}>{m.name}</option>
              {/each}
            </select>
          {/if}
        {/if}
        <!-- Provider select: always visible so users know the feature exists -->
        <div class="provider-wrap" title={llmProfiles.length === 0 ? 'Add named provider profiles in Settings → LLM / AI tab' : 'Select provider profile (Default = main config)'}>
          <select class="model-select provider-select" bind:value={selectedProviderName}
            disabled={llmProfiles.length === 0}>
            <option value="">Default</option>
            {#each llmProfiles as p}
              <option value={p.name}>{p.name} ({p.provider})</option>
            {/each}
          </select>
          {#if llmProfiles.length === 0}
            <span class="provider-hint">+ add in Settings → LLM</span>
          {/if}
        </div>
      </div>
    </div>

    <!-- Context Bar: resource dropdowns for K8s namespace, DB connection, GitHub/Jira/Confluence instances -->
    {#if showContextBar}
      <div class="context-bar">
        {#if selectedSkills.has('kubernetes') && k8sClusters.length > 0}
          <div class="context-item">
            <span class="ctx-icon">⎈</span>
            <label class="ctx-label" for="ctx-k8s-cl">Cluster</label>
            <select
              id="ctx-k8s-cl"
              class="ctx-select"
              value={chatContext['k8s_cluster'] || ''}
              on:change={async (e) => {
                await setContext('k8s_cluster', e.currentTarget.value);
                loadContextBar();
              }}
            >
              <option value="">(use current context)</option>
              {#each k8sClusters as cl}
                <option value={cl}>{cl}</option>
              {/each}
            </select>
          </div>
        {/if}
        {#if selectedSkills.has('kubernetes') && k8sNamespaces.length > 0}
          <div class="context-item">
            <span class="ctx-icon">⎈</span>
            <label class="ctx-label" for="ctx-k8s-ns">Namespace</label>
            <select
              id="ctx-k8s-ns"
              class="ctx-select"
              value={chatContext['k8s_namespace'] || ''}
              on:change={(e) => setContext('k8s_namespace', e.currentTarget.value)}
            >
              <option value="">Config default</option>
              <option value="__all__">All Namespaces (cluster-wide)</option>
              {#each k8sNamespaces as ns}
                <option value={ns}>{ns}</option>
              {/each}
            </select>
          </div>
        {/if}
        {#if selectedSkills.has('database') && dbConnections.length > 1}
          <div class="context-item">
            <span class="ctx-icon">⛁</span>
            <label class="ctx-label" for="ctx-db-conn">Connection</label>
            <select
              id="ctx-db-conn"
              class="ctx-select"
              value={chatContext['db_connection'] || ''}
              on:change={(e) => setContext('db_connection', e.currentTarget.value)}
            >
              <option value="">All connections</option>
              {#each dbConnections as conn}
                <option value={conn.name}>{conn.name} ({conn.driver})</option>
              {/each}
            </select>
          </div>
        {/if}
        {#if selectedSkills.has('github') && githubInstances.length > 1}
          <div class="context-item">
            <span class="ctx-icon"></span>
            <label class="ctx-label" for="ctx-gh">GitHub</label>
            <select
              id="ctx-gh"
              class="ctx-select"
              value={chatContext['github_instance'] || ''}
              on:change={(e) => setContext('github_instance', e.currentTarget.value)}
            >
              <option value="">All repos</option>
              {#each githubInstances as gh}
                <option value={gh.name}>{gh.name}{gh.repo ? ` (${gh.repo})` : ''}</option>
              {/each}
            </select>
          </div>
        {/if}
        {#if selectedSkills.has('jira') && jiraInstances.length > 1}
          <div class="context-item">
            <span class="ctx-icon">◐</span>
            <label class="ctx-label" for="ctx-jira">Jira</label>
            <select
              id="ctx-jira"
              class="ctx-select"
              value={chatContext['jira_instance'] || ''}
              on:change={(e) => setContext('jira_instance', e.currentTarget.value)}
            >
              <option value="">All instances</option>
              {#each jiraInstances as ji}
                <option value={ji.name}>{ji.name}</option>
              {/each}
            </select>
          </div>
        {/if}
        {#if selectedSkills.has('confluence') && confluenceInstances.length > 1}
          <div class="context-item">
            <span class="ctx-icon">◉</span>
            <label class="ctx-label" for="ctx-confl">Confluence</label>
            <select
              id="ctx-confl"
              class="ctx-select"
              value={chatContext['confluence_instance'] || ''}
              on:change={(e) => setContext('confluence_instance', e.currentTarget.value)}
            >
              <option value="">All instances</option>
              {#each confluenceInstances as cf}
                <option value={cf.name}>{cf.name}</option>
              {/each}
            </select>
          </div>
        {/if}
      </div>
    {/if}

    <!-- Error Banner -->
    {#if error}
      <div class="error-banner">
        <span class="error-text">{error}</span>
        <button class="dismiss-btn" on:click={() => error = ''}>✕</button>
      </div>
    {/if}

    <!-- Messages -->
    <div class="messages-area" bind:this={messagesEl}>
      {#if messages.length === 0 && !sending}
        <div class="welcome">
          <div class="welcome-icon">◈</div>
          <h2>SquadLogic Chat</h2>
          <p>Ask questions across your infrastructure, databases, repos, and project tools. Toggle skills above to focus your queries.</p>
          <!-- Resource cards -->
          {#if Object.keys(resourceSummary).length > 0}
            <div class="resource-cards">
              {#if resourceSummary.kubernetes}
                <div class="resource-card">
                  <span class="rc-icon">⎈</span>
                  <div class="rc-info">
                    <span class="rc-title">Kubernetes</span>
                    <span class="rc-detail">{resourceSummary.kubernetes.namespaces} namespaces</span>
                  </div>
                </div>
              {/if}
              {#if resourceSummary.database}
                <div class="resource-card">
                  <span class="rc-icon">⛁</span>
                  <div class="rc-info">
                    <span class="rc-title">Database</span>
                    <span class="rc-detail">{resourceSummary.database.connections} connection{resourceSummary.database.connections !== 1 ? 's' : ''}</span>
                  </div>
                </div>
              {/if}
              {#if resourceSummary.github}
                {#if resourceSummary.github.instances}
                  {#each resourceSummary.github.instances as inst}
                    <div class="resource-card">
                      <span class="rc-icon"></span>
                      <div class="rc-info">
                        <span class="rc-title">GitHub{resourceSummary.github.instances.length > 1 ? ' [' + inst.name + ']' : ''}</span>
                        <span class="rc-detail">{inst.repo} — {inst.open_issues} issues</span>
                      </div>
                    </div>
                  {/each}
                {:else if resourceSummary.github.repo}
                  <div class="resource-card">
                    <span class="rc-icon"></span>
                    <div class="rc-info">
                      <span class="rc-title">GitHub</span>
                      <span class="rc-detail">{resourceSummary.github.repo}</span>
                    </div>
                  </div>
                {/if}
              {/if}
              {#if resourceSummary.jira}
                {#if resourceSummary.jira.instances}
                  {#each resourceSummary.jira.instances as inst}
                    <div class="resource-card">
                      <span class="rc-icon">◐</span>
                      <div class="rc-info">
                        <span class="rc-title">Jira{resourceSummary.jira.instances.length > 1 ? ' [' + inst.name + ']' : ''}</span>
                        <span class="rc-detail">{inst.projects} project{inst.projects !== 1 ? 's' : ''}</span>
                      </div>
                    </div>
                  {/each}
                {:else if resourceSummary.jira.projects}
                  <div class="resource-card">
                    <span class="rc-icon">◐</span>
                    <div class="rc-info">
                      <span class="rc-title">Jira</span>
                      <span class="rc-detail">{resourceSummary.jira.projects} project{resourceSummary.jira.projects !== 1 ? 's' : ''}</span>
                    </div>
                  </div>
                {/if}
              {/if}
              {#if resourceSummary.confluence}
                {#if resourceSummary.confluence.instances}
                  {#each resourceSummary.confluence.instances as inst}
                    <div class="resource-card">
                      <span class="rc-icon">◉</span>
                      <div class="rc-info">
                        <span class="rc-title">Confluence{resourceSummary.confluence.instances.length > 1 ? ' [' + inst.name + ']' : ''}</span>
                        <span class="rc-detail">{inst.spaces} space{inst.spaces !== 1 ? 's' : ''}</span>
                      </div>
                    </div>
                  {/each}
                {:else if resourceSummary.confluence.spaces}
                  <div class="resource-card">
                    <span class="rc-icon">◉</span>
                    <div class="rc-info">
                      <span class="rc-title">Confluence</span>
                      <span class="rc-detail">{resourceSummary.confluence.spaces} space{resourceSummary.confluence.spaces !== 1 ? 's' : ''}</span>
                    </div>
                  </div>
                {/if}
              {/if}
            </div>
          {/if}
          <!-- Starter suggestions -->
          <div class="welcome-starters">
            {#each getStarters() as st}
              <button class="starter-btn" on:click={() => useStarter(st.query)}>
                <span class="starter-icon">{st.icon}</span>
                <span>{st.text}</span>
              </button>
            {/each}
          </div>
          <div class="welcome-modes">
            <div class="welcome-mode">
              <strong>Ask</strong> — Quick answers with live data from active skills
            </div>
            <div class="welcome-mode">
              <strong>Deep Research</strong> — Multi-step investigation with a plan
            </div>
          </div>
        </div>
      {/if}

      {#each messages as msg, i (i)}
        <div class="message" class:user={msg.role === 'user'} class:assistant={msg.role === 'assistant'} class:plan={msg.role === 'plan'} class:thought={msg.role === 'thought'} class:system={msg.role === 'system'}>
          <div class="msg-header">
            <span class="msg-role-icon">{roleIcon(msg.role)}</span>
            <span class="msg-role">{roleLabel(msg.role)}</span>
            {#if msg.mode}
              <span class="msg-mode-badge" class:badge-act={msg.mode === 'act'}>{msg.mode === 'plan' ? 'Deep Research' : msg.mode === 'act' ? '⚡ Agent' : 'Ask'}</span>
            {/if}
            {#if msg.skills && msg.skills.length > 0}
              {#each msg.skills as sk}
                <span class="msg-skill-badge">{skillIcons[sk] || ''} {sk}</span>
              {/each}
            {/if}
            <span class="msg-time">{formatTime(msg.timestamp)}</span>
            <!-- Message actions -->
            <div class="msg-actions">
              {#if msg.role === 'assistant' || msg.role === 'plan'}
                <button class="msg-action-btn" title="Copy" on:click={() => copyMessage(msg.id || String(i), msg.content)}>
                  {copiedMsgId === (msg.id || String(i)) ? '✓' : '⧉'}
                </button>
                <button
                  class="msg-action-btn"
                  class:tts-playing={ttsPlayingMsgId === (msg.id || String(i))}
                  title={ttsPlayingMsgId === (msg.id || String(i)) ? 'Stop speaking' : 'Read aloud (Text-to-Speech)'}
                  on:click={() => speakMessage(msg.id || String(i), msg.content)}
                >
                  {ttsPlayingMsgId === (msg.id || String(i)) ? '⏹' : '🔊'}
                </button>
                {#if msg.metadata}
                  <button class="msg-action-btn" title="Info" on:click={() => showMetaId = showMetaId === (msg.id || String(i)) ? '' : (msg.id || String(i))}>
                    ℹ
                  </button>
                {/if}
              {/if}
              {#if msg.role === 'user' && i === messages.length - 1 && !sending}
                <button class="msg-action-btn" title="Retry" on:click={retryLast}>↻</button>
              {/if}
            </div>
          </div>
          <!-- Metadata bar -->
          {#if showMetaId === (msg.id || String(i)) && msg.metadata}
            <div class="msg-meta-bar">{metaLabel(msg.metadata)}</div>
          {/if}
          <div class="msg-content">
            {#if msg.role === 'thought'}
              <details class="thought-details">
                <summary class="thought-summary">
                  <span class="thought-step-badge">Step {msg.metadata?.step ?? ''}</span>
                  <span class="thought-preview">{(msg.content || '').split('\n')[0].replace(/\*\*/g, '').slice(0, 80)}{msg.content?.length > 80 ? '…' : ''}</span>
                </summary>
                <div class="markdown-content thought-body">{@html formatMarkdown(msg.content)}</div>
              </details>
            {:else if msg.role === 'plan'}
              <div class="markdown-content">{@html formatMarkdown(msg.content)}</div>
            {:else}
              <div class="markdown-content">{@html formatMarkdown(msg.content)}</div>
            {/if}
            {#if msg.attachments && msg.attachments.length > 0}
              <div class="msg-attachments">
                {#each msg.attachments as att}
                  <div class="attachment-chip">
                    {#if isImage(att.mime_type)}
                      <span class="att-icon">🖼</span>
                    {:else}
                      <span class="att-icon">📎</span>
                    {/if}
                    <span class="att-name">{att.name}</span>
                    <span class="att-size">{formatFileSize(att.size)}</span>
                  </div>
                {/each}
              </div>
            {/if}
          </div>
        </div>
      {/each}

      <!-- Streaming / Thinking indicator -->
      {#if sending}
        <div class="message assistant streaming-msg">
          <div class="msg-header">
            <span class="msg-role-icon">◈</span>
            <span class="msg-role">SquadLogic</span>
            <span class="msg-mode-badge" class:badge-act={mode === 'act'}>{mode === 'plan' ? 'Deep Research' : mode === 'act' ? '⚡ Agent' : 'Ask'}</span>
          </div>
          <div class="msg-content">
            {#if agentSteps.length > 0}
              <div class="agent-steps-live">
                {#each agentSteps as s, si (s.index != null ? s.index + '|' + si : si)}
                  <div class="agent-step-item" class:step-final={s.is_final}>
                    <div class="step-thought"><span class="step-label">Thought</span> {s.thought}</div>
                    {#if s.action && !s.is_final}
                      <div class="step-action"><span class="step-label tool-label">{s.action}</span> <code class="step-input">{s.action_input}</code></div>
                    {/if}
                    {#if s.observation}
                      <div class="step-obs"><span class="step-label obs-label">Observation</span> <span class="step-obs-text">{s.observation.slice(0, 200)}{s.observation.length > 200 ? '…' : ''}</span></div>
                    {/if}
                  </div>
                {/each}
              </div>
            {/if}
            {#if streamingContent}
              <div class="markdown-content">{@html formatMarkdown(streamingContent)}</div>
            {/if}
            <div class="thinking-indicator">
              <div class="thinking-spinner"></div>
              <span class="thinking-text">{thinkingStep || (streamingContent ? '' : 'Thinking…')}</span>
              <span class="elapsed-badge">{elapsedSeconds}s</span>
              <button class="stop-btn" on:click={stopSend} title="Stop generating">■ Stop</button>
            </div>
          </div>
        </div>
      {/if}

      <!-- Last response time badge (shown after completion) -->
      {#if !sending && lastResponseTime > 0}
        <div class="response-time-bar">Responded in {lastResponseTime}s</div>
      {/if}
    </div>

    <!-- Input Area -->
    <div class="input-area" class:drag-over={dragOver}
      on:dragover={handleDragOver}
      on:dragleave={handleDragLeave}
      on:drop={handleDrop}
    >
      {#if pendingAttachments.length > 0}
        <div class="pending-attachments">
          {#each pendingAttachments as att (att.id)}
            <div class="pending-att">
              {#if attachmentPreviews[att.id]}
                <img class="att-preview-img" src={attachmentPreviews[att.id]} alt={att.name} />
              {:else}
                <span class="att-preview-icon">📎</span>
              {/if}
              <div class="att-info">
                <span class="att-name">{att.name}</span>
                <span class="att-size">{formatFileSize(att.size)}</span>
              </div>
              <button class="att-remove" on:click={() => removeAttachment(att.id)}>✕</button>
            </div>
          {/each}
        </div>
      {/if}
      <!-- Smart Router Banner — auto-appears above input when media intent detected -->
      {#if isMediaIntent}
        <div class="router-banner" class:router-image={effectiveIntent === 'image'} class:router-video={effectiveIntent === 'video'} class:router-audio={effectiveIntent === 'audio'} class:router-docx={effectiveIntent === 'docx'} class:router-pptx={effectiveIntent === 'pptx'}>
          <div class="router-banner-main">
            <span class="router-intent-icon">{effectiveIntent === 'image' ? '🎨' : effectiveIntent === 'video' ? '🎬' : effectiveIntent === 'audio' ? '🎵' : effectiveIntent === 'docx' ? '📝' : effectiveIntent === 'pptx' ? '📊' : '💬'}</span>
            <span class="router-intent-label">{effectiveIntent === 'image' ? 'Image Generation' : effectiveIntent === 'video' ? 'Video Generation' : effectiveIntent === 'audio' ? 'Audio Generation' : effectiveIntent === 'docx' ? 'Word Document' : effectiveIntent === 'pptx' ? 'PowerPoint Presentation' : 'Text'}</span>
            {#if intentConfidence > 0}
              <span class="router-confidence">{Math.round(intentConfidence * 100)}%</span>
            {/if}
            {#if intentModels.length > 0}
              {#if effectiveIntent === 'image'}
                <select class="router-model-select" bind:value={imgModel}>
                  {#each intentModels as m, mi (m.id + '|' + mi)}
                    <option value={m.id}>{m.name || m.id}{m.provider ? ' (' + m.provider + ')' : ''}</option>
                  {/each}
                </select>
              {:else if effectiveIntent === 'video'}
                <select class="router-model-select" bind:value={vidModel}>
                  {#each intentModels as m, mi (m.id + '|' + mi)}
                    <option value={m.id}>{m.name || m.id}{m.provider ? ' (' + m.provider + ')' : ''}</option>
                  {/each}
                </select>
              {:else if effectiveIntent === 'docx' || effectiveIntent === 'pptx'}
                <span class="router-llm-note">Using current LLM</span>
              {:else}
                <select class="router-model-select" bind:value={audModel}>
                  {#each intentModels as m, mi (m.id + '|' + mi)}
                    <option value={m.id}>{m.name || m.id}{m.provider ? ' (' + m.provider + ')' : ''}</option>
                  {/each}
                </select>
              {/if}
            {:else if effectiveIntent === 'docx' || effectiveIntent === 'pptx'}
              <span class="router-llm-note">Using current LLM</span>
            {:else}
              <span class="router-no-models">⚠ No models available — configure in Settings</span>
            {/if}
            <button class="router-opts-btn" class:active={showMediaOpts} on:click={() => showMediaOpts = !showMediaOpts} title="Generation options">
              ⚙
            </button>
            <button class="router-dismiss" on:click={() => { intentOverride = 'text'; detectedIntent = 'text'; showMediaOpts = false; }} title="Dismiss — send as text instead">✕</button>
          </div>
          {#if showMediaOpts}
            <div class="router-opts">
              {#if effectiveIntent === 'image'}
                {@const isGptImage = /gpt-image/i.test(imgModel)}
                <label>Size
                  <select bind:value={imgSize}>
                    <option value="1024x1024">1024×1024</option>
                    {#if isGptImage}
                      <option value="1536x1024">1536×1024 (wide)</option>
                      <option value="1024x1536">1024×1536 (tall)</option>
                    {:else}
                      <option value="1792x1024">1792×1024 (wide)</option>
                      <option value="1024x1792">1024×1792 (tall)</option>
                    {/if}
                  </select>
                </label>
                <label>Quality
                  <select bind:value={imgQuality}>
                    {#if isGptImage}
                      <option value="low">Low</option>
                      <option value="medium">Medium</option>
                      <option value="high">High</option>
                    {:else}
                      <option value="standard">Standard</option>
                      <option value="hd">HD</option>
                    {/if}
                  </select>
                </label>
                {#if !isGptImage}
                  <label>Style
                    <select bind:value={imgStyle}>
                      <option value="vivid">Vivid</option>
                      <option value="natural">Natural</option>
                    </select>
                  </label>
                {/if}
              {:else if effectiveIntent === 'audio'}
                <label>Voice
                  <select bind:value={audVoice}>
                    <option value="alloy">Alloy</option>
                    <option value="echo">Echo</option>
                    <option value="fable">Fable</option>
                    <option value="onyx">Onyx</option>
                    <option value="nova">Nova</option>
                    <option value="shimmer">Shimmer</option>
                  </select>
                </label>
                <label>Speed
                  <select bind:value={audSpeed}>
                    <option value="0.5">0.5×</option>
                    <option value="0.75">0.75×</option>
                    <option value="1">1× (normal)</option>
                    <option value="1.25">1.25×</option>
                    <option value="1.5">1.5×</option>
                    <option value="2">2×</option>
                  </select>
                </label>
                <label>Format
                  <select bind:value={audFormat}>
                    <option value="mp3">MP3</option>
                    <option value="opus">Opus</option>
                    <option value="aac">AAC</option>
                    <option value="flac">FLAC</option>
                  </select>
                </label>
              {:else if effectiveIntent === 'video'}
                <label>Duration
                  <select bind:value={vidDuration}>
                    <option value="5">5 sec</option>
                    <option value="10">10 sec</option>
                    <option value="15">15 sec</option>
                  </select>
                </label>
                <label>Aspect
                  <select bind:value={vidAspect}>
                    <option value="16:9">16:9</option>
                    <option value="9:16">9:16</option>
                    <option value="1:1">1:1</option>
                  </select>
                </label>
              {:else if effectiveIntent === 'docx' || effectiveIntent === 'pptx'}
                <span class="router-doc-hint">AI will structure the {effectiveIntent === 'docx' ? 'document' : 'presentation'} from your prompt</span>
              {/if}
            </div>
          {/if}
        </div>
      {/if}
      <div class="input-wrapper">
        <button class="attach-btn" on:click={pickAttachment} disabled={sending} title="Attach file or image">
          📎
        </button>
        <button
          class="mic-btn"
          class:recording={isRecording}
          class:unavailable={!micAvailable}
          on:click={toggleMic}
          disabled={sending}
          title={isRecording ? 'Stop recording (click to transcribe)' : !micAvailable ? 'Microphone unavailable — install ffmpeg (brew install ffmpeg)' : (sttModel ? `Record & transcribe with ${sttModel}` : 'Record audio & transcribe (Speech-to-Text)')}
        >
          {isRecording ? '⏹' : '🎤'}
        </button>
        <textarea
          bind:this={textareaEl}
          bind:value={input}
          on:keydown={handleKeydown}
          on:input={autoGrow}
          on:paste={handlePaste}
          placeholder={isMediaIntent ? (effectiveIntent === 'image' ? 'Describe the image to generate…' : effectiveIntent === 'video' ? 'Describe the video to generate…' : effectiveIntent === 'docx' ? 'Describe the Word document to generate…' : effectiveIntent === 'pptx' ? 'Describe the presentation to generate…' : 'Enter text to generate audio…') : mode === 'plan' ? 'Describe what you want to research…' : mode === 'act' ? 'Ask something — Agent will reason and query tools autonomously…' : 'Ask anything — text, images, audio, video, documents…'}
          rows="1"
          disabled={sending}
        ></textarea>
        <button class="send-btn" on:click={send} disabled={!input.trim() || sending} title={isMediaIntent ? 'Generate (Enter)' : 'Send (Enter)'}>
          {#if sending}<span class="send-spin">⟳</span>{:else if isMediaIntent}▶{:else}↑{/if}
        </button>
      </div>
      <div class="input-hint">
        {#if micError}
          <span class="mic-error">{micError}</span>
        {:else if mode === 'plan'}
          Deep Research: creates a plan and investigates across skills · Enter to send
        {:else if mode === 'act'}
          ⚡ Agent: autonomously reasons, calls tools, and iterates until it has an answer · Enter to send
        {:else}
          Enter to send · Shift+Enter for new line · Ctrl/Cmd+N for new chat
        {/if}
        {#if sessionTokens > 0}
          <span class="token-counter" title="Cumulative LLM tokens used in this session">⟐ {sessionTokens.toLocaleString()} tokens</span>
        {/if}
      </div>
    </div>
  </div>
</div>

<script context="module" lang="ts">
  // Rich markdown formatting with code block language labels
  export function formatMarkdown(text: string): string {
    if (!text) return '';
    let html = text
      .replace(/&/g, '&amp;')
      .replace(/</g, '&lt;')
      .replace(/>/g, '&gt;');

    // Media tags: [MEDIA:image|src], [MEDIA:audio|src], [MEDIA:video|src]
    html = html.replace(/\[MEDIA:(image|audio|video)\|([^\]]+)\]/g, (_, type, src) => {
      const safeSrc = src; // src is a data URL or https URL — safe to use directly
      if (type === 'image') {
        return `<div class="media-block"><img class="media-image" src="${safeSrc}" alt="Generated image" /></div>`;
      } else if (type === 'audio') {
        return `<div class="media-block"><audio class="media-audio" controls src="${safeSrc}"></audio></div>`;
      } else if (type === 'video') {
        return `<div class="media-block"><video class="media-video" controls src="${safeSrc}"></video></div>`;
      }
      return '';
    });

    // Fenced code blocks with language
    html = html.replace(/```(\w*)\n?([\s\S]*?)```/g, (_, lang, code) => {
      const langLabel = lang ? `<span class="code-lang">${lang}</span>` : '';
      const copyBtn = `<button class="code-copy-btn" onclick="(function(btn){navigator.clipboard.writeText(decodeURIComponent(btn.dataset.code));btn.textContent='Copied!';setTimeout(()=>btn.textContent='Copy',1500)})(this)" data-code="${encodeURIComponent(code.trim())}">Copy</button>`;
      return `<div class="code-block-wrapper">${langLabel}${copyBtn}<pre class="code-block"><code>${code.trim()}</code></pre></div>`;
    });

    // Markdown tables
    html = html.replace(/((?:^\|.+\|$\n?)+)/gm, (tableBlock) => {
      const rows = tableBlock.trim().split('\n').filter(r => r.trim());
      if (rows.length < 2) return tableBlock;
      // Check if row 2 is a separator
      const isSep = /^\|[\s:-]+\|$/.test(rows[1].trim());
      if (!isSep) return tableBlock;
      const parseRow = (r: string) => r.split('|').slice(1, -1).map(c => c.trim());
      const headers = parseRow(rows[0]);
      const bodyRows = rows.slice(2);
      let table = '<div class="table-wrapper"><table><thead><tr>';
      for (const h of headers) table += `<th>${h}</th>`;
      table += '</tr></thead><tbody>';
      for (const br of bodyRows) {
        const cells = parseRow(br);
        table += '<tr>';
        for (const c of cells) table += `<td>${c}</td>`;
        table += '</tr>';
      }
      table += '</tbody></table></div>';
      return table;
    });

    // Headings (### h3, ## h2)
    html = html.replace(/^### (.+)$/gm, '<h4>$1</h4>');
    html = html.replace(/^## (.+)$/gm, '<h3>$1</h3>');
    html = html.replace(/^# (.+)$/gm, '<h2>$1</h2>');

    // Inline code
    html = html.replace(/`([^`]+)`/g, '<code>$1</code>');
    // Bold
    html = html.replace(/\*\*(.+?)\*\*/g, '<strong>$1</strong>');
    // Italic
    html = html.replace(/\*(.+?)\*/g, '<em>$1</em>');
    // Strikethrough
    html = html.replace(/~~(.+?)~~/g, '<del>$1</del>');
    // Links (sanitize: only http/https)
    html = html.replace(/\[([^\]]+)\]\((https?:\/\/[^)]+)\)/g, '<a href="$2" target="_blank" rel="noopener">$1</a>');
    // Numbered lists
    html = html.replace(/^\d+\.\s+(.+)$/gm, '<li class="ol-item">$1</li>');
    html = html.replace(/((?:<li class="ol-item">.*<\/li>\s*)+)/g, '<ol>$1</ol>');
    // Bullet lists
    html = html.replace(/^[-*] (.+)$/gm, '<li>$1</li>');
    html = html.replace(/((?:<li>.*<\/li>\s*)+)/g, '<ul>$1</ul>');
    // Horizontal rule
    html = html.replace(/^---$/gm, '<hr>');
    // Newlines (avoid doubling <br> inside lists/tables/headings)
    html = html.replace(/\n/g, '<br>');
    // Clean up <br> after block elements
    html = html.replace(/(<\/h[2-4]>)<br>/g, '$1');
    html = html.replace(/(<\/table>)<br>/g, '$1');
    html = html.replace(/(<\/div>)<br>/g, '$1');
    html = html.replace(/(<\/ul>)<br>/g, '$1');
    html = html.replace(/(<\/ol>)<br>/g, '$1');
    html = html.replace(/(<hr>)<br>/g, '$1');
    return html;
  }
</script>

<style>
  .chat-panel {
    display: flex;
    height: 100%;
    width: 100%;
    overflow: hidden;
    background: #0f172a;
    color: #e2e8f0;
  }

  /* ---- Session Sidebar ---- */
  .chat-sidebar {
    width: 260px;
    min-width: 220px;
    border-right: 1px solid #1e293b;
    display: flex;
    flex-direction: column;
    background: #0b1120;
  }

  .new-chat-btn {
    margin: 12px;
    padding: 10px;
    background: #6366f1;
    color: #fff;
    border: none;
    border-radius: 8px;
    cursor: pointer;
    font-size: 14px;
    font-weight: 600;
    transition: background 0.15s;
  }
  .new-chat-btn:hover { background: #818cf8; }

  .session-search { padding: 0 12px 8px; }
  .session-search-input {
    width: 100%;
    padding: 7px 10px;
    background: #1e293b;
    border: 1px solid #334155;
    border-radius: 6px;
    color: #e2e8f0;
    font-size: 12px;
    outline: none;
    box-sizing: border-box;
  }
  .session-search-input:focus { border-color: #6366f1; }
  .session-search-input::placeholder { color: #64748b; }

  .session-list {
    flex: 1;
    overflow-y: auto;
    padding: 0 8px;
  }

  .session-item {
    padding: 10px 12px;
    border-radius: 8px;
    cursor: pointer;
    margin-bottom: 2px;
    position: relative;
    transition: background 0.15s;
  }
  .session-item:hover { background: #1e293b; }
  .session-item.active { background: #1e293b; border-left: 3px solid #6366f1; }

  .session-title {
    font-size: 13px;
    font-weight: 600;
    color: #f1f5f9;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }

  .session-preview {
    font-size: 11px;
    color: #94a3b8;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
    margin-top: 2px;
  }

  .session-meta {
    font-size: 10px;
    color: #64748b;
    margin-top: 2px;
  }

  .session-actions {
    position: absolute;
    top: 8px;
    right: 6px;
    display: none;
    gap: 2px;
  }
  .session-item:hover .session-actions { display: flex; }

  .icon-btn {
    background: none;
    border: none;
    color: #94a3b8;
    cursor: pointer;
    font-size: 12px;
    padding: 2px 4px;
    border-radius: 4px;
  }
  .icon-btn:hover { background: #334155; color: #e2e8f0; }
  .icon-btn.danger:hover { background: #7f1d1d; color: #fca5a5; }

  .rename-input {
    background: #1e293b;
    border: 1px solid #6366f1;
    color: #e2e8f0;
    padding: 4px 6px;
    border-radius: 4px;
    font-size: 13px;
    width: 100%;
    outline: none;
  }

  .empty-hint {
    text-align: center;
    color: #64748b;
    font-size: 13px;
    padding: 24px 12px;
  }

  /* ---- Main Chat ---- */
  .chat-main {
    flex: 1;
    display: flex;
    flex-direction: column;
    min-width: 0;
  }

  /* ---- Toolbar ---- */
  .chat-toolbar {
    display: flex;
    align-items: center;
    justify-content: space-between;
    padding: 10px 16px;
    border-bottom: 1px solid #1e293b;
    flex-shrink: 0;
    gap: 12px;
    flex-wrap: wrap;
  }

  .context-bar {
    display: flex;
    align-items: center;
    gap: 16px;
    padding: 6px 16px;
    background: #0f172a;
    border-bottom: 1px solid #1e293b;
    flex-shrink: 0;
  }

  .context-item {
    display: flex;
    align-items: center;
    gap: 6px;
  }

  .ctx-icon {
    font-size: 14px;
    color: #64748b;
  }

  .ctx-label {
    font-size: 11px;
    color: #64748b;
    text-transform: uppercase;
    letter-spacing: 0.5px;
    white-space: nowrap;
  }

  .ctx-select {
    background: #1e293b;
    color: #e2e8f0;
    border: 1px solid #334155;
    border-radius: 6px;
    padding: 3px 8px;
    font-size: 12px;
    cursor: pointer;
    outline: none;
    max-width: 200px;
  }

  .ctx-select:hover { border-color: #475569; }
  .ctx-select:focus { border-color: #38bdf8; }

  .skill-pills {
    display: flex;
    gap: 6px;
    flex-wrap: wrap;
  }

  .skill-pill {
    padding: 4px 12px;
    border-radius: 16px;
    border: 1px solid #334155;
    background: transparent;
    color: #94a3b8;
    font-size: 12px;
    cursor: pointer;
    transition: all 0.15s;
    white-space: nowrap;
    display: flex;
    align-items: center;
    gap: 4px;
  }
  .skill-pill:hover { border-color: #6366f1; color: #c7d2fe; }
  .skill-pill.active {
    background: #312e81;
    border-color: #6366f1;
    color: #c7d2fe;
  }
  .skill-icon { font-size: 11px; }

  .toolbar-right {
    display: flex;
    align-items: center;
    gap: 10px;
    flex-shrink: 0;
  }

  .mode-toggle {
    display: flex;
    background: #1e293b;
    border-radius: 8px;
    overflow: hidden;
    flex-shrink: 0;
  }

  .mode-btn {
    padding: 6px 16px;
    border: none;
    background: transparent;
    color: #94a3b8;
    font-size: 13px;
    cursor: pointer;
    transition: all 0.15s;
    font-weight: 500;
  }
  .mode-btn:hover { color: #e2e8f0; }
  .mode-btn.active {
    background: #6366f1;
    color: #fff;
  }
  .mode-btn-act.active {
    background: #d97706;
    color: #fff;
  }
  .mode-btn-act:hover { color: #fbbf24; }

  .model-select {
    background: #1e293b;
    color: #e2e8f0;
    border: 1px solid #334155;
    border-radius: 8px;
    padding: 6px 10px;
    font-size: 13px;
    cursor: pointer;
    outline: none;
    flex-shrink: 0;
    max-width: 220px;
  }
  .model-select:hover { border-color: #6366f1; }
  .model-select:focus { border-color: #6366f1; box-shadow: 0 0 0 2px rgba(99,102,241,0.25); }
  .provider-select { border-color: #1d4a4a; color: #5eead4; max-width: 200px; }
  .provider-select:hover, .provider-select:focus { border-color: #0d9488; box-shadow: 0 0 0 2px rgba(20,184,166,0.25); }
  .provider-select:disabled { opacity: 0.45; cursor: default; }
  .provider-wrap { display: flex; align-items: center; gap: 6px; flex-shrink: 0; }
  .provider-hint { font-size: 11px; color: #475569; white-space: nowrap; font-style: italic; }
  .model-loading { font-size: 12px; color: #64748b; padding: 6px 10px; display: inline-flex; align-items: center; gap: 4px; animation: spin 1s linear infinite; }
  @keyframes spin { from { transform: rotate(0deg); } to { transform: rotate(360deg); } }

  /* ---- Error ---- */
  .error-banner {
    display: flex;
    align-items: center;
    justify-content: space-between;
    padding: 8px 16px;
    background: #7f1d1d;
    color: #fca5a5;
    font-size: 13px;
    gap: 8px;
  }
  .error-text { flex: 1; word-break: break-word; }
  .dismiss-btn {
    background: none;
    border: none;
    color: #fca5a5;
    cursor: pointer;
    font-size: 14px;
    flex-shrink: 0;
  }

  /* ---- Messages ---- */
  .messages-area {
    flex: 1;
    overflow-y: auto;
    padding: 16px;
    display: flex;
    flex-direction: column;
    gap: 4px;
  }

  /* ---- Welcome Screen ---- */
  .welcome {
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    flex: 1;
    text-align: center;
    color: #94a3b8;
    gap: 12px;
  }
  .welcome-icon { font-size: 48px; color: #6366f1; }
  .welcome h2 { color: #e2e8f0; margin: 0; font-size: 22px; }
  .welcome p { max-width: 480px; font-size: 14px; line-height: 1.5; margin: 0; }

  .resource-cards {
    display: flex;
    gap: 10px;
    flex-wrap: wrap;
    justify-content: center;
    margin-top: 4px;
  }
  .resource-card {
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 8px 14px;
    background: #1e293b;
    border: 1px solid #334155;
    border-radius: 10px;
    min-width: 120px;
  }
  .rc-icon { font-size: 20px; color: #6366f1; }
  .rc-info { display: flex; flex-direction: column; text-align: left; }
  .rc-title { font-size: 12px; font-weight: 600; color: #e2e8f0; }
  .rc-detail { font-size: 11px; color: #94a3b8; }

  .welcome-starters {
    display: flex;
    gap: 8px;
    flex-wrap: wrap;
    justify-content: center;
    margin-top: 8px;
    max-width: 600px;
  }
  .starter-btn {
    display: flex;
    align-items: center;
    gap: 6px;
    padding: 8px 16px;
    background: #1e293b;
    border: 1px solid #334155;
    border-radius: 10px;
    color: #c7d2fe;
    font-size: 13px;
    cursor: pointer;
    transition: all 0.15s;
  }
  .starter-btn:hover { border-color: #6366f1; background: #312e81; }
  .starter-icon { font-size: 14px; }

  .welcome-modes { display: flex; gap: 16px; margin-top: 8px; }
  .welcome-mode {
    background: #1e293b;
    padding: 12px 16px;
    border-radius: 8px;
    font-size: 13px;
    text-align: left;
    max-width: 220px;
  }

  /* ---- Messages ---- */
  .message {
    max-width: 85%;
    padding: 12px 16px;
    border-radius: 12px;
    position: relative;
  }
  .message.user {
    align-self: flex-end;
    background: #312e81;
    border-bottom-right-radius: 4px;
  }
  .message.assistant {
    align-self: flex-start;
    background: #1e293b;
    border-bottom-left-radius: 4px;
  }
  .message.plan {
    align-self: flex-start;
    background: #1a2332;
    border-left: 3px solid #a78bfa;
    border-bottom-left-radius: 4px;
  }
  .message.thought {
    align-self: flex-start;
    background: #0f0f1a;
    border-left: 3px solid #4338ca;
    border-bottom-left-radius: 4px;
    padding: 6px 12px;
  }
  .message.system {
    align-self: center;
    background: transparent;
    color: #64748b;
    font-size: 12px;
    padding: 4px 8px;
  }

  .msg-header {
    display: flex;
    align-items: center;
    gap: 6px;
    font-size: 11px;
    color: #94a3b8;
    margin-bottom: 4px;
    flex-wrap: wrap;
  }

  .msg-role-icon { font-size: 10px; }
  .msg-role { font-weight: 600; }

  .msg-mode-badge {
    padding: 1px 6px;
    border-radius: 4px;
    background: #312e81;
    color: #a78bfa;
    font-size: 10px;
  }
  .msg-mode-badge.badge-act {
    background: #451a03;
    color: #fbbf24;
  }

  /* ---- Thought (ReAct step) messages ---- */
  .thought-details {
    border: 1px solid #1e293b;
    border-radius: 6px;
    overflow: hidden;
  }
  .thought-summary {
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 6px 10px;
    background: #0f172a;
    cursor: pointer;
    user-select: none;
    font-size: 12px;
    color: #94a3b8;
    list-style: none;
  }
  .thought-summary::-webkit-details-marker { display: none; }
  .thought-summary::before { content: '▶'; font-size: 9px; color: #475569; }
  details[open] .thought-summary::before { content: '▼'; }
  .thought-step-badge {
    padding: 1px 6px;
    border-radius: 4px;
    background: #1e1b4b;
    color: #818cf8;
    font-size: 10px;
    font-weight: 600;
    flex-shrink: 0;
  }
  .thought-preview { color: #64748b; font-style: italic; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
  .thought-body { padding: 10px 12px; background: #0d1117; font-size: 13px; }

  /* ---- Live agent step timeline (during streaming) ---- */
  .agent-steps-live {
    display: flex;
    flex-direction: column;
    gap: 8px;
    margin-bottom: 10px;
  }
  .agent-step-item {
    border-left: 2px solid #334155;
    padding: 6px 10px;
    background: #0f172a;
    border-radius: 0 6px 6px 0;
    font-size: 12px;
  }
  .agent-step-item.step-final { border-left-color: #22c55e; }
  .step-label {
    display: inline-block;
    padding: 1px 6px;
    border-radius: 3px;
    background: #1e293b;
    color: #94a3b8;
    font-size: 10px;
    font-weight: 700;
    margin-right: 6px;
    text-transform: uppercase;
    letter-spacing: 0.05em;
  }
  .tool-label { background: #1e3a5f; color: #7dd3fc; }
  .obs-label  { background: #14532d; color: #86efac; }
  .step-thought { color: #c4b5fd; margin-bottom: 4px; }
  .step-action  { color: #7dd3fc; margin-bottom: 4px; }
  .step-input   { font-size: 11px; color: #94a3b8; background: #1e293b; padding: 1px 4px; border-radius: 3px; }
  .step-obs     { color: #86efac; }
  .step-obs-text { color: #94a3b8; font-size: 11px; }

  .msg-skill-badge {
    padding: 1px 6px;
    border-radius: 4px;
    background: #1e3a5f;
    color: #7dd3fc;
    font-size: 10px;
  }

  .msg-time {
    font-size: 10px;
    color: #64748b;
  }

  .msg-actions {
    margin-left: auto;
    display: flex;
    gap: 2px;
    opacity: 0;
    transition: opacity 0.15s;
  }
  .message:hover .msg-actions { opacity: 1; }

  .msg-action-btn {
    background: none;
    border: none;
    color: #94a3b8;
    cursor: pointer;
    font-size: 12px;
    padding: 2px 5px;
    border-radius: 4px;
    transition: all 0.15s;
  }
  .msg-action-btn:hover { background: #334155; color: #e2e8f0; }

  .msg-meta-bar {
    font-size: 10px;
    color: #64748b;
    padding: 2px 0 4px;
    border-bottom: 1px solid #1e293b;
    margin-bottom: 4px;
  }

  .msg-content {
    font-size: 14px;
    line-height: 1.6;
    color: #e2e8f0;
    word-break: break-word;
  }

  /* Markdown content styles */
  .msg-content :global(h2) { font-size: 18px; margin: 10px 0 6px; color: #f1f5f9; }
  .msg-content :global(h3) { font-size: 16px; margin: 8px 0 4px; color: #f1f5f9; }
  .msg-content :global(h4) { font-size: 14px; margin: 6px 0 3px; color: #f1f5f9; font-weight: 600; }

  .msg-content :global(pre) {
    background: #0f172a;
    border: 1px solid #334155;
    border-radius: 6px;
    padding: 10px;
    font-size: 12px;
    overflow-x: auto;
    font-family: 'SF Mono', 'Fira Code', 'Cascadia Code', monospace;
    white-space: pre-wrap;
    word-break: break-word;
    color: #cbd5e1;
    margin: 6px 0;
  }

  .msg-content :global(code) {
    background: #1e293b;
    padding: 1px 5px;
    border-radius: 3px;
    font-size: 13px;
    font-family: 'SF Mono', 'Fira Code', 'Cascadia Code', monospace;
    color: #f0abfc;
  }
  .msg-content :global(pre code) {
    background: none;
    padding: 0;
    color: #cbd5e1;
  }

  .msg-content :global(strong) { color: #f1f5f9; }
  .msg-content :global(em) { color: #c7d2fe; }
  .msg-content :global(del) { color: #94a3b8; text-decoration: line-through; }
  .msg-content :global(ul) { padding-left: 18px; margin: 4px 0; }
  .msg-content :global(ol) { padding-left: 18px; margin: 4px 0; }
  .msg-content :global(li) { margin-bottom: 2px; }
  .msg-content :global(a) { color: #818cf8; text-decoration: underline; }
  .msg-content :global(hr) { border: none; border-top: 1px solid #334155; margin: 8px 0; }

  /* Code block wrapper with language label and copy button */
  .msg-content :global(.code-block-wrapper) {
    position: relative;
    margin: 8px 0;
    background: #0f172a;
    border: 1px solid #334155;
    border-radius: 8px;
    overflow: hidden;
  }
  .msg-content :global(.code-block-wrapper .code-block) {
    border: none;
    border-radius: 0;
    margin: 0;
  }
  .msg-content :global(.code-lang) {
    position: absolute;
    top: 6px;
    left: 12px;
    font-size: 10px;
    color: #94a3b8;
    font-family: inherit;
    text-transform: uppercase;
    letter-spacing: 0.5px;
  }
  .msg-content :global(.code-copy-btn) {
    position: absolute;
    top: 4px;
    right: 6px;
    padding: 3px 10px;
    background: #334155;
    border: none;
    border-radius: 4px;
    color: #e2e8f0;
    font-size: 11px;
    cursor: pointer;
    transition: background 0.15s;
  }
  .msg-content :global(.code-copy-btn:hover) {
    background: #6366f1;
  }

  /* Markdown tables */
  .msg-content :global(.table-wrapper) {
    overflow-x: auto;
    margin: 8px 0;
    border-radius: 6px;
    border: 1px solid #334155;
  }
  .msg-content :global(table) {
    width: 100%;
    border-collapse: collapse;
    font-size: 13px;
  }
  .msg-content :global(th) {
    background: #1e293b;
    padding: 8px 12px;
    text-align: left;
    font-weight: 600;
    color: #e2e8f0;
    border-bottom: 2px solid #334155;
    white-space: nowrap;
  }
  .msg-content :global(td) {
    padding: 6px 12px;
    border-bottom: 1px solid #1e293b;
    color: #cbd5e1;
  }
  .msg-content :global(tr:last-child td) { border-bottom: none; }
  .msg-content :global(tr:hover td) { background: #1e293b44; }

  /* Streaming message */
  .streaming-msg {
    border-left: 3px solid #6366f1;
  }

  /* Thinking indicator */
  .thinking-indicator {
    display: flex;
    align-items: center;
    gap: 10px;
    padding: 6px 0;
  }
  .thinking-spinner {
    width: 16px;
    height: 16px;
    border: 2px solid #334155;
    border-top-color: #818cf8;
    border-radius: 50%;
    animation: spin 0.8s linear infinite;
    flex-shrink: 0;
  }
  .thinking-text {
    font-size: 13px;
    color: #94a3b8;
    font-style: italic;
    animation: fadeInStep 0.3s ease-in;
  }
  .elapsed-badge {
    font-size: 11px;
    color: #64748b;
    font-variant-numeric: tabular-nums;
    min-width: 28px;
    flex-shrink: 0;
  }
  .stop-btn {
    background: #7f1d1d;
    border: 1px solid #991b1b;
    color: #fecaca;
    font-size: 11px;
    font-weight: 600;
    padding: 3px 10px;
    border-radius: 5px;
    cursor: pointer;
    transition: all 0.15s;
    flex-shrink: 0;
    letter-spacing: 0.02em;
  }
  .stop-btn:hover {
    background: #991b1b;
    border-color: #b91c1c;
    color: #fff;
  }
  .response-time-bar {
    text-align: center;
    font-size: 11px;
    color: #64748b;
    padding: 2px 0 6px;
  }
  @keyframes spin {
    to { transform: rotate(360deg); }
  }
  @keyframes fadeInStep {
    from { opacity: 0; transform: translateY(4px); }
    to { opacity: 1; transform: translateY(0); }
  }

  .send-spin {
    display: inline-block;
    animation: spin 1s linear infinite;
  }

  /* ---- Input ---- */
  .input-area {
    padding: 12px 16px 16px;
    border-top: 1px solid #1e293b;
    flex-shrink: 0;
    transition: background 0.15s;
  }
  .input-area.drag-over {
    background: rgba(99, 102, 241, 0.08);
    border-top-color: #6366f1;
  }
  .input-area.drag-over .input-wrapper {
    border-color: #6366f1;
    box-shadow: 0 0 0 2px rgba(99,102,241,0.25);
  }

  .input-wrapper {
    display: flex;
    align-items: flex-end;
    background: #1e293b;
    border: 1px solid #334155;
    border-radius: 12px;
    padding: 4px;
    transition: border-color 0.15s;
  }
  .input-wrapper:focus-within { border-color: #6366f1; }

  .input-wrapper textarea {
    flex: 1;
    background: transparent;
    border: none;
    color: #e2e8f0;
    font-size: 14px;
    padding: 10px 12px;
    resize: none;
    outline: none;
    font-family: inherit;
    max-height: 200px;
    min-height: 20px;
    line-height: 1.5;
    overflow-y: auto;
  }

  .send-btn {
    width: 36px;
    height: 36px;
    border-radius: 8px;
    border: none;
    background: #6366f1;
    color: #fff;
    font-size: 18px;
    cursor: pointer;
    display: flex;
    align-items: center;
    justify-content: center;
    transition: background 0.15s;
    flex-shrink: 0;
  }
  .send-btn:hover:not(:disabled) { background: #818cf8; }
  .send-btn:disabled { opacity: 0.4; cursor: default; }

  .input-hint {
    font-size: 11px;
    color: #64748b;
    margin-top: 6px;
    text-align: center;
    display: flex;
    justify-content: center;
    align-items: center;
    gap: 12px;
  }
  .token-counter {
    color: #38bdf8;
    font-weight: 500;
    font-size: 11px;
  }

  /* ---- Scrollbar ---- */
  .messages-area::-webkit-scrollbar,
  .session-list::-webkit-scrollbar {
    width: 12px;
    background: #0b1120;
  }
  .messages-area::-webkit-scrollbar-track,
  .session-list::-webkit-scrollbar-track {
    background: #111827;
    border-radius: 6px;
    border: 1px solid #1e293b;
  }
  .messages-area::-webkit-scrollbar-thumb,
  .session-list::-webkit-scrollbar-thumb {
    background: linear-gradient(180deg, #5b7094, #3e5577);
    border-radius: 6px;
    border: 2px solid #111827;
    min-height: 40px;
  }
  .messages-area::-webkit-scrollbar-thumb:hover,
  .session-list::-webkit-scrollbar-thumb:hover {
    background: linear-gradient(180deg, #7d9dc0, #5b7094);
  }

  /* ---- Attachments on messages ---- */
  .msg-attachments {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
    margin-top: 8px;
  }

  .attachment-chip {
    display: flex;
    align-items: center;
    gap: 4px;
    padding: 4px 10px;
    background: #0f172a;
    border: 1px solid #334155;
    border-radius: 6px;
    font-size: 12px;
    color: #94a3b8;
  }

  .att-icon { font-size: 14px; }
  .att-name { color: #e2e8f0; max-width: 150px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .att-size { color: #64748b; font-size: 10px; }

  /* ---- Pending attachments bar ---- */
  .pending-attachments {
    display: flex;
    gap: 8px;
    padding: 8px 0;
    overflow-x: auto;
    flex-wrap: wrap;
  }

  .pending-att {
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 6px 10px;
    background: #1e293b;
    border: 1px solid #334155;
    border-radius: 8px;
    position: relative;
  }

  .att-preview-img {
    width: 40px;
    height: 40px;
    border-radius: 4px;
    object-fit: cover;
  }

  .att-preview-icon {
    font-size: 24px;
    width: 40px;
    text-align: center;
  }

  .att-info {
    display: flex;
    flex-direction: column;
    gap: 1px;
  }
  .att-info .att-name {
    font-size: 12px;
    color: #e2e8f0;
    max-width: 120px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .att-info .att-size { font-size: 10px; color: #64748b; }

  .att-remove {
    background: none;
    border: none;
    color: #94a3b8;
    cursor: pointer;
    font-size: 12px;
    padding: 0 2px;
    border-radius: 3px;
  }
  .att-remove:hover { color: #fca5a5; background: #7f1d1d; }

  /* ---- Attach button ---- */
  .attach-btn {
    background: none;
    border: none;
    font-size: 20px;
    cursor: pointer;
    padding: 6px 8px;
    border-radius: 6px;
    color: #94a3b8;
    transition: all 0.15s;
    flex-shrink: 0;
  }
  .attach-btn:hover:not(:disabled) { color: #e2e8f0; background: #334155; }
  .attach-btn:disabled { opacity: 0.4; cursor: default; }

  /* ---- Mic button ---- */
  .mic-btn {
    background: none;
    border: none;
    font-size: 18px;
    cursor: pointer;
    padding: 6px 8px;
    border-radius: 6px;
    color: #94a3b8;
    transition: all 0.15s;
    flex-shrink: 0;
  }
  .mic-btn:hover:not(:disabled) { color: #e2e8f0; background: #334155; }
  .mic-btn:disabled { opacity: 0.4; cursor: default; }
  .mic-btn.recording {
    color: #f87171;
    animation: pulse-mic 1s ease-in-out infinite;
  }
  @keyframes pulse-mic {
    0%, 100% { opacity: 1; transform: scale(1); }
    50% { opacity: 0.6; transform: scale(1.15); }
  }
  .mic-error { color: #f87171; font-size: 11px; }
  .mic-btn.unavailable { opacity: 0.45; cursor: not-allowed; }

  /* ---- TTS button active state ---- */
  .msg-action-btn.tts-playing { color: #34d399; }

  /* ---- Smart Router Banner (auto-detected media intent) ---- */
  .router-banner {
    display: flex;
    flex-direction: column;
    border: 1px solid #334155;
    border-radius: 8px;
    margin: 0 8px 6px;
    background: #0f172a;
    animation: router-slide-in 0.25s ease;
    overflow: hidden;
  }
  @keyframes router-slide-in {
    from { opacity: 0; max-height: 0; margin-bottom: 0; }
    to { opacity: 1; max-height: 200px; margin-bottom: 6px; }
  }
  .router-banner.router-image { border-color: #7c3aed44; background: linear-gradient(135deg, #0f172a 0%, #1e1045 100%); }
  .router-banner.router-video { border-color: #ec489944; background: linear-gradient(135deg, #0f172a 0%, #2a0a1e 100%); }
  .router-banner.router-audio { border-color: #10b98144; background: linear-gradient(135deg, #0f172a 0%, #0a2018 100%); }
  .router-banner.router-docx { border-color: #3b82f644; background: linear-gradient(135deg, #0f172a 0%, #0a1a3e 100%); }
  .router-banner.router-pptx { border-color: #f9731644; background: linear-gradient(135deg, #0f172a 0%, #2a1a0a 100%); }
  .router-banner-main {
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 7px 12px;
    flex-wrap: wrap;
  }
  .router-intent-icon { font-size: 16px; flex-shrink: 0; }
  .router-intent-label {
    font-size: 12px;
    font-weight: 600;
    color: #e2e8f0;
    white-space: nowrap;
  }
  .router-confidence {
    font-size: 10px;
    color: #64748b;
    background: #1e293b;
    padding: 1px 5px;
    border-radius: 4px;
    white-space: nowrap;
  }
  .router-model-select {
    background: #1e293b;
    border: 1px solid #334155;
    border-radius: 5px;
    color: #c7d2fe;
    font-size: 11px;
    padding: 3px 6px;
    cursor: pointer;
    max-width: 220px;
    flex: 1;
    min-width: 120px;
  }
  .router-model-select:focus { outline: none; border-color: #6366f1; }
  .router-llm-note {
    font-size: 11px;
    color: #94a3b8;
    font-style: italic;
  }
  .router-doc-hint {
    font-size: 11px;
    color: #94a3b8;
    font-style: italic;
  }
  .router-no-models {
    font-size: 11px;
    color: #fbbf24;
    flex: 1;
  }
  .router-opts-btn {
    background: none;
    border: 1px solid transparent;
    border-radius: 4px;
    color: #64748b;
    cursor: pointer;
    font-size: 14px;
    padding: 2px 5px;
    transition: all 0.15s;
  }
  .router-opts-btn:hover { color: #e2e8f0; background: #1e293b; }
  .router-opts-btn.active { color: #a78bfa; border-color: #334155; background: #1e293b; }
  .router-dismiss {
    background: none;
    border: none;
    color: #475569;
    cursor: pointer;
    font-size: 13px;
    padding: 2px 4px;
    transition: color 0.15s;
  }
  .router-dismiss:hover { color: #f87171; }
  .router-opts {
    display: flex;
    gap: 12px;
    flex-wrap: wrap;
    padding: 6px 12px 8px;
    border-top: 1px solid #1e293b;
  }
  .router-opts label {
    display: flex;
    flex-direction: column;
    gap: 3px;
    font-size: 11px;
    color: #64748b;
  }
  .router-opts select {
    background: #1e293b;
    border: 1px solid #334155;
    border-radius: 4px;
    color: #e2e8f0;
    font-size: 12px;
    padding: 3px 6px;
  }

  /* ---- Media blocks in messages ---- */
  :global(.media-block) {
    margin: 8px 0;
    border-radius: 8px;
    overflow: hidden;
    max-width: 100%;
  }
  :global(.media-image) {
    max-width: 100%;
    max-height: 480px;
    border-radius: 8px;
    display: block;
    border: 1px solid #334155;
  }
  :global(.media-audio) {
    width: 100%;
    max-width: 400px;
    border-radius: 6px;
  }
  :global(.media-video) {
    max-width: 100%;
    max-height: 360px;
    border-radius: 8px;
    border: 1px solid #334155;
  }
</style>
