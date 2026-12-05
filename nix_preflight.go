package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

type nixCheckCommand struct {
	name string
	args []string
}

func commitDeploymentConfiguration(repoDir, host string) error {
	hostPaths, err := ensureHostPaths(repoDir, host)
	if err != nil {
		return err
	}
	for _, path := range []string{hostPaths.Default, hostPaths.Hardware, hostPaths.Configuration} {
		if _, err := os.Stat(path); err != nil {
			return fmt.Errorf("required host file missing before preflight commit: %s (%w)", path, err)
		}
	}
	gitDir := func(args ...string) *exec.Cmd {
		return exec.Command("git", append([]string{"-C", repoDir}, args...)...)
	}
	for _, args := range [][]string{
		{"config", "user.name", "bootstrapper"},
		{"config", "user.email", "boot@strapper.org"},
	} {
		if output, err := gitDir(args...).CombinedOutput(); err != nil {
			return fmt.Errorf("failed to configure deployment repository Git identity: %w\nOutput: %s", err, string(output))
		}
	}
	if output, err := gitDir("add", "-A").CombinedOutput(); err != nil {
		return fmt.Errorf("failed to stage deployment configuration: %w\nOutput: %s", err, string(output))
	}
	status, err := gitDir("status", "--porcelain").CombinedOutput()
	if err != nil {
		return fmt.Errorf("failed to inspect deployment repository status: %w\nOutput: %s", err, string(status))
	}
	if strings.TrimSpace(string(status)) != "" {
		if output, err := gitDir("commit", "-m", "bootstrapper deployment configuration").CombinedOutput(); err != nil {
			return fmt.Errorf("failed to commit deployment configuration: %w\nOutput: %s", err, string(output))
		}
	}
	commit, err := gitDir("rev-parse", "HEAD").CombinedOutput()
	if err != nil {
		return fmt.Errorf("failed to resolve deployment repository commit: %w\nOutput: %s", err, string(commit))
	}
	trackedFiles, err := gitDir("ls-tree", "-r", "--name-only", "HEAD").CombinedOutput()
	if err != nil {
		return fmt.Errorf("failed to inspect deployment Git tree: %w\nOutput: %s", err, string(trackedFiles))
	}
	tracked := strings.Split(strings.TrimSpace(string(trackedFiles)), "\n")
	required := []string{
		"flake.nix",
		filepath.ToSlash(filepath.Join("hosts", host, "default.nix")),
		filepath.ToSlash(filepath.Join("hosts", host, "hardware.nix")),
		filepath.ToSlash(filepath.Join("hosts", host, "configuration.nix")),
	}
	for _, path := range required {
		if !containsString(tracked, path) {
			return fmt.Errorf("deployment Git commit %s does not contain required path %s", strings.TrimSpace(string(commit)), path)
		}
	}
	return nil
}


// buildNixPreflightCommands deliberately avoids "nix flake check --no-build":
// NixOS configurations can use import-from-derivation (IFD), which requires
// building generated inputs during evaluation. flake check also evaluates every
// exported NixOS configuration, not just the selected installation target.
func buildNixPreflightCommands(repoDir, host string) ([]nixCheckCommand, error) {
	if err := validateHostName(host); err != nil {
		return nil, err
	}

	systemAttr := fmt.Sprintf(".#nixosConfigurations.%s.config.system.build.toplevel", host)
	workspaceDir := filepath.Dir(repoDir)
	overrides := []string{
		"--override-input", "nix-home", "path:" + filepath.Join(workspaceDir, "nix-home"),
		"--override-input", "nix-home/nix-neovim", "path:" + filepath.Join(workspaceDir, "nix-neovim"),
		"--override-input", "nix-home/nix-hyprland", "path:" + filepath.Join(workspaceDir, "nix-hyprland"),
	}
	withOverrides := func(args ...string) []string {
		return append(args, overrides...)
	}

	return []nixCheckCommand{
		{
			name: "flake metadata and input resolution",
			args: withOverrides("flake", "metadata", "--json", "--no-write-lock-file"),
		},
		{
			name: "selected system derivation evaluation",
			args: withOverrides("eval", "--raw", systemAttr+".drvPath", "--no-write-lock-file", "--show-trace"),
		},
		{
			name: "selected system closure build",
			args: withOverrides("build", systemAttr, "--no-link", "--no-write-lock-file", "--print-build-logs", "--show-trace"),
		},
	}, nil
}

// runNixPreflight validates the selected host and builds its system closure without
// touching the target disk. The same function is used by installation and --check.
func runNixPreflight(repoDir, host, ageKeyPath, logPath string) error {
	if err := validateHostName(host); err != nil {
		return err
	}
	for _, name := range []string{"default.nix", "hardware.nix", "configuration.nix"} {
		path := filepath.Join(repoDir, "hosts", host, name)
		if _, err := os.Stat(path); err != nil {
			return fmt.Errorf("preflight requires %s: %w", path, err)
		}
	}
	if _, err := os.Stat(ageKeyPath); err != nil {
		return fmt.Errorf("preflight age key is unavailable at %s: %w", ageKeyPath, err)
	}

	checks, err := buildNixPreflightCommands(repoDir, host)
	if err != nil {
		return err
	}
	for _, check := range checks {
		cmd := exec.Command("nix", check.args...)
		cmd.Dir = repoDir
		cmd.Env = append(os.Environ(),
			"SOPS_AGE_KEY_FILE="+ageKeyPath,
			"GIT_CONFIG_COUNT=1",
			"GIT_CONFIG_KEY_0=safe.directory",
			"GIT_CONFIG_VALUE_0=*",
		)
		output, runErr := cmd.CombinedOutput()
		if logPath != "" {
			appendCrashLog(logPath, "🧪 Nix preflight: "+check.name)
			if len(output) > 0 {
				appendCrashLog(logPath, string(output))
			}
		}
		if runErr != nil {
			return fmt.Errorf("Nix preflight failed during %s: %w\n%s", check.name, runErr, strings.TrimSpace(string(output)))
		}
	}
	return nil
}
