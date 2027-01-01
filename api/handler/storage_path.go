package handler

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/gin-gonic/gin"
)

// storageUnavailableCode is the machine-readable code for "the configured target
// storage cannot be used". It is deliberately distinct from an invalid request:
// callers use it to tell an operator-side configuration problem (missing drive or
// mount point, insufficient permission) apart from a bug in Knox itself.
const storageUnavailableCode = "STORAGE_UNAVAILABLE"

// storageUnavailableError marks a library/filesystem root that cannot be written to.
//
// Background: when a library path points at a drive that is no longer present (the
// local K: was unmounted), the old code let os.MkdirAll's IO error bubble up as a
// generic 500. The caller (PowerCMS) could only report "Knox upload failed http 500"
// and mistook a configuration problem for an internal Knox fault. Such failures are
// now reported as 409 + STORAGE_UNAVAILABLE with the offending path and reason.
type storageUnavailableError struct {
	Path   string
	Reason string
}

func (e *storageUnavailableError) Error() string {
	return "storage unavailable: " + e.Path + " (" + e.Reason + ")"
}

// wrapStorageError attributes a filesystem write failure to unusable target storage
// (disk full, permission denied, disconnected path). Already-classified errors pass
// through unchanged.
func wrapStorageError(path string, err error) error {
	if err == nil {
		return nil
	}
	var unavailable *storageUnavailableError
	if errors.As(err, &unavailable) {
		return err
	}
	return &storageUnavailableError{Path: path, Reason: err.Error()}
}

// verifyStoragePathReachable reports whether dir can be used as a write target:
// either it already exists, or its nearest existing ancestor is usable (os.MkdirAll
// will create the intermediate levels). Unrecoverable situations such as a missing
// drive letter or mount point return a storageUnavailableError.
//
// A path whose ancestor exists but is not a directory is also treated as unusable.
//
// It performs only local os.Stat calls, so it is cheap enough to run per library on
// an opt-in basis (see ListLibraries' with_path_status query parameter).
func verifyStoragePathReachable(dir string) error {
	requested := filepath.Clean(strings.TrimSpace(dir))
	if requested == "" || requested == "." {
		return nil
	}
	probe := requested
	for {
		info, err := os.Stat(probe)
		if err == nil {
			if !info.IsDir() {
				return &storageUnavailableError{Path: requested, Reason: "not a directory: " + probe}
			}
			return nil
		}
		if !os.IsNotExist(err) {
			return &storageUnavailableError{Path: requested, Reason: err.Error()}
		}
		parent := filepath.Dir(probe)
		if parent == probe {
			// Walked up to the filesystem root without finding anything that exists:
			// the drive letter / mount point itself is gone.
			return &storageUnavailableError{Path: requested, Reason: "drive or mount point not found: " + probe}
		}
		probe = parent
	}
}

// respondUploadError classifies upload / directory-creation failures. Unusable target
// storage becomes 409 + STORAGE_UNAVAILABLE (with path and reason), everything else is
// returned with fallbackStatus.
func respondUploadError(c *gin.Context, err error, fallbackStatus int) {
	var unavailable *storageUnavailableError
	if errors.As(err, &unavailable) {
		c.JSON(http.StatusConflict, gin.H{
			"error":  unavailable.Error(),
			"code":   storageUnavailableCode,
			"path":   unavailable.Path,
			"reason": unavailable.Reason,
		})
		return
	}
	c.JSON(fallbackStatus, gin.H{"error": err.Error()})
}
