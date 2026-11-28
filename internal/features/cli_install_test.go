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
