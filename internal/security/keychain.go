package security

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

const (
	keychainService = "SquadLogic"
	keychainAccount = "vault-master-key"
)

// GetOrCreateMasterKey retrieves the vault master key from the OS keychain.
// If no key exists yet, generates a random 32-byte key and stores it.
// Falls back to disk-based key, then a derived key. Always returns 32 bytes.
func GetOrCreateMasterKey(dataDir string) []byte {
	// Try OS keychain first
	key, err := keychainGet()
	if err == nil && len(key) == 32 {
		// Also persist to disk as backup in case keychain becomes inaccessible later
		_ = saveKeyToDisk(dataDir, key)
		return key
	}
	if err != nil {
		log.Printf("[security] OS keychain unavailable (this is OK — will use disk or derived key): %v", err)
	}

	// Check for a persisted key on disk (works on all platforms)
	diskKey, err := loadKeyFromDisk(dataDir)
	if err == nil && len(diskKey) == 32 {
		// Try to store in keychain for future (best-effort)
		_ = keychainSet(diskKey)
		return diskKey
	}

	// Generate new random key
	newKey := make([]byte, 32)
	if _, err := rand.Read(newKey); err != nil {
		log.Printf("[security] failed to generate random key, using derived key: %v", err)
		newKey = DeriveKey("squadlogic-default-key")
	}

	// Try to store in OS keychain (best-effort, don't fail if rejected)
	if err := keychainSet(newKey); err != nil {
		log.Printf("[security] keychain store skipped: %v", err)
	}

	// Always persist to disk as the reliable fallback
	if err := saveKeyToDisk(dataDir, newKey); err != nil {
		log.Printf("[security] disk key save failed: %v", err)
	}

	return newKey
}

// keychainGet retrieves the master key from the OS keychain.
func keychainGet() ([]byte, error) {
	switch runtime.GOOS {
	case "darwin":
		return darwinKeychainGet()
	case "windows":
		return windowsCredentialGet()
	default:
		return nil, fmt.Errorf("keychain not supported on %s", runtime.GOOS)
	}
}

// keychainSet stores the master key in the OS keychain.
func keychainSet(key []byte) error {
	switch runtime.GOOS {
	case "darwin":
		return darwinKeychainSet(key)
	case "windows":
		return windowsCredentialSet(key)
	default:
		return fmt.Errorf("keychain not supported on %s", runtime.GOOS)
	}
}

// --- macOS Keychain via `security` CLI ---

func darwinKeychainGet() ([]byte, error) {
	cmd := exec.Command("security", "find-generic-password",
		"-s", keychainService,
		"-a", keychainAccount,
		"-w") // -w = print password only
	hideWindow(cmd)
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("keychain read: %w", err)
	}
	hexStr := strings.TrimSpace(string(out))
	return hex.DecodeString(hexStr)
}

func darwinKeychainSet(key []byte) error {
	hexStr := hex.EncodeToString(key)
	// Delete existing entry first (ignore errors if not found)
	delCmd := exec.Command("security", "delete-generic-password",
		"-s", keychainService,
		"-a", keychainAccount)
	hideWindow(delCmd)
	_ = delCmd.Run()

	cmd := exec.Command("security", "add-generic-password",
		"-s", keychainService,
		"-a", keychainAccount,
		"-w", hexStr,
		"-U") // -U = update if exists
	hideWindow(cmd)
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("keychain write: %w", err)
	}
	return nil
}

// --- Windows Credential Manager via PowerShell ---

func windowsCredentialGet() ([]byte, error) {
	// Use cmdkey to check, but PowerShell for actual retrieval
	script := fmt.Sprintf(
		`$cred = Get-StoredCredential -Target '%s'; if($cred){[System.Text.Encoding]::UTF8.GetString($cred.Password)}`,
		keychainService)
	cmd := exec.Command("powershell", "-NoProfile", "-Command", script)
	hideWindow(cmd)
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("credential read: %w", err)
	}
	hexStr := strings.TrimSpace(string(out))
	if hexStr == "" {
		return nil, fmt.Errorf("no credential found")
	}
	return hex.DecodeString(hexStr)
}

func windowsCredentialSet(key []byte) error {
	hexStr := hex.EncodeToString(key)
	script := fmt.Sprintf(
		`cmdkey /generic:%s /user:%s /pass:%s`,
		keychainService, keychainAccount, hexStr)
	cmd := exec.Command("cmd", "/C", script)
	hideWindow(cmd)
	return cmd.Run()
}

// --- Disk-based fallback (Linux and others) ---

func loadKeyFromDisk(dataDir string) ([]byte, error) {
	path := filepath.Join(dataDir, ".vault-key")
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return hex.DecodeString(strings.TrimSpace(string(data)))
}

func saveKeyToDisk(dataDir string, key []byte) error {
	path := filepath.Join(dataDir, ".vault-key")
	if err := os.MkdirAll(dataDir, 0700); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(hex.EncodeToString(key)), 0600)
}
