package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/projectseven-co-ltd/p7-scanner/server/internal/config"
	"github.com/projectseven-co-ltd/p7-scanner/server/internal/database"
)

func TestCallLogAPIKeyFromRequest(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/api/v1/call-log", nil)
	req.Header.Set("Authorization", "Bearer sf_log_abc")
	if got := callLogAPIKeyFromRequest(req); got != "sf_log_abc" {
		t.Fatalf("bearer key = %q", got)
	}

	req = httptest.NewRequest(http.MethodGet, "/api/v1/call-log", nil)
	req.Header.Set("X-API-Key", "sf_log_xyz")
	if got := callLogAPIKeyFromRequest(req); got != "sf_log_xyz" {
		t.Fatalf("x-api-key = %q", got)
	}

	req = httptest.NewRequest(http.MethodGet, "/api/v1/call-log", nil)
	req.Header.Set("Authorization", "Bearer session-token")
	if got := callLogAPIKeyFromRequest(req); got != "" {
		t.Fatalf("session bearer should not be treated as a call log key, got %q", got)
	}

	req = httptest.NewRequest(http.MethodGet, "/api/v1/call-log", nil)
	req.Header.Set("X-API-Key", "sk_live_source")
	if got := callLogAPIKeyFromRequest(req); got != "" {
		t.Fatalf("source upload key should be ignored, got %q", got)
	}
}

func TestCallLogAPIKeyAllowedRoutes(t *testing.T) {
	allowed := []string{
		"/api/v1/call-log",
		"/api/v1/call-log/42",
		"/api/v1/calls",
		"/api/v1/conversations",
		"/api/v1/calls/groups",
		"/api/v1/calls/42/audio",
		"/api/v1/health",
		"/api/call-upload",
	}
	for _, path := range allowed {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		if path == "/api/call-upload" {
			req = httptest.NewRequest(http.MethodPost, path, nil)
		}
		if !callLogAPIKeyAllowed(req) {
			t.Fatalf("expected %s to be allowed", path)
		}
	}

	denied := []string{
		"/api/v1/call-log/keys",
		"/api/v1/users",
		"/api/v1/sources",
		"/api/v1/radio-sets",
	}
	for _, path := range denied {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		if callLogAPIKeyAllowed(req) {
			t.Fatalf("expected %s to be denied", path)
		}
	}
}

func TestCallMatchesRadioSet(t *testing.T) {
	ptt := 9000001
	set := database.RadioSet{Talkgroups: []int{101, 202}, PTTTalkgroup: &ptt}
	if !callMatchesRadioSet(database.Call{Talkgroup: 101}, set) {
		t.Fatal("expected talkgroup match")
	}
	if !callMatchesRadioSet(database.Call{Talkgroup: 9000001}, set) {
		t.Fatal("expected PTT talkgroup match")
	}
	if callMatchesRadioSet(database.Call{Talkgroup: 303}, set) {
		t.Fatal("did not expect unmatched talkgroup")
	}

	groupSet := database.RadioSet{SelectionMode: "groups", TalkgroupGroups: []string{"OKC"}}
	if !callMatchesRadioSet(database.Call{TalkgroupGroup: "OKC"}, groupSet) {
		t.Fatal("expected group match")
	}
}

func TestListCallsParamsFromRequestParsesSearchFilters(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/api/v1/call-log?q=shots&from=1700000000&to=1700001000&sourceId=src-a&hasTranscript=true&minDuration=1.5&after_id=9&system=OKWIN", nil)
	params := listCallsParamsFromRequest(req)
	if params.Search != "shots" {
		t.Fatalf("search = %q", params.Search)
	}
	if params.From != 1700000000 || params.To != 1700001000 {
		t.Fatalf("time range = %d-%d", params.From, params.To)
	}
	if len(params.SourceIDs) != 1 || params.SourceIDs[0] != "src-a" {
		t.Fatalf("source ids = %#v", params.SourceIDs)
	}
	if params.HasTranscript == nil || !*params.HasTranscript {
		t.Fatal("expected hasTranscript=true")
	}
	if params.MinDuration != 1.5 {
		t.Fatalf("minDuration = %v", params.MinDuration)
	}
	if params.AfterID != 9 {
		t.Fatalf("after id = %d", params.AfterID)
	}
	if params.SystemLabel != "OKWIN" {
		t.Fatalf("system = %q", params.SystemLabel)
	}
}

func TestParseTimeQueryAcceptsRFC3339AndDate(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/api/v1/call-log?from=2026-01-02T03:04:05Z", nil)
	if got := parseTimeQuery(req, "from"); got != time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC).Unix() {
		t.Fatalf("rfc3339 = %d", got)
	}
	req = httptest.NewRequest(http.MethodGet, "/api/v1/call-log?from=2026-01-02", nil)
	if got := parseTimeQuery(req, "from"); got != time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC).Unix() {
		t.Fatalf("date = %d", got)
	}
}

func openCallLogTestDB(t *testing.T) *database.DB {
	t.Helper()
	dsn := strings.TrimSpace(os.Getenv("TEST_DATABASE_URL"))
	if dsn == "" {
		dsn = os.Getenv("DATABASE_URL")
	}
	if dsn == "" {
		dsn = "postgres://p7scanner@localhost:5432/p7scanner?sslmode=disable"
	}
	unlock, err := database.LockAuthTestsDSN(dsn)
	if err != nil {
		t.Skipf("postgres unavailable: %v", err)
	}
	db, err := database.Open(dsn)
	if err != nil {
		unlock()
		t.Skipf("postgres unavailable: %v", err)
	}
	t.Cleanup(func() {
		_ = db.Close()
		unlock()
	})
	db.SetAutoApproveUsers(true)
	return db
}

func TestCallLogAPIKeyAuthSearchAndIncrementalIngest(t *testing.T) {
	db := openCallLogTestDB(t)
	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	owner, err := db.EnsureUserByEmail("calllog-owner-" + suffix + "@example.com")
	if err != nil {
		t.Fatalf("create owner: %v", err)
	}
	time.Sleep(2 * time.Millisecond)
	other, err := db.EnsureUserByEmail("calllog-other-" + suffix + "@example.com")
	if err != nil {
		t.Fatalf("create other: %v", err)
	}

	sourceID := "src-calllog-" + suffix
	if err := db.UpsertIngestionSource(database.IngestionSource{
		ID: sourceID, UserID: owner.ID, Label: "Call Log Test", Enabled: true, SystemID: 1, SystemLabel: "OKWIN", UpdatedAt: time.Now().Unix(),
	}); err != nil {
		t.Fatalf("upsert source: %v", err)
	}
	otherSourceID := "src-other-" + suffix
	if err := db.UpsertIngestionSource(database.IngestionSource{
		ID: otherSourceID, UserID: other.ID, Label: "Other Source", Enabled: true, SystemID: 1, SystemLabel: "OKWIN", UpdatedAt: time.Now().Unix(),
	}); err != nil {
		t.Fatalf("upsert other source: %v", err)
	}

	now := time.Now().Unix()
	firstID := insertTestCall(t, db, owner.ID, sourceID, 101, "Dispatch", "shots fired downtown", now-30)
	secondID := insertTestCall(t, db, owner.ID, sourceID, 202, "Tac", "routine traffic", now-20)
	hiddenID := insertTestCall(t, db, other.ID, otherSourceID, 101, "Dispatch", "secret channel", now-10)

	session, err := db.CreateUserSession(owner.ID, time.Hour)
	if err != nil {
		t.Fatalf("session: %v", err)
	}

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	router := NewRouter(logger, config.Config{AppEnv: "development", TranscriptionWorkerToken: "test-token"}, db)

	createBody := `{"label":"Grok Voice","sourceIds":["` + sourceID + `"]}`
	createReq := httptest.NewRequest(http.MethodPost, "/api/v1/call-log/keys", strings.NewReader(createBody))
	createReq.Header.Set("Content-Type", "application/json")
	createReq.AddCookie(&http.Cookie{Name: sessionCookieName, Value: session})
	createRec := httptest.NewRecorder()
	router.ServeHTTP(createRec, createReq)
	if createRec.Code != http.StatusCreated {
		t.Fatalf("create key status %d: %s", createRec.Code, createRec.Body.String())
	}
	var created database.CallLogAPIKey
	if err := json.Unmarshal(createRec.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode created key: %v", err)
	}
	if created.APIKey == "" || !strings.HasPrefix(created.APIKey, database.CallLogAPIKeyPrefix) {
		t.Fatalf("expected plaintext key once, got %#v", created)
	}

	listReq := httptest.NewRequest(http.MethodGet, "/api/v1/call-log/keys", nil)
	listReq.AddCookie(&http.Cookie{Name: sessionCookieName, Value: session})
	listRec := httptest.NewRecorder()
	router.ServeHTTP(listRec, listReq)
	if listRec.Code != http.StatusOK {
		t.Fatalf("list keys status %d: %s", listRec.Code, listRec.Body.String())
	}
	if strings.Contains(listRec.Body.String(), created.APIKey) {
		t.Fatal("list keys must not return the secret")
	}

	searchReq := httptest.NewRequest(http.MethodGet, "/api/v1/call-log?q=shots&hasTranscript=true", nil)
	searchReq.Header.Set("Authorization", "Bearer "+created.APIKey)
	searchRec := httptest.NewRecorder()
	router.ServeHTTP(searchRec, searchReq)
	if searchRec.Code != http.StatusOK {
		t.Fatalf("search status %d: %s", searchRec.Code, searchRec.Body.String())
	}
	var searchPage CallLogPage
	if err := json.Unmarshal(searchRec.Body.Bytes(), &searchPage); err != nil {
		t.Fatalf("decode search: %v", err)
	}
	if len(searchPage.Calls) != 1 || searchPage.Calls[0].ID != firstID {
		t.Fatalf("search calls = %#v", searchPage.Calls)
	}
	if searchPage.Calls[0].AudioURL != fmt.Sprintf("/api/v1/calls/%d/audio", firstID) {
		t.Fatalf("audio url = %q", searchPage.Calls[0].AudioURL)
	}

	ingestReq := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/v1/call-log?after_id=%d&limit=10", firstID-1), nil)
	ingestReq.Header.Set("X-API-Key", created.APIKey)
	ingestRec := httptest.NewRecorder()
	router.ServeHTTP(ingestRec, ingestReq)
	if ingestRec.Code != http.StatusOK {
		t.Fatalf("ingest status %d: %s", ingestRec.Code, ingestRec.Body.String())
	}
	var ingestPage CallLogPage
	if err := json.Unmarshal(ingestRec.Body.Bytes(), &ingestPage); err != nil {
		t.Fatalf("decode ingest: %v", err)
	}
	if len(ingestPage.Calls) != 2 {
		t.Fatalf("expected 2 scoped calls, got %#v", ingestPage.Calls)
	}
	if ingestPage.Calls[0].ID != firstID || ingestPage.Calls[1].ID != secondID {
		t.Fatalf("incremental order = %#v", ingestPage.Calls)
	}
	for _, call := range ingestPage.Calls {
		if call.ID == hiddenID {
			t.Fatal("scoped key returned another user's call")
		}
	}

	audioReq := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/v1/calls/%d/audio", firstID), nil)
	audioReq.Header.Set("Authorization", "Bearer "+created.APIKey)
	audioRec := httptest.NewRecorder()
	router.ServeHTTP(audioRec, audioReq)
	if audioRec.Code != http.StatusOK {
		t.Fatalf("audio status %d: %s", audioRec.Code, audioRec.Body.String())
	}

	hiddenAudio := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/v1/calls/%d/audio", hiddenID), nil)
	hiddenAudio.Header.Set("X-API-Key", created.APIKey)
	hiddenRec := httptest.NewRecorder()
	router.ServeHTTP(hiddenRec, hiddenAudio)
	if hiddenRec.Code != http.StatusForbidden && hiddenRec.Code != http.StatusNotFound {
		t.Fatalf("expected hidden audio to be blocked, got %d", hiddenRec.Code)
	}

	usersReq := httptest.NewRequest(http.MethodGet, "/api/v1/users", nil)
	usersReq.Header.Set("Authorization", "Bearer "+created.APIKey)
	usersRec := httptest.NewRecorder()
	router.ServeHTTP(usersRec, usersReq)
	if usersRec.Code != http.StatusForbidden {
		t.Fatalf("expected api key to be denied admin routes, got %d", usersRec.Code)
	}

	revokeReq := httptest.NewRequest(http.MethodDelete, "/api/v1/call-log/keys/"+created.ID, nil)
	revokeReq.AddCookie(&http.Cookie{Name: sessionCookieName, Value: session})
	revokeRec := httptest.NewRecorder()
	router.ServeHTTP(revokeRec, revokeReq)
	if revokeRec.Code != http.StatusOK {
		t.Fatalf("revoke status %d: %s", revokeRec.Code, revokeRec.Body.String())
	}

	revokedReq := httptest.NewRequest(http.MethodGet, "/api/v1/call-log", nil)
	revokedReq.Header.Set("Authorization", "Bearer "+created.APIKey)
	revokedRec := httptest.NewRecorder()
	router.ServeHTTP(revokedRec, revokedReq)
	if revokedRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected revoked key to be unauthorized, got %d", revokedRec.Code)
	}

	cookieReq := httptest.NewRequest(http.MethodGet, "/api/v1/calls?limit=5", nil)
	cookieReq.AddCookie(&http.Cookie{Name: sessionCookieName, Value: session})
	cookieRec := httptest.NewRecorder()
	router.ServeHTTP(cookieRec, cookieReq)
	if cookieRec.Code != http.StatusOK {
		t.Fatalf("session cookie calls status %d: %s", cookieRec.Code, cookieRec.Body.String())
	}
}

func insertTestCall(t *testing.T, db *database.DB, userID, sourceID string, talkgroup int, label, transcript string, dateTime int64) int64 {
	t.Helper()
	call := &database.Call{
		UserID:         userID,
		SourceID:       sourceID,
		DateTime:       dateTime,
		System:         1,
		SystemLabel:    "OKWIN",
		Talkgroup:      talkgroup,
		TalkgroupLabel: label,
		TalkgroupGroup: "Test",
		Frequency:      853000000,
		Duration:       2.5,
		AudioName:      "call.wav",
		AudioType:      "audio/wav",
	}
	id, err := db.InsertCall(call, bytes.Repeat([]byte("A"), 64))
	if err != nil {
		t.Fatalf("insert call: %v", err)
	}
	if err := db.UpsertCallTranscriptStatus(id, "pending", ""); err != nil {
		t.Fatalf("queue transcript: %v", err)
	}
	if err := db.CompleteTranscriptionJob(id, transcript, "test", "en", 0.9); err != nil {
		t.Fatalf("complete transcript: %v", err)
	}
	return id
}
