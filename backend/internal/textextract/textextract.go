// Package textextract runs background text extraction over uploaded purchase
// attachments so their content becomes searchable. Text-based PDFs are handled
// with pdftotext; scanned PDFs and images fall back to OCR (Tesseract) when
// documents.ocr.enabled is set. Extraction is asynchronous and best-effort: the
// upload path enqueues a job and returns immediately, and anything not processed
// (queue full, crash, feature toggled on later) is retried by the startup
// backfill, which sweeps every attachment still marked text_status='pending'.
package textextract

import (
	"github.com/Zapharaos/purch-backend/internal/purchases"
	"github.com/Zapharaos/purch-backend/internal/utils"
	"github.com/google/uuid"
	"github.com/spf13/viper"
	"go.uber.org/zap"
)

// text_status values persisted on purchase_attachments.
const (
	StatusPending     = "pending"
	StatusDone        = "done"
	StatusUnsupported = "unsupported"
	StatusFailed      = "failed"
)

// queueCapacity bounds the in-memory backlog. Overflow is not lost: the job is
// dropped and recovered by the next startup backfill.
const queueCapacity = 256

// backfillLimit caps how many pending attachments a single startup sweep loads.
// Anything beyond it is handled by a subsequent restart.
const backfillLimit = 2000

// Job carries everything a worker needs to extract text without re-reading the
// attachment metadata. All fields are known at upload time.
type Job struct {
	AttachmentID uuid.UUID
	UserID       uuid.UUID
	StorageKey   string
	MimeType     string
}

var queue chan Job

// Start launches the worker pool and kicks off the initial backfill. It is called
// once from app.Init when documents.extract_text is enabled.
func Start() {
	concurrency := viper.GetInt("documents.worker_concurrency")
	if concurrency < 1 {
		concurrency = 2
	}

	queue = make(chan Job, queueCapacity)
	for i := 0; i < concurrency; i++ {
		go worker(queue)
	}
	go utils.Safely("text extraction backfill", func() { backfill(queue) })

	zap.L().Info("Text extraction worker started",
		zap.Int("concurrency", concurrency),
		zap.Bool("ocr", ocrEnabled()))
}

// Enqueue submits a job for background extraction. Non-blocking: if the queue is
// full the job is dropped (the attachment stays text_status='pending' and is
// picked up by the next startup backfill). A no-op when the worker is disabled.
func Enqueue(job Job) {
	q := queue
	if q == nil {
		return
	}
	select {
	case q <- job:
	default:
		zap.L().Warn("textextract: queue full, deferring to backfill",
			zap.String("attachment", job.AttachmentID.String()))
	}
}

// worker drains the queue, extracting and persisting text for each job.
func worker(q <-chan Job) {
	for job := range q {
		utils.Safely("text extraction", func() { process(job) })
	}
}

// process runs extraction for a single job and stores the result. Failures are
// recorded on the row (text_status='failed') rather than propagated.
func process(job Job) {
	text, status, err := extract(job)

	var errMsg string
	if err != nil {
		errMsg = err.Error()
		zap.L().Warn("textextract: extraction failed",
			zap.String("attachment", job.AttachmentID.String()), zap.Error(err))
	}

	if err := purchases.R().SetAttachmentText(job.AttachmentID, text, status, errMsg); err != nil {
		zap.L().Error("textextract: failed to persist extracted text",
			zap.String("attachment", job.AttachmentID.String()), zap.Error(err))
	}
}

// backfill enqueues every attachment still awaiting extraction. Runs once at
// startup, covering documents uploaded before the feature existed, jobs dropped
// on a full queue, and work interrupted by a restart.
func backfill(q chan<- Job) {
	pending, err := purchases.R().ListPendingAttachments(backfillLimit)
	if err != nil {
		zap.L().Warn("textextract: backfill query failed", zap.Error(err))
		return
	}
	if len(pending) == 0 {
		return
	}

	zap.L().Info("textextract: backfilling pending attachments", zap.Int("count", len(pending)))
	for _, att := range pending {
		q <- Job{
			AttachmentID: att.ID,
			UserID:       att.UserID,
			StorageKey:   att.StorageKey,
			MimeType:     att.MimeType,
		}
	}
	if len(pending) == backfillLimit {
		zap.L().Warn("textextract: backfill hit its cap; remaining items will be processed on the next restart",
			zap.Int("cap", backfillLimit))
	}
}
