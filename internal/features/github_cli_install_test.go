package features_test

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestGitHubFeatureDoesNotRequireAPTFeature(t *testing.T) {
	data := readGitHubFeatureFile(t, "devcontainer-feature.json")
	var metadata struct {
		DependsOn map[string]json.RawMessage `json:"dependsOn"`
	}
	if err := json.Unmarshal(data, &metadata); err != nil {
		t.Fatal(err)
	}
	if _, exists := metadata.DependsOn["ghcr.io/devcontainers/features/github-cli:1"]; exists {
		t.Fatal("Alpine builds run the APT-only dependency before the local installer")
	}
}

func TestGitHubFeatureInstallsCLI(t *testing.T) {
	for _, manager := range []string{"apk", "apt-get", "dnf", "yum", "existing", "unsupported", "failure"} {
		t.Run(manager, func(t *testing.T) {
			dir := prepareGitHubInstaller(t, manager)
			cmd := exec.Command("/bin/sh", filepath.Join(dir, "install.sh"))
			cmd.Dir = dir
			output, err := cmd.CombinedOutput()
			if manager == "unsupported" || manager == "failure" {
				if err == nil {
					t.Fatal("expected installation to fail")
				}
				return
			}
			if err != nil {
				t.Fatalf("installer: %v\n%s", err, output)
			}
			if _, err := os.Stat(filepath.Join(dir, "local", "lib", "dch-github-auth", "gh-real")); err != nil {
				t.Fatalf("missing real GitHub CLI: %v", err)
			}
		})
	}
}

func prepareGitHubInstaller(t *testing.T, manager string) string {
	t.Helper()
	dir := t.TempDir()
	bin := filepath.Join(dir, "bin")
	if err := os.Mkdir(bin, 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"install", "ln", "readlink"} {
		path, err := exec.LookPath(name)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(path, filepath.Join(bin, name)); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"git", "curl"} {
		writeInstallerFile(t, filepath.Join(bin, name), []byte("#!/bin/sh\nexit 0\n"))
	}
	prepareGitHubPackageManager(t, bin, manager)
	for _, name := range []string{"install.sh", "gh-wrapper.sh", "credential-helper.sh"} {
		data := readGitHubFeatureFile(t, name)
		data = []byte(strings.ReplaceAll(string(data), "/usr/local", filepath.Join(dir, "local")))
		writeInstallerFile(t, filepath.Join(dir, name), data)
	}
	t.Setenv("PATH", bin)
	t.Setenv("DCH_TEST_BIN", bin)
	return dir
}

func prepareGitHubPackageManager(t *testing.T, bin, manager string) {
	t.Helper()
	if manager == "unsupported" {
		return
	}
	if manager == "existing" {
		writeInstallerFile(t, filepath.Join(bin, "gh"), []byte("#!/bin/sh\nexit 0\n"))
		return
	}
	script := "#!/bin/sh\nfor arg do\nif [ \"$arg\" = gh ] || [ \"$arg\" = github-cli ]; then\nprintf '#!/bin/sh\\nexit 0\\n' > \"$DCH_TEST_BIN/gh\"\nfi\ndone\n"
	if manager == "failure" {
		manager = "apk"
		script = "#!/bin/sh\nexit 7\n"
	}
	writeInstallerFile(t, filepath.Join(bin, manager), []byte(script))
}

func readGitHubFeatureFile(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", ".devcontainer", "features", "github-cli", name))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func writeInstallerFile(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.WriteFile(path, data, 0700); err != nil {
		t.Fatal(err)
	}
}
