package handler

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"knox-media/pkg/fileutil"
)

// GetUploadExtensions returns the active per-category file extension lists so
// the upload UI can filter the file picker by library type. Categories follow
// fileutil.GuessFileType (video / audio / image / document).
func (h *Handler) GetUploadExtensions(c *gin.Context) {
	c.JSON(http.StatusOK, fileutil.ActiveExtensionLists())
}
