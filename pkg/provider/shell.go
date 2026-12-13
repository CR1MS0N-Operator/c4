package provider

import "strings"

// ShellQuote quotes value for POSIX shell single-quoted-string syntax.
func ShellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", `'"'"'`) + "'"
}
