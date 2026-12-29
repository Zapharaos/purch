package mcp

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"time"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spf13/viper"
	"go.uber.org/zap"

	"github.com/Zapharaos/purch-backend/internal/attachmentsvc"
	"github.com/Zapharaos/purch-backend/internal/documents"
	"github.com/Zapharaos/purch-backend/internal/linkpreview"
	"github.com/Zapharaos/purch-backend/internal/purchases"
	"github.com/Zapharaos/purch-backend/internal/storage"
	"github.com/google/uuid"
)

type attachmentListInput struct {
	PurchaseID string `json:"purchaseId" jsonschema:"The purchase id (UUID) whose attachments to list"`
}

type attachmentListOutput struct {
	Attachments []attachmentDTO `json:"attachments"`
}

type attachmentIDInput struct {
	AttachmentID string `json:"attachmentId" jsonschema:"The attachment id (UUID)"`
}

type attachmentReadOutput struct {
	FileName      string `json:"fileName"`
	MimeType      string `json:"mimeType,omitempty"`
	SizeBytes     int64  `json:"sizeBytes"`
	ContentBase64 string `json:"contentBase64" jsonschema:"Base64-encoded file bytes"`
}

type attachmentUploadInput struct {
	PurchaseID    string `json:"purchaseId" jsonschema:"The purchase id (UUID) to attach the file to"`
	FileName      string `json:"fileName" jsonschema:"Original file name, e.g. invoice.pdf"`
	Type          string `json:"type,omitempty" jsonschema:"Attachment type: invoice, payment_proof, cashback_proof or other (default invoice)"`
	MimeType      string `json:"mimeType,omitempty" jsonschema:"MIME type, e.g. application/pdf"`
	ContentBase64 string `json:"contentBase64,omitempty" jsonschema:"Base64-encoded file bytes. Give either this or url"`
	URL           string `json:"url,omitempty" jsonschema:"Public http(s) address of the file, which the server downloads. Give either this or contentBase64"`
}

type attachmentOutput struct {
	Attachment attachmentDTO `json:"attachment"`
}

func toolAttachmentList(ctx context.Context, _ *mcpsdk.CallToolRequest, in attachmentListInput) (*mcpsdk.CallToolResult, attachmentListOutput, error) {
	user, ok := userFromCtx(ctx)
	if !ok {
		return nil, attachmentListOutput{}, errUnauthenticated
	}
	purchaseID, err := uuid.Parse(in.PurchaseID)
	if err != nil {
		return nil, attachmentListOutput{}, fmt.Errorf("invalid purchaseId %q", in.PurchaseID)
	}
	list, err := purchases.R().ListAttachments(user.ID, purchaseID)
	if err != nil {
		return nil, attachmentListOutput{}, toolErr(err, "attachment_list")
	}
	dtos := make([]attachmentDTO, 0, len(list))
	for _, a := range list {
		dtos = append(dtos, toAttachmentDTO(a))
	}
	return nil, attachmentListOutput{Attachments: dtos}, nil
}

func toolAttachmentRead(ctx context.Context, _ *mcpsdk.CallToolRequest, in attachmentIDInput) (*mcpsdk.CallToolResult, attachmentReadOutput, error) {
	user, ok := userFromCtx(ctx)
	if !ok {
		return nil, attachmentReadOutput{}, errUnauthenticated
	}
	attID, err := uuid.Parse(in.AttachmentID)
	if err != nil {
		return nil, attachmentReadOutput{}, fmt.Errorf("invalid attachmentId %q", in.AttachmentID)
	}

	att, rc, err := attachmentsvc.Open(user.ID, attID)
	if err != nil {
		if errors.Is(err, purchases.ErrAttachmentNotFound) {
			return nil, attachmentReadOutput{}, errors.New("attachment not found")
		}
		return nil, attachmentReadOutput{}, toolErr(err, "attachment_read")
	}
	defer rc.Close()

	max := maxUploadBytes()
	if att.SizeBytes > max {
		return nil, attachmentReadOutput{}, fmt.Errorf("attachment is too large to read inline (%d bytes); download it via the HTTP API instead", att.SizeBytes)
	}

	data, err := io.ReadAll(io.LimitReader(rc, max))
	if err != nil {
		return nil, attachmentReadOutput{}, toolErr(err, "attachment_read")
	}
	return nil, attachmentReadOutput{
		FileName:      att.FileName,
		MimeType:      att.MimeType,
		SizeBytes:     att.SizeBytes,
		ContentBase64: base64.StdEncoding.EncodeToString(data),
	}, nil
}

func toolAttachmentUpload(ctx context.Context, _ *mcpsdk.CallToolRequest, in attachmentUploadInput) (*mcpsdk.CallToolResult, attachmentOutput, error) {
	user, ok := userFromCtx(ctx)
	if !ok {
		return nil, attachmentOutput{}, errUnauthenticated
	}
	purchaseID, err := uuid.Parse(in.PurchaseID)
	if err != nil {
		return nil, attachmentOutput{}, fmt.Errorf("invalid purchaseId %q", in.PurchaseID)
	}

	attType := in.Type
	if attType == "" {
		attType = purchases.AttachmentInvoice
	}
	if !purchases.IsValidAttachmentType(attType) {
		return nil, attachmentOutput{}, fmt.Errorf("invalid attachment type %q", attType)
	}

	data, mimeType, err := in.file(ctx)
	if err != nil {
		return nil, attachmentOutput{}, err
	}

	att, err := attachmentsvc.Upload(user.ID, purchaseID, attType, in.FileName, mimeType, bytes.NewReader(data))
	if err != nil {
		if errors.Is(err, purchases.ErrNotFound) {
			return nil, attachmentOutput{}, errors.New("purchase not found")
		}
		return nil, attachmentOutput{}, toolErr(err, "attachment_upload")
	}
	return nil, attachmentOutput{Attachment: toAttachmentDTO(att)}, nil
}

// fileFetcher downloads documents, never from the private network. The time allows for a file
// of the maximum size, within the 60 seconds of a request.
var fileFetcher = linkpreview.New(linkpreview.Options{Timeout: 30 * time.Second})

// file returns the bytes to attach and their type.
func (in attachmentUploadInput) file(ctx context.Context) ([]byte, string, error) {
	if (in.ContentBase64 == "") == (in.URL == "") {
		return nil, "", errors.New("give either url or contentBase64")
	}
	tooLarge := fmt.Errorf("file too large (max %d bytes)", maxUploadBytes())
	if in.URL == "" {
		data, err := base64.StdEncoding.DecodeString(in.ContentBase64)
		if err != nil {
			return nil, "", fmt.Errorf("invalid base64 content: %w", err)
		}
		if int64(len(data)) > maxUploadBytes() {
			return nil, "", tooLarge
		}
		return data, in.MimeType, nil
	}
	data, err := fileFetcher.Download(ctx, in.URL, "application/pdf,image/*,*/*;q=0.5", maxUploadBytes())
	switch {
	case errors.Is(err, linkpreview.ErrInvalidURL):
		return nil, "", errors.New("invalid url: a public http or https address is expected")
	case errors.Is(err, linkpreview.ErrTooLarge):
		return nil, "", tooLarge
	case err != nil:
		// The reason would tell what answers on the private network.
		zap.L().Info("mcp: document not downloaded", zap.Error(err))
		return nil, "", errors.New("the file could not be downloaded: check that the address is public and needs no login")
	}
	mimeType := documents.SniffMime(data, in.MimeType)
	if mimeType == "text/html" {
		return nil, "", errors.New("the address returned a web page, not a file: it may need a login")
	}
	return data, mimeType, nil
}

func toolAttachmentDelete(ctx context.Context, _ *mcpsdk.CallToolRequest, in attachmentIDInput) (*mcpsdk.CallToolResult, deleteOutput, error) {
	user, ok := userFromCtx(ctx)
	if !ok {
		return nil, deleteOutput{}, errUnauthenticated
	}
	attID, err := uuid.Parse(in.AttachmentID)
	if err != nil {
		return nil, deleteOutput{}, fmt.Errorf("invalid attachmentId %q", in.AttachmentID)
	}

	att, err := purchases.R().DeleteAttachment(user.ID, attID)
	if err != nil {
		if errors.Is(err, purchases.ErrAttachmentNotFound) {
			return nil, deleteOutput{}, errors.New("attachment not found")
		}
		return nil, deleteOutput{}, toolErr(err, "attachment_delete")
	}
	if storage.R() != nil {
		if delErr := storage.R().Delete(att.StorageKey); delErr != nil {
			zap.L().Warn("mcp: delete attachment blob failed", zap.String("key", att.StorageKey), zap.Error(delErr))
		}
	}
	return nil, deleteOutput{Deleted: true}, nil
}

// maxUploadBytes returns the configured per-file limit (mirrors the HTTP handler).
func maxUploadBytes() int64 {
	mb := viper.GetInt64("storage.max_upload_mb")
	if mb <= 0 {
		mb = 10
	}
	return mb << 20
}
