package main

import (
	"bufio"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// TestDirectDependenciesFrozen makes the standard-library dependency policy
// executable. The existing direct dependencies are the complete legacy
// exception list; adding one requires changing this test and therefore naming
// the justification in code review.
func TestDirectDependenciesFrozen(t *testing.T) {
	allowed := map[string]string{
		"github.com/rs/zerolog":  "legacy structured logging dependency",
		"github.com/spf13/cobra": "legacy CLI framework dependency",
		"github.com/spf13/viper": "legacy configuration dependency",
		"gopkg.in/yaml.v3":       "exec-provider and Compose YAML parsing dependency",
	}

	data, err := os.ReadFile("go.mod")
	if err != nil {
		t.Fatalf("read go.mod: %v", err)
	}

	var direct []string
	inRequireBlock := false
	scanner := bufio.NewScanner(strings.NewReader(string(data)))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		switch {
		case line == "require (":
			inRequireBlock = true
			continue
		case inRequireBlock && line == ")":
			inRequireBlock = false
			continue
		case strings.HasPrefix(line, "require ") && !strings.HasSuffix(line, "("):
			line = strings.TrimSpace(strings.TrimPrefix(line, "require "))
			if !strings.Contains(line, "// indirect") {
				direct = append(direct, strings.Fields(line)[0])
			}
		case inRequireBlock && line != "" && !strings.Contains(line, "// indirect"):
			direct = append(direct, strings.Fields(line)[0])
		}
	}
	if err := scanner.Err(); err != nil {
		t.Fatalf("scan go.mod: %v", err)
	}

	for _, module := range direct {
		if _, ok := allowed[module]; !ok {
			t.Errorf("new direct dependency %s is outside the frozen exception list; use the standard library or add a reviewed justification to this test", module)
		}
	}
}

// TestFirstPartySourceLanguages enforce the repository's language boundary:
// c4 is a Go CLI, so new first-party software in this tree is Go. Content,
// configuration, documentation, and assets are unaffected; source files in
// other implementation languages fail before review.
func TestFirstPartySourceLanguages(t *testing.T) {
	disallowed := map[string]bool{
		".c": true, ".cc": true, ".cpp": true, ".cxx": true,
		".h": true, ".hh": true, ".hpp": true,
		".js": true, ".jsx": true, ".mjs": true, ".cjs": true,
		".ts": true, ".tsx": true,
		".py": true, ".rs": true, ".sh": true,
	}
	var violations []string
	err := filepath.WalkDir(".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			switch entry.Name() {
			case ".git", "node_modules", "dist":
				return filepath.SkipDir
			}
			return nil
		}
		if disallowed[strings.ToLower(filepath.Ext(path))] {
			violations = append(violations, filepath.ToSlash(path))
		}
		return nil
	})
	if err != nil {
		t.Fatalf("scan source tree: %v", err)
	}
	sort.Strings(violations)
	for _, path := range violations {
		t.Errorf("non-Go first-party source file %s is outside c4's Go CLI boundary", path)
	}
}

var workflowUsesPattern = regexp.MustCompile(`^\s*uses:\s*['"]?([^'"\s#]+)`)

// TestWorkflowActionsArePinned converts the supply-chain rule into a check:
// every non-local GitHub Action or reusable workflow reference must use a
// full commit SHA, and every workflow must declare explicit token
// permissions rather than inherit broad defaults.
func TestWorkflowActionsArePinned(t *testing.T) {
	workflowDir := filepath.Join(".github", "workflows")
	entries, err := os.ReadDir(workflowDir)
	if err != nil {
		t.Fatalf("read workflow directory: %v", err)
	}
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || (!strings.HasSuffix(name, ".yml") && !strings.HasSuffix(name, ".yaml")) {
			continue
		}
		path := filepath.Join(workflowDir, name)
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v", path, err)
		}
		text := string(data)
		if !regexp.MustCompile(`(?m)^\s*permissions:`).MatchString(text) {
			t.Errorf("%s does not declare explicit GitHub token permissions", path)
		}
		if regexp.MustCompile(`(?m)^\s*permissions:\s*write-all\s*$`).MatchString(text) {
			t.Errorf("%s uses write-all GitHub token permissions", path)
		}
		for lineNo, line := range strings.Split(text, "\n") {
			match := workflowUsesPattern.FindStringSubmatch(line)
			if match == nil {
				continue
			}
			uses := match[1]
			if strings.HasPrefix(uses, "./") {
				continue
			}
			at := strings.LastIndex(uses, "@")
			if at < 0 || !isFullCommitSHA(uses[at+1:]) {
				t.Errorf("%s:%d action %q is not pinned to a full commit SHA", path, lineNo+1, uses)
			}
		}
	}
}

func isFullCommitSHA(ref string) bool {
	if len(ref) != 40 {
		return false
	}
	for _, r := range ref {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') {
			return false
		}
	}
	return true
}

// TestSecurityScanPinAndInputMatch keeps the reusable scanner workflow and
// the scanner source checkout at the same reviewed commit. Updating only one
// half makes CI scan a different rule set than the pin review approved.
func TestSecurityScanPinAndInputMatch(t *testing.T) {
	path := filepath.Join(".github", "workflows", "security-scan.yml")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	text := string(data)
	usesMatch := regexp.MustCompile(`security-scan\.yml@([0-9a-f]{40})`).FindStringSubmatch(text)
	refMatch := regexp.MustCompile(`(?m)^\s*secscan-ref:\s*([0-9a-f]{40})\s*$`).FindStringSubmatch(text)
	if usesMatch == nil || refMatch == nil {
		t.Fatalf("%s must pin both the reusable workflow and secscan-ref to full commit SHAs", path)
	}
	if usesMatch[1] != refMatch[1] {
		t.Fatalf("security-scan reusable workflow pin %s differs from secscan-ref %s", usesMatch[1], refMatch[1])
	}
}

var justifiedPackageGlobals = map[string]string{
	"cmd/root.go:cfgFile":                           "Cobra persistent flag binding",
	"cmd/root.go:jsonLog":                           "Cobra persistent flag binding",
	"cmd/root.go:rootConfig":                        "loaded once during root command initialization",
	"cmd/root.go:rootLogger":                        "loaded once during root command initialization",
	"cmd/root.go:verbose":                           "Cobra persistent flag binding",
	"pkg/docker/compose.go:composeBaseNames":        "immutable-in-practice compose filename lookup table",
	"pkg/docker/compose.go:composeOverrideNames":    "immutable-in-practice compose override lookup table",
	"pkg/execprovider/provider.go:errLifecycleBusy": "stable sentinel error",
	"pkg/graphql/client.go:errPinMismatch":          "stable sentinel error",
	"pkg/provider/paths.go:broadUnixPurgeRoots":     "immutable-in-practice purge denylist",
	"pkg/provider/paths.go:sensitiveHomePurgeNames": "immutable-in-practice purge denylist",
}

// TestPackageGlobalsRequireJustification makes the no-new-globals rule
// executable. Cobra's command wiring uses package-level *Cmd values by
// convention; every other package-level variable in production code must be
// in this reviewed table with its reason.
func TestPackageGlobalsRequireJustification(t *testing.T) {
	var violations []string
	err := filepath.WalkDir(".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if entry.Name() == ".git" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}

		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return fmt.Errorf("parse %s: %w", path, err)
		}
		slashPath := filepath.ToSlash(path)
		for _, decl := range file.Decls {
			gen, ok := decl.(*ast.GenDecl)
			if !ok || gen.Tok != token.VAR {
				continue
			}
			for _, spec := range gen.Specs {
				value := spec.(*ast.ValueSpec)
				for _, name := range value.Names {
					if name.Name == "_" {
						continue
					}
					if strings.HasPrefix(slashPath, "cmd/") && strings.HasSuffix(name.Name, "Cmd") {
						continue
					}
					key := slashPath + ":" + name.Name
					if _, ok := justifiedPackageGlobals[key]; !ok {
						violations = append(violations, key)
					}
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("scan package globals: %v", err)
	}
	sort.Strings(violations)
	for _, violation := range violations {
		t.Errorf("package-level variable %s lacks a reviewed justification in policy_test.go", violation)
	}
}

// TestComposeTemplateChangesCarryProviderTests enforces the template-change
// coupling rule when CI provides the pull-request base SHA. Local runs skip
// because there is no authoritative diff base; pull_request CI supplies one.
func TestComposeTemplateChangesCarryProviderTests(t *testing.T) {
	baseSHA := os.Getenv("C4_PR_BASE_SHA")
	if baseSHA == "" {
		t.Skip("C4_PR_BASE_SHA is only set for pull-request CI")
	}
	cmd := exec.Command("git", "diff", "--name-only", baseSHA+"...HEAD")
	output, err := cmd.Output()
	if err != nil {
		t.Fatalf("diff against pull-request base %s: %v", baseSHA, err)
	}
	templateChanged := false
	providerTestChanged := false
	for _, path := range strings.Split(strings.TrimSpace(string(output)), "\n") {
		path = filepath.ToSlash(strings.TrimSpace(path))
		if strings.HasPrefix(path, "resources/compose/") {
			templateChanged = true
		}
		if strings.HasPrefix(path, "pkg/") && strings.HasSuffix(path, "_test.go") {
			providerTestChanged = true
		}
	}
	if templateChanged && !providerTestChanged {
		t.Fatalf("resources/compose changed without an accompanying pkg provider test change")
	}
}
