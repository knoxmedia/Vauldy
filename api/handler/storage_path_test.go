package handler

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// verifyStoragePathReachable is the guard that turns a dead library root (e.g. an
// unmounted K: drive) into an explicit STORAGE_UNAVAILABLE instead of letting
// os.MkdirAll surface an opaque IO error as a 500.
func TestVerifyStoragePathReachableAcceptsExistingDir(t *testing.T) {
	if err := verifyStoragePathReachable(t.TempDir()); err != nil {
		t.Fatalf("existing dir should be reachable, got %v", err)
	}
}

// A not-yet-existing directory whose ancestor exists is fine: os.MkdirAll creates
// the intermediate levels during upload.
func TestVerifyStoragePathReachableAcceptsCreatableDir(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "a", "b", "c")
	if err := verifyStoragePathReachable(dir); err != nil {
		t.Fatalf("creatable dir should be reachable, got %v", err)
	}
}

func TestVerifyStoragePathReachableIgnoresEmptyPath(t *testing.T) {
	if err := verifyStoragePathReachable("   "); err != nil {
		t.Fatalf("blank path should be a no-op, got %v", err)
	}
}

// A path nested below a regular file can never be created; this stands in for any
// unusable root and behaves the same on Windows and Unix.
func TestVerifyStoragePathReachableRejectsPathUnderFile(t *testing.T) {
	file := filepath.Join(t.TempDir(), "not-a-dir")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatalf("write file: %v", err)
	}
	target := filepath.Join(file, "movies")

	err := verifyStoragePathReachable(target)
	if err == nil {
		t.Fatal("expected unreachable path to fail")
	}
	var unavailable *storageUnavailableError
	if !errors.As(err, &unavailable) {
		t.Fatalf("expected storageUnavailableError, got %T: %v", err, err)
	}
	if unavailable.Path == "" || unavailable.Reason == "" {
		t.Fatalf("error should carry path and reason, got %+v", unavailable)
	}
}

// The original incident: a library on a drive letter that no longer exists.
// Windows-only because other platforms have no equivalent of an absent root.
func TestVerifyStoragePathReachableRejectsMissingDrive(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("missing drive letters are Windows-specific")
	}
	var missing string
	for c := 'Z'; c >= 'A'; c-- {
		root := string(c) + ":\\"
		if _, err := os.Stat(root); err != nil {
			missing = root
			break
		}
	}
	if missing == "" {
		t.Skip("every drive letter is in use")
	}
	err := verifyStoragePathReachable(filepath.Join(missing, "movies", "4K"))
	if err == nil {
		t.Fatalf("expected %s to be unreachable", missing)
	}
	var unavailable *storageUnavailableError
	if !errors.As(err, &unavailable) {
		t.Fatalf("expected storageUnavailableError, got %T: %v", err, err)
	}
}

func TestWrapStorageErrorClassifiesPlainIOError(t *testing.T) {
	wrapped := wrapStorageError(`K:\movies`, os.ErrPermission)
	var unavailable *storageUnavailableError
	if !errors.As(wrapped, &unavailable) {
		t.Fatalf("expected storageUnavailableError, got %T", wrapped)
	}
	if unavailable.Path != `K:\movies` || unavailable.Reason == "" {
		t.Fatalf("unexpected detail: %+v", unavailable)
	}

	// Already-classified errors pass through unchanged (no double wrapping).
	original := &storageUnavailableError{Path: "p", Reason: "r"}
	if got := wrapStorageError("other", original); got != error(original) {
		t.Fatalf("expected passthrough, got %v", got)
	}
	if wrapStorageError("p", nil) != nil {
		t.Fatal("nil error should stay nil")
	}
}
