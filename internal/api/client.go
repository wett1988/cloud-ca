// Package api is a small client for the Cloud.ru Container Apps and
// Certificate Manager REST APIs.
package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	DefaultContainersURL   = "https://containers.api.cloud.ru"
	DefaultCertificatesURL = "https://certificatemanager.api.cloud.ru"
)

// ErrNotFound is returned when a container does not exist.
var ErrNotFound = errors.New("not found")

// TokenSource supplies IAM access tokens.
type TokenSource interface {
	Token(ctx context.Context) (string, error)
	Refresh(ctx context.Context) (string, error)
}

// Violation is one field error from a Cloud.ru API response.
type Violation struct {
	Field       string `json:"field"`
	Description string `json:"description"`
}

// APIError is a non-2xx Cloud.ru API response.
type APIError struct {
	Status     int
	Code       int
	Message    string
	Violations []Violation
	Raw        string
}

func (e *APIError) Error() string {
	msg := e.Message
	if msg == "" {
		msg = http.StatusText(e.Status)
	}
	parts := []string{fmt.Sprintf("Cloud.ru API returned HTTP %d: %s", e.Status, msg)}
	for _, v := range e.Violations {
		if v.Field == "" {
			parts = append(parts, v.Description)
			continue
		}
		parts = append(parts, fmt.Sprintf("%s: %s", v.Field, v.Description))
	}
	if len(parts) == 1 && e.Raw != "" {
		parts = append(parts, trim(e.Raw, 300))
	}
	return strings.Join(parts, "; ")
}

type apiErrorBody struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Details []struct {
		FieldViolations []Violation `json:"fieldViolations"`
	} `json:"details"`
}

// Client talks to Container Apps and Certificate Manager.
type Client struct {
	ContainersURL   string
	CertificatesURL string
	ProjectID       string
	HTTP            *http.Client
	Tokens          TokenSource
	UserAgent       string
}

// New returns a client for one project.
func New(projectID string, tokens TokenSource) *Client {
	return &Client{
		ContainersURL:   DefaultContainersURL,
		CertificatesURL: DefaultCertificatesURL,
		ProjectID:       projectID,
		HTTP:            &http.Client{Timeout: 60 * time.Second},
		Tokens:          tokens,
		UserAgent:       "cloud-ca/dev",
	}
}

func (c *Client) containerURL(path string, query url.Values) string {
	if query == nil {
		query = url.Values{}
	}
	if query.Get("projectId") == "" && c.ProjectID != "" {
		query.Set("projectId", c.ProjectID)
	}
	u := c.ContainersURL + path
	if encoded := query.Encode(); encoded != "" {
		u += "?" + encoded
	}
	return u
}

func (c *Client) certificateURL(query url.Values) string {
	if query == nil {
		query = url.Values{}
	}
	if query.Get("projectId") == "" && c.ProjectID != "" {
		query.Set("projectId", c.ProjectID)
	}
	u := c.CertificatesURL + "/v1/certificate"
	if encoded := query.Encode(); encoded != "" {
		u += "?" + encoded
	}
	return u
}

func (c *Client) do(ctx context.Context, method, endpoint string, body any) ([]byte, error) {
	var payload []byte
	var err error
	if body != nil {
		payload, err = json.Marshal(body)
		if err != nil {
			return nil, fmt.Errorf("encode request: %w", err)
		}
	}

	var lastErr error
	for attempt := 0; attempt < 5; attempt++ {
		token, err := c.Tokens.Token(ctx)
		if err != nil {
			return nil, err
		}
		req, err := http.NewRequestWithContext(ctx, method, endpoint, bytes.NewReader(payload))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Accept", "application/json")
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if c.UserAgent != "" {
			req.Header.Set("User-Agent", c.UserAgent)
		}

		resp, err := c.HTTP.Do(req)
		if err != nil {
			lastErr = err
			if !sleepAttempt(ctx, attempt) {
				return nil, err
			}
			continue
		}
		data, readErr := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if readErr != nil {
			return nil, readErr
		}

		if resp.StatusCode == http.StatusUnauthorized && attempt == 0 {
			if _, refreshErr := c.Tokens.Refresh(ctx); refreshErr != nil {
				return nil, refreshErr
			}
			continue
		}
		if resp.StatusCode == http.StatusNotFound {
			return data, ErrNotFound
		}
		if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 {
			lastErr = parseAPIError(resp.StatusCode, data)
			if !sleepAttempt(ctx, attempt) {
				return nil, lastErr
			}
			continue
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return data, parseAPIError(resp.StatusCode, data)
		}
		return data, nil
	}
	if lastErr == nil {
		lastErr = errors.New("request failed")
	}
	return nil, lastErr
}

func sleepAttempt(ctx context.Context, attempt int) bool {
	delay := time.Duration(200*(1<<attempt)) * time.Millisecond
	if delay > 5*time.Second {
		delay = 5 * time.Second
	}
	delay += time.Duration(rand.Int63n(int64(100 * time.Millisecond)))
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

func parseAPIError(status int, data []byte) error {
	e := &APIError{Status: status, Raw: string(data)}
	var body apiErrorBody
	if err := json.Unmarshal(data, &body); err == nil {
		e.Code = body.Code
		e.Message = body.Message
		for _, detail := range body.Details {
			e.Violations = append(e.Violations, detail.FieldViolations...)
		}
	}
	if e.Message == "" {
		e.Message = trim(string(data), 300)
	}
	return e
}

func trim(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}

// GetContainer returns the raw container object.
func (c *Client) GetContainer(ctx context.Context, name string) (map[string]any, error) {
	data, err := c.do(ctx, http.MethodGet, c.containerURL("/v2/containers/"+url.PathEscape(name), nil), nil)
	if err != nil {
		return nil, err
	}
	var out map[string]any
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, fmt.Errorf("decode container: %w", err)
	}
	return out, nil
}

// ListContainers returns the project's containers.
func (c *Client) ListContainers(ctx context.Context) ([]map[string]any, error) {
	data, err := c.do(ctx, http.MethodGet, c.containerURL("/v2/containers", nil), nil)
	if err != nil {
		return nil, err
	}
	var out struct {
		Data []map[string]any `json:"data"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, fmt.Errorf("decode containers: %w", err)
	}
	return out.Data, nil
}

// CreateContainer creates a container and returns the operation ID.
func (c *Client) CreateContainer(ctx context.Context, body map[string]any) (string, error) {
	return c.operation(ctx, http.MethodPost, c.containerURL("/v2/containers", nil), body)
}

// PatchContainer updates a container and returns the operation ID.
func (c *Client) PatchContainer(ctx context.Context, name string, body map[string]any) (string, error) {
	return c.operation(ctx, http.MethodPatch,
		c.containerURL("/v2/containers/"+url.PathEscape(name), nil), body)
}

// DeleteContainer deletes a container and returns the operation ID.
func (c *Client) DeleteContainer(ctx context.Context, name string) (string, error) {
	return c.operation(ctx, http.MethodDelete,
		c.containerURL("/v2/containers/"+url.PathEscape(name), nil), nil)
}

// StartContainer starts a stopped container.
func (c *Client) StartContainer(ctx context.Context, name string) (string, error) {
	return c.operation(ctx, http.MethodPost,
		c.containerURL("/v2/containers/"+url.PathEscape(name)+"/start", nil), nil)
}

// StopContainer stops a container.
func (c *Client) StopContainer(ctx context.Context, name string) (string, error) {
	return c.operation(ctx, http.MethodPost,
		c.containerURL("/v2/containers/"+url.PathEscape(name)+"/stop", nil), nil)
}

func (c *Client) operation(ctx context.Context, method, endpoint string, body map[string]any) (string, error) {
	data, err := c.do(ctx, method, endpoint, body)
	if err != nil {
		return "", err
	}
	var op struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(data, &op); err != nil {
		return "", fmt.Errorf("decode operation: %w", err)
	}
	return op.ID, nil
}

// WaitRunning polls a container until it is running.
func (c *Client) WaitRunning(ctx context.Context, name string, interval time.Duration) (map[string]any, error) {
	if interval <= 0 {
		interval = 5 * time.Second
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		current, err := c.GetContainer(ctx, name)
		if err == nil {
			status := stringValue(current["status"])
			switch status {
			case "running":
				return current, nil
			case "rejected", "error", "deleted":
				return current, fmt.Errorf("container %s is %s", name, status)
			}
		} else if !errors.Is(err, ErrNotFound) {
			return nil, err
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-ticker.C:
		}
	}
}

// LogLine is one application or system log line.
type LogLine struct {
	Timestamp     string `json:"timestamp,omitempty"`
	LastTimestamp string `json:"lastTimestamp,omitempty"`
	Level         string `json:"level,omitempty"`
	Message       string `json:"message,omitempty"`
	Reason        string `json:"reason,omitempty"`
	EventType     string `json:"eventType,omitempty"`
}

// Logs returns application logs, or system logs when system is true.
func (c *Client) Logs(ctx context.Context, name string, system bool, pageSize int) ([]LogLine, error) {
	if pageSize <= 0 {
		pageSize = 100
	}
	path := "/v2/containers/" + url.PathEscape(name) + "/logs"
	if system {
		path = "/v2/containers/" + url.PathEscape(name) + "/systemLogs"
	}
	query := url.Values{"pageSize": []string{fmt.Sprint(pageSize)}}
	data, err := c.do(ctx, http.MethodGet, c.containerURL(path, query), nil)
	if err != nil {
		return nil, err
	}
	var out struct {
		Data []LogLine `json:"data"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, fmt.Errorf("decode logs: %w", err)
	}
	return out.Data, nil
}

// Certificate is a Certificate Manager certificate.
type Certificate struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Type     string   `json:"type,omitempty"`
	Status   string   `json:"status,omitempty"`
	DNSNames []string `json:"dnsNames,omitempty"`
	NotAfter string   `json:"notAfter,omitempty"`
}

// ListCertificates returns certificates filtered by name and/or DNS name.
func (c *Client) ListCertificates(ctx context.Context, name, dnsName string) ([]Certificate, error) {
	query := url.Values{}
	if name != "" {
		query.Set("name", name)
	}
	if dnsName != "" {
		query.Set("dnsName", dnsName)
	}
	data, err := c.do(ctx, http.MethodGet, c.certificateURL(query), nil)
	if err != nil {
		return nil, err
	}
	var raw struct {
		Certificates []map[string]any `json:"certificates"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("decode certificates: %w", err)
	}
	out := make([]Certificate, 0, len(raw.Certificates))
	for _, item := range raw.Certificates {
		cert := Certificate{
			ID:     stringValue(item["id"]),
			Name:   stringValue(item["name"]),
			Type:   stringValue(item["type"]),
			Status: stringValue(item["status"]),
		}
		cert.DNSNames = stringSlice(item["dnsNames"])
		if len(cert.DNSNames) == 0 {
			cert.DNSNames = stringSlice(item["dnsNamesList"])
		}
		cert.NotAfter = stringValue(item["notAfter"])
		if cert.NotAfter == "" {
			cert.NotAfter = stringValue(item["notAfterTime"])
		}
		out = append(out, cert)
	}
	return out, nil
}

func stringValue(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

func stringSlice(v any) []string {
	items, ok := v.([]any)
	if !ok {
		if values, ok := v.([]string); ok {
			return values
		}
		return nil
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		if s, ok := item.(string); ok {
			out = append(out, s)
		}
	}
	return out
}
