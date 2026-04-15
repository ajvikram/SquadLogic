package skills

import (
	"fmt"
	"strings"

	"github.com/squadlogic/squadlogic/internal/security"
)

// SecretResolver resolves {{vault:name}} references in skill configs.
type SecretResolver struct {
	credStore *security.CredentialStore
}

// NewSecretResolver creates a secret resolver.
func NewSecretResolver(credStore *security.CredentialStore) *SecretResolver {
	return &SecretResolver{credStore: credStore}
}

// Resolve resolves a vault reference like "vault:staging-db" to its decrypted value.
func (sr *SecretResolver) Resolve(ref, requester string) ([]byte, error) {
	if !strings.HasPrefix(ref, "vault:") {
		return nil, fmt.Errorf("invalid secret reference: %q (expected vault:name)", ref)
	}

	name := strings.TrimPrefix(ref, "vault:")
	return sr.credStore.Get(name, requester)
}

// ResolveString resolves a reference and returns it as a string.
func (sr *SecretResolver) ResolveString(ref, requester string) (string, error) {
	val, err := sr.Resolve(ref, requester)
	if err != nil {
		return "", err
	}
	return string(val), nil
}

// ResolveTemplate replaces all {{vault:name}} patterns in a string.
func (sr *SecretResolver) ResolveTemplate(template, requester string) (string, error) {
	result := template
	for {
		start := strings.Index(result, "{{vault:")
		if start == -1 {
			break
		}
		end := strings.Index(result[start:], "}}")
		if end == -1 {
			break
		}
		end += start + 2

		ref := result[start+2 : end-2] // extract "vault:name"
		val, err := sr.ResolveString(ref, requester)
		if err != nil {
			return "", fmt.Errorf("resolve %q: %w", ref, err)
		}
		result = result[:start] + val + result[end:]
	}
	return result, nil
}
