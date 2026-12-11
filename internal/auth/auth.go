// Package auth loads Cloud.ru credentials and obtains IAM access tokens.
package auth

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"gopkg.in/yaml.v3"
)

const (
	DefaultIAMURL = "https://iam.api.cloud.ru"
)

var projectIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// Settings is the resolved authentication configuration.
type Settings struct {
	Profile    string
	ProjectID  string
	KeyID      string
	KeySecret  string
	Registry   string
	Repository string
}

// Flags are command-line overrides.
type Flags struct {
	Profile    string
	ProjectID  string
	KeyID      string
	KeySecret  string
	Registry   string
	Repository string
}

type profile struct {
	ProjectID  string `yaml:"projectId"`
	KeyID      string `yaml:"keyId"`
	KeySecret  string `yaml:"keySecret"`
	Registry   string `yaml:"registry,omitempty"`
	Repository string `yaml:"repository,omitempty"`
}

// ConfigPath returns the default configuration file path.
func ConfigPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "cloud-ca", "config.yaml"), nil
}

// Load resolves credentials from the config file, environment, and flags.
// Precedence: flags > environment > config file.
func Load(profileName string, flags Flags) (Settings, error) {
	if profileName == "" {
		profileName = os.Getenv("CLOUDRU_PROFILE")
	}
	if profileName == "" {
		profileName = flags.Profile
	}
	if profileName == "" {
		profileName = "default"
	}

	settings := Settings{Profile: profileName}

	path, pathErr := ConfigPath()
	if pathErr == nil {
		if info, err := os.Stat(path); err == nil {
			if info.Mode().Perm()&0o077 != 0 {
				fmt.Fprintf(os.Stderr, "warning: %s is readable by other users; chmod 600 it\n", path)
			}
			data, err := os.ReadFile(path)
			if err != nil {
				return settings, fmt.Errorf("read %s: %w", path, err)
			}
			var profiles map[string]profile
			if err := yaml.Unmarshal(data, &profiles); err != nil {
				return settings, fmt.Errorf("parse %s: %w", path, err)
			}
			if p, ok := profiles[profileName]; ok {
				settings.ProjectID = p.ProjectID
				settings.KeyID = p.KeyID
				settings.KeySecret = p.KeySecret
				settings.Registry = p.Registry
				settings.Repository = p.Repository
			}
		}
	}

	if v := os.Getenv("CLOUDRU_PROJECT_ID"); v != "" {
		settings.ProjectID = v
	}
	if v := os.Getenv("CLOUDRU_KEY_ID"); v != "" {
		settings.KeyID = v
	}
	if v := os.Getenv("CLOUDRU_KEY_SECRET"); v != "" {
		settings.KeySecret = v
	}
	if v := os.Getenv("CLOUDRU_REGISTRY"); v != "" {
		settings.Registry = v
	}
	if v := os.Getenv("CLOUDRU_REPOSITORY"); v != "" {
		settings.Repository = v
	}

	if flags.ProjectID != "" {
		settings.ProjectID = flags.ProjectID
	}
	if flags.KeyID != "" {
		settings.KeyID = flags.KeyID
	}
	if flags.KeySecret != "" {
		settings.KeySecret = flags.KeySecret
	}
	if flags.Registry != "" {
		settings.Registry = flags.Registry
	}
	if flags.Repository != "" {
		settings.Repository = flags.Repository
	}

	if settings.KeyID == "" || settings.KeySecret == "" {
		return settings, errors.New("CLOUDRU_KEY_ID and CLOUDRU_KEY_SECRET are required (or set them in ~/.config/cloud-ca/config.yaml)")
	}
	if settings.ProjectID != "" && !projectIDPattern.MatchString(settings.ProjectID) {
		return settings, fmt.Errorf("project ID %q is not a UUID", settings.ProjectID)
	}
	return settings, nil
}

// TokenSource obtains and caches IAM access tokens.
type TokenSource struct {
	IAMURL    string
	KeyID     string
	KeySecret string
	HTTP      *http.Client

	mu      sync.Mutex
	token   string
	expires time.Time
}

// NewTokenSource creates a token source for one access key.
func NewTokenSource(settings Settings) *TokenSource {
	return &TokenSource{
		IAMURL:    DefaultIAMURL,
		KeyID:     settings.KeyID,
		KeySecret: settings.KeySecret,
		HTTP:      &http.Client{Timeout: 30 * time.Second},
	}
}

// Token returns a cached token or fetches a new one.
func (s *TokenSource) Token(ctx context.Context) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.token != "" && time.Until(s.expires) > 5*time.Minute {
		return s.token, nil
	}
	return s.fetchLocked(ctx)
}

// Refresh forces a new token.
func (s *TokenSource) Refresh(ctx context.Context) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.token = ""
	s.expires = time.Time{}
	return s.fetchLocked(ctx)
}

func (s *TokenSource) fetchLocked(ctx context.Context) (string, error) {
	body := map[string]string{
		"keyId":  s.KeyID,
		"secret": s.KeySecret,
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.IAMURL+"/api/v1/auth/token", strings.NewReader(string(payload)))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.HTTP.Do(req)
	if err != nil {
		return "", fmt.Errorf("request IAM token: %w", err)
	}
	defer resp.Body.Close()

	var raw map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil {
		return "", fmt.Errorf("decode IAM response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		message := stringValue(raw["message"])
		if message == "" {
			message = resp.Status
		}
		return "", fmt.Errorf("IAM token request failed: %s", message)
	}

	token := stringValue(raw["access_token"])
	if token == "" {
		token = stringValue(raw["accessToken"])
	}
	if token == "" {
		return "", errors.New("IAM response has no access token")
	}
	expiresIn := intValue(raw["expires_in"])
	if expiresIn <= 0 {
		expiresIn = 3600
	}
	s.token = token
	s.expires = time.Now().Add(time.Duration(expiresIn) * time.Second)
	return token, nil
}

// Claims is the subset of IAM JWT claims useful for `auth whoami`.
type Claims struct {
	Subject     string   `json:"sub"`
	Username    string   `json:"preferred_username"`
	ProjectID   string   `json:"project_id"`
	SubjectType string   `json:"sub_type"`
	Scope       string   `json:"scope"`
	ExpiresAt   int64    `json:"exp"`
	Roles       []string `json:"roles"`
}

// ParseClaims decodes the JWT payload without verifying it. The token came
// from IAM over TLS, and this is only for display.
func ParseClaims(token string) (Claims, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return Claims{}, errors.New("token is not a JWT")
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return Claims{}, err
	}
	var claims Claims
	if err := json.Unmarshal(payload, &claims); err != nil {
		return Claims{}, err
	}
	return claims, nil
}

func stringValue(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

func intValue(v any) int {
	switch n := v.(type) {
	case float64:
		return int(n)
	case int:
		return n
	}
	return 0
}
