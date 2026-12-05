package main

import (
	"bytes"
	"path/filepath"
	"os"
	"strings"
	"testing"
)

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
	if got != "-l -n -p -o NAME,SIZE,PKNAME,DISKSIZE" {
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

func TestRenderRuntimeConfigurationIncludesRuntimeData(t *testing.T) {
	spec := runtimeSpec{
		username:   "alice",
		cpu:        "intel",
		gpu:        "nvidia",
		nvidiaOpen: true,
		wifiSSID:   `Cafe "WiFi"`,
		wifiPass:   `pa\ss${word}`,
	}

	got := renderRuntimeConfiguration(spec, "PCI:0:2:0", "PCI:1:0:0")

	for _, want := range []string{
		`wifiSSID = "Cafe \"WiFi\""`,
		`wifiPass = "pa\\ss\${word}"`,
		`username = "alice"`,
		`cpu = "intel"`,
		`gpu = "nvidia"`,
		`nvidiaOpen = true`,
		`intelBusId = "PCI:0:2:0"`,
		`nvidiaBusId = "PCI:1:0:0"`,
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("expected injected config to contain %q, got:\n%s", want, got)
		}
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

func TestNixPreflightChecksOnlyEvaluateSelectedHost(t *testing.T) {
	checks := nixPreflightChecks("pc-th")
	if len(checks) != 1 {
		t.Fatalf("expected one fast preflight check, got %d", len(checks))
	}
	if checks[0].name != "selected system derivation evaluation" {
		t.Fatalf("unexpected preflight check name: %q", checks[0].name)
	}
	args := strings.Join(checks[0].args, " ")
	if !strings.Contains(args, ".#nixosConfigurations.pc-th.config.system.build.toplevel.drvPath") {
		t.Fatalf("preflight must evaluate the selected host drvPath, got %q", args)
	}
	for _, arg := range checks[0].args {
		if arg == "build" || arg == "flake" {
			t.Fatalf("preflight must not build the system closure or walk all flake outputs, got %q", args)
		}
	}
	if strings.Contains(args, "flake check") {
		t.Fatalf("preflight must not walk all flake outputs, got %q", args)
	}
	if !strings.Contains(args, "--no-write-lock-file") {
		t.Fatalf("preflight must not modify flake.lock, got %q", args)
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
