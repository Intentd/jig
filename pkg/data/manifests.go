package data

import "github.com/intentd/jig/pkg/data/operator"

// Manifests are the files needed to reproduce data services installation.
type Manifests struct {
	Namespaces  []string
	Operators   operator.Operators
	Credentials Secrets
	Values      map[string]any
	Outputs     Secrets
}

// Manifests builds the installation artifacts described by this plan.
// It does not interact with the Kubernetes cluster.
func (p *Plan) Manifests() (*Manifests, error) {
	if p == nil {
		return nil, nil
	}

	return &Manifests{
		Namespaces:  p.Namespaces,
		Operators:   p.Operators,
		Credentials: p.Credentials,
		Values:      p.Values,
		Outputs:     p.Outputs,
	}, nil
}

// Secrets returns all Secrets in installation order: credentials first,
// followed by outputs.
func (m *Manifests) Secrets() Secrets {
	if m == nil {
		return nil
	}

	secrets := make(Secrets, 0, len(m.Credentials)+len(m.Outputs))
	secrets = append(secrets, m.Credentials...)
	secrets = append(secrets, m.Outputs...)
	return secrets
}
