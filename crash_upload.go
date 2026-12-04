package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

const (
	crashLogMaxBytes = 5 * 1024 * 1024
	githubKnownHosts = "github.com ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOMqqnkVzrm0SdG6UOoqKLsabgH5C9okWi0dh2l9GKJl\n"
)

var (
	crashLogMu       sync.Mutex
	ageSecretKeyRE   = regexp.MustCompile(`AGE-SECRET-KEY-1[0-9A-Z]+`)
)

func newCrashLogFile() string {
	file, err := os.CreateTemp("/tmp", "nixos-bootstrapper-crash-*.log")
	if err != nil {
		return ""
	}
	defer file.Close()
	_ = file.Chmod(0600)
	_, _ = fmt.Fprintf(file, "NixOS Bootstrapper crash log\nBuild: %s\nStarted: %s\n\n", BuildDate, time.Now().UTC().Format(time.RFC3339))
	return file.Name()
}

func (m *model) addLog(line string) {
	m.logs = append(m.logs, line)
	appendCrashLog(m.crashLogPath, sanitizeCrashLogText(line, m.masterPhrase, m.wifiPass))
	if len(m.logs) > 10 {
		m.logs = m.logs[1:]
	}
}

func appendCrashLog(path, line string) {
	if path == "" || strings.TrimSpace(line) == "" {
		return
	}
	crashLogMu.Lock()
	defer crashLogMu.Unlock()

	info, err := os.Stat(path)
	if err != nil || info.Size() >= crashLogMaxBytes {
		return
	}
	file, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return
	}
	defer file.Close()
	_, _ = fmt.Fprintln(file, line)
}

func sanitizeCrashLogText(value string, secrets ...string) string {
	for _, secret := range secrets {
		if secret != "" {
			value = strings.ReplaceAll(value, secret, "[REDACTED]")
		}
	}
	return ageSecretKeyRE.ReplaceAllString(value, "[REDACTED_AGE_SECRET]")
}

func (m model) beginCrashUpload(err error) (tea.Model, tea.Cmd) {
	m.err = err
	m.state = stateUploading
	appendCrashLog(m.crashLogPath, "INSTALLATION FAILED: "+sanitizeCrashLogText(err.Error(), m.masterPhrase, m.wifiPass))
	return m, m.crashUploadCmd()
}

func (m model) crashUploadCmd() tea.Cmd {
	resultPath := m.crashLogPath + ".url"
	_ = os.Remove(resultPath)
	executable, execErr := os.Executable()
	if execErr != nil {
		executable = os.Args[0]
	}
	cmd := exec.Command(executable, "--upload-crash-log", m.crashLogPath, resultPath)
	return tea.ExecProcess(cmd, func(err error) tea.Msg {
		if err != nil {
			return uploadFinishedMsg{err: err}
		}
		data, readErr := os.ReadFile(resultPath)
		_ = os.Remove(resultPath)
		if readErr != nil {
			return uploadFinishedMsg{err: fmt.Errorf("upload completed but result URL could not be read: %w", readErr)}
		}
		return uploadFinishedMsg{url: strings.TrimSpace(string(data))}
	})
}

func uploadCrashLog(logPath, resultPath string) error {
	logData, err := os.ReadFile(logPath)
	if err != nil {
		return fmt.Errorf("cannot read crash log: %w", err)
	}
	if len(logData) == 0 {
		return fmt.Errorf("crash log is empty")
	}
	if len(logData) > crashLogMaxBytes {
		logData = logData[len(logData)-crashLogMaxBytes:]
		logData = append([]byte("[earlier log content truncated]\n"), logData...)
	}

	tempDir, err := os.MkdirTemp("/tmp", "bootstrapper-yubikey-ssh-*")
	if err != nil {
		return fmt.Errorf("cannot create temporary SSH directory: %w", err)
	}
	defer os.RemoveAll(tempDir)
	if err := os.Chmod(tempDir, 0700); err != nil {
		return fmt.Errorf("cannot secure temporary SSH directory: %w", err)
	}

	knownHostsPath := filepath.Join(tempDir, "known_hosts")
	if err := os.WriteFile(knownHostsPath, []byte(githubKnownHosts), 0600); err != nil {
		return fmt.Errorf("cannot write pinned GitHub host key: %w", err)
	}

	fmt.Println("WARNING: this diagnostic log will be publicly visible in withoutboat/nix-core.")
	fmt.Println("Connect your YubiKey. OpenSSH will retrieve its resident SSH credential.")
	fmt.Println("You may be asked for the FIDO2 PIN and to touch the YubiKey.")
	keygen := exec.Command("ssh-keygen", "-K")
	keygen.Dir = tempDir
	keygen.Stdin = os.Stdin
	keygen.Stdout = os.Stdout
	keygen.Stderr = os.Stderr
	if err := keygen.Run(); err != nil {
		return fmt.Errorf("could not retrieve resident SSH credential from YubiKey: %w", err)
	}

	entries, err := os.ReadDir(tempDir)
	if err != nil {
		return fmt.Errorf("cannot inspect retrieved SSH credential: %w", err)
	}
	identityPath := ""
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".pub") {
			continue
		}
		candidate := filepath.Join(tempDir, strings.TrimSuffix(entry.Name(), ".pub"))
		if _, statErr := os.Stat(candidate); statErr == nil {
			identityPath = candidate
			break
		}
	}
	if identityPath == "" {
		return fmt.Errorf("YubiKey did not provide a resident SSH key")
	}

	sshCommand := fmt.Sprintf("ssh -i %s -o IdentitiesOnly=yes -o UserKnownHostsFile=%s -o StrictHostKeyChecking=yes -o BatchMode=no", identityPath, knownHostsPath)
	gitEnv := append(os.Environ(), "GIT_SSH_COMMAND="+sshCommand)
	repoDir := filepath.Join(tempDir, "nix-core")
	if err := runInteractiveCommand("", gitEnv, "git", "clone", "--depth", "1", "git@github.com:withoutboat/nix-core.git", repoDir); err != nil {
		return fmt.Errorf("SSH clone of withoutboat/nix-core failed: %w", err)
	}

	stamp := time.Now().UTC().Format("2006-01-02T15-04-05.000000000Z")
	relativeLogPath := filepath.Join("tests", "bootstrap-crash-"+stamp+".txt")
	if err := os.MkdirAll(filepath.Join(repoDir, "tests"), 0755); err != nil {
		return fmt.Errorf("cannot create tests directory in nix-core clone: %w", err)
	}
	if err := os.WriteFile(filepath.Join(repoDir, relativeLogPath), logData, 0644); err != nil {
		return fmt.Errorf("cannot write crash log into nix-core clone: %w", err)
	}

	if err := runInteractiveCommand(repoDir, gitEnv, "git", "config", "user.name", "NixOS Bootstrapper"); err != nil {
		return err
	}
	if err := runInteractiveCommand(repoDir, gitEnv, "git", "config", "user.email", "bootstrapper@users.noreply.github.com"); err != nil {
		return err
	}
	if err := runInteractiveCommand(repoDir, gitEnv, "git", "add", relativeLogPath); err != nil {
		return fmt.Errorf("git add failed: %w", err)
	}
	if err := runInteractiveCommand(repoDir, gitEnv, "git", "commit", "-m", "chore: add bootstrapper crash log "+stamp); err != nil {
		return fmt.Errorf("git commit failed: %w", err)
	}
	if err := runInteractiveCommand(repoDir, gitEnv, "git", "push", "origin", "HEAD:main"); err != nil {
		fmt.Println("Push failed; syncing with the latest main branch and retrying once...")
		if pullErr := runInteractiveCommand(repoDir, gitEnv, "git", "pull", "--rebase", "origin", "main"); pullErr != nil {
			return fmt.Errorf("git push failed (%v) and rebase failed: %w", err, pullErr)
		}
		if retryErr := runInteractiveCommand(repoDir, gitEnv, "git", "push", "origin", "HEAD:main"); retryErr != nil {
			return fmt.Errorf("git push retry failed: %w", retryErr)
		}
	}

	url := "https://github.com/withoutboat/nix-core/blob/main/" + filepath.ToSlash(relativeLogPath)
	if err := os.WriteFile(resultPath, []byte(url), 0600); err != nil {
		return fmt.Errorf("log uploaded, but could not save result URL: %w", err)
	}
	fmt.Println("\nCrash log uploaded:")
	fmt.Println(url)
	return nil
}

func runInteractiveCommand(dir string, env []string, name string, args ...string) error {
	cmd := exec.Command(name, args...)
	if dir != "" {
		cmd.Dir = dir
	}
	cmd.Env = env
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}
