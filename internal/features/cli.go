package features

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"dch/internal/common"
)

// CLI describes a bundled coding CLI Feature.
type CLI struct {
	ID   string
	Name string
}

// SupportedCLIs returns the coding CLIs available in the project Features menu.
func SupportedCLIs() []CLI {
	return []CLI{{"claude-cli", "Claude Code"}, {"codex-cli", "OpenAI Codex CLI"}, {"agy", "Google Antigravity CLI (agy)"}}
}

func (cli CLI) key() string { return "./.dch/features/" + cli.ID }

func (cli CLI) validate() error {
	for _, supported := range SupportedCLIs() {
		if cli.ID == supported.ID {
			return nil
		}
	}
	return fmt.Errorf("unsupported CLI Feature %q", cli.ID)
}

// Enabled reports whether the managed Feature is configured for the project.
func (cli CLI) Enabled(project string) (bool, error) {
	if err := cli.validate(); err != nil {
		return false, err
	}
	data, err := common.MergedDevcontainerConfig(project)
	if err != nil {
		return false, err
	}
	var config struct {
		Features map[string]json.RawMessage `json:"features"`
	}
	if err := json.Unmarshal(data, &config); err != nil {
		return false, err
	}
	if _, exists := config.Features["./features/"+cli.ID]; exists {
		return false, fmt.Errorf("%s is configured manually at ./features/%s; manage it there instead", cli.Name, cli.ID)
	}
	_, enabled := config.Features[cli.key()]
	return enabled, nil
}

// SetEnabled updates the local setting and copies bundled assets when enabling.
// Disabling retains assets for existing containers.
func (cli CLI) SetEnabled(project string, enabled bool) error {
	if _, err := cli.Enabled(project); err != nil {
		return err
	}
	if !enabled {
		return common.SetLocalFeature(project, cli.key(), nil)
	}
	if err := cli.installAssets(project); err != nil {
		return err
	}
	return common.SetLocalFeature(project, cli.key(), map[string]any{})
}

// RefreshCLIAssets updates enabled managed Features before Start or Build.
// Feature options remain in the project's configuration unchanged.
func RefreshCLIAssets(project string) error {
	data, err := common.MergedDevcontainerConfig(project)
	if err != nil {
		return err
	}
	var config struct {
		Features map[string]json.RawMessage `json:"features"`
	}
	if err := json.Unmarshal(data, &config); err != nil {
		return err
	}
	for _, cli := range SupportedCLIs() {
		if _, enabled := config.Features[cli.key()]; !enabled {
			continue
		}
		if err := cli.installAssets(project); err != nil {
			return err
		}
	}
	return nil
}

func (cli CLI) installAssets(project string) error {
	dir := filepath.Join(project, ".devcontainer", ".dch", "features", cli.ID)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	files, err := bundledFeatures.ReadDir("assets/" + cli.ID)
	if err != nil {
		return err
	}
	for _, file := range files {
		data, err := bundledFeatures.ReadFile("assets/" + cli.ID + "/" + file.Name())
		if err != nil {
			return err
		}
		if err := writeBundledFeatureFile(filepath.Join(dir, file.Name()), data); err != nil {
			return err
		}
	}
	return nil
}
