// Package permissions implements the default-deny authorization policy.
package permissions

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Policy maps group names to permission patterns.
type Policy struct {
	Groups map[string][]string `json:"groups"`
	path   string
}

// ErrNoPolicy is returned when the policy file is missing.
var ErrNoPolicy = errors.New("permissions: policy file not found")

// Default returns an empty policy: every request is denied.
func Default() *Policy { return &Policy{Groups: map[string][]string{}} }

// Load reads a policy file. A missing file yields ErrNoPolicy and an empty
// (deny-all) policy so the caller can log and continue safely.
func Load(path string) (*Policy, error) {
	raw, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		if os.IsNotExist(err) {
			p := Default()
			p.path = path
			return p, ErrNoPolicy
		}
		return Default(), err
	}
	var doc struct {
		Groups map[string][]string `json:"groups"`
	}
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&doc); err != nil {
		return Default(), fmt.Errorf("permissions: invalid json: %w", err)
	}
	if doc.Groups == nil {
		doc.Groups = map[string][]string{}
	}
	return &Policy{Groups: doc.Groups, path: path}, nil
}

// Path returns the file the policy was loaded from.
func (p *Policy) Path() string { return p.path }

// PermissionsFor merges the permissions of all groups, in stable order.
func (p *Policy) PermissionsFor(groups []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, g := range groups {
		for _, perm := range p.Groups[g] {
			perm = strings.TrimSpace(perm)
			if perm == "" || seen[perm] {
				continue
			}
			seen[perm] = true
			out = append(out, perm)
		}
	}
	return out
}

// Can reports whether the granted set allows the required permission.
func (p *Policy) Can(granted []string, required string) bool {
	for _, g := range granted {
		if Match(g, required) {
			return true
		}
	}
	return false
}

// CanGroups is a convenience wrapper for Can.
func (p *Policy) CanGroups(groups []string, required string) bool {
	return p.Can(p.PermissionsFor(groups), required)
}

// Match checks a granted pattern against a required permission.
// Supported patterns: exact, "*", "module:*" and "*:level".
func Match(pattern, required string) bool {
	if pattern == "*" || pattern == required {
		return true
	}
	pp := strings.SplitN(pattern, ":", 2)
	rp := strings.SplitN(required, ":", 2)
	if len(pp) != 2 || len(rp) != 2 {
		return false
	}
	if pp[1] != "*" && pp[1] != rp[1] {
		return false
	}
	return pp[0] == "*" || pp[0] == rp[0]
}

// WriteAtomic saves the policy. It is used by tooling, not by the web API.
func (p *Policy) WriteAtomic(path string) error {
	raw, err := json.MarshalIndent(struct {
		Groups map[string][]string `json:"groups"`
	}{p.Groups}, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(path, append(raw, '\n'), 0o644)
}
