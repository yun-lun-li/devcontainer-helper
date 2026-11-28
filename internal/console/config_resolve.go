package console

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"dch/internal/common"
)

func projectPreviewConfig(p Project) ([]byte, error) {
	config, err := common.MergedDevcontainerConfig(p.Path)
	if err != nil {
		return nil, err
	}
	var settings struct {
		Features map[string]json.RawMessage `json:"features"`
	}
	if err := json.Unmarshal(config, &settings); err != nil {
		return nil, err
	}
	if len(settings.Features) == 0 {
		return config, nil
	}
	return resolvePreviewFeatures(p, config)
}

func resolvePreviewFeatures(p Project, config []byte) ([]byte, error) {
	configDir := filepath.Join(p.Path, ".devcontainer")
	tempDir, err := os.MkdirTemp("", "dch-preview-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tempDir)
	config, err = rebaseConfigPaths(config, configDir, tempDir)
	if err != nil {
		return nil, err
	}
	configPath := filepath.Join(tempDir, "devcontainer.json")
	if err := os.WriteFile(configPath, config, 0o600); err != nil {
		return nil, err
	}
	resolved, err := readPreviewConfiguration(p.Path, configPath)
	if err != nil {
		return nil, err
	}
	return rebaseConfigPaths(resolved, tempDir, configDir)
}

func readPreviewConfiguration(workspace, configPath string) ([]byte, error) {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	cmd := exec.CommandContext(ctx, "devcontainer", "read-configuration",
		"--workspace-folder", workspace, "--config", configPath, "--include-merged-configuration")
	var output, stderr bytes.Buffer
	cmd.Dir, cmd.Stdout, cmd.Stderr = workspace, &output, &stderr
	if err := common.RunHostCommand(cmd); err != nil {
		return nil, fmt.Errorf("resolve Feature configuration: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	var result struct {
		MergedConfiguration map[string]json.RawMessage `json:"mergedConfiguration"`
	}
	if err := json.Unmarshal(output.Bytes(), &result); err != nil {
		return nil, fmt.Errorf("decode resolved Feature configuration: %w", err)
	}
	if result.MergedConfiguration == nil {
		return nil, fmt.Errorf("Dev Container CLI did not return mergedConfiguration")
	}
	// The CLI's configFilePath points to the temporary input, which is removed after preview.
	delete(result.MergedConfiguration, "configFilePath")
	return json.MarshalIndent(result.MergedConfiguration, "", "  ")
}
