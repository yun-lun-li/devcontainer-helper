package common

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEditLocalFeaturePreservesSettingsAndComments(t *testing.T) {
	for _, original := range []string{
		`{ /* keep root */ "name":"demo", "features": { /* keep feature */ "other": {}, }, }`,
		`{ /* keep root */ "name":"demo", "features": { "managed": {}, /* keep feature */ "other": {} } }`,
		`{ /* keep root */ "name":"demo", "features": { /* keep feature */ "other": {}, "managed": {}, } }`,
	} {
		enabled, err := editLocalFeature([]byte(original), "managed", map[string]any{"passEntry": "project/token"})
		if err != nil {
			t.Fatal(err)
		}
		disabled, err := editLocalFeature(enabled, "managed", nil)
		if err != nil {
			t.Fatal(err)
		}
		assertLocalFeatureResult(t, disabled)
	}
}

func assertLocalFeatureResult(t *testing.T, data []byte) {
	t.Helper()
	clean, err := jsoncToJSON(data)
	if err != nil {
		t.Fatal(err)
	}
	var config struct {
		Name     string
		Features map[string]any
	}
	if err := json.Unmarshal(clean, &config); err != nil {
		t.Fatalf("%s: %v", data, err)
	}
	if config.Name != "demo" || len(config.Features) != 1 || config.Features["other"] == nil {
		t.Fatalf("unexpected settings: %s", data)
	}
	for _, comment := range []string{"/* keep root */", "/* keep feature */"} {
		if !strings.Contains(string(data), comment) {
			t.Fatalf("lost comment: %s", data)
		}
	}
}

func TestRemoveOnlyFeatureWithTrailingComma(t *testing.T) {
	for _, original := range []string{
		`{"features":{"managed":{},}}`,
		"{\"features\":{\"managed\":{} /* keep, comment */ , // keep line\n}}",
		`{"features":{"managed":{}}}`,
	} {
		data, err := editLocalFeature([]byte(original), "managed", nil)
		if err != nil {
			t.Fatal(err)
		}
		clean, err := jsoncToJSON(data)
		if err != nil || !json.Valid(clean) {
			t.Fatalf("invalid result: %s (%v)", data, err)
		}
		if strings.Contains(string(data), "managed") {
			t.Fatalf("feature remains: %s", data)
		}
	}
}

func TestEditLocalFeatureRejectsInvalidConfiguration(t *testing.T) {
	for _, original := range []string{`{"features":null}`, `{"features":[]}`, `{"features":{},`, `{} {}`} {
		if _, err := editLocalFeature([]byte(original), "managed", map[string]any{}); err == nil {
			t.Fatalf("accepted %s", original)
		}
	}
}

func TestEditLocalFeaturePrettyFormatting(t *testing.T) {
	for _, original := range []string{"{}\n", "{\n  \"features\": {}\n}\n", "{\n  \"features\": {\n    \"managed\": {}\n  }\n}\n"} {
		data, err := editLocalFeature([]byte(original), "managed", map[string]any{"passEntry": "project/token"})
		if err != nil {
			t.Fatal(err)
		}
		want := "{\n  \"features\": {\n    \"managed\": {\n      \"passEntry\": \"project/token\"\n    }\n  }\n}\n"
		if string(data) != want {
			t.Fatalf("unexpected formatting:\n%s\nwant:\n%s", data, want)
		}
	}
}

func TestEditLocalFeatureRetainsIndentation(t *testing.T) {
	for _, indent := range []string{"  ", "    ", "\t"} {
		original := "{\n  // keep root\n  \"name\": \"demo\",\n  \"features\": {\n    // keep feature\n    \"other\": {}\n  }\n}\n"
		want := "{\n  // keep root\n  \"name\": \"demo\",\n  \"features\": {\n    \"managed\": {\n      \"passEntry\": \"project/token\"\n    },\n    // keep feature\n    \"other\": {}\n  }\n}\n"
		original = strings.ReplaceAll(original, "  ", indent)
		want = strings.ReplaceAll(want, "  ", indent)
		data := []byte(original)
		for range 2 {
			updated, err := editLocalFeature(data, "managed", map[string]any{"passEntry": "project/token"})
			if err != nil {
				t.Fatal(err)
			}
			if string(updated) != want {
				t.Fatalf("indent %q: got:\n%s\nwant:\n%s", indent, updated, want)
			}
			data = updated
		}
	}
}

func TestSetLocalFeatureWritesPrettyJSON(t *testing.T) {
	project := t.TempDir()
	dir := filepath.Join(project, ".devcontainer")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "devcontainer.json"), []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := SetLocalFeature(project, "managed", map[string]any{"passEntry": "project/token"}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "devcontainer.local.json"))
	if err != nil {
		t.Fatal(err)
	}
	want := "{\n  \"features\": {\n    \"managed\": {\n      \"passEntry\": \"project/token\"\n    }\n  }\n}\n"
	if string(data) != want {
		t.Fatalf("got:\n%s\nwant:\n%s", data, want)
	}
}

func TestEditLocalFeatureFormatsWholeFileAndCleansRemovedLines(t *testing.T) {
	original := "{\n\t\"features\": {\n\t\t\"./.dch/features/agy\": {},\n\t\t\"./.dch/features/codex-cli\": {},\n\t\t\n\t\t\n\t  \n\t  \"./.dch/features/github-cli\": {\"passEntry\":\"dch/github/pat\"}\n\t  \n\t\t\n\t},\n\t\"mounts\": [\n\t]\n}\n"
	data, err := editLocalFeature([]byte(original), "./.dch/features/codex-cli", nil)
	if err != nil {
		t.Fatal(err)
	}
	want := "{\n\t\"features\": {\n\t\t\"./.dch/features/agy\": {},\n\t\t\"./.dch/features/github-cli\": {\n\t\t\t\"passEntry\": \"dch/github/pat\"\n\t\t}\n\t},\n\t\"mounts\": []\n}\n"
	if string(data) != want {
		t.Fatalf("got:\n%s\nwant:\n%s", data, want)
	}
	// Toggling on and off repeatedly must not accumulate blank lines.
	for range 3 {
		data, err = editLocalFeature(data, "./.dch/features/claude-cli", map[string]any{})
		if err != nil {
			t.Fatal(err)
		}
		data, err = editLocalFeature(data, "./.dch/features/claude-cli", nil)
		if err != nil {
			t.Fatal(err)
		}
	}
	if string(data) != want {
		t.Fatalf("after repeated toggles:\n%s\nwant:\n%s", data, want)
	}
}

func TestEditLocalFeatureFormatsMinifiedAndPreservesInlineComments(t *testing.T) {
	original := "{\n  // header comment\n  \"name\": \"demo\", // inline name\n  \"features\": {\n    \"other\": {\"nested\":{\"a\":1,\"b\":[true,false,null]}}\n  },\n  \"mounts\": [\n    {\"source\":\"a\",\"target\":\"/b\",\"type\":\"bind\"}\n  ]\n}\n"
	data, err := editLocalFeature([]byte(original), "managed", map[string]any{"passEntry": "a&b"})
	if err != nil {
		t.Fatal(err)
	}
	want := "{\n  // header comment\n  \"name\": \"demo\", // inline name\n  \"features\": {\n    \"managed\": {\n      \"passEntry\": \"a&b\"\n    },\n    \"other\": {\n      \"nested\": {\n        \"a\": 1,\n        \"b\": [\n          true,\n          false,\n          null\n        ]\n      }\n    }\n  },\n  \"mounts\": [\n    {\n      \"source\": \"a\",\n      \"target\": \"/b\",\n      \"type\": \"bind\"\n    }\n  ]\n}\n"
	if string(data) != want {
		t.Fatalf("got:\n%s\nwant:\n%s", data, want)
	}
}

func TestEditLocalFeatureRemoveMissingFeatureWithoutFeaturesKey(t *testing.T) {
	data, err := editLocalFeature([]byte(`{"mounts":[]}`), "managed", nil)
	if err != nil {
		t.Fatal(err)
	}
	want := "{\n  \"mounts\": []\n}\n"
	if string(data) != want {
		t.Fatalf("got:\n%s\nwant:\n%s", data, want)
	}
}

func TestEnsureLocalContainerName(t *testing.T) {
	t.Run("adds when missing", func(t *testing.T) {
		project := t.TempDir()
		dir := filepath.Join(project, ".devcontainer")
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "devcontainer.json"), []byte(`{"runArgs":[]}`), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := EnsureLocalContainerName(project, "demo-1234"); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(filepath.Join(dir, "devcontainer.local.json"))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(data), `"--name"`) || !strings.Contains(string(data), `"demo-1234"`) {
			t.Fatalf("expected --name in devcontainer.local.json, got:\n%s", data)
		}
	})

	t.Run("appends to existing local runArgs", func(t *testing.T) {
		project := t.TempDir()
		dir := filepath.Join(project, ".devcontainer")
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "devcontainer.json"), []byte(`{}`), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "devcontainer.local.json"), []byte(`{"runArgs":["--init"]}`), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := EnsureLocalContainerName(project, "demo-1234"); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(filepath.Join(dir, "devcontainer.local.json"))
		if err != nil {
			t.Fatal(err)
		}
		var cfg struct {
			RunArgs []string `json:"runArgs"`
		}
		if err := json.Unmarshal(data, &cfg); err != nil {
			t.Fatal(err)
		}
		if strings.Join(cfg.RunArgs, " ") != "--init --name demo-1234" {
			t.Fatalf("runArgs = %v", cfg.RunArgs)
		}
	})

	t.Run("preserves existing base or local --name", func(t *testing.T) {
		for _, base := range []string{`{"runArgs":["--name","existing"]}`, `{"runArgs":["--name=existing"]}`} {
			project := t.TempDir()
			dir := filepath.Join(project, ".devcontainer")
			if err := os.MkdirAll(dir, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "devcontainer.json"), []byte(base), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := EnsureLocalContainerName(project, "demo-1234"); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(filepath.Join(dir, "devcontainer.local.json")); !os.IsNotExist(err) {
				t.Fatalf("should not write local config when base already sets --name: %v", err)
			}
		}
	})
}
