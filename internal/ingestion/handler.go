package ingestion

import (
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/jscodelab/mybasics-expenses/pkg/response"
)

// featureDisabledMessage is what a caller is told while the feature flag is
// off. It is kept separate from ErrFeatureDisabled's text on purpose: the
// sentinel is internal and may be reworded freely, while this string is part of
// the contract the frontend reads, and it says nothing about the mailbox, the
// configuration or why the feature is off.
const featureDisabledMessage = "Not available"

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
		// A disabled feature is not an error for the caller, so it does not get
		// an error status: the answer confirms the service is up and that this
		// particular feature is not available. 201 is what the API was asked to
		// return here; see docs/API_INGESTION.md for the caveat.
		if errors.Is(err, ErrFeatureDisabled) {
			response.JSON(w, http.StatusCreated, response.Envelope{Message: featureDisabledMessage})
			return
		}
		response.InternalError(w, err)
		return
	}
	response.Success(w, result)
}
