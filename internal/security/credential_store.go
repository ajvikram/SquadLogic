package security

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/squadlogic/squadlogic/internal/core"
)

// credentialEntry is the internal stored form with encrypted value.
type credentialEntry struct {
	core.Credential
	EncryptedValue []byte `json:"encrypted_value"`
}

// CredentialStore manages encrypted at-rest storage for secrets.
// Uses AES-256-GCM with a master key derived from the OS keychain.
type CredentialStore struct {
	mu        sync.RWMutex
	vaultDir  string
	masterKey []byte
	entries   map[string]*credentialEntry
	eventBus  *core.EventBus
}

// NewCredentialStore creates a new credential store.
// masterKey should be 32 bytes, derived from OS keychain via go-keyring.
func NewCredentialStore(vaultDir string, masterKey []byte, eventBus *core.EventBus) (*CredentialStore, error) {
	if len(masterKey) != 32 {
		return nil, fmt.Errorf("master key must be 32 bytes for AES-256")
	}

	cs := &CredentialStore{
		vaultDir:  vaultDir,
		masterKey: masterKey,
		entries:   make(map[string]*credentialEntry),
		eventBus:  eventBus,
	}

	if err := os.MkdirAll(vaultDir, 0700); err != nil {
		return nil, fmt.Errorf("create vault dir: %w", err)
	}

	if err := cs.loadFromDisk(); err != nil && !os.IsNotExist(err) {
		return nil, fmt.Errorf("load vault: %w", err)
	}

	return cs, nil
}

// Set stores or updates a credential.
func (cs *CredentialStore) Set(name string, credType core.CredentialType, env, description string, value []byte) error {
	cs.mu.Lock()
	defer cs.mu.Unlock()

	encrypted, err := cs.encrypt(value)
	if err != nil {
		return fmt.Errorf("encrypt: %w", err)
	}

	now := time.Now()
	entry := &credentialEntry{
		Credential: core.Credential{
			Name:        name,
			Type:        credType,
			Environment: env,
			Description: description,
			CreatedAt:   now,
			UpdatedAt:   now,
		},
		EncryptedValue: encrypted,
	}

	if existing, ok := cs.entries[name]; ok {
		entry.Credential.CreatedAt = existing.CreatedAt
	}

	cs.entries[name] = entry
	return cs.saveToDisk()
}

// Get retrieves a decrypted credential value.
func (cs *CredentialStore) Get(name, requester string) ([]byte, error) {
	cs.mu.RLock()
	defer cs.mu.RUnlock()

	entry, ok := cs.entries[name]
	if !ok {
		return nil, fmt.Errorf("credential %q not found", name)
	}

	// Audit log
	if cs.eventBus != nil {
		cs.eventBus.Publish(&core.Event{
			ID:     fmt.Sprintf("cred-access-%d", time.Now().UnixNano()),
			Type:   core.EventCredentialAccessed,
			Source: requester,
			Data: map[string]interface{}{
				"credential": name,
				"type":       string(entry.Type),
				"environment": entry.Environment,
			},
		})
	}

	return cs.decrypt(entry.EncryptedValue)
}

// GetForEnvironment retrieves a credential only if it matches the environment.
func (cs *CredentialStore) GetForEnvironment(name, env, requester string) ([]byte, error) {
	cs.mu.RLock()
	entry, ok := cs.entries[name]
	cs.mu.RUnlock()

	if !ok {
		return nil, fmt.Errorf("credential %q not found", name)
	}
	if entry.Environment != "" && entry.Environment != env {
		return nil, fmt.Errorf("credential %q not available for environment %q", name, env)
	}

	return cs.Get(name, requester)
}

// List returns all credential metadata (never the values).
func (cs *CredentialStore) List() []core.Credential {
	cs.mu.RLock()
	defer cs.mu.RUnlock()

	result := make([]core.Credential, 0, len(cs.entries))
	for _, entry := range cs.entries {
		result = append(result, entry.Credential)
	}
	return result
}

// Delete removes a credential.
func (cs *CredentialStore) Delete(name string) error {
	cs.mu.Lock()
	defer cs.mu.Unlock()

	if _, ok := cs.entries[name]; !ok {
		return fmt.Errorf("credential %q not found", name)
	}

	delete(cs.entries, name)
	return cs.saveToDisk()
}

// encrypt encrypts plaintext using AES-256-GCM.
func (cs *CredentialStore) encrypt(plaintext []byte) ([]byte, error) {
	block, err := aes.NewCipher(cs.masterKey)
	if err != nil {
		return nil, err
	}

	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}

	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, err
	}

	return gcm.Seal(nonce, nonce, plaintext, nil), nil
}

// decrypt decrypts ciphertext using AES-256-GCM.
func (cs *CredentialStore) decrypt(ciphertext []byte) ([]byte, error) {
	block, err := aes.NewCipher(cs.masterKey)
	if err != nil {
		return nil, err
	}

	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}

	nonceSize := gcm.NonceSize()
	if len(ciphertext) < nonceSize {
		return nil, fmt.Errorf("ciphertext too short")
	}

	nonce, ciphertext := ciphertext[:nonceSize], ciphertext[nonceSize:]
	return gcm.Open(nil, nonce, ciphertext, nil)
}

func (cs *CredentialStore) vaultFilePath() string {
	return filepath.Join(cs.vaultDir, "credentials.vault")
}

func (cs *CredentialStore) saveToDisk() error {
	data, err := json.Marshal(cs.entries)
	if err != nil {
		return err
	}

	encrypted, err := cs.encrypt(data)
	if err != nil {
		return err
	}

	return os.WriteFile(cs.vaultFilePath(), encrypted, 0600)
}

func (cs *CredentialStore) loadFromDisk() error {
	data, err := os.ReadFile(cs.vaultFilePath())
	if err != nil {
		return err
	}

	decrypted, err := cs.decrypt(data)
	if err != nil {
		return fmt.Errorf("decrypt vault file: %w", err)
	}

	return json.Unmarshal(decrypted, &cs.entries)
}

// DeriveKey derives a 32-byte AES key from a passphrase using SHA-256.
// In production, the passphrase comes from OS keychain via go-keyring.
func DeriveKey(passphrase string) []byte {
	hash := sha256.Sum256([]byte(passphrase))
	return hash[:]
}
