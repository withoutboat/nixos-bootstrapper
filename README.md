# nixos-bootstrapper

`nixos-bootstrapper` is a Linux amd64 bootstrapper/installer that runs **inside the installer ISO** and deploys NixOS to the selected disk.  
The `nixos-bootstrapper` binary itself is **not a macOS application**.

## Write ISO to a bootable USB drive (Linux)

1. Plug in your USB drive.
2. Find the device:

```bash
lsblk
```

3. Write the ISO to the **whole disk** (example: `/dev/sdb`, not `/dev/sdb1`):

```bash
ISO_PATH="/path/to/nixos-installer.iso"
USB_DISK="/dev/sdX"

sudo dd if="$ISO_PATH" of="$USB_DISK" bs=4M status=progress oflag=sync conv=fsync
sync
```

⚠️ `of=` must point to the **entire disk**, not a partition.  
⚠️ The selected disk will be completely overwritten.

## Write ISO to a bootable USB drive (macOS)

1. Plug in your USB drive.
2. Find the USB disk number:

```bash
diskutil list
```

3. Unmount the USB disk:

```bash
diskutil unmountDisk /dev/diskN
```

4. Write the ISO using the raw device (faster):

```bash
sudo dd if=/path/to/nixos-installer.iso of=/dev/rdiskN bs=1m
sync
diskutil eject /dev/diskN
```

Replace `N` with your USB disk number from `diskutil list` (for example, `disk2`/`rdisk2`).

⚠️ Do not use commands that auto-select the disk.  
⚠️ Be careful: the selected disk will be completely overwritten.

## Boot from USB and run installation

1. Boot the target machine from the USB drive (Boot Menu/UEFI).
2. Start the bootstrapper in the ISO environment.
3. Complete the interactive flow:
   - select target disk;
   - configure EFI;
   - set `username`;
   - set `passphrase`;
   - connect to Wi-Fi (SSID/password);
   - select a host profile discovered from the current `nix-core/hosts/` directories.

The bootstrapper clones `nix-core` after connecting to Wi-Fi, lists its host directories automatically, and reuses that clone for installation. The `iso-installer` directory is excluded.

Before any destructive disk operation, the bootstrapper refreshes only first-party inputs: `nix-home`, `nix-home/nix-neovim`, and `nix-home/nix-hyprland`. It does not update the complete lock graph, so external inputs such as `nixpkgs`, Home Manager, NixVim, and other third-party dependencies remain pinned. It then evaluates the exported `nixosConfigurations` names and verifies that the selected host is actually exported by `flake.nix`. A host directory without a matching flake output is rejected before partitioning or formatting the target disk. After generating the host's hardware/runtime configuration, it commits those files into the same cloned `nix-core` repository (preserving its original Git metadata and history) and verifies that the resulting commit tracks `flake.nix` plus all required host files. It then evaluates the final `nixosConfigurations.<host>.config.system.build.toplevel.drvPath` from that exact repository, which is also passed to `nixos-install`. If this evaluation fails, the crash report includes `nix flake show` diagnostics and retains the deployment repository for inspection.
4. Confirm installation and wait for completion.

⚠️ The selected target disk is erased during installation.

## Build and test (Go)

Commands used in this repository:

```bash
go test ./...
go build
```

To build a static Linux amd64 binary (as in the release workflow):

```bash
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -ldflags "-s -w" -o nixos-bootstrapper main.go
```

## Get SHA-256/SRI for release asset (without Nix)

For `<version>`, hash this release asset:
`nixos-bootstrapper-linux-amd64.tar.gz`

```bash
curl -fL 'https://github.com/withoutboat/nixos-bootstrapper/releases/download/<version>/nixos-bootstrapper-linux-amd64.tar.gz' \
  -o nixos-bootstrapper-linux-amd64.tar.gz
```

```bash
printf 'sha256-%s\n' "$(
  openssl dgst -sha256 -binary nixos-bootstrapper-linux-amd64.tar.gz \
    | base64 \
    | tr -d '\n'
)"
```

Use the result in `nix-core/pkgs/nixos-bootstrapper.nix`:

```nix
version = "0.1.50";
sha256 = "sha256-...";
```

This hashes the `.tar.gz` archive itself (not an unpacked directory), because the package uses `fetchurl`.

## Releases

Releases are published manually through GitHub Actions:

1. Open **Actions** → **Build and publish release**.
2. Click **Run workflow**.
3. Select the source branch/commit to release.
4. Enter a new semantic version, for example `0.1.52` (the `v` prefix is optional).
5. Start the workflow.

The workflow validates that the version is new, runs `go test ./...`, builds a static Linux amd64 binary, and publishes a GitHub Release tagged `v<version>`.

Each release contains:
- `nixos-bootstrapper-linux-amd64.tar.gz`
- `nixos-bootstrapper-linux-amd64.tar.gz.sha256`

The archive checksum is for the `.tar.gz` file itself. Use the corresponding release version in `nix-core/pkgs/nixos-bootstrapper.nix`.
