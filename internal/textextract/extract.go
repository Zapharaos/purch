package textextract

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Zapharaos/purch-backend/internal/storage"
	"github.com/spf13/viper"
	"go.uber.org/zap"
)

// minMeaningfulChars is the extracted-text length below which a PDF is assumed to
// have no embedded text layer (i.e. a scan), triggering the OCR fallback.
const minMeaningfulChars = 16

// extract materializes the attachment blob and runs the appropriate extractor,
// returning the text and the text_status to persist. A returned error means the
// extraction genuinely failed (status StatusFailed); StatusUnsupported is a
// clean "nothing to index here" outcome with a nil error.
func extract(job Job) (string, string, error) {
	if storage.R() == nil {
		return "", StatusFailed, errors.New("storage backend not configured")
	}

	kind := kindOf(job)
	switch {
	case kind == kindOther:
		return "", StatusUnsupported, nil
	case kind == kindImage && !ocrEnabled():
		// Images can only be read via OCR; skip cleanly when OCR is off.
		return "", StatusUnsupported, nil
	}

	path, cleanup, err := materialize(job)
	if err != nil {
		return "", StatusFailed, err
	}
	defer cleanup()

	var text string
	switch kind {
	case kindPDF:
		text, err = extractPDF(path)
	case kindImage:
		text, err = ocrImage(path)
	}
	if err != nil {
		return "", StatusFailed, err
	}
	return strings.TrimSpace(text), StatusDone, nil
}

// extractPDF pulls the embedded text layer with pdftotext. When that yields
// little or no text and OCR is enabled, it falls back to rasterizing + OCR,
// which handles scanned PDFs.
func extractPDF(path string) (string, error) {
	text, err := runPDFToText(path)
	if err != nil {
		return "", err
	}
	if len(strings.TrimSpace(text)) >= minMeaningfulChars || !ocrEnabled() {
		return text, nil
	}

	ocrText, ocrErr := ocrPDF(path)
	if ocrErr != nil {
		// Keep whatever (possibly empty) text layer we found rather than failing
		// the whole job on an OCR hiccup.
		zap.L().Warn("textextract: OCR fallback failed, keeping embedded text layer", zap.Error(ocrErr))
		return text, nil
	}
	return ocrText, nil
}

// runPDFToText runs `pdftotext -q <path> -` (output to stdout).
func runPDFToText(path string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), textTimeout())
	defer cancel()
	return runCmd(ctx, binPath("documents.pdftotext_path", "pdftotext"), "-q", path, "-")
}

// ocrImage OCRs a single image file with Tesseract, printing to stdout.
func ocrImage(path string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), ocrTimeout())
	defer cancel()
	return runCmd(ctx, binPath("documents.ocr.tesseract_path", "tesseract"),
		path, "stdout", "-l", ocrLanguages())
}

// ocrPDF rasterizes each page to PNG (pdftoppm) then OCRs them in order.
func ocrPDF(path string) (string, error) {
	dir, err := os.MkdirTemp("", "textextract-ocr-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)

	prefix := filepath.Join(dir, "page")
	ctx, cancel := context.WithTimeout(context.Background(), ocrTimeout())
	if _, err := runCmd(ctx, binPath("documents.ocr.pdftoppm_path", "pdftoppm"),
		"-png", "-r", "300", path, prefix); err != nil {
		cancel()
		return "", err
	}
	cancel()

	pages, err := filepath.Glob(prefix + "*.png")
	if err != nil {
		return "", err
	}
	sort.Strings(pages)

	var sb strings.Builder
	for _, p := range pages {
		txt, err := ocrImage(p)
		if err != nil {
			return "", err
		}
		sb.WriteString(txt)
		sb.WriteString("\n")
	}
	return sb.String(), nil
}

// runCmd executes a command with a context timeout, capturing stdout and stderr
// separately so the error carries the tool's diagnostic output.
func runCmd(ctx context.Context, name string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("%s: %w (stderr: %s)", name, err, strings.TrimSpace(stderr.String()))
	}
	return stdout.String(), nil
}

// materialize copies the blob to a temp file (the CLI tools read files) and
// returns its path plus a cleanup func.
func materialize(job Job) (string, func(), error) {
	rc, err := storage.R().Open(job.StorageKey)
	if err != nil {
		return "", nil, err
	}
	defer rc.Close()

	tmp, err := os.CreateTemp("", "textextract-*"+filepath.Ext(job.StorageKey))
	if err != nil {
		return "", nil, err
	}
	if _, err := io.Copy(tmp, rc); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return "", nil, err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name())
		return "", nil, err
	}
	return tmp.Name(), func() { os.Remove(tmp.Name()) }, nil
}

// --- classification -----------------------------------------------------------

const (
	kindPDF   = "pdf"
	kindImage = "image"
	kindOther = "other"
)

var imageExts = map[string]struct{}{
	".png": {}, ".jpg": {}, ".jpeg": {}, ".webp": {}, ".tif": {}, ".tiff": {}, ".bmp": {}, ".gif": {},
}

// kindOf classifies an attachment from its mime type, falling back to the file
// extension (mime_type may be empty).
func kindOf(job Job) string {
	m := strings.ToLower(job.MimeType)
	ext := strings.ToLower(filepath.Ext(job.StorageKey))
	switch {
	case strings.Contains(m, "pdf") || ext == ".pdf":
		return kindPDF
	case strings.HasPrefix(m, "image/"):
		return kindImage
	default:
		if _, ok := imageExts[ext]; ok {
			return kindImage
		}
		return kindOther
	}
}

// --- config helpers -----------------------------------------------------------

// ocrEnabled reports whether OCR is both configured and possible: when the
// Tesseract / pdftoppm binaries are missing (e.g. a dev machine without them), OCR
// is skipped once with a warning instead of failing every scanned document.
func ocrEnabled() bool {
	if !viper.GetBool("documents.ocr.enabled") {
		return false
	}
	ocrCheck.Do(func() {
		for _, bin := range []string{binPath("documents.ocr.tesseract_path", "tesseract"), binPath("documents.ocr.pdftoppm_path", "pdftoppm")} {
			if _, err := exec.LookPath(bin); err != nil {
				zap.L().Warn("textextract: OCR enabled but a binary is missing — OCR skipped (scanned documents stay unsearchable)",
					zap.String("binary", bin))
				return
			}
		}
		ocrAvailable = true
	})
	return ocrAvailable
}

var (
	ocrCheck     sync.Once
	ocrAvailable bool
)

func ocrLanguages() string {
	if l := strings.TrimSpace(viper.GetString("documents.ocr.languages")); l != "" {
		return l
	}
	return "fra+eng"
}

func binPath(key, fallback string) string {
	if p := strings.TrimSpace(viper.GetString(key)); p != "" {
		return p
	}
	return fallback
}

func textTimeout() time.Duration { return secondsOr("documents.extract_timeout_seconds", 30) }
func ocrTimeout() time.Duration  { return secondsOr("documents.ocr.timeout_seconds", 120) }

func secondsOr(key string, fallback int) time.Duration {
	s := viper.GetInt(key)
	if s <= 0 {
		s = fallback
	}
	return time.Duration(s) * time.Second
}
