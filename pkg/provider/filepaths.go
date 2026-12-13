package provider

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// ResolveFilesystemPath resolves symlinks in the same order as the kernel,
// including path components that do not exist yet. Lexical cleaning is not
// equivalent for a symlink followed by "..", and a dangling symlink is not a
// verified ancestor: either failure is rejected instead of guessing a fallback.
func ResolveFilesystemPath(path string) (string, error) {
	return resolveFilesystemPath(path, false)
}

// ResolveFilesystemPathEntry resolves path in kernel order while preserving
// the final surviving path entry itself. Unlike ResolveFilesystemPath, a
// symlink in that final position is not followed. This lets callers distinguish
// a directory entry such as .c4 from the target that entry points to while
// still resolving every parent component, including link/../ ordering.
func ResolveFilesystemPathEntry(path string) (string, error) {
	return resolveFilesystemPath(path, true)
}

func resolveFilesystemPath(path string, preserveFinalEntry bool) (string, error) {
	if path == "" {
		return "", fmt.Errorf("path must not be empty")
	}
	if !filepath.IsAbs(path) {
		abs, err := makeAbsoluteFilesystemPath(path)
		if err != nil {
			return "", err
		}
		path = abs
	}
	resolved, err := resolveAbsoluteFilesystemPath(path, 0, preserveFinalEntry)
	if err != nil {
		return "", err
	}
	return resolved.path, nil
}

type resolvedFilesystemPath struct {
	path    string
	missing bool
}

func resolveAbsoluteFilesystemPath(path string, linksWalked int, preserveFinalEntry bool) (resolvedFilesystemPath, error) {
	root, components := splitAbsolutePath(path)
	return resolvePathComponents(root, components, linksWalked, preserveFinalEntry)
}

func splitAbsolutePath(path string) (string, []string) {
	volume := filepath.VolumeName(path)
	rest := strings.TrimPrefix(path, volume)
	if filepath.Separator == '\\' {
		rest = strings.ReplaceAll(rest, "/", "\\")
	}
	root := volume
	if strings.HasPrefix(rest, string(filepath.Separator)) {
		root += string(filepath.Separator)
		rest = strings.TrimLeft(rest, string(filepath.Separator))
	}
	var components []string
	for _, component := range strings.Split(rest, string(filepath.Separator)) {
		if component == "" || component == "." {
			continue
		}
		components = append(components, component)
	}
	return root, components
}

// JoinRawPath joins path elements without cleaning away a ".." element.
// Cleaning first is not equivalent on a path such as link/../x when link is a
// symlink: the filesystem follows link before interpreting the parent traversal.
func JoinRawPath(dir, element string) string {
	if dir == "" || strings.HasSuffix(dir, string(filepath.Separator)) {
		return dir + element
	}
	return dir + string(filepath.Separator) + element
}

func resolvePathComponents(current string, components []string, linksWalked int, preserveFinalEntry bool) (resolvedFilesystemPath, error) {
	if linksWalked > 255 {
		return resolvedFilesystemPath{}, fmt.Errorf("too many symlinks resolving path")
	}
	if len(components) == 0 {
		return resolvedFilesystemPath{path: filepath.Clean(current)}, nil
	}

	component := components[0]
	remaining := components[1:]
	if component == ".." {
		if parent := filepath.Dir(current); parent != current {
			current = parent
		}
		return resolvePathComponents(current, remaining, linksWalked, preserveFinalEntry)
	}

	next := JoinRawPath(current, component)
	info, err := os.Lstat(next)
	if err != nil {
		if !os.IsNotExist(err) {
			return resolvedFilesystemPath{}, err
		}
		for _, later := range remaining {
			if later == ".." {
				return resolvedFilesystemPath{}, fmt.Errorf("cannot traverse %q through missing component %q", later, next)
			}
		}
		missing := next
		for _, later := range remaining {
			missing = JoinRawPath(missing, later)
		}
		return resolvedFilesystemPath{path: filepath.Clean(missing), missing: true}, nil
	}

	if info.Mode()&os.ModeSymlink != 0 {
		if preserveFinalEntry && len(remaining) == 0 {
			return resolvedFilesystemPath{path: next}, nil
		}
		target, err := os.Readlink(next)
		if err != nil {
			return resolvedFilesystemPath{}, err
		}
		targetPath := target
		if !filepath.IsAbs(targetPath) {
			targetPath = JoinRawPath(current, targetPath)
		}
		resolvedTarget, err := resolveAbsoluteFilesystemPath(targetPath, linksWalked+1, false)
		if err != nil {
			return resolvedFilesystemPath{}, err
		}
		if resolvedTarget.missing {
			return resolvedFilesystemPath{}, fmt.Errorf("symlink %q points to unavailable path %q", next, target)
		}
		if len(remaining) > 0 {
			info, err := os.Lstat(resolvedTarget.path)
			if err != nil {
				return resolvedFilesystemPath{}, err
			}
			if !info.IsDir() {
				return resolvedFilesystemPath{}, fmt.Errorf("symlink %q points to non-directory %q", next, resolvedTarget.path)
			}
		}
		return resolvePathComponents(resolvedTarget.path, remaining, linksWalked+1, preserveFinalEntry)
	}

	if !info.IsDir() && len(remaining) > 0 {
		return resolvedFilesystemPath{}, fmt.Errorf("path component %q is not a directory", next)
	}
	return resolvePathComponents(next, remaining, linksWalked, preserveFinalEntry)
}
