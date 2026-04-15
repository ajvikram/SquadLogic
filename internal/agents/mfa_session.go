package agents

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// MFASession holds a persisted browser session captured after MFA completion.
// Playwright storage state (cookies + localStorage) is saved so subsequent
// test runs reuse the authenticated session without requiring MFA again.
type MFASession struct {
	// Domain this session is valid for (e.g. "login.example.com")
	Domain string `json:"domain"`
	// AuthProvider identifier (e.g. "entra", "okta", "keycloak")
	AuthProvider string `json:"auth_provider,omitempty"`
	// CapturedAt is when the session was acquired
	CapturedAt time.Time `json:"captured_at"`
	// ExpiresAt is when the session should be considered stale
	ExpiresAt time.Time `json:"expires_at"`
	// StorageStatePath is the path to the Playwright storageState JSON file
	StorageStatePath string `json:"storage_state_path"`
	// MFAType is the MFA method used (totp, push, rsa, sms, webauthn)
	MFAType string `json:"mfa_type,omitempty"`
	// Username (optional, for display purposes)
	Username string `json:"username,omitempty"`
}

// mfaSessionDir returns the directory for MFA session files.
func mfaSessionDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("cannot determine home dir: %w", err)
	}
	dir := filepath.Join(home, ".squad_logic", "mfa_sessions")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", fmt.Errorf("cannot create mfa_sessions dir: %w", err)
	}
	return dir, nil
}

// mfaSessionKey generates a filesystem-safe key for a domain + provider combo.
func mfaSessionKey(domain, provider string) string {
	safe := strings.NewReplacer(".", "_", ":", "_", "/", "_").Replace(domain)
	if provider != "" {
		safe += "__" + strings.NewReplacer(".", "_", ":", "_", "/", "_").Replace(provider)
	}
	return safe
}

// SaveMFASession persists a browser session after MFA completion.
func SaveMFASession(session *MFASession) error {
	dir, err := mfaSessionDir()
	if err != nil {
		return err
	}

	key := mfaSessionKey(session.Domain, session.AuthProvider)
	path := filepath.Join(dir, key+".json")

	data, err := json.MarshalIndent(session, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal MFA session: %w", err)
	}
	return os.WriteFile(path, data, 0600)
}

// LoadMFASession loads a saved MFA session for a domain/provider.
// Returns nil if no session exists or it has expired.
func LoadMFASession(domain, provider string) *MFASession {
	dir, err := mfaSessionDir()
	if err != nil {
		return nil
	}

	key := mfaSessionKey(domain, provider)
	path := filepath.Join(dir, key+".json")

	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}

	var session MFASession
	if err := json.Unmarshal(data, &session); err != nil {
		return nil
	}

	// Check expiry
	if time.Now().After(session.ExpiresAt) {
		// Clean up expired session files
		os.Remove(path)
		if session.StorageStatePath != "" {
			os.Remove(session.StorageStatePath)
		}
		return nil
	}

	// Verify storage state file still exists
	if session.StorageStatePath != "" {
		if _, err := os.Stat(session.StorageStatePath); os.IsNotExist(err) {
			os.Remove(path)
			return nil
		}
	}

	return &session
}

// DeleteMFASession removes a saved MFA session.
func DeleteMFASession(domain, provider string) error {
	dir, err := mfaSessionDir()
	if err != nil {
		return err
	}

	key := mfaSessionKey(domain, provider)
	path := filepath.Join(dir, key+".json")

	// Load to find storage state file
	session := LoadMFASession(domain, provider)
	if session != nil && session.StorageStatePath != "" {
		os.Remove(session.StorageStatePath)
	}

	return os.Remove(path)
}

// ListMFASessions lists all active (non-expired) MFA sessions.
func ListMFASessions() ([]MFASession, error) {
	dir, err := mfaSessionDir()
	if err != nil {
		return nil, err
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}

	var sessions []MFASession
	now := time.Now()

	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		// Skip storage state files (they contain raw browser data)
		if strings.HasSuffix(entry.Name(), "_state.json") {
			continue
		}

		data, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			continue
		}

		var session MFASession
		if err := json.Unmarshal(data, &session); err != nil {
			continue
		}

		if now.After(session.ExpiresAt) {
			// Clean up expired
			os.Remove(filepath.Join(dir, entry.Name()))
			if session.StorageStatePath != "" {
				os.Remove(session.StorageStatePath)
			}
			continue
		}

		sessions = append(sessions, session)
	}

	return sessions, nil
}

// mfaStorageStatePath returns the path for a Playwright storage state file.
func mfaStorageStatePath(domain, provider string) (string, error) {
	dir, err := mfaSessionDir()
	if err != nil {
		return "", err
	}
	key := mfaSessionKey(domain, provider)
	return filepath.Join(dir, key+"_state.json"), nil
}

// MFA page detection patterns — common strings found on MFA challenge pages.
var mfaPagePatterns = []string{
	"enter your verification code",
	"enter the code",
	"multi-factor authentication",
	"two-factor authentication",
	"two-step verification",
	"approve the sign-in request",
	"approve sign in",
	"verify your identity",
	"security verification",
	"authenticator app",
	"enter the 6-digit code",
	"enter your one-time",
	"one-time password",
	"one-time passcode",
	"rsa securid",
	"enter your rsa",
	"enter token code",
	"enter passcode",
	"duo security",
	"duo push",
	"push notification sent",
	"we sent a notification",
	"check your phone",
	"open your authenticator",
	"microsoft authenticator",
	"google authenticator",
}

// DetectMFAPage checks if the given HTML content appears to be an MFA challenge page.
func DetectMFAPage(htmlContent string) (bool, string) {
	lower := strings.ToLower(htmlContent)
	for _, pattern := range mfaPagePatterns {
		if strings.Contains(lower, pattern) {
			return true, pattern
		}
	}
	return false, ""
}
