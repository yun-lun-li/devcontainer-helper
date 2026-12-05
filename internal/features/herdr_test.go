package features_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"dch/internal/features"
)

func TestHerdrEnableDisableAndRefresh(t *testing.T) {
	project := newHerdrTestProject(t, `{}`)
	enabled, name, err := features.HerdrSettings(project)
	if err != nil || enabled || name != "" {
		t.Fatalf("initial settings = (%v, %q, %v), want (false, \"\", nil)", enabled, name, err)
	}

	if err := features.EnableHerdr(project, "my-devbox", "my-devbox-ctr"); err != nil {
		t.Fatal(err)
	}
	enabled, name, err = features.HerdrSettings(project)
	if err != nil || !enabled || name != "my-devbox" {
		t.Fatalf("enabled settings = (%v, %q, %v), want (true, \"my-devbox\", nil)", enabled, name, err)
	}
	localConfig, err := os.ReadFile(filepath.Join(project, ".devcontainer", "devcontainer.local.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(localConfig), `"--name"`) || !strings.Contains(string(localConfig), `"my-devbox-ctr"`) {
		t.Fatalf("expected --name in devcontainer.local.json, got:\n%s", localConfig)
	}

	installScript := filepath.Join(project, ".devcontainer", ".dch", "features", "herdr", "install.sh")
	data, err := os.ReadFile(installScript)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "HC_INSTALL_DIR=/usr/local/bin") {
		t.Fatalf("unexpected install.sh content: %s", data)
	}

	if err := os.WriteFile(installScript, []byte("# stale"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := features.RefreshHerdrAssets(project); err != nil {
		t.Fatal(err)
	}
	refreshed, err := os.ReadFile(installScript)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(refreshed), "HC_INSTALL_DIR=/usr/local/bin") {
		t.Fatalf("RefreshHerdrAssets did not restore install.sh: %s", refreshed)
	}

	if err := features.DisableHerdr(project); err != nil {
		t.Fatal(err)
	}
	enabled, _, err = features.HerdrSettings(project)
	if err != nil || enabled {
		t.Fatalf("after disable = (%v, %v), want (false, nil)", enabled, err)
	}
	if _, err := os.Stat(installScript); err != nil {
		t.Fatalf("disabling should retain assets: %v", err)
	}
}

func TestHerdrRejectsManualFeatureConflict(t *testing.T) {
	project := newHerdrTestProject(t, `{"features": {"./features/herdr": {}}}`)
	if _, _, err := features.HerdrSettings(project); err == nil {
		t.Fatal("expected manual Feature conflict error")
	}
}

func TestValidateHerdrMachineName(t *testing.T) {
	for _, valid := range []string{"demo", "my-project-1a2b", "app_1.dev"} {
		if err := features.ValidateHerdrMachineName(valid); err != nil {
			t.Errorf("ValidateHerdrMachineName(%q) unexpected error: %v", valid, err)
		}
	}
	for _, invalid := range []string{"", "-leading", "has space", "a/b", "bad;cmd"} {
		if err := features.ValidateHerdrMachineName(invalid); err == nil {
			t.Errorf("ValidateHerdrMachineName(%q) = nil, want error", invalid)
		}
	}
}

func TestHerdrViaCommand(t *testing.T) {
	if got := features.HerdrViaCommand("demo-1234", "vscode", "/workspaces/demo"); got != "docker exec -i -u vscode -w /workspaces/demo demo-1234 sh -c" {
		t.Fatalf("with user and workdir = %q", got)
	}
	if got := features.HerdrViaCommand("demo-1234", "", "/workspaces/demo"); got != "docker exec -i -w /workspaces/demo demo-1234 sh -c" {
		t.Fatalf("without user = %q", got)
	}
	if got := features.HerdrViaCommand("demo-1234", "", ""); got != "docker exec -i demo-1234 sh -c" {
		t.Fatalf("without user and workdir = %q", got)
	}
}

func TestEnsureHerdrMachineRegistersSkipsAndReplaces(t *testing.T) {
	binDir := t.TempDir()
	logFile := filepath.Join(binDir, "herdr.log")
	listFile := filepath.Join(binDir, "machines.json")
	writeFakeHerdrBinary(t, binDir, logFile, listFile)
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	// 1. Empty list -> adds machine.
	if err := os.WriteFile(listFile, []byte(`[]`), 0o600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := features.EnsureHerdrMachine(context.Background(), "demo-box", "demo-1234", "apie", "/workspaces/demo", &out); err != nil {
		t.Fatal(err)
	}
	gotLog := readFileString(t, logFile)
	wantAdd := "machine add --name demo-box --install --via docker exec -i -u apie -w /workspaces/demo demo-1234 sh -c"
	if !strings.Contains(gotLog, wantAdd) {
		t.Fatalf("log = %q, want %q", gotLog, wantAdd)
	}
	if got := out.String(); got != "Herdr machine demo-box registered\n" {
		t.Fatalf("output = %q, want %q", got, "Herdr machine demo-box registered\n")
	}

	// 2. Existing machine with same via (real hc MachineListResult JSON) -> skips.
	if err := os.WriteFile(logFile, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(listFile, []byte(`{"machines":[{"name":"demo-box","target":"docker exec -i -u apie -w /workspaces/demo demo-1234 sh -c","via":true}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := features.EnsureHerdrMachine(context.Background(), "demo-box", "demo-1234", "apie", "/workspaces/demo", &out); err != nil {
		t.Fatal(err)
	}
	gotLog = readFileString(t, logFile)
	if strings.Contains(gotLog, "machine add") || strings.Contains(gotLog, "machine rm") {
		t.Fatalf("expected skip, got log: %q", gotLog)
	}
	if !strings.Contains(out.String(), "already registered") {
		t.Fatalf("output = %q", out.String())
	}

	// 3. Existing machine with different target -> removes and re-adds.
	if err := os.WriteFile(logFile, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(listFile, []byte(`{"machines":[{"name":"demo-box","target":"docker exec -i -u root old-box sh -c","via":true}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := features.EnsureHerdrMachine(context.Background(), "demo-box", "demo-1234", "", "/workspaces/demo", nil); err != nil {
		t.Fatal(err)
	}
	gotLog = readFileString(t, logFile)
	if !strings.Contains(gotLog, "machine rm demo-box") || !strings.Contains(gotLog, "machine add --name demo-box --install --via docker exec -i -w /workspaces/demo demo-1234 sh -c") {
		t.Fatalf("expected replace, got log: %q", gotLog)
	}
}

func TestRemoveHerdrMachine(t *testing.T) {
	origPath := os.Getenv("PATH")
	// Missing binary on host is a no-op.
	t.Setenv("PATH", t.TempDir())
	if err := features.RemoveHerdrMachine(context.Background(), "demo-box"); err != nil {
		t.Fatalf("missing binary should be no-op, got %v", err)
	}
	if _, err := features.FindHerdrBinary(); !errors.Is(err, features.ErrHerdrNotInstalled) {
		t.Fatalf("FindHerdrBinary() = %v, want ErrHerdrNotInstalled", err)
	}

	binDir := t.TempDir()
	logFile := filepath.Join(binDir, "herdr.log")
	listFile := filepath.Join(binDir, "machines.json")
	writeFakeHerdrBinary(t, binDir, logFile, listFile)
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+origPath)

	if err := os.WriteFile(listFile, []byte(`[{"name":"demo-box"}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := features.RemoveHerdrMachine(context.Background(), "demo-box"); err != nil {
		t.Fatal(err)
	}
	if got := readFileString(t, logFile); !strings.Contains(got, "machine rm demo-box") {
		t.Fatalf("expected machine rm, got %q", got)
	}

	// Removing a machine not in the list is a no-op.
	if err := os.WriteFile(logFile, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := features.RemoveHerdrMachine(context.Background(), "other-box"); err != nil {
		t.Fatal(err)
	}
	if got := readFileString(t, logFile); strings.Contains(got, "machine rm") {
		t.Fatalf("unexpected machine rm: %q", got)
	}
}

func newHerdrTestProject(t *testing.T, devcontainerJSON string) string {
	t.Helper()
	project := t.TempDir()
	dir := filepath.Join(project, ".devcontainer")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "devcontainer.json"), []byte(devcontainerJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	return project
}

func writeFakeHerdrBinary(t *testing.T, dir, logFile, listFile string) {
	t.Helper()
	script := "#!/bin/sh\n" +
		"printf '%s\\n' \"$*\" >> \"" + logFile + "\"\n" +
		"if [ \"$1\" = \"machine\" ] && [ \"$2\" = \"ls\" ]; then\n" +
		"  cat \"" + listFile + "\"\n" +
		"  exit 0\n" +
		"fi\n" +
		"exit 0\n"
	if err := os.WriteFile(filepath.Join(dir, "herdr-core"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
}

func readFileString(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
