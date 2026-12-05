# dch — devcontainer helper

`dch` is a terminal app for managing Dev Containers on Linux, WSL2, and macOS. It is a single Go binary with no third-party Go dependencies.

| Feature | Description |
| --- | --- |
| Manage Dev Containers in one place | View the status of multiple projects in a terminal interface, and connect to, start, build, or stop their containers. |
| Apply personal settings | Merge `devcontainer.local.json` with the project configuration for previews and container operations, without changing the original configuration file. |

## Prerequisites

- Docker CLI and an accessible Docker daemon
- Official [Dev Container CLI](https://github.com/devcontainers/cli): `npm install -g @devcontainers/cli` (or its official install script)
- A `<project>/.devcontainer/devcontainer.json` file in each project you register

## Install

Install the latest release and the Dev Container CLI with POSIX `sh` (no Node.js installation is needed):

```sh
curl -fsSL https://raw.githubusercontent.com/yun-lun-li/devcontainer-helper/main/install.sh | sh
dch version

## Update
dch update 
```

The installer puts both commands in `~/.local/bin`, creates `~/.dch/config`, and adds the binary directory to the detected shell profile (`~/.bashrc`, `~/.zshrc`, or `~/.profile`). Set `DCH_VERSION` to install a specific release tag, or `DCH_PREFIX` and `DCH_INSTALL_DIR` to change the installation locations.

## Quick start

```bash
dch register --path .          # Register the current directory
dch console                    # Open the Projects console
dch update                     # Update dch to the latest release
dch version                    # Show the installed version
```

`dch register --path PATH` is the only registration command. Relative paths are resolved against the current directory and stored as absolute paths; `~` is also supported. The project must contain `.devcontainer/devcontainer.json`. Registering the same path again is safe and does not create a duplicate.

### Commands

Container operations are available inside the console.

```bash
dch register --path PATH  # Register one project; accepts relative paths
dch list                  # Print projects, status, paths, and container IDs
dch console               # Open the interactive Projects console
dch update                # Update dch to the latest release
dch version               # Show the installed version
dch help                  # Show command help
```

### Configuration file

`~/.dch/config` is JSON without a `.json` extension. It stores **only project paths**. dch reads each project's name from the merged `.devcontainer/devcontainer.json` and optional `.devcontainer/devcontainer.local.json`; comments and trailing commas are supported in both. If `name` is missing, the directory name is used.

```json
{
  "version": 1,
  "projects": [
    "/home/user/projects/app-one",
    "/home/user/projects/app-two"
  ]
}
```

### Dev Container config merge behavior

`devcontainer.local.json` overrides `devcontainer.json` without changing the original file. Objects merge recursively; lifecycle commands and most arrays are replaced. Docker options (`runArgs` and `build.options`) merge by option/key when recognized, mounts merge by target, `dockerComposeFile` entries append, and extension/port/capability lists remove duplicates. Unknown or ambiguous Docker options are preserved.

### Features

Open a project in `dch console`, choose **Features**, and use Space or Enter to enable or disable a Feature. Run **Build** afterward to apply the change.

**Show config** includes settings contributed by enabled Features, resolved through the Dev Container CLI.

| Feature | What it provides |
| --- | --- |
| GitHub CLI with host pass | `gh` and HTTPS Git authentication using a GitHub PAT stored in host `pass`. |
| Claude Code | Claude CLI with shared host settings and file-based login state from `~/.claude/` and `~/.claude.json`. |
| OpenAI Codex CLI | Codex CLI with shared host credentials, config, instructions, skills, and conversation history from `~/.codex/`; runtime databases and caches stay in the container. |
| Google Antigravity CLI (agy) | agy CLI with shared host settings and file-based login state from `~/.gemini/`. |
| Herdr (herdr-core) | Installs `herdr-core` (`hc`) and the `herdr-core` agent skill (`~/.agents/skills/herdr-core`, plus `~/.claude/skills/herdr-core` and `~/.gemini/config/skills/herdr-core` when present) in the container, and registers the container as a machine on the host after Start/Build (removed on disable). |

Features are saved in `.devcontainer/devcontainer.local.json`, with bundled files under `.devcontainer/.dch/features/`. Keep both the local config and `.devcontainer/.dch/` out of version control. Features defined in the base `devcontainer.json` must be managed there. Disabling a Feature keeps its host data.

The coding CLIs support apt-get, apk, dnf, and yum images. Use local Docker with matching host/container UIDs for shared state. Host keychain/keyring logins may require signing in again inside the container.

Rebuild existing containers to apply the Codex history links. Run `codex resume` from the project's workspace to see its conversations. If host and container workspace paths differ, use `codex resume --all` to find host conversations. History stored only in an old container must be backed up before removing it.

Only failed Starts save the full command, Feature initialization output, stdout, stderr, and errors to a private `dch-devcontainer-*.log` file in the system temporary directory (normally `/tmp`). The log screen displays the saved path. Successful Starts and Builds do not write log files. The screen hides successful initialization output and build progress chatter, combines build stages with their DONE/CACHED status, and displays Feature headers without BuildKit prefixes.

#### GitHub CLI setup

Requires Linux, local Docker, matching host/container UIDs, and Git and curl in the container. Supports **github.com over HTTPS** only.

1. Enable **GitHub CLI with host pass** and enter a host `pass` entry name (e.g. `dch/github/my-project`), never the PAT itself.
2. Follow the prompts to set up host tools and GPG/pass, then store or verify a PAT with the required repository permissions as the entry's first line.
3. Run **Build**, then use `gh` or HTTPS Git commands inside the container.

GPG keys and the password store stay on the host. To replace the PAT, update the same entry; no rebuild is needed:

```sh
pass insert dch/github/my-project
```

After a host restart, use **Start** in dch to restore the credential service. Disabling the Feature stops the service and keeps the encrypted PAT.
