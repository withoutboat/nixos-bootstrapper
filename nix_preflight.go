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
