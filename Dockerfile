FROM golang:1.26-alpine AS build
# Build stage

WORKDIR /app

# Install make for the build process
RUN apk --no-cache add make

# Copy go.mod and go.sum files first (for better layer caching)
COPY go.mod go.sum ./
RUN go mod download && go mod verify

# Copy the rest of the application to the build stage
COPY . .

# Build the application using the Makefile
# Set default build args which can be overridden at build time
ARG TAG=v1.0.0
ARG BUILD=0
RUN make build TAG=${TAG} BUILD=${BUILD}

FROM alpine:3.22
# Use alpine for a lightweight base with shell utilities

WORKDIR /app

# Install runtime dependencies:
# - tzdata: time.LoadLocation for IANA timezones (e.g. "Europe/Paris")
# - poppler-utils: pdftotext / pdftoppm for document text extraction (always used)
# - tesseract-ocr + language data: OCR fallback for scanned PDFs and images
#   (only invoked when documents.ocr.enabled=true; bundled so it needs no rebuild)
RUN apk --no-cache add tzdata ca-certificates poppler-utils \
    tesseract-ocr tesseract-ocr-data-fra tesseract-ocr-data-eng

# Non-root runtime user; logs and data are its only writable directories
RUN adduser -D -u 10001 app && mkdir -p /app/logs /app/data && chown -R app:app /app/logs /app/data

# Copy the binary from the build stage
COPY --from=build /app/bin/purch-backend .

# Copy config files from the build stage
COPY --from=build /app/config ./config

# Volumes for logs, and for the attachments (invoices, avatars, logos, drafts)
# and the optional GeoIP database
VOLUME /app/logs
VOLUME /app/data

# Expose the port the app runs on
EXPOSE 3000

# Command to run
USER app

CMD ["./purch-backend"]
