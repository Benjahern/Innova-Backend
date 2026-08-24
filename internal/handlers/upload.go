package handlers

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/labstack/echo/v4"
)

const maxUploadSize int64 = 2 * 1024 * 1024

var supportedImageContentTypes = map[string]struct{}{
	"image/jpeg": {},
	"image/png":  {},
	"image/webp": {},
}

var supportedImageExtensions = map[string]struct{}{
	".jpg":  {},
	".jpeg": {},
	".png":  {},
	".webp": {},
}

func uploadFile(c echo.Context, fieldName, subDir string) (string, error) {
	uploadsDir := filepath.Join("/app/uploads", subDir)
	if err := os.MkdirAll(uploadsDir, 0755); err != nil {
		return "", fmt.Errorf("failed to create directory: %w", err)
	}

	file, err := c.FormFile(fieldName)
	if err != nil {
		return "", fmt.Errorf("no file provided: %w", err)
	}
	if file.Size > maxUploadSize {
		return "", fmt.Errorf("file exceeds the 2 MB limit")
	}
	if file.Size == 0 {
		return "", fmt.Errorf("file is empty")
	}

	originalName := filepath.Base(file.Filename)
	ext := strings.ToLower(filepath.Ext(originalName))
	if _, ok := supportedImageExtensions[ext]; !ok {
		return "", fmt.Errorf("unsupported file type")
	}

	src, err := file.Open()
	if err != nil {
		return "", fmt.Errorf("failed to open file: %w", err)
	}
	defer src.Close()

	sample := make([]byte, 512)
	read, readErr := src.Read(sample)
	if readErr != nil && readErr != io.EOF {
		return "", fmt.Errorf("failed to inspect file: %w", readErr)
	}
	contentType := http.DetectContentType(sample[:read])
	if _, ok := supportedImageContentTypes[contentType]; !ok {
		return "", fmt.Errorf("unsupported file type")
	}
	if _, err := src.Seek(0, io.SeekStart); err != nil {
		return "", fmt.Errorf("failed to rewind file: %w", err)
	}

	safeName := strings.ReplaceAll(originalName, " ", "_")
	safeName = strings.ReplaceAll(safeName, "'", "")
	safeName = strings.ReplaceAll(safeName, "\"", "")
	filename := fmt.Sprintf("%d_%s", time.Now().UnixNano(), safeName)

	dst, err := os.Create(filepath.Join(uploadsDir, filename))
	if err != nil {
		return "", fmt.Errorf("failed to create file: %w", err)
	}
	defer dst.Close()

	if _, err = io.Copy(dst, src); err != nil {
		_ = os.Remove(filepath.Join(uploadsDir, filename))
		return "", fmt.Errorf("failed to copy file: %w", err)
	}

	return fmt.Sprintf("/uploads/%s/%s", subDir, filename), nil
}
