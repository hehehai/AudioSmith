package core

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestWriteFileAtomicPermsAndReplace(t *testing.T) {
	dir := t.TempDir()

	secret := filepath.Join(dir, "secret.txt")
	if err := WriteFileAtomic(secret, []byte("api-key"), 0o600); err != nil {
		t.Fatalf("WriteFileAtomic(0600): %v", err)
	}
	fi, err := os.Stat(secret)
	if err != nil {
		t.Fatal(err)
	}
	if got := fi.Mode().Perm(); got != 0o600 {
		t.Fatalf("perm = %#o, want 0600", got)
	}
	if got, _ := os.ReadFile(secret); string(got) != "api-key" {
		t.Fatalf("content = %q, want api-key", got)
	}

	pub := filepath.Join(dir, "pub.txt")
	if err := WriteFileAtomic(pub, []byte("v1"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := WriteFileAtomic(pub, []byte("v2"), 0o644); err != nil {
		t.Fatal(err)
	}
	fi, err = os.Stat(pub)
	if err != nil {
		t.Fatal(err)
	}
	if got := fi.Mode().Perm(); got != 0o644 {
		t.Fatalf("perm = %#o, want 0644", got)
	}
	if got, _ := os.ReadFile(pub); string(got) != "v2" {
		t.Fatalf("content = %q, want v2", got)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		t.Fatalf("leftover temp files in dir: %d entries", len(entries))
	}
}

func TestWriteAtomicFailureCleanupAndNoSymlinkFollow(t *testing.T) {
	dir := t.TempDir()
	dst := filepath.Join(dir, "keep.txt")
	if err := os.WriteFile(dst, []byte("original"), 0o644); err != nil {
		t.Fatal(err)
	}

	sentinel := errors.New("boom")
	err := WriteAtomic(dst, 0o644, func(f *os.File) error {
		_, _ = f.WriteString("partial")
		return sentinel
	})
	if !errors.Is(err, sentinel) {
		t.Fatalf("err = %v, want %v", err, sentinel)
	}
	if got, _ := os.ReadFile(dst); string(got) != "original" {
		t.Fatalf("target modified on failure: %q", got)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Fatalf("temp file leaked after failure: %d entries", len(entries))
	}

	// Missing parent directory fails without creating it.
	missing := filepath.Join(dir, "nope", "file.txt")
	if err := WriteFileAtomic(missing, []byte("x"), 0o644); err == nil {
		t.Fatal("expected error for missing parent directory")
	}

	// Planted "<dst>.tmp" symlink must not be followed.
	victim := filepath.Join(t.TempDir(), "victim.txt")
	if err := os.WriteFile(victim, []byte("safe"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(victim, dst+".tmp"); err != nil {
		t.Fatal(err)
	}
	if err := WriteFileAtomic(dst, []byte("updated"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(victim); string(got) != "safe" {
		t.Fatalf("victim touched through symlink: %q", got)
	}
	if got, _ := os.ReadFile(dst); string(got) != "updated" {
		t.Fatalf("dst = %q, want updated", got)
	}
}
