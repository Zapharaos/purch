package handlers

type Handler struct {
}

// NewHandler creates a new handler.
// ctx is the application-level context; it is used to stop the archive reaper on shutdown.
func NewHandler() *Handler {
	return &Handler{}
}
