package console

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"

	"dch/internal/common"
	"dch/internal/features"
)

func requireExecutable(name string) error {
	if _, err := exec.LookPath(name); err != nil {
		return fmt.Errorf("%s not found in PATH; install it first", name)
	}
	return nil
}

func invokeDevcontainer(args ...string) error {
	return invokeDevcontainerWithCleanup(nil, args...)
}

func invokeDevcontainerCommand(cleanup func(), args ...string) error {
	return invokeDevcontainerWithInitialization(cleanup, nil, args...)
}

func invokeDevcontainerWithInitialization(cleanup func(), before func(io.Writer) error, args ...string) error {
	return invokeDevcontainerWithHooks(cleanup, before, nil, args...)
}

func invokeDevcontainerWithHooks(cleanup func(), before func(io.Writer) error, after func([]byte, io.Writer) error, args ...string) error {
	action := args[0]
	if action == "up" && hasArgument(args, "--remove-existing-container") {
		action = "build"
	}
	title := "devcontainer " + action
	command := "$ devcontainer " + strings.Join(args, " ") + "\n\n"
	cmd := exec.Command("devcontainer", args...)
	if args[0] == "exec" || (!screenActive && before == nil && after == nil && args[0] != "up") {
		if args[0] == "exec" {
			restoreScreen := suspendScreen()
			defer restoreScreen()
		} else {
			screenHeading(title)
		}
		cmd.Stdin = os.Stdin
		fmt.Print(command)
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		err := cmd.Run()
		if cleanup != nil {
			cleanup()
		}
		if args[0] != "exec" {
			screenWait()
		}
		if args[0] == "exec" && isInterruptedCommand(err) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("devcontainer command failed: %w", err)
		}
		return nil
	}
	err := runDevcontainerWithHooks(cmd, title, command, cleanup, before, after)
	if err != nil {
		return fmt.Errorf("devcontainer command failed: %w", err)
	}
	return nil
}

func isInterruptedCommand(err error) bool {
	var exitErr *exec.ExitError
	return errors.As(err, &exitErr) && exitErr.ExitCode() == 130
}

func hasArgument(args []string, want string) bool {
	for _, arg := range args {
		if arg == want {
			return true
		}
	}
	return false
}

func invokeProjectDevcontainer(p Project, args ...string) error {
	config, err := common.MergedDevcontainerConfig(p.Path)
	if err != nil {
		return err
	}
	if len(args) > 0 && args[0] == "up" {
		config, err = withStableContainerName(config, p)
		if err != nil {
			return err
		}
	}
	return invokeProjectDevcontainerWithConfig(p, config, args...)
}

func invokeProjectDevcontainerWithConfig(p Project, config []byte, args ...string) error {
	configDir := filepath.Join(p.Path, ".devcontainer")
	tempDir, err := os.MkdirTemp("", "dch-devcontainer-")
	if err != nil {
		return fmt.Errorf("create temporary devcontainer directory: %w", err)
	}
	defer os.RemoveAll(tempDir)
	config, err = rebaseConfigPaths(config, configDir, tempDir)
	if err != nil {
		return err
	}
	mergedPath := filepath.Join(tempDir, "devcontainer.json")
	if err := os.WriteFile(mergedPath, config, 0o600); err != nil {
		return fmt.Errorf("write temporary merged devcontainer config: %w", err)
	}

	if args[0] == "exec" {
		execArgs := make([]string, 0, len(args)+2)
		execArgs = append(execArgs, args[0], "--config", mergedPath)
		args = append(execArgs, args[1:]...)
	} else {
		args = append(args, "--config", mergedPath)
	}
	if args[0] == "up" {
		basePath, err := filepath.Abs(filepath.Join(configDir, "devcontainer.json"))
		if err != nil {
			return fmt.Errorf("resolve devcontainer config path: %w", err)
		}
		workspacePath, err := filepath.Abs(p.Path)
		if err != nil {
			return fmt.Errorf("resolve workspace path: %w", err)
		}
		args = append(args,
			"--id-label", "devcontainer.local_folder="+workspacePath,
			"--id-label", "devcontainer.config_file="+basePath,
		)
	}
	var before func(io.Writer) error
	var after func([]byte, io.Writer) error
	if args[0] == "up" {
		before = func(output io.Writer) error { return initializeProjectFeatures(p, config, mergedPath, output) }
		after = func(upOutput []byte, output io.Writer) error {
			return finalizeProjectFeatures(p, config, upOutput, output)
		}
	}
	return invokeDevcontainerWithHooks(func() { _ = os.RemoveAll(tempDir) }, before, after, args...)
}

func initializeProjectFeatures(p Project, config []byte, configPath string, output io.Writer) error {
	var settings struct {
		Features map[string]json.RawMessage `json:"features"`
	}
	if err := json.Unmarshal(config, &settings); err != nil {
		return err
	}
	if len(settings.Features) == 0 {
		return nil
	}
	if err := features.RefreshCLIAssets(p.Path); err != nil {
		return err
	}
	if err := features.RefreshHerdrAssets(p.Path); err != nil {
		return err
	}
	fmt.Fprintln(output, "Initialize Feature configuration")
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	return features.Initialize(ctx, p.Path, configPath, os.Stdin, output, output)
}

func finalizeProjectFeatures(p Project, config, upOutput []byte, output io.Writer) error {
	enabled, machineName, err := features.HerdrSettings(p.Path)
	if err != nil || !enabled {
		return err
	}
	containerName := configContainerName(config, p)
	if machineName == "" {
		machineName = containerName
	}
	user := resolveHerdrUser(upOutput, config)
	workdir := resolveHerdrWorkdir(upOutput, p)
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	return features.EnsureHerdrMachine(ctx, machineName, containerName, user, workdir, output)
}

func projectContainerName(p Project) string {
	config, err := common.MergedDevcontainerConfig(p.Path)
	if err != nil {
		return stableContainerName(p)
	}
	return configContainerName(config, p)
}

func configContainerName(config []byte, p Project) string {
	var settings struct {
		RunArgs []string `json:"runArgs"`
	}
	if err := json.Unmarshal(config, &settings); err == nil {
		for i := 0; i < len(settings.RunArgs); i++ {
			arg := settings.RunArgs[i]
			if arg == "--name" && i+1 < len(settings.RunArgs) {
				if name := strings.TrimSpace(settings.RunArgs[i+1]); name != "" {
					return name
				}
			}
			if name, ok := strings.CutPrefix(arg, "--name="); ok {
				if name = strings.TrimSpace(name); name != "" {
					return name
				}
			}
		}
	}
	return stableContainerName(p)
}

var localEnvPattern = regexp.MustCompile(`\$\{localEnv:([^:}]+)(?::([^}]*))?\}`)

func expandLocalEnv(value string) string {
	return localEnvPattern.ReplaceAllStringFunc(value, func(match string) string {
		parts := localEnvPattern.FindStringSubmatch(match)
		if len(parts) < 2 {
			return match
		}
		if env, ok := os.LookupEnv(parts[1]); ok && env != "" {
			return env
		}
		if len(parts) >= 3 {
			return parts[2]
		}
		return ""
	})
}

func resolveHerdrUser(upOutput, config []byte) string {
	if user, _ := parseUpResult(upOutput); user != "" {
		return user
	}
	var settings struct {
		RemoteUser    string `json:"remoteUser"`
		ContainerUser string `json:"containerUser"`
	}
	if err := json.Unmarshal(config, &settings); err != nil {
		return ""
	}
	if user := strings.TrimSpace(expandLocalEnv(settings.RemoteUser)); user != "" {
		return user
	}
	if user := strings.TrimSpace(expandLocalEnv(settings.ContainerUser)); user != "" {
		return user
	}
	return ""
}

func resolveHerdrWorkdir(upOutput []byte, p Project) string {
	if _, workdir := parseUpResult(upOutput); workdir != "" {
		return workdir
	}
	workdir, err := projectWorkspaceFolder(p)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(workdir)
}

func parseUpResult(output []byte) (remoteUser, remoteWorkspaceFolder string) {
	lines := strings.Split(string(output), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(stripTerminalControl(lines[i]))
		if !strings.HasPrefix(line, "{") {
			continue
		}
		var result struct {
			Outcome               string `json:"outcome"`
			RemoteUser            string `json:"remoteUser"`
			RemoteWorkspaceFolder string `json:"remoteWorkspaceFolder"`
		}
		if err := json.Unmarshal([]byte(line), &result); err == nil && result.Outcome == "success" {
			return strings.TrimSpace(result.RemoteUser), strings.TrimSpace(result.RemoteWorkspaceFolder)
		}
	}
	return "", ""
}

func invokeDevcontainerWithCleanup(cleanup func(), args ...string) error {
	return invokeDevcontainerCommand(cleanup, args...)
}

func rebaseConfigPaths(config []byte, sourceDir, targetDir string) ([]byte, error) {
	var settings map[string]any
	if err := json.Unmarshal(config, &settings); err != nil {
		return nil, fmt.Errorf("decode merged devcontainer config: %w", err)
	}
	rebase := func(path string) string {
		if path == "" || filepath.IsAbs(path) || strings.Contains(path, "${") || strings.Contains(path, "$LOCAL_") {
			return path
		}
		absolute := filepath.Join(sourceDir, filepath.FromSlash(path))
		relative, err := filepath.Rel(targetDir, absolute)
		if err != nil {
			return path
		}
		return filepath.ToSlash(relative)
	}
	if build, ok := settings["build"].(map[string]any); ok {
		rebaseBuildPaths(build, rebase)
	}
	rebaseComposePaths(settings, rebase)
	rebaseFeaturePaths(settings, rebase)
	updated, err := json.MarshalIndent(settings, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("encode merged devcontainer config: %w", err)
	}
	return updated, nil
}

func rebaseBuildPaths(build map[string]any, rebase func(string) string) {
	for _, key := range []string{"dockerfile", "context"} {
		if path, ok := build[key].(string); ok {
			build[key] = rebase(path)
		}
	}
}

func rebaseComposePaths(settings map[string]any, rebase func(string) string) {
	switch compose := settings["dockerComposeFile"].(type) {
	case string:
		settings["dockerComposeFile"] = rebase(compose)
	case []any:
		for i, value := range compose {
			if path, ok := value.(string); ok {
				compose[i] = rebase(path)
			}
		}
	}
}

func rebaseFeaturePaths(settings map[string]any, rebase func(string) string) {
	if features, ok := settings["features"].(map[string]any); ok {
		rebased := make(map[string]any, len(features))
		for feature, options := range features {
			if strings.HasPrefix(feature, "./") || strings.HasPrefix(feature, "../") {
				feature = rebase(feature)
			}
			rebased[feature] = options
		}
		settings["features"] = rebased
	}
}

func withStableContainerName(config []byte, p Project) ([]byte, error) {
	var settings map[string]json.RawMessage
	if err := json.Unmarshal(config, &settings); err != nil {
		return nil, fmt.Errorf("decode merged devcontainer config: %w", err)
	}

	var runArgs []string
	if raw, ok := settings["runArgs"]; ok {
		if err := json.Unmarshal(raw, &runArgs); err != nil {
			return nil, fmt.Errorf("decode devcontainer runArgs: %w", err)
		}
	}
	for _, arg := range runArgs {
		if arg == "--name" || strings.HasPrefix(arg, "--name=") {
			return config, nil
		}
	}

	// Use Docker's runArgs because the Dev Container CLI has no released
	// devcontainer.json property for setting a container name.
	runArgs = append(runArgs, "--name", stableContainerName(p))
	encodedRunArgs, err := json.Marshal(runArgs)
	if err != nil {
		return nil, fmt.Errorf("encode devcontainer runArgs: %w", err)
	}
	settings["runArgs"] = encodedRunArgs
	updated, err := json.MarshalIndent(settings, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("encode merged devcontainer config: %w", err)
	}
	return updated, nil
}

func stableContainerName(p Project) string {
	path, err := filepath.Abs(p.Path)
	if err != nil {
		path = p.Path
	}
	hash := sha256.Sum256([]byte(filepath.Clean(path)))

	var slug strings.Builder
	lastHyphen := false
	for _, r := range strings.ToLower(p.Name) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '_' || r == '.' {
			slug.WriteRune(r)
			lastHyphen = false
		} else if !lastHyphen {
			slug.WriteByte('-')
			lastHyphen = true
		}
	}
	base := strings.Trim(slug.String(), "-_.")
	if base == "" {
		base = "project"
	}
	return base + "-" + hex.EncodeToString(hash[:4])
}
