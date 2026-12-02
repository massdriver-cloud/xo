package attestation

import (
	"context"
	"fmt"
	"os"

	"github.com/massdriver-cloud/massdriver-sdk-go/massdriver/provisioning"
	"github.com/massdriver-cloud/massdriver-sdk-go/massdriver/provisioning/attestations"
)

// Publisher resolves subjects and pushes statements for the in-flight
// deployment.
type Publisher struct {
	service *attestations.Service
	org     string
	id      string
}

// NewPublisher returns a [*Publisher] for the deployment the provisioner
// runs, from the standard MASSDRIVER_* environment.
func NewPublisher() (*Publisher, error) {
	pc, err := provisioning.NewClient()
	if err != nil {
		return nil, fmt.Errorf("initialize massdriver provisioning client: %w", err)
	}
	cfg := pc.Config()
	return &Publisher{service: pc.Attestations, org: cfg.OrganizationID, id: cfg.DeploymentID}, nil
}

// Subject returns the descriptor of the deployment's manifest when step is
// "", and of the step's manifest otherwise. A statement about the deployment
// or step names it as its subject.
func (p *Publisher) Subject(ctx context.Context, step string) (ResourceDescriptor, error) {
	repo, err := p.service.Target(step)
	if err != nil {
		return ResourceDescriptor{}, err
	}
	desc, err := repo.Resolve(ctx, attestations.SubjectTag)
	if err != nil {
		return ResourceDescriptor{}, fmt.Errorf("resolve attestation subject: %w", err)
	}
	digest, err := Digest(desc.Digest.String())
	if err != nil {
		return ResourceDescriptor{}, err
	}
	name := p.org + "/" + p.id
	if step != "" {
		name += "/" + step
	}
	return ResourceDescriptor{Name: name, Digest: digest, MediaType: desc.MediaType}, nil
}

// Push pushes an unsigned statement about the deployment (step "") or one of
// its steps, and returns the attestation manifest's digest.
func (p *Publisher) Push(ctx context.Context, step string, stmt *Statement) (string, error) {
	content, err := stmt.Marshal()
	if err != nil {
		return "", fmt.Errorf("encode statement: %w", err)
	}
	desc, err := p.service.Push(ctx, attestations.PushInput{
		Step:      step,
		MediaType: attestations.MediaTypeInToto,
		Content:   content,
	})
	if err != nil {
		return "", err
	}
	return desc.Digest.String(), nil
}

// WriteFile writes a statement as JSON to path.
func WriteFile(path string, stmt *Statement) error {
	content, err := stmt.Marshal()
	if err != nil {
		return fmt.Errorf("encode statement: %w", err)
	}
	return os.WriteFile(path, content, 0o600)
}
