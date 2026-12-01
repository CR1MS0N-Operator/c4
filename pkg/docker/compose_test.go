package docker

import "testing"

func TestNormalizeSocket(t *testing.T) {
	cases := map[string]string{
		"":                            "",
		"/var/run/docker.sock":        "unix:///var/run/docker.sock",
		"unix:///var/run/docker.sock": "unix:///var/run/docker.sock",
		"tcp://localhost:2375":        "tcp://localhost:2375",
		"ssh://user@host":             "ssh://user@host",
	}
	for in, want := range cases {
		if got := normalizeSocket(in); got != want {
			t.Errorf("normalizeSocket(%q) = %q, want %q", in, got, want)
		}
	}
}
