package main

import (
 "archive/tar"
 "bytes"
 "compress/gzip"
 "crypto/sha256"
 "encoding/hex"
 "os"
 "path/filepath"
 "testing"
)

func TestCompareSemanticVersions(t *testing.T) {
 tests := []struct { current, latest string; want int; valid bool }{
  {"0.2.20", "v0.2.21", -1, true},
  {"v1.2.3", "1.2.3", 0, true},
  {"1.10.0", "1.9.9", 1, true},
  {"dev", "v0.2.21", 0, false},
 }
 for _, tt := range tests {
  got, valid := compareSemanticVersions(tt.current, tt.latest)
  if got != tt.want || valid != tt.valid { t.Errorf("compareSemanticVersions(%q, %q) = (%d, %t), want (%d, %t)", tt.current, tt.latest, got, valid, tt.want, tt.valid) }
 }
}

func TestParseSHA256Checksum(t *testing.T) {
 want := sha256.Sum256([]byte("release"))
 got, err := parseSHA256Checksum([]byte(hex.EncodeToString(want[:]) + "  archive.tar.gz\n"))
 if err != nil { t.Fatal(err) }
 if got != want { t.Fatalf("checksum mismatch: got %x, want %x", got, want) }
 if _, err := parseSHA256Checksum([]byte("not-a-checksum")); err == nil { t.Fatal("expected malformed checksum to fail") }
}

func TestExtractReleaseBinaryVerifiesChecksumAndExtractsOnlyBinary(t *testing.T) {
 var archive bytes.Buffer
 gz := gzip.NewWriter(&archive)
 tw := tar.NewWriter(gz)
 binary := []byte("test executable")
 if err := tw.WriteHeader(&tar.Header{Name: "nixos-bootstrapper", Mode: 0755, Size: int64(len(binary)), Typeflag: tar.TypeReg}); err != nil { t.Fatal(err) }
 if _, err := tw.Write(binary); err != nil { t.Fatal(err) }
 if err := tw.Close(); err != nil { t.Fatal(err) }
 if err := gz.Close(); err != nil { t.Fatal(err) }
 data := archive.Bytes()
 path, err := extractReleaseBinary(data, sha256.Sum256(data))
 if err != nil { t.Fatal(err) }
 defer func() { _ = os.RemoveAll(filepath.Dir(path)) }()
 got, err := os.ReadFile(path)
 if err != nil { t.Fatal(err) }
 if !bytes.Equal(got, binary) { t.Fatalf("extracted binary = %q, want %q", got, binary) }
 if _, err := extractReleaseBinary(data, sha256.Sum256([]byte("wrong"))); err == nil { t.Fatal("expected checksum mismatch to fail") }
}


func TestReplaceExecutableFileAtomically(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "downloaded")
	destination := filepath.Join(dir, "current")
	want := []byte("new executable")
	if err := os.WriteFile(source, want, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(destination, []byte("old executable"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := replaceExecutableFile(source, destination); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(destination)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("replacement = %q, want %q", got, want)
	}
	info, err := os.Stat(destination)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0755 {
		t.Fatalf("replacement mode = %o, want 755", info.Mode().Perm())
	}
}
