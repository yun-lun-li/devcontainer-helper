package console

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestDevcontainerRetainsFullLogs(t *testing.T) {
	for _, outcome := range []string{"success", "command-failure", "initialization-failure", "build-failure"} {
		t.Run(outcome, func(t *testing.T) { testDevcontainerRetainsFullLog(t, outcome) })
	}
}

func testDevcontainerRetainsFullLog(t *testing.T, outcome string) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("TMPDIR", dir)
	screen := filepath.Join(dir, "screen")
	file, err := os.Create(screen)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	original := os.Stdout
	os.Stdout = file
	defer func() { os.Stdout = original }()
	before := func(output io.Writer) error {
		fmt.Fprint(output, "initialize diagnostic\n")
		if outcome == "initialization-failure" {
			return fmt.Errorf("initialize failed")
		}
		return nil
	}
	script := "printf '#1 0.1 hidden stdout\\n'; printf '\\033[31mraw stderr\\033[0m\\r\\n' >&2"
	if outcome == "command-failure" || outcome == "build-failure" {
		script += "; exit 7"
	}
	title := "devcontainer up"
	if outcome == "build-failure" {
		title = "devcontainer build"
	}
	err = runDevcontainerWithLogs(exec.Command("sh", "-c", script), title, "$ devcontainer up\n", nil, before)
	if (err != nil) != (outcome != "success") {
		t.Fatalf("unexpected error: %v", err)
	}
	if outcome == "success" || outcome == "build-failure" {
		requireNoRetainedLog(t, dir, screen)
		return
	}
	path := retainedLogPath(t, dir)
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	requireLogContains(t, string(raw), []string{"$ devcontainer up", "initialize diagnostic"})
	if outcome == "initialization-failure" {
		requireLogContains(t, string(raw), []string{"initialize failed"})
		requireLogOmits(t, string(raw), []string{"hidden stdout"})
	} else {
		requireLogContains(t, string(raw), []string{"#1 0.1 hidden stdout\n", "\x1b[31mraw stderr\x1b[0m\r\n"})
	}
	output, err := os.ReadFile(screen)
	if err != nil {
		t.Fatal(err)
	}
	requireLogContains(t, string(output), []string{"Full log: " + path})
}

func requireNoRetainedLog(t *testing.T, dir, screen string) {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join(dir, "dch-devcontainer-*.log"))
	if err != nil || len(paths) != 0 {
		t.Fatalf("unexpected logs: %v, %v", paths, err)
	}
	output, err := os.ReadFile(screen)
	if err != nil {
		t.Fatal(err)
	}
	requireLogOmits(t, string(output), []string{"Full log:"})
}

func retainedLogPath(t *testing.T, dir string) string {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join(dir, "dch-devcontainer-*.log"))
	if err != nil || len(paths) != 1 {
		t.Fatalf("expected one retained log, got %v: %v", paths, err)
	}
	info, err := os.Stat(paths[0])
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("log permissions = %o", info.Mode().Perm())
	}
	return paths[0]
}
