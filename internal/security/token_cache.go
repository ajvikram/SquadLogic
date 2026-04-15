package security

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// TokenCache provides in-memory + disk caching for OAuth tokens with TTL-aware refresh.
type TokenCache struct {
	mu       sync.RWMutex
	tokens   map[string]*Token
	diskPath string
}

// NewTokenCache creates a token cache with optional disk persistence.
func NewTokenCache(diskPath string) *TokenCache {
	tc := &TokenCache{
		tokens:   make(map[string]*Token),
		diskPath: diskPath,
	}

	if diskPath != "" {
		tc.loadFromDisk()
	}

	return tc
}

// Get retrieves a token by cache key.
func (tc *TokenCache) Get(key string) *Token {
	tc.mu.RLock()
	defer tc.mu.RUnlock()
	return tc.tokens[key]
}

// Set stores a token by cache key.
func (tc *TokenCache) Set(key string, token *Token) {
	tc.mu.Lock()
	tc.tokens[key] = token
	tc.mu.Unlock()

	if tc.diskPath != "" {
		tc.saveToDisk()
	}
}

// Clear removes tokens matching a prefix.
func (tc *TokenCache) Clear(prefix string) {
	tc.mu.Lock()
	for key := range tc.tokens {
		if strings.HasPrefix(key, prefix) {
			delete(tc.tokens, key)
		}
	}
	tc.mu.Unlock()

	if tc.diskPath != "" {
		tc.saveToDisk()
	}
}

// CleanExpired removes all expired tokens.
func (tc *TokenCache) CleanExpired() {
	tc.mu.Lock()
	defer tc.mu.Unlock()

	now := time.Now()
	for key, token := range tc.tokens {
		if now.After(token.ExpiresAt) && token.RefreshToken == "" {
			delete(tc.tokens, key)
		}
	}
}

func (tc *TokenCache) saveToDisk() {
	tc.mu.RLock()
	defer tc.mu.RUnlock()

	if err := os.MkdirAll(filepath.Dir(tc.diskPath), 0700); err != nil {
		return
	}

	data, err := json.Marshal(tc.tokens)
	if err != nil {
		return
	}

	_ = os.WriteFile(tc.diskPath, data, 0600)
}

func (tc *TokenCache) loadFromDisk() {
	data, err := os.ReadFile(tc.diskPath)
	if err != nil {
		return
	}

	tc.mu.Lock()
	defer tc.mu.Unlock()

	_ = json.Unmarshal(data, &tc.tokens)
}
