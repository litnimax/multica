package handler

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	obsmetrics "github.com/multica-ai/multica/server/internal/metrics"
	"github.com/multica-ai/multica/server/pkg/protocol"
)

func (h *Handler) ListSharedFolders(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	rt, member, ok := h.requireRuntimeReadAccess(w, r, obsmetrics.RuntimeLookupSourceRuntimeAPI, chi.URLParam(r, "runtimeId"))
	if !ok {
		return
	}
	if !rt.OwnerID.Valid || rt.OwnerID != member.UserID || isTaskTokenRequest(r) || !h.requestIsUser(r, member.UserID) {
		writeError(w, http.StatusForbidden, "insufficient permissions")
		return
	}
	path := r.URL.Query().Get("path")
	if !protocol.ValidSharedPath(path) {
		writeError(w, http.StatusBadRequest, "invalid shared folder path")
		return
	}
	machine := restartKey(rt)
	if machine == "" || rt.Status != "online" || h.DaemonHub == nil || !runtimeHasCapability(rt.Metadata, protocol.DaemonCapabilitySharedFolders) {
		writeError(w, http.StatusServiceUnavailable, "shared folders unavailable")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	listing, err := h.DaemonHub.ListSharedFolders(ctx, uuidToString(rt.ID), machine, path)
	if err == context.DeadlineExceeded {
		writeError(w, http.StatusGatewayTimeout, "shared folder request timed out")
		return
	}
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "shared folders unavailable")
		return
	}
	if listing == nil {
		writeError(w, http.StatusNotFound, "shared folder unavailable")
		return
	}
	if listing.Path != path || listing.Folders == nil {
		writeError(w, http.StatusBadGateway, "invalid shared folder response")
		return
	}
	for _, name := range listing.Folders {
		if strings.Contains(name, "/") || !protocol.ValidSharedPath(path+"/"+name) {
			writeError(w, http.StatusBadGateway, "invalid shared folder response")
			return
		}
	}
	writeJSON(w, http.StatusOK, listing)
}
