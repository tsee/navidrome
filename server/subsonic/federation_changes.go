package subsonic

import (
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	"github.com/navidrome/navidrome/log"
)

func (api *Router) GetFederationChanges(w http.ResponseWriter, r *http.Request) {
	cursorStr := r.URL.Query().Get("cursor")
	cursor, err := strconv.ParseInt(cursorStr, 10, 64)
	if err != nil {
		http.Error(w, "invalid cursor", http.StatusBadRequest)
		return
	}

	ctx := r.Context()

	fcr := api.ds.FederationChanges(ctx)

	// Mathematically enforce the 30 day cutoff
	cutoff := time.Now().Add(-30 * 24 * time.Hour).Unix()
	if cursor > 0 && cursor < cutoff {
		// Cursor is older than our oldest tombstone, meaning we might have pruned tombstones
		// that the client has not seen yet. The client must perform a full resync.
		http.Error(w, "cursor too old", http.StatusGone)
		return
	}

	changes, err := fcr.GetChanges(ctx, cursor)
	if err != nil {
		log.Error(ctx, "failed to get federation changes", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(changes); err != nil {
		log.Error(ctx, "failed to encode federation changes", err)
	}
}
