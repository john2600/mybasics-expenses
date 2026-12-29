package ingestion

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/jscodelab/mybasics-expenses/pkg/response"
)

// Handler exposes the ingestion service over HTTP.
type Handler struct {
	svc Service
}

// NewHandler creates an ingestion Handler.
func NewHandler(svc Service) *Handler {
	return &Handler{svc: svc}
}

// RegisterRoutes registers ingestion routes under the given router.
func (h *Handler) RegisterRoutes(r chi.Router) {
	r.Post("/ingestion/sync", h.sync)
}

// sync triggers a full email-to-movements sync.
// POST /api/v1/ingestion/sync
func (h *Handler) sync(w http.ResponseWriter, r *http.Request) {
	result, err := h.svc.Sync(r.Context())
	if err != nil {
		response.InternalError(w, err)
		return
	}
	response.Success(w, result)
}
