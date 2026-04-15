# SquadLogic User Guide

> **SquadLogic** is a desktop AI-powered engineering assistant that brings together your Kubernetes clusters, databases, GitHub repos, Jira projects, Confluence wikis, metrics, and APIs into a single intelligent workspace. It uses a fleet of 17 specialized agents and an LLM-backed chat system to help you investigate, test, and manage your infrastructure — with built-in risk classification, approval gates, and a kill switch for safe operation.

---

## Table of Contents

1. [Getting Started](#1-getting-started)
   - [Installation](#11-installation)
   - [Setup Wizard](#12-setup-wizard)
   - [First Launch](#13-first-launch)
2. [Navigation](#2-navigation)
3. [Personas](#3-personas)
4. [Dashboard](#4-dashboard)
5. [Chat](#5-chat)
   - [Sessions](#51-sessions)
   - [Skills](#52-skills)
   - [Ask Mode](#53-ask-mode)
   - [Deep Research Mode](#54-deep-research-mode)
   - [Attachments](#55-attachments)
   - [Router Agent & Multimodal Generation](#56-router-agent--multimodal-generation)
   - [Speech-to-Text (STT)](#57-speech-to-text-stt)
6. [Agents](#6-agents)
   - [Agent Overview](#61-agent-overview)
   - [Enabling & Disabling Agents](#62-enabling--disabling-agents)
7. [Investigations](#7-investigations)
   - [Risk Classification](#71-risk-classification)
   - [Approval Gates](#72-approval-gates)
   - [Kill Switch](#73-kill-switch)
8. [Workflows](#8-workflows)
   - [Template Workflows](#81-template-workflows)
   - [Visual Workflow Builder](#82-visual-workflow-builder)
   - [Environment Profiles](#83-environment-profiles)
   - [Assertions](#84-assertions)
   - [Run History & Rerun](#85-run-history--rerun)
9. [Discovery](#9-discovery)
10. [Data Explorer](#10-data-explorer)
    - [Code Search](#101-code-search)
    - [Database Explorer](#102-database-explorer)
    - [AI Features](#103-ai-features)
11. [PR Impact Analysis](#11-pr-impact-analysis)
12. [Kubernetes Panel](#12-kubernetes-panel)
    - [Resource Management](#121-resource-management)
    - [AI Assistant](#122-ai-assistant)
13. [Kubernetes Logs](#13-kubernetes-logs)
14. [Sprint Board](#14-sprint-board)
15. [CI/CD Pipelines](#15-cicd-pipelines)
16. [Test Manager](#16-test-manager)
17. [Test Suites](#17-test-suites)
18. [Incidents](#18-incidents)
19. [Team Metrics](#19-team-metrics)
20. [Skills Library](#20-skills-library)
21. [Flow Graph](#21-flow-graph)
22. [Mind Map](#22-mind-map)
23. [Background Daemon Scheduler](#23-background-daemon-scheduler)
24. [Credentials](#24-credentials)
25. [Settings](#25-settings)
    - [LLM Provider](#251-llm-provider)
    - [Proxy](#252-proxy)
    - [Authentication](#253-authentication)
    - [Agents](#254-agents)
    - [Environments](#255-environments)
    - [Kubernetes](#256-kubernetes)
    - [Integrations](#257-integrations)
    - [Database](#258-database)
    - [Targets](#259-targets)
    - [Storage](#2510-storage)
26. [Multi-Instance Resources](#26-multi-instance-resources)
27. [Keyboard Shortcuts](#27-keyboard-shortcuts)
28. [Data & Storage](#28-data--storage)
29. [Troubleshooting](#29-troubleshooting)

---

## 1. Getting Started

### 1.1 Installation

SquadLogic is a native desktop application built with Wails (Go + Svelte). After building, the application binary is located at:

```
build/bin/squadlogic-app.app       (macOS)
build/bin/squadlogic-app           (Linux)
build/bin/squadlogic-app.exe       (Windows)
```

**Prerequisites:**
- Go 1.26+
- Node.js 22+
- Wails CLI (`go install github.com/wailsapp/wails/v2/cmd/wails@latest`)

**Build from source:**
```bash
cd /path/to/SquadLogic
wails build
```

### 1.2 Setup Wizard

On first launch, the **Setup Wizard** guides you through essential configuration in 5 steps:

| Step | What to configure |
|------|-------------------|
| **1. LLM** | Choose your AI provider (OpenAI, Azure OpenAI, Ollama, Anthropic, or Custom). Provide API key and optional base URL. |
| **2. Proxy** | Corporate proxy URL (e.g. `http://proxy.company.com:8080`) and whether to skip TLS verification. Leave blank if not behind a proxy. |
| **3. Auth** | Configure authentication for your integrations (Entra ID, Keycloak, etc.) if required. |
| **4. Credentials** | Add your first credentials to the vault (API keys, tokens, passwords). These are stored encrypted locally. |
| **5. Data Dir** | Choose where SquadLogic stores data (default: `~/.squad_logic`). |

You can skip steps and configure them later from **Settings**.

### 1.3 First Launch

After setup, SquadLogic opens to the **Dashboard**. The sidebar on the left provides access to all panels. Your configuration is saved to `~/.squad_logic/config.json`.

---

## 2. Navigation

The sidebar organizes all views into 6 groups:

**Main:**

| Icon | Panel | Description |
|------|-------|-------------|
| ◉ | **Dashboard** | Real-time overview of agents, events, and investigations |
| ◆ | **Chat** | Unified AI assistant — text, image, audio, video with smart Router Agent |

**Visualize:**

| Icon | Panel | Description |
|------|-------|-------------|
| ⟁ | **Flow Graph** | Visual execution flow of agent workflows |
| ⊛ | **Mind Map** | Hierarchical exploration of integrations and workflows |

**Automation:**

| Icon | Panel | Description |
|------|-------|-------------|
| ⊡ | **Agents** | Monitor and manage all 10 agents |
| ⊞ | **Investigations** | Agent-driven task execution dashboard |
| ⟐ | **Workflows** | Define and run parameterized or visual workflows |

**Discover:**

| Icon | Panel | Description |
|------|-------|-------------|
| ⊜ | **Discovery** | Web app UI discovery — crawl, element detection, test generation |
| ⊠ | **Data Explorer** | Code search and database explorer with AI features |
| ⊗ | **PR Impact** | Pull request blast radius analysis |
| ☸ | **Kubernetes** | Full Kubernetes resource management console |
| ⊟ | **K8s Logs** | Kubernetes pod log explorer |

**Operate:**

| Icon | Panel | Description |
|------|-------|-------------|
| ⊞ | **Sprint Board** | Kanban-style Jira sprint board |
| ⊛ | **CI/CD Pipelines** | GitHub Actions workflow run dashboard |
| ⊡ | **Test Cases** | Aggregate test results summary |
| ⊢ | **Test Suites** | Full-featured test suite management and execution |
| ⚠ | **Incidents** | Unified incident tracker from K8s and Jira |
| ⊙ | **Team Metrics** | Cross-platform velocity and health metrics |

**Configure:**

| Icon | Panel | Description |
|------|-------|-------------|
| ⊘ | **Credentials** | Encrypted credential vault manager |
| ⊕ | **Skills** | Create, generate, and manage reusable skills |
| ⊙ | **Settings** | Full application configuration |
| ? | **User Guide** | This documentation |

Click any item to switch views. The sidebar can be collapsed, and groups can be expanded or collapsed.

---

## 3. Personas

SquadLogic adapts the sidebar to your role using **Personas**. Click the persona selector at the top of the sidebar to switch.

| Persona | Sidebar Views |
|---------|---------------|
| **All** | Every panel — full access |
| **Developer** | Dashboard, Chat, Flow, Mind Map, Agents, Investigations, Workflows, Discovery, Data Explorer, PR Impact, K8s, Logs, CI/CD, Test Cases, Test Suites, Metrics + Configure |
| **Tester** | Dashboard, Chat, Flow, Investigations, Workflows, Discovery, Data Explorer, PR Impact, K8s, Logs, Test Cases, Test Suites, Metrics + Configure |
| **Scrum Master** | Dashboard, Chat, Flow, Mind Map, Workflows, Discovery, Sprint Board, Test Cases, Incidents, Metrics + Configure |
| **DevOps** | Dashboard, Chat, Flow, Mind Map, Agents, Investigations, Workflows, Discovery, Data Explorer, PR Impact, K8s, Logs, CI/CD, Incidents, Metrics + Configure |
| **Tech Lead** | All panels — same as "All" |
| **Product Owner** | Dashboard, Chat, Mind Map, Workflows, Discovery, Sprint Board, Incidents, Metrics + Configure |

Persona selection is saved per session. The **Configure** group (Credentials, Skills, Settings, Guide) is always visible.

---

## 4. Dashboard

The Dashboard provides a real-time overview:

- **Agent Status** — Health and activity indicators for all 10 agents
- **Active Investigations** — Currently running investigation tasks
- **Recent Events** — Live event stream from agents (discoveries, errors, completions)
- **Quick Stats** — Resource counts and connection status summaries

Events update automatically as agents work.

---

## 5. Chat

The **Chat** panel is your primary interface for interacting with SquadLogic's AI. It uses an LLM backed by live data from your configured integrations.

### 5.1 Sessions

- **New Session** — Click **+** to create a new chat session. Each session has its own message history and skill selections.
- **Session List** — All sessions appear in the left sidebar of the Chat panel. Click to switch.
- **Search** — Filter sessions by name or content.
- Sessions are persisted to disk and survive app restarts.

### 5.2 Skills

Skills determine what live context the AI has access to. Toggle skills ON/OFF per session:

| Skill | What it provides |
|-------|------------------|
| **Kubernetes** | Namespaces, pods, deployments, services, logs, events from your cluster |
| **Database** | Connection info, table schemas, and ability to run read-only SQL queries |
| **GitHub** | Repository info, branches, open issues, pull requests, recent commits |
| **Jira** | Project list, issue search, sprint data, bug tracking |
| **Confluence** | Wiki spaces, page search, knowledge base content |
| **API** | REST/gRPC endpoint testing, health checks |
| **Security** | Security scanning — headers, TLS, secrets exposure, vulnerabilities |
| **Metrics** | Prometheus queries, dashboards, alerting rules |
| **General** | General engineering knowledge (no live data fetch) |

**How skill selection works:**
- If **no skills are toggled**, a new session activates **all skills** by default.
- If you toggle specific skills, **only those skills** fetch live context.
- When a skill is active and you have **multiple instances** of that resource (e.g. 3 Jira projects), the chat queries **all instances** of that type and labels results by instance name.
- The system prompt always lists all configured resource instances so the AI knows what's available.

### 5.3 Ask Mode

The default mode. Type your question and the assistant responds using:
1. **Live context** — Pre-fetched data from active skills (schemas, pods, issues, etc.)
2. **Skill actions** — If your question implies data retrieval (e.g. "show me all open bugs"), the system generates and executes live queries (SQL, GitHub API, Jira search) **before** sending to the LLM.
3. **LLM reasoning** — The model synthesizes the live data into a natural-language answer with markdown formatting, tables, and code blocks.

**Examples:**
- "What pods are failing in the staging namespace?"
- "Show me open Jira bugs assigned to me"
- "How many rows are in the users table?"
- "List recent commits on the main branch"
- "Search Confluence for deployment runbook"

### 5.4 Deep Research Mode

Click the mode toggle to switch to **Deep Research** (Plan mode). This mode performs a multi-step investigation:

1. The LLM generates a **research plan** with steps mapped to skills
2. Each step is executed in sequence (Jira search → GitHub check → DB query → etc.)
3. Results from all steps are combined
4. A final **synthesized report** is generated

Deep Research is ideal for complex questions that span multiple integrations, e.g.:
- "What's the current state of our Q1 release — check Jira tickets, recent commits, and deployment status?"
- "Compare the database schema with what's documented in Confluence"

### 5.5 Attachments

You can attach files and images to messages. Attachments are stored per-message and included as context for the LLM.

### 5.6 Router Agent & Multimodal Generation

The Chat panel is a **unified interface** for all content types — text, images, audio, and video. There are no separate media buttons or panels; everything flows through a single input.

**How it works:**

1. **Type your prompt** in the chat input as you normally would
2. The **Router Agent** analyzes your text in real-time (300ms debounce) and classifies the intent:
   - 🎨 **Image** — detected for prompts like "generate an image of…", "draw…", "create a logo…"
   - 🎵 **Audio** — detected for "convert to speech…", "read this aloud…", "generate audio…"
   - 🎬 **Video** — detected for "create a video…", "generate animation…", "make a clip…"
   - ✍️ **Text** — everything else (default, 100% confidence)
3. When a media intent is detected, a **smart banner** slides in above the input:
   - Shows the detected intent type and confidence percentage
   - **Model dropdown** — auto-populated with only models that support the detected intent (e.g. only image models for image prompts)
   - **⚙ Options** — expand for advanced settings:
     - *Image*: size, quality, style
     - *Audio*: voice, speed, format
     - *Video*: duration, aspect ratio
   - **✕ Dismiss** — override back to text mode if the detection is wrong
4. Press **Enter** to send — the system automatically routes to the correct backend

**Smart Model Detection:**

The Router Agent knows about model capabilities:
- `dall-e-3`, `gpt-image-1` → Image generation
- `tts-1`, `tts-1-hd` → Audio generation (TTS)
- `sora` → Video generation
- `gpt-4`, `claude-3`, `llama` → Text completion

It scans your LLM profiles *and* the Media settings to find all available models for the detected intent. If no models are configured for a given media type, the banner warns you.

**Tips:**
- The detection resets automatically when you change your input
- You don't need to configure anything — if media models are set up in Settings → Media or in an LLM profile, they’ll appear automatically
- Generated media (images, audio, video) appears inline in the chat conversation

### 5.7 Speech-to-Text (STT)

Click the 🎤 microphone button to record audio and transcribe it into the chat input. This uses the configured STT model (e.g. Whisper). Requires `ffmpeg` to be installed (`brew install ffmpeg` on macOS).

---

## 6. Agents

SquadLogic runs a fleet of **10 specialized agents**, each designed for a specific domain.

### 6.1 Agent Overview

| Agent | Purpose | Key capabilities |
|-------|---------|------------------|
| **TaskMaster** | Project management | Creates/manages Jira issues and GitHub issues; tracks work items |
| **SecurityScanner** | Security auditing | Validates API security headers, CORS, CSP, TLS configuration, secret exposure |
| **APIProbe** | API testing | Tests REST and GraphQL endpoints; measures latency and response validation |
| **DataTrace** | Database verification | Runs read-only SQL queries across 5 database drivers; compares data, validates schemas |
| **MetricsCollector** | Metrics analysis | Gathers Prometheus metrics; correlates alerts with infrastructure events |
| **TestRunner** | Acceptance testing | Executes HTTP acceptance tests with LLM-assisted result validation |
| **OpsGuard** | K8s monitoring | Monitors pods, deployments, services; analyzes logs; checks cluster health |
| **EnvManager** | Environment health | Runs service health checks and readiness probes across environments |
| **UITester** | UI testing | Browser-based UI testing in headless or Playwright mode |
| **SkillBuilder** | Meta-agent | Generates reusable skills by analyzing patterns in agent activities |

### 6.2 Enabling & Disabling Agents

Go to **Settings → Agents** to toggle individual agents ON or OFF. Disabled agents don't consume resources or execute investigations.

---

## 7. Investigations

The **Investigations** panel is where agent-driven tasks are executed and tracked.

- **Start an investigation** — Define a task (e.g. "Check the health of all staging services") and assign it to one or more agents.
- **Live progress** — See each agent's status, output, and timing as they work.
- **Results** — Investigation findings are displayed with structured output, markdown formatting, and actionable recommendations.

Investigations can be triggered from the Dashboard or directly from the Investigations panel.

### 7.1 Risk Classification

Every investigation job is assigned a **risk level** that determines how it is handled:

| Risk Level | Description | Behavior |
|------------|-------------|----------|
| `read_only` | Read-only operations (queries, health checks, discovery) | Executes immediately — no approval needed |
| `mutating` | Operations that modify state (create tickets, deploy, update configs) | Executes immediately with enhanced audit logging |
| `destructive` | Dangerous operations (delete resources, drop tables, force-restart) | **Pauses for human approval** before execution |

Risk levels are set per agent action and are visible in the investigation job list.

### 7.2 Approval Gates

When a job is classified as **destructive**, it enters a **pending approval** state instead of executing immediately. This is the human-in-the-loop safety mechanism.

**How it works:**
1. A destructive job is queued during an investigation
2. The job pauses and an **approval request** appears in the UI
3. The request shows the agent, action, parameters, and risk level
4. You can **Approve** (the job proceeds) or **Reject** (the job is cancelled)
5. The decision is recorded in the audit log

**Approval APIs** (available in the backend):
- `GetPendingApprovals()` — List all jobs awaiting approval
- `ApproveJob(jobID)` — Approve a specific pending job
- `RejectJob(jobID)` — Reject a specific pending job

### 7.3 Kill Switch

You can **immediately cancel** a running investigation or individual job at any time using the kill switch.

- **Kill Investigation** — Cancels all running and pending jobs within an investigation
- **Kill Job** — Cancels a single specific job

**APIs:**
- `KillInvestigation(investigationID)` — Cancel an entire investigation
- `KillJob(jobID)` — Cancel a specific job

Killed jobs are marked as `cancelled` in the audit log with a timestamp.

---

## 8. Workflows

Workflows are reusable, multi-step procedures that orchestrate agents and actions. SquadLogic supports two ways to build workflows: **template workflows** (parameterized YAML) and the **visual drag-and-drop builder**.

### 8.1 Template Workflows

1. Navigate to **Workflows** panel
2. Click **New Workflow**
3. Define steps — each step specifies an agent, action, parameters, and optional `risk_level` (`read_only`, `mutating`, or `destructive`)
4. Set category: `e2e`, `api`, `smoke`, `security`, or `custom`
5. Define parameters (e.g. environment: `dev`/`staging`/`prod`)

> **Note:** Steps marked `destructive` will trigger an [Approval Gate](#72-approval-gates) during execution, pausing the workflow until you approve or reject.

**Running a Template Workflow:**
- Select a workflow and click **Run**
- Choose parameter values (environment, target, etc.)
- Watch step-by-step execution with timing and results

**Example — "API Smoke Test":**
1. `EnvManager` → Check service health
2. `APIProbe` → Test critical endpoints
3. `SecurityScanner` → Validate headers
4. `TaskMaster` → File Jira if failures found

### 8.2 Visual Workflow Builder

The **Visual Builder** provides a drag-and-drop canvas for composing workflows without writing YAML.

**How to use:**
1. Click **Visual Builder** tab in the Workflows panel
2. Drag blocks from the **Step Palette** on the left onto the canvas
3. Arrange steps by dragging — they snap to a grid and auto-connect
4. Click a step to open the **Properties Panel** on the right
5. Configure agent, action, parameters, and assertions per step
6. Click **Save** to save as a custom workflow

**Step Palette — 17 blocks across 6 categories:**

| Category | Blocks |
|----------|--------|
| **API** | REST Call, GraphQL, gRPC, Health Check |
| **Database** | SQL Query, Schema Check |
| **Kubernetes** | Pod Check, Deploy, Service Check |
| **Security** | Header Scan, TLS Check, Secret Scan |
| **Notification** | Slack, Email, Jira Ticket |
| **Control** | Wait/Delay, Condition |

**Canvas features:**
- Drag to reposition steps
- Scrollable canvas for large workflows
- Grid snapping for alignment
- Click step header to select and edit

### 8.3 Environment Profiles

Environment profiles let you define variable sets for different environments (dev, staging, prod) that are applied to workflow runs.

- **Create profiles** — via the Env Profiles section in the Visual Builder properties panel
- **Profile fields** — Name + key-value variable pairs (e.g. `BASE_URL`, `DB_HOST`, `NAMESPACE`)
- **Select at run time** — Choose which profile to apply before running a workflow
- **Stored locally** — Profiles are saved under `~/.squad_logic/env_profiles/`

### 8.4 Assertions

Each step in a workflow can have **assertions** — conditions that are checked after the step completes.

- **Field** — The output field to check (e.g. `status_code`, `row_count`, `response_time`)
- **Operator** — `equals`, `not_equals`, `contains`, `greater_than`, `less_than`, `matches`
- **Expected Value** — The expected result
- **Fail action** — What happens if the assertion fails: `stop` (halt workflow) or `continue` (log warning and proceed)

### 8.5 Run History & Rerun

- **Run History** tab — View all past workflow executions with status, timing, and results
- **Rerun Same** — Click ▶ to immediately re-execute a past run with the same parameters
- **Rerun with Edit** — Click ✏️ to re-run with modifications:
  - For **template workflows**: Opens the run form pre-filled with the previous parameter values
  - For **visual/custom workflows**: Opens the Visual Builder so you can edit steps before re-running

---

## 9. Discovery

The **Discovery** panel lets you crawl and discover web application pages, interactive elements, and auto-generate test cases — with full support for SSO-protected and single-page applications (React, Angular, Vue).

The discovery flow is a guided **5-step wizard**:

| Step | What Happens |
|------|-------------|
| **1. Configure** | Enter the base URL, choose source type (Web App or Confluence), set authentication, and max pages to crawl |
| **2. Crawl** | The crawler visits pages under your base URL, discovering links and SPA routes |
| **3. Select Pages** | Review discovered pages with screenshots and element counts — select which to analyze deeper |
| **4. Element Discovery** | Deep element discovery runs on selected pages in a single browser session (one SSO login) |
| **5. Review & Save** | Review discovered elements and auto-generated test cases, then save |

**Authentication strategies:** None, SSO Form Login (Entra, PingFederate, Okta, ADFS, Keycloak), Cookie, Bearer Token, Basic Auth.

**SPA route discovery:** Click-based navigation, JS bundle route extraction, History API monitoring, hash-based routing.

**Confluence Discovery:** Set Source Type to Confluence, enter base URL and Space Key to discover wiki pages via REST API.

---

## 10. Data Explorer

The **Data Explorer** panel combines **code search** and **database exploration** with AI-powered analysis in two tabs.

### 10.1 Code Search

Search your GitHub repositories directly from SquadLogic:

- **Code Search** — Search for code patterns across all configured GitHub repos
- **File Search** — Find files by name or path
- **Repo Tree** — Browse the repository file tree and view file contents
- **Instance selector** — Switch between configured GitHub instances

### 10.2 Database Explorer

Connect to configured databases and explore their structure:

- **Connection selector** — Choose from configured database connections
- **Schema browser** — Browse databases, schemas, tables, and columns
- **Query editor** — Write and execute SQL queries with results displayed in a table
- **Table preview** — Click any table to preview its data

### 10.3 AI Features

The Data Explorer includes extensive AI-powered capabilities:

| Feature | Description |
|---------|-------------|
| **SQL Generation** | Describe what you want in natural language and get a SQL query |
| **Query Explanation** | Paste a SQL query and get a plain-English explanation |
| **Query Optimization** | Get performance-optimized versions of your queries |
| **Schema Analysis** | AI analyzes table schemas for design issues and suggestions |
| **Code Review** | AI reviews SQL or code for bugs, security issues, and best practices |
| **Test Generation** | Auto-generate test cases from schemas or code |
| **ER Diagrams** | Generate Mermaid entity-relationship diagrams from database schemas |
| **Data Lineage** | Trace data flow across tables and transformations |
| **Mock Data** | Generate realistic test data for any table |
| **Index Suggestions** | AI recommends indexes based on query patterns |

---

## 11. PR Impact Analysis

The **PR Impact** panel analyzes the **blast radius** of GitHub pull requests — helping you understand the risk and scope of changes before merging.

**How to use:**
1. Select a GitHub instance from the dropdown
2. Filter PRs by state (open/closed/all) and author
3. Click **Analyze** on any PR to run blast radius analysis

**Analysis results include:**
- **Risk level** — Critical, High, Medium, or Low with color-coded indicators
- **Changed files** — Each file listed with its status (added, removed, modified, renamed)
- **Impact summary** — AI-generated assessment of the change scope

---

## 12. Kubernetes Panel

The **Kubernetes Panel** is a comprehensive management console for your Kubernetes clusters.

### 12.1 Resource Management

- **Context & namespace switching** — Select cluster context and namespace from dropdowns
- **25+ resource kinds** — Pods, Deployments, Services, Ingresses, ConfigMaps, Secrets, RBAC (Roles, RoleBindings, ClusterRoles), Storage (PV, PVC, StorageClasses), CRDs, and more
- **Pod operations** — View logs, exec into containers, port forwarding
- **Resource YAML** — View, edit, apply, and delete resource YAML
- **Deployment actions** — Scale replicas, restart deployments
- **Search, filter, sort** — Find resources quickly across large clusters
- **Auto-refresh** — Resources refresh automatically on a timer

### 12.2 AI Assistant

The embedded **K8s AI** panel provides AI-powered Kubernetes operations:

| Action | Description |
|--------|-------------|
| **Generate YAML** | Describe a resource in natural language and get generated YAML |
| **Explain YAML** | Paste YAML and get a plain-English explanation |
| **Validate** | Check YAML for errors and best practices |
| **Security Scan** | Analyze YAML for security issues (privileged containers, etc.) |
| **Optimize** | Get performance optimization suggestions |
| **Troubleshoot** | Diagnose issues with pods, deployments, or services |
| **Diagnose Logs** | Analyze pod logs with container, time-range, keyword, and trace filters |
| **Chat** | Free-form Kubernetes questions answered with cluster context |

Generated YAML can be applied to the cluster with one click.

---

## 13. Kubernetes Logs

The **K8s Logs** panel provides direct access to Kubernetes pod logs:

- **Namespace selector** — Choose which namespace to view
- **Pod list** — See all pods with status indicators
- **Log viewer** — Stream and search pod logs in real-time
- **LLM analysis** — Optionally send logs to the AI for error analysis

Requires a valid kubeconfig and context configured in **Settings → Kubernetes**.

---

## 14. Sprint Board

The **Sprint Board** is a Kanban-style board for Jira sprint management.

**Columns:** To Do → In Progress → In Review → Done

**Features:**
- **Jira integration** — Pulls issues directly from your configured Jira instances
- **Filters** — Filter by project, assignee, and sprint
- **Priority indicators** — Color-coded priority (Highest → Lowest)
- **Sprint state** — Shows whether sprints are active or future
- **Status mapping** — Jira statuses are automatically mapped to Kanban columns

---

## 15. CI/CD Pipelines

The **CI/CD** panel provides a dashboard for GitHub Actions workflow runs.

**Features:**
- **Run status** — Color-coded indicators for success, failure, running, and cancelled
- **Summary stats** — Aggregate counts at the top of the panel
- **Filters** — Filter by status (all/failed/running/success)
- **Instance selector** — Switch between configured GitHub instances/repos
- **Pagination** — Browse through runs (25 per page)
- **Time display** — Shows relative time ("2 hours ago")
- **External links** — Click to open the run in GitHub

---

## 16. Test Manager

The **Test Manager** panel shows an aggregate summary of test results across all test suites.

**Displays:**
- **Total tests** — Count of all test cases
- **Passed / Failed / Skipped** — Breakdown with counts
- **Pass rate** — Percentage of passing tests
- **Suite list** — Paginated list of test suites (20 per page) with failure highlighting

This is a read-only summary view. To manage and run test suites, use the [Test Suites](#17-test-suites) panel.

---

## 17. Test Suites

The **Test Suites** panel is the full-featured test suite management and execution center.

**Capabilities:**
- **Suite management** — Create, edit, delete, and list test suites
- **Suite generation** — Auto-generate test suites from OpenAPI/Swagger specs
- **Test execution** — Run suites with real-time progress events and step-level results
- **AI test data** — Generate realistic test data with LLM model selection
- **Auth configuration** — Token-based authentication for test requests
- **Headers & payload** — Edit request headers and body per step
- **K8s attachment** — Attach test runs to Kubernetes clusters for context
- **Run history** — View detailed results from past executions
- **Category filtering** — Filter suites by category (e2e, api, smoke, security, custom)

---

## 18. Incidents

The **Incidents** panel is a unified incident tracker that aggregates incidents from multiple sources.

**Sources:**
- **Kubernetes** (☸) — Pod crashes, OOMKills, failed deployments, warning events
- **Jira** (🎫) — Bug tickets and incident issues

**Features:**
- **Filters** — Filter by source, cluster, Jira project, and priority
- **Stats summary** — Aggregate incident counts at a glance
- **Type classification** — Warning and Bug types with color coding
- **Pagination** — Browse through incidents (25 per page)

---

## 19. Team Metrics

The **Team Metrics** dashboard pulls cross-platform metrics from three sources:

| Source | Metrics |
|--------|---------|
| **Jira** | Project velocity — sprint completion rates, issue throughput |
| **GitHub** | Repository activity — commits, PRs, review turnaround |
| **Kubernetes** | Cluster health — pod status, resource utilization, restart counts |

Each section has its own filter dropdown for selecting specific projects, repos, or clusters.

---

## 20. Skills Library

Skills are reusable, parameterized actions that agents can execute.

**Managing Skills:**
- **Browse** — View all available skills with descriptions and input/output schemas
- **Create** — Define a new skill manually with inputs, outputs, and execution steps
- **Generate** — Use the AI to auto-generate a skill from a natural language description
- **Execute** — Run a skill directly with provided inputs and view outputs

Skills are the building blocks that agents combine during investigations and workflows.

---

## 21. Flow Graph

The **Flow Graph** provides a visual DAG (directed acyclic graph) of execution flows:

- **Nodes** represent agents, skills, or steps
- **Edges** show data flow and execution order
- Built with **D3.js** and **Dagre** layout
- Automatically generated from workflow executions and investigations
- Click nodes to see details — input data, output results, timing

Use this to understand how agents collaborate and where bottlenecks occur.

---

## 22. Mind Map

The **Mind Map** offers a hierarchical, interactive visualization with two tabs:

| Tab | What it shows |
|-----|---------------|
| **Workflows** | All defined workflows organized by category, with steps and agents |
| **Integrations** | All configured resources — databases, Kubernetes, GitHub repos, Jira projects, Confluence spaces, Prometheus, Docker — with connection status and metadata |

- Click nodes to expand/collapse branches
- Integrations tab is powered by the **Discovery** system — it shows real discovered metadata (tables, namespaces, repos, projects, spaces)
- Data is lazy-loaded: discovery runs on first access and caches results

---

## 23. Background Daemon Scheduler

The **Daemon Scheduler** lets you run agent tasks on a recurring schedule in the background — useful for continuous health checks, periodic security scans, or automated metrics collection.

### Creating a Daemon Task

- **Task Name** — A descriptive label (e.g. "Nightly Security Scan")
- **Agent** — Which agent runs the task (e.g. SecurityScanner, EnvManager)
- **Action** — The specific agent action to perform
- **Interval** — How often the task runs (e.g. every 30 minutes, every 6 hours)
- **Enabled** — Toggle ON/OFF without deleting the task

### Managing Daemon Tasks

**APIs:**
- `AddDaemonTask(task)` — Create a new recurring task
- `RemoveDaemonTask(taskID)` — Delete a recurring task
- `SetDaemonTaskEnabled(taskID, enabled)` — Enable or disable a task without removing it
- `ListDaemonTasks()` — View all configured daemon tasks and their status

Daemon task executions are logged in the audit trail. If a daemon task includes a destructive action, it follows the same [Approval Gate](#72-approval-gates) flow — the task pauses until approved.

---

## 24. Credentials

The **Credentials** panel manages the encrypted vault at `~/.squad_logic/vault/`.

**Credential Types:**

| Type | Use case |
|------|----------|
| **API Key** | REST API keys, LLM provider keys |
| **Token / PAT** | GitHub Personal Access Tokens, OAuth tokens |
| **Username / Password** | Database passwords, basic auth |
| **Connection String** | Full DSN strings for database connections |
| **Kubeconfig** | Kubernetes cluster configuration files |
| **Certificate** | TLS client certificates (PEM/PKCS12) |

**Features:**
- **AES-256-GCM encryption** — All secrets encrypted at rest using a master key from the OS keychain
- **Named entries** — Each credential has a unique name (e.g. `prod-db-pass`, `github-pat`, `jira-api-key`)
- **Vault references** — Throughout Settings, fields like `api_key_ref`, `pat_ref`, `pass_ref` refer to credential names in the vault
- **Never displayed** — Secret values are never shown in the UI after creation
- **Add / Delete** — Create new credentials or remove existing ones

**How vault references work:** When you configure a Jira integration with `api_key_ref: "my-jira-token"`, SquadLogic looks up `my-jira-token` in the vault at runtime to get the actual API key. This way secrets never appear in the config file.

---

## 25. Settings

Access all configuration via **Settings** (⊙ in sidebar). Settings are organized into 10 tabs:

### 25.1 LLM Provider

Configure which AI model powers the Chat and agent reasoning.

| Provider | How to configure |
|----------|-----------------|
| **OpenAI** | Set API Key Ref (vault credential name) and optionally a model name (default: `gpt-4`). |
| **Azure OpenAI** | Set Base URL (your Azure endpoint) and API Key Ref. |
| **Ollama** | Set Base URL (e.g. `http://localhost:11434`). No API key needed. |
| **Anthropic** | Set API Key Ref and model (e.g. `claude-3-opus`). |
| **Custom** | Set Base URL and API Key Ref for any OpenAI-compatible endpoint. |

The **Model** field accepts the model name directly. After saving, click **Test Connection** in the Named LLM Profiles section to verify the provider is reachable and enumerate available models.

### 25.2 Proxy

For corporate environments behind a proxy:

| Field | Description |
|-------|-------------|
| **Proxy URL** | Full proxy URL (e.g. `http://proxy.company.com:8080`) |
| **Insecure Skip TLS** | Toggle ON if your proxy uses a self-signed certificate |

Leave blank if you have direct internet access.

### 25.3 Authentication

Configure OIDC/SSO providers for enterprise authentication:

| Provider | Fields |
|----------|--------|
| **Microsoft Entra ID** | Tenant ID, Client ID, Redirect URI, Scopes |
| **Keycloak** | Server URL, Realm, Client ID, Redirect URI, Scopes |
| **Generic OIDC** | Issuer URL, Client ID, Redirect URI, Scopes |
| **Basic Auth** | Username, Password (vault reference recommended) |

**GitHub Authentication** also appears here — sign in via Device Flow by clicking the sign-in button and entering the code at github.com/login/device.

### 25.4 Agents

Toggle individual agents ON or OFF:

- TestRunner, OpsGuard, DataTrace, TaskMaster, SkillBuilder
- EnvManager, APIProbe, MetricsCollector, SecurityScanner, UITester

All agents are enabled by default. Disable agents you don't need to reduce noise and resource usage.

### 25.5 Environments

Define target environments for testing and investigations:

| Field | Description |
|-------|-------------|
| **Name** | Environment identifier (e.g. `staging`, `production`) |
| **Description** | Human-readable description |
| **Variables** | Key-value pairs (e.g. `BASE_URL=https://staging.example.com`) |
| **Credentials** | List of vault credential names available to agents in this environment |

Add multiple environments and switch between them when running workflows.

### 25.6 Kubernetes

| Field | Description |
|-------|-------------|
| **Kubeconfig Path** | Path to kubeconfig file (default: `~/.kube/config`) |
| **Context** | Kubectl context to use (e.g. `staging-cluster`) |
| **Default Namespace** | Namespace for queries when not specified (default: `default`) |

The OpsGuard agent and K8s Logs panel use this configuration.

### 25.7 Integrations

Configure connections to external services. Each integration supports **multiple instances** (see [Multi-Instance Resources](#25-multi-instance-resources)).

**GitHub:**

| Field | Description |
|-------|-------------|
| **API URL** | GitHub API endpoint (`https://api.github.com` for github.com, or your GHE URL) |
| **Repo** | Default repository in `owner/repo` format |
| **PAT Ref** | Vault credential name for Personal Access Token |

Click **+** to add additional GitHub repositories.

**Jira:**

| Field | Description |
|-------|-------------|
| **URL** | Jira instance URL (e.g. `https://company.atlassian.net`) |
| **Project Key** | Default project key (e.g. `PROJ`) |
| **Username** | Email address for authentication |
| **API Key Ref** | Vault credential name for Jira API token |

Click **+** to add additional Jira instances.

**Confluence:**

| Field | Description |
|-------|-------------|
| **URL** | Confluence URL (e.g. `https://company.atlassian.net/wiki`) |
| **Space Key** | Default space key |
| **Username** | Email for auth (can be left blank to use Jira's credentials) |
| **API Key Ref** | Vault credential (can be left blank to use Jira's) |
| **Jira Ref** | Name of a Jira instance to share authentication with |

Click **+** to add additional Confluence spaces.

**Prometheus:**

| Field | Description |
|-------|-------------|
| **URL** | Prometheus server URL (e.g. `http://prometheus:9090`) |
| **API Key Ref** | Optional vault credential for authenticated Prometheus |

**Docker:**

| Field | Description |
|-------|-------------|
| **Host** | Docker socket (default: `unix:///var/run/docker.sock`) |
| **Compose File** | Path to docker-compose.yml for service discovery |

### 25.8 Database

Add one or more database connections:

| Field | Description |
|-------|-------------|
| **Name** | Unique connection name (e.g. `staging-postgres`, `prod-oracle`) |
| **Driver** | `postgres`, `mysql`, `oracle`, `sqlserver`, or `sqlite3` |
| **Host** | Database hostname or IP |
| **Port** | Port number (0 = driver default) |
| **Username** | Database username |
| **Pass Ref** | Vault credential name for the password |
| **Database** | Database/schema name (or Oracle service name) |
| **SSL Mode** | `disable`, `require`, or `verify-full` |
| **CA File** | Path to PEM CA certificate file (for `verify-ca` / `verify-full`) |
| **DSN Ref** | Alternative — full DSN string stored in vault |
| **File Path** | SQLite only — path to the `.db` file |
| **Read Only** | Toggle ON to restrict to SELECT queries only |

Click **+ Add Connection** to add more databases. Click **Test Connection** to verify connectivity.

### 25.9 Targets

Define target services for API testing and health checks:

| Field | Description |
|-------|-------------|
| **Name** | Service name (e.g. `user-api`, `payment-service`) |
| **Base URL** | Service endpoint (e.g. `https://api.staging.example.com`) |
| **Health Path** | Health check endpoint (e.g. `/healthz`, `/actuator/health`) |

These are used by the APIProbe and EnvManager agents.

### 25.10 Storage

Configure the data directory where SquadLogic persists all data:

- **Data Dir** — Default `~/.squad_logic`. Contains:
  - `config.json` — Application configuration
  - `vault/` — Encrypted credentials
  - `discovery/` — Cached integration metadata
  - `chat/` — Chat session data
  - `skills/` — Saved skills
  - `workflows/` — Saved workflow definitions
  - `env_profiles/` — Environment profile data

---

## 26. Multi-Instance Resources

SquadLogic supports multiple instances of the same resource type. This is essential for teams that work across multiple repositories, Jira projects, or databases.

### Supported Resources

| Resource | How instances are configured |
|----------|------------------------------|
| **Database** | Add multiple entries under Settings → Database |
| **GitHub** | Default repo + additional repos via **+** button in Settings → Integrations |
| **Jira** | Default instance + additional instances via **+** button |
| **Confluence** | Default instance + additional instances via **+** button |

### How the Chat handles multiple instances

When you have multiple instances of a resource type (e.g. 3 GitHub repos):

1. **System Prompt** — The AI is told about ALL configured instances with their names and details. For example:
   ```
   - Jira [staging]: https://staging.atlassian.net (project: STAGE)
   - Jira [production]: https://prod.atlassian.net (project: PROD)
   - GitHub [frontend]: owner/frontend-app
   - GitHub [backend]: owner/backend-api
   - DB [staging-pg]: postgres (host: db.staging.internal/mydb)
   ```

2. **Live Data Fetch** — When a skill is active, the chat queries **all instances** of that resource type. Results are labeled with instance names:
   ```
   Jira [staging] Projects: STAGE (Staging Project)
   Jira [production] Projects: PROD (Production Project)
   ```

3. **Deep Research** — Each integration step runs against all instances and combines results.

### Naming Instances

Each instance has a **Name** field. Choose descriptive names like:
- `staging-jira`, `prod-jira`
- `frontend-repo`, `backend-repo`
- `analytics-db`, `user-db`

If you don't provide a name, one is auto-generated from the URL or repo path.

### Confluence Auth Sharing

A Confluence instance can share authentication with a Jira instance instead of requiring its own credentials:
- Set the **Jira Ref** field to the name of a Jira instance
- The Confluence instance will use that Jira instance's username and API key
- Or provide independent **Username** and **API Key Ref** for standalone auth

---

## 27. Keyboard Shortcuts

| Shortcut | Action |
|----------|--------|
| `Enter` | Send message in Chat |
| `Shift + Enter` | New line in Chat input |
| `Ctrl/Cmd + N` | New chat session |

---

## 28. Data & Storage

All data is stored locally in the **Data Dir** (default: `~/.squad_logic/`):

```
~/.squad_logic/
├── config.json          # Application configuration (no secrets)
├── vault/               # AES-256-GCM encrypted credentials
│   └── *.enc            # Individual encrypted credential files
├── discovery/           # Cached integration metadata (JSON)
│   ├── github_*.json
│   ├── jira_*.json
│   ├── confluence_*.json
│   ├── k8s_*.json
│   └── db_*.json
├── chat/                # Chat session data
│   └── sessions/        # Individual session JSON files
├── audit/               # Append-only JSONL audit trail
│   └── *.jsonl          # Each entry includes action, agent, risk_level, timestamp
├── skills/              # Saved skills definitions
├── workflows/           # Workflow definitions
└── env_profiles/        # Environment profile data
```

**Audit log** — Every operation is recorded in an append-only JSONL audit trail under `audit/`. Each entry includes the action performed, the agent involved, a `risk_level` classification (`read_only`, `mutating`, or `destructive`), approval decisions, and a timestamp.

**Discovery cache** — Integration metadata (tables, namespaces, projects, spaces) is cached with a TTL. It refreshes automatically when stale. You can force a refresh from the Mind Map integrations tab.

**Config file** — The `config.json` file contains all settings EXCEPT secrets. Secrets are always in the vault via `*_ref` references.

---

## 29. Troubleshooting

### Chat shows no live data

- Verify the relevant skill is **toggled ON** for the session
- Check Settings → Integrations to ensure the service is configured
- Test connectivity: use **Test Connection** for databases, verify GitHub shows "Signed in"
- Check if credentials exist in the Credentials vault with the correct name

### GitHub authentication fails

- Go to Settings → Auth
- Click "Sign in with GitHub" and complete device flow
- Ensure the status shows **Signed in**

### Database connection fails

- Verify host, port, username, and database name
- Ensure the password credential exists in the vault matching the `pass_ref` name
- Check SSL mode — some databases require `disable` explicitly
- For Oracle, use the service name in the Database field
- Use **Test Connection** button to debug

### Corporate proxy issues

- Set the proxy URL in Settings → Proxy
- Enable **Insecure Skip TLS** if behind a corporate MITM proxy
- Restart the app after changing proxy settings

### Kubernetes context not working

- Verify the kubeconfig path exists and is readable
- Check the context name matches one in your kubeconfig (`kubectl config get-contexts`)
- Ensure the cluster is reachable from your machine

### Discovery data is stale

- Discovery caches are time-based. Navigate to the **Mind Map → Integrations** tab
- Click **Refresh** to force re-discovery
- Check `~/.squad_logic/discovery/` for cached JSON files

### LLM responses are slow or fail

- Check your LLM provider API key is valid
- For Ollama, ensure the server is running (`ollama serve`)
- Verify API key / token is stored correctly in the vault (Settings → Credentials)
- For corporate environments, ensure the proxy allows connections to the LLM endpoint

---

*SquadLogic — Your AI-powered engineering assistant.*
