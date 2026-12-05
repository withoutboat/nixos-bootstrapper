package main

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/charmbracelet/bubbles/progress"
	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"golang.org/x/crypto/argon2"
)

var Version = "dev"
var BuildDate = "version 37 (Wi-Fi-gated self-update)"

var (
	titleStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("#00F5D4")).Bold(true).MarginLeft(2)
	statusStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("#FFF"))
	successStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("#00F5D4")).Bold(true)
	errorStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("#FF007F")).Bold(true)
	focusedStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("#00F5D4")).Bold(true)
	hostNameRE   = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)
)

type sessionState int

const (
	stateSelectHost sessionState = iota
	stateSelectDisk
	stateSelectEFI
	stateInputUsername
	stateInputPassphrase
	stateSelectWiFi
	stateInputWiFiPass
	stateDeploying
	stateFailed
	stateUploading
	stateUpdating
)

type installStep struct {
	name string
	log  string
}


type runtimeSpec struct {
	username   string
	cpu        string
	gpu        string
	nvidiaOpen bool
	wifiSSID   string
	wifiPass   string
}

type model struct {
	state         sessionState
	hosts         []string
	selectedHost  int
	disks         []string
	selectedDisk  int
	targetDisk    string
	efiPartitions []string
	selectedEFI   int
	targetEFIDisk string
	targetEFIRoot string
	wifis         []string
	selectedWiFi  int
	wifiSSID      string
	wifiPass      string
	wifiCredentialsRestored bool
	steps         []installStep
	currentStep   int
	progress      progress.Model
	textInput     textinput.Model
	username      string
	masterPhrase  string
	yubiSerial    string
	done          bool
	err           error
	logs          []string
	msgChan       chan tea.Msg
	shouldRestart bool
	newBinaryPath string
	nixCoreDir       string
	crashLogPath     string
	uploadURL        string
	uploadErr        error
}

type stepCompleteMsg int
type logMsg string
type successMsg struct{}
type errMsg struct{ err error }
type installStartedMsg struct{ ch chan tea.Msg }
type yubiEnrollRequestMsg struct {
	cmd      *exec.Cmd
	passFile string
	homeDir  string
}
type yubiEnrollFinishedMsg struct {
	err      error
	homeDir  string
}
type triggerRestartMsg struct{ binaryPath string }
type uploadFinishedMsg struct {
	url string
	err error
}

type hostsLoadedMsg struct {
	repoDir              string
	hosts                []string
}

func initialModel(restored hotReloadState) model {
	ti := textinput.New()
	ti.Placeholder = "Enter target username (e.g. vladimir)..."
	ti.Focus()
	crashLogPath := newCrashLogFile()

	return model{
		state:        stateSelectDisk,
		hosts:        nil,
		disks:        getAvailableDisks(),
		selectedHost: 0,
		steps: []installStep{
			{name: "Prepare workspace and clone repositories", log: "Pending..."},
			{name: "Validate YubiKey and extract serial", log: "Pending..."},
			{name: "Generate transient age key", log: "Pending..."},
			{name: "Generate runtime hardware configuration", log: "Pending..."},
			{name: "Evaluate selected host configuration", log: "Pending..."},
			{name: "Provision YubiKey challenge-response", log: "Pending..."},
			{name: "Partition and mount target disk", log: "Pending..."},
			{name: "Install NixOS and persist workspace", log: "Pending..."},
		},
		progress:  progress.New(progress.WithDefaultGradient()),
		textInput:     ti,
		wifiSSID:      restored.WiFiSSID,
		wifiPass:      restored.WiFiPass,
		wifiCredentialsRestored: restored.WiFiSSID != "",
		crashLogPath: crashLogPath,
		logs:          []string{fmt.Sprintf("System initialized (Build: %s). Please select target infrastructure profile.", BuildDate)},
	}
}

func (m model) Init() tea.Cmd { return textinput.Blink }

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd

	if m.state == stateUploading {
		switch msg := msg.(type) {
		case uploadFinishedMsg:
			m.state = stateFailed
			m.uploadURL = msg.url
			m.uploadErr = msg.err
			return m, nil
		}
		return m, nil
	}

	if m.state == stateFailed {
		switch msg := msg.(type) {
		case tea.KeyMsg:
			switch msg.String() {
			case "ctrl+c", "q", "Q":
				return m, tea.Quit
			case "r", "R":
				m.state = stateUpdating
				return m, selfUpdateAndRestartCmd()
			case "u", "U":
				m.uploadURL = ""
				m.uploadErr = nil
				m.state = stateUploading
				return m, m.crashUploadCmd()
			}
		}
		return m, nil
	}

	if m.state == stateUpdating {
		switch msg := msg.(type) {
		case triggerRestartMsg:
			m.shouldRestart = true
			m.newBinaryPath = msg.binaryPath
			return m, tea.Quit
		case errMsg:
			return m.beginCrashUpload(msg.err)
		}
		return m, nil
	}

	switch m.state {
	case stateSelectHost:
		switch msg := msg.(type) {
		case tea.KeyMsg:
			switch msg.String() {
			case "ctrl+c", "q":
				return m, tea.Quit
			case "up", "k":
				if m.selectedHost > 0 {
					m.selectedHost--
				}
			case "down", "j":
				if m.selectedHost < len(m.hosts)-1 {
					m.selectedHost++
				}
			case "enter":
				if len(m.hosts) == 0 || m.selectedHost < 0 || m.selectedHost >= len(m.hosts) {
					m.err = fmt.Errorf("no valid hosts available from nix-core/hosts")
					m.state = stateFailed
					return m, nil
				}
				selectedHost := m.hosts[m.selectedHost]
				if err := validateHostName(selectedHost); err != nil {
					m.err = err
					m.state = stateFailed
					return m, nil
				}
				m.state = stateDeploying
				m.currentStep = 1
				m.addLog(fmt.Sprintf("🎯 Profile target set: %s. Starting disk installation...", m.hosts[m.selectedHost]))
				return m, tea.Batch(m.progress.SetPercent(float64(1)/float64(len(m.steps))), m.runStep(1))
			}
		}

	case stateSelectDisk:
		switch msg := msg.(type) {
		case tea.KeyMsg:
			switch msg.String() {
			case "ctrl+c", "q":
				return m, tea.Quit
			case "up", "k":
				if m.selectedDisk > 0 {
					m.selectedDisk--
				}
			case "down", "j":
				if m.selectedDisk < len(m.disks)-1 {
					m.selectedDisk++
				}
			case "enter":
				if len(m.disks) == 0 || m.selectedDisk < 0 || m.selectedDisk >= len(m.disks) {
					m.err = fmt.Errorf("no suitable disks found for installation")
					m.state = stateFailed
					return m, nil
				}
				m.targetDisk = strings.Split(m.disks[m.selectedDisk], " ")[0]
				m.efiPartitions = getEFIPartitions()
				m.efiPartitions = append(m.efiPartitions, "Create New EFI Partition (1GB)")
				m.selectedEFI = 0
				m.state = stateSelectEFI
				m.addLog(fmt.Sprintf("💾 Target disk set: %s. Awaiting EFI selection...", m.targetDisk))
				return m, nil
			}
		}

	case stateSelectEFI:
		switch msg := msg.(type) {
		case tea.KeyMsg:
			switch msg.String() {
			case "ctrl+c", "q":
				return m, tea.Quit
			case "up", "k":
				if m.selectedEFI > 0 {
					m.selectedEFI--
				}
			case "down", "j":
				if m.selectedEFI < len(m.efiPartitions)-1 {
					m.selectedEFI++
				}
			case "enter":
				selection := m.efiPartitions[m.selectedEFI]
				if strings.Contains(selection, "Create New EFI Partition") {
					m.targetEFIDisk = ""
					m.targetEFIRoot = ""
					m.addLog("💿 EFI Choice: Will create new EFI partition on target disk.")
				} else {
					targetEFIDisk, targetEFIRoot, err := parseEFISelection(selection)
					if err != nil {
						m.err = err
						m.state = stateFailed
						return m, nil
					}
					m.targetEFIDisk = targetEFIDisk
					m.targetEFIRoot = targetEFIRoot
					m.addLog(fmt.Sprintf("💿 EFI Choice: Using existing partition -> %s", m.targetEFIDisk))
				}
				m.state = stateInputUsername
				m.textInput.Reset()
				m.textInput.Placeholder = "Enter target username (e.g. vladimir)..."
				m.textInput.EchoMode = textinput.EchoNormal
				m.textInput.Focus()
				return m, nil
			}
		}

	case stateInputUsername:
		switch msg := msg.(type) {
		case tea.KeyMsg:
			switch msg.String() {
			case "ctrl+c", "q":
				return m, tea.Quit
			case "enter":
				m.username = strings.TrimSpace(m.textInput.Value())
				if m.username == "" {
					m.err = fmt.Errorf("username cannot be empty")
					m.state = stateFailed
					return m, nil
				}
				m.state = stateInputPassphrase
				m.textInput.Reset()
				m.textInput.Placeholder = "Enter your secure master passphrase..."
				m.textInput.EchoMode = textinput.EchoNormal
				m.textInput.Focus()
				m.addLog(fmt.Sprintf("👤 Username registered: %s. Awaiting crypto authority validation...", m.username))
				return m, nil
			}
		}
		m.textInput, cmd = m.textInput.Update(msg)
		return m, cmd

	case stateInputPassphrase:
		switch msg := msg.(type) {
		case tea.KeyMsg:
			switch msg.String() {
			case "ctrl+c", "q":
				return m, tea.Quit
			case "enter":
				m.masterPhrase = m.textInput.Value()
				if err := validateMasterPassphrase(m.masterPhrase); err != nil {
					m.err = err
					m.state = stateFailed
					return m, nil
				}
				if m.wifiCredentialsRestored {
					m.state = stateDeploying
					m.addLog("🔐 Reusing Wi-Fi credentials from the previous hot-reload session.")
					return m, m.runStep(0)
				}
				m.wifis = getWiFiNetworks()
				if len(m.wifis) == 0 {
					m.wifis = []string{"Manual Entry"}
				}
				m.state = stateSelectWiFi
				m.addLog("🚀 Crypto signature confirmed. Scanning Wi-Fi networks...")
				return m, nil
			}
		}
		m.textInput, cmd = m.textInput.Update(msg)
		return m, cmd

	case stateSelectWiFi:
		switch msg := msg.(type) {
		case tea.KeyMsg:
			switch msg.String() {
			case "ctrl+c", "q":
				return m, tea.Quit
			case "up", "k":
				if m.selectedWiFi > 0 {
					m.selectedWiFi--
				}
			case "down", "j":
				if m.selectedWiFi < len(m.wifis)-1 {
					m.selectedWiFi++
				}
			case "enter":
				m.wifiSSID = m.wifis[m.selectedWiFi]
				m.state = stateInputWiFiPass
				m.textInput.Reset()
				if m.wifiSSID == "Manual Entry" {
					m.textInput.Placeholder = "Type SSID manually..."
					m.textInput.EchoMode = textinput.EchoNormal
				} else {
					m.textInput.Placeholder = fmt.Sprintf("Enter Wi-Fi Password for '%s'...", m.wifiSSID)
					m.textInput.EchoMode = textinput.EchoNormal
				}
				m.textInput.Focus()
				return m, nil
			}
		}

	case stateInputWiFiPass:
		switch msg := msg.(type) {
		case tea.KeyMsg:
			switch msg.String() {
			case "ctrl+c", "q":
				return m, tea.Quit
			case "enter":
				if m.wifiSSID == "Manual Entry" {
					m.wifiSSID = strings.TrimSpace(m.textInput.Value())
					m.textInput.Reset()
					m.textInput.Placeholder = fmt.Sprintf("Enter Wi-Fi Password for '%s'...", m.wifiSSID)
					m.textInput.EchoMode = textinput.EchoNormal
					return m, nil
				}
				m.wifiPass = m.textInput.Value()
				m.state = stateDeploying
				m.addLog("🌐 Network details registered. Initiating deployment sequence...")
				return m, m.runStep(0)
			}
		}
		m.textInput, cmd = m.textInput.Update(msg)
		return m, cmd

	case stateDeploying:
		switch msg := msg.(type) {
		case triggerRestartMsg:
			m.shouldRestart = true
			m.newBinaryPath = msg.binaryPath
			return m, tea.Quit
		case tea.KeyMsg:
			if msg.String() == "ctrl+c" || msg.String() == "q" {
				return m, tea.Quit
			}
		case installStartedMsg:
			m.msgChan = msg.ch
			return m, checkMsgChannel(m.msgChan)
		case yubiEnrollRequestMsg:
			return m, tea.ExecProcess(msg.cmd, func(err error) tea.Msg {
				_ = os.Remove(msg.passFile)
				return yubiEnrollFinishedMsg{
					err: err, homeDir: msg.homeDir,
				}
			})
		case yubiEnrollFinishedMsg:
			if msg.err != nil {
				return m.beginCrashUpload(fmt.Errorf("failed to enroll YubiKey for LUKS unlock: %w", msg.err))
			}
			appendCrashLog(m.crashLogPath, "✅ YubiKey enrolled to LUKS successfully.")
			m.addLog("✅ YubiKey enrolled to LUKS successfully.")
			m.addLog("⏳ Awaiting YubiKey touch to generate U2F mapping...")
			return m, m.finishInstallCmd(msg.homeDir)
		case hostsLoadedMsg:
			if len(msg.hosts) == 0 {
				_ = os.RemoveAll(filepath.Dir(msg.repoDir))
				m.err = fmt.Errorf("nix-core/hosts contains no selectable host directories")
				m.state = stateFailed
				return m, nil
			}
			m.nixCoreDir = msg.repoDir
			m.hosts = msg.hosts
			m.selectedHost = 0
			m.state = stateSelectHost
			m.addLog(fmt.Sprintf("📦 Loaded %d host profiles from nix-core/hosts.", len(msg.hosts)))
			return m, nil
		case logMsg:
			cleanLine := strings.TrimSpace(string(msg))
			if cleanLine != "" {
				if m.currentStep < len(m.steps) {
					m.steps[m.currentStep].log = cleanLine
				}
				m.addLog(cleanLine)
			}
			if m.msgChan != nil {
				return m, checkMsgChannel(m.msgChan)
			}
			return m, nil
		case stepCompleteMsg:
			nextStep := int(msg) + 1
			m.currentStep = nextStep
			pct := float64(nextStep) / float64(len(m.steps))
			if nextStep >= len(m.steps) {
				m.done = true
				return m, m.progress.SetPercent(1.0)
			}
			return m, tea.Batch(m.progress.SetPercent(pct), m.runStep(nextStep))
		case errMsg:
			return m.beginCrashUpload(msg.err)
		case progress.FrameMsg:
			progressModel, cmd := m.progress.Update(msg)
			m.progress = progressModel.(progress.Model)
			return m, cmd
		}
	}

	return m, cmd
}

func (m model) View() string {
	var s strings.Builder
	if m.state == stateFailed {
		s.WriteString("\n" + titleStyle.Render(fmt.Sprintf("NixOS Bootstrapper (%s)", BuildDate)) + "\n\n")
		s.WriteString(errorStyle.Render("❌ DEPLOYMENT CRASHED!") + "\n\n")
		s.WriteString(fmt.Sprintf("Reason:\n%v\n\n", errorStyle.Render(m.err.Error())))
		s.WriteString("───────────────────────────────────────────────────────────\n")
		s.WriteString("Actions Available:\n")
		s.WriteString(" [ " + focusedStyle.Render("R") + " ] Hot-reload runner using latest GitHub release\n")
		s.WriteString(" [ " + focusedStyle.Render("U") + " ] Retry crash-log upload using YubiKey\n")
		s.WriteString(" [ " + errorStyle.Render("Q") + " ] Terminate deployment process\n")
		if m.uploadURL != "" {
			s.WriteString(successStyle.Render("Crash log uploaded: "+m.uploadURL) + "\n")
		} else if m.uploadErr != nil {
			s.WriteString(errorStyle.Render("Crash-log upload failed: "+m.uploadErr.Error()) + "\n")
		}
		s.WriteString("───────────────────────────────────────────────────────────\n\n")
		s.WriteString("📋 Last Runtime Logs:\n")
		for _, log := range m.logs {
			s.WriteString(" " + log + "\n")
		}
		return s.String()
	}
	if m.state == stateUpdating {
		s.WriteString("\n" + titleStyle.Render(fmt.Sprintf("NixOS Bootstrapper (%s)", BuildDate)) + "\n\n")
		s.WriteString("⏳ " + focusedStyle.Render("Hot-reloading runtime environment on the fly...") + "\n\n")
		s.WriteString(" • Querying GitHub Releases API (fetching latest production asset)...\n")
		s.WriteString(" • Extracting tar.gz bundle into volatile memory sandbox (/tmp)...\n")
		s.WriteString(" • Swapping current runtime lifecycle via atomic syscall.Exec...\n\n")
		s.WriteString(" Please maintain ecosystem power. This transition will conclude in moments.")
		return s.String()
	}

	s.WriteString("\n" + titleStyle.Render(fmt.Sprintf("NixOS Bootstrapper (%s)", BuildDate)) + "\n\n")
	if m.state == stateSelectHost {
		s.WriteString(" Select Target Host Architecture Profile:\n")
		for i, host := range m.hosts {
			if m.selectedHost == i {
				s.WriteString(focusedStyle.Render(fmt.Sprintf("  ➔  %s\n", host)))
			} else {
				s.WriteString(fmt.Sprintf("      %s\n", host))
			}
		}
		s.WriteString("\n [ Navigation: Up/Down or J/K • Selection: Enter ]\n\n")
	}
	if m.state == stateSelectDisk {
		s.WriteString(errorStyle.Render(" WARNING: SELECTED DISK WILL BE COMPLETELY WIPED!\n"))
		s.WriteString(" Select Target Installation Disk:\n")
		if len(m.disks) == 0 {
			s.WriteString(errorStyle.Render("  No suitable disks found. Check the connected storage devices.\n"))
		}
		for i, disk := range m.disks {
			if m.selectedDisk == i {
				s.WriteString(focusedStyle.Render(fmt.Sprintf("  ➔  %s\n", disk)))
			} else {
				s.WriteString(fmt.Sprintf("      %s\n", disk))
			}
		}
		s.WriteString("\n [ Navigation: Up/Down or J/K • Selection: Enter ]\n\n")
	}
	if m.state == stateSelectEFI {
		s.WriteString(" Select EFI Boot Partition:\n")
		for i, efi := range m.efiPartitions {
			if m.selectedEFI == i {
				s.WriteString(focusedStyle.Render(fmt.Sprintf("  ➔  %s\n", efi)))
			} else {
				s.WriteString(fmt.Sprintf("      %s\n", efi))
			}
		}
		s.WriteString("\n [ Navigation: Up/Down or J/K • Selection: Enter ]\n\n")
	}
	if m.state == stateInputUsername {
		s.WriteString(fmt.Sprintf("👤 TARGET USERNAME: %s\n\n", m.textInput.View()))
	}
	if m.state == stateInputPassphrase {
		s.WriteString(fmt.Sprintf("🔑 MASTER PASSPHRASE: %s\n\n", m.textInput.View()))
	}
	if m.state == stateSelectWiFi {
		s.WriteString("📶 Select Wi-Fi Network:\n")
		for i, wifi := range m.wifis {
			if m.selectedWiFi == i {
				s.WriteString(focusedStyle.Render(fmt.Sprintf("  ➔  %s\n", wifi)))
			} else {
				s.WriteString(fmt.Sprintf("      %s\n", wifi))
			}
		}
		s.WriteString("\n [ Navigation: Up/Down or J/K • Selection: Enter ]\n\n")
	}
	if m.state == stateInputWiFiPass {
		s.WriteString(fmt.Sprintf("🔑 ENTER PASSWORD FOR '%s':\n%s\n\n", m.wifiSSID, m.textInput.View()))
	}
	if m.state == stateDeploying || m.done {
		for i, step := range m.steps {
			if i < m.currentStep {
				s.WriteString(fmt.Sprintf("  [✓] %s\n", step.name))
			} else if i == m.currentStep && !m.done {
				s.WriteString(fmt.Sprintf("  [➔] %s — %s\n", step.name, statusStyle.Render(step.log)))
			} else {
				s.WriteString(fmt.Sprintf("  [ ] %s\n", step.name))
			}
		}
		s.WriteString("\n " + m.progress.View() + "\n\n")
	}
	if len(m.logs) > 0 {
		s.WriteString("📝 Security Infrastructure Logs:\n")
		s.WriteString("--------------------------------------------------\n")
		for _, log := range m.logs {
			s.WriteString(" " + log + "\n")
		}
		s.WriteString("--------------------------------------------------\n")
	}
	if m.done {
		s.WriteString("\n" + successStyle.Render("✨ Finished! Profile targets successfully committed. Rebooting ecosystem...") + "\n")
	}
	return s.String()
}

func checkMsgChannel(ch chan tea.Msg) tea.Cmd { return func() tea.Msg { return <-ch } }

func selfUpdateAndRestartCmd() tea.Cmd {
 return func() tea.Msg {
  binaryPath, _, updated, err := downloadLatestReleaseBinary(true)
  if err != nil { return errMsg{err: fmt.Errorf("failed to update from latest GitHub release: %w", err)} }
  if !updated { return errMsg{err: fmt.Errorf("latest release is already running")} }
  return triggerRestartMsg{binaryPath: binaryPath}
 }
}

func containsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}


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

// runNixPreflight validates the selected host and builds its system closure without
// touching the target disk. The same function is used by installation and --check.
func nixPreflightChecks(host string) []nixCheckCommand {
	systemAttr := fmt.Sprintf(".#nixosConfigurations.%s.config.system.build.toplevel", host)
	return []nixCheckCommand{
		{
			name: "selected system derivation evaluation",
			args: []string{"eval", "--raw", systemAttr + ".drvPath", "--no-write-lock-file", "--show-trace"},
		},
	}
}

// runNixPreflight performs a fast evaluation-only check for the selected host.
// The actual system closure is built once by nixos-install.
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

	overrides := []string{
		"--override-input", "nix-home", "path:/root/nix/nix-home",
		"--override-input", "nix-home/nix-neovim", "path:/root/nix/nix-neovim",
		"--override-input", "nix-home/nix-hyprland", "path:/root/nix/nix-hyprland",
	}
	// Do not build the system closure here: nixos-install performs that build
	// immediately afterwards. Keeping both operations duplicated made preflight
	// take as long as installation while providing no additional validation.
	checks := nixPreflightChecks(host)

	for _, check := range checks {
		checkStarted := time.Now()
		args := append(append([]string{}, check.args...), overrides...)
		cmd := exec.Command("nix", args...)
		cmd.Dir = repoDir
		cmd.Env = append(os.Environ(),
			"SOPS_AGE_KEY_FILE="+ageKeyPath,
			"GIT_CONFIG_COUNT=1",
			"GIT_CONFIG_KEY_0=safe.directory",
			"GIT_CONFIG_VALUE_0=*",
		)
		output, err := cmd.CombinedOutput()
		elapsed := time.Since(checkStarted).Round(time.Millisecond)
		if logPath != "" {
			appendCrashLog(logPath, fmt.Sprintf("🧪 Nix preflight: %s completed in %s", check.name, elapsed))
			if len(output) > 0 {
				appendCrashLog(logPath, string(output))
			}
		}
		if err != nil {
			return fmt.Errorf("Nix preflight failed during %s after %s: %w\n%s", check.name, elapsed, err, strings.TrimSpace(string(output)))
		}
	}
	return nil
}

func (m *model) runStep(stepIdx int) tea.Cmd {
	return func() tea.Msg {
		stepStarted := time.Now()
		stepName := fmt.Sprintf("step %d", stepIdx)
		if stepIdx >= 0 && stepIdx < len(m.steps) {
			stepName = m.steps[stepIdx].name
		}
		defer func() {
			appendCrashLog(m.crashLogPath, fmt.Sprintf("⏱ Step %d (%s) finished in %s", stepIdx, stepName, time.Since(stepStarted).Round(time.Millisecond)))
		}()
		switch stepIdx {
		case 0:
			requiredTools := []string{"ykman", "pamu2fcfg", "systemd-cryptenroll", "git"}
			for _, requiredTool := range requiredTools {
				if _, err := exec.LookPath(requiredTool); err != nil {
					return errMsg{err: fmt.Errorf("required installer tool missing or inaccessible: %s (%v)", requiredTool, err)}
				}
			}
			exec.Command("nmcli", "radio", "wifi", "on").Run()
			if m.wifiSSID != "Manual Entry" && m.wifiSSID != "" {
				if out, err := exec.Command("nmcli", "dev", "wifi", "connect", m.wifiSSID, "password", m.wifiPass).CombinedOutput(); err != nil {
					return errMsg{err: fmt.Errorf("wifi connection failed: %v\nOutput: %s", err, string(out))}
				}
			}

			// Check for updates only after NetworkManager has connected Wi-Fi.
			// Update failures are non-fatal: the installer must remain usable offline.
			appendCrashLog(m.crashLogPath, "[UPDATE] Checking for a newer bootstrapper release after Wi-Fi setup.")
			binaryPath, latest, updated, updateErr := downloadLatestReleaseBinary(false)
			if updateErr != nil {
				appendCrashLog(m.crashLogPath, fmt.Sprintf("[UPDATE] Release check failed; continuing with current version: %v", updateErr))
			} else if updated {
				appendCrashLog(m.crashLogPath, fmt.Sprintf("[UPDATE] Verified release %s; restarting bootstrapper.", latest))
				return triggerRestartMsg{binaryPath: binaryPath}
			} else {
				appendCrashLog(m.crashLogPath, fmt.Sprintf("[UPDATE] Bootstrapper is up to date (%s).", latest))
			}

			workspaceDir := "/root/nix"
			if err := os.RemoveAll(workspaceDir); err != nil {
				return errMsg{err: fmt.Errorf("failed to reset workspace %s: %w", workspaceDir, err)}
			}
			if err := os.MkdirAll(workspaceDir, 0755); err != nil {
				return errMsg{err: fmt.Errorf("failed to create workspace %s: %w", workspaceDir, err)}
			}
			repositories := []string{"nix-core", "nix-home", "nix-neovim", "nix-hyprland"}
			for _, repository := range repositories {
				repoPath := filepath.Join(workspaceDir, repository)
				repoURL := fmt.Sprintf("https://github.com/withoutboat/%s.git", repository)
				cloneStarted := time.Now()
				cloneCmd := exec.Command("git", "clone", "--depth", "1", "--single-branch", "--no-tags", repoURL, repoPath)
				if out, err := cloneCmd.CombinedOutput(); err != nil {
					return errMsg{err: fmt.Errorf("failed to shallow-clone %s into %s: %w\nOutput: %s", repository, repoPath, err, string(out))}
				}
				appendCrashLog(m.crashLogPath, fmt.Sprintf("⏱ Cloned %s in %s", repository, time.Since(cloneStarted).Round(time.Millisecond)))
				revision, err := exec.Command("git", "-C", repoPath, "rev-parse", "HEAD").CombinedOutput()
				if err != nil {
					return errMsg{err: fmt.Errorf("failed to resolve %s clone revision: %w\nOutput: %s", repository, err, string(revision))}
				}
				appendCrashLog(m.crashLogPath, fmt.Sprintf("📌 Cloned %s at %s", repository, strings.TrimSpace(string(revision))))
			}
			repoDir := filepath.Join(workspaceDir, "nix-core")

			hosts, err := discoverHosts(repoDir)
			if err != nil {
				return errMsg{err: fmt.Errorf("failed to discover hosts in nix-core: %w", err)}
			}
			return hostsLoadedMsg{repoDir: repoDir, hosts: hosts}
		case 6:
			// Encryption is a hard installation invariant. Validate again here,
			// immediately before the first destructive operation, so no alternate
			// state transition can wipe or install to an unencrypted target.
			if err := validateMasterPassphrase(m.masterPhrase); err != nil {
				return errMsg{err: fmt.Errorf("refusing to prepare target disk without a valid LUKS passphrase: %w", err)}
			}
			if strings.TrimSpace(m.targetDisk) == "" {
				return errMsg{err: fmt.Errorf("refusing encrypted installation: target disk is not selected")}
			}
			disk := m.targetDisk
			if m.targetEFIDisk != "" {
				efiRoot := m.targetEFIRoot
				if efiRoot == "" {
					efiRoot = getPartitionParentDisk(m.targetEFIDisk)
				}
				if efiRoot != "" && efiRoot == disk {
					return errMsg{err: fmt.Errorf("selected existing efi partition %s resides on target disk %s; refusing to wipe the disk containing the selected efi", m.targetEFIDisk, disk)}
				}
			}
			exec.Command("umount", "-R", "/mnt").Run()
			exec.Command("umount", "-l", "/mnt").Run()
			exec.Command("swapoff", "-a").Run()
			exec.Command("cryptsetup", "close", "cryptroot").Run()
			exec.Command("dmsetup", "remove", "-f", "cryptroot").Run()
			if out, err := exec.Command("sgdisk", "-Z", disk).CombinedOutput(); err != nil {
				return errMsg{err: fmt.Errorf("failed to wipe target disk: %v\nOutput: %s", err, string(out))}
			}
			rootPartNum, bootPartNum := "1", ""
			if m.targetEFIDisk == "" {
				rootPartNum, bootPartNum = "2", "1"
				if out, err := exec.Command("sgdisk", "-n", bootPartNum+":0:+1G", "-t", bootPartNum+":ef00", "-c", bootPartNum+":boot", disk).CombinedOutput(); err != nil {
					return errMsg{err: fmt.Errorf("failed to create boot partition: %v\nOutput: %s", err, string(out))}
				}
				bootPart := partitionPath(disk, bootPartNum)
				if out, err := exec.Command("mkfs.fat", "-F", "32", "-n", "boot", bootPart).CombinedOutput(); err != nil {
					return errMsg{err: fmt.Errorf("failed to format boot partition (fat32): %v\nOutput: %s", err, string(out))}
				}
			}
			if out, err := exec.Command("sgdisk", "-n", rootPartNum+":0:0", "-t", rootPartNum+":8300", "-c", rootPartNum+":disk-main-luks-setup", disk).CombinedOutput(); err != nil {
				return errMsg{err: fmt.Errorf("failed to create root partition: %v\nOutput: %s", err, string(out))}
			}
			exec.Command("partprobe", disk).Run()
			time.Sleep(2 * time.Second)
			rootPart := partitionPath(disk, rootPartNum)
			exec.Command("wipefs", "-a", rootPart).Run()
			time.Sleep(1 * time.Second)
			luksFormatCmd := exec.Command("cryptsetup", "luksFormat", "--type", "luks2", "--batch-mode", rootPart, "--key-file", "-")
			luksFormatCmd.Stdin = strings.NewReader(m.masterPhrase)
			if out, err := luksFormatCmd.CombinedOutput(); err != nil {
				return errMsg{err: fmt.Errorf("failed to format LUKS container: %v\nOutput: %s", err, string(out))}
			}
			luksOpenCmd := exec.Command("cryptsetup", "open", "--key-file", "-", rootPart, "cryptroot")
			luksOpenCmd.Stdin = strings.NewReader(m.masterPhrase)
			if out, err := luksOpenCmd.CombinedOutput(); err != nil {
				return errMsg{err: fmt.Errorf("failed to open LUKS container: %v\nOutput: %s", err, string(out))}
			}
			if err := verifyEncryptedRoot(rootPart); err != nil {
				return errMsg{err: fmt.Errorf("refusing to continue without an active LUKS root: %w", err)}
			}
			if out, err := exec.Command("mkfs.ext4", "-F", "-L", "nixos", "/dev/mapper/cryptroot").CombinedOutput(); err != nil {
				return errMsg{err: fmt.Errorf("failed to format cryptroot (ext4): %v\nOutput: %s", err, string(out))}
			}
			exec.Command("udevadm", "settle").Run()
			if out, err := exec.Command("mount", "/dev/mapper/cryptroot", "/mnt").CombinedOutput(); err != nil {
				return errMsg{err: fmt.Errorf("failed to mount decrypted root: %v\nOutput: %s", err, string(out))}
			}
			if err := verifyEncryptedMount(); err != nil {
				return errMsg{err: fmt.Errorf("refusing to continue: /mnt is not backed by the encrypted LUKS root: %w", err)}
			}
			if m.targetEFIDisk == "" {
				bootPart := partitionPath(disk, bootPartNum)
				exec.Command("mkdir", "-p", "/mnt/efi").Run()
				if out, err := exec.Command("mount", bootPart, "/mnt/efi").CombinedOutput(); err != nil {
					return errMsg{err: fmt.Errorf("failed to mount EFI: %v\nOutput: %s", err, string(out))}
				}
			} else {
				exec.Command("mkdir", "-p", "/mnt/efi").Run()
				exec.Command("umount", m.targetEFIDisk).Run()
				if out, err := exec.Command("mount", m.targetEFIDisk, "/mnt/efi").CombinedOutput(); err != nil {
					return errMsg{err: fmt.Errorf("failed to mount existing efi to /mnt/efi: %v\nOutput: %s", err, string(out))}
				}
			}
			if out, err := exec.Command("sgdisk", "-c", rootPartNum+":disk-main-luks", disk).CombinedOutput(); err != nil {
				return errMsg{err: fmt.Errorf("failed to set final partlabel: %v\nOutput: %s", err, string(out))}
			}
			exec.Command("partprobe", disk).Run()
			return stepCompleteMsg(stepIdx)
		case 1:
			cmd := exec.Command("ykman", "list")
			out, err := cmd.CombinedOutput()
			if err != nil {
				return errMsg{err: fmt.Errorf("hardware token authentication missing: %v\nOutput: %s", err, string(out))}
			}
			fields := strings.Fields(string(out))
			for i, field := range fields {
				if field == "Serial:" && i+1 < len(fields) {
					m.yubiSerial = fields[i+1]
				}
			}
			if m.yubiSerial == "" {
				return errMsg{err: fmt.Errorf("failed to extract YubiKey serial from ykman output: %q", strings.TrimSpace(string(out)))}
			}
			return stepCompleteMsg(stepIdx)
		case 2:
			salt := []byte("yubikey-salt-" + m.yubiSerial)
			rawKey := argon2.IDKey([]byte(m.masterPhrase), salt, 3, 64*1024, 4, 64)
			hashed := sha256.Sum256(rawKey)
			ageKeyContent := fmt.Sprintf("# Transient System Deployment Key\nAGE-SECRET-KEY-1%x\n", hashed)
			if err := os.WriteFile("/tmp/age.key", []byte(ageKeyContent), 0600); err != nil {
				return errMsg{err: fmt.Errorf("failed to drop transient age target into RAM sandbox: %v", err)}
			}
			return stepCompleteMsg(stepIdx)
		case 4:
			if err := commitDeploymentConfiguration(m.nixCoreDir, m.hosts[m.selectedHost]); err != nil {
				return errMsg{err: err}
			}
			if err := runNixPreflight(m.nixCoreDir, m.hosts[m.selectedHost], "/tmp/age.key", m.crashLogPath); err != nil {
				return errMsg{err: err}
			}
			return stepCompleteMsg(stepIdx)
		case 5:
			out, err := exec.Command("ykman", "otp", "chalresp", "--generate", "2", "-f").CombinedOutput()
			if err != nil {
				return errMsg{err: fmt.Errorf("failed to program hardware token slots: %v\nOutput: %s", err, string(out))}
			}
			return stepCompleteMsg(stepIdx)
		case 3:
			hostPaths, err := ensureHostPaths(m.nixCoreDir, m.hosts[m.selectedHost])
			if err != nil {
				return errMsg{err: err}
			}
			out, err := exec.Command("nixos-generate-config", "--no-filesystems", "--show-hardware-config").CombinedOutput()
			if err != nil {
				return errMsg{err: fmt.Errorf("hardware topology inspection failed: %v\nOutput: %s", err, string(out))}
			}
			efiDevice := "/dev/disk/by-partlabel/boot"
			if m.targetEFIDisk != "" {
				uuid, uuidErr := exec.Command("blkid", "-s", "UUID", "-o", "value", m.targetEFIDisk).CombinedOutput()
				if uuidErr != nil || strings.TrimSpace(string(uuid)) == "" {
					return errMsg{err: fmt.Errorf("failed to resolve UUID for selected EFI partition %s: %v\nOutput: %s", m.targetEFIDisk, uuidErr, string(uuid))}
				}
				efiDevice = filepath.Join("/dev/disk/by-uuid", strings.TrimSpace(string(uuid)))
			}
			configStr, err := appendTargetFilesystemConfiguration(string(out), efiDevice)
			if err != nil {
				return errMsg{err: err}
			}
			cpuProfile := detectCPU()
			gpuProfile := detectGPU()
			nvidiaOpen := isNvidiaOpenCapable()
			intelID, nvidiaID := getBusIDs()
			hardwareFile := hostPaths.Hardware
			if err := os.WriteFile(hardwareFile, []byte(configStr), 0644); err != nil {
				return errMsg{err: fmt.Errorf("failed writing host hardware config %s: %w", hardwareFile, err)}
			}
			runtimeConfig := renderRuntimeConfiguration(runtimeSpec{
				username:   m.username,
				cpu:        cpuProfile,
				gpu:        gpuProfile,
				nvidiaOpen: nvidiaOpen,
				wifiSSID:   m.wifiSSID,
				wifiPass:   m.wifiPass,
			}, intelID, nvidiaID)
			if err := os.WriteFile(hostPaths.Configuration, []byte(runtimeConfig), 0644); err != nil {
				return errMsg{err: fmt.Errorf("failed writing host configuration %s: %w", hostPaths.Configuration, err)}
			}
			return stepCompleteMsg(stepIdx)
		case 7:
			// Re-verify the live mapper and /mnt mount immediately before any
			// target writes and before invoking nixos-install.
			if err := verifyEncryptedMount(); err != nil {
				return errMsg{err: fmt.Errorf("refusing to run nixos-install without an encrypted root mounted at /mnt: %w", err)}
			}
			userHomeDir := fmt.Sprintf("/mnt/home/%s", m.username)
			workspaceDir := filepath.Dir(m.nixCoreDir)
			persistedWorkspace := filepath.Join(userHomeDir, "nix")
			if m.nixCoreDir == "" {
				return errMsg{err: fmt.Errorf("nix-core repository is unavailable; host discovery must complete before deployment")}
			}
			hostPaths, err := ensureHostPaths(m.nixCoreDir, m.hosts[m.selectedHost])
			if err != nil {
				return errMsg{err: err}
			}
			for _, requiredPath := range []string{hostPaths.Default, hostPaths.Hardware, hostPaths.Configuration} {
				if _, err := os.Stat(requiredPath); err != nil {
					return errMsg{err: fmt.Errorf("required host file missing from deployment repository: %s (%v)", requiredPath, err)}
				}
			}

			gitDir := func(args ...string) *exec.Cmd {
				return exec.Command("git", append([]string{"-C", m.nixCoreDir}, args...)...)
			}
			commit, err := gitDir("rev-parse", "HEAD").CombinedOutput()
			if err != nil {
				return errMsg{err: fmt.Errorf("failed to resolve deployment repository commit: %v\nOutput: %s", err, string(commit))}
			}
			trackedFiles, err := gitDir("ls-tree", "-r", "--name-only", "HEAD").CombinedOutput()
			if err != nil {
				return errMsg{err: fmt.Errorf("failed to inspect deployment Git tree: %v\nOutput: %s", err, string(trackedFiles))}
			}
			tracked := strings.Split(strings.TrimSpace(string(trackedFiles)), "\n")
			requiredTrackedPaths := []string{
				"flake.nix",
				filepath.ToSlash(filepath.Join("hosts", m.hosts[m.selectedHost], "default.nix")),
				filepath.ToSlash(filepath.Join("hosts", m.hosts[m.selectedHost], "hardware.nix")),
				filepath.ToSlash(filepath.Join("hosts", m.hosts[m.selectedHost], "configuration.nix")),
			}
			for _, requiredPath := range requiredTrackedPaths {
				if !containsString(tracked, requiredPath) {
					return errMsg{err: fmt.Errorf("deployment Git commit %s does not contain required path %s", strings.TrimSpace(string(commit)), requiredPath)}
				}
			}

			if err := os.MkdirAll(userHomeDir, 0755); err != nil {
				return errMsg{err: fmt.Errorf("failed to create target user home: %w", err)}
			}
			copyStarted := time.Now()
			if out, err := exec.Command("cp", "-a", workspaceDir, persistedWorkspace).CombinedOutput(); err != nil {
				return errMsg{err: fmt.Errorf("failed to persist Nix workspace to %s: %v\nOutput: %s", persistedWorkspace, err, string(out))}
			}
			appendCrashLog(m.crashLogPath, fmt.Sprintf("⏱ Persisted Nix workspace copy in %s", time.Since(copyStarted).Round(time.Millisecond)))
			chownStarted := time.Now()
			if out, err := exec.Command("chown", "-R", "1000:100", persistedWorkspace).CombinedOutput(); err != nil {
				return errMsg{err: fmt.Errorf("failed to set ownership on %s: %v\nOutput: %s", persistedWorkspace, err, string(out))}
			}
			appendCrashLog(m.crashLogPath, fmt.Sprintf("⏱ Changed workspace ownership in %s", time.Since(chownStarted).Round(time.Millisecond)))
			appendCrashLog(m.crashLogPath, fmt.Sprintf("📌 Persisted Nix workspace: %s (nix-core deployment commit %s)", persistedWorkspace, strings.TrimSpace(string(commit))))
			// The installer reads its source from the live workspace, not this
			// persisted copy. A global sync here flushes unrelated filesystems too;
			// normal filesystem writeback is sufficient for this non-critical cache.
			targetFlake := fmt.Sprintf("%s#%s", m.nixCoreDir, m.hosts[m.selectedHost])

			cmd := exec.Command("nixos-install",
				"--root", "/mnt",
				"--flake", targetFlake,
				"--override-input", "nix-home", "path:/root/nix/nix-home",
				"--override-input", "nix-home/nix-neovim", "path:/root/nix/nix-neovim",
				"--override-input", "nix-home/nix-hyprland", "path:/root/nix/nix-hyprland",
				"--no-root-passwd")
			cmd.Dir = m.nixCoreDir
			cmd.Env = append(os.Environ(), "SOPS_AGE_KEY_FILE=/tmp/age.key", "GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=safe.directory", "GIT_CONFIG_VALUE_0=*")
			stdout, err := cmd.StdoutPipe()
			if err != nil {
				return errMsg{err: fmt.Errorf("failed to init log stream pipe: %v", err)}
			}
			cmd.Stderr = cmd.Stdout
			if err := cmd.Start(); err != nil {
				return errMsg{err: fmt.Errorf("failed to start deployment: %v", err)}
			}
			installStarted := time.Now()
			appendCrashLog(m.crashLogPath, "🚀 nixos-install started; the system closure will be built by the installer.")
			msgChan := make(chan tea.Msg)
			go func(ch chan tea.Msg, homeDir string) {
				defer func() {
					appendCrashLog(m.crashLogPath, fmt.Sprintf("⏱ nixos-install process finished in %s", time.Since(installStarted).Round(time.Millisecond)))
				}()
				scanner := bufio.NewScanner(stdout)
				for scanner.Scan() {
					ch <- logMsg(scanner.Text())
				}
				if scanErr := scanner.Err(); scanErr != nil {
					ch <- errMsg{err: fmt.Errorf("failed reading nixos-install output: %w", scanErr)}
					return
				}
				if err := cmd.Wait(); err != nil {
					ch <- errMsg{err: fmt.Errorf("nixos-install deployment broke: %v", err)}
					return
				}

				// Wait until nixos-install has finished before taking over the terminal.
				// Bubble Tea will suspend itself while systemd-cryptenroll asks for the
				// YubiKey PIN, then restore the same terminal and continue the TUI.
				passFile, err := os.CreateTemp("/tmp", "luks-unlock-*")
				if err != nil {
					ch <- errMsg{err: fmt.Errorf("failed to create temporary LUKS unlock key file: %w", err)}
					return
				}
				if err := passFile.Chmod(0600); err != nil {
					name := passFile.Name()
					_ = passFile.Close()
					_ = os.Remove(name)
					ch <- errMsg{err: fmt.Errorf("failed to secure temporary LUKS unlock key file: %w", err)}
					return
				}
				if _, err := passFile.WriteString(m.masterPhrase); err != nil {
					name := passFile.Name()
					_ = passFile.Close()
					_ = os.Remove(name)
					ch <- errMsg{err: fmt.Errorf("failed to write temporary LUKS unlock key file: %w", err)}
					return
				}
				passFileName := passFile.Name()
				if err := passFile.Close(); err != nil {
					_ = os.Remove(passFileName)
					ch <- errMsg{err: fmt.Errorf("failed to close temporary LUKS unlock key file: %w", err)}
					return
				}

				appendCrashLog(m.crashLogPath, "🔐 Enrolling YubiKey to LUKS slot (FIDO2)...")
				enrollCmd := exec.Command("systemd-cryptenroll", "--fido2-device=auto", "--fido2-with-user-presence=yes", "--unlock-key-file="+passFileName, "/dev/disk/by-partlabel/disk-main-luks")
				ch <- yubiEnrollRequestMsg{cmd: enrollCmd, passFile: passFileName, homeDir: homeDir}
			}(msgChan, userHomeDir)
			return installStartedMsg{ch: msgChan}
		}
		return successMsg{}
	}
}

func (m model) finishInstallCmd(homeDir string) tea.Cmd {
	return func() tea.Msg {
		out, err := exec.Command("pamu2fcfg", "-u", m.username).CombinedOutput()
		trimmedOut := bytes.TrimSpace(out)
		switch {
		case err != nil:
			// The command output may contain a reusable U2F credential mapping.
			// Never include it in a crash log that is uploaded publicly.
			return errMsg{err: fmt.Errorf("failed to generate u2f mapping: %v (command output omitted)", err)}
		case len(trimmedOut) == 0:
			return errMsg{err: fmt.Errorf("failed to generate u2f mapping: pamu2fcfg returned empty output (ensure YubiKey is inserted and accessible)")}
		}
		if err := os.MkdirAll("/mnt/etc", 0755); err != nil {
			return errMsg{err: fmt.Errorf("failed to create directory /mnt/etc for u2f mapping: %v", err)}
		}
		if err := os.WriteFile("/mnt/etc/u2f_mappings", trimmedOut, 0600); err != nil {
			return errMsg{err: fmt.Errorf("failed to write /mnt/etc/u2f_mappings: %v", err)}
		}
		written, err := os.ReadFile("/mnt/etc/u2f_mappings")
		if err != nil {
			return errMsg{err: fmt.Errorf("failed to verify /mnt/etc/u2f_mappings: %v", err)}
		}
		if len(bytes.TrimSpace(written)) == 0 {
			return errMsg{err: fmt.Errorf("/mnt/etc/u2f_mappings was created but is empty")}
		}
		if !bytes.Equal(bytes.TrimSpace(written), trimmedOut) {
			return errMsg{err: fmt.Errorf("/mnt/etc/u2f_mappings verification failed: content mismatch")}
		}
		appendCrashLog(m.crashLogPath, "✅ U2F mapping generated and verified successfully.")
		_ = exec.Command("chown", "-R", "1000:100", homeDir).Run()
		if m.nixCoreDir != "" {
			_ = os.RemoveAll(filepath.Dir(m.nixCoreDir))
		}
		return stepCompleteMsg(7)
	}
}

func validateMasterPassphrase(passphrase string) error {
	if len(strings.TrimSpace(passphrase)) < 8 {
		return fmt.Errorf("LUKS passphrase must contain at least 8 non-whitespace characters")
	}
	return nil
}

func parseCryptsetupDevice(status string) (string, error) {
	for _, line := range strings.Split(status, "\n") {
		key, value, ok := strings.Cut(strings.TrimSpace(line), ":")
		if ok && strings.TrimSpace(key) == "device" {
			device := strings.TrimSpace(value)
			if device != "" {
				return device, nil
			}
		}
	}
	return "", fmt.Errorf("cryptsetup status does not report an active backing device")
}

func verifyEncryptedRoot(rootPart string) error {
	if out, err := exec.Command("cryptsetup", "isLuks", rootPart).CombinedOutput(); err != nil {
		return fmt.Errorf("root partition %s is not a valid LUKS container: %w (output: %s)", rootPart, err, strings.TrimSpace(string(out)))
	}
	status, err := exec.Command("cryptsetup", "status", "cryptroot").CombinedOutput()
	if err != nil {
		return fmt.Errorf("LUKS mapping cryptroot is not active: %w (output: %s)", err, strings.TrimSpace(string(status)))
	}
	device, err := parseCryptsetupDevice(string(status))
	if err != nil {
		return err
	}
	want, wantErr := filepath.EvalSymlinks(rootPart)
	got, gotErr := filepath.EvalSymlinks(device)
	if wantErr == nil {
		rootPart = want
	}
	if gotErr == nil {
		device = got
	}
	if filepath.Clean(device) != filepath.Clean(rootPart) {
		return fmt.Errorf("cryptroot maps %s, expected %s", device, rootPart)
	}
	return nil
}

func verifyEncryptedMount() error {
	status, err := exec.Command("cryptsetup", "status", "cryptroot").CombinedOutput()
	if err != nil {
		return fmt.Errorf("LUKS mapping cryptroot is not active: %w (output: %s)", err, strings.TrimSpace(string(status)))
	}
	device, err := parseCryptsetupDevice(string(status))
	if err != nil {
		return err
	}
	if out, err := exec.Command("cryptsetup", "isLuks", device).CombinedOutput(); err != nil {
		return fmt.Errorf("cryptroot backing device %s is not LUKS: %w (output: %s)", device, err, strings.TrimSpace(string(out)))
	}
	mounted, err := exec.Command("findmnt", "-n", "-o", "SOURCE", "--target", "/mnt").CombinedOutput()
	if err != nil {
		return fmt.Errorf("cannot determine the filesystem mounted at /mnt: %w (output: %s)", err, strings.TrimSpace(string(mounted)))
	}
	source := strings.TrimSpace(string(mounted))
	mapper := "/dev/mapper/cryptroot"
	resolvedSource, sourceErr := filepath.EvalSymlinks(source)
	resolvedMapper, mapperErr := filepath.EvalSymlinks(mapper)
	if sourceErr == nil {
		source = resolvedSource
	}
	if mapperErr == nil {
		mapper = resolvedMapper
	}
	if filepath.Clean(source) != filepath.Clean(mapper) {
		return fmt.Errorf("/mnt is mounted from %s, expected %s", source, mapper)
	}
	return nil
}

func getAvailableDisks() []string {
	out, err := exec.Command("lsblk", "-d", "-n", "-p", "-o", "NAME,SIZE,MODEL").CombinedOutput()
	if err != nil {
		return []string{}
	}
	var disks []string
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	for _, line := range lines {
		if !strings.Contains(line, "loop") && strings.TrimSpace(line) != "" {
			disks = append(disks, strings.TrimSpace(line))
		}
	}
	return disks
}

func efiPartitionListArgs() []string {
	return []string{"-l", "-n", "-p", "-o", "NAME,SIZE,PKNAME,DISKSIZE"}
}

func getEFIPartitions() []string {
	var partitions []string
	fmt.Println("[DEBUG] Starting getEFIPartitions()...")
	cmd := exec.Command("lsblk", efiPartitionListArgs()...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		fmt.Printf("[DEBUG] ERROR running lsblk: %v\nOutput: %s\n", err, string(out))
		fmt.Println("[DEBUG] Trying absolute path /run/current-system/sw/bin/lsblk...")
		cmd = exec.Command("/run/current-system/sw/bin/lsblk", efiPartitionListArgs()...)
		out, err = cmd.CombinedOutput()
		if err != nil {
			fmt.Printf("[DEBUG] ERROR running absolute lsblk: %v\nOutput: %s\n", err, string(out))
		}
	}
	if err == nil && len(out) > 0 {
		lines := strings.Split(strings.TrimSpace(string(out)), "\n")
		fmt.Printf("[DEBUG] lsblk returned %d lines\n", len(lines))
		for i, line := range lines {
			parts := strings.Fields(line)
			fmt.Printf("[DEBUG] Line %d: raw='%s' | parts_len=%d\n", i, line, len(parts))
			if len(parts) == 0 {
				continue
			}
			name := parts[0]
			size := "unknown"
			if len(parts) >= 2 {
				size = parts[1]
			}
			parent := "none"
			if len(parts) >= 3 {
				parent = parts[2]
			}
			diskSize := "unknown"
			if len(parts) >= 4 {
				diskSize = parts[3]
			}
			partitions = append(partitions, fmt.Sprintf("%s (%s) | Disk: %s [%s]", name, size, parent, diskSize))
		}
	}
	if len(partitions) == 0 {
		fmt.Println("[DEBUG] Strategy 1 empty. Testing blkid fallback...")
		blkOut, blkErr := exec.Command("blkid").CombinedOutput()
		if blkErr != nil {
			fmt.Printf("[DEBUG] ERROR running blkid: %v\nOutput: %s\n", blkErr, string(blkOut))
		} else {
			fmt.Printf("[DEBUG] blkid raw output len: %d\n", len(blkOut))
			lines := strings.Split(strings.TrimSpace(string(blkOut)), "\n")
			for _, line := range lines {
				if strings.TrimSpace(line) != "" {
					partitions = append(partitions, line)
				}
			}
		}
	}
	fmt.Printf("[DEBUG] getEFIPartitions() finished. Total collected: %d\n", len(partitions))
	return partitions
}

func validateHostName(host string) error {
	if !hostNameRE.MatchString(host) {
		return fmt.Errorf("invalid host name %q", host)
	}
	return nil
}

func discoverHosts(repoDir string) ([]string, error) {
	hostsDir := filepath.Join(repoDir, "hosts")
	entries, err := os.ReadDir(hostsDir)
	if err != nil {
		return nil, fmt.Errorf("cannot read %s: %w", hostsDir, err)
	}

	hosts := make([]string, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() || entry.Name() == "iso-installer" {
			continue
		}
		if err := validateHostName(entry.Name()); err != nil {
			continue
		}
		hosts = append(hosts, entry.Name())
	}
	return hosts, nil
}

type hostPaths struct {
	Dir           string
	Default       string
	Hardware      string
	Configuration string
}

func buildHostPaths(baseDir, host string) (hostPaths, error) {
	if err := validateHostName(host); err != nil {
		return hostPaths{}, err
	}
	dir := filepath.Join(baseDir, "hosts", host)
	return hostPaths{
		Dir:           dir,
		Default:       filepath.Join(dir, "default.nix"),
		Hardware:      filepath.Join(dir, "hardware.nix"),
		Configuration: filepath.Join(dir, "configuration.nix"),
	}, nil
}

func ensureHostPaths(baseDir, host string) (hostPaths, error) {
	paths, err := buildHostPaths(baseDir, host)
	if err != nil {
		return hostPaths{}, err
	}
	if err := os.MkdirAll(paths.Dir, 0755); err != nil {
		return hostPaths{}, fmt.Errorf("failed to create host directory %s: %w", paths.Dir, err)
	}
	return paths, nil
}

func parseEFISelection(selection string) (string, string, error) {
	fields := strings.Fields(selection)
	if len(fields) == 0 {
		return "", "", fmt.Errorf("invalid efi selection %q", selection)
	}
	partition := strings.TrimSpace(strings.TrimSuffix(fields[0], ":"))
	if partition == "" {
		return "", "", fmt.Errorf("invalid efi selection %q", selection)
	}
	const diskMarker = " | Disk: "
	if idx := strings.Index(selection, diskMarker); idx != -1 {
		diskInfo := selection[idx+len(diskMarker):]
		if end := strings.Index(diskInfo, " ["); end != -1 {
			return partition, strings.TrimSpace(diskInfo[:end]), nil
		}
		return partition, strings.TrimSpace(diskInfo), nil
	}
	return partition, "", nil
}

func getPartitionParentDisk(partition string) string {
	out, err := exec.Command("lsblk", "-n", "-o", "PKNAME", partition).CombinedOutput()
	if err != nil {
		return ""
	}
	parent := strings.TrimSpace(string(out))
	if parent == "" {
		return ""
	}
	if !strings.HasPrefix(parent, "/dev/") {
		parent = filepath.Join("/dev", parent)
	}
	return parent
}

func partitionPath(disk, partNum string) string {
	if strings.Contains(disk, "nvme") || strings.Contains(disk, "mmcblk") {
		return disk + "p" + partNum
	}
	return disk + partNum
}

func getWiFiNetworks() []string {
	out, err := exec.Command("nmcli", "-t", "-f", "SSID", "dev", "wifi", "list").CombinedOutput()
	if err != nil {
		return []string{}
	}
	ssidMap := make(map[string]bool)
	var ssids []string
	lines := strings.Split(string(out), "\n")
	for _, line := range lines {
		ssid := strings.TrimSpace(line)
		if ssid != "" && !ssidMap[ssid] && ssid != "--" {
			ssidMap[ssid] = true
			ssids = append(ssids, ssid)
		}
	}
	ssids = append(ssids, "Manual Entry")
	return ssids
}

func appendTargetFilesystemConfiguration(hardwareConfig, efiDevice string) (string, error) {
	config := strings.TrimSpace(hardwareConfig)
	if !strings.HasSuffix(config, "}") {
		return "", fmt.Errorf("generated hardware configuration has no closing module brace")
	}
	config = strings.TrimSuffix(config, "}")
	config += fmt.Sprintf(`

  fileSystems."/" = {
    device = "/dev/mapper/cryptroot";
    fsType = "ext4";
  };

  fileSystems."/efi" = {
    device = %s;
    fsType = "vfat";
    options = [ "fmask=0022" "dmask=0022" ];
  };
}
`, nixStringLiteral(efiDevice))
	return config, nil
}

func renderRuntimeConfiguration(spec runtimeSpec, intelID, nvidiaID string) string {
	return fmt.Sprintf(`{ ... }:
{
  _module.args.spec = {
    username = %s;
    cpu = %s;
    gpu = %s;
    nvidiaOpen = %t;
    wifiSSID = %s;
    wifiPass = %s;
    intelBusId = %s;
    nvidiaBusId = %s;
  };
}
`,
		nixStringLiteral(spec.username),
		nixStringLiteral(spec.cpu),
		nixStringLiteral(spec.gpu),
		spec.nvidiaOpen,
		nixStringLiteral(spec.wifiSSID),
		nixStringLiteral(spec.wifiPass),
		nixStringLiteral(intelID),
		nixStringLiteral(nvidiaID),
	)
}

func nixStringLiteral(value string) string {
	var escaped strings.Builder
	escaped.Grow(len(value) + len(value)/2 + 2)
	escaped.WriteByte('"')
	for i := 0; i < len(value); i++ {
		switch value[i] {
		case '\\':
			escaped.WriteString("\\\\")
		case '"':
			escaped.WriteString("\\\"")
		case '\n':
			escaped.WriteString("\\n")
		case '\r':
			escaped.WriteString("\\r")
		case '\t':
			escaped.WriteString("\\t")
		case '$':
			if i+1 < len(value) && value[i+1] == '{' {
				escaped.WriteString("\\$")
			} else {
				escaped.WriteByte(value[i])
			}
		default:
			escaped.WriteByte(value[i])
		}
	}
	escaped.WriteByte('"')
	return escaped.String()
}

func main() {
	if len(os.Args) == 3 && os.Args[1] == "--check" {
		if err := commitDeploymentConfiguration("/root/nix/nix-core", os.Args[2]); err != nil {
			fmt.Fprintf(os.Stderr, "Failed to prepare host configuration for Nix preflight: %v\n", err)
			os.Exit(1)
		}
		if err := runNixPreflight("/root/nix/nix-core", os.Args[2], "/tmp/age.key", ""); err != nil {
			fmt.Fprintf(os.Stderr, "Nix preflight failed: %v\n", err)
			os.Exit(1)
		}
		fmt.Println("Nix preflight passed: flake evaluation, system evaluation and build succeeded.")
		return
	}
	if len(os.Args) == 4 && os.Args[1] == "--upload-crash-log" {
		if err := uploadCrashLog(os.Args[2], os.Args[3]); err != nil {
			fmt.Fprintf(os.Stderr, "Crash-log upload failed: %v\n", err)
			os.Exit(1)
		}
		return
	}


	restoredState, err := consumeHotReloadStateFromEnv()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to restore hot-reload state: %v\n", err)
		os.Exit(1)
	}
	if restoredState.WiFiSSID == "" {
		restoredState, _ = restoreWiFiFromNetworkManager()
	}
	p := tea.NewProgram(initialModel(restoredState))
	resModel, err := p.Run()
	if err != nil {
		fmt.Printf("Fatal runtime error: %v\n", err)
		os.Exit(1)
	}
	if m, ok := resModel.(model); ok && m.shouldRestart {
		fmt.Println("\n[INFO] Handing over terminal process stack to the new binary release...")
		statePath, stateErr := writeHotReloadState("/run", hotReloadState{
			WiFiSSID: m.wifiSSID,
			WiFiPass: m.wifiPass,
		})
		if stateErr != nil {
			fmt.Printf("[ERROR] Failed to preserve Wi-Fi credentials for hot reload: %v\n", stateErr)
			os.Exit(1)
		}
		env := os.Environ()
		if statePath != "" {
			env = append(env, hotReloadStateEnv+"="+statePath)
		}
		err = syscall.Exec(persistUpdatedBootstrapper(m.newBinaryPath), os.Args, env)
		if err != nil {
			if statePath != "" {
				_ = os.Remove(statePath)
			}
			fmt.Printf("[ERROR] Process hot-swap deployment crashed: %v\n", err)
			os.Exit(1)
		}
	}
}

func detectCPU() string {
	data, err := os.ReadFile("/proc/cpuinfo")
	if err != nil {
		return "amd"
	}
	content := strings.ToLower(string(data))
	if strings.Contains(content, "intel") {
		return "intel"
	}
	return "amd"
}
func detectGPU() string {
	out, err := exec.Command("lspci").CombinedOutput()
	if err != nil {
		return "none"
	}
	lines := strings.Split(strings.ToLower(string(out)), "\n")
	hasVGA, hasNvidia, hasAMD, hasIntel := false, false, false, false
	for _, line := range lines {
		if strings.Contains(line, "vga compatible") || strings.Contains(line, "3d controller") {
			hasVGA = true
			if strings.Contains(line, "nvidia") {
				hasNvidia = true
			}
			if strings.Contains(line, "amd") || strings.Contains(line, "ati") {
				hasAMD = true
			}
			if strings.Contains(line, "intel") {
				hasIntel = true
			}
		}
	}
	if !hasVGA {
		return "none"
	}
	if hasNvidia && hasAMD {
		return "hybrid-amd-nvidia"
	}
	if hasNvidia && hasIntel {
		return "intel-nvidia"
	}
	if hasNvidia {
		return "nvidia"
	}
	if hasAMD {
		return "amd"
	}
	if hasIntel {
		return "intel"
	}
	return "none"
}
func isNvidiaOpenCapable() bool {
	out, _ := exec.Command("lspci", "-nnk").CombinedOutput()
	content := strings.ToLower(string(out))
	return strings.Contains(content, "rtx 20") || strings.Contains(content, "rtx 30") || strings.Contains(content, "rtx 40") || strings.Contains(content, "rtx 50")
}
func getBusIDs() (string, string) {
	out, _ := exec.Command("lspci", "-nn").CombinedOutput()
	lines := strings.Split(string(out), "\n")
	var intelID, nvidiaID string
	for _, line := range lines {
		l := strings.ToLower(line)
		if strings.Contains(l, "vga") || strings.Contains(l, "3d") {
			parts := strings.Split(line, " ")
			bus := parts[0]
			segments := strings.Split(bus, ":")
			if len(segments) < 2 {
				continue
			}
			devAndFunc := strings.Split(segments[1], ".")
			busNum := fmt.Sprintf("%d", parseInt(segments[0]))
			devNum := fmt.Sprintf("%d", parseInt(devAndFunc[0]))
			formatted := fmt.Sprintf("PCI:%s:%s:0", busNum, devNum)
			if strings.Contains(l, "nvidia") {
				nvidiaID = formatted
			} else if strings.Contains(l, "intel") {
				intelID = formatted
			}
		}
	}
	return intelID, nvidiaID
}
func parseInt(s string) int64 { val, _ := strconv.ParseInt(s, 16, 64); return val }
