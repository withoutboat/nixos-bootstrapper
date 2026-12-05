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

## Mandatory bootstrapper self-update

Every normal launch checks the latest stable GitHub Release before displaying the installer or allowing disk operations. If a newer release exists, the bootstrapper downloads the Linux amd64 archive and its published SHA-256 checksum, verifies the archive, extracts the executable into a temporary directory, and replaces itself with the verified binary using `exec`.

The release workflow embeds its semantic version in the binary. Diagnostic commands such as `--check` and `--upload-crash-log` bypass the startup update check. If GitHub is unreachable, release assets are missing, or checksum verification fails, startup stops safely; installation does not continue with an unverified or stale binary.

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

After cloning the first-party repositories and selecting a host, the bootstrapper generates hardware/kernel details with `nixos-generate-config --no-filesystems`, then adds the planned target layout explicitly: encrypted ext4 root at `/dev/mapper/cryptroot` and EFI at `/efi`. For an existing EFI partition its UUID is resolved before installation; for a newly created partition the stable GPT partlabel is used. The partitioner mounts EFI at `/mnt/efi` in both cases, matching the host profiles. This avoids accidentally capturing the Live ISO's mounted filesystems in the target configuration.

Before touching the target disk, the bootstrapper performs one Nix preflight check against the exact local workspace and the same first-party input overrides used for installation:

- `nix eval ...system.build.toplevel.drvPath --no-write-lock-file --show-trace` — evaluates the selected host's final system derivation without building its system closure or walking unrelated flake outputs.

The complete system closure is built only once, by `nixos-install`. This avoids duplicating the expensive build during preflight. Third-party inputs remain pinned; the first-party repositories are supplied through local `--override-input` paths.

The same checks can be rerun without starting an installation, provided the workspace, generated host files, and transient age key are still present in the current Live ISO session:

```bash
nixos-bootstrapper --check <host>
```

This command does not partition disks or install NixOS.
4. Confirm installation and wait for completion.

⚠️ The selected target disk is erased during installation.

## Non-destructive Nix preflight

The installer automatically evaluates the selected host's system derivation before any disk operation. The full system closure is built later by `nixos-install`. To rerun the non-destructive evaluation check manually in the same Live ISO session after the host configuration and `/tmp/age.key` have been generated:

```bash
nixos-bootstrapper --check <host>
```

The command expects the workspace at `/root/nix/nix-core` and the first-party repositories under `/root/nix/`. It never partitions, formats, mounts, or installs to the target disk.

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

The workflow validates that the version is new, runs `go test ./...`, builds a static Linux amd64 binary with the release version embedded, and publishes a GitHub Release tagged `v<version>`.

Each release contains:
- `nixos-bootstrapper-linux-amd64.tar.gz`
- `nixos-bootstrapper-linux-amd64.tar.gz.sha256`

The archive checksum is for the `.tar.gz` file itself. Use the corresponding release version in `nix-core/pkgs/nixos-bootstrapper.nix`.
