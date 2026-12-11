// Package manifest parses and validates cloud-ca YAML manifests.
package manifest

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

const (
	APIVersion = "cloud-ca/v1"
	Kind       = "ContainerApp"
)

var (
	appNamePattern       = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]{0,61}[a-z0-9])?$`)
	containerNamePattern = regexp.MustCompile(`^[a-z][a-z0-9-]{3,48}[a-z0-9]$`)
	envNamePattern       = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	domainPattern        = regexp.MustCompile(`^(?i)[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)+$`)
)

var reservedPorts = map[int]bool{
	8008: true, 8012: true, 8013: true, 8022: true, 8112: true,
	9090: true, 9091: true, 9092: true,
}

// Manifest is the YAML document.
type Manifest struct {
	APIVersion string   `yaml:"apiVersion"`
	Kind       string   `yaml:"kind"`
	Metadata   Metadata `yaml:"metadata"`
	Spec       Spec     `yaml:"spec"`
}

// Metadata identifies the container app.
type Metadata struct {
	Name        string `yaml:"name"`
	Description string `yaml:"description,omitempty"`
}

// Spec is the desired Container Apps configuration.
type Spec struct {
	ProjectID     string            `yaml:"projectId,omitempty"`
	Image         string            `yaml:"image,omitempty"`
	ContainerName string            `yaml:"containerName,omitempty"`
	Port          *int              `yaml:"port,omitempty"`
	Public        *bool             `yaml:"public,omitempty"`
	Privileged    *bool             `yaml:"privileged,omitempty"`
	Resources     *Resources        `yaml:"resources,omitempty"`
	Scaling       *Scaling          `yaml:"scaling,omitempty"`
	Probe         *Probe            `yaml:"probe,omitempty"`
	Env           map[string]string `yaml:"env,omitempty"`
	Secrets       map[string]string `yaml:"secrets,omitempty"`
	Domains       []Domain          `yaml:"domains,omitempty"`
	Command       []string          `yaml:"command,omitempty"`
	Args          []string          `yaml:"args,omitempty"`
}

// Resources is the per-instance CPU and memory.
type Resources struct {
	CPU    string `yaml:"cpu"`
	Memory string `yaml:"memory"`
}

// Scaling controls horizontal scaling and timeouts.
type Scaling struct {
	Min            *int   `yaml:"min,omitempty"`
	Max            *int   `yaml:"max,omitempty"`
	IdleTimeout    string `yaml:"idleTimeout,omitempty"`
	RequestTimeout string `yaml:"requestTimeout,omitempty"`
	Rule           *Rule  `yaml:"rule,omitempty"`
}

// Rule is the Container Apps scaling rule.
type Rule struct {
	Type string `yaml:"type,omitempty"`
	Soft *int   `yaml:"soft,omitempty"`
	Hard *int   `yaml:"hard,omitempty"`
}

// Probe contains liveness configuration.
type Probe struct {
	Liveness *Liveness `yaml:"liveness,omitempty"`
}

// Liveness is an HTTP liveness probe.
type Liveness struct {
	HTTP                *HTTPProbe `yaml:"http,omitempty"`
	InitialDelaySeconds *int       `yaml:"initialDelaySeconds,omitempty"`
	PeriodSeconds       *int       `yaml:"periodSeconds,omitempty"`
	TimeoutSeconds      *int       `yaml:"timeoutSeconds,omitempty"`
	FailureThreshold    *int       `yaml:"failureThreshold,omitempty"`
}

// HTTPProbe is the HTTP part of a liveness probe.
type HTTPProbe struct {
	Path   string `yaml:"path"`
	Port   *int   `yaml:"port,omitempty"`
	Scheme string `yaml:"scheme,omitempty"`
}

// Domain is a custom domain binding.
type Domain struct {
	Domain          string `yaml:"domain"`
	CertificateID   string `yaml:"certificateId,omitempty"`
	CertificateName string `yaml:"certificateName,omitempty"`
}

// Load reads and validates a manifest.
func Load(path string) (*Manifest, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read manifest: %w", err)
	}
	decoder := yaml.NewDecoder(strings.NewReader(string(data)))
	decoder.KnownFields(true)
	var m Manifest
	if err := decoder.Decode(&m); err != nil {
		return nil, fmt.Errorf("parse manifest: %w", err)
	}
	if err := m.Validate(); err != nil {
		return nil, err
	}
	return &m, nil
}

// Validate checks the manifest without needing an API connection.
func (m *Manifest) Validate() error {
	if m.APIVersion != APIVersion {
		return fmt.Errorf("apiVersion must be %q", APIVersion)
	}
	if m.Kind != Kind {
		return fmt.Errorf("kind must be %q", Kind)
	}
	if !appNamePattern.MatchString(m.Metadata.Name) {
		return fmt.Errorf("metadata.name %q is not a valid Container Apps name (lowercase letters, digits, '-', 1-63 characters)", m.Metadata.Name)
	}

	spec := &m.Spec
	if spec.Port != nil {
		if err := validatePort(*spec.Port); err != nil {
			return err
		}
	}
	if spec.ContainerName != "" && !containerNamePattern.MatchString(spec.ContainerName) {
		return fmt.Errorf("spec.containerName %q must match ^[a-z][a-z0-9-]{3,48}[a-z0-9]$", spec.ContainerName)
	}
	if spec.Resources != nil {
		if spec.Resources.CPU == "" {
			return errors.New("spec.resources.cpu is empty")
		}
		if spec.Resources.Memory == "" {
			return errors.New("spec.resources.memory is empty")
		}
	}
	if spec.Scaling != nil {
		if spec.Scaling.Min != nil && *spec.Scaling.Min < 0 {
			return errors.New("spec.scaling.min must be >= 0")
		}
		if spec.Scaling.Max != nil && *spec.Scaling.Max < 1 {
			return errors.New("spec.scaling.max must be >= 1")
		}
		if spec.Scaling.Min != nil && spec.Scaling.Max != nil && *spec.Scaling.Min > *spec.Scaling.Max {
			return errors.New("spec.scaling.min must be <= spec.scaling.max")
		}
		if spec.Scaling.IdleTimeout != "" {
			if _, err := time.ParseDuration(spec.Scaling.IdleTimeout); err != nil {
				return fmt.Errorf("spec.scaling.idleTimeout: %w", err)
			}
		}
		if spec.Scaling.RequestTimeout != "" {
			if _, err := time.ParseDuration(spec.Scaling.RequestTimeout); err != nil {
				return fmt.Errorf("spec.scaling.requestTimeout: %w", err)
			}
		}
		if spec.Scaling.Rule != nil {
			if spec.Scaling.Rule.Type != "" && spec.Scaling.Rule.Type != "concurrency" && spec.Scaling.Rule.Type != "rps" {
				return fmt.Errorf("spec.scaling.rule.type must be concurrency or rps, got %q", spec.Scaling.Rule.Type)
			}
			if spec.Scaling.Rule.Soft != nil && *spec.Scaling.Rule.Soft < 0 {
				return errors.New("spec.scaling.rule.soft must be >= 0")
			}
			if spec.Scaling.Rule.Hard != nil && *spec.Scaling.Rule.Hard < 0 {
				return errors.New("spec.scaling.rule.hard must be >= 0")
			}
		}
	}
	if spec.Probe != nil && spec.Probe.Liveness != nil {
		if err := validateLiveness(spec.Probe.Liveness, spec.Port); err != nil {
			return err
		}
	}
	if err := validateEnv(spec.Env, spec.Secrets); err != nil {
		return err
	}
	if err := validateDomains(spec.Domains); err != nil {
		return err
	}
	return nil
}

// ValidateForApply also requires an image.
func (m *Manifest) ValidateForApply() error {
	if err := m.Validate(); err != nil {
		return err
	}
	if m.Spec.Image == "" {
		return errors.New("spec.image is required for apply")
	}
	return nil
}

func validatePort(port int) error {
	if port < 1 || port > 65535 {
		return fmt.Errorf("port %d is out of range 1-65535", port)
	}
	if port <= 1024 || reservedPorts[port] {
		return fmt.Errorf("port %d is reserved by Container Apps; choose another port, e.g. 8080", port)
	}
	return nil
}

func validateLiveness(l *Liveness, port *int) error {
	if l.HTTP == nil {
		return errors.New("only spec.probe.liveness.http is supported")
	}
	if !strings.HasPrefix(l.HTTP.Path, "/") {
		return errors.New("spec.probe.liveness.http.path must start with /")
	}
	probePort := 8080
	if port != nil {
		probePort = *port
	}
	if l.HTTP.Port != nil {
		probePort = *l.HTTP.Port
	}
	if err := validatePort(probePort); err != nil {
		return fmt.Errorf("spec.probe.liveness.http.port: %w", err)
	}
	if l.HTTP.Scheme != "" && strings.ToUpper(l.HTTP.Scheme) != "HTTP" {
		return errors.New("spec.probe.liveness.http.scheme must be HTTP")
	}
	for name, value := range map[string]*int{
		"initialDelaySeconds": l.InitialDelaySeconds,
		"periodSeconds":       l.PeriodSeconds,
		"timeoutSeconds":      l.TimeoutSeconds,
		"failureThreshold":    l.FailureThreshold,
	} {
		if value != nil && *value <= 0 {
			return fmt.Errorf("spec.probe.liveness.%s must be > 0", name)
		}
	}
	return nil
}

func validateEnv(env, secrets map[string]string) error {
	for name := range env {
		if !envNamePattern.MatchString(name) {
			return fmt.Errorf("env name %q is not valid", name)
		}
	}
	for name, secret := range secrets {
		if !envNamePattern.MatchString(name) {
			return fmt.Errorf("secret env name %q is not valid", name)
		}
		if secret == "" {
			return fmt.Errorf("secret %q has an empty secret name", name)
		}
		if _, ok := env[name]; ok {
			return fmt.Errorf("env %q is defined in both env and secrets", name)
		}
	}
	return nil
}

func validateDomains(domains []Domain) error {
	seen := map[string]bool{}
	for _, d := range domains {
		if !domainPattern.MatchString(d.Domain) {
			return fmt.Errorf("domain %q is not a valid FQDN", d.Domain)
		}
		if seen[d.Domain] {
			return fmt.Errorf("domain %q is duplicated", d.Domain)
		}
		seen[d.Domain] = true
		if d.CertificateID == "" && d.CertificateName == "" {
			return fmt.Errorf("domain %q needs certificateId or certificateName", d.Domain)
		}
		if d.CertificateID != "" && d.CertificateName != "" {
			return fmt.Errorf("domain %q sets both certificateId and certificateName", d.Domain)
		}
	}
	return nil
}

// Port returns the configured port, or 8080.
func (m *Manifest) Port() int {
	if m.Spec.Port != nil {
		return *m.Spec.Port
	}
	return 8080
}

// IsPublic returns whether the container has a public URL.
func (m *Manifest) IsPublic() bool {
	if m.Spec.Public != nil {
		return *m.Spec.Public
	}
	return true
}

// ContainerName returns the main container name. The platform requires
// ^[a-z][a-z0-9-]{3,48}[a-z0-9]$, so short app names get an "-app" suffix.
func (m *Manifest) ContainerName() string {
	if m.Spec.ContainerName != "" {
		return m.Spec.ContainerName
	}
	if containerNamePattern.MatchString(m.Metadata.Name) {
		return m.Metadata.Name
	}
	return m.Metadata.Name + "-app"
}

// CPU returns the configured CPU, or 0.1.
func (m *Manifest) CPU() string {
	if m.Spec.Resources != nil {
		return m.Spec.Resources.CPU
	}
	return "0.1"
}

// Memory returns the configured memory, or 256Mi.
func (m *Manifest) Memory() string {
	if m.Spec.Resources != nil {
		return m.Spec.Resources.Memory
	}
	return "256Mi"
}

// MinInstances returns the configured minimum, or 0.
func (m *Manifest) MinInstances() int {
	if m.Spec.Scaling != nil && m.Spec.Scaling.Min != nil {
		return *m.Spec.Scaling.Min
	}
	return 0
}

// MaxInstances returns the configured maximum, or 1.
func (m *Manifest) MaxInstances() int {
	if m.Spec.Scaling != nil && m.Spec.Scaling.Max != nil {
		return *m.Spec.Scaling.Max
	}
	return 1
}

// IdleTimeout returns the configured idle timeout, or 1800s.
func (m *Manifest) IdleTimeout() string {
	if m.Spec.Scaling != nil && m.Spec.Scaling.IdleTimeout != "" {
		return m.Spec.Scaling.IdleTimeout
	}
	return "1800s"
}

// RequestTimeout returns the configured request timeout, or 600s.
func (m *Manifest) RequestTimeout() string {
	if m.Spec.Scaling != nil && m.Spec.Scaling.RequestTimeout != "" {
		return m.Spec.Scaling.RequestTimeout
	}
	return "600s"
}

// ScalingRule returns the configured rule or the platform default.
func (m *Manifest) ScalingRule() (string, int, int) {
	ruleType := "concurrency"
	soft := 100
	hard := 0
	if m.Spec.Scaling != nil && m.Spec.Scaling.Rule != nil {
		if m.Spec.Scaling.Rule.Type != "" {
			ruleType = m.Spec.Scaling.Rule.Type
		}
		if m.Spec.Scaling.Rule.Soft != nil {
			soft = *m.Spec.Scaling.Rule.Soft
		}
		if m.Spec.Scaling.Rule.Hard != nil {
			hard = *m.Spec.Scaling.Rule.Hard
		}
	}
	return ruleType, soft, hard
}
