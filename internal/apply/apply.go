package apply

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/wett1988/cloud-ca/internal/api"
	"github.com/wett1988/cloud-ca/internal/manifest"
)

// Client is the subset of the API used by apply.
type Client interface {
	GetContainer(ctx context.Context, name string) (map[string]any, error)
	CreateContainer(ctx context.Context, body map[string]any) (string, error)
	PatchContainer(ctx context.Context, name string, body map[string]any) (string, error)
	WaitRunning(ctx context.Context, name string, interval time.Duration) (map[string]any, error)
	ListCertificates(ctx context.Context, name, dnsName string) ([]api.Certificate, error)
}

// Options controls one apply run.
type Options struct {
	ProjectID string
	Image     string
	DryRun    bool
	Wait      bool
	Timeout   time.Duration
}

// Result is the outcome of apply.
type Result struct {
	Action      string         `json:"action"`
	OperationID string         `json:"operationId,omitempty"`
	Changes     []Change       `json:"changes,omitempty"`
	Body        map[string]any `json:"body,omitempty"`
	Container   map[string]any `json:"container,omitempty"`
}

// Run applies a manifest idempotently.
func Run(ctx context.Context, client Client, m *manifest.Manifest, opts Options) (*Result, error) {
	if err := m.ValidateForApply(); err != nil {
		return nil, err
	}
	projectID := opts.ProjectID
	if projectID == "" {
		projectID = m.Spec.ProjectID
	}
	if projectID == "" {
		return nil, errors.New("project ID is required (--project-id, CLOUDRU_PROJECT_ID, or spec.projectId)")
	}
	image := opts.Image
	if image == "" {
		image = m.Spec.Image
	}
	if image == "" {
		return nil, errors.New("image is required (spec.image or --image)")
	}

	domains, domainsManaged, err := ResolveDomains(ctx, client, m)
	if err != nil {
		return nil, err
	}

	current, err := client.GetContainer(ctx, m.Metadata.Name)
	if errors.Is(err, api.ErrNotFound) {
		body := BuildCreateBody(m, projectID, image, domains, domainsManaged)
		result := &Result{Action: "create", Body: body}
		if opts.DryRun {
			result.Action = "dry-run-create"
			return result, nil
		}
		opID, err := client.CreateContainer(ctx, body)
		if err != nil {
			return nil, err
		}
		result.OperationID = opID
		if opts.Wait {
			container, err := wait(ctx, client, m.Metadata.Name, opts.Timeout)
			if err != nil {
				return result, err
			}
			result.Container = container
		}
		return result, nil
	}
	if err != nil {
		return nil, err
	}

	body, changes, err := BuildPatchBody(m, current, projectID, image, domains, domainsManaged)
	if err != nil {
		return nil, err
	}
	result := &Result{Action: "update", Changes: changes, Body: body}
	if len(changes) == 0 {
		result.Action = "unchanged"
		result.Container = current
		return result, nil
	}
	if opts.DryRun {
		result.Action = "dry-run-update"
		return result, nil
	}
	opID, err := client.PatchContainer(ctx, m.Metadata.Name, body)
	if err != nil {
		return nil, err
	}
	result.OperationID = opID
	if opts.Wait {
		container, err := wait(ctx, client, m.Metadata.Name, opts.Timeout)
		if err != nil {
			return result, err
		}
		result.Container = container
	}
	return result, nil
}

func wait(ctx context.Context, client Client, name string, timeout time.Duration) (map[string]any, error) {
	if timeout <= 0 {
		timeout = 10 * time.Minute
	}
	waitCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	container, err := client.WaitRunning(waitCtx, name, 5*time.Second)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, fmt.Errorf("timed out waiting for %s to become running", name)
		}
		return nil, err
	}
	return container, nil
}
