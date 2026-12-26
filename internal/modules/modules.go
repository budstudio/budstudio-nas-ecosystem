// Package modules reads module manifests from /etc/nas/modules.d.
package modules

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

var idPattern = regexp.MustCompile(`^[a-z][a-z0-9-]{1,31}$`)

// Manifest describes an installed module.
type Manifest struct {
	ID                 string `json:"id"`
	Version            string `json:"version"`
	Name               string `json:"name"`
	Icon               string `json:"icon"`
	Route              string `json:"route"`
	APIBase            string `json:"api_base"`
	Socket             string `json:"socket"`
	RequiredPermission string `json:"required_permission"`
	Health             string `json:"health"`
	Order              int    `json:"order,omitempty"`
}

// Validate enforces the manifest contract.
func (m Manifest) Validate() error {
	if !idPattern.MatchString(m.ID) {
		return fmt.Errorf("modules: invalid id %q", m.ID)
	}
	if m.Name == "" || m.Version == "" {
		return fmt.Errorf("modules: %s needs name and version", m.ID)
	}
	if !filepath.IsAbs(m.Socket) {
		return fmt.Errorf("modules: %s socket must be absolute", m.ID)
	}
	if !strings.HasPrefix(m.APIBase, "/api/") {
		return fmt.Errorf("modules: %s api_base must start with /api/", m.ID)
	}
	if m.Route == "" || !strings.HasPrefix(m.Route, "/") {
		return fmt.Errorf("modules: %s route must be absolute", m.ID)
	}
	if strings.Count(m.RequiredPermission, ":") != 1 {
		return fmt.Errorf("modules: %s required_permission must be module:level", m.ID)
	}
	if m.Health == "" {
		return fmt.Errorf("modules: %s health is required", m.ID)
	}
	if !strings.HasPrefix(m.Health, "/") {
		return fmt.Errorf("modules: %s health must be absolute", m.ID)
	}
	return nil
}

// LoadDir reads all *.json manifests. Invalid manifests are reported and
// skipped (fail closed per module, not for the whole core).
func LoadDir(dir string) ([]Manifest, []error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, []error{err}
	}
	var (
		out  []Manifest
		errs []error
	)
	seen := map[string]bool{}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		path := filepath.Join(dir, e.Name())
		raw, err := os.ReadFile(filepath.Clean(path))
		if err != nil {
			errs = append(errs, err)
			continue
		}
		var m Manifest
		dec := json.NewDecoder(strings.NewReader(string(raw)))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&m); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", path, err))
			continue
		}
		if err := m.Validate(); err != nil {
			errs = append(errs, err)
			continue
		}
		if seen[m.ID] {
			errs = append(errs, fmt.Errorf("%s: duplicate id %q", path, m.ID))
			continue
		}
		seen[m.ID] = true
		out = append(out, m)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Order != out[j].Order {
			return out[i].Order < out[j].Order
		}
		return out[i].ID < out[j].ID
	})
	return out, errs
}

// Find returns the manifest for an id.
func Find(list []Manifest, id string) (Manifest, bool) {
	for _, m := range list {
		if m.ID == id {
			return m, true
		}
	}
	return Manifest{}, false
}
