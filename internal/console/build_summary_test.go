package console

import (
	"strings"
	"testing"
)

func TestBuildSummaryDependenciesAndTiming(t *testing.T) {
	input := "[2026-11-28T14:36:40.087Z] #1 [internal] load metadata\n#1 DONE 0.0s\n" +
		"#20 [target 5/6] RUN install\n#20 0.231 ====\n#20 0.231 Feature       : GitHub CLI with host pass\n" +
		"#20 0.231 Description   : Use a GitHub PAT stored in host pass.\n#20 0.231 Id            : Unknown\n" +
		"#20 0.231 Version       : 1.0.1\n#20 0.231 Options       :\n#20 0.231     PASSENTRY=\"dch/github/pat\"\n#20 0.231 ====\n" +
		"#20 1.525 (1/3) Installing libintl (0.24.1-r0)\n#20 1.6 noise\n#20 DONE 17.2s\n" +
		"#21 exporting to image\n[2026-11-28T14:37:02.087Z] #21 DONE 0.2s\n"
	var log compactBuildLog
	for offset := 0; offset < len(input); offset += 7 {
		log.Write([]byte(input[offset:min(offset+7, len(input))]))
	}
	log.Flush()
	output := log.String()
	requireLogContains(t, output, []string{
		"[2026-11-28T14:36:40.087Z] Building devcontainer image and installing features…",
		"Installing feature: GitHub CLI with host pass (0s)\n  | Description   : Use a GitHub PAT stored in host pass.\n  | Version       : 1.0.1\n  | Options       :\n  |     PASSENTRY=\"dch/github/pat\"\n  | Dependencies  :\n  |   - libintl (0.24.1-r0)",
		"[2026-11-28T14:37:02.087Z] Image built (22s)",
	})
	requireLogOmits(t, output, []string{"#1", "#20", "RUN install", "Id            :", "====", "noise", "[internal]", "DONE"})
}

func TestBuildSummaryPreservesDependencyHeader(t *testing.T) {
	var log compactBuildLog
	log.Write([]byte("#1 [stage 1/1] RUN install\n#1 0.1 Feature : Example\n#1 0.1 Dependencies  :\n#1 0.1   - ghcr.io/example/common\n#1 0.1 ====\n"))
	requireLogContains(t, log.String(), []string{"  | Dependencies  :\n  |   - ghcr.io/example/common"})
}

func TestBuildSummaryDoesNotClaimIncompleteBuild(t *testing.T) {
	var log compactBuildLog
	log.Write([]byte("#1 [stage 1/1] RUN install\n#1 DONE 1s\n#2 exporting to image\n#2 ERROR: export failed\n"))
	log.Flush()
	if strings.Contains(log.String(), "Image built") {
		t.Fatal(log.String())
	}
}

func TestBuildSummaryInterleavedFeaturesAndErrors(t *testing.T) {
	var log compactBuildLog
	log.Write([]byte("[2026-11-28T14:36:40.087Z] @devcontainers/cli 0.89.0\n[2026-11-28T14:36:40.087Z] Resolving Feature dependencies for 'first'...\n#1 [target 1/2] RUN first\n#2 [target 2/2] RUN second\n#1 0.1 Feature : First\n#2 0.1 Feature : Second\n#1 0.2 ====\n#2 0.2 ====\n#1 0.3 hidden\n#1 0.4 E: Unable to locate package\n#2 ERROR: installation failed\n"))
	requireLogContains(t, log.String(), []string{"@devcontainers/cli 0.89.0", "Resolving Feature dependencies for 'first'...", "Installing feature: First", "Installing feature: Second", "E: Unable to locate package", "ERROR: installation failed"})
	requireLogOmits(t, log.String(), []string{"hidden", "Image built", "#1", "#2"})
	log.failed = true
	requireLogContains(t, log.String(), []string{"hidden"})
}

func TestBuildSummarySplitLineEndings(t *testing.T) {
	var log compactBuildLog
	for _, chunk := range []string{"#1 [stage 1/1] RUN test\r", "\n#1 0.1 hidden\r", "#1 DONE\r"} {
		log.Write([]byte(chunk))
	}
	log.Flush()
	requireLogContains(t, log.String(), []string{"Building devcontainer image"})
	requireLogOmits(t, log.String(), []string{"RUN test", "hidden", "Image built"})
	log.failed = true
	requireLogContains(t, log.String(), []string{"RUN test", "hidden"})
}

func TestBuildSummaryAptDependencies(t *testing.T) {
	var log compactBuildLog
	log.Write([]byte("#1 [stage 1/1] RUN install\n#1 0.1 Feature : Example\n#1 0.1 ====\n#1 0.2 Unpacking curl (8.0) ...\n#1 0.3 Unpacking curl (8.0) ...\n"))
	output := log.String()
	requireLogContains(t, output, []string{"  | Dependencies  :\n  |   - curl (8.0) ..."})
	if strings.Count(output, "curl (8.0)") != 1 {
		t.Fatalf("duplicate dependency: %s", output)
	}
}

func TestBuildSummaryCachedFeatures(t *testing.T) {
	var log compactBuildLog
	log.Write([]byte("#1 [stage 1/1] RUN install feature\n#1 CACHED\n#2 exporting to image\n#2 DONE 0.0s\n"))
	requireLogContains(t, log.String(), []string{"Building devcontainer image", "Image built"})
	requireLogOmits(t, log.String(), []string{"Installing feature:", "Dependencies", "RUN install", "CACHED"})
}

func TestBuildSummaryOmitsErrorsLabel(t *testing.T) {
	var log compactBuildLog
	log.Write([]byte("#1 [stage 1/1] RUN install\n#1 0.1 errors\nerrors\n#1 DONE 0.1s\n"))
	requireLogOmits(t, log.String(), []string{"errors"})
	log.failed = true
	requireLogContains(t, log.String(), []string{"errors"})
}

func TestBuildSummaryContainerReady(t *testing.T) {
	var log compactBuildLog
	log.Write([]byte("[2026-11-28T15:31:44.248Z] @devcontainers/cli 0.89.0\n" +
		"[2026-11-28T15:31:44.300Z] Start: Run: docker buildx build --load --build-arg USERNAME=apie .\n" +
		"[2026-11-28T15:32:10.248Z] Start: Run: docker run --sig-proxy=false --mount type=bind,source=/host,target=/workspace image\n" +
		"[2026-11-28T15:32:10.300Z] Container started\n" +
		"[2026-11-28T15:32:10.448Z] Running the postCreateCommand from devcontainer.json...\n" +
		"[2026-11-28T15:32:11.248Z] {\"outcome\":\"success\",\"containerId\":\"example\",\"remoteUser\":\"apie\",\"remoteWorkspaceFolder\":\"/workspaces/devcontainer-helper\",\"ociAuthDiagnostics\":{}}\n"))
	output := log.String()
	requireLogContains(t, output, []string{
		"[2026-11-28T15:32:10.248Z] Starting container and running postCreateCommand…",
		"[2026-11-28T15:32:11.248Z] Ready in 27s · apie · /workspaces/devcontainer-helper",
	})
	requireLogOmits(t, output, []string{"docker buildx build", "docker run", "Container started", "Running the postCreateCommand", "ociAuthDiagnostics", "containerId"})
	if strings.Count(output, "Starting container") != 1 {
		t.Fatalf("expected one starting event:\n%s", output)
	}
	log.failed = true
	requireLogContains(t, log.String(), []string{"docker buildx build", "docker run", "ociAuthDiagnostics"})
}

func TestBuildSummaryUnprefixedResult(t *testing.T) {
	var log compactBuildLog
	log.Write([]byte("$ devcontainer up\n{\"outcome\":\"success\",\"remoteUser\":\"apie\",\"remoteWorkspaceFolder\":\"/workspaces/example\"}"))
	log.Flush()
	requireLogContains(t, log.String(), []string{"Ready in 0s · apie · /workspaces/example"})
	requireLogOmits(t, log.String(), []string{"\"outcome\""})
}

func TestBuildSummaryKeepsDiagnostics(t *testing.T) {
	var log compactBuildLog
	input := "#1 [stage 1/1] RUN install\n#1 0.1 error: broken build\n#1 0.2 error while installing\n" +
		"error: container failed\n{\"outcome\":\"error\",\"message\":\"startup failed\"}\n" +
		"{\"outcome\":\"success\"}\n{\"outcome\":\"success\",broken}\n" +
		"postCreateCommand output\n"
	log.Write([]byte(input))
	requireLogContains(t, log.String(), []string{"error: broken build", "error while installing", "error: container failed", "startup failed", "{\"outcome\":\"success\"}", "broken}", "postCreateCommand output"})
	requireLogOmits(t, log.String(), []string{"Ready in"})
}

func TestBuildSummaryHidesCarriageReturnStepProgress(t *testing.T) {
	var log compactBuildLog
	input := "#20 [target 1/1] RUN apt-get install -y curl\n" +
		"#20 0.1 Feature : Example\n#20 0.1 ====\n" +
		"#20 5.123 (Reading database ... 5%\r(Reading database ... 10%\r(Reading database ... 100%\r(Reading database ... 12345 files and directories currently installed.)\n" +
		"#20 5.500 Unpacking curl (8.0) ...\n" +
		"#20 DONE 6.0s\n" +
		"postCreateCommand output\n"
	for offset := 0; offset < len(input); offset += 11 {
		log.Write([]byte(input[offset:min(offset+11, len(input))]))
	}
	log.Flush()
	output := log.String()
	requireLogContains(t, output, []string{"Installing feature: Example", "curl (8.0) ...", "postCreateCommand output"})
	requireLogOmits(t, output, []string{"Reading database"})
	log.failed = true
	requireLogContains(t, log.String(), []string{"Reading database ... 10%"})
}

func TestBuildSummaryHidesStandaloneDpkgDatabaseProgress(t *testing.T) {
	var log compactBuildLog
	input := "#20 [target 1/1] RUN apt-get install -y curl\n" +
		"#20 5.123 (Reading database ... 5%\r\n" +
		"(Reading database ... 10%\n" +
		"(Reading database ... 15%\n" +
		"(Reading database ... 100%\n" +
		"(Reading database ... 24689 files and directories currently installed.)\n" +
		"#20 DONE 6.0s\n"
	log.Write([]byte(input))
	log.Flush()
	output := log.String()
	requireLogOmits(t, output, []string{"Reading database"})
	log.failed = true
	requireLogContains(t, log.String(), []string{"(Reading database ... 10%", "24689 files and directories currently installed.)"})
}
