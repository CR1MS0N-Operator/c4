// Package output provides versioned, machine-readable stdout formatting for C4.
package output

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"
	"unicode"
)

// SchemaVersion is the wire schema version emitted in every JSON envelope.
const SchemaVersion = "v1"

// Format selects how operational command results are written to stdout.
type Format string

const (
	FormatText Format = "text"
	FormatJSON Format = "json"
)

// ParseFormat parses and validates an --output flag value. Empty defaults to text.
func ParseFormat(raw string) (Format, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", string(FormatText):
		return FormatText, nil
	case string(FormatJSON):
		return FormatJSON, nil
	default:
		return "", fmt.Errorf("unsupported output format %q (expected text or json)", raw)
	}
}

// Envelope wraps every structured stdout JSON payload with stable metadata.
type Envelope[T any] struct {
	SchemaVersion string    `json:"schema_version"`
	Command       string    `json:"command"`
	Timestamp     time.Time `json:"timestamp"`
	Data          T         `json:"data"`
	Warnings      []string  `json:"warnings,omitempty"`
}

// InstanceStatus is the structured representation of one row from `c4 status`.
type InstanceStatus struct {
	Name         string   `json:"name"`
	Type         string   `json:"type"`
	Status       string   `json:"status"`
	Host         string   `json:"host,omitempty"`
	Version      string   `json:"version,omitempty"`
	Message      string   `json:"message,omitempty"`
	ProviderKind string   `json:"provider_kind"`
	Capabilities []string `json:"capabilities"`
}

// LifecycleResult is the structured representation of a deploy, start, stop, or
// destroy operation.
type LifecycleResult struct {
	Action       string `json:"action"`
	C2           string `json:"c2"`
	Instance     string `json:"instance"`
	ProviderKind string `json:"provider_kind"`
	Status       string `json:"status"`
	Endpoint     string `json:"endpoint,omitempty"`
	DataPurged   bool   `json:"data_purged,omitempty"`
	Message      string `json:"message,omitempty"`
}

// Sanitize strips ASCII and Unicode control characters so provider-controlled
// fields cannot smuggle terminal escapes into structured output.
func Sanitize(s string) string {
	if s == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if unicode.IsControl(r) {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// WriteJSON encodes data inside a versioned v1 Envelope to w.
func WriteJSON[T any](w io.Writer, command string, data T, warnings ...string) error {
	cleanWarnings := make([]string, 0, len(warnings))
	for _, warn := range warnings {
		if s := strings.TrimSpace(Sanitize(warn)); s != "" {
			cleanWarnings = append(cleanWarnings, s)
		}
	}
	env := Envelope[T]{
		SchemaVersion: SchemaVersion,
		Command:       Sanitize(command),
		Timestamp:     time.Now().UTC(),
		Data:          data,
		Warnings:      cleanWarnings,
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(env)
}
