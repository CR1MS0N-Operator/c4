// Package c4lib contains core library types and version metadata for the C4 CLI.
package c4lib

import "runtime/debug"

// Version is the C4 CLI version. Release builds inject it via
// -ldflags "-X github.com/CR1MS0N-Operator/c4/pkg/c4lib.Version=vX.Y.Z".
var Version = "dev"

// ResolveVersion returns the injected Version when set, falling back to Go
// module build info (e.g. `go install ...@vX.Y.Z`) and finally "dev".
func ResolveVersion() string {
	if Version != "" && Version != "dev" {
		return Version
	}
	if info, ok := debug.ReadBuildInfo(); ok && info != nil {
		if v := info.Main.Version; v != "" && v != "(devel)" {
			return v
		}
	}
	if Version == "" {
		return "dev"
	}
	return Version
}
