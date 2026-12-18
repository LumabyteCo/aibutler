package dashboard

import (
	"net/http"

	"github.com/LumabyteCo/aibutler/internal/jsonio"
)

// decodeJSONBody decodes exactly one JSON value with a hard size cap and
// writes the HTTP error itself. It returns false when the response has
// already been written and the handler must stop.
//
// The dashboard's mutation handlers (fact correction/deletion/pinning,
// proposal approval, agent-card updates, config overrides) previously
// decoded straight from r.Body with no limit at all, so any client that
// could reach the dashboard could stream an unbounded body. Oversized
// bodies now get 413 and trailing data is rejected instead of ignored.
func decodeJSONBody(w http.ResponseWriter, r *http.Request, out any) bool {
	if err := jsonio.Decode(r.Body, jsonio.DefaultRequestLimit, out); err != nil {
		if jsonio.IsTooLarge(err) {
			writeError(w, http.StatusRequestEntityTooLarge, "request body too large")
			return false
		}
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return false
	}
	return true
}
