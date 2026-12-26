package platform

import "runtime/debug"

// Version identifies the binary. The public HTTP major version changes independently.
const Version = "0.4.1-core-a"
const APIVersion = "v1"
const BaseSchemaVersion = 18

// Build-time overrides (optional via -ldflags "-X github.com/cyy081021/AEGIS/internal/platform.BuildCommit=...")
var (
	BuildCommit = ""
	BuildTime   = ""
	BuildDirty  = ""
)

// BuildInfo exposes verifiable source/build/schema provenance without breaking
// the legacy `aegis version` single-line output.
type BuildInfo struct {
	Version       string `json:"version"`
	APIVersion    string `json:"api_version"`
	SchemaVersion int    `json:"schema_version"`
	GitSHA        string `json:"git_sha"`
	Dirty         bool   `json:"dirty"`
	BuildTime     string `json:"build_time,omitempty"`
	GoVersion     string `json:"go_version,omitempty"`
}

// CurrentBuildInfo resolves commit SHA, dirty state, and Go version from ldflags
// or Go's embedded VCS build settings.
func CurrentBuildInfo() BuildInfo {
	info := BuildInfo{
		Version:       Version,
		APIVersion:    APIVersion,
		SchemaVersion: BaseSchemaVersion,
		GitSHA:        BuildCommit,
		BuildTime:     BuildTime,
	}
	if BuildDirty == "true" || BuildDirty == "1" {
		info.Dirty = true
	}
	if bi, ok := debug.ReadBuildInfo(); ok {
		info.GoVersion = bi.GoVersion
		for _, s := range bi.Settings {
			switch s.Key {
			case "vcs.revision":
				if info.GitSHA == "" {
					info.GitSHA = s.Value
				}
			case "vcs.time":
				if info.BuildTime == "" {
					info.BuildTime = s.Value
				}
			case "vcs.modified":
				if BuildDirty == "" && s.Value == "true" {
					info.Dirty = true
				}
			}
		}
	}
	if info.GitSHA == "" {
		info.GitSHA = "unknown"
	}
	return info
}
