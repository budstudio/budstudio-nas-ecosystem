package branding

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadMissingUsesDefaults(t *testing.T) {
	b, err := Load(filepath.Join(t.TempDir(), "branding.json"))
	if err != nil {
		t.Fatal(err)
	}
	if b.Name != "NAS" || b.DefaultTheme != "dark" {
		t.Fatalf("unexpected defaults: %+v", b)
	}
}

func TestValidateAssets(t *testing.T) {
	cases := []struct {
		ref string
		ok  bool
	}{
		{"logo-dark.png", true},
		{"sub/logo.svg", true},
		{"", true},
		{"../etc/passwd", false},
		{"/etc/passwd", false},
		{"logo.exe", false},
		{"a/../../b.png", false},
		{"..\\logo.png", false},
	}
	for _, c := range cases {
		b := Default()
		b.Logos.Dark = c.ref
		err := b.Validate()
		if c.ok && err != nil {
			t.Errorf("%q should be valid: %v", c.ref, err)
		}
		if !c.ok && err == nil {
			t.Errorf("%q should be invalid", c.ref)
		}
	}
}

func TestSaveLoadRoundtrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "etc", "branding.json")
	b := Default()
	b.Name = "Studio NAS"
	b.Logos.Light = "logo.png"
	if err := Save(path, b); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o644 {
		t.Fatalf("mode=%v", info.Mode().Perm())
	}
	got, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "Studio NAS" || got.Logos.Light != "logo.png" {
		t.Fatalf("roundtrip lost data: %+v", got)
	}
}

func TestSaveRejectsInvalidTheme(t *testing.T) {
	b := Default()
	b.DefaultTheme = "neon"
	if err := Save(filepath.Join(t.TempDir(), "b.json"), b); err == nil {
		t.Fatal("expected error")
	}
}
