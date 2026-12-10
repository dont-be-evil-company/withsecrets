package guiapi

import "fmt"

// Project is the config files for one session, farthest file first.
type Project struct {
	Files []string
}

// ProjectOf is a single-file project. Tests and direct edits use it.
func ProjectOf(path string) Project {
	if path == "" {
		return Project{}
	}
	return Project{Files: []string{path}}
}

// Closest is the file writes update.
func (p Project) Closest() (string, error) {
	if len(p.Files) == 0 {
		return "", fmt.Errorf("no config file")
	}
	return p.Files[len(p.Files)-1], nil
}

// EnvironmentSummary describes a configured environment.
type EnvironmentSummary struct {
	Name       string `json:"name"`
	Provider   string `json:"provider"`
	Project    string `json:"project"`
	Inherited  bool   `json:"inherited"`
	Source     string `json:"source,omitempty"`
	SourceFile string `json:"sourceFile,omitempty"`
}

// SecretRow is a single secret mapping with resolved plain and masked values.
type SecretRow struct {
	EnvVar      string   `json:"envVar"`
	Value       string   `json:"value"`
	MaskedValue string   `json:"maskedValue"`
	RefKind     string   `json:"refKind"` // secret-key | secret-path | param-key | param-path | value
	Ref         string   `json:"ref"`
	Paths       []string `json:"paths,omitempty"`
	ProviderKey string   `json:"providerKey,omitempty"`
	Provider    string   `json:"provider"`
	Project     string   `json:"project"`
	Region      string   `json:"region,omitempty"`
	IsMapping   bool     `json:"isMapping"`
	Inherited   bool     `json:"inherited"`
	Source      string   `json:"source,omitempty"`
	SourceFile  string   `json:"sourceFile,omitempty"`
	Type        string   `json:"type,omitempty"`
	Description string   `json:"description,omitempty"`
}

// CreateInput holds fields for creating a secret and ws.yaml mapping.
type CreateInput struct {
	ConfigPath  string
	Files       []string
	EnvName     string
	EnvVar      string
	Kind        string // secret-key | secret-path | param-path; default secret-key
	SecretKey   string
	Paths       []string
	Value       string
	Description string
	Replication string   // "global" | "user-managed"
	Locations   []string // GCP user-managed locations
}

// CreateOptions holds pre-filled values for the create form.
type CreateOptions struct {
	Provider            string   `json:"provider"`
	Replication         string   `json:"replication"` // "global" | "user-managed"
	Locations           []string `json:"locations"`   // filtered locations for multiselect
	AllLocations        []string `json:"allLocations,omitempty"`
	SelectedLocations   []string `json:"selectedLocations,omitempty"`
	SupportsReplication bool     `json:"supportsReplication"`
}
