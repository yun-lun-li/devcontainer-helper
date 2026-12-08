package features

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"dch/internal/common"
)

// HerdrKey is the project-local path of the bundled Herdr Feature.
const HerdrKey = "./.dch/features/herdr"

// ErrHerdrNotInstalled is returned when neither herdr-core nor hc is in PATH on the host.
var ErrHerdrNotInstalled = errors.New("herdr-core (hc) not found in PATH on host")

var herdrMachineNamePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)
var safeShellToken = regexp.MustCompile(`^[A-Za-z0-9._:@/-]+$`)

// HerdrSettings returns whether the managed Herdr Feature is enabled and its configured machine name.
func HerdrSettings(project string) (bool, string, error) {
	data, err := common.MergedDevcontainerConfig(project)
	if err != nil {
		return false, "", err
	}
	var config struct {
		Features map[string]json.RawMessage `json:"features"`
	}
	if err := json.Unmarshal(data, &config); err != nil {
		return false, "", err
	}
	if _, exists := config.Features["./features/herdr"]; exists {
		return false, "", fmt.Errorf("Herdr is configured manually at ./features/herdr; remove that entry before managing it here")
	}
	raw, enabled := config.Features[HerdrKey]
	if !enabled {
		return false, "", nil
	}
	if len(raw) == 0 || string(raw) == "true" || string(raw) == "null" {
		return true, "", nil
	}
	var options struct {
		MachineName string `json:"machineName"`
	}
	if err := json.Unmarshal(raw, &options); err != nil {
		return false, "", err
	}
	return true, strings.TrimSpace(options.MachineName), nil
}

// ValidateHerdrMachineName checks that a Herdr machine name is safe for CLI flags and config.
func ValidateHerdrMachineName(name string) error {
	if !herdrMachineNamePattern.MatchString(name) {
		return fmt.Errorf("invalid Herdr machine name %q (use letters, digits, '.', '_', or '-', starting with a letter or digit)", name)
	}
	return nil
}

// EnableHerdr installs the bundled Herdr Feature assets, enables it in local settings,
// and persists a stable container --name in devcontainer.local.json if none is configured.
// An empty machineName defaults to the container's actual name at registration time.
func EnableHerdr(project, machineName, containerName string) error {
	machineName = strings.TrimSpace(machineName)
	if machineName != "" {
		if err := ValidateHerdrMachineName(machineName); err != nil {
			return err
		}
	}
	if _, _, err := HerdrSettings(project); err != nil {
		return err
	}
	if err := installHerdrAssets(project); err != nil {
		return err
	}
	options := map[string]any{}
	if machineName != "" {
		options["machineName"] = machineName
	}
	if err := common.SetLocalFeature(project, HerdrKey, options); err != nil {
		return err
	}
	if containerName != "" {
		if err := common.EnsureLocalContainerName(project, containerName); err != nil {
			return err
		}
	}
	return nil
}

// DisableHerdr removes the managed local setting, retaining assets for existing containers.
func DisableHerdr(project string) error {
	return common.SetLocalFeature(project, HerdrKey, nil)
}

// RefreshHerdrAssets updates bundled Herdr assets when the managed Feature is enabled.
func RefreshHerdrAssets(project string) error {
	enabled, _, err := HerdrSettings(project)
	if err != nil || !enabled {
		return err
	}
	return installHerdrAssets(project)
}

func installHerdrAssets(project string) error {
	dir := filepath.Join(project, ".devcontainer", ".dch", "features", "herdr")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	files, err := bundledFeatures.ReadDir("assets/herdr")
	if err != nil {
		return err
	}
	for _, file := range files {
		data, err := bundledFeatures.ReadFile("assets/herdr/" + file.Name())
		if err != nil {
			return err
		}
		if err := writeBundledFeatureFile(filepath.Join(dir, file.Name()), data); err != nil {
			return err
		}
	}
	return nil
}

// HerdrViaCommand builds the --via transport command for reaching a Docker container.
// When user is empty, -u is omitted so Docker uses the container's default USER (falling back to root).
// When workdir is set, -w sets the container working directory (typically the devcontainer workspace folder).
func HerdrViaCommand(containerName, user, workdir string) string {
	args := []string{"docker", "exec", "-i"}
	if user != "" {
		args = append(args, "-u", shellQuote(user))
	}
	if workdir != "" {
		args = append(args, "-w", shellQuote(workdir))
	}
	args = append(args, shellQuote(containerName), "sh", "-c")
	return strings.Join(args, " ")
}

func shellQuote(value string) string {
	if safeShellToken.MatchString(value) {
		return value
	}
	return "'" + strings.ReplaceAll(value, "'", `'\''`) + "'"
}

// FindHerdrBinary locates herdr-core (preferred) or hc in PATH on the host.
func FindHerdrBinary() (string, error) {
	if path, err := exec.LookPath("herdr-core"); err == nil {
		return path, nil
	}
	if path, err := exec.LookPath("hc"); err == nil {
		return path, nil
	}
	return "", fmt.Errorf("%w; install it with: curl -fsSL https://releases.herdr.dev/core/install.sh | sh", ErrHerdrNotInstalled)
}

type herdrMachine struct {
	Name   string `json:"name"`
	Target string `json:"target"`
	Via    bool   `json:"via"`
}

// EnsureHerdrMachine registers (or updates) the container as a Herdr machine on the host.
func EnsureHerdrMachine(ctx context.Context, machineName, containerName, user, workdir string, out io.Writer) error {
	if err := ValidateHerdrMachineName(machineName); err != nil {
		return err
	}
	if strings.TrimSpace(containerName) == "" {
		return fmt.Errorf("cannot register Herdr machine %q: container name is empty", machineName)
	}
	bin, err := FindHerdrBinary()
	if err != nil {
		return err
	}
	via := HerdrViaCommand(containerName, user, workdir)
	machines, err := listHerdrMachines(ctx, bin)
	if err != nil {
		return err
	}
	for _, machine := range machines {
		if machine.Name != machineName {
			continue
		}
		if machine.Via && machine.Target == via {
			if out != nil {
				fmt.Fprintf(out, "Herdr machine %s is already registered\n", machineName)
			}
			return nil
		}
		if err := runHerdrCommand(ctx, bin, "machine", "rm", machineName); err != nil {
			return fmt.Errorf("replace existing Herdr machine %q: %w", machineName, err)
		}
		break
	}
	if err := runHerdrCommand(ctx, bin, "machine", "add", "--name", machineName, "--install", "--via", via); err != nil {
		return fmt.Errorf("register Herdr machine %q: %w", machineName, err)
	}
	if out != nil {
		fmt.Fprintf(out, "Herdr machine %s registered\n", machineName)
	}
	return nil
}

// RemoveHerdrMachine removes the named machine from the host if herdr-core is installed and the machine exists.
func RemoveHerdrMachine(ctx context.Context, machineName string) error {
	if strings.TrimSpace(machineName) == "" {
		return nil
	}
	bin, err := FindHerdrBinary()
	if err != nil {
		if errors.Is(err, ErrHerdrNotInstalled) {
			return nil
		}
		return err
	}
	machines, err := listHerdrMachines(ctx, bin)
	if err != nil {
		return err
	}
	found := false
	for _, machine := range machines {
		if machine.Name == machineName {
			found = true
			break
		}
	}
	if !found {
		return nil
	}
	if err := runHerdrCommand(ctx, bin, "machine", "rm", machineName); err != nil {
		return fmt.Errorf("remove Herdr machine %q: %w", machineName, err)
	}
	return nil
}

func listHerdrMachines(ctx context.Context, bin string) ([]herdrMachine, error) {
	cmd := exec.CommandContext(ctx, bin, "machine", "ls", "--json")
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := common.RunHostCommand(cmd); err != nil {
		detail := strings.TrimSpace(stderr.String())
		if detail != "" {
			return nil, fmt.Errorf("list Herdr machines: %s: %w", detail, err)
		}
		return nil, fmt.Errorf("list Herdr machines: %w", err)
	}
	data := bytes.TrimSpace(stdout.Bytes())
	if len(data) == 0 || string(data) == "null" {
		return nil, nil
	}
	var list []herdrMachine
	if err := json.Unmarshal(data, &list); err == nil {
		return list, nil
	}
	var wrapper struct {
		Machines []herdrMachine `json:"machines"`
	}
	if err := json.Unmarshal(data, &wrapper); err == nil {
		return wrapper.Machines, nil
	}
	return nil, fmt.Errorf("decode Herdr machine list: unexpected JSON output")
}

func runHerdrCommand(ctx context.Context, bin string, args ...string) error {
	cmd := exec.CommandContext(ctx, bin, args...)
	var output bytes.Buffer
	cmd.Stdout = &output
	cmd.Stderr = &output
	if err := common.RunHostCommand(cmd); err != nil {
		detail := strings.TrimSpace(output.String())
		if detail != "" {
			return fmt.Errorf("%s: %w", detail, err)
		}
		return err
	}
	return nil
}
