package kubectl

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"github.com/squadlogic/squadlogic/internal/config"
	"github.com/squadlogic/squadlogic/internal/utils"
)

// Runner executes kubectl commands against a Kubernetes cluster.
type Runner struct {
	cfg         config.KubernetesConfig
	kubectlPath string    // cached absolute path to kubectl binary
	pathOnce    sync.Once // ensures we resolve the path only once

	// Port forwarding
	portForwards   map[string]*PortForward // id → active forward
	portForwardsMu sync.Mutex
}

// PortForward represents an active kubectl port-forward process.
type PortForward struct {
	ID        string `json:"id"`
	Namespace string `json:"namespace"`
	Resource  string `json:"resource"` // e.g. "pod/my-pod" or "svc/my-svc"
	LocalPort int    `json:"localPort"`
	RemotePort int   `json:"remotePort"`
	cmd       *exec.Cmd
	cancel    context.CancelFunc
}

// NewRunner creates a kubectl runner from config.
func NewRunner(cfg config.KubernetesConfig) *Runner {
	r := &Runner{cfg: cfg, portForwards: make(map[string]*PortForward)}
	r.resolveKubectlPath()
	return r
}

// resolveKubectlPath finds the kubectl binary by checking PATH first,
// then probing common install locations. Packaged macOS .app and Windows
// .exe bundles inherit a minimal PATH that typically excludes Homebrew,
// user-local bins, and program-files directories.
func (r *Runner) resolveKubectlPath() {
	r.pathOnce.Do(func() {
		// 1. Try standard PATH lookup
		if p, err := exec.LookPath("kubectl"); err == nil {
			r.kubectlPath = p
			return
		}

		// 2. Probe well-known install directories
		candidates := kubectlCandidatePaths()
		for _, c := range candidates {
			if info, err := os.Stat(c); err == nil && !info.IsDir() {
				r.kubectlPath = c
				return
			}
		}
	})
}

// kubectlCandidatePaths returns OS-specific directories where kubectl
// is commonly installed.
func kubectlCandidatePaths() []string {
	home, _ := os.UserHomeDir()

	if runtime.GOOS == "windows" {
		pf := os.Getenv("ProgramFiles")
		if pf == "" {
			pf = `C:\Program Files`
		}
		la := os.Getenv("LOCALAPPDATA")
		return []string{
			filepath.Join(pf, "kubectl", "kubectl.exe"),
			filepath.Join(home, ".kube", "kubectl.exe"),
			filepath.Join(home, "bin", "kubectl.exe"),
			`C:\usr\local\bin\kubectl.exe`,
			filepath.Join(la, "Microsoft", "WinGet", "Links", "kubectl.exe"),
			filepath.Join(pf, "Docker", "Docker", "resources", "bin", "kubectl.exe"),
			filepath.Join(pf, "Microsoft SDKs", "Azure", "CLI2", "wbin", "kubectl.exe"),
		}
	}

	// macOS / Linux
	return []string{
		"/usr/local/bin/kubectl",
		"/opt/homebrew/bin/kubectl",           // Apple Silicon Homebrew
		"/home/linuxbrew/.linuxbrew/bin/kubectl", // Linuxbrew
		filepath.Join(home, "bin", "kubectl"),
		filepath.Join(home, ".local", "bin", "kubectl"),
		"/snap/bin/kubectl",
		"/usr/bin/kubectl",
		"/opt/local/bin/kubectl",               // MacPorts
		filepath.Join(home, ".rd", "bin", "kubectl"), // Rancher Desktop
		"/Applications/Docker.app/Contents/Resources/bin/kubectl", // Docker Desktop
	}
}

// PodInfo represents basic pod information.
type PodInfo struct {
	Name      string `json:"name"`
	Namespace string `json:"namespace"`
	Status    string `json:"status"`
	Ready     string `json:"ready"`
	Restarts  int    `json:"restarts"`
	Age       string `json:"age"`
	Node      string `json:"node"`
}

// PodList is a K8s pod list response.
type PodList struct {
	Items []struct {
		Metadata struct {
			Name      string `json:"name"`
			Namespace string `json:"namespace"`
		} `json:"metadata"`
		Status struct {
			Phase             string `json:"phase"`
			ContainerStatuses []struct {
				Ready        bool `json:"ready"`
				RestartCount int  `json:"restartCount"`
			} `json:"containerStatuses"`
		} `json:"status"`
		Spec struct {
			NodeName string `json:"nodeName"`
		} `json:"spec"`
	} `json:"items"`
}

// run executes a kubectl command with the configured kubeconfig and context.
func (r *Runner) run(ctx context.Context, args ...string) ([]byte, error) {
	cmdArgs := make([]string, 0, len(args)+4)
	if r.cfg.KubeconfigPath != "" {
		cmdArgs = append(cmdArgs, "--kubeconfig", r.cfg.KubeconfigPath)
	}
	if r.cfg.Context != "" {
		cmdArgs = append(cmdArgs, "--context", r.cfg.Context)
	}
	cmdArgs = append(cmdArgs, args...)

	kPath := r.kubectlPath
	if kPath == "" {
		kPath = "kubectl" // fall back to bare name for PATH lookup
	}
	cmd := exec.CommandContext(ctx, kPath, cmdArgs...)
	utils.HideWindow(cmd)
	// Strip proxy env vars so kubectl talks directly to the K8s API server
	// instead of routing through the corporate proxy (which breaks TLS).
	// Also augment PATH so credential plugins (kubelogin, etc.) are found
	// even in packaged .app/.exe bundles that inherit a minimal PATH.
	cmd.Env = augmentPath(filterProxyEnv(os.Environ()))
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		clean := cleanKubectlStderr(stderr.String())
		return nil, fmt.Errorf("kubectl %s: %s: %w", strings.Join(args, " "), clean, err)
	}
	return stdout.Bytes(), nil
}

// cleanKubectlStderr strips noisy informational log lines that kubectl writes
// to stderr even on success or well-understood failures, and maps common
// connection errors to human-readable messages.
//
// kubectl (and its client-go dependency) emits lines like:
//
//	E0414 19:44:27.502023 15261 memcache.go:265] "Unhandled Error" err="..."
//
// These are client-go cache-refresh warnings that appear whenever the API
// server is unreachable. They are not actionable and should not be surfaced
// verbatim to the user.
func cleanKubectlStderr(raw string) string {
	lines := strings.Split(raw, "\n")
	var kept []string
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		// Strip client-go/memcache noise: lines that start with a log-level
		// prefix like "E0414 19:44:27.502023 15261 memcache.go:265]"
		// Pattern: single capital letter, 4-digit date, space, time, space, PID, space, file:line]
		if isKubectlLogSpam(trimmed) {
			continue
		}
		kept = append(kept, trimmed)
	}

	msg := strings.Join(kept, "; ")
	if msg == "" {
		msg = strings.TrimSpace(raw)
	}

	// Map well-known connection errors to friendly messages
	lower := strings.ToLower(msg)
	switch {
	case strings.Contains(lower, "connection refused"):
		return "Kubernetes cluster is not reachable (connection refused). " +
			"Check that your cluster is running and the kubeconfig context is correct."
	case strings.Contains(lower, "i/o timeout") || strings.Contains(lower, "context deadline exceeded"):
		return "Kubernetes cluster connection timed out. " +
			"Ensure the cluster API server is reachable from this machine."
	case strings.Contains(lower, "no such host") || strings.Contains(lower, "name does not resolve"):
		return "Cannot resolve the Kubernetes API server hostname. " +
			"Check your kubeconfig server URL."
	case strings.Contains(lower, "no server found") || strings.Contains(lower, "server has asked for the client"):
		return "No Kubernetes context configured. " +
			"Set a cluster context in Settings → Kubernetes."
	case strings.Contains(lower, "unauthorized") || strings.Contains(lower, "forbidden"):
		return "Access denied by Kubernetes API server. " +
			"Check your kubeconfig credentials or RBAC permissions."
	}
	return msg
}

// isKubectlLogSpam returns true for client-go structured log lines that
// kubectl writes to stderr as informational noise (E/W/I/D log level lines).
// Example: "E0414 19:44:27.502023 15261 memcache.go:265] \"Unhandled Error\" ..."
func isKubectlLogSpam(line string) bool {
	if len(line) < 2 {
		return false
	}
	// Must start with a log level letter
	switch line[0] {
	case 'E', 'W', 'I', 'D':
	default:
		return false
	}
	// Second character must be a digit (start of MMDD date)
	if line[1] < '0' || line[1] > '9' {
		return false
	}
	// Must contain a file:line] pattern typical of glog/klog
	return strings.Contains(line, ".go:") && strings.Contains(line, "]")
}


// filterProxyEnv returns a copy of env with HTTP/HTTPS proxy variables removed.
// This prevents the corporate proxy from intercepting kubectl ↔ K8s API server traffic.
func filterProxyEnv(env []string) []string {
	out := make([]string, 0, len(env))
	for _, e := range env {
		upper := strings.ToUpper(e)
		if strings.HasPrefix(upper, "HTTP_PROXY=") ||
			strings.HasPrefix(upper, "HTTPS_PROXY=") ||
			strings.HasPrefix(upper, "NO_PROXY=") {
			continue
		}
		out = append(out, e)
	}
	return out
}

// augmentPath enriches the PATH environment variable with well-known
// directories where kubectl credential plugins (kubelogin, gke-gcloud-auth-plugin,
// aws-iam-authenticator, etc.) are commonly installed.
// Packaged macOS .app and Windows .exe bundles inherit a minimal PATH that
// excludes Homebrew, user-local bins, and other typical install locations,
// causing kubectl's exec-based credential plugins to fail.
func augmentPath(env []string) []string {
	extraDirs := credentialPluginDirs()
	if len(extraDirs) == 0 {
		return env
	}

	extraPATH := strings.Join(extraDirs, string(os.PathListSeparator))

	for i, e := range env {
		if strings.HasPrefix(e, "PATH=") || strings.HasPrefix(e, "path=") {
			env[i] = e + string(os.PathListSeparator) + extraPATH
			return env
		}
	}
	// No PATH found (unlikely); add one
	return append(env, "PATH="+extraPATH)
}

// credentialPluginDirs returns OS-specific directories where kubectl credential
// plugins are commonly installed.
func credentialPluginDirs() []string {
	home, _ := os.UserHomeDir()

	if runtime.GOOS == "windows" {
		pf := os.Getenv("ProgramFiles")
		if pf == "" {
			pf = `C:\Program Files`
		}
		pfx86 := os.Getenv("ProgramFiles(x86)")
		if pfx86 == "" {
			pfx86 = `C:\Program Files (x86)`
		}
		la := os.Getenv("LOCALAPPDATA")
		sysRoot := os.Getenv("SystemRoot")
		if sysRoot == "" {
			sysRoot = `C:\Windows`
		}
		return []string{
			// System directories — required for cmd.exe which credential
			// plugins (kubelogin/Azure CLI) exec as a sub-process.
			filepath.Join(sysRoot, "System32"),
			filepath.Join(sysRoot, "System32", "Wbem"),
			filepath.Join(sysRoot, "System32", "WindowsPowerShell", "v1.0"),

			// Azure CLI — kubelogin's AzureCLICredential invokes az.cmd
			filepath.Join(pf, "Microsoft SDKs", "Azure", "CLI2", "wbin"),
			filepath.Join(pfx86, "Microsoft SDKs", "Azure", "CLI2", "wbin"),
			filepath.Join(la, "Programs", "Azure CLI"),

			// kubelogin
			filepath.Join(home, ".azure-kubelogin"),
			filepath.Join(pf, "kubelogin"),
			filepath.Join(la, "kubelogin"),

			// General
			filepath.Join(home, "bin"),
			filepath.Join(home, ".local", "bin"),
			filepath.Join(la, "Microsoft", "WinGet", "Links"),
			filepath.Join(pf, "Docker", "Docker", "resources", "bin"),
			`C:\usr\local\bin`,
		}
	}

	// macOS / Linux
	return []string{
		"/usr/local/bin",
		"/opt/homebrew/bin",                        // Apple Silicon Homebrew
		filepath.Join(home, "bin"),
		filepath.Join(home, ".local", "bin"),
		filepath.Join(home, ".azure-kubelogin"),
		"/home/linuxbrew/.linuxbrew/bin",
		"/snap/bin",
		"/usr/bin",
		"/opt/local/bin",                            // MacPorts
		filepath.Join(home, ".rd", "bin"),            // Rancher Desktop
		"/Applications/Docker.app/Contents/Resources/bin",
	}
}

// GetPods returns pods in the specified namespace.
func (r *Runner) GetPods(ctx context.Context, namespace string) ([]PodInfo, error) {
	if namespace == "" {
		namespace = r.cfg.Namespace
	}
	if namespace == "" {
		namespace = "default"
	}

	out, err := r.run(ctx, "get", "pods", "-n", namespace, "-o", "json")
	if err != nil {
		return nil, err
	}

	var podList PodList
	if err := json.Unmarshal(out, &podList); err != nil {
		return nil, fmt.Errorf("parse pod list: %w", err)
	}

	var pods []PodInfo
	for _, item := range podList.Items {
		pi := PodInfo{
			Name:      item.Metadata.Name,
			Namespace: item.Metadata.Namespace,
			Status:    item.Status.Phase,
			Node:      item.Spec.NodeName,
		}
		readyCount := 0
		total := len(item.Status.ContainerStatuses)
		for _, cs := range item.Status.ContainerStatuses {
			if cs.Ready {
				readyCount++
			}
			pi.Restarts += cs.RestartCount
		}
		pi.Ready = fmt.Sprintf("%d/%d", readyCount, total)
		pods = append(pods, pi)
	}
	return pods, nil
}

// LogFilterOpts holds optional filters for pod log queries.
type LogFilterOpts struct {
	SinceTime    string // RFC3339 timestamp for --since-time
	SinceSeconds string // duration like "5m", "1h" for --since
	Timestamps   bool   // include timestamps in output
	Keywords     []string // grep keywords (OR match) applied after fetch
}

// GetPodLogs returns the logs from a specific pod (last N lines).
func (r *Runner) GetPodLogs(ctx context.Context, namespace, podName, container string, tailLines int) (string, error) {
	return r.GetPodLogsFiltered(ctx, namespace, podName, container, tailLines, nil)
}

// GetPodLogsFiltered returns pod logs with optional time-range and keyword filtering.
func (r *Runner) GetPodLogsFiltered(ctx context.Context, namespace, podName, container string, tailLines int, opts *LogFilterOpts) (string, error) {
	if namespace == "" {
		namespace = r.cfg.Namespace
	}
	if tailLines <= 0 {
		tailLines = 100
	}

	args := []string{"logs", podName, "-n", namespace, "--tail", fmt.Sprintf("%d", tailLines)}
	if container != "" {
		args = append(args, "-c", container)
	}
	args = appendLogFilterArgs(args, opts)

	out, err := r.run(ctx, args...)
	if err != nil {
		return "", err
	}
	return filterLogLines(string(out), opts), nil
}

// GetPodLogsAllContainers returns logs from all containers in a pod (last N lines).
func (r *Runner) GetPodLogsAllContainers(ctx context.Context, namespace, podName string, tailLines int) (string, error) {
	return r.GetPodLogsAllContainersFiltered(ctx, namespace, podName, tailLines, nil)
}

// GetPodLogsAllContainersFiltered returns all-container logs with optional filtering.
func (r *Runner) GetPodLogsAllContainersFiltered(ctx context.Context, namespace, podName string, tailLines int, opts *LogFilterOpts) (string, error) {
	if namespace == "" {
		namespace = r.cfg.Namespace
	}
	if tailLines <= 0 {
		tailLines = 100
	}

	args := []string{"logs", podName, "-n", namespace, "--tail", fmt.Sprintf("%d", tailLines), "--all-containers", "--prefix"}
	args = appendLogFilterArgs(args, opts)

	out, err := r.run(ctx, args...)
	if err != nil {
		return "", err
	}
	return filterLogLines(string(out), opts), nil
}

// appendLogFilterArgs adds time-range flags to kubectl args.
func appendLogFilterArgs(args []string, opts *LogFilterOpts) []string {
	if opts == nil {
		return args
	}
	if opts.SinceTime != "" {
		args = append(args, "--since-time="+opts.SinceTime)
	} else if opts.SinceSeconds != "" {
		args = append(args, "--since="+opts.SinceSeconds)
	}
	if opts.Timestamps {
		args = append(args, "--timestamps")
	}
	return args
}

// filterLogLines applies keyword grep filtering to log output.
func filterLogLines(logs string, opts *LogFilterOpts) string {
	if opts == nil || len(opts.Keywords) == 0 {
		return logs
	}
	lines := strings.Split(logs, "\n")
	var filtered []string
	for _, line := range lines {
		lower := strings.ToLower(line)
		for _, kw := range opts.Keywords {
			if strings.Contains(lower, strings.ToLower(kw)) {
				filtered = append(filtered, line)
				break
			}
		}
	}
	if len(filtered) == 0 {
		return ""
	}
	return strings.Join(filtered, "\n")
}

// GetEvents returns recent K8s events in a namespace.
func (r *Runner) GetEvents(ctx context.Context, namespace string) (string, error) {
	if namespace == "" {
		namespace = r.cfg.Namespace
	}
	out, err := r.run(ctx, "get", "events", "-n", namespace, "--sort-by=.lastTimestamp")
	if err != nil {
		return "", err
	}
	return string(out), nil
}

// GetDeployments returns deployment info in a namespace.
func (r *Runner) GetDeployments(ctx context.Context, namespace string) (string, error) {
	if namespace == "" {
		namespace = r.cfg.Namespace
	}
	out, err := r.run(ctx, "get", "deployments", "-n", namespace, "-o", "wide")
	if err != nil {
		return "", err
	}
	return string(out), nil
}

// GetServices returns services in a namespace.
func (r *Runner) GetServices(ctx context.Context, namespace string) (string, error) {
	if namespace == "" {
		namespace = r.cfg.Namespace
	}
	out, err := r.run(ctx, "get", "services", "-n", namespace, "-o", "wide")
	if err != nil {
		return "", err
	}
	return string(out), nil
}

// GetNamespaces returns all namespaces.
func (r *Runner) GetNamespaces(ctx context.Context) ([]string, error) {
	out, err := r.run(ctx, "get", "namespaces", "-o", "jsonpath={.items[*].metadata.name}")
	if err != nil {
		return nil, err
	}
	names := strings.Fields(string(out))
	return names, nil
}

// GetContexts returns all available kubectl contexts.
func (r *Runner) GetContexts(ctx context.Context) ([]string, error) {
	out, err := r.run(ctx, "config", "get-contexts", "-o", "name")
	if err != nil {
		return nil, err
	}
	var contexts []string
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if line != "" {
			contexts = append(contexts, line)
		}
	}
	return contexts, nil
}

// DescribePod returns detailed info about a specific pod.
func (r *Runner) DescribePod(ctx context.Context, namespace, podName string) (string, error) {
	if namespace == "" {
		namespace = r.cfg.Namespace
	}
	out, err := r.run(ctx, "describe", "pod", podName, "-n", namespace)
	if err != nil {
		return "", err
	}
	return string(out), nil
}

// SetContext changes the active kubectl context at runtime.
func (r *Runner) SetContext(ctx string) {
	r.cfg.Context = ctx
}

// SetKubeconfigPath changes the kubeconfig path at runtime.
func (r *Runner) SetKubeconfigPath(path string) {
	r.cfg.KubeconfigPath = path
}

// GetCurrentContext returns the currently configured context (from config or runtime override).
func (r *Runner) GetCurrentContext() string {
	return r.cfg.Context
}

// Available returns true if kubectl can be found (on PATH or at a known location).
func (r *Runner) Available() bool {
	// Re-resolve in case PATH changed since startup (e.g. user installed kubectl)
	if r.kubectlPath == "" {
		r.pathOnce = sync.Once{} // reset so we probe again
		r.resolveKubectlPath()
	}
	return r.kubectlPath != ""
}

// GetJSON runs `kubectl get <resource> -n <namespace> -o json` and returns raw JSON bytes.
func (r *Runner) GetJSON(ctx context.Context, namespace, resource string) ([]byte, error) {
	if namespace == "" {
		namespace = r.cfg.Namespace
	}
	if namespace == "" {
		namespace = "default"
	}
	return r.run(ctx, "get", resource, "-n", namespace, "-o", "json")
}

// PodMetrics holds CPU/memory usage for a single pod.
type PodMetrics struct {
	Name      string `json:"name"`
	Namespace string `json:"namespace"`
	CPU       string `json:"cpu"`
	Memory    string `json:"memory"`
}

// NodeMetrics holds CPU/memory usage for a single node.
type NodeMetrics struct {
	Name      string `json:"name"`
	CPU       string `json:"cpu"`
	CPUPct    string `json:"cpu_pct"`
	Memory    string `json:"memory"`
	MemoryPct string `json:"memory_pct"`
}

// TopPods returns resource usage (CPU/memory) for pods in a namespace.
// Requires metrics-server to be installed in the cluster.
func (r *Runner) TopPods(ctx context.Context, namespace string) ([]PodMetrics, error) {
	if namespace == "" {
		namespace = r.cfg.Namespace
	}
	if namespace == "" {
		namespace = "default"
	}
	out, err := r.run(ctx, "top", "pods", "-n", namespace, "--no-headers")
	if err != nil {
		return nil, err
	}
	var metrics []PodMetrics
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 3 {
			continue
		}
		metrics = append(metrics, PodMetrics{
			Name:      fields[0],
			Namespace: namespace,
			CPU:       fields[1],
			Memory:    fields[2],
		})
	}
	return metrics, nil
}

// TopNodes returns resource usage (CPU/memory) for all cluster nodes.
// Requires metrics-server to be installed in the cluster.
func (r *Runner) TopNodes(ctx context.Context) ([]NodeMetrics, error) {
	out, err := r.run(ctx, "top", "nodes", "--no-headers")
	if err != nil {
		return nil, err
	}
	var metrics []NodeMetrics
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 5 {
			continue
		}
		metrics = append(metrics, NodeMetrics{
			Name:      fields[0],
			CPU:       fields[1],
			CPUPct:    fields[2],
			Memory:    fields[3],
			MemoryPct: fields[4],
		})
	}
	return metrics, nil
}

// Exec runs a command inside a pod and returns the combined stdout output.
func (r *Runner) Exec(ctx context.Context, namespace, pod, container string, command []string) (string, error) {
	if namespace == "" {
		namespace = r.cfg.Namespace
	}
	if namespace == "" {
		namespace = "default"
	}
	if len(command) == 0 {
		return "", fmt.Errorf("no command specified")
	}
	args := []string{"exec", pod, "-n", namespace}
	if container != "" {
		args = append(args, "-c", container)
	}
	args = append(args, "--")
	args = append(args, command...)
	out, err := r.run(ctx, args...)
	if err != nil {
		return "", err
	}
	return string(out), nil
}

// --- Cluster-wide (all-namespaces) methods ---

// GetAllPods returns pods across all namespaces in the cluster.
func (r *Runner) GetAllPods(ctx context.Context) ([]PodInfo, error) {
	out, err := r.run(ctx, "get", "pods", "--all-namespaces", "-o", "json")
	if err != nil {
		return nil, err
	}
	var podList PodList
	if err := json.Unmarshal(out, &podList); err != nil {
		return nil, fmt.Errorf("parse pod list: %w", err)
	}
	var pods []PodInfo
	for _, item := range podList.Items {
		pi := PodInfo{
			Name:      item.Metadata.Name,
			Namespace: item.Metadata.Namespace,
			Status:    item.Status.Phase,
			Node:      item.Spec.NodeName,
		}
		readyCount := 0
		total := len(item.Status.ContainerStatuses)
		for _, cs := range item.Status.ContainerStatuses {
			if cs.Ready {
				readyCount++
			}
			pi.Restarts += cs.RestartCount
		}
		pi.Ready = fmt.Sprintf("%d/%d", readyCount, total)
		pods = append(pods, pi)
	}
	return pods, nil
}

// GetAllDeployments returns deployments across all namespaces.
func (r *Runner) GetAllDeployments(ctx context.Context) (string, error) {
	out, err := r.run(ctx, "get", "deployments", "--all-namespaces", "-o", "wide")
	if err != nil {
		return "", err
	}
	return string(out), nil
}

// GetAllServices returns services across all namespaces.
func (r *Runner) GetAllServices(ctx context.Context) (string, error) {
	out, err := r.run(ctx, "get", "services", "--all-namespaces", "-o", "wide")
	if err != nil {
		return "", err
	}
	return string(out), nil
}

// GetAllEvents returns events across all namespaces.
func (r *Runner) GetAllEvents(ctx context.Context) (string, error) {
	out, err := r.run(ctx, "get", "events", "--all-namespaces", "--sort-by=.lastTimestamp")
	if err != nil {
		return "", err
	}
	return string(out), nil
}

// GetAllJSON runs `kubectl get <resource> --all-namespaces -o json` and returns raw JSON.
func (r *Runner) GetAllJSON(ctx context.Context, resource string) ([]byte, error) {
	return r.run(ctx, "get", resource, "--all-namespaces", "-o", "json")
}

// TopAllPods returns resource usage for pods across all namespaces.
func (r *Runner) TopAllPods(ctx context.Context) ([]PodMetrics, error) {
	out, err := r.run(ctx, "top", "pods", "--all-namespaces", "--no-headers")
	if err != nil {
		return nil, err
	}
	var metrics []PodMetrics
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 4 {
			continue
		}
		metrics = append(metrics, PodMetrics{
			Namespace: fields[0],
			Name:      fields[1],
			CPU:       fields[2],
			Memory:    fields[3],
		})
	}
	return metrics, nil
}

// GetContextName returns a display name for this runner's context.
func (r *Runner) GetContextName() string {
	if r.cfg.Context != "" {
		return r.cfg.Context
	}
	return "(default)"
}

// GetConfig returns the runner's config (for external inspection).
func (r *Runner) GetConfig() config.KubernetesConfig {
	return r.cfg
}

// --- Resource CRUD methods (Lens-like functionality) ---

// RunRaw exposes the internal run method for arbitrary kubectl commands.
func (r *Runner) RunRaw(ctx context.Context, args ...string) ([]byte, error) {
	return r.run(ctx, args...)
}

// GetResource returns a single resource as raw JSON.
// kind is the K8s resource type (e.g. "deployment", "configmap", "service").
// If name is empty, returns the list of all resources of that kind.
// If namespace is "__all__", uses --all-namespaces.
func (r *Runner) GetResource(ctx context.Context, kind, namespace, name string) ([]byte, error) {
	allNamespaces := namespace == "__all__"
	if !allNamespaces {
		if namespace == "" {
			namespace = r.cfg.Namespace
		}
		if namespace == "" {
			namespace = "default"
		}
	}
	args := []string{"get", kind}
	if name != "" {
		args = append(args, name)
	}
	if allNamespaces {
		args = append(args, "--all-namespaces")
	} else {
		args = append(args, "-n", namespace)
	}
	args = append(args, "-o", "json")
	return r.run(ctx, args...)
}

// GetClusterResource returns a cluster-scoped resource (no namespace).
func (r *Runner) GetClusterResource(ctx context.Context, kind, name string) ([]byte, error) {
	args := []string{"get", kind}
	if name != "" {
		args = append(args, name)
	}
	args = append(args, "-o", "json")
	return r.run(ctx, args...)
}

// ApplyYAML applies a YAML manifest via kubectl apply.
func (r *Runner) ApplyYAML(ctx context.Context, yaml string) (string, error) {
	if yaml == "" {
		return "", fmt.Errorf("empty YAML")
	}
	kPath := r.kubectlPath
	if kPath == "" {
		kPath = "kubectl"
	}
	cmdArgs := make([]string, 0, 6)
	if r.cfg.KubeconfigPath != "" {
		cmdArgs = append(cmdArgs, "--kubeconfig", r.cfg.KubeconfigPath)
	}
	if r.cfg.Context != "" {
		cmdArgs = append(cmdArgs, "--context", r.cfg.Context)
	}
	cmdArgs = append(cmdArgs, "apply", "-f", "-")

	cmd := exec.CommandContext(ctx, kPath, cmdArgs...)
	utils.HideWindow(cmd)
	cmd.Env = augmentPath(filterProxyEnv(os.Environ()))
	cmd.Stdin = strings.NewReader(yaml)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("kubectl apply: %s: %w", stderr.String(), err)
	}
	return stdout.String(), nil
}

// DeleteResource deletes a specific resource.
func (r *Runner) DeleteResource(ctx context.Context, kind, namespace, name string) (string, error) {
	if name == "" {
		return "", fmt.Errorf("resource name required")
	}
	args := []string{"delete", kind, name}
	if namespace != "" {
		args = append(args, "-n", namespace)
	}
	out, err := r.run(ctx, args...)
	if err != nil {
		return "", err
	}
	return string(out), nil
}

// ScaleDeployment scales a deployment to the specified replicas.
func (r *Runner) ScaleDeployment(ctx context.Context, namespace, name string, replicas int) (string, error) {
	if namespace == "" {
		namespace = r.cfg.Namespace
	}
	if namespace == "" {
		namespace = "default"
	}
	out, err := r.run(ctx, "scale", "deployment", name, "-n", namespace,
		"--replicas", fmt.Sprintf("%d", replicas))
	if err != nil {
		return "", err
	}
	return string(out), nil
}

// RestartDeployment performs a rolling restart of a deployment.
func (r *Runner) RestartDeployment(ctx context.Context, namespace, name string) (string, error) {
	if namespace == "" {
		namespace = r.cfg.Namespace
	}
	if namespace == "" {
		namespace = "default"
	}
	out, err := r.run(ctx, "rollout", "restart", "deployment", name, "-n", namespace)
	if err != nil {
		return "", err
	}
	return string(out), nil
}

// GetCRDs returns all Custom Resource Definitions in the cluster.
func (r *Runner) GetCRDs(ctx context.Context) ([]byte, error) {
	return r.run(ctx, "get", "crds", "-o", "json")
}

// GetCRDResources returns instances of a specific CRD type in a namespace.
func (r *Runner) GetCRDResources(ctx context.Context, crdKind, namespace string) ([]byte, error) {
	if namespace == "" {
		namespace = r.cfg.Namespace
	}
	if namespace == "" {
		namespace = "default"
	}
	return r.run(ctx, "get", crdKind, "-n", namespace, "-o", "json")
}

// GetAPIResources returns a list of available API resource types (for discovery).
func (r *Runner) GetAPIResources(ctx context.Context) (string, error) {
	out, err := r.run(ctx, "api-resources", "--verbs=list", "--no-headers")
	if err != nil {
		return "", err
	}
	return string(out), nil
}

// DescribeResource returns detailed info about a specific resource.
func (r *Runner) DescribeResource(ctx context.Context, kind, namespace, name string) (string, error) {
	args := []string{"describe", kind, name}
	if namespace != "" {
		args = append(args, "-n", namespace)
	}
	out, err := r.run(ctx, args...)
	if err != nil {
		return "", err
	}
	return string(out), nil
}

// GetContainers returns container names for a specific pod.
func (r *Runner) GetContainers(ctx context.Context, namespace, podName string) ([]string, error) {
	if namespace == "" {
		namespace = r.cfg.Namespace
	}
	if namespace == "" {
		namespace = "default"
	}
	out, err := r.run(ctx, "get", "pod", podName, "-n", namespace,
		"-o", "jsonpath={.spec.containers[*].name}")
	if err != nil {
		return nil, err
	}
	names := strings.Fields(string(out))
	return names, nil
}

// --- Port Forwarding ---

// StartPortForward starts a kubectl port-forward background process.
// resource should be "pod/name" or "svc/name".
func (r *Runner) StartPortForward(namespace, resource string, localPort, remotePort int) (*PortForward, error) {
	if namespace == "" {
		namespace = r.cfg.Namespace
	}
	if namespace == "" {
		namespace = "default"
	}

	id := fmt.Sprintf("%s/%s/%d:%d", namespace, resource, localPort, remotePort)

	r.portForwardsMu.Lock()
	if _, exists := r.portForwards[id]; exists {
		r.portForwardsMu.Unlock()
		return nil, fmt.Errorf("port-forward already active: %s", id)
	}
	r.portForwardsMu.Unlock()

	kPath := r.kubectlPath
	if kPath == "" {
		kPath = "kubectl"
	}

	cmdArgs := make([]string, 0, 8)
	if r.cfg.KubeconfigPath != "" {
		cmdArgs = append(cmdArgs, "--kubeconfig", r.cfg.KubeconfigPath)
	}
	if r.cfg.Context != "" {
		cmdArgs = append(cmdArgs, "--context", r.cfg.Context)
	}
	cmdArgs = append(cmdArgs, "port-forward", "-n", namespace, resource,
		fmt.Sprintf("%d:%d", localPort, remotePort))

	ctx, cancel := context.WithCancel(context.Background())
	cmd := exec.CommandContext(ctx, kPath, cmdArgs...)
	utils.HideWindow(cmd)
	cmd.Env = augmentPath(filterProxyEnv(os.Environ()))

	if err := cmd.Start(); err != nil {
		cancel()
		return nil, fmt.Errorf("failed to start port-forward: %w", err)
	}

	pf := &PortForward{
		ID:         id,
		Namespace:  namespace,
		Resource:   resource,
		LocalPort:  localPort,
		RemotePort: remotePort,
		cmd:        cmd,
		cancel:     cancel,
	}

	// Clean up when the process exits
	go func() {
		_ = cmd.Wait()
		r.portForwardsMu.Lock()
		delete(r.portForwards, id)
		r.portForwardsMu.Unlock()
	}()

	r.portForwardsMu.Lock()
	r.portForwards[id] = pf
	r.portForwardsMu.Unlock()

	return pf, nil
}

// StopPortForward stops an active port-forward by ID.
func (r *Runner) StopPortForward(id string) error {
	r.portForwardsMu.Lock()
	pf, exists := r.portForwards[id]
	if exists {
		delete(r.portForwards, id)
	}
	r.portForwardsMu.Unlock()

	if !exists {
		return fmt.Errorf("port-forward not found: %s", id)
	}
	pf.cancel()
	return nil
}

// ListPortForwards returns all active port-forwards.
func (r *Runner) ListPortForwards() []PortForward {
	r.portForwardsMu.Lock()
	defer r.portForwardsMu.Unlock()

	result := make([]PortForward, 0, len(r.portForwards))
	for _, pf := range r.portForwards {
		result = append(result, PortForward{
			ID:         pf.ID,
			Namespace:  pf.Namespace,
			Resource:   pf.Resource,
			LocalPort:  pf.LocalPort,
			RemotePort: pf.RemotePort,
		})
	}
	return result
}

// StopAllPortForwards stops all active port-forwards (called on shutdown).
func (r *Runner) StopAllPortForwards() {
	r.portForwardsMu.Lock()
	defer r.portForwardsMu.Unlock()

	for id, pf := range r.portForwards {
		pf.cancel()
		delete(r.portForwards, id)
	}
}
