package main

import (
 "archive/tar"
 "bytes"
 "compress/gzip"
 "context"
 "crypto/sha256"
 "encoding/hex"
 "encoding/json"
 "fmt"
 "io"
 "net/http"
 "os"
 "path/filepath"
 "regexp"
 "strconv"
 "strings"
 "time"
)

const (
 releaseAPIURL = "https://api.github.com/repos/withoutboat/nixos-bootstrapper/releases/latest"
 releaseAssetName = "nixos-bootstrapper-linux-amd64.tar.gz"
 checksumAssetName = releaseAssetName + ".sha256"
 maxReleaseArchiveSize = 50 << 20
 maxReleaseBinarySize = 100 << 20
)

var versionPattern = regexp.MustCompile("^v?(\\d+)\\.(\\d+)\\.(\\d+)$")

type githubRelease struct {
 TagName string `json:"tag_name"`
 Assets []struct {
  Name string `json:"name"`
  BrowserDownloadURL string `json:"browser_download_url"`
 } `json:"assets"`
}

func compareSemanticVersions(a, b string) (int, bool) {
 parse := func(value string) ([3]int, bool) {
  match := versionPattern.FindStringSubmatch(strings.TrimSpace(value))
  if match == nil { return [3]int{}, false }
  var parts [3]int
  for i := range parts {
   n, err := strconv.Atoi(match[i+1])
   if err != nil { return [3]int{}, false }
   parts[i] = n
  }
  return parts, true
 }
 left, okLeft := parse(a)
 right, okRight := parse(b)
 if !okLeft || !okRight { return 0, false }
 for i := range left {
  if left[i] < right[i] { return -1, true }
  if left[i] > right[i] { return 1, true }
 }
 return 0, true
}

func parseSHA256Checksum(data []byte) ([32]byte, error) {
 var result [32]byte
 fields := strings.Fields(string(data))
 if len(fields) == 0 { return result, fmt.Errorf("checksum file is empty") }
 sum := strings.TrimPrefix(strings.TrimSpace(fields[0]), "sha256:")
 if len(sum) != 64 { return result, fmt.Errorf("invalid SHA-256 checksum length") }
 decoded, err := hex.DecodeString(sum)
 if err != nil { return result, fmt.Errorf("invalid SHA-256 checksum: %w", err) }
 copy(result[:], decoded)
 return result, nil
}

func downloadLimited(ctx context.Context, client *http.Client, url string, limit int64) ([]byte, error) {
 req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
 if err != nil { return nil, err }
 req.Header.Set("User-Agent", "nixos-bootstrapper/"+Version)
 resp, err := client.Do(req)
 if err != nil { return nil, err }
 defer resp.Body.Close()
 if resp.StatusCode != http.StatusOK { return nil, fmt.Errorf("GET %s returned HTTP %s", url, resp.Status) }
 body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
 if err != nil { return nil, err }
 if int64(len(body)) > limit { return nil, fmt.Errorf("download from %s exceeds %d bytes", url, limit) }
 return body, nil
}

func extractReleaseBinary(archive []byte, expectedHash [32]byte) (string, error) {
 actualHash := sha256.Sum256(archive)
 if actualHash != expectedHash { return "", fmt.Errorf("release archive SHA-256 mismatch: got %x, expected %x", actualHash, expectedHash) }
 gz, err := gzip.NewReader(bytes.NewReader(archive))
 if err != nil { return "", fmt.Errorf("open release archive: %w", err) }
 defer gz.Close()
 tr := tar.NewReader(gz)
 var binaryData []byte
 for {
  header, err := tr.Next()
  if err == io.EOF { break }
  if err != nil { return "", fmt.Errorf("read release archive: %w", err) }
  if filepath.Base(header.Name) != "nixos-bootstrapper" { continue }
  if header.Typeflag != tar.TypeReg && header.Typeflag != tar.TypeRegA { return "", fmt.Errorf("release binary entry is not a regular file") }
  if header.Size <= 0 || header.Size > maxReleaseBinarySize { return "", fmt.Errorf("release binary has invalid size %d", header.Size) }
  if binaryData != nil { return "", fmt.Errorf("release archive contains multiple bootstrapper binaries") }
  binaryData, err = io.ReadAll(io.LimitReader(tr, maxReleaseBinarySize+1))
  if err != nil { return "", fmt.Errorf("extract release binary: %w", err) }
  if int64(len(binaryData)) != header.Size { return "", fmt.Errorf("release binary size mismatch") }
 }
 if len(binaryData) == 0 { return "", fmt.Errorf("release archive does not contain nixos-bootstrapper") }
 dir, err := os.MkdirTemp("/tmp", "nixos-bootstrapper-update-*")
 if err != nil { return "", fmt.Errorf("create update directory: %w", err) }
 binaryPath := filepath.Join(dir, "nixos-bootstrapper")
 if err := os.WriteFile(binaryPath, binaryData, 0755); err != nil {
  _ = os.RemoveAll(dir)
  return "", fmt.Errorf("write updated bootstrapper: %w", err)
 }
 return binaryPath, nil
}

func fetchLatestRelease(ctx context.Context, client *http.Client) (githubRelease, string, string, error) {
 var release githubRelease
 body, err := downloadLimited(ctx, client, releaseAPIURL, 1<<20)
 if err != nil { return release, "", "", fmt.Errorf("query latest GitHub release: %w", err) }
 if err := json.Unmarshal(body, &release); err != nil { return release, "", "", fmt.Errorf("decode latest GitHub release: %w", err) }
 if release.TagName == "" { return release, "", "", fmt.Errorf("latest GitHub release has no tag") }
 var archiveURL, checksumURL string
 for _, asset := range release.Assets {
  switch asset.Name {
  case releaseAssetName: archiveURL = asset.BrowserDownloadURL
  case checksumAssetName: checksumURL = asset.BrowserDownloadURL
  }
 }
 if archiveURL == "" || checksumURL == "" { return release, "", "", fmt.Errorf("release %s is missing the Linux amd64 archive or its checksum", release.TagName) }
 return release, archiveURL, checksumURL, nil
}

func downloadLatestReleaseBinary(force bool) (string, string, bool, error) {
 ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
 defer cancel()
 client := &http.Client{Timeout: 2*time.Minute}
 release, archiveURL, checksumURL, err := fetchLatestRelease(ctx, client)
 if err != nil { return "", "", false, err }
 if !force {
  if comparison, valid := compareSemanticVersions(Version, release.TagName); valid && comparison >= 0 {
   return "", release.TagName, false, nil
  }
 }
 checksumData, err := downloadLimited(ctx, client, checksumURL, 1024)
 if err != nil { return "", "", false, fmt.Errorf("download release checksum: %w", err) }
 expectedHash, err := parseSHA256Checksum(checksumData)
 if err != nil { return "", "", false, err }
 archive, err := downloadLimited(ctx, client, archiveURL, maxReleaseArchiveSize)
 if err != nil { return "", "", false, fmt.Errorf("download release archive: %w", err) }
 binaryPath, err := extractReleaseBinary(archive, expectedHash)
 if err != nil { return "", "", false, err }
 return binaryPath, release.TagName, true, nil
}

func replaceExecutableFile(sourcePath, destinationPath string) error {
	source, err := os.Open(sourcePath)
	if err != nil {
		return fmt.Errorf("open downloaded executable: %w", err)
	}
	defer source.Close()

	destinationDir := filepath.Dir(destinationPath)
	temp, err := os.CreateTemp(destinationDir, ".nixos-bootstrapper-update-*")
	if err != nil {
		return fmt.Errorf("create temporary executable beside current binary: %w", err)
	}
	tempPath := temp.Name()
	defer os.Remove(tempPath)

	if _, err := io.Copy(temp, source); err != nil {
		_ = temp.Close()
		return fmt.Errorf("copy updated executable: %w", err)
	}
	if err := temp.Chmod(0755); err != nil {
		_ = temp.Close()
		return fmt.Errorf("set updated executable permissions: %w", err)
	}
	if err := temp.Sync(); err != nil {
		_ = temp.Close()
		return fmt.Errorf("sync updated executable: %w", err)
	}
	if err := temp.Close(); err != nil {
		return fmt.Errorf("close updated executable: %w", err)
	}
	if err := os.Rename(tempPath, destinationPath); err != nil {
		return fmt.Errorf("atomically replace current executable: %w", err)
	}
	if dir, err := os.Open(destinationDir); err == nil {
		_ = dir.Sync()
		_ = dir.Close()
	}
	return nil
}

// persistUpdatedBootstrapper updates the USB/workspace copy when its mount is
// writable. Read-only ISO media falls back to the verified /tmp executable.
func persistUpdatedBootstrapper(downloadedPath string) string {
	currentPath, err := os.Executable()
	if err != nil {
		fmt.Printf("[UPDATE] Cannot locate current executable; using temporary copy: %v\\n", err)
		return downloadedPath
	}
	currentPath, err = filepath.Abs(currentPath)
	if err != nil {
		return downloadedPath
	}
	info, err := os.Lstat(currentPath)
	if err != nil || !info.Mode().IsRegular() {
		return downloadedPath
	}
	if err := replaceExecutableFile(downloadedPath, currentPath); err != nil {
		fmt.Printf("[UPDATE] Current media is not writable; using verified temporary copy: %v\\n", err)
		return downloadedPath
	}
	fmt.Printf("[UPDATE] Persisted updated executable at %s\\n", currentPath)
	return currentPath
}

func ensureLatestBootstrapper() (string, bool, error) {
 fmt.Printf("[UPDATE] Checking latest bootstrapper release (current: %s)...\n", Version)
 binaryPath, latest, updated, err := downloadLatestReleaseBinary(false)
 if err != nil { return "", false, err }
 if !updated {
  fmt.Printf("[UPDATE] Bootstrapper is up to date (%s).\n", latest)
  return "", false, nil
 }
 fmt.Printf("[UPDATE] Verified and downloaded %s. Restarting with the updated binary...\n", latest)
 return binaryPath, true, nil
}
