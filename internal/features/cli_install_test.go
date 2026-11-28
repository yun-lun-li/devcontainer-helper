package features_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestNativeCLIInstallers(t *testing.T) {
	for _, feature := range []string{"claude-cli", "agy"} {
		for _, manager := range []string{"apk", "apt-get", "dnf", "yum", "unsupported", "failure", "download-failure"} {
			t.Run(feature+"/"+manager, func(t *testing.T) {
				testNativeCLIInstaller(t, feature, manager)
			})
		}
	}
}

func testNativeCLIInstaller(t *testing.T, feature, manager string) {
	t.Helper()
	dir := prepareNativeCLIInstaller(t, feature, manager)
	cmd := exec.Command("/bin/sh", filepath.Join(dir, "install.sh"))
	cmd.Dir = dir
	output, err := cmd.CombinedOutput()
	if manager == "unsupported" || manager == "failure" || manager == "download-failure" {
		if err == nil {
			t.Fatalf("expected installer failure: %s", output)
		}
		return
	}
	if err != nil {
		t.Fatalf("installer failed: %v\n%s", err, output)
	}
	name := "agy"
	if feature == "claude-cli" {
		name = "claude"
	}
	if _, err := os.Stat(filepath.Join(dir, "local", "bin", name)); err != nil {
		t.Fatal(err)
	}
	args, err := os.ReadFile(filepath.Join(dir, "args"))
	if err != nil {
		t.Fatal(err)
	}
	want := "--dir\n" + filepath.Join(dir, "local", "bin") + "\n"
	if feature == "claude-cli" {
		want = "stable\n"
	}
	if string(args) != want {
		t.Fatalf("installer arguments = %q, want %q", args, want)
	}
}

func prepareNativeCLIInstaller(t *testing.T, feature, manager string) string {
	t.Helper()
	dir := t.TempDir()
	bin := filepath.Join(dir, "bin")
	if err := os.MkdirAll(filepath.Join(dir, "local", "bin"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(bin, 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"sh", "bash", "install", "mktemp", "rm", "mkdir", "chmod", "dirname", "ln", "readlink"} {
		path, err := exec.LookPath(name)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(path, filepath.Join(bin, name)); err != nil {
			t.Fatal(err)
		}
	}
	prepareNativePackageManager(t, bin, manager)
	writeInstallerFile(t, filepath.Join(bin, "curl"), []byte(fakeNativeDownload))
	data, err := os.ReadFile(filepath.Join("assets", feature, "install.sh"))
	if err != nil {
		t.Fatal(err)
	}
	data = []byte(strings.ReplaceAll(string(data), "/usr/local", filepath.Join(dir, "local")))
	writeInstallerFile(t, filepath.Join(dir, "install.sh"), data)
	configure, err := os.ReadFile(filepath.Join("assets", feature, "configure.sh"))
	if err != nil {
		t.Fatal(err)
	}
	writeInstallerFile(t, filepath.Join(dir, "configure.sh"), configure)
	t.Setenv("PATH", bin)
	t.Setenv("_REMOTE_USER_HOME", filepath.Join(dir, "container-home"))
	t.Setenv("VERSION", "stable")
	t.Setenv("DCH_TEST_ARGS", filepath.Join(dir, "args"))
	t.Setenv("DCH_TEST_MANAGER", manager)
	return dir
}

func prepareNativePackageManager(t *testing.T, bin, manager string) {
	t.Helper()
	if manager == "unsupported" {
		return
	}
	script := "#!/bin/sh\nexit 0\n"
	if manager == "failure" {
		manager, script = "apk", "#!/bin/sh\nexit 7\n"
	}
	if manager == "download-failure" {
		manager = "apk"
	}
	writeInstallerFile(t, filepath.Join(bin, manager), []byte(script))
}

const fakeNativeDownload = `#!/bin/sh
[ "$DCH_TEST_MANAGER" != download-failure ] || exit 7
while [ "$1" != -o ]; do shift; done
shift
printf '%s\n' '#!/bin/sh' \
'printf "%s\n" "$@" > "$DCH_TEST_ARGS"' \
'if [ "$1" = --dir ]; then dest="$2/agy"; else dest="$HOME/.local/bin/claude"; fi' \
'mkdir -p "$(dirname "$dest")"' \
'printf "#!/bin/sh\nexit 0\n" > "$dest"' \
'chmod +x "$dest"' > "$1"
`

func TestCodexCLIInstaller(t *testing.T) {
	for _, manager := range []string{"apk", "apt-get", "dnf", "yum", "existing", "missing-procps", "unsupported", "failure", "download-failure"} {
		t.Run(manager, func(t *testing.T) {
			testCodexCLIInstaller(t, manager)
		})
	}
}

func testCodexCLIInstaller(t *testing.T, manager string) {
	t.Helper()
	dir := prepareCodexCLIInstaller(t, manager)
	cmd := exec.Command("/bin/sh", filepath.Join(dir, "install.sh"))
	cmd.Dir = dir
	output, err := cmd.CombinedOutput()
	if manager == "unsupported" || manager == "failure" || manager == "download-failure" {
		if err == nil {
			t.Fatalf("expected installer failure: %s", output)
		}
		return
	}
	if err != nil {
		t.Fatalf("installer failed: %v\n%s", err, output)
	}
	if _, err := os.Stat(filepath.Join(dir, "local", "bin", "codex")); err != nil {
		t.Fatal(err)
	}
	gotEnv, err := os.ReadFile(filepath.Join(dir, "codex-env"))
	if err != nil {
		t.Fatal(err)
	}
	wantEnv := strings.Join([]string{
		"CODEX_HOME=" + filepath.Join(dir, "local", "share", "codex"),
		"CODEX_INSTALL_DIR=" + filepath.Join(dir, "local", "bin"),
		"CODEX_NON_INTERACTIVE=1",
		"CODEX_RELEASE=rust-v0.1.0",
	}, "\n") + "\n"
	if string(gotEnv) != wantEnv {
		t.Fatalf("installer env = %q, want %q", gotEnv, wantEnv)
	}
	pkgPath := filepath.Join(dir, "pkg-args")
	if manager == "existing" {
		if _, err := os.Stat(pkgPath); !os.IsNotExist(err) {
			t.Fatalf("ran package manager when dependencies already existed: %v", err)
		}
		return
	}
	pkgs, err := os.ReadFile(pkgPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(pkgs), "\nprocps\n") && !strings.Contains(string(pkgs), "\nprocps-ng\n") {
		t.Fatalf("missing procps package in %q", pkgs)
	}
	if strings.Contains(string(pkgs), "bubblewrap") {
		t.Fatalf("unexpected bubblewrap package in %q", pkgs)
	}
}

func prepareCodexCLIInstaller(t *testing.T, manager string) string {
	t.Helper()
	dir := t.TempDir()
	bin := filepath.Join(dir, "bin")
	if err := os.MkdirAll(filepath.Join(dir, "local", "bin"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(bin, 0700); err != nil {
		t.Fatal(err)
	}
	tools := []string{"sh", "mktemp", "rm", "mkdir", "chmod", "ln", "readlink", "id"}
	if manager == "existing" || manager == "missing-procps" {
		tools = append(tools, "tar", "gzip")
	}
	for _, name := range tools {
		path, err := exec.LookPath(name)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(path, filepath.Join(bin, name)); err != nil {
			t.Fatal(err)
		}
	}
	if manager == "existing" {
		writeInstallerFile(t, filepath.Join(bin, "ps"), []byte("#!/bin/sh\nexit 0\n"))
	}
	packageManager := manager
	if manager == "missing-procps" {
		packageManager = "apk"
	}
	switch manager {
	case "existing", "unsupported":
	case "failure":
		writeInstallerFile(t, filepath.Join(bin, "apk"), []byte("#!/bin/sh\nexit 7\n"))
	case "download-failure":
		writeInstallerFile(t, filepath.Join(bin, "apk"), []byte("#!/bin/sh\nexit 0\n"))
	default:
		script := "#!/bin/sh\nprintf '%s\n' \"$@\" >> \"$DCH_TEST_PKG_ARGS\"\n"
		writeInstallerFile(t, filepath.Join(bin, packageManager), []byte(script))
	}
	writeInstallerFile(t, filepath.Join(bin, "curl"), []byte(fakeCodexInstallerDownload))
	data, err := os.ReadFile(filepath.Join("assets", "codex-cli", "install.sh"))
	if err != nil {
		t.Fatal(err)
	}
	data = []byte(strings.ReplaceAll(string(data), "/usr/local", filepath.Join(dir, "local")))
	writeInstallerFile(t, filepath.Join(dir, "install.sh"), data)
	configure, err := os.ReadFile(filepath.Join("assets", "codex-cli", "configure.sh"))
	if err != nil {
		t.Fatal(err)
	}
	writeInstallerFile(t, filepath.Join(dir, "configure.sh"), configure)
	t.Setenv("PATH", bin)
	t.Setenv("_REMOTE_USER_HOME", filepath.Join(dir, "container-home"))
	t.Setenv("CODEXVERSION", "rust-v0.1.0")
	t.Setenv("DCH_TEST_CODEX_ENV", filepath.Join(dir, "codex-env"))
	t.Setenv("DCH_TEST_PKG_ARGS", filepath.Join(dir, "pkg-args"))
	t.Setenv("DCH_TEST_MANAGER", manager)
	return dir
}

const fakeCodexInstallerDownload = `#!/bin/sh
[ "$DCH_TEST_MANAGER" != download-failure ] || exit 7
while [ "$1" != -o ]; do shift; done
shift
printf '%s\n' \
'#!/bin/sh' \
'set -eu' \
'printf "CODEX_HOME=%s\nCODEX_INSTALL_DIR=%s\nCODEX_NON_INTERACTIVE=%s\nCODEX_RELEASE=%s\n" "$CODEX_HOME" "$CODEX_INSTALL_DIR" "$CODEX_NON_INTERACTIVE" "$CODEX_RELEASE" > "$DCH_TEST_CODEX_ENV"' \
'mkdir -p "$CODEX_HOME/packages/standalone/current/bin" "$CODEX_INSTALL_DIR"' \
'printf "#!/bin/sh\necho codex-cli 0.0.0-test\n" > "$CODEX_HOME/packages/standalone/current/bin/codex"' \
'chmod +x "$CODEX_HOME/packages/standalone/current/bin/codex"' \
'ln -sf "$CODEX_HOME/packages/standalone/current/bin/codex" "$CODEX_INSTALL_DIR/codex"' > "$1"
`
