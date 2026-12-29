package host

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/zalando/go-keyring"
)

// DefaultSecretService is the OS credential-store service name. It matches
// the historical Tauri desktop keyring service.
const DefaultSecretService = "com.agenthub.desktop"

const (
	hubRefreshTokenUser = "hub-refresh-token"
	hubAccessTokenUser  = "hub-access-token"
)

// ErrSecretNotFound is returned by SecretStore.Get when no secret is stored.
var ErrSecretNotFound = errors.New("secret not found")

// SecretStore abstracts the OS credential store so unit tests can inject an
// in-memory fake while production uses platform-native backends.
type SecretStore interface {
	Set(service, key, value string) error
	Get(service, key string) (string, error)
	Delete(service, key string) error
}

// keyringStore adapts github.com/zalando/go-keyring (pure-Go platform
// backends: Windows Credential Manager via syscall, macOS Security via
// purego, Linux Secret Service via D-Bus; builds with CGO_ENABLED=0).
type keyringStore struct{}

func (keyringStore) Set(service, key, value string) error {
	return keyring.Set(service, key, value)
}

func (keyringStore) Get(service, key string) (string, error) {
	v, err := keyring.Get(service, key)
	if errors.Is(err, keyring.ErrNotFound) {
		return "", ErrSecretNotFound
	}
	if err != nil {
		return "", err
	}
	return v, nil
}

func (keyringStore) Delete(service, key string) error {
	err := keyring.Delete(service, key)
	if errors.Is(err, keyring.ErrNotFound) {
		return ErrSecretNotFound
	}
	return err
}

// MemorySecretStore is an in-memory SecretStore fake for tests.
type MemorySecretStore struct {
	mu      sync.Mutex
	values  map[string]string
	failSet error
	failGet error
	failDel error
}

// NewMemorySecretStore creates an empty in-memory secret store.
func NewMemorySecretStore() *MemorySecretStore {
	return &MemorySecretStore{values: map[string]string{}}
}

func memKey(service, key string) string { return service + "\x00" + key }

// Set stores a secret.
func (m *MemorySecretStore) Set(service, key, value string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.failSet != nil {
		return m.failSet
	}
	m.values[memKey(service, key)] = value
	return nil
}

// Get reads a secret.
func (m *MemorySecretStore) Get(service, key string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.failGet != nil {
		return "", m.failGet
	}
	v, ok := m.values[memKey(service, key)]
	if !ok {
		return "", ErrSecretNotFound
	}
	return v, nil
}

// Delete removes a secret.
func (m *MemorySecretStore) Delete(service, key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.failDel != nil {
		return m.failDel
	}
	k := memKey(service, key)
	if _, ok := m.values[k]; !ok {
		return ErrSecretNotFound
	}
	delete(m.values, k)
	return nil
}

// AuthStoreService stores Hub access and refresh tokens in the OS credential
// store through a SecretStore.
type AuthStoreService struct {
	mu      sync.Mutex
	service string
	store   SecretStore
}

// NewAuthStoreService creates an AuthStoreService backed by store. A nil
// store selects the OS-native keyring.
func NewAuthStoreService(store SecretStore) *AuthStoreService {
	if store == nil {
		store = keyringStore{}
	}
	return &AuthStoreService{service: DefaultSecretService, store: store}
}

// CredentialStoreReadiness reports whether the credential store can be used,
// without exposing token usernames or values.
func (s *AuthStoreService) CredentialStoreReadiness() CredentialStoreReadiness {
	s.mu.Lock()
	defer s.mu.Unlock()
	return credentialStoreReadiness(s.store)
}

func credentialStoreReadiness(store SecretStore) CredentialStoreReadiness {
	if store == nil {
		msg := "credential store unavailable"
		return CredentialStoreReadiness{Available: false, Service: DefaultSecretService, Error: &msg}
	}
	// Probe by reading the refresh token entry: NoEntry means the backend is
	// reachable, any other error means it is unavailable.
	if _, err := store.Get(DefaultSecretService, hubRefreshTokenUser); err != nil && !errors.Is(err, ErrSecretNotFound) {
		msg := err.Error()
		return CredentialStoreReadiness{Available: false, Service: DefaultSecretService, Error: &msg}
	}
	return CredentialStoreReadiness{Available: true, Service: DefaultSecretService}
}

// CredentialStoreReadinessFromResult builds readiness from an err value,
// mirroring the historical Rust helper.
func CredentialStoreReadinessFromResult(err error) CredentialStoreReadiness {
	if err == nil {
		return CredentialStoreReadiness{Available: true, Service: DefaultSecretService}
	}
	msg := err.Error()
	return CredentialStoreReadiness{Available: false, Service: DefaultSecretService, Error: &msg}
}

// StoreHubRefreshToken persists a non-empty Hub refresh token.
func (s *AuthStoreService) StoreHubRefreshToken(token string) error {
	return s.storeToken(hubRefreshTokenUser, "refresh", token)
}

// ReadHubRefreshToken reads the stored Hub refresh token (nil when absent).
func (s *AuthStoreService) ReadHubRefreshToken(ctx context.Context) (*string, error) {
	return s.readToken(hubRefreshTokenUser)
}

// ClearHubRefreshToken removes the stored Hub refresh token. Missing entries
// are not an error.
func (s *AuthStoreService) ClearHubRefreshToken() error {
	return s.clearToken(hubRefreshTokenUser)
}

// StoreHubAccessToken persists a non-empty Hub access token.
func (s *AuthStoreService) StoreHubAccessToken(token string) error {
	return s.storeToken(hubAccessTokenUser, "access", token)
}

// ReadHubAccessToken reads the stored Hub access token (nil when absent).
func (s *AuthStoreService) ReadHubAccessToken(ctx context.Context) (*string, error) {
	return s.readToken(hubAccessTokenUser)
}

// ClearHubAccessToken removes the stored Hub access token. Missing entries
// are not an error.
func (s *AuthStoreService) ClearHubAccessToken() error {
	return s.clearToken(hubAccessTokenUser)
}

func (s *AuthStoreService) storeToken(user, label, token string) error {
	if strings.TrimSpace(token) == "" {
		return fmt.Errorf("%s token must not be empty", label)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.store.Set(s.service, user, token); err != nil {
		return fmt.Errorf("credential store write failed: %v", err)
	}
	return nil
}

func (s *AuthStoreService) readToken(user string) (*string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, err := s.store.Get(s.service, user)
	if errors.Is(err, ErrSecretNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("credential store read failed: %v", err)
	}
	return &v, nil
}

func (s *AuthStoreService) clearToken(user string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.store.Delete(s.service, user); err != nil && !errors.Is(err, ErrSecretNotFound) {
		return fmt.Errorf("credential store delete failed: %v", err)
	}
	return nil
}
