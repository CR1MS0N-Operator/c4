package provider

import (
	"strings"
	"testing"
)

func TestValidateInstanceName(t *testing.T) {
	for _, name := range []string{"sliver", "alpha-1", "alpha_2", "alpha.3", "com10", "console"} {
		if err := ValidateInstanceName(name); err != nil {
			t.Errorf("ValidateInstanceName(%q): %v", name, err)
		}
	}
	for _, name := range []string{"", "../evil", "a/b", "a\\b", "-alpha", ".alpha", "_alpha", "a b", "a\nb", "alpha.", "CON", "con.txt", "com1", "lpt9.foo", strings.Repeat("a", 64)} {
		if err := ValidateInstanceName(name); err == nil {
			t.Errorf("ValidateInstanceName(%q) succeeded", name)
		}
	}
}
