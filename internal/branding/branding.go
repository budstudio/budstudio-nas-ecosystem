// Package branding loads and saves /etc/nas/branding.json.
package branding

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Branding is the runtime-configurable identity of the web UI.
type Branding struct {
	Name         string            `json:"name"`
	Tagline      string            `json:"tagline,omitempty"`
	Logos        Logos             `json:"logos"`
	Colors       map[string]string `json:"colors,omitempty"`
	Typography   map[string]string `json:"typography,omitempty"`
	DefaultTheme string            `json:"defaultTheme"`
	LoginMessage string            `json:"loginMessage,omitempty"`
}

// Logos holds asset paths relative to /etc/nas/branding/.
type Logos struct {
	Light   string `json:"light,omitempty"`
	Dark    string `json:"dark,omitempty"`
	Favicon string `json:"favicon,omitempty"`
}

// Default returns the shipped branding.
func Default() Branding {
	return Branding{
		Name:         "NAS",
		Tagline:      "Armazenamento e colaboração",
		DefaultTheme: "dark",
		Colors: map[string]string{
			"background": "#0b0f14",
			"surface":    "#121821",
			"primary":    "#3b82f6",
			"accent":     "#22d3ee",
		},
		Typography: map[string]string{
			"sans": "Inter, system-ui, sans-serif",
			"mono": "JetBrains Mono, ui-monospace, monospace",
		},
	}
}

var allowedExt = map[string]bool{
	".png": true, ".svg": true, ".jpg": true, ".jpeg": true, ".webp": true,
	".gif": true, ".ico": true,
}

// Load reads the branding file. A missing file returns the defaults.
func Load(path string) (Branding, error) {
	raw, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		if os.IsNotExist(err) {
			return Default(), nil
		}
		return Default(), err
	}
	b := Default()
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&b); err != nil {
		return Default(), fmt.Errorf("branding: invalid json: %w", err)
	}
	if err := b.Validate(); err != nil {
		return Default(), err
	}
	return b, nil
}

// Validate checks field bounds and asset references.
func (b Branding) Validate() error {
	if strings.TrimSpace(b.Name) == "" {
		return errors.New("branding: name is required")
	}
	if len(b.Name) > 64 || len(b.Tagline) > 160 || len(b.LoginMessage) > 400 {
		return errors.New("branding: text field too long")
	}
	switch b.DefaultTheme {
	case "dark", "light", "system":
	default:
		return fmt.Errorf("branding: invalid defaultTheme %q", b.DefaultTheme)
	}
	for _, ref := range []string{b.Logos.Light, b.Logos.Dark, b.Logos.Favicon} {
		if err := validateAssetRef(ref); err != nil {
			return err
		}
	}
	for k, v := range b.Colors {
		if len(k) > 32 || len(v) > 32 {
			return fmt.Errorf("branding: color %q invalid", k)
		}
	}
	return nil
}

func validateAssetRef(ref string) error {
	if ref == "" {
		return nil
	}
	if filepath.IsAbs(ref) {
		return fmt.Errorf("branding: asset %q must be relative", ref)
	}
	clean := filepath.Clean(ref)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") || strings.Contains(clean, "\\") {
		return fmt.Errorf("branding: asset %q escapes assets dir", ref)
	}
	if !allowedExt[strings.ToLower(filepath.Ext(clean))] {
		return fmt.Errorf("branding: asset %q has unsupported extension", ref)
	}
	return nil
}

// SafeAssetRel resolves an asset reference for serving. It returns the clean
// path and false when the reference is not safe.
func SafeAssetRel(ref string) (string, bool) {
	if validateAssetRef(ref) != nil {
		return "", false
	}
	return filepath.Clean(ref), true
}

// Save writes the branding atomically and preserves file mode.
func Save(path string, b Branding) error {
	if err := b.Validate(); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(b, "", "  ")
	if err != nil {
		return err
	}
	return writeAtomic(path, append(raw, '\n'), 0o644)
}

func writeAtomic(path string, data []byte, mode os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".branding-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer func() { _ = os.Remove(name) }()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(name, path); err != nil {
		return err
	}
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer func() { _ = d.Close() }()
	return d.Sync()
}
