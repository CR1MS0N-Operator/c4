package c4lib

import "testing"

func TestResolveVersionPrefersInjectedValue(t *testing.T) {
	orig := Version
	defer func() { Version = orig }()

	Version = "v0.2.0"
	if got := ResolveVersion(); got != "v0.2.0" {
		t.Fatalf("ResolveVersion() = %q, want v0.2.0", got)
	}

	Version = "dev"
	if got := ResolveVersion(); got == "" {
		t.Fatalf("ResolveVersion() returned empty string")
	}
}
