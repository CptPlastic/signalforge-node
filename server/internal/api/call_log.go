package api

import (
	"database/sql"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/projectseven-co-ltd/p7-scanner/server/internal/database"
)

const callLogScanBatch = 250

// CallLogEntry is an alert-friendly call record with a same-auth audio URL.
type CallLogEntry struct {
	database.Call
	AudioURL    string `json:"audioUrl"`
	SourceLabel string `json:"sourceLabel,omitempty"`
}

// CallLogPage is the incremental ingest envelope for GET /api/v1/call-log.
type CallLogPage struct {
	Calls       []CallLogEntry `json:"calls"`
	NextAfterID int64          `json:"nextAfterId"`
	HasMore     bool           `json:"hasMore"`
	Limit       int            `json:"limit"`
}

func (h *handler) handleListCallLog(w http.ResponseWriter, r *http.Request) {
	user, ok := h.requireAuthenticated(w, r)
	if !ok {
		return
	}

	params, radioSets, ok := h.callQueryParamsForUser(w, r, user)
	if !ok {
		return
	}
	afterID, afterIDPresent := parseOptionalInt64Query(r, "after_id", "afterId")
	if afterIDPresent {
		params.AfterID = afterID
		params.SortBy = "id"
		params.Order = "asc"
		params.Offset = 0
	} else if strings.TrimSpace(params.SortBy) == "" {
		params.SortBy = "datetime"
		if strings.TrimSpace(params.Order) == "" {
			params.Order = "desc"
		}
	}

	limit := params.Limit
	page, err := h.collectCallLogPage(user, params, radioSets, afterID, limit)
	if err != nil {
		h.logger.Error("list call log failed", "error", err)
		http.Error(w, "query calls", http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, page)
}

func (h *handler) handleGetCallLog(w http.ResponseWriter, r *http.Request) {
	user, ok := h.requireAuthenticated(w, r)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || id <= 0 {
		http.Error(w, "invalid id", http.StatusBadRequest)
		return
	}

	call, err := h.db.GetCallByID(id)
	if errors.Is(err, sql.ErrNoRows) {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	if err != nil {
		h.logger.Error("get call log entry failed", "error", err)
		http.Error(w, "query call", http.StatusInternalServerError)
		return
	}

	sourceByID, err := h.sourceAccessMap()
	if err != nil {
		h.logger.Error("list sources for call log failed", "error", err)
		http.Error(w, "query sources", http.StatusInternalServerError)
		return
	}
	sharedSourceIDs, err := h.sharedSourceIDsForUser(user)
	if err != nil {
		h.logger.Error("list source shares for call log failed", "error", err)
		http.Error(w, "query source shares", http.StatusInternalServerError)
		return
	}
	radioSets, err := h.scopedRadioSetsForRequest(user, r)
	if err != nil {
		h.logger.Error("load radio sets for call log failed", "error", err)
		http.Error(w, "query radio sets", http.StatusInternalServerError)
		return
	}
	if !h.callVisibleToCaller(r, user, call, sourceByID, sharedSourceIDs, radioSets) {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	if !h.transcriptionEnabled() {
		sanitizeCallTranscriptionFields(&call)
	}
	writeJSON(w, http.StatusOK, h.enrichCallLogEntry(call, sourceByID))
}

func (h *handler) collectCallLogPage(user authUser, params database.ListCallsParams, radioSets []database.RadioSet, afterID int64, limit int) (CallLogPage, error) {
	sourceByID, err := h.sourceAccessMap()
	if err != nil {
		return CallLogPage{}, err
	}
	sharedSourceIDs, err := h.sharedSourceIDsForUser(user)
	if err != nil {
		return CallLogPage{}, err
	}

	collected := make([]CallLogEntry, 0, limit)
	cursor := afterID
	scannedLast := afterID
	offset := params.Offset
	hasMore := false
	incremental := afterID > 0 || strings.EqualFold(params.SortBy, "id")

	for len(collected) < limit {
		batchParams := params
		batchParams.Limit = callLogScanBatch
		if incremental {
			batchParams.AfterID = cursor
			batchParams.Offset = 0
			batchParams.SortBy = "id"
			batchParams.Order = "asc"
		} else {
			batchParams.Offset = offset
		}
		batch, listErr := h.db.ListCalls(batchParams)
		if listErr != nil {
			return CallLogPage{}, listErr
		}
		if len(batch) == 0 {
			break
		}
		for _, call := range batch {
			scannedLast = call.ID
			cursor = call.ID
			offset++
			if !h.callVisibleToUser(user, call, sourceByID, sharedSourceIDs, radioSets, params.SourceIDs) {
				continue
			}
			if !h.transcriptionEnabled() {
				sanitizeCallTranscriptionFields(&call)
			}
			collected = append(collected, h.enrichCallLogEntry(call, sourceByID))
			if len(collected) == limit {
				hasMore = true
				break
			}
		}
		if len(batch) < batchParams.Limit {
			hasMore = false
			break
		}
		if len(collected) == limit {
			hasMore = true
			break
		}
	}

	nextAfterID := scannedLast
	if incremental && len(collected) > 0 && !hasMore {
		nextAfterID = collected[len(collected)-1].ID
		if scannedLast > nextAfterID {
			nextAfterID = scannedLast
		}
	}
	if !incremental && len(collected) > 0 {
		nextAfterID = collected[len(collected)-1].ID
	}

	return CallLogPage{
		Calls:       collected,
		NextAfterID: nextAfterID,
		HasMore:     hasMore,
		Limit:       limit,
	}, nil
}

func (h *handler) enrichCallLogEntry(call database.Call, sourceByID map[string]database.IngestionSource) CallLogEntry {
	entry := CallLogEntry{
		Call:     call,
		AudioURL: "/api/v1/calls/" + strconv.FormatInt(call.ID, 10) + "/audio",
	}
	if source, ok := sourceByID[call.SourceID]; ok {
		entry.SourceLabel = source.Label
	}
	return entry
}

func (h *handler) callQueryParamsForUser(w http.ResponseWriter, r *http.Request, user authUser) (database.ListCallsParams, []database.RadioSet, bool) {
	params := listCallsParamsFromRequest(r)
	radioSets, err := h.scopedRadioSetsForRequest(user, r)
	if err != nil {
		h.logger.Error("resolve radio set filter failed", "error", err)
		http.Error(w, "query radio sets", http.StatusInternalServerError)
		return database.ListCallsParams{}, nil, false
	}
	if key, ok := getCallLogAPIKeyAuth(r.Context()); ok && len(key.SourceIDs) > 0 {
		if len(params.SourceIDs) == 0 {
			params.SourceIDs = append([]string(nil), key.SourceIDs...)
		} else {
			params.SourceIDs = intersectStrings(params.SourceIDs, key.SourceIDs)
			if len(params.SourceIDs) == 0 {
				params.SourceIDs = []string{"__no_matching_source__"}
			}
		}
	}
	return params, radioSets, true
}

func (h *handler) scopedRadioSetsForRequest(user authUser, r *http.Request) ([]database.RadioSet, error) {
	radioSetIDs := parseCSVQuery(r.URL.Query().Get("radioSetId"))
	if extra := parseCSVQuery(r.URL.Query().Get("radioSetIds")); len(extra) > 0 {
		radioSetIDs = append(radioSetIDs, extra...)
	}
	if key, ok := getCallLogAPIKeyAuth(r.Context()); ok && len(key.RadioSetIDs) > 0 {
		if len(radioSetIDs) == 0 {
			radioSetIDs = append([]string(nil), key.RadioSetIDs...)
		} else {
			radioSetIDs = intersectStrings(radioSetIDs, key.RadioSetIDs)
			if len(radioSetIDs) == 0 {
				return []database.RadioSet{}, nil
			}
		}
	}
	if len(radioSetIDs) == 0 {
		return nil, nil
	}

	sets := make([]database.RadioSet, 0, len(radioSetIDs))
	seen := map[string]bool{}
	for _, id := range uniqueTrimmed(radioSetIDs) {
		if seen[id] {
			continue
		}
		seen[id] = true
		rs, found, err := h.resolveRadioSet(id, user)
		if err != nil {
			return nil, err
		}
		if found {
			sets = append(sets, rs)
		}
	}
	return sets, nil
}

func (h *handler) callVisibleToCaller(r *http.Request, user authUser, call database.Call, sourceByID map[string]database.IngestionSource, sharedSourceIDs map[string]bool, radioSets []database.RadioSet) bool {
	var sourceIDs []string
	if key, ok := getCallLogAPIKeyAuth(r.Context()); ok {
		sourceIDs = key.SourceIDs
	}
	return h.callVisibleToUser(user, call, sourceByID, sharedSourceIDs, radioSets, sourceIDs)
}

func (h *handler) callVisibleToUser(user authUser, call database.Call, sourceByID map[string]database.IngestionSource, sharedSourceIDs map[string]bool, radioSets []database.RadioSet, sourceIDs []string) bool {
	if !h.canReadCall(user, call, sourceByID, sharedSourceIDs) {
		return false
	}
	if len(sourceIDs) > 0 && !containsString(sourceIDs, call.SourceID) {
		return false
	}
	if len(radioSets) > 0 && !callMatchesAnyRadioSet(call, radioSets) {
		return false
	}
	return true
}

func callMatchesAnyRadioSet(call database.Call, sets []database.RadioSet) bool {
	for _, rs := range sets {
		if callMatchesRadioSet(call, rs) {
			return true
		}
	}
	return false
}

func callMatchesRadioSet(call database.Call, rs database.RadioSet) bool {
	if rs.PTTTalkgroup != nil && call.Talkgroup == *rs.PTTTalkgroup {
		return true
	}
	if rs.IsGroupsMode() {
		for _, group := range rs.TalkgroupGroups {
			if call.TalkgroupGroup == group {
				return true
			}
		}
		return false
	}
	for _, talkgroup := range rs.Talkgroups {
		if call.Talkgroup == talkgroup {
			return true
		}
	}
	return false
}

func parseInt64Query(r *http.Request, key string, fallback int64) int64 {
	raw := strings.TrimSpace(r.URL.Query().Get(key))
	if raw == "" {
		return fallback
	}
	n, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || n < 0 {
		return fallback
	}
	return n
}

func parseOptionalInt64Query(r *http.Request, keys ...string) (int64, bool) {
	for _, key := range keys {
		if _, ok := r.URL.Query()[key]; !ok {
			continue
		}
		return parseInt64Query(r, key, 0), true
	}
	return 0, false
}

func parseTimeQuery(r *http.Request, key string) int64 {
	raw := strings.TrimSpace(r.URL.Query().Get(key))
	if raw == "" {
		return 0
	}
	if n, err := strconv.ParseInt(raw, 10, 64); err == nil && n > 0 {
		return n
	}
	if t, err := time.Parse(time.RFC3339, raw); err == nil {
		return t.Unix()
	}
	if t, err := time.Parse("2006-01-02", raw); err == nil {
		return t.UTC().Unix()
	}
	if t, err := time.Parse("2006-01-02T15:04", raw); err == nil {
		return t.UTC().Unix()
	}
	return 0
}

func parseBoolQuery(r *http.Request, key string) *bool {
	raw := strings.ToLower(strings.TrimSpace(r.URL.Query().Get(key)))
	if raw == "" {
		return nil
	}
	switch raw {
	case "1", "true", "yes":
		value := true
		return &value
	case "0", "false", "no":
		value := false
		return &value
	default:
		return nil
	}
}

func parseCSVQuery(raw string) []string {
	parts := make([]string, 0)
	for _, part := range strings.Split(raw, ",") {
		value := strings.TrimSpace(part)
		if value != "" {
			parts = append(parts, value)
		}
	}
	return parts
}

func parseFloatQuery(r *http.Request, key string) float64 {
	raw := strings.TrimSpace(r.URL.Query().Get(key))
	if raw == "" {
		return 0
	}
	n, err := strconv.ParseFloat(raw, 64)
	if err != nil || n < 0 {
		return 0
	}
	return n
}

func intersectStrings(left, right []string) []string {
	allowed := make(map[string]bool, len(right))
	for _, value := range right {
		allowed[value] = true
	}
	out := make([]string, 0)
	for _, value := range left {
		if allowed[value] {
			out = append(out, value)
		}
	}
	return out
}

func containsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}
