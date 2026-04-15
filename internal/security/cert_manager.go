package security

import (
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"github.com/fsnotify/fsnotify"
)

// CertManager handles TLS certificate loading, rotation, and mTLS support.
type CertManager struct {
	mu       sync.RWMutex
	certs    map[string]*tls.Certificate
	caPool   *x509.CertPool
	watcher  *fsnotify.Watcher
	certDir  string
}

// NewCertManager creates a cert manager that watches for changes.
func NewCertManager(certDir string) (*CertManager, error) {
	if err := os.MkdirAll(certDir, 0700); err != nil {
		return nil, fmt.Errorf("create cert dir: %w", err)
	}

	watcher, err := fsnotify.NewWatcher()
	if err != nil {
		return nil, fmt.Errorf("create watcher: %w", err)
	}

	cm := &CertManager{
		certs:   make(map[string]*tls.Certificate),
		caPool:  x509.NewCertPool(),
		watcher: watcher,
		certDir: certDir,
	}

	return cm, nil
}

// LoadCertificate loads a PEM-encoded certificate and key pair.
func (cm *CertManager) LoadCertificate(name, certFile, keyFile string) error {
	cert, err := tls.LoadX509KeyPair(certFile, keyFile)
	if err != nil {
		return fmt.Errorf("load cert %s: %w", name, err)
	}

	cm.mu.Lock()
	cm.certs[name] = &cert
	cm.mu.Unlock()

	// Watch for rotation
	_ = cm.watcher.Add(certFile)
	_ = cm.watcher.Add(keyFile)

	return nil
}

// LoadCA adds a CA certificate to the trust pool.
func (cm *CertManager) LoadCA(caFile string) error {
	data, err := os.ReadFile(caFile)
	if err != nil {
		return fmt.Errorf("read CA file: %w", err)
	}

	if !cm.caPool.AppendCertsFromPEM(data) {
		return fmt.Errorf("failed to parse CA certificate from %s", caFile)
	}

	return nil
}

// LoadCADir loads all PEM CA files from a directory.
func (cm *CertManager) LoadCADir(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}

	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		ext := filepath.Ext(entry.Name())
		if ext == ".pem" || ext == ".crt" {
			if err := cm.LoadCA(filepath.Join(dir, entry.Name())); err != nil {
				return err
			}
		}
	}
	return nil
}

// GetCertificate returns a named certificate for mTLS.
func (cm *CertManager) GetCertificate(name string) (*tls.Certificate, error) {
	cm.mu.RLock()
	defer cm.mu.RUnlock()

	cert, ok := cm.certs[name]
	if !ok {
		return nil, fmt.Errorf("certificate %q not found", name)
	}
	return cert, nil
}

// TLSConfig returns a TLS configuration with the loaded CAs and optionally a client cert.
func (cm *CertManager) TLSConfig(clientCertName string) (*tls.Config, error) {
	cm.mu.RLock()
	defer cm.mu.RUnlock()

	tlsCfg := &tls.Config{
		RootCAs:    cm.caPool,
		MinVersion: tls.VersionTLS12,
	}

	if clientCertName != "" {
		cert, ok := cm.certs[clientCertName]
		if !ok {
			return nil, fmt.Errorf("client cert %q not found", clientCertName)
		}
		tlsCfg.Certificates = []tls.Certificate{*cert}
	}

	return tlsCfg, nil
}

// WatchRotation starts watching for certificate file changes and auto-reloads.
func (cm *CertManager) WatchRotation(done <-chan struct{}) {
	go func() {
		for {
			select {
			case <-done:
				return
			case event, ok := <-cm.watcher.Events:
				if !ok {
					return
				}
				if event.Has(fsnotify.Write) || event.Has(fsnotify.Create) {
					// Auto-reload all certs when any watched file changes
					cm.mu.RLock()
					names := make([]string, 0, len(cm.certs))
					for name := range cm.certs {
						names = append(names, name)
					}
					cm.mu.RUnlock()

					for _, name := range names {
						certFile := filepath.Join(cm.certDir, name+".crt")
						keyFile := filepath.Join(cm.certDir, name+".key")
						if _, err := os.Stat(certFile); err == nil {
							_ = cm.LoadCertificate(name, certFile, keyFile)
						}
					}
				}
			case _, ok := <-cm.watcher.Errors:
				if !ok {
					return
				}
			}
		}
	}()
}

// Close cleans up the watcher.
func (cm *CertManager) Close() error {
	return cm.watcher.Close()
}
