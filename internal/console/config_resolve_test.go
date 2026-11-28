package console

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestProjectPreviewIncludesFeatureConfiguration(t *testing.T) {
	project := installFeatureProject(t, "exit 99")
	localPath := filepath.Join(project.Path, ".devcontainer", "devcontainer.local.json")
	local := `{"remoteEnv":{"LOCAL":"yes"},"features":{"./.dch/features/codex-cli":{}}}`
	writeMergeFixture(t, localPath, local)
	response := `{"mergedConfiguration":{"mounts":[{"source":"/host/.codex","target":"/mnt/dch/user-state/.codex","type":"bind"}],"containerEnv":{"FEATURE":"enabled"},"remoteEnv":{"LOCAL":"yes"},"initializeCommand":"echo user hook","configFilePath":{"path":"temporary"}}}`
	installPreviewCLI(t, response, "0")

	preview := captureProjectPreview(t, project)
	config := decodeConfig(t, []byte(strings.SplitN(preview, "\n\nKeep .devcontainer", 2)[0]))
	if !reflect.DeepEqual(config["containerEnv"], map[string]any{"FEATURE": "enabled"}) {
		t.Fatalf("Feature environment missing: %#v", config)
	}
	wantMounts := []any{map[string]any{"source": "/host/.codex", "target": "/mnt/dch/user-state/.codex", "type": "bind"}}
	if !reflect.DeepEqual(config["mounts"], wantMounts) {
		t.Fatalf("Feature mounts = %#v", config["mounts"])
	}
	if _, exists := config["configFilePath"]; exists {
		t.Fatal("preview includes temporary configFilePath")
	}
	assertPreviewInput(t, project)
	if got := string(mustReadFile(t, localPath)); got != local {
		t.Fatalf("local config changed: %s", got)
	}
	if _, err := os.Stat(os.Getenv("DCH_TEST_SEQUENCE")); !os.IsNotExist(err) {
		t.Fatal("preview executed a Feature host hook")
	}
}

func assertPreviewInput(t *testing.T, project Project) {
	t.Helper()
	args := strings.Split(strings.TrimSpace(readInvocation(t)), "\n")
	if len(args) != 6 || args[0] != "read-configuration" || args[1] != "--workspace-folder" || args[2] != project.Path || args[3] != "--config" || args[5] != "--include-merged-configuration" {
		t.Fatalf("unexpected resolution command: %q", args)
	}
	input := decodeConfig(t, mustReadFile(t, os.Getenv("DCH_CAPTURE_CONFIG")))
	if !reflect.DeepEqual(input["remoteEnv"], map[string]any{"LOCAL": "yes"}) {
		t.Fatalf("local settings missing from CLI input: %#v", input)
	}
	features := input["features"].(map[string]any)
	for _, name := range []string{"features/example", ".dch/features/codex-cli"} {
		path, err := filepath.Rel(filepath.Dir(args[4]), filepath.Join(project.Path, ".devcontainer", name))
		if err != nil {
			t.Fatal(err)
		}
		if _, exists := features[filepath.ToSlash(path)]; !exists {
			t.Fatalf("Feature path not rebased: %#v", features)
		}
	}
	if _, err := os.Stat(filepath.Dir(args[4])); !os.IsNotExist(err) {
		t.Fatal("temporary preview config was not removed")
	}
}

func TestProjectPreviewWithoutFeaturesDoesNotRequireCLI(t *testing.T) {
	project := installFeatureProject(t, "exit 99")
	writeMergeFixture(t, filepath.Join(project.Path, ".devcontainer", "devcontainer.json"), `{"image":"debian:bookworm"}`)
	t.Setenv("PATH", t.TempDir())
	config, err := projectPreviewConfig(project)
	if err != nil {
		t.Fatal(err)
	}
	if decodeConfig(t, config)["image"] != "debian:bookworm" {
		t.Fatalf("unexpected config: %s", config)
	}
}

func TestProjectPreviewReportsResolutionErrors(t *testing.T) {
	for _, tc := range []struct {
		name, response, status, want string
	}{
		{"CLI failure", `{}`, "3", "resolve Feature configuration"},
		{"invalid JSON", `invalid`, "0", "decode resolved Feature configuration"},
		{"missing merged config", `{}`, "0", "did not return mergedConfiguration"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			project := installFeatureProject(t, "exit 99")
			installPreviewCLI(t, tc.response, tc.status)
			_, err := projectPreviewConfig(project)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want %q", err, tc.want)
			}
		})
	}
}

func installPreviewCLI(t *testing.T, response, status string) {
	t.Helper()
	bin := t.TempDir()
	script := `#!/bin/sh
printf '%s\n' "$@" > "$DCH_CAPTURE_ARGS"
while [ $# -gt 0 ]; do
 if [ "$1" = --config ]; then cp "$2" "$DCH_CAPTURE_CONFIG"; fi
 shift
done
cat "$DCH_PREVIEW_RESPONSE"
echo 'resolver diagnostic' >&2
exit "$DCH_PREVIEW_STATUS"
`
	tool := filepath.Join(bin, "devcontainer")
	if err := os.WriteFile(tool, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	responsePath := filepath.Join(bin, "response.json")
	writeMergeFixture(t, responsePath, response)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("DCH_CAPTURE_ARGS", filepath.Join(bin, "args"))
	t.Setenv("DCH_PREVIEW_RESPONSE", responsePath)
	t.Setenv("DCH_PREVIEW_STATUS", status)
}
