package console

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"dch/internal/features"
	"dch/internal/hostpass"
)

func projectFeatures(p Project) error {
	for {
		enabled, entry, err := features.GitHubCLISettings(p.Path)
		if err != nil {
			return err
		}
		herdrEnabled, herdrMachine, err := features.HerdrSettings(p.Path)
		if err != nil {
			return err
		}
		label := githubFeatureLabel(enabled, entry)
		herdrLabel := herdrFeatureLabel(herdrEnabled, herdrMachine, p.ContainerName)
		clis := features.SupportedCLIs()
		labels, checked, err := cliFeatureChoices(p.Path, clis, label, enabled, herdrLabel, herdrEnabled)
		if err != nil {
			return err
		}
		selected, err := chooseCheckboxes(p.Name+" / Features", labels, checked)
		if errors.Is(err, errCancelled) {
			return nil
		}
		if err != nil {
			return err
		}
		if err := applyFeatureChoice(p, clis, checked, selected, entry, herdrMachine); err != nil {
			if errors.Is(err, errCancelled) {
				continue
			}
			return err
		}
		screenNotice("Features", "Saved devcontainer.local.json. Use Build to apply the change.\nKeep devcontainer.local.json and .devcontainer/.dch/ out of version control.")
	}
}

func githubFeatureLabel(enabled bool, entry string) string {
	label := "GitHub CLI with host pass"
	if enabled {
		label += "  (" + entry + ")"
	}
	return label
}

func herdrFeatureLabel(enabled bool, machineName, containerName string) string {
	label := "Herdr (herdr-core)"
	if enabled {
		name := machineName
		if name == "" {
			name = containerName
		}
		if name == "" {
			name = "container name"
		}
		label += "  (" + name + ")"
	}
	return label
}

func cliFeatureChoices(project string, clis []features.CLI, githubLabel string, githubEnabled bool, herdrLabel string, herdrEnabled bool) ([]string, []bool, error) {
	labels, checked := []string{githubLabel}, []bool{githubEnabled}
	for _, cli := range clis {
		enabled, err := cli.Enabled(project)
		if err != nil {
			return nil, nil, err
		}
		labels = append(labels, cli.Name)
		checked = append(checked, enabled)
	}
	labels = append(labels, herdrLabel)
	checked = append(checked, herdrEnabled)
	return labels, checked, nil
}

func applyFeatureChoice(p Project, clis []features.CLI, checked, selected []bool, entry, herdrMachine string) error {
	herdrIndex := len(clis) + 1
	for i, enabled := range selected {
		if enabled == checked[i] {
			continue
		}
		if i == 0 {
			return toggleGitHubCLI(p, checked[0], entry)
		}
		if i == herdrIndex {
			return toggleHerdr(p, checked[herdrIndex], herdrMachine)
		}
		return clis[i-1].SetEnabled(p.Path, enabled)
	}
	return nil
}

func toggleHerdr(p Project, enabled bool, machineName string) error {
	if enabled {
		if err := features.DisableHerdr(p.Path); err != nil {
			return err
		}
		name := machineName
		if name == "" {
			name = p.ContainerName
		}
		if name == "" {
			return nil
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := features.RemoveHerdrMachine(ctx, name); err != nil {
			return fmt.Errorf("Feature disabled in local config, but removing its host Herdr machine failed: %w", err)
		}
		return nil
	}
	value, err := promptHerdrMachineName(machineName)
	if err != nil {
		return err
	}
	return features.EnableHerdr(p.Path, value, stableContainerName(p))
}

func promptHerdrMachineName(defaultName string) (string, error) {
	screenHeading("Herdr (herdr-core)")
	fmt.Println("Installs herdr-core (hc) and the herdr-core agent skill in the container, and registers it as a machine on the host on Start/Build.")
	fmt.Println("Requires herdr-core (hc) on the host. Uses remoteUser/containerUser, or Docker's default user.")
	placeholder := defaultName
	if placeholder == "" {
		placeholder = "container name"
	}
	fmt.Printf("Host machine name [%s] (q to cancel): ", placeholder)
	line, err := input.ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}
	line = strings.TrimSpace(line)
	if line == "q" || (line == "" && errors.Is(err, io.EOF)) {
		return "", errCancelled
	}
	if line == "" {
		line = defaultName
	}
	if line != "" {
		if err := features.ValidateHerdrMachineName(line); err != nil {
			return "", err
		}
	}
	return line, nil
}

func toggleGitHubCLI(p Project, enabled bool, entry string) error {
	if enabled {
		if err := features.DisableGitHubCLI(p.Path); err != nil {
			return err
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := hostpass.StopIfRunning(ctx, p.Path); err != nil {
			return fmt.Errorf("Feature disabled in local config, but stopping its host service failed: %w", err)
		}
		return nil
	}
	value, err := promptPassEntry(entry)
	if err != nil {
		return err
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	ui := hostpass.SetupUI{Choose: chooseHostSetup, Stdin: os.Stdin, Stdout: os.Stdout, Stderr: os.Stderr}
	if err := hostpass.Setup(ctx, value, ui); err != nil {
		if errors.Is(err, hostpass.ErrSetupCancelled) {
			return errCancelled
		}
		return err
	}
	return features.EnableGitHubCLI(p.Path, value)
}

func chooseHostSetup(title string, options []string) (int, error) {
	choice, err := choose(title, options)
	screenHeading("GitHub CLI host setup")
	return choice, err
}

func promptPassEntry(defaultEntry string) (string, error) {
	screenHeading("GitHub CLI with host pass")
	fmt.Println("Requires Linux, local Docker and matching host/container UIDs. Host pass/GPG setup follows.")
	fmt.Println("Git and curl must be available in the container. The container can retrieve this PAT.")
	fmt.Printf("Host pass entry [%s] (entry name, never paste a PAT; q to cancel): ", defaultEntry)
	line, err := input.ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}
	line = strings.TrimSpace(line)
	if line == "q" || (line == "" && errors.Is(err, io.EOF)) {
		return "", errCancelled
	}
	if line == "" {
		line = defaultEntry
	}
	if strings.HasPrefix(line, "ghp_") || strings.HasPrefix(line, "github_pat_") {
		return "", fmt.Errorf("enter a pass entry name, not a PAT")
	}
	if err := hostpass.ValidateEntry(line); err != nil {
		return "", err
	}
	return line, nil
}
