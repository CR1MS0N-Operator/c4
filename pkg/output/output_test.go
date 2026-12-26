package output

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestParseFormat(t *testing.T) {
	cases := []struct {
		in      string
		want    Format
		wantErr bool
	}{
		{"", FormatText, false},
		{"text", FormatText, false},
		{"TEXT", FormatText, false},
		{"json", FormatJSON, false},
		{"  JSON ", FormatJSON, false},
		{"yaml", "", true},
		{"xml", "", true},
	}
	for _, tc := range cases {
		got, err := ParseFormat(tc.in)
		if tc.wantErr {
			if err == nil {
				t.Errorf("ParseFormat(%q) expected error, got %q", tc.in, got)
			}
			continue
		}
		if err != nil {
			t.Errorf("ParseFormat(%q) unexpected error: %v", tc.in, err)
		}
		if got != tc.want {
			t.Errorf("ParseFormat(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestWriteJSONEnvelopeAndEmptySlice(t *testing.T) {
	var buf bytes.Buffer
	empty := make([]InstanceStatus, 0)
	if err := WriteJSON(&buf, "status", empty, "warn\x1b[31mred"); err != nil {
		t.Fatalf("WriteJSON error: %v", err)
	}

	raw := buf.String()
	if strings.Contains(raw, "\x1b") {
		t.Fatalf("control character leaked into JSON output: %q", raw)
	}
	if strings.Contains(raw, `"data": null`) {
		t.Fatalf("empty slice serialized as null instead of []: %s", raw)
	}

	var decoded Envelope[[]InstanceStatus]
	if err := json.Unmarshal(buf.Bytes(), &decoded); err != nil {
		t.Fatalf("json.Unmarshal error: %v\nraw: %s", err, raw)
	}
	if decoded.SchemaVersion != SchemaVersion {
		t.Errorf("schema_version = %q, want %q", decoded.SchemaVersion, SchemaVersion)
	}
	if decoded.Command != "status" {
		t.Errorf("command = %q, want %q", decoded.Command, "status")
	}
	if decoded.Timestamp.IsZero() {
		t.Errorf("timestamp must be populated")
	}
	if len(decoded.Data) != 0 {
		t.Errorf("len(data) = %d, want 0", len(decoded.Data))
	}
	if len(decoded.Warnings) != 1 || decoded.Warnings[0] != "warn[31mred" {
		t.Errorf("warnings = %#v, want sanitized warning", decoded.Warnings)
	}
}
