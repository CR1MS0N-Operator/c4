package cmd

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CR1MS0N-Operator/c4/pkg/config"
)

// TestPipedAnswersReachPurgePrompt guards the regression where the destroy
// confirmation and the data-purge confirmation each created their own
// bufio.Reader: the first read buffered both piped lines, so the purge prompt
// saw EOF and silently kept the data directory.
func TestPipedAnswersReachPurgePrompt(t *testing.T) {
	dataDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dataDir, "mythic.db"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}

	old := rootConfig
	rootConfig = &config.Config{}
	rootConfig.Mythic.DataDir = dataDir
	t.Cleanup(func() { rootConfig = old })

	// One shared reader, as destroyMythic now does: first answer confirms the
	// destroy prompt, second answer must still be there for the purge prompt.
	reader := bufio.NewReader(strings.NewReader("y\ny\n"))

	first, err := readAnswer(reader)
	if err != nil {
		t.Fatal(err)
	}
	if !isYes(first) {
		t.Fatalf("first answer = %q, want yes", first)
	}

	if err := purgeMythicData(reader); err != nil {
		t.Fatalf("purgeMythicData: %v", err)
	}
	if _, err := os.Stat(dataDir); !os.IsNotExist(err) {
		t.Fatal("data directory was not purged: piped second answer was lost")
	}
}
