// Command native-lab-probe is an authored release fixture that drives the
// pinned analysis image through the container client.
//
// It exists because a debugger session does not fit a fixture's two-second,
// one-mebibyte envelope, and because pinning an entry-point script would pin a
// shim rather than the tool. The invariant here is the image: the deployment
// passes its digest as a fixed argument, the container client refuses to pull,
// and the probe re-checks that the running image is the one it was given.
//
// It deliberately does not call r1fixture.HardenSelf. That function blocks
// process creation and file writes, which is exactly what starting a container
// needs; the isolation this probe relies on is the container's own — no network,
// read-only root, unprivileged user — not the fixture sandbox. The fixture layer
// still pins the probe binary by digest and hands it its input on stdin.
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

type request struct {
	// Image is the digest-pinned reference the deployment approved, for example
	// "artex-native-lab:bookworm-patched-review". The probe refuses anything
	// that is not already present locally, so a run cannot pull by accident.
	Image string `json:"image"`
	// Digest is the local image ID the deployment recorded. The probe checks the
	// running image against it before executing anything.
	Digest string `json:"digest"`
	// Entrypoint and Args are the fixed tool invocation inside the image.
	Entrypoint string   `json:"entrypoint"`
	Args       []string `json:"args"`
	// DockerPath is the absolute container client. It is never resolved through
	// PATH, which the fixture environment does not provide.
	DockerPath string `json:"docker_path"`
}

type response struct {
	ImageDigest string `json:"image_digest"`
	Matched     bool   `json:"matched"`
	ExitCode    int    `json:"exit_code"`
	Stdout      string `json:"stdout"`
	Stderr      string `json:"stderr"`
	Error       string `json:"error,omitempty"`
}

func main() {
	raw, err := os.ReadFile("/dev/stdin")
	if err != nil {
		emit(response{ExitCode: -1, Error: "read stdin: " + err.Error()})
		return
	}
	var req request
	if err := json.Unmarshal(raw, &req); err != nil {
		emit(response{ExitCode: -1, Error: "decode request: " + err.Error()})
		return
	}
	if msg := validate(req); msg != "" {
		emit(response{ExitCode: -1, Error: msg})
		return
	}

	// Inspect first: the container is only started once the local image is
	// confirmed to be the one the deployment recorded.
	inspect := exec.Command(req.DockerPath, "image", "inspect", "--format", "{{.Id}}", req.Image)
	inspect.Env = []string{"LANG=C", "LC_ALL=C"}
	out, err := inspect.Output()
	if err != nil {
		emit(response{ExitCode: -1, Error: "inspect image: " + errString(err)})
		return
	}
	got := strings.TrimSpace(string(out))
	resp := response{ImageDigest: got, Matched: matches(got, req.Digest)}
	if !resp.Matched {
		resp.ExitCode = -1
		resp.Error = "the local image is not the approved one"
		emit(resp)
		return
	}

	args := []string{
		"run", "--pull=never", "--rm",
		"--network=none", "--read-only",
		"--user", "65534:65534",
		"--entrypoint", req.Entrypoint,
		"--tmpfs", "/tmp:rw,noexec,nosuid,size=32m",
		req.Image,
	}
	args = append(args, req.Args...)
	run := exec.Command(req.DockerPath, args...)
	run.Env = []string{"LANG=C", "LC_ALL=C"}
	var stdout, stderr strings.Builder
	run.Stdout, run.Stderr = &stdout, &stderr
	runErr := run.Run()
	resp.Stdout = clip(stdout.String(), 1<<20)
	resp.Stderr = clip(stderr.String(), 1<<16)
	if runErr == nil {
		resp.ExitCode = 0
	} else if exit, ok := runErr.(*exec.ExitError); ok {
		resp.ExitCode = exit.ExitCode()
	} else {
		resp.ExitCode = -1
		resp.Error = errString(runErr)
	}
	emit(resp)
}

func validate(req request) string {
	switch {
	case req.Image == "":
		return "image is required"
	case req.Digest == "":
		return "digest is required"
	case req.Entrypoint == "" || !strings.HasPrefix(req.Entrypoint, "/"):
		return "entrypoint must be an absolute path inside the image"
	case req.DockerPath == "" || !strings.HasPrefix(req.DockerPath, "/"):
		return "docker_path must be absolute"
	}
	for _, arg := range req.Args {
		if len(arg) > 128 || strings.ContainsRune(arg, 0) {
			return "an argument is unusable"
		}
	}
	return ""
}

// matches accepts the bare or the algorithm-prefixed form, because the image
// listing prints one and the registry stores the other.
func matches(got, want string) bool {
	normalise := func(v string) string {
		v = strings.TrimSpace(v)
		v = strings.TrimPrefix(v, "sha256:")
		return strings.ToLower(v)
	}
	return normalise(got) == normalise(want)
}

func clip(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max]
}

func errString(err error) string {
	if err == nil {
		return ""
	}
	var exit *exec.ExitError
	if ok := asExit(err, &exit); ok {
		return strings.TrimSpace(string(exit.Stderr))
	}
	return err.Error()
}

func asExit(err error, target **exec.ExitError) bool {
	if e, ok := err.(*exec.ExitError); ok {
		*target = e
		return true
	}
	return false
}

func emit(resp response) {
	enc := json.NewEncoder(os.Stdout)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(resp); err != nil {
		fmt.Fprintln(os.Stderr, "encode response:", err)
		os.Exit(1)
	}
}
