package common

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

type DockerContainer struct {
	ID     string `json:"Id"`
	Name   string `json:"Name"`
	Config struct {
		Labels map[string]string `json:"Labels"`
	} `json:"Config"`
	State struct {
		Status  string `json:"Status"`
		Running bool   `json:"Running"`
	} `json:"State"`
	Created string `json:"Created"`
}

func InspectContainers() ([]DockerContainer, error) {
	containers, err := inspectContainersOnce()
	if err != nil && strings.HasPrefix(err.Error(), "docker inspect:") {
		// A container can vanish between ps and inspect after being stopped.
		return inspectContainersOnce()
	}
	return containers, err
}

func inspectContainersOnce() ([]DockerContainer, error) {
	if _, err := exec.LookPath("docker"); err != nil {
		return nil, fmt.Errorf("docker executable not found")
	}
	cmd := exec.Command("docker", "ps", "-a", "-q", "--filter", "label=devcontainer.local_folder")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("docker ps: %s: %w", strings.TrimSpace(string(out)), err)
	}
	ids := strings.Fields(string(out))
	if len(ids) == 0 {
		return []DockerContainer{}, nil
	}
	args := append([]string{"inspect", "--type", "container"}, ids...)
	out, err = exec.Command("docker", args...).CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("docker inspect: %s: %w", strings.TrimSpace(string(out)), err)
	}
	var cs []DockerContainer
	if err := json.Unmarshal(out, &cs); err != nil {
		return nil, fmt.Errorf("invalid docker inspect output: %w", err)
	}
	return cs, nil
}

// InspectContainerName resolves the actual Docker container name for a container ID.
func InspectContainerName(ctx context.Context, containerID string) (string, error) {
	containerID = strings.TrimSpace(containerID)
	if containerID == "" {
		return "", fmt.Errorf("container ID is empty")
	}
	cmd := exec.CommandContext(ctx, "docker", "inspect", "--type", "container", "--format", "{{.Name}}", containerID)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := RunHostCommand(cmd); err != nil {
		detail := strings.TrimSpace(stderr.String())
		if detail != "" {
			return "", fmt.Errorf("docker inspect %s: %s: %w", containerID, detail, err)
		}
		return "", fmt.Errorf("docker inspect %s: %w", containerID, err)
	}
	name := strings.TrimPrefix(strings.TrimSpace(stdout.String()), "/")
	if name == "" {
		return "", fmt.Errorf("docker inspect %s: empty container name", containerID)
	}
	return name, nil
}

func matchContainer(path string, cs []DockerContainer) (DockerContainer, bool, int) {
	matched := MatchingContainers(path, cs)
	if len(matched) == 0 {
		return DockerContainer{}, false, 0
	}
	sort.Slice(matched, func(i, j int) bool {
		if matched[i].State.Running != matched[j].State.Running {
			return matched[i].State.Running
		}
		return matched[i].Created > matched[j].Created
	})
	return matched[0], true, len(matched)
}

func MatchingContainers(path string, cs []DockerContainer) []DockerContainer {
	confFile := filepath.Join(path, ".devcontainer", "devcontainer.json")
	var matched []DockerContainer
	for _, c := range cs {
		labels := c.Config.Labels
		if labels["devcontainer.local_folder"] != path {
			continue
		}
		// Some older setups only set local_folder. If config_file is present it must match.
		if p := labels["devcontainer.config_file"]; p != "" && p != confFile {
			continue
		}
		matched = append(matched, c)
	}
	return matched
}

func UpdateStatuses(projects []Project) error {
	cs, err := InspectContainers()
	if err != nil {
		for i := range projects {
			if projects[i].Valid {
				projects[i].State = "UNKNOWN"
			}
		}
		return err
	}
	for i := range projects {
		if !projects[i].Valid {
			continue
		}
		c, found, n := matchContainer(projects[i].Path, cs)
		if !found {
			continue
		}
		projects[i].ID = c.ID
		projects[i].ContainerName = strings.TrimPrefix(c.Name, "/")
		switch {
		case c.State.Running:
			projects[i].State = "RUNNING"
		case c.State.Status == "exited":
			projects[i].State = "STOPPED"
		case c.State.Status != "":
			projects[i].State = strings.ToUpper(c.State.Status)
		default:
			projects[i].State = "UNKNOWN"
		}
		if n > 1 {
			projects[i].State = fmt.Sprintf("%s (%d)", projects[i].State, n)
		}
	}
	return nil
}
