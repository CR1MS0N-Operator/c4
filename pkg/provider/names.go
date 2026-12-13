package provider

import (
	"fmt"
	"strings"
)

// ValidateInstanceName rejects names that could escape a configured root or
// collide with supervisor state for a different instance. Names are also used
// in provider file names and shell commands, so the accepted set is
// deliberately portable. Compose project names have stricter lowercase rules
// enforced by docker itself.
func ValidateInstanceName(name string) error {
	if name == "" || len(name) > 63 {
		return fmt.Errorf("instance name must be 1-63 characters")
	}
	if strings.HasSuffix(name, ".") {
		return fmt.Errorf("instance name %q must not end in '.'; Windows normalizes that collision away", name)
	}
	stem, _, _ := strings.Cut(name, ".")
	switch strings.ToUpper(stem) {
	case "CON", "PRN", "AUX", "NUL",
		"COM1", "COM2", "COM3", "COM4", "COM5", "COM6", "COM7", "COM8", "COM9",
		"LPT1", "LPT2", "LPT3", "LPT4", "LPT5", "LPT6", "LPT7", "LPT8", "LPT9":
		return fmt.Errorf("instance name %q is reserved by Windows and is not portable", name)
	}
	for i, r := range name {
		ok := r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' ||
			i > 0 && (r == '.' || r == '_' || r == '-')
		if !ok {
			return fmt.Errorf("instance name %q must contain only letters, digits, '.', '_' or '-' and start with a letter or digit", name)
		}
	}
	return nil
}
