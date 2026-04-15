package discovery

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/squadlogic/squadlogic/internal/kubectl"
)

// DiscoverNamespace performs lightweight resource discovery for a single K8s namespace.
// Runs three narrow kubectl calls: pods (count only), deployments, services.
func DiscoverNamespace(ctx context.Context, runner *kubectl.Runner, namespace string) (*NamespaceMeta, error) {
	if runner == nil || !runner.Available() {
		return nil, fmt.Errorf("kubectl not available")
	}

	meta := &NamespaceMeta{Name: namespace}

	// Pod count — lightweight JSON list
	pods, err := runner.GetPods(ctx, namespace)
	if err == nil {
		meta.PodCount = len(pods)
	}

	// Deployments — parse names from JSON
	meta.Deployments = getResourceNames(ctx, runner, namespace, "deployments")

	// Services — parse names from JSON
	meta.Services = getResourceNames(ctx, runner, namespace, "services")

	// ConfigMaps — just names
	meta.ConfigMaps = getResourceNames(ctx, runner, namespace, "configmaps")

	return meta, nil
}

// getResourceNames fetches just the names of a resource type via kubectl.
func getResourceNames(ctx context.Context, runner *kubectl.Runner, namespace, resource string) []string {
	out, err := runner.GetJSON(ctx, namespace, resource)
	if err != nil {
		return nil
	}

	var list struct {
		Items []struct {
			Metadata struct {
				Name string `json:"name"`
			} `json:"metadata"`
		} `json:"items"`
	}
	if json.Unmarshal(out, &list) != nil {
		return nil
	}

	names := make([]string, 0, len(list.Items))
	for _, it := range list.Items {
		if it.Metadata.Name != "" {
			names = append(names, it.Metadata.Name)
		}
	}
	return names
}

// DiscoverAllNamespaces discovers all namespaces and their resources.
// For large clusters, pass a filter to limit which namespaces get deep discovery.
func DiscoverAllNamespaces(ctx context.Context, runner *kubectl.Runner, filter []string) (*KubernetesMeta, error) {
	if runner == nil || !runner.Available() {
		return nil, fmt.Errorf("kubectl not available")
	}

	allNs, err := runner.GetNamespaces(ctx)
	if err != nil {
		return nil, fmt.Errorf("list namespaces: %w", err)
	}

	filterSet := make(map[string]bool, len(filter))
	for _, f := range filter {
		filterSet[strings.ToLower(f)] = true
	}

	meta := &KubernetesMeta{
		Context: runner.GetCurrentContext(),
	}

	for _, ns := range allNs {
		// If filter is set, only discover matching namespaces
		if len(filterSet) > 0 && !filterSet[strings.ToLower(ns)] {
			meta.Namespaces = append(meta.Namespaces, NamespaceMeta{Name: ns})
			continue
		}
		nsMeta, err := DiscoverNamespace(ctx, runner, ns)
		if err != nil {
			meta.Namespaces = append(meta.Namespaces, NamespaceMeta{Name: ns})
			continue
		}
		meta.Namespaces = append(meta.Namespaces, *nsMeta)
	}
	return meta, nil
}
