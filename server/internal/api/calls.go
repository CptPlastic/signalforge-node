package api

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/projectseven-co-ltd/p7-scanner/server/internal/database"
)

func (h *handler) broadcastCall(call *database.Call, sourceID string) {
	sources, err := h.db.ListIngestionSources(false)
	if err != nil {
		h.logger.Error("list sources for live call access failed", "error", err)
	}
	sourceByID := make(map[string]database.IngestionSource, len(sources))
	for _, source := range sources {
		sourceByID[source.ID] = source
	}

	h.hub.broadcastForUsers(func(user authUser) any {
		visibleCall := *call
		sharedSourceIDs, shareErr := h.sharedSourceIDsForUser(user)
		if shareErr != nil {
			h.logger.Error("list source shares for live call access failed", "error", shareErr)
		}
		if !h.canReadCall(user, visibleCall, sourceByID, sharedSourceIDs) {
			redactCall(&visibleCall)
		}
		h.sanitizeCallTranscription(&visibleCall)
		return wsCallEvent{Type: "call", Call: &visibleCall, SourceID: sourceID}
	})
}

// wsCallEvent is the WebSocket frame shape for a single call, used for both live
// broadcasts and ?since= replay so reconnecting clients see an identical format.
type wsCallEvent struct {
	Type     string         `json:"type"`
	Call     *database.Call `json:"call"`
	SourceID string         `json:"sourceId,omitempty"`
}

// wsReplayCompleteEvent is sent once after a reconnecting client's missed-call
// replay finishes. Its presence also advertises that the hub supports replay, so
// clients can skip their HTTP catch-up fallback.
type wsReplayCompleteEvent struct {
	Type  string `json:"type"`
	Since int64  `json:"since"`
	Count int    `json:"count"`
}

// replayMissedCalls streams calls newer than the client's ?since= cursor over the
// existing WebSocket, then sends a replay_complete sentinel. Calls are redacted
// per the connecting user exactly as live broadcasts are. It always sends the
// sentinel (even with no cursor or no calls) to advertise replay support.
func (h *handler) replayMissedCalls(hb *hub, client *hubClient, r *http.Request) {
	since := parseSinceParam(r)
	count := 0

	if since > 0 {
		count = h.replayCallsSince(hb, client, since)
	}

	data, err := json.Marshal(wsReplayCompleteEvent{Type: "replay_complete", Since: since, Count: count})
	if err != nil {
		h.logger.Error("ws replay_complete marshal failed", "error", err)
		return
	}
	hb.enqueueTo(client, data)
}

func (h *handler) replayCallsSince(hb *hub, client *hubClient, since int64) int {
	calls, err := h.db.ListCallsSince(since, 200)
	if err != nil {
		h.logger.Error("ws replay list calls failed", "error", err)
		return 0
	}
	if len(calls) == 0 {
		return 0
	}

	sourceByID, err := h.sourceAccessMap()
	if err != nil {
		h.logger.Error("ws replay list sources failed", "error", err)
		return 0
	}
	sharedSourceIDs, err := h.sharedSourceIDsForUser(client.user)
	if err != nil {
		h.logger.Error("ws replay list source shares failed", "error", err)
		sharedSourceIDs = map[string]bool{}
	}
	clearTranscripts := !h.transcriptionEnabled()

	sent := 0
	for i := range calls {
		call := calls[i]
		if !h.canReadCall(client.user, call, sourceByID, sharedSourceIDs) {
			redactCall(&call)
		}
		if clearTranscripts {
			call.TranscriptText = ""
			call.TranscriptStatus = ""
			call.TranscriptProvider = ""
		}
		data, marshalErr := json.Marshal(wsCallEvent{Type: "call", Call: &call})
		if marshalErr != nil {
			h.logger.Error("ws replay marshal call failed", "error", marshalErr)
			continue
		}
		hb.enqueueTo(client, data)
		sent++
	}
	return sent
}

// parseSinceParam reads the ?since=<callId> cursor from the WebSocket URL.
func parseSinceParam(r *http.Request) int64 {
	raw := strings.TrimSpace(r.URL.Query().Get("since"))
	if raw == "" {
		return 0
	}
	n, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || n < 0 {
		return 0
	}
	return n
}

// handleListCallGroups returns all distinct talkgroup_group values stored in the DB.
func (h *handler) handleListCallGroups(w http.ResponseWriter, r *http.Request) {
	user, ok := h.requireAuthenticated(w, r)
	if !ok {
		return
	}
	groups, err := h.db.ListTalkgroupGroups(user.ID, isAdmin(user))
	if err != nil {
		h.logger.Error("list groups failed", "error", err)
		http.Error(w, "query groups", http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, groups)
}

// handleListCalls returns recent calls (no audio blobs).
func (h *handler) handleListCalls(w http.ResponseWriter, r *http.Request) {
	user, ok := h.requireAuthenticated(w, r)
	if !ok {
		return
	}

	params, radioSets, ok := h.callQueryParamsForUser(w, r, user)
	if !ok {
		return
	}
	calls, err := h.db.ListCalls(params)
	if err != nil {
		h.logger.Error("list calls failed", "error", err)
		http.Error(w, "query calls", http.StatusInternalServerError)
		return
	}
	sourceByID, err := h.sourceAccessMap()
	if err != nil {
		h.logger.Error("list sources for call access failed", "error", err)
		http.Error(w, "query sources", http.StatusInternalServerError)
		return
	}
	sharedSourceIDs, err := h.sharedSourceIDsForUser(user)
	if err != nil {
		h.logger.Error("list source shares for call access failed", "error", err)
		http.Error(w, "query source shares", http.StatusInternalServerError)
		return
	}
	if _, apiKeyAuth := getCallLogAPIKeyAuth(r.Context()); apiKeyAuth {
		calls = filterCallsForAPIKey(h, user, calls, sourceByID, sharedSourceIDs, radioSets, params.SourceIDs)
	} else {
		redactCallsForUser(h, user, calls, sourceByID, sharedSourceIDs)
		calls = filterCallsByRadioSets(calls, radioSets)
	}
	if !h.transcriptionEnabled() {
		clearTranscriptStatus(calls)
	}
	writeJSON(w, http.StatusOK, calls)
}

// handleListConversations exposes an opt-in grouped call-log view. The legacy
// /calls endpoint intentionally stays per transmission for recorder, mobile,
// federation, and other existing API consumers.
func (h *handler) handleListConversations(w http.ResponseWriter, r *http.Request) {
	user, ok := h.requireAuthenticated(w, r)
	if !ok {
		return
	}

	params, radioSets, ok := h.callQueryParamsForUser(w, r, user)
	if !ok {
		return
	}
	pageLimit, offset := params.Limit, params.Offset
	params.Limit, params.Offset = 1000, 0
	calls, err := h.db.ListCalls(params)
	if err != nil {
		h.logger.Error("list conversations failed", "error", err)
		http.Error(w, "query conversations", http.StatusInternalServerError)
		return
	}
	sourceByID, err := h.sourceAccessMap()
	if err != nil {
		h.logger.Error("list sources for conversation access failed", "error", err)
		http.Error(w, "query sources", http.StatusInternalServerError)
		return
	}
	sharedSourceIDs, err := h.sharedSourceIDsForUser(user)
	if err != nil {
		h.logger.Error("list source shares for conversation access failed", "error", err)
		http.Error(w, "query source shares", http.StatusInternalServerError)
		return
	}

	visible := make([]database.Call, 0, len(calls))
	for _, call := range calls {
		if h.callVisibleToUser(user, call, sourceByID, sharedSourceIDs, radioSets, params.SourceIDs) {
			if !h.transcriptionEnabled() {
				sanitizeCallTranscriptionFields(&call)
			}
			visible = append(visible, call)
		}
	}
	conversations := database.GroupCallsIntoConversations(visible, h.cfg.ConversationGapSeconds)
	sortConversations(conversations, params.SortBy, params.Order)
	if offset >= len(conversations) {
		writeJSON(w, http.StatusOK, []database.Conversation{})
		return
	}
	end := offset + pageLimit
	if end > len(conversations) {
		end = len(conversations)
	}
	writeJSON(w, http.StatusOK, conversations[offset:end])
}

func sortConversations(conversations []database.Conversation, sortBy, order string) {
	desc := strings.ToUpper(order) != "ASC"
	compare := func(left, right database.Conversation) int {
		switch strings.ToLower(sortBy) {
		case "duration":
			if left.Duration < right.Duration {
				return -1
			}
			if left.Duration > right.Duration {
				return 1
			}
		case "frequency":
			if left.Frequency < right.Frequency {
				return -1
			}
			if left.Frequency > right.Frequency {
				return 1
			}
		case "talkgroup":
			if left.Talkgroup < right.Talkgroup {
				return -1
			}
			if left.Talkgroup > right.Talkgroup {
				return 1
			}
		default:
			if left.DateTime < right.DateTime {
				return -1
			}
			if left.DateTime > right.DateTime {
				return 1
			}
		}
		return 0
	}
	sort.SliceStable(conversations, func(i, j int) bool {
		result := compare(conversations[i], conversations[j])
		if result == 0 {
			if conversations[i].ID < conversations[j].ID {
				result = -1
			} else if conversations[i].ID > conversations[j].ID {
				result = 1
			}
		}
		if desc {
			return result > 0
		}
		return result < 0
	})
}

func listCallsParamsFromRequest(r *http.Request) database.ListCallsParams {
	sourceIDs := parseCSVQuery(r.URL.Query().Get("sourceId"))
	if extra := parseCSVQuery(r.URL.Query().Get("sourceIds")); len(extra) > 0 {
		sourceIDs = append(sourceIDs, extra...)
	}
	return database.ListCallsParams{
		Limit:         boundedQueryInt(r, "limit", 100, 1, 1000),
		Offset:        boundedQueryInt(r, "offset", 0, 0, 1_000_000),
		SortBy:        r.URL.Query().Get("sort"),
		Order:         r.URL.Query().Get("order"),
		Search:        r.URL.Query().Get("q"),
		Group:         r.URL.Query().Get("group"),
		Groups:        parseGroupsQuery(r.URL.Query().Get("groups")),
		Talkgroups:    parseTalkgroupsQuery(r.URL.Query().Get("talkgroups")),
		AfterID:       parseInt64Query(r, "after_id", parseInt64Query(r, "afterId", 0)),
		From:          parseTimeQuery(r, "from"),
		To:            parseTimeQuery(r, "to"),
		SourceIDs:     uniqueTrimmed(sourceIDs),
		SystemLabel:   firstNonEmpty(r.URL.Query().Get("system"), r.URL.Query().Get("systemLabel")),
		Frequency:     boundedQueryInt(r, "frequency", 0, 0, 10_000_000_000),
		MinFrequency:  boundedQueryInt(r, "minFrequency", 0, 0, 10_000_000_000),
		MaxFrequency:  boundedQueryInt(r, "maxFrequency", 0, 0, 10_000_000_000),
		MinDuration:   parseFloatQuery(r, "minDuration"),
		MaxDuration:   parseFloatQuery(r, "maxDuration"),
		HasTranscript: parseBoolQuery(r, "hasTranscript"),
	}
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

func filterCallsForAPIKey(h *handler, user authUser, calls []database.Call, sourceByID map[string]database.IngestionSource, sharedSourceIDs map[string]bool, radioSets []database.RadioSet, sourceIDs []string) []database.Call {
	visible := make([]database.Call, 0, len(calls))
	for _, call := range calls {
		if h.callVisibleToUser(user, call, sourceByID, sharedSourceIDs, radioSets, sourceIDs) {
			visible = append(visible, call)
		}
	}
	return visible
}

func filterCallsByRadioSets(calls []database.Call, radioSets []database.RadioSet) []database.Call {
	if len(radioSets) == 0 {
		return calls
	}
	visible := make([]database.Call, 0, len(calls))
	for _, call := range calls {
		if call.Redacted || callMatchesAnyRadioSet(call, radioSets) {
			visible = append(visible, call)
		}
	}
	return visible
}

func boundedQueryInt(r *http.Request, key string, fallback, minValue, maxValue int) int {
	value := strings.TrimSpace(r.URL.Query().Get(key))
	if value == "" {
		return fallback
	}
	n, err := strconv.Atoi(value)
	if err != nil || n < minValue || n > maxValue {
		return fallback
	}
	return n
}

func parseGroupsQuery(raw string) []string {
	groups := make([]string, 0)
	for _, part := range strings.Split(raw, ",") {
		group := strings.TrimSpace(part)
		if group != "" {
			groups = append(groups, group)
		}
	}
	return groups
}

func parseTalkgroupsQuery(raw string) []int {
	talkgroups := make([]int, 0)
	for _, part := range strings.Split(raw, ",") {
		if n, err := strconv.Atoi(strings.TrimSpace(part)); err == nil {
			talkgroups = append(talkgroups, n)
		}
	}
	return talkgroups
}

func (h *handler) sourceAccessMap() (map[string]database.IngestionSource, error) {
	sources, err := h.db.ListIngestionSources(false)
	if err != nil {
		return nil, err
	}
	sourceByID := make(map[string]database.IngestionSource, len(sources))
	for _, source := range sources {
		sourceByID[source.ID] = source
	}
	return sourceByID, nil
}

func redactCallsForUser(h *handler, user authUser, calls []database.Call, sourceByID map[string]database.IngestionSource, sharedSourceIDs map[string]bool) {
	for i := range calls {
		if !h.canReadCall(user, calls[i], sourceByID, sharedSourceIDs) {
			redactCall(&calls[i])
		}
	}
}

func clearTranscriptStatus(calls []database.Call) {
	for i := range calls {
		sanitizeCallTranscriptionFields(&calls[i])
	}
}

func sanitizeCallTranscriptionFields(call *database.Call) {
	call.TranscriptText = ""
	call.TranscriptStatus = ""
	call.TranscriptProvider = ""
}

func (h *handler) transcriptionEnabled() bool {
	return strings.TrimSpace(h.cfg.TranscriptionWorkerToken) != ""
}

func (h *handler) sanitizeCallTranscription(call *database.Call) {
	if h.transcriptionEnabled() {
		return
	}
	sanitizeCallTranscriptionFields(call)
}

func (h *handler) finalizeCallTranscription(call *database.Call) {
	call.TranscriptText = ""
	call.TranscriptProvider = ""
	if !h.transcriptionEnabled() {
		call.TranscriptStatus = ""
		return
	}
	allowed, err := h.db.ShouldTranscribeTalkgroup(call.Talkgroup)
	if err != nil {
		h.logger.Error("check talkgroup transcription policy failed", "talkgroup", call.Talkgroup, "error", err)
		if upsertErr := h.db.UpsertCallTranscriptStatus(call.ID, "pending", ""); upsertErr != nil {
			h.logger.Error("queue transcription job failed", "call_id", call.ID, "error", upsertErr)
		}
		call.TranscriptStatus = "pending"
		return
	}
	if !allowed {
		const message = "talkgroup not enabled for transcription"
		if err := h.db.UpsertCallTranscriptStatus(call.ID, "skipped", message); err != nil {
			h.logger.Error("skip unselected talkgroup transcription job failed", "call_id", call.ID, "talkgroup", call.Talkgroup, "error", err)
			call.TranscriptStatus = "pending"
			return
		}
		call.TranscriptStatus = "skipped"
		return
	}
	if h.cfg.TranscriptionMinDuration > 0 && call.Duration > 0 && call.Duration < h.cfg.TranscriptionMinDuration {
		message := fmt.Sprintf("audio duration %.1fs below %.1fs minimum", call.Duration, h.cfg.TranscriptionMinDuration)
		if err := h.db.UpsertCallTranscriptStatus(call.ID, "skipped", message); err != nil {
			h.logger.Error("skip short transcription job failed", "call_id", call.ID, "duration", call.Duration, "error", err)
			call.TranscriptStatus = "pending"
			return
		}
		call.TranscriptStatus = "skipped"
		return
	}
	if err := h.db.UpsertCallTranscriptStatus(call.ID, "pending", ""); err != nil {
		h.logger.Error("queue transcription job failed", "call_id", call.ID, "error", err)
	}
	call.TranscriptStatus = "pending"
}

// handleCallAudio serves the raw audio bytes for a single call.
func (h *handler) handleCallAudio(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		http.Error(w, "invalid id", http.StatusBadRequest)
		return
	}

	audio, audioType, audioName, ownerUserID, sourceID, err := h.db.GetCallAudio(id)
	if errors.Is(err, sql.ErrNoRows) {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	if err != nil {
		h.logger.Error("get audio failed", "error", err)
		http.Error(w, "query", http.StatusInternalServerError)
		return
	}
	user, ok := h.requireAuthenticated(w, r)
	if !ok {
		return
	}
	sourceByID := map[string]database.IngestionSource{}
	if sourceID != "" {
		if source, found, sourceErr := h.db.GetIngestionSource(sourceID); sourceErr != nil {
			h.logger.Error("load source for call audio failed", "error", sourceErr)
			http.Error(w, "query source", http.StatusInternalServerError)
			return
		} else if found {
			sourceByID[source.ID] = source
		}
	}
	sharedSourceIDs, err := h.sharedSourceIDsForUser(user)
	if err != nil {
		h.logger.Error("list source shares for call audio failed", "error", err)
		http.Error(w, "query source shares", http.StatusInternalServerError)
		return
	}
	call := database.Call{ID: id, UserID: ownerUserID, SourceID: sourceID}
	if full, getErr := h.db.GetCallByID(id); getErr == nil {
		call = full
	}
	radioSets, radioErr := h.scopedRadioSetsForRequest(user, r)
	if radioErr != nil {
		h.logger.Error("load radio sets for call audio failed", "error", radioErr)
		http.Error(w, "query radio sets", http.StatusInternalServerError)
		return
	}
	if !h.callVisibleToCaller(r, user, call, sourceByID, sharedSourceIDs, radioSets) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}

	serveAudioBytes(w, r, audio, audioType, defaultCallAudioName(id, audioName), r.URL.Query().Get("download") == "1", "private, max-age=3600")
}

func (h *handler) canReadCall(user authUser, call database.Call, sourceByID map[string]database.IngestionSource, sharedSourceIDs map[string]bool) bool {
	if isAdmin(user) {
		return true
	}
	if call.SourceID != "" {
		if source, ok := sourceByID[call.SourceID]; ok {
			return source.UserID == user.ID || source.IsShared || (database.IsFederatedSourceID(call.SourceID) && source.Enabled && source.DeletedAt == 0) || sharedSourceIDs[call.SourceID]
		}
	}
	return call.UserID != "" && call.UserID == user.ID
}

func (h *handler) sharedSourceIDsForUser(user authUser) (map[string]bool, error) {
	if isAdmin(user) {
		return map[string]bool{}, nil
	}
	return h.db.ListSharedSourceIDsForUser(user.ID)
}

func redactCall(call *database.Call) {
	call.UserID = ""
	call.System = 0
	call.SystemLabel = "REDACTED"
	call.Talkgroup = 0
	call.TalkgroupLabel = "REDACTED"
	call.TalkgroupGroup = "REDACTED"
	call.TalkgroupTag = ""
	call.Frequency = 0
	call.AudioName = ""
	call.AudioType = ""
	call.Redacted = true
}
