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

| Feature | What it provides |
| --- | --- |
| GitHub CLI with host pass | `gh` and HTTPS Git authentication using a GitHub PAT stored in host `pass`. |
| Claude Code | Claude CLI with shared host settings and file-based login state from `~/.claude/` and `~/.claude.json`. |
| OpenAI Codex CLI | Codex CLI with shared host credentials, config, instructions, and skills from `~/.codex/`; runtime data stays in the container. |
| Google Antigravity CLI (agy) | agy CLI with shared host settings and file-based login state from `~/.gemini/`. |

Features are saved in `.devcontainer/devcontainer.local.json`, with bundled files under `.devcontainer/.dch/features/`. Keep both the local config and `.devcontainer/.dch/` out of version control. Features defined in the base `devcontainer.json` must be managed there. Disabling a Feature keeps its host data.

The coding CLIs support apt-get, apk, dnf, and yum images. Use local Docker with matching host/container UIDs for shared state. Host keychain/keyring logins may require signing in again inside the container.

### GitHub CLI setup

This Feature supports **Linux with local Docker and matching host/container UIDs**. The container image needs Git and curl. Authentication works with **github.com over HTTPS**; SSH remotes and GitHub Enterprise are not supported.

1. Open **Features** and enable **GitHub CLI with host pass**.
2. Enter a host `pass` entry name, such as `dch/github/my-project` — never the PAT itself.
3. Follow the prompts to install missing host tools, set up GPG/pass, and store or verify the PAT. Setup is saved only after verification succeeds.
4. Run **Build**, then use `gh` or HTTPS Git commands inside the container.

The PAT must be the entry's first line (`github_pat_...` or `ghp_...`) and have the permissions needed for your repositories. GPG keys and the password store stay on the host; the container retrieves the PAT through a project-specific socket.

To replace the PAT, update the same entry; no rebuild is needed:

```sh
pass insert dch/github/my-project
```

After restarting the host, use **Start** in dch to restore the credential service. If GPG prompts fail on a headless host, unlock the host GPG agent in a terminal and retry.

Disabling the Feature in the menu stops its credential service and retains the encrypted PAT. To stop the service manually:

```sh
dch host-pass stop --project /path/to/project
```
