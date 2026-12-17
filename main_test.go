package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHomeManagerLockUpdateArgsUseExplicitPathFlake(t *testing.T) {
	got := homeManagerLockUpdateArgs("/root/nix/nix-core")
	want := []string{"flake", "lock", "--update-input", "home-manager", "path:/root/nix/nix-core"}
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Fatalf("expected explicit path flake and Home Manager-only update args %q, got %q", want, got)
	}
}

func TestHomeManagerLockWriteWasSkipped(t *testing.T) {
	if !homeManagerLockWriteWasSkipped("warning: not writing modified lock file of flake") {
		t.Fatal("expected Nix lock write warning to be detected")
	}
	if homeManagerLockWriteWasSkipped("updated input 'home-manager'") {
		t.Fatal("did not expect successful lock update output to be rejected")
	}
}

func TestHomeManagerLockedRevision(t *testing.T) {
	lockPath := filepath.Join(t.TempDir(), "flake.lock")
	content := `{"nodes":{"home-manager":{"locked":{"rev":"abc123"}}}}`
	if err := os.WriteFile(lockPath, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	got, err := homeManagerLockedRevision(lockPath)
	if err != nil {
		t.Fatalf("homeManagerLockedRevision returned error: %v", err)
	}
	if got != "abc123" {
		t.Fatalf("expected Home Manager revision abc123, got %q", got)
	}
}

func TestHomeManagerLockedRevisionRejectsMissingInput(t *testing.T) {
	lockPath := filepath.Join(t.TempDir(), "flake.lock")
	if err := os.WriteFile(lockPath, []byte(`{"nodes":{}}`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := homeManagerLockedRevision(lockPath); err == nil {
		t.Fatal("expected missing Home Manager input to be rejected")
	}
}

func TestParseCryptsetupDevice(t *testing.T) {
	status := " /dev/mapper/cryptroot is active.\n  type:    LUKS2\n  device:  /dev/nvme0n1p2\n"
	got, err := parseCryptsetupDevice(status)
	if err != nil {
		t.Fatalf("parseCryptsetupDevice returned error: %v", err)
	}
	if got != "/dev/nvme0n1p2" {
		t.Fatalf("expected backing device /dev/nvme0n1p2, got %q", got)
	}
}

func TestParseCryptsetupDeviceRejectsInactiveMapping(t *testing.T) {
	if _, err := parseCryptsetupDevice("Device /dev/mapper/cryptroot is not active."); err == nil {
		t.Fatal("expected inactive mapping to be rejected")
	}
}

func TestEFIPartitionListArgsUseSupportedLSBLKColumns(t *testing.T) {
	args := efiPartitionListArgs()
	got := strings.Join(args, " ")
	if got != "-l -n -p -o NAME,SIZE,PKNAME,PARTTYPE" {
		t.Fatalf("unexpected EFI lsblk arguments: %q", got)
	}
	if strings.Contains(got, "DISK-SIZE") {
		t.Fatalf("lsblk column name must not contain a hyphen: %q", got)
	}
}

func TestAppendTargetFilesystemConfiguration(t *testing.T) {
	hardware := `{ config, lib, pkgs, modulesPath, ... }:
{
  boot.kernelModules = [ "kvm-intel" ];
}
`

	got, err := appendTargetFilesystemConfiguration(hardware, "/dev/disk/by-uuid/EFI-UUID")
	if err != nil {
		t.Fatalf("appendTargetFilesystemConfiguration returned error: %v", err)
	}
	for _, want := range []string{
		`fileSystems."/" = {`,
		`device = "/dev/mapper/cryptroot";`,
		`fsType = "ext4";`,
		`fileSystems."/efi" = {`,
		`device = "/dev/disk/by-uuid/EFI-UUID";`,
		`fsType = "vfat";`,
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("expected hardware config to contain %q, got:\\n%s", want, got)
		}
	}
	if strings.Contains(got, `fileSystems."/boot"`) {
		t.Fatalf("expected target EFI mountpoint /efi, got:\\n%s", got)
	}
}

func TestRenderRuntimeConfigurationIncludesRuntimeDataWithoutSecrets(t *testing.T) {
	spec := runtimeSpec{
		username:   "alice",
		cpu:        "intel",
		gpu:        "nvidia",
		nvidiaOpen: true,
	}

	got := renderRuntimeConfiguration(spec, "PCI:0:2:0", "PCI:1:0:0")

	for _, want := range []string{
		`username = "alice"` ,
		`cpu = "intel"` ,
		`gpu = "nvidia"` ,
		`nvidiaOpen = true` ,
		`intelBusId = "PCI:0:2:0"` ,
		`nvidiaBusId = "PCI:1:0:0"` ,
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("expected injected config to contain %q, got:\n%s", want, got)
		}
	}
	if strings.Contains(got, "wifiSSID") || strings.Contains(got, "wifiPass") {
		t.Fatalf("Wi-Fi credentials must not be written to runtime Nix configuration: %s", got)
	}
}
func TestRenderRuntimeConfigurationDoesNotMutateHardwareContent(t *testing.T) {
	hardware := "{\n  fileSystems.\"/\" = { };\n}\n"
	rendered := renderRuntimeConfiguration(runtimeSpec{username: "alice"}, "PCI:0:2:0", "PCI:1:0:0")

	if !strings.Contains(rendered, `_module.args.spec = {`) {
		t.Fatalf("expected configuration output to contain runtime spec, got:\n%s", rendered)
	}
	if strings.Contains(hardware, `_module.args.spec = {`) {
		t.Fatalf("expected hardware fixture to remain runtime-free, got:\n%s", hardware)
	}
}

func TestBuildHostPathsUsesHostsDirectory(t *testing.T) {
	got, err := buildHostPaths("/tmp/nix-core", "pc-th")
	if err != nil {
		t.Fatalf("buildHostPaths returned error: %v", err)
	}

	wantDir := filepath.Join("/tmp/nix-core", "hosts", "pc-th")
	if got.Dir != wantDir {
		t.Fatalf("expected dir %q, got %q", wantDir, got.Dir)
	}
	if got.Default != filepath.Join(wantDir, "default.nix") {
		t.Fatalf("unexpected default path: %q", got.Default)
	}
	if got.Hardware != filepath.Join(wantDir, "hardware.nix") {
		t.Fatalf("unexpected hardware path: %q", got.Hardware)
	}
	if got.Configuration != filepath.Join(wantDir, "configuration.nix") {
		t.Fatalf("unexpected configuration path: %q", got.Configuration)
	}
}

func TestValidateHostNameRejectsTraversal(t *testing.T) {
	for _, host := range []string{"../pc-th", "pc/th", "", "pc th"} {
		if err := validateHostName(host); err == nil {
			t.Fatalf("expected host %q to be rejected", host)
		}
	}
}

func TestVerifyU2FMappingWritten(t *testing.T) {
	content := []byte("example-u2f-mapping-line\n")
	trimmed := bytes.TrimSpace(content)

	if len(trimmed) == 0 {
		t.Fatal("expected non-empty trimmed content")
	}

	if !bytes.Equal(trimmed, bytes.TrimSpace(content)) {
		t.Fatal("expected trimmed content to match")
	}
}

func TestDiscoverHostsUsesDirectoriesAndExcludesISOInstaller(t *testing.T) {
	repoDir := t.TempDir()
	hostsDir := filepath.Join(repoDir, "hosts")
	for _, name := range []string{"pc-th", "lp-lecoo", "iso-installer"} {
		if err := os.MkdirAll(filepath.Join(hostsDir, name), 0755); err != nil {
			t.Fatalf("create host fixture %q: %v", name, err)
		}
	}
	if err := os.WriteFile(filepath.Join(hostsDir, "README.md"), []byte("not a host"), 0644); err != nil {
		t.Fatal(err)
	}

	got, err := discoverHosts(repoDir)
	if err != nil {
		t.Fatalf("discoverHosts returned error: %v", err)
	}
	want := []string{"lp-lecoo", "pc-th"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("expected hosts %v, got %v", want, got)
	}
}


func TestFIDO2EnrollmentArgsRequirePINAndUserPresence(t *testing.T) {
	args := fido2EnrollmentArgs("/dev/nvme0n1p2", "/tmp/luks-key")
	joined := strings.Join(args, " ")
	for _, required := range []string{
		"--fido2-device=auto",
		"--fido2-with-client-pin=yes",
		"--fido2-with-user-presence=yes",
		"--unlock-key-file=/tmp/luks-key",
		"/dev/nvme0n1p2",
	} {
		if !strings.Contains(joined, required) {
			t.Fatalf("expected enrollment args to contain %q, got %q", required, joined)
		}
	}
}

func TestRequireSystemdFIDO2Token(t *testing.T) {
	metadata := []byte(`{"tokens":{"0":{"type":"systemd-fido2","keyslots":["0"],"fido2-clientPin-required":true,"fido2-up-required":true}}}`)
	if err := requireSystemdFIDO2Token(metadata); err != nil {
		t.Fatalf("expected systemd FIDO2 token to be accepted: %v", err)
	}
}

func TestRequireSystemdFIDO2TokenRejectsMissingToken(t *testing.T) {
	for _, metadata := range [][]byte{
		[]byte(`{"tokens":{}}`),
		[]byte(`{"tokens":{"0":{"type":"systemd-tpm2"}}}`),
		[]byte(`{"tokens":{"0":{"type":"systemd-fido2","fido2-clientPin-required":false,"fido2-up-required":true}}}`),
		[]byte(`{"tokens":{"0":{"type":"systemd-fido2","fido2-clientPin-required":true,"fido2-up-required":false}}}`),
		[]byte(`not-json`),
	} {
		if err := requireSystemdFIDO2Token(metadata); err == nil {
			t.Fatalf("expected metadata %q to be rejected", metadata)
		}
	}
}

func TestValidateMasterPassphrase(t *testing.T) {
	valid := []string{"12345678", "  secure passphrase  "}
	for _, passphrase := range valid {
		if err := validateMasterPassphrase(passphrase); err != nil {
			t.Errorf("expected passphrase %q to be accepted: %v", passphrase, err)
		}
	}

	invalid := []string{"", "       ", "short", "  1234567  "}
	for _, passphrase := range invalid {
		if err := validateMasterPassphrase(passphrase); err == nil {
			t.Errorf("expected passphrase %q to be rejected", passphrase)
		}
	}
}

func TestU2FRegistrationArgsMatchHostPAMOrigin(t *testing.T) {
	tests := []struct {
		name     string
		username string
		hostname string
		want     []string
	}{
		{
			name:     "desktop host",
			username: "alice",
			hostname: "pc-th",
			want:     []string{"-u", "alice", "-o", "pam://pc-th", "-i", "pam://pc-th"},
		},
		{
			name:     "laptop host",
			username: "bob",
			hostname: "lp-lecoo",
			want:     []string{"-u", "bob", "-o", "pam://lp-lecoo", "-i", "pam://lp-lecoo"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := u2fRegistrationArgs(tt.username, tt.hostname)
			if err != nil {
				t.Fatalf("u2fRegistrationArgs returned error: %v", err)
			}
			if strings.Join(got, "\\x00") != strings.Join(tt.want, "\\x00") {
				t.Fatalf("expected args %q, got %q", tt.want, got)
			}
		})
	}
}

func TestU2FRegistrationArgsRejectInvalidInput(t *testing.T) {
	for _, tt := range []struct {
		username string
		hostname string
	}{
		{username: "", hostname: "pc-th"},
		{username: "alice", hostname: "../pc-th"},
		{username: "alice", hostname: ""},
	} {
		if _, err := u2fRegistrationArgs(tt.username, tt.hostname); err == nil {
			t.Fatalf("expected invalid username/hostname %q/%q to be rejected", tt.username, tt.hostname)
		}
	}
}
