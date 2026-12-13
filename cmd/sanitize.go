package cmd

import "github.com/CR1MS0N-Operator/c4/pkg/terminal"

const (
	// maxTerminalFieldRunes keeps one server-controlled cell or health
	// message from flooding the operator's terminal. maxTerminalErrorRunes
	// applies the same boundary to a final error while preserving enough
	// output for debugging.
	maxTerminalFieldRunes = 256
	maxTerminalErrorRunes = 4096
)

func truncateRunes(s string, max int) string {
	count := 0
	for i := range s {
		if count == max {
			return s[:i] + "…[truncated]"
		}
		count++
	}
	return s
}

// sanitizeField removes terminal control characters from implant- or
// provider-reported strings before they are printed to the operator's terminal.
func sanitizeField(s string) string {
	return truncateRunes(terminal.Sanitize(s), maxTerminalFieldRunes)
}

func sanitizeError(s string) string {
	return truncateRunes(terminal.Sanitize(s), maxTerminalErrorRunes)
}
