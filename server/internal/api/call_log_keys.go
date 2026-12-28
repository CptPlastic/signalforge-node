package api

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/projectseven-co-ltd/p7-scanner/server/internal/database"
)

type createCallLogAPIKeyBody struct {
	Label       string   `json:"label"`
	SourceIDs   []string `json:"sourceIds"`
	RadioSetIDs []string `json:"radioSetIds"`
}

func (h *handler) handleCreateCallLogAPIKey(w http.ResponseWriter, r *http.Request) {
	user, ok := h.requireSessionAuthenticated(w, r)
	if !ok {
		return
	}
	if isGuest(user) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}

	var body createCallLogAPIKeyBody
	if r.Body != nil && r.ContentLength != 0 {
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, "invalid json", http.StatusBadRequest)
			return
		}
	}
	sourceIDs, radioSetIDs, errMsg := h.validateCallLogAPIKeyScope(user, body.SourceIDs, body.RadioSetIDs)
	if errMsg != "" {
		http.Error(w, errMsg, http.StatusBadRequest)
		return
	}

	key, err := h.db.CreateCallLogAPIKey(user.ID, body.Label, sourceIDs, radioSetIDs)
	if err != nil {
		h.logger.Error("create call log api key failed", "error", err)
		http.Error(w, "create key", http.StatusInternalServerError)
		return
	}
	_ = h.db.AppendAuditLog(user.ID, "call_log_api_key.created", "call_log_api_key", key.ID, map[string]any{
		"label":       key.Label,
		"keyPrefix":   key.KeyPrefix,
		"sourceIds":   key.SourceIDs,
		"radioSetIds": key.RadioSetIDs,
	})
	writeJSON(w, http.StatusCreated, key)
}

func (h *handler) handleListCallLogAPIKeys(w http.ResponseWriter, r *http.Request) {
	user, ok := h.requireSessionAuthenticated(w, r)
	if !ok {
		return
	}
	keys, err := h.db.ListCallLogAPIKeys(user.ID)
	if err != nil {
		h.logger.Error("list call log api keys failed", "error", err)
		http.Error(w, "list keys", http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, keys)
}

func (h *handler) handleRevokeCallLogAPIKey(w http.ResponseWriter, r *http.Request) {
	user, ok := h.requireSessionAuthenticated(w, r)
	if !ok {
		return
	}
	keyID := strings.TrimSpace(chi.URLParam(r, "id"))
	if keyID == "" {
		http.Error(w, "missing key id", http.StatusBadRequest)
		return
	}
	revoked, err := h.db.RevokeCallLogAPIKey(user.ID, keyID)
	if err != nil {
		h.logger.Error("revoke call log api key failed", "error", err)
		http.Error(w, "revoke key", http.StatusInternalServerError)
		return
	}
	if !revoked {
		http.Error(w, "key not found", http.StatusNotFound)
		return
	}
	_ = h.db.AppendAuditLog(user.ID, "call_log_api_key.revoked", "call_log_api_key", keyID, map[string]any{})
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (h *handler) validateCallLogAPIKeyScope(user authUser, sourceIDs, radioSetIDs []string) ([]string, []string, string) {
	cleanedSources := uniqueTrimmed(sourceIDs)
	if len(cleanedSources) > 0 {
		readable, err := h.readableSourceIDsForUser(user)
		if err != nil {
			h.logger.Error("list readable sources for api key failed", "error", err)
			return nil, nil, "query sources"
		}
		for _, sourceID := range cleanedSources {
			if !readable[sourceID] {
				return nil, nil, "source is not accessible"
			}
		}
	}

	cleanedSets := uniqueTrimmed(radioSetIDs)
	for _, radioSetID := range cleanedSets {
		_, found, err := h.resolveRadioSet(radioSetID, user)
		if err != nil {
			h.logger.Error("load radio set for api key failed", "error", err)
			return nil, nil, "query radio set"
		}
		if !found {
			return nil, nil, "radio set is not accessible"
		}
	}
	return cleanedSources, cleanedSets, ""
}

func (h *handler) readableSourceIDsForUser(user authUser) (map[string]bool, error) {
	readable := make(map[string]bool)
	if isAdmin(user) {
		sources, err := h.db.ListIngestionSources(false)
		if err != nil {
			return nil, err
		}
		for _, source := range sources {
			readable[source.ID] = true
		}
		return readable, nil
	}
	ids, err := h.db.ListReadableSourceIDsForUser(user.ID)
	if err != nil {
		return nil, err
	}
	for _, id := range ids {
		readable[id] = true
	}
	return readable, nil
}

func uniqueTrimmed(values []string) []string {
	out := make([]string, 0, len(values))
	seen := make(map[string]bool, len(values))
	for _, raw := range values {
		value := strings.TrimSpace(raw)
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		out = append(out, value)
	}
	return out
}

func apiKeyAllowsSource(key database.CallLogAPIKey, sourceID string) bool {
	if len(key.SourceIDs) == 0 {
		return true
	}
	for _, allowed := range key.SourceIDs {
		if allowed == sourceID {
			return true
		}
	}
	return false
}
