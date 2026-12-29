package render

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strconv"
	"time"

	"go.uber.org/zap"
)

type ErrorResponse struct {
	Title   string `json:"title"`
	Message string `json:"message"`
}

type CountResponse struct {
	Count int64 `json:"count"`
}

type BooleanResponse struct {
	Value bool `json:"value"`
}

// Error logs err and returns an HTTP status 500 without any detail
func Error(w http.ResponseWriter, r *http.Request, err error, message string) {
	resp := ErrorResponse{Title: "Internal Server Error - Please contact the administrator."}
	if err != nil {
		// Logged only: the text of an internal error tells about the database.
		zap.L().Error("Internal error", zap.String("op", message), zap.Error(err))
	}
	w.WriteHeader(http.StatusInternalServerError)
	JSON(w, r, resp)
}

// BadRequest returns an HTTP status 400 with a specific error message
func BadRequest(w http.ResponseWriter, r *http.Request, err error) {
	resp := ErrorResponse{Title: "Bad Request - Please check your request."}
	if err != nil {
		zap.L().Debug("Bad Request", zap.Error(err))
		resp.Message = err.Error()
	}
	w.WriteHeader(http.StatusBadRequest)
	JSON(w, r, resp)
}

// OK returns an HTTP status 200 with an empty body
func OK(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
}

// NotImplemented returns an HTTP status 501
func NotImplemented(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusNotImplemented)
	JSON(w, r, map[string]interface{}{"message": "Not Implemented"})
}

// JSON try to encode an interface and returns it in a specific ResponseWriter (or returns an internal server error)
func JSON(w http.ResponseWriter, r *http.Request, data interface{}) {
	OK(w, r)

	err := json.NewEncoder(w).Encode(data)
	if err != nil {
		zap.L().Error("Render JSON encode", zap.Error(err))
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
}

// NotFound returns an HTTP status 404 with a specific error message
func NotFound(w http.ResponseWriter, r *http.Request, err error) {
	resp := ErrorResponse{Title: "Not Found"}
	if err != nil {
		zap.L().Debug("Not Found", zap.Error(err))
		resp.Message = err.Error()
	}
	w.WriteHeader(http.StatusNotFound)
	JSON(w, r, resp)
}

// Forbidden returns an HTTP status 403 with a specific error message
func Forbidden(w http.ResponseWriter, r *http.Request, err error) {
	resp := ErrorResponse{Title: "Forbidden"}
	if err != nil {
		zap.L().Debug("Forbidden", zap.Error(err))
		resp.Message = err.Error()
	}
	w.WriteHeader(http.StatusForbidden)
	JSON(w, r, resp)
}

// Conflict returns an HTTP status 409 with a specific error message, used when a
// write conflicts with the current state of the resource (e.g. an archived,
// frozen document).
func Conflict(w http.ResponseWriter, r *http.Request, err error) {
	resp := ErrorResponse{Title: "Conflict"}
	if err != nil {
		zap.L().Debug("Conflict", zap.Error(err))
		resp.Message = err.Error()
	}
	w.WriteHeader(http.StatusConflict)
	JSON(w, r, resp)
}

// UnprocessableEntity returns an HTTP status 422 with a specific error message
func UnprocessableEntity(w http.ResponseWriter, r *http.Request, err error) {
	resp := ErrorResponse{Title: "Unprocessable Entity"}
	if err != nil {
		zap.L().Debug("Unprocessable Entity", zap.Error(err))
		resp.Message = err.Error()
	}
	w.WriteHeader(http.StatusUnprocessableEntity)
	JSON(w, r, resp)
}

// TooLarge returns an HTTP status 413 with a specific error message
func TooLarge(w http.ResponseWriter, r *http.Request, err error) {
	resp := ErrorResponse{Title: "Payload Too Large"}
	if err != nil {
		zap.L().Debug("Payload Too Large", zap.Error(err))
		resp.Message = err.Error()
	}
	w.WriteHeader(http.StatusRequestEntityTooLarge)
	JSON(w, r, resp)
}

// UnsupportedMediaType returns an HTTP status 415 with a specific error message
func UnsupportedMediaType(w http.ResponseWriter, r *http.Request, err error) {
	resp := ErrorResponse{Title: "Unsupported Media Type"}
	if err != nil {
		zap.L().Debug("Unsupported Media Type", zap.Error(err))
		resp.Message = err.Error()
	}
	w.WriteHeader(http.StatusUnsupportedMediaType)
	JSON(w, r, resp)
}

// TooManyRequests returns HTTP 429 with a Retry-After header.
func TooManyRequests(w http.ResponseWriter, r *http.Request, err error, retryAfter time.Duration) {
	w.Header().Set("Retry-After", strconv.Itoa(int(retryAfter.Seconds())))
	resp := ErrorResponse{Title: "Too Many Requests"}
	if err != nil {
		resp.Message = err.Error()
	}
	w.WriteHeader(http.StatusTooManyRequests)
	JSON(w, r, resp)
}

// ServiceUnavailable returns HTTP 503 with a specific error message (e.g. a feature
// the server is not configured for).
func ServiceUnavailable(w http.ResponseWriter, r *http.Request, err error) {
	resp := ErrorResponse{Title: "Service Unavailable"}
	if err != nil {
		zap.L().Warn("Service Unavailable", zap.Error(err))
		resp.Message = err.Error()
	}
	w.WriteHeader(http.StatusServiceUnavailable)
	JSON(w, r, resp)
}

func Accepted(w http.ResponseWriter, r *http.Request, data interface{}) {
	w.WriteHeader(http.StatusAccepted)
	JSON(w, r, data)
}

// Count returns an HTTP status 200 with a JSON object containing the count (CountResponse)
func Count(w http.ResponseWriter, r *http.Request, count int64) {
	JSON(w, r, CountResponse{Count: count})
}

// CopyFile opens the file at filePath and copies its contents to dst.
func CopyFile(filePath string, dst io.Writer) error {
	f, err := os.Open(filePath)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = io.Copy(dst, f)
	return err
}

// StreamReader streams the contents of src to the client as a file download with
// the given file name and MIME type. When size >= 0 it is advertised via
// Content-Length. The caller retains ownership of src (and must close it).
func StreamReader(w http.ResponseWriter, r *http.Request, src io.Reader, fileName, mimeType string, size int64) {
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Disposition", "attachment; filename="+strconv.Quote(fileName))
	w.Header().Set("Access-Control-Expose-Headers", "Content-Disposition")
	w.Header().Set("Content-Type", mimeType)
	if size >= 0 {
		w.Header().Set("Content-Length", strconv.FormatInt(size, 10))
	}

	if _, err := io.Copy(w, src); err != nil {
		zap.L().Warn("StreamReader copy failed", zap.Error(err))
	}
}

// StreamFile handle files streamed response with allows the download of a file in chunks
func StreamFile(filePath, fileName string, w http.ResponseWriter, r *http.Request) {
	file, err := os.Open(filePath)
	if err != nil {
		Error(w, r, err, "Failed to open file")
		return
	}
	defer file.Close()

	// Set all necessary headers
	w.Header().Set("Connection", "Keep-Alive")
	w.Header().Set("Transfer-Encoding", "chunked")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Disposition", "attachment; filename="+strconv.Quote(fileName))
	w.Header().Set("Access-Control-Expose-Headers", "Content-Disposition")
	w.Header().Set("Content-Type", "application/octet-stream")

	const bufferSize = 4096
	buffer := make([]byte, bufferSize)

	for {
		// Read a chunk of the file
		bytesRead, err := file.Read(buffer)
		if err == io.EOF {
			break
		} else if err != nil {
			Error(w, r, err, "Failed to read file")
			return
		}

		// Write the chunk to the response writer
		_, err = w.Write(buffer[:bytesRead])
		if err != nil {
			// If writing to the response writer fails, log the error and stop streaming
			Error(w, r, err, "Failed to write to response")
			break
		}

		w.(http.Flusher).Flush()
	}
}
