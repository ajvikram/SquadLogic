<script lang="ts">
  let activeSection = '';
  let searchQuery = '';

  interface Section {
    id: string;
    title: string;
    icon: string;
    content: string;
    subsections?: { id: string; title: string; content: string }[];
  }

  const sections: Section[] = [
    {
      id: 'getting-started',
      title: 'Getting Started',
      icon: '🚀',
      content: `SquadLogic is a desktop AI-powered engineering assistant that brings together your Kubernetes clusters, databases, GitHub repos, Jira projects, Confluence wikis, metrics, and APIs into a single intelligent workspace.`,
      subsections: [
        {
          id: 'setup-wizard',
          title: 'Setup Wizard',
          content: `On first launch, the <strong>Setup Wizard</strong> guides you through 5 steps:

<table>
<tr><th>Step</th><th>What to configure</th></tr>
<tr><td><strong>1. LLM</strong></td><td>Choose your AI provider — OpenAI, Azure OpenAI, Ollama, Anthropic, or Custom. Provide API key and optional base URL.</td></tr>
<tr><td><strong>2. Proxy</strong></td><td>Corporate proxy URL and whether to skip TLS verification. Leave blank if not behind a proxy.</td></tr>
<tr><td><strong>3. Auth</strong></td><td>Configure authentication for your integrations (Entra ID, Keycloak, etc.) if required.</td></tr>
<tr><td><strong>4. Credentials</strong></td><td>Add your first credentials to the encrypted vault (API keys, tokens, passwords).</td></tr>
<tr><td><strong>5. Data Dir</strong></td><td>Choose where SquadLogic stores data (default: <code>~/.squad_logic</code>).</td></tr>
</table>

You can skip steps and configure them later from <strong>Settings</strong>.`
        },
        {
          id: 'first-launch',
          title: 'First Launch',
          content: `After setup, SquadLogic opens to the <strong>Dashboard</strong>. The sidebar on the left provides access to all panels. Your configuration is saved to <code>~/.squad_logic/config.json</code>.`
        }
      ]
    },
    {
      id: 'navigation',
      title: 'Navigation',
      icon: '🧭',
      content: `The sidebar organizes all views into 6 groups. Click any item to switch. Groups can be expanded or collapsed.

<strong>Main:</strong>
<table>
<tr><th>Panel</th><th>Description</th></tr>
<tr><td><strong>Dashboard</strong></td><td>Real-time overview of agents, events, and investigations</td></tr>
<tr><td><strong>Chat</strong></td><td>AI assistant with multi-skill context</td></tr>
</table>

<strong>Visualize:</strong>
<table>
<tr><th>Panel</th><th>Description</th></tr>
<tr><td><strong>Flow Graph</strong></td><td>Visual execution flow of agent workflows</td></tr>
<tr><td><strong>Mind Map</strong></td><td>Hierarchical exploration of integrations and workflows</td></tr>
</table>

<strong>Automation:</strong>
<table>
<tr><th>Panel</th><th>Description</th></tr>
<tr><td><strong>Agents</strong></td><td>Monitor and manage all 10 agents</td></tr>
<tr><td><strong>Investigations</strong></td><td>Agent-driven task execution dashboard</td></tr>
<tr><td><strong>Workflows</strong></td><td>Define and run parameterized or visual workflows</td></tr>
</table>

<strong>Discover:</strong>
<table>
<tr><th>Panel</th><th>Description</th></tr>
<tr><td><strong>Discovery</strong></td><td>Web app UI discovery — crawl, element detection, test generation</td></tr>
<tr><td><strong>Data Explorer</strong></td><td>Code search and database explorer with AI features</td></tr>
<tr><td><strong>PR Impact</strong></td><td>Pull request blast radius analysis</td></tr>
<tr><td><strong>Kubernetes</strong></td><td>Full Kubernetes resource management console</td></tr>
<tr><td><strong>K8s Logs</strong></td><td>Kubernetes pod log explorer</td></tr>
</table>

<strong>Operate:</strong>
<table>
<tr><th>Panel</th><th>Description</th></tr>
<tr><td><strong>Sprint Board</strong></td><td>Kanban-style Jira sprint board</td></tr>
<tr><td><strong>CI/CD Pipelines</strong></td><td>GitHub Actions workflow run dashboard</td></tr>
<tr><td><strong>Test Cases</strong></td><td>Aggregate test results summary</td></tr>
<tr><td><strong>Test Suites</strong></td><td>Full-featured test suite management and execution</td></tr>
<tr><td><strong>Incidents</strong></td><td>Unified incident tracker from K8s and Jira</td></tr>
<tr><td><strong>Team Metrics</strong></td><td>Cross-platform velocity and health metrics</td></tr>
</table>

<strong>Configure:</strong>
<table>
<tr><th>Panel</th><th>Description</th></tr>
<tr><td><strong>Credentials</strong></td><td>Encrypted credential vault manager</td></tr>
<tr><td><strong>Skills</strong></td><td>Create, generate, and manage reusable skills</td></tr>
<tr><td><strong>Settings</strong></td><td>Full application configuration</td></tr>
<tr><td><strong>User Guide</strong></td><td>This documentation</td></tr>
</table>`
    },
    {
      id: 'personas',
      title: 'Personas',
      icon: '👤',
      content: `SquadLogic adapts the sidebar to your role using <strong>Personas</strong>. Click the persona selector at the top of the sidebar to switch.

<table>
<tr><th>Persona</th><th>Sidebar Views</th></tr>
<tr><td><strong>All</strong></td><td>Every panel — full access</td></tr>
<tr><td><strong>Developer</strong></td><td>Dashboard, Chat, Flow, Mind Map, Agents, Investigations, Workflows, Discovery, Data Explorer, PR Impact, K8s, Logs, CI/CD, Test Cases, Test Suites, Metrics + Configure</td></tr>
<tr><td><strong>Tester</strong></td><td>Dashboard, Chat, Flow, Investigations, Workflows, Discovery, Data Explorer, PR Impact, K8s, Logs, Test Cases, Test Suites, Metrics + Configure</td></tr>
<tr><td><strong>Scrum Master</strong></td><td>Dashboard, Chat, Flow, Mind Map, Workflows, Discovery, Sprint Board, Test Cases, Incidents, Metrics + Configure</td></tr>
<tr><td><strong>DevOps</strong></td><td>Dashboard, Chat, Flow, Mind Map, Agents, Investigations, Workflows, Discovery, Data Explorer, PR Impact, K8s, Logs, CI/CD, Incidents, Metrics + Configure</td></tr>
<tr><td><strong>Tech Lead</strong></td><td>All panels — same as "All"</td></tr>
<tr><td><strong>Product Owner</strong></td><td>Dashboard, Chat, Mind Map, Workflows, Discovery, Sprint Board, Incidents, Metrics + Configure</td></tr>
</table>

Persona selection is saved per session. The <strong>Configure</strong> group (Credentials, Skills, Settings, Guide) is always visible.`
    },
    {
      id: 'dashboard',
      title: 'Dashboard',
      icon: '◉',
      content: `The Dashboard provides a real-time overview of your workspace:

<ul>
<li><strong>Agent Status</strong> — Health and activity indicators for all 10 agents</li>
<li><strong>Active Investigations</strong> — Currently running investigation tasks</li>
<li><strong>Recent Events</strong> — Live event stream from agents (discoveries, errors, completions)</li>
<li><strong>Quick Stats</strong> — Resource counts and connection status summaries</li>
</ul>

Events update automatically as agents work.`
    },
    {
      id: 'chat',
      title: 'Chat',
      icon: '◆',
      content: `The <strong>Chat</strong> panel is your primary interface for interacting with SquadLogic's AI. It uses an LLM backed by live data from your configured integrations.`,
      subsections: [
        {
          id: 'chat-sessions',
          title: 'Sessions',
          content: `<ul>
<li><strong>New Session</strong> — Click <strong>+</strong> to create a new chat session. Each session has its own message history and skill selections.</li>
<li><strong>Session List</strong> — All sessions appear in the left sidebar of the Chat panel. Click to switch.</li>
<li><strong>Search</strong> — Filter sessions by name or content.</li>
<li>Sessions are persisted to disk and survive app restarts.</li>
</ul>`
        },
        {
          id: 'chat-skills',
          title: 'Skills',
          content: `Skills determine what live context the AI has access to. Toggle skills ON/OFF per session:

<table>
<tr><th>Skill</th><th>What it provides</th></tr>
<tr><td><strong>Kubernetes</strong></td><td>Namespaces, pods, deployments, services, logs, events from your cluster</td></tr>
<tr><td><strong>Database</strong></td><td>Connection info, table schemas, and ability to run read-only SQL queries</td></tr>
<tr><td><strong>GitHub</strong></td><td>Repository info, branches, open issues, pull requests, recent commits</td></tr>
<tr><td><strong>Jira</strong></td><td>Project list, issue search, sprint data, bug tracking</td></tr>
<tr><td><strong>Confluence</strong></td><td>Wiki spaces, page search, knowledge base content</td></tr>
<tr><td><strong>API</strong></td><td>REST/gRPC endpoint testing, health checks</td></tr>
<tr><td><strong>Security</strong></td><td>Security scanning — headers, TLS, secrets exposure, vulnerabilities</td></tr>
<tr><td><strong>Metrics</strong></td><td>Prometheus queries, dashboards, alerting rules</td></tr>
<tr><td><strong>General</strong></td><td>General engineering knowledge (no live data fetch)</td></tr>
</table>

<strong>How skill selection works:</strong>
<ul>
<li>If <strong>no skills are toggled</strong>, a new session activates <strong>all skills</strong> by default.</li>
<li>If you toggle specific skills, <strong>only those skills</strong> fetch live context.</li>
<li>When a skill is active and you have <strong>multiple instances</strong> of that resource (e.g. 3 Jira projects), the chat queries <strong>all instances</strong> of that type and labels results by instance name.</li>
<li>The system prompt always lists all configured resource instances so the AI knows what's available.</li>
</ul>`
        },
        {
          id: 'chat-ask',
          title: 'Ask Mode',
          content: `The default mode. Type your question and the assistant responds using:

<ol>
<li><strong>Live context</strong> — Pre-fetched data from active skills (schemas, pods, issues, etc.)</li>
<li><strong>Skill actions</strong> — If your question implies data retrieval (e.g. "show me all open bugs"), the system generates and executes live queries (SQL, GitHub API, Jira search) <em>before</em> sending to the LLM.</li>
<li><strong>LLM reasoning</strong> — The model synthesizes the live data into a natural-language answer with markdown formatting, tables, and code blocks.</li>
</ol>

<strong>Examples:</strong>
<ul>
<li>"What pods are failing in the staging namespace?"</li>
<li>"Show me open Jira bugs assigned to me"</li>
<li>"How many rows are in the users table?"</li>
<li>"List recent commits on the main branch"</li>
<li>"Search Confluence for deployment runbook"</li>
</ul>`
        },
        {
          id: 'chat-deepresearch',
          title: 'Deep Research Mode',
          content: `Click the mode toggle to switch to <strong>Deep Research</strong> (Plan mode). This mode performs a multi-step investigation:

<ol>
<li>The LLM generates a <strong>research plan</strong> with steps mapped to skills</li>
<li>Each step is executed in sequence (Jira search → GitHub check → DB query → etc.)</li>
<li>Results from all steps are combined</li>
<li>A final <strong>synthesized report</strong> is generated</li>
</ol>

Deep Research is ideal for complex questions that span multiple integrations, e.g.:
<ul>
<li>"What's the current state of our Q1 release — check Jira tickets, recent commits, and deployment status?"</li>
<li>"Compare the database schema with what's documented in Confluence"</li>
</ul>`
        },
        {
          id: 'chat-attachments',
          title: 'Attachments',
          content: `You can attach files and images to messages. Attachments are stored per-message and included as context for the LLM.`
        }
      ]
    },
    {
      id: 'agents',
      title: 'Agents',
      icon: '⊡',
      content: `SquadLogic runs a fleet of <strong>10 specialized agents</strong>, each designed for a specific domain:

<table>
<tr><th>Agent</th><th>Purpose</th><th>Key Capabilities</th></tr>
<tr><td><strong>TaskMaster</strong></td><td>Project management</td><td>Creates/manages Jira issues and GitHub issues; tracks work items</td></tr>
<tr><td><strong>SecurityScanner</strong></td><td>Security auditing</td><td>Validates API security headers, CORS, CSP, TLS configuration, secret exposure</td></tr>
<tr><td><strong>APIProbe</strong></td><td>API testing</td><td>Tests REST and GraphQL endpoints; measures latency and response validation</td></tr>
<tr><td><strong>DataTrace</strong></td><td>Database verification</td><td>Runs read-only SQL queries across 5 database drivers; compares data, validates schemas</td></tr>
<tr><td><strong>MetricsCollector</strong></td><td>Metrics analysis</td><td>Gathers Prometheus metrics; correlates alerts with infrastructure events</td></tr>
<tr><td><strong>TestRunner</strong></td><td>Acceptance testing</td><td>Executes HTTP acceptance tests with LLM-assisted result validation</td></tr>
<tr><td><strong>OpsGuard</strong></td><td>K8s monitoring</td><td>Monitors pods, deployments, services; analyzes logs; checks cluster health</td></tr>
<tr><td><strong>EnvManager</strong></td><td>Environment health</td><td>Runs service health checks and readiness probes across environments</td></tr>
<tr><td><strong>UITester</strong></td><td>UI testing</td><td>Browser-based UI testing in headless or Playwright mode</td></tr>
<tr><td><strong>SkillBuilder</strong></td><td>Meta-agent</td><td>Generates reusable skills by analyzing patterns in agent activities</td></tr>
</table>

Go to <strong>Settings → Agents</strong> to toggle individual agents ON or OFF. Disabled agents don't consume resources or execute investigations.`
    },
    {
      id: 'investigations',
      title: 'Investigations',
      icon: '⊞',
      content: `The <strong>Investigations</strong> panel is where agent-driven tasks are executed and tracked.

<ul>
<li><strong>Start an investigation</strong> — Define a task (e.g. "Check the health of all staging services") and assign it to one or more agents.</li>
<li><strong>Live progress</strong> — See each agent's status, output, and timing as they work.</li>
<li><strong>Results</strong> — Investigation findings are displayed with structured output, markdown formatting, and actionable recommendations.</li>
</ul>

Investigations can be triggered from the Dashboard or directly from the Investigations panel.`
    },
    {
      id: 'discovery',
      title: 'Discovery',
      icon: '⊜',
      content: `The <strong>Discovery</strong> panel lets you crawl and discover web application pages, interactive elements, and auto-generate test cases — with full support for SSO-protected and single-page applications (React, Angular, Vue).`,
      subsections: [
        {
          id: 'discovery-wizard',
          title: 'Discovery Wizard',
          content: `The discovery flow is a guided 5-step wizard:

<table>
<tr><th>Step</th><th>What Happens</th></tr>
<tr><td><strong>1. Configure</strong></td><td>Enter the base URL, choose source type (Web App or Confluence), set authentication, and max pages to crawl</td></tr>
<tr><td><strong>2. Crawl</strong></td><td>The crawler visits pages under your base URL, discovering links and SPA routes</td></tr>
<tr><td><strong>3. Select Pages</strong></td><td>Review discovered pages with screenshots and element counts — select which pages to analyze deeper</td></tr>
<tr><td><strong>4. Element Discovery</strong></td><td>Deep element discovery runs on all selected pages in a <strong>single browser session</strong> (one SSO login)</td></tr>
<tr><td><strong>5. Review & Save</strong></td><td>Review discovered elements and auto-generated test cases, then save the discovery</td></tr>
</table>`
        },
        {
          id: 'discovery-auth',
          title: 'Authentication Options',
          content: `Discovery supports 5 authentication strategies:

<table>
<tr><th>Strategy</th><th>When to Use</th><th>Fields</th></tr>
<tr><td><strong>None</strong></td><td>Public websites</td><td>—</td></tr>
<tr><td><strong>SSO Form Login</strong></td><td>Enterprise apps with Microsoft Entra, PingFederate, Okta, ADFS, Keycloak</td><td>Login URL, Username, Password, optional field selectors</td></tr>
<tr><td><strong>Cookie</strong></td><td>Copy a session cookie from your browser</td><td>Cookie Name, Cookie Value, Cookie Domain</td></tr>
<tr><td><strong>Bearer Token</strong></td><td>API-based auth with a JWT or access token</td><td>Bearer Token</td></tr>
<tr><td><strong>Basic Auth</strong></td><td>HTTP Basic authentication</td><td>Username, Password</td></tr>
</table>

<strong>SSO Form Login</strong> handles complex federated flows automatically:
<ul>
<li><strong>Phase 1</strong> — Fills username (and password if visible on the same page)</li>
<li><strong>Phase 2</strong> — Clicks submit/next and follows cross-domain redirects (Entra → PingFederate, etc.)</li>
<li><strong>Phase 3</strong> — Detects new password fields on the identity provider page and completes login</li>
<li>Handles "Stay signed in?" prompts and multi-step redirect chains</li>
</ul>

<strong>Show Browser</strong> — Check this option to watch the login flow live in a visible browser window (non-headless mode). Useful for debugging SSO issues.`
        },
        {
          id: 'discovery-crawl',
          title: 'Crawl & SPA Route Discovery',
          content: `The crawler goes beyond simple link-following to discover pages in modern single-page applications:

<strong>Standard crawl:</strong>
<ul>
<li>Follows <code>&lt;a href&gt;</code> links within the base URL path</li>
<li>Extracts <code>[routerLink]</code>, <code>[ng-href]</code>, <code>[data-href]</code>, <code>[to]</code> attributes</li>
<li>Stays within the base URL path prefix (e.g. only pages under <code>/myapp/portal/</code>)</li>
</ul>

<strong>SPA route discovery (React, Angular, Vue):</strong>
<ul>
<li><strong>Click-based discovery</strong> — After visiting each page, clicks navigation elements (sidebar links, menu items, tabs, role=menuitem, routerLink elements) and records any new pages that appear. Pages are captured <strong>immediately when rendered</strong>, not deferred</li>
<li><strong>JS bundle route extraction</strong> — Intercepts JavaScript bundle responses and scans for route patterns (<code>path: "/foo"</code>, <code>routerLink="/bar"</code>, <code>navigate("/baz")</code>, etc.)</li>
<li><strong>History API monitoring</strong> — Patches <code>history.pushState</code> and <code>replaceState</code> to capture programmatic SPA navigations</li>
<li><strong>Hash-based routing</strong> — Supports both path-based (<code>/app/page1</code>) and hash-based (<code>#/page1</code>) SPA routing</li>
</ul>

<strong>Per-page data captured:</strong>
<ul>
<li>URL, path, title, screenshot</li>
<li>Interactive elements — buttons, inputs, forms, tabs, panels, navigation, menus, modals</li>
<li>Links to other pages</li>
</ul>`
        },
        {
          id: 'discovery-elements',
          title: 'Element Discovery',
          content: `After selecting pages from the crawl results, element discovery runs a deep scan on each page:

<ul>
<li>Discovers <strong>all interactive elements</strong> — inputs, buttons, selects, textareas, forms, links</li>
<li>Detects <strong>ARIA roles</strong> — button, tab, tabpanel, dialog, navigation, menu, menuitem</li>
<li>Finds <strong>UI components</strong> — panels, cards, toolbars, sidebars, modals, nav/header/footer/aside/section</li>
<li>Captures element metadata — tag, type, id, name, classes, text, href, placeholder, selector</li>
</ul>

<strong>Session reuse:</strong> When multiple pages are selected, element discovery uses a <strong>single browser session with one SSO login</strong>. The browser navigates to each page sequentially, so you don't pay the login cost per page.

After element discovery completes, test cases are automatically generated from the discovered elements.`
        },
        {
          id: 'discovery-confluence',
          title: 'Confluence Discovery',
          content: `Instead of crawling a web app, you can discover Confluence wiki pages:

<ol>
<li>Set Source Type to <strong>Confluence</strong></li>
<li>Enter the Confluence base URL and Space Key</li>
<li>The crawler uses the Confluence REST API for reliable page discovery</li>
</ol>

Requires a Confluence API client configured in <strong>Settings → Integrations</strong>.`
        }
      ]
    },
    {
      id: 'workflows',
      title: 'Workflows',
      icon: '⟐',
      content: `Workflows are reusable, multi-step procedures that orchestrate agents and actions. SquadLogic supports two approaches: <strong>template workflows</strong> (parameterized) and the <strong>visual drag-and-drop builder</strong>.`,
      subsections: [
        {
          id: 'workflows-template',
          title: 'Template Workflows',
          content: `<ol>
<li>Navigate to <strong>Workflows</strong> panel</li>
<li>Click <strong>New Workflow</strong></li>
<li>Define steps — each step specifies an agent, action, and parameters</li>
<li>Set category: <code>e2e</code>, <code>api</code>, <code>smoke</code>, <code>security</code>, or <code>custom</code></li>
<li>Define parameters (e.g. environment: <code>dev</code>/<code>staging</code>/<code>prod</code>)</li>
</ol>

<strong>Running:</strong> Select a workflow → Click <strong>Run</strong> → Choose parameter values → Watch step-by-step execution.

<strong>Example — "API Smoke Test":</strong>
<ol>
<li><code>EnvManager</code> → Check service health</li>
<li><code>APIProbe</code> → Test critical endpoints</li>
<li><code>SecurityScanner</code> → Validate headers</li>
<li><code>TaskMaster</code> → File Jira if failures found</li>
</ol>`
        },
        {
          id: 'workflows-builder',
          title: 'Visual Workflow Builder',
          content: `The <strong>Visual Builder</strong> provides a drag-and-drop canvas for composing workflows without writing YAML.

<strong>How to use:</strong>
<ol>
<li>Click <strong>Visual Builder</strong> tab in the Workflows panel</li>
<li>Drag blocks from the <strong>Step Palette</strong> onto the canvas</li>
<li>Arrange steps by dragging — they snap to a grid and auto-connect</li>
<li>Click a step to open the <strong>Properties Panel</strong></li>
<li>Configure agent, action, parameters, and assertions per step</li>
<li>Click <strong>Save</strong> to save as a custom workflow</li>
</ol>

<strong>Step Palette — 17 blocks across 6 categories:</strong>
<table>
<tr><th>Category</th><th>Blocks</th></tr>
<tr><td><strong>API</strong></td><td>REST Call, GraphQL, gRPC, Health Check</td></tr>
<tr><td><strong>Database</strong></td><td>SQL Query, Schema Check</td></tr>
<tr><td><strong>Kubernetes</strong></td><td>Pod Check, Deploy, Service Check</td></tr>
<tr><td><strong>Security</strong></td><td>Header Scan, TLS Check, Secret Scan</td></tr>
<tr><td><strong>Notification</strong></td><td>Slack, Email, Jira Ticket</td></tr>
<tr><td><strong>Control</strong></td><td>Wait/Delay, Condition</td></tr>
</table>`
        },
        {
          id: 'workflows-envprofiles',
          title: 'Environment Profiles',
          content: `Environment profiles define variable sets for different environments (dev, staging, prod) applied at run time.

<ul>
<li><strong>Create profiles</strong> — via the Env Profiles section in the Visual Builder properties panel</li>
<li><strong>Profile fields</strong> — Name + key-value variable pairs (e.g. <code>BASE_URL</code>, <code>DB_HOST</code>, <code>NAMESPACE</code>)</li>
<li><strong>Select at run time</strong> — Choose which profile to apply before running</li>
<li>Stored locally under <code>~/.squad_logic/env_profiles/</code></li>
</ul>`
        },
        {
          id: 'workflows-assertions',
          title: 'Assertions',
          content: `Each step can have <strong>assertions</strong> — conditions checked after the step completes.

<ul>
<li><strong>Field</strong> — The output field to check (e.g. <code>status_code</code>, <code>row_count</code>)</li>
<li><strong>Operator</strong> — <code>equals</code>, <code>not_equals</code>, <code>contains</code>, <code>greater_than</code>, <code>less_than</code>, <code>matches</code></li>
<li><strong>Expected Value</strong> — The expected result</li>
<li><strong>Fail action</strong> — <code>stop</code> (halt workflow) or <code>continue</code> (log warning and proceed)</li>
</ul>`
        },
        {
          id: 'workflows-rerun',
          title: 'Run History & Rerun',
          content: `<ul>
<li><strong>Run History</strong> tab — View all past workflow executions with status, timing, and results</li>
<li><strong>Rerun Same</strong> (▶) — Immediately re-execute with the same parameters</li>
<li><strong>Rerun with Edit</strong> (✏️) — For template workflows, opens the run form pre-filled with previous values. For visual/custom workflows, opens the Visual Builder to edit steps before re-running.</li>
</ul>`
        }
      ]
    },
    {
      id: 'skills',
      title: 'Skills Library',
      icon: '⊕',
      content: `Skills are reusable, parameterized actions that agents can execute.

<ul>
<li><strong>Browse</strong> — View all available skills with descriptions and input/output schemas</li>
<li><strong>Create</strong> — Define a new skill manually with inputs, outputs, and execution steps</li>
<li><strong>Generate</strong> — Use the AI to auto-generate a skill from a natural language description</li>
<li><strong>Execute</strong> — Run a skill directly with provided inputs and view outputs</li>
</ul>

Skills are the building blocks that agents combine during investigations and workflows.`
    },
    {
      id: 'flow-graph',
      title: 'Flow Graph',
      icon: '⟁',
      content: `The <strong>Flow Graph</strong> provides a visual DAG (directed acyclic graph) of execution flows:

<ul>
<li><strong>Nodes</strong> represent agents, skills, or steps</li>
<li><strong>Edges</strong> show data flow and execution order</li>
<li>Built with <strong>D3.js</strong> and <strong>Dagre</strong> layout</li>
<li>Automatically generated from workflow executions and investigations</li>
<li>Click nodes to see details — input data, output results, timing</li>
</ul>

Use this to understand how agents collaborate and where bottlenecks occur.`
    },
    {
      id: 'mindmap',
      title: 'Mind Map',
      icon: '⊛',
      content: `The <strong>Mind Map</strong> offers a hierarchical, interactive visualization with two tabs:

<table>
<tr><th>Tab</th><th>What It Shows</th></tr>
<tr><td><strong>Workflows</strong></td><td>All defined workflows organized by category, with steps and agents</td></tr>
<tr><td><strong>Integrations</strong></td><td>All configured resources — databases, Kubernetes, GitHub repos, Jira projects, Confluence spaces, Prometheus, Docker — with connection status and metadata</td></tr>
</table>

<ul>
<li>Click nodes to expand/collapse branches</li>
<li>Integrations tab is powered by the <strong>Discovery</strong> system — it shows real discovered metadata (tables, namespaces, repos, projects, spaces)</li>
<li>Data is lazy-loaded: discovery runs on first access and caches results</li>
</ul>`
    },
    {
      id: 'k8s-logs',
      title: 'Kubernetes Logs',
      icon: '⊟',
      content: `The <strong>K8s Logs</strong> panel provides direct access to Kubernetes pod logs:

<ul>
<li><strong>Namespace selector</strong> — Choose which namespace to view</li>
<li><strong>Pod list</strong> — See all pods with status indicators</li>
<li><strong>Log viewer</strong> — Stream and search pod logs in real-time</li>
<li><strong>LLM analysis</strong> — Optionally send logs to the AI for error analysis</li>
</ul>

Requires a valid kubeconfig and context configured in <strong>Settings → Kubernetes</strong>.`
    },
    {
      id: 'data-explorer',
      title: 'Data Explorer',
      icon: '⊠',
      content: `The <strong>Data Explorer</strong> panel combines code search and database exploration with AI-powered analysis in two tabs.`,
      subsections: [
        {
          id: 'data-explorer-code',
          title: 'Code Search',
          content: `Search your GitHub repositories directly from SquadLogic:

<ul>
<li><strong>Code Search</strong> — Search for code patterns across all configured GitHub repos</li>
<li><strong>File Search</strong> — Find files by name or path</li>
<li><strong>Repo Tree</strong> — Browse the repository file tree and view file contents</li>
<li><strong>Instance selector</strong> — Switch between configured GitHub instances</li>
</ul>`
        },
        {
          id: 'data-explorer-db',
          title: 'Database Explorer',
          content: `Connect to configured databases and explore their structure:

<ul>
<li><strong>Connection selector</strong> — Choose from configured database connections</li>
<li><strong>Schema browser</strong> — Browse databases, schemas, tables, and columns</li>
<li><strong>Query editor</strong> — Write and execute SQL queries with results in a table</li>
<li><strong>Table preview</strong> — Click any table to preview its data</li>
</ul>`
        },
        {
          id: 'data-explorer-ai',
          title: 'AI Features',
          content: `<table>
<tr><th>Feature</th><th>Description</th></tr>
<tr><td><strong>SQL Generation</strong></td><td>Describe what you want in natural language and get a SQL query</td></tr>
<tr><td><strong>Query Explanation</strong></td><td>Paste a SQL query and get a plain-English explanation</td></tr>
<tr><td><strong>Query Optimization</strong></td><td>Get performance-optimized versions of your queries</td></tr>
<tr><td><strong>Schema Analysis</strong></td><td>AI analyzes table schemas for design issues</td></tr>
<tr><td><strong>Code Review</strong></td><td>AI reviews SQL or code for bugs, security issues, best practices</td></tr>
<tr><td><strong>Test Generation</strong></td><td>Auto-generate test cases from schemas or code</td></tr>
<tr><td><strong>ER Diagrams</strong></td><td>Generate Mermaid ER diagrams from database schemas</td></tr>
<tr><td><strong>Data Lineage</strong></td><td>Trace data flow across tables and transformations</td></tr>
<tr><td><strong>Mock Data</strong></td><td>Generate realistic test data for any table</td></tr>
<tr><td><strong>Index Suggestions</strong></td><td>AI recommends indexes based on query patterns</td></tr>
</table>`
        }
      ]
    },
    {
      id: 'pr-impact',
      title: 'PR Impact Analysis',
      icon: '⊗',
      content: `The <strong>PR Impact</strong> panel analyzes the <strong>blast radius</strong> of GitHub pull requests — helping you understand the risk and scope of changes before merging.

<strong>How to use:</strong>
<ol>
<li>Select a GitHub instance from the dropdown</li>
<li>Filter PRs by state (open/closed/all) and author</li>
<li>Click <strong>Analyze</strong> on any PR to run blast radius analysis</li>
</ol>

<strong>Analysis results include:</strong>
<ul>
<li><strong>Risk level</strong> — Critical, High, Medium, or Low with color-coded indicators</li>
<li><strong>Changed files</strong> — Each file listed with its status (added, removed, modified, renamed)</li>
<li><strong>Impact summary</strong> — AI-generated assessment of the change scope</li>
</ul>`
    },
    {
      id: 'kubernetes-panel',
      title: 'Kubernetes Panel',
      icon: '☸',
      content: `The <strong>Kubernetes Panel</strong> is a comprehensive management console for your clusters.`,
      subsections: [
        {
          id: 'k8s-resources',
          title: 'Resource Management',
          content: `<ul>
<li><strong>Context & namespace switching</strong> — Select cluster context and namespace from dropdowns</li>
<li><strong>25+ resource kinds</strong> — Pods, Deployments, Services, Ingresses, ConfigMaps, Secrets, RBAC, Storage, CRDs, and more</li>
<li><strong>Pod operations</strong> — View logs, exec into containers, port forwarding</li>
<li><strong>Resource YAML</strong> — View, edit, apply, and delete resource YAML</li>
<li><strong>Deployment actions</strong> — Scale replicas, restart deployments</li>
<li><strong>Search, filter, sort</strong> — Find resources quickly across large clusters</li>
<li><strong>Auto-refresh</strong> — Resources refresh automatically on a timer</li>
</ul>`
        },
        {
          id: 'k8s-ai',
          title: 'AI Assistant',
          content: `The embedded <strong>K8s AI</strong> panel provides AI-powered Kubernetes operations:

<table>
<tr><th>Action</th><th>Description</th></tr>
<tr><td><strong>Generate YAML</strong></td><td>Describe a resource in natural language and get generated YAML</td></tr>
<tr><td><strong>Explain YAML</strong></td><td>Paste YAML and get a plain-English explanation</td></tr>
<tr><td><strong>Validate</strong></td><td>Check YAML for errors and best practices</td></tr>
<tr><td><strong>Security Scan</strong></td><td>Analyze YAML for security issues</td></tr>
<tr><td><strong>Optimize</strong></td><td>Get performance optimization suggestions</td></tr>
<tr><td><strong>Troubleshoot</strong></td><td>Diagnose issues with pods, deployments, or services</td></tr>
<tr><td><strong>Diagnose Logs</strong></td><td>Analyze pod logs with container, time-range, keyword, and trace filters</td></tr>
<tr><td><strong>Chat</strong></td><td>Free-form Kubernetes questions with cluster context</td></tr>
</table>

Generated YAML can be applied to the cluster with one click.`
        }
      ]
    },
    {
      id: 'sprint-board',
      title: 'Sprint Board',
      icon: '📋',
      content: `The <strong>Sprint Board</strong> is a Kanban-style board for Jira sprint management.

<strong>Columns:</strong> To Do → In Progress → In Review → Done

<ul>
<li><strong>Jira integration</strong> — Pulls issues directly from configured Jira instances</li>
<li><strong>Filters</strong> — Filter by project, assignee, and sprint</li>
<li><strong>Priority indicators</strong> — Color-coded priority (Highest → Lowest)</li>
<li><strong>Sprint state</strong> — Active or future sprint indicators</li>
<li><strong>Status mapping</strong> — Jira statuses auto-mapped to Kanban columns</li>
</ul>`
    },
    {
      id: 'cicd',
      title: 'CI/CD Pipelines',
      icon: '🔄',
      content: `The <strong>CI/CD</strong> panel provides a dashboard for GitHub Actions workflow runs.

<ul>
<li><strong>Run status</strong> — Color-coded indicators for success, failure, running, and cancelled</li>
<li><strong>Summary stats</strong> — Aggregate counts at the top of the panel</li>
<li><strong>Filters</strong> — Filter by status (all/failed/running/success)</li>
<li><strong>Instance selector</strong> — Switch between configured GitHub instances/repos</li>
<li><strong>Pagination</strong> — Browse through runs (25 per page)</li>
<li><strong>External links</strong> — Click to open the run in GitHub</li>
</ul>`
    },
    {
      id: 'test-manager',
      title: 'Test Manager',
      icon: '✅',
      content: `The <strong>Test Manager</strong> panel shows an aggregate summary of test results across all test suites.

<ul>
<li><strong>Total tests</strong> — Count of all test cases</li>
<li><strong>Passed / Failed / Skipped</strong> — Breakdown with counts</li>
<li><strong>Pass rate</strong> — Percentage of passing tests</li>
<li><strong>Suite list</strong> — Paginated list (20 per page) with failure highlighting</li>
</ul>

This is a read-only summary view. To manage and run test suites, use the <strong>Test Suites</strong> panel.`
    },
    {
      id: 'test-suites',
      title: 'Test Suites',
      icon: '🧪',
      content: `The <strong>Test Suites</strong> panel is the full-featured test suite management and execution center.

<ul>
<li><strong>Suite management</strong> — Create, edit, delete, and list test suites</li>
<li><strong>Suite generation</strong> — Auto-generate suites from OpenAPI/Swagger specs</li>
<li><strong>Test execution</strong> — Run suites with real-time progress and step-level results</li>
<li><strong>AI test data</strong> — Generate realistic test data with LLM model selection</li>
<li><strong>Auth configuration</strong> — Token-based authentication for test requests</li>
<li><strong>Headers & payload</strong> — Edit request headers and body per step</li>
<li><strong>K8s attachment</strong> — Attach test runs to Kubernetes clusters for context</li>
<li><strong>Run history</strong> — View detailed results from past executions</li>
<li><strong>Category filtering</strong> — Filter suites by category (e2e, api, smoke, security, custom)</li>
</ul>`
    },
    {
      id: 'incidents',
      title: 'Incidents',
      icon: '⚠️',
      content: `The <strong>Incidents</strong> panel is a unified incident tracker aggregating from multiple sources.

<strong>Sources:</strong>
<ul>
<li><strong>Kubernetes</strong> (☸) — Pod crashes, OOMKills, failed deployments, warning events</li>
<li><strong>Jira</strong> (🎫) — Bug tickets and incident issues</li>
</ul>

<strong>Features:</strong>
<ul>
<li><strong>Filters</strong> — Filter by source, cluster, Jira project, and priority</li>
<li><strong>Stats summary</strong> — Aggregate incident counts at a glance</li>
<li><strong>Type classification</strong> — Warning and Bug types with color coding</li>
<li><strong>Pagination</strong> — Browse through incidents (25 per page)</li>
</ul>`
    },
    {
      id: 'team-metrics',
      title: 'Team Metrics',
      icon: '📊',
      content: `The <strong>Team Metrics</strong> dashboard pulls cross-platform metrics from three sources:

<table>
<tr><th>Source</th><th>Metrics</th></tr>
<tr><td><strong>Jira</strong></td><td>Project velocity — sprint completion rates, issue throughput</td></tr>
<tr><td><strong>GitHub</strong></td><td>Repository activity — commits, PRs, review turnaround</td></tr>
<tr><td><strong>Kubernetes</strong></td><td>Cluster health — pod status, resource utilization, restart counts</td></tr>
</table>

Each section has its own filter dropdown for selecting specific projects, repos, or clusters.`
    },
    {
      id: 'credentials',
      title: 'Credentials',
      icon: '⊘',
      content: `The <strong>Credentials</strong> panel manages your encrypted vault at <code>~/.squad_logic/vault/</code>.

<strong>Credential Types:</strong>
<table>
<tr><th>Type</th><th>Use Case</th></tr>
<tr><td><strong>API Key</strong></td><td>REST API keys, LLM provider keys</td></tr>
<tr><td><strong>Token / PAT</strong></td><td>GitHub Personal Access Tokens, OAuth tokens</td></tr>
<tr><td><strong>Username / Password</strong></td><td>Database passwords, basic auth</td></tr>
<tr><td><strong>Connection String</strong></td><td>Full DSN strings for database connections</td></tr>
<tr><td><strong>Kubeconfig</strong></td><td>Kubernetes cluster configuration files</td></tr>
<tr><td><strong>Certificate</strong></td><td>TLS client certificates (PEM/PKCS12)</td></tr>
</table>

<strong>Key Features:</strong>
<ul>
<li><strong>AES-256-GCM encryption</strong> — All secrets encrypted at rest using a master key from the OS keychain</li>
<li><strong>Named entries</strong> — Each credential has a unique name (e.g. <code>prod-db-pass</code>, <code>github-pat</code>)</li>
<li><strong>Vault references</strong> — Throughout Settings, fields like <code>api_key_ref</code>, <code>pat_ref</code>, <code>pass_ref</code> refer to credential names in the vault</li>
<li><strong>Secret values are never displayed</strong> after creation</li>
</ul>

<strong>How vault references work:</strong> When you configure a Jira integration with <code>api_key_ref: "my-jira-token"</code>, SquadLogic looks up <code>my-jira-token</code> in the vault at runtime. This way secrets never appear in the config file.`
    },
    {
      id: 'settings',
      title: 'Settings',
      icon: '⊙',
      content: `Access all configuration via <strong>Settings</strong> (⊙ in sidebar). Settings are organized into 10 tabs.`,
      subsections: [
        {
          id: 'settings-llm',
          title: 'LLM Provider',
          content: `Configure which AI model powers the Chat and agent reasoning:

<table>
<tr><th>Provider</th><th>How to Configure</th></tr>
<tr><td><strong>OpenAI</strong></td><td>Set API Key Ref (vault credential name) and model name (default: <code>gpt-4</code>).</td></tr>
<tr><td><strong>Azure OpenAI</strong></td><td>Set Base URL (your Azure endpoint) and API Key Ref.</td></tr>
<tr><td><strong>Ollama</strong></td><td>Set Base URL (e.g. <code>http://localhost:11434</code>). No API key needed.</td></tr>
<tr><td><strong>Anthropic</strong></td><td>Set API Key Ref and model (e.g. <code>claude-3-opus</code>).</td></tr>
<tr><td><strong>Custom</strong></td><td>Set Base URL and API Key Ref for any OpenAI-compatible endpoint.</td></tr>
</table>`
        },
        {
          id: 'settings-proxy',
          title: 'Proxy',
          content: `For corporate environments behind a proxy:

<table>
<tr><th>Field</th><th>Description</th></tr>
<tr><td><strong>Proxy URL</strong></td><td>Full proxy URL (e.g. <code>http://proxy.company.com:8080</code>)</td></tr>
<tr><td><strong>Insecure Skip TLS</strong></td><td>Toggle ON if your proxy uses a self-signed certificate</td></tr>
</table>

Leave blank if you have direct internet access.`
        },
        {
          id: 'settings-auth',
          title: 'Authentication',
          content: `Configure OIDC/SSO providers for enterprise authentication:

<table>
<tr><th>Provider</th><th>Fields</th></tr>
<tr><td><strong>Microsoft Entra ID</strong></td><td>Tenant ID, Client ID, Redirect URI, Scopes</td></tr>
<tr><td><strong>Keycloak</strong></td><td>Server URL, Realm, Client ID, Redirect URI, Scopes</td></tr>
<tr><td><strong>Generic OIDC</strong></td><td>Issuer URL, Client ID, Redirect URI, Scopes</td></tr>
<tr><td><strong>Basic Auth</strong></td><td>Username, Password (vault reference recommended)</td></tr>
</table>

<strong>GitHub Authentication</strong> also appears here — sign in via Device Flow by clicking the sign-in button and entering the code at github.com/login/device.`
        },
        {
          id: 'settings-agents',
          title: 'Agents',
          content: `Toggle individual agents ON or OFF:

<ul>
<li>TestRunner, OpsGuard, DataTrace, TaskMaster, SkillBuilder</li>
<li>EnvManager, APIProbe, MetricsCollector, SecurityScanner, UITester</li>
</ul>

All agents are enabled by default. Disable agents you don't need to reduce noise and resource usage.`
        },
        {
          id: 'settings-environments',
          title: 'Environments',
          content: `Define target environments for testing and investigations:

<table>
<tr><th>Field</th><th>Description</th></tr>
<tr><td><strong>Name</strong></td><td>Environment identifier (e.g. <code>staging</code>, <code>production</code>)</td></tr>
<tr><td><strong>Description</strong></td><td>Human-readable description</td></tr>
<tr><td><strong>Variables</strong></td><td>Key-value pairs (e.g. <code>BASE_URL=https://staging.example.com</code>)</td></tr>
<tr><td><strong>Credentials</strong></td><td>List of vault credential names available in this environment</td></tr>
</table>

Add multiple environments and switch between them when running workflows.`
        },
        {
          id: 'settings-kubernetes',
          title: 'Kubernetes',
          content: `<table>
<tr><th>Field</th><th>Description</th></tr>
<tr><td><strong>Kubeconfig Path</strong></td><td>Path to kubeconfig file (default: <code>~/.kube/config</code>)</td></tr>
<tr><td><strong>Context</strong></td><td>Kubectl context to use (e.g. <code>staging-cluster</code>)</td></tr>
<tr><td><strong>Default Namespace</strong></td><td>Namespace for queries when not specified (default: <code>default</code>)</td></tr>
</table>

The OpsGuard agent and K8s Logs panel use this configuration.`
        },
        {
          id: 'settings-integrations',
          title: 'Integrations (GitHub, Jira, Confluence, etc.)',
          content: `Configure connections to external services. Each integration supports <strong>multiple instances</strong>.

<strong>GitHub:</strong>
<table>
<tr><th>Field</th><th>Description</th></tr>
<tr><td><strong>API URL</strong></td><td>GitHub API endpoint (<code>https://api.github.com</code> or GHE URL)</td></tr>
<tr><td><strong>Repo</strong></td><td>Default repository in <code>owner/repo</code> format</td></tr>
<tr><td><strong>PAT Ref</strong></td><td>Vault credential name for Personal Access Token</td></tr>
</table>

<strong>Jira:</strong>
<table>
<tr><th>Field</th><th>Description</th></tr>
<tr><td><strong>URL</strong></td><td>Jira instance URL (e.g. <code>https://company.atlassian.net</code>)</td></tr>
<tr><td><strong>Project Key</strong></td><td>Default project key (e.g. <code>PROJ</code>)</td></tr>
<tr><td><strong>Username</strong></td><td>Email address for authentication</td></tr>
<tr><td><strong>API Key Ref</strong></td><td>Vault credential name for Jira API token</td></tr>
</table>

<strong>Confluence:</strong>
<table>
<tr><th>Field</th><th>Description</th></tr>
<tr><td><strong>URL</strong></td><td>Confluence URL (e.g. <code>https://company.atlassian.net/wiki</code>)</td></tr>
<tr><td><strong>Space Key</strong></td><td>Default space key</td></tr>
<tr><td><strong>Username</strong></td><td>Email for auth (can use Jira's credentials if blank)</td></tr>
<tr><td><strong>API Key Ref</strong></td><td>Vault credential (falls back to Jira's if blank)</td></tr>
<tr><td><strong>Jira Ref</strong></td><td>Name of a Jira instance to share authentication with</td></tr>
</table>

<strong>Prometheus:</strong> URL + optional API Key Ref<br>
<strong>Docker:</strong> Docker socket host + Compose file path

Click <strong>+</strong> to add additional instances for GitHub, Jira, and Confluence.`
        },
        {
          id: 'settings-database',
          title: 'Database',
          content: `Add one or more database connections:

<table>
<tr><th>Field</th><th>Description</th></tr>
<tr><td><strong>Name</strong></td><td>Unique connection name (e.g. <code>staging-postgres</code>)</td></tr>
<tr><td><strong>Driver</strong></td><td><code>postgres</code>, <code>mysql</code>, <code>oracle</code>, <code>sqlserver</code>, or <code>sqlite3</code></td></tr>
<tr><td><strong>Host</strong></td><td>Database hostname or IP</td></tr>
<tr><td><strong>Port</strong></td><td>Port number (0 = driver default)</td></tr>
<tr><td><strong>Username</strong></td><td>Database username</td></tr>
<tr><td><strong>Pass Ref</strong></td><td>Vault credential name for the password</td></tr>
<tr><td><strong>Database</strong></td><td>Database/schema name (or Oracle service name)</td></tr>
<tr><td><strong>SSL Mode</strong></td><td><code>disable</code>, <code>prefer</code>, <code>require</code>, <code>skip-verify</code>, <code>verify-ca</code>, or <code>verify-full</code></td></tr>
<tr><td><strong>CA File</strong></td><td>Path to PEM CA certificate file (required for <code>verify-ca</code> / <code>verify-full</code>). Accepts <code>.pem</code>, <code>.crt</code>, <code>.cer</code> formats.</td></tr>
<tr><td><strong>DSN Ref</strong></td><td>Alternative — full DSN string stored in vault</td></tr>
<tr><td><strong>File Path</strong></td><td>SQLite only — path to the <code>.db</code> file</td></tr>
<tr><td><strong>Read Only</strong></td><td>Toggle ON to restrict to SELECT queries only</td></tr>
</table>

Click <strong>+ Add Connection</strong> to add more databases. Click <strong>Test Connection</strong> to verify connectivity.`
        },
        {
          id: 'settings-targets',
          title: 'Targets',
          content: `Define target services for API testing and health checks:

<table>
<tr><th>Field</th><th>Description</th></tr>
<tr><td><strong>Name</strong></td><td>Service name (e.g. <code>user-api</code>, <code>payment-service</code>)</td></tr>
<tr><td><strong>Base URL</strong></td><td>Service endpoint (e.g. <code>https://api.staging.example.com</code>)</td></tr>
<tr><td><strong>Health Path</strong></td><td>Health check endpoint (e.g. <code>/healthz</code>)</td></tr>
</table>

Used by the APIProbe and EnvManager agents.`
        },
        {
          id: 'settings-storage',
          title: 'Storage',
          content: `Configure the data directory where SquadLogic persists all data:

<ul>
<li><strong>Data Dir</strong> — Default <code>~/.squad_logic</code></li>
</ul>

Contains:
<ul>
<li><code>config.json</code> — Application configuration (no secrets)</li>
<li><code>vault/</code> — Encrypted credentials</li>
<li><code>discovery/</code> — Cached integration metadata</li>
<li><code>chat/</code> — Chat session data</li>
<li><code>skills/</code> — Saved skills definitions</li>
<li><code>workflows/</code> — Workflow definitions</li>
<li><code>env_profiles/</code> — Environment profile data</li>
</ul>`
        }
      ]
    },
    {
      id: 'multi-instance',
      title: 'Multi-Instance Resources',
      icon: '🔗',
      content: `SquadLogic supports multiple instances of the same resource type — essential for teams working across multiple repositories, Jira projects, or databases.

<strong>Supported Resources:</strong>
<table>
<tr><th>Resource</th><th>How Instances Are Configured</th></tr>
<tr><td><strong>Database</strong></td><td>Add multiple entries under Settings → Database</td></tr>
<tr><td><strong>GitHub</strong></td><td>Default repo + additional repos via <strong>+</strong> button in Settings → Integrations</td></tr>
<tr><td><strong>Jira</strong></td><td>Default instance + additional instances via <strong>+</strong> button</td></tr>
<tr><td><strong>Confluence</strong></td><td>Default instance + additional instances via <strong>+</strong> button</td></tr>
</table>

<strong>How the Chat handles multiple instances:</strong>
<ol>
<li><strong>System Prompt</strong> — The AI is told about ALL configured instances with their names and details, e.g.:<br>
<code>Jira [staging]: https://staging.atlassian.net (project: STAGE)</code><br>
<code>GitHub [frontend]: owner/frontend-app</code><br>
<code>DB [staging-pg]: postgres (host: db.staging.internal/mydb)</code></li>
<li><strong>Live Data Fetch</strong> — When a skill is active, it queries <strong>all instances</strong> of that type. Results are labeled with instance names.</li>
<li><strong>Deep Research</strong> — Each integration step runs against all instances and combines results.</li>
</ol>

<strong>Naming Instances:</strong> Use descriptive names like <code>staging-jira</code>, <code>frontend-repo</code>, <code>analytics-db</code>. If you don't provide a name, one is auto-generated.

<strong>Confluence Auth Sharing:</strong> A Confluence instance can share authentication with a Jira instance via the <strong>Jira Ref</strong> field, or provide its own <strong>Username</strong> and <strong>API Key Ref</strong>.`
    },
    {
      id: 'keyboard-shortcuts',
      title: 'Keyboard Shortcuts',
      icon: '⌨️',
      content: `<table>
<tr><th>Shortcut</th><th>Action</th></tr>
<tr><td><kbd>Enter</kbd></td><td>Send message in Chat</td></tr>
<tr><td><kbd>Shift + Enter</kbd></td><td>New line in Chat input</td></tr>
<tr><td><kbd>Ctrl/Cmd + N</kbd></td><td>New chat session</td></tr>
</table>`
    },
    {
      id: 'troubleshooting',
      title: 'Troubleshooting',
      icon: '🔧',
      content: `<strong>Chat shows no live data:</strong>
<ul>
<li>Verify the relevant skill is <strong>toggled ON</strong> for the session</li>
<li>Check Settings → Integrations to ensure the service is configured</li>
<li>Test connectivity: use <strong>Test Connection</strong> for databases, verify GitHub shows "Signed in"</li>
<li>Check if credentials exist in the vault with the correct name</li>
</ul>

<strong>GitHub authentication fails:</strong>
<ul>
<li>Go to Settings → Auth</li>
<li>Click "Sign in with GitHub" and complete device flow</li>
<li>Ensure the status shows <strong>Signed in</strong></li>
</ul>

<strong>Database connection fails:</strong>
<ul>
<li>Verify host, port, username, and database name</li>
<li>Ensure the password credential exists in the vault matching the <code>pass_ref</code> name</li>
<li>Check SSL mode — some databases require <code>disable</code> explicitly</li>
<li>For Oracle, use the service name in the Database field</li>
<li>Use <strong>Test Connection</strong> button to debug</li>
</ul>

<strong>Corporate proxy issues:</strong>
<ul>
<li>Set the proxy URL in Settings → Proxy</li>
<li>Enable <strong>Insecure Skip TLS</strong> if behind a corporate MITM proxy</li>
<li>Restart the app after changing proxy settings</li>
</ul>

<strong>Kubernetes context not working:</strong>
<ul>
<li>Verify the kubeconfig path exists and is readable</li>
<li>Check the context name matches one in your kubeconfig</li>
<li>Ensure the cluster is reachable from your machine</li>
</ul>

<strong>Discovery data is stale:</strong>
<ul>
<li>Navigate to Mind Map → Integrations tab</li>
<li>Click <strong>Refresh</strong> to force re-discovery</li>
</ul>

<strong>LLM responses are slow or fail:</strong>
<ul>
<li>Check your LLM provider API key is valid</li>
<li>For Ollama, ensure the server is running (<code>ollama serve</code>)</li>
<li>Verify your API key / token is stored correctly in the vault (Settings → Credentials)</li>
<li>For corporate environments, ensure the proxy allows connections to the LLM endpoint</li>
</ul>`
    }
  ];

  // Flatten all sections and subsections for search
  $: filteredSections = searchQuery.trim()
    ? sections.filter(s => {
        const q = searchQuery.toLowerCase();
        if (s.title.toLowerCase().includes(q) || s.content.toLowerCase().includes(q)) return true;
        if (s.subsections?.some(sub => sub.title.toLowerCase().includes(q) || sub.content.toLowerCase().includes(q))) return true;
        return false;
      })
    : sections;

  function scrollTo(id: string) {
    activeSection = id;
    const el = document.getElementById('guide-' + id);
    if (el) el.scrollIntoView({ behavior: 'smooth', block: 'start' });
  }
</script>

<div class="guide-shell">
  <!-- Table of Contents sidebar -->
  <aside class="guide-toc">
    <div class="toc-header">
      <span class="toc-icon">📖</span>
      <span class="toc-title">User Guide</span>
    </div>
    <div class="toc-search">
      <input type="text" bind:value={searchQuery} placeholder="Search guide…" />
    </div>
    <nav class="toc-nav">
      {#each filteredSections as section}
        <button
          class="toc-item"
          class:active={activeSection === section.id}
          on:click={() => scrollTo(section.id)}
        >
          <span class="toc-item-icon">{section.icon}</span>
          <span class="toc-item-text">{section.title}</span>
        </button>
        {#if section.subsections}
          {#each section.subsections as sub}
            <button
              class="toc-item toc-sub"
              class:active={activeSection === sub.id}
              on:click={() => scrollTo(sub.id)}
            >
              <span class="toc-item-text">{sub.title}</span>
            </button>
          {/each}
        {/if}
      {/each}
    </nav>
  </aside>

  <!-- Main content -->
  <main class="guide-content">
    <div class="guide-header">
      <h1>SquadLogic User Guide</h1>
      <p class="guide-subtitle">Your AI-powered engineering assistant — complete reference guide</p>
    </div>

    {#each filteredSections as section}
      <section class="guide-section" id="guide-{section.id}">
        <div class="section-header">
          <span class="section-icon">{section.icon}</span>
          <h2>{section.title}</h2>
        </div>
        <div class="section-body">{@html section.content}</div>

        {#if section.subsections}
          {#each section.subsections as sub}
            <div class="subsection" id="guide-{sub.id}">
              <h3>{sub.title}</h3>
              <div class="section-body">{@html sub.content}</div>
            </div>
          {/each}
        {/if}
      </section>
    {/each}

    <footer class="guide-footer">
      SquadLogic — Your AI-powered engineering assistant
    </footer>
  </main>
</div>

<style>
  .guide-shell {
    display: flex;
    height: 100%;
    overflow: hidden;
    background: #0f172a;
    color: #e2e8f0;
  }

  /* --- TOC Sidebar --- */
  .guide-toc {
    width: 260px;
    min-width: 260px;
    background: #1e293b;
    border-right: 1px solid #334155;
    display: flex;
    flex-direction: column;
    overflow: hidden;
  }
  .toc-header {
    display: flex;
    align-items: center;
    gap: 10px;
    padding: 20px 16px 12px;
    font-size: 1.1rem;
    font-weight: 700;
    color: #38bdf8;
  }
  .toc-icon { font-size: 1.3rem; }
  .toc-search {
    padding: 0 12px 12px;
  }
  .toc-search input {
    width: 100%;
    padding: 7px 10px;
    background: #0f172a;
    border: 1px solid #334155;
    border-radius: 6px;
    color: #e2e8f0;
    font-size: 0.85rem;
    outline: none;
  }
  .toc-search input:focus {
    border-color: #38bdf8;
  }
  .toc-nav {
    flex: 1;
    overflow-y: auto;
    padding: 0 8px 16px;
  }
  .toc-item {
    display: flex;
    align-items: center;
    gap: 8px;
    width: 100%;
    padding: 7px 10px;
    background: none;
    border: none;
    border-radius: 6px;
    color: #94a3b8;
    font-size: 0.85rem;
    text-align: left;
    cursor: pointer;
    transition: all 0.15s;
  }
  .toc-item:hover {
    background: #334155;
    color: #e2e8f0;
  }
  .toc-item.active {
    background: rgba(56, 189, 248, 0.12);
    color: #38bdf8;
  }
  .toc-item-icon {
    font-size: 0.9rem;
    width: 20px;
    text-align: center;
    flex-shrink: 0;
  }
  .toc-sub {
    padding-left: 38px;
    font-size: 0.8rem;
  }

  /* --- Main Content --- */
  .guide-content {
    flex: 1;
    overflow-y: auto;
    padding: 32px 48px 64px;
    max-width: 900px;
  }
  .guide-header {
    margin-bottom: 40px;
    padding-bottom: 24px;
    border-bottom: 1px solid #334155;
  }
  .guide-header h1 {
    font-size: 2rem;
    font-weight: 800;
    color: #f1f5f9;
    margin: 0 0 8px;
  }
  .guide-subtitle {
    color: #64748b;
    font-size: 1rem;
    margin: 0;
  }

  .guide-section {
    margin-bottom: 40px;
    padding-bottom: 24px;
    border-bottom: 1px solid #1e293b;
  }
  .section-header {
    display: flex;
    align-items: center;
    gap: 12px;
    margin-bottom: 16px;
  }
  .section-icon {
    font-size: 1.4rem;
  }
  .section-header h2 {
    margin: 0;
    font-size: 1.4rem;
    font-weight: 700;
    color: #f1f5f9;
  }
  .section-body {
    line-height: 1.7;
    color: #cbd5e1;
    font-size: 0.92rem;
  }

  .subsection {
    margin-top: 24px;
    margin-left: 12px;
    padding-left: 16px;
    border-left: 2px solid #334155;
  }
  .subsection h3 {
    font-size: 1.1rem;
    font-weight: 600;
    color: #e2e8f0;
    margin: 0 0 10px;
  }

  /* --- HTML content styles --- */
  .section-body :global(table) {
    width: 100%;
    border-collapse: collapse;
    margin: 12px 0;
    font-size: 0.88rem;
  }
  .section-body :global(th) {
    background: #1e293b;
    color: #38bdf8;
    padding: 8px 12px;
    text-align: left;
    font-weight: 600;
    border: 1px solid #334155;
  }
  .section-body :global(td) {
    padding: 8px 12px;
    border: 1px solid #334155;
    color: #cbd5e1;
  }
  .section-body :global(tr:nth-child(even) td) {
    background: rgba(30, 41, 59, 0.4);
  }
  .section-body :global(code) {
    background: #1e293b;
    color: #38bdf8;
    padding: 2px 6px;
    border-radius: 4px;
    font-family: 'SF Mono', 'Fira Code', monospace;
    font-size: 0.85em;
  }
  .section-body :global(kbd) {
    background: #334155;
    color: #e2e8f0;
    padding: 2px 8px;
    border-radius: 4px;
    border: 1px solid #475569;
    font-family: 'SF Mono', 'Fira Code', monospace;
    font-size: 0.85em;
  }
  .section-body :global(strong) {
    color: #f1f5f9;
  }
  .section-body :global(ul), .section-body :global(ol) {
    margin: 8px 0;
    padding-left: 24px;
  }
  .section-body :global(li) {
    margin-bottom: 4px;
  }

  .guide-footer {
    margin-top: 48px;
    padding-top: 24px;
    border-top: 1px solid #334155;
    text-align: center;
    color: #475569;
    font-size: 0.85rem;
    font-style: italic;
  }

  /* Scrollbar */
  .guide-content::-webkit-scrollbar,
  .toc-nav::-webkit-scrollbar {
    width: 12px;
    background: #0f172a;
  }
  .guide-content::-webkit-scrollbar-track,
  .toc-nav::-webkit-scrollbar-track {
    background: #162032;
    border-radius: 6px;
    border: 1px solid #1e293b;
  }
  .guide-content::-webkit-scrollbar-thumb,
  .toc-nav::-webkit-scrollbar-thumb {
    background: linear-gradient(180deg, #5b7094, #3e5577);
    border-radius: 6px;
    border: 2px solid #162032;
    min-height: 40px;
  }
  .guide-content::-webkit-scrollbar-thumb:hover,
  .toc-nav::-webkit-scrollbar-thumb:hover {
    background: linear-gradient(180deg, #7d9dc0, #5b7094);
  }
</style>
