# GitHub CLI with host pass

This Feature installs GitHub CLI using the container's package manager and connects `gh` and
HTTPS Git operations on github.com to a PAT held in **host** pass.
An existing `gh` installation is reused. Package installation supports Alpine
(`apk`, package `github-cli`), Debian/Ubuntu (`apt-get`, package `gh`), and
systems with `dnf` or `yum` (package `gh`). The configured repositories must
provide that package; otherwise install `gh` in the image before using this Feature.

Use dch Start/Build to run `customizations.dch.initializeCommand`. Other tools do
not run this host extension automatically. See the repository README's
"GitHub CLI with a PAT in host pass" section for setup, scope, and cleanup.

`passEntry` defaults to `dch/github/pat`. It is an entry name, never a token.
The container must already have Git and curl. Enable the checkbox in the project's
dch **Features** menu to immediately install missing host tools, initialize pass/GPG
interactively, and store/verify the PAT before saving settings. Package installation
requires an explicit menu selection. Manual configuration requires initializing
host pass/GPG yourself before Start/Build.
The supported first version uses Linux, local Docker, and matching host/container
UIDs. The socket exposes the configured PAT to processes in this trusted container.
