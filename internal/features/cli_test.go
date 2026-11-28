package features

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCLIFeaturesEnableAndDisablePerProject(t *testing.T) {
	for _, cli := range SupportedCLIs() {
		t.Run(cli.ID, func(t *testing.T) {
			project := newMenuProject(t, `{"name":"base"}`)
			other := newMenuProject(t, `{}`)
			if err := cli.SetEnabled(project, true); err != nil {
				t.Fatal(err)
			}
			assertCLIEnabled(t, cli, project, true)
			assertCLIEnabled(t, cli, other, false)
			assertBundledCLIAssets(t, cli, project)
			if err := cli.SetEnabled(project, false); err != nil {
				t.Fatal(err)
			}
			assertCLIEnabled(t, cli, project, false)
			assertBundledCLIAssets(t, cli, project)
		})
	}
}

func assertCLIEnabled(t *testing.T, cli CLI, project string, want bool) {
	t.Helper()
	enabled, err := cli.Enabled(project)
	if err != nil {
		t.Fatal(err)
	}
	if enabled != want {
		t.Fatalf("%s enabled = %v, want %v", cli.ID, enabled, want)
	}
}

func assertBundledCLIAssets(t *testing.T, cli CLI, project string) {
	t.Helper()
	for _, name := range []string{"devcontainer-feature.json", "install.sh", "initialize.sh", "configure.sh"} {
		source, err := os.ReadFile(filepath.Join("assets", cli.ID, name))
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(project, ".devcontainer", ".dch", "features", cli.ID, name)
		copied, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(copied, source) {
			t.Fatalf("bundled %s differs from source", path)
		}
	}
}

func TestCLIFeaturesPreserveOtherSettingsAndOptions(t *testing.T) {
	project := newMenuProject(t, `{}`)
	path := filepath.Join(project, ".devcontainer", "devcontainer.local.json")
	initial := `{ // keep comment
"features":{"other":{},"./.dch/features/codex-cli":{"codexVersion":"rust-v0.1.0"}},"remoteUser":"developer"}`
	if err := os.WriteFile(path, []byte(initial), 0600); err != nil {
		t.Fatal(err)
	}
	claude := SupportedCLIs()[0]
	if err := claude.SetEnabled(project, true); err != nil {
		t.Fatal(err)
	}
	if err := claude.SetEnabled(project, false); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, retained := range []string{"// keep comment", `"other": {}`, `"codexVersion": "rust-v0.1.0"`, `"remoteUser": "developer"`} {
		if !strings.Contains(string(data), retained) {
			t.Fatalf("lost %q: %s", retained, data)
		}
	}
}

func TestCLIFeaturesProtectBaseAndManualConfiguration(t *testing.T) {
	for _, cli := range SupportedCLIs() {
		for _, key := range []string{cli.key(), "./features/" + cli.ID} {
			project := newMenuProject(t, `{"features":{"`+key+`":{}}}`)
			for _, enabled := range []bool{true, false} {
				if err := cli.SetEnabled(project, enabled); err == nil {
					t.Fatalf("modified base or manual Feature %s", key)
				}
			}
			if _, err := os.Stat(filepath.Join(project, ".devcontainer", "devcontainer.local.json")); !os.IsNotExist(err) {
				t.Fatalf("unexpected local config: %v", err)
			}
		}
	}
}

func TestCLIFeaturesRejectInvalidConfigurationAndIDs(t *testing.T) {
	project := newMenuProject(t, `{}`)
	path := filepath.Join(project, ".devcontainer", "devcontainer.local.json")
	if err := os.WriteFile(path, []byte(`{"features":`), 0600); err != nil {
		t.Fatal(err)
	}
	for _, cli := range append(SupportedCLIs(), CLI{ID: "../unknown"}) {
		if err := cli.SetEnabled(project, true); err == nil {
			t.Fatalf("accepted invalid settings for %s", cli.ID)
		}
	}
}

func TestRefreshCLIAssetsPreservesOptionsAndManualFeatures(t *testing.T) {
	base := `{"features":{"./.dch/features/codex-cli":{"codexVersion":"rust-v0.1.0"},"./features/claude-cli":{}}}`
	project := newMenuProject(t, base)
	if err := RefreshCLIAssets(project); err != nil {
		t.Fatal(err)
	}
	assertBundledCLIAssets(t, SupportedCLIs()[1], project)
	for _, id := range []string{"claude-cli", "agy"} {
		if _, err := os.Stat(filepath.Join(project, ".devcontainer", ".dch", "features", id)); !os.IsNotExist(err) {
			t.Fatalf("copied disabled or manual Feature %s: %v", id, err)
		}
	}
	data, err := os.ReadFile(filepath.Join(project, ".devcontainer", "devcontainer.json"))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != base {
		t.Fatalf("refresh changed configuration: %s", data)
	}
}
