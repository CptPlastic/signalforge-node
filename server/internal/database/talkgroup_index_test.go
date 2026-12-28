package database

import (
	"strings"
	"testing"
)

func TestTalkgroupIndexListingsAndRadioSetSources(t *testing.T) {
	db := openTestDB(t)

	if err := db.UpsertIngestionSource(IngestionSource{
		ID: "src-alpha", Label: "Alpha", Enabled: true, IsShared: true, SystemID: 1, SystemLabel: "SysA",
	}); err != nil {
		t.Fatalf("upsert source: %v", err)
	}

	insert := func(talkgroup int, label, group, source string, datetime int64) {
		t.Helper()
		call := &Call{
			DateTime:       datetime,
			System:         1,
			SystemLabel:    "SysA",
			Talkgroup:      talkgroup,
			TalkgroupLabel: label,
			TalkgroupGroup: group,
			SourceID:       source,
			AudioName:      "clip.mp3",
			AudioType:      "audio/mpeg",
		}
		if _, err := db.InsertCall(call, []byte("audio")); err != nil {
			t.Fatalf("insert call tg=%d: %v", talkgroup, err)
		}
	}

	insert(100, "Dispatch", "Law", "src-alpha", 100)
	insert(100, "Dispatch Updated", "Law", "src-alpha", 200)
	insert(200, "Fire", "Fire", "src-alpha", 150)
	insert(0, "Unknown", "", "src-alpha", 160)

	talkgroups, err := db.ListDistinctTalkgroups("", true)
	if err != nil {
		t.Fatalf("list distinct talkgroups: %v", err)
	}
	if len(talkgroups) != 2 {
		t.Fatalf("distinct talkgroups = %#v, want 2", talkgroups)
	}
	if talkgroups[0].Talkgroup != 100 || talkgroups[0].TalkgroupLabel != "Dispatch Updated" {
		t.Fatalf("latest talkgroup 100 metadata = %#v", talkgroups[0])
	}
	if talkgroups[1].Talkgroup != 200 || talkgroups[1].TalkgroupGroup != "Fire" {
		t.Fatalf("talkgroup 200 = %#v", talkgroups[1])
	}

	groups, err := db.ListTalkgroupGroups("", true)
	if err != nil {
		t.Fatalf("list groups: %v", err)
	}
	if len(groups) != 2 || groups[0] != "Fire" || groups[1] != "Law" {
		t.Fatalf("groups = %#v", groups)
	}

	resolved, err := db.ListDistinctTalkgroupsForGroups([]string{"Law"}, nil)
	if err != nil {
		t.Fatalf("resolve groups: %v", err)
	}
	if len(resolved) != 1 || resolved[0] != 100 {
		t.Fatalf("resolved talkgroups = %#v", resolved)
	}

	sourceIDs, err := db.ListSourceIDsForTalkgroups([]int{100, 200})
	if err != nil {
		t.Fatalf("source ids for talkgroups: %v", err)
	}
	if len(sourceIDs) != 1 || sourceIDs[0] != "src-alpha" {
		t.Fatalf("source ids = %#v", sourceIDs)
	}

	groupSources, err := db.ListSourceIDsForTalkgroupGroups([]string{"Law"})
	if err != nil {
		t.Fatalf("source ids for groups: %v", err)
	}
	if len(groupSources) != 1 || groupSources[0] != "src-alpha" {
		t.Fatalf("group source ids = %#v", groupSources)
	}

	sets := []RadioSet{
		{SelectionMode: "talkgroups", Talkgroups: []int{100}},
		{SelectionMode: "groups", TalkgroupGroups: []string{"Fire"}},
	}
	if err := db.AttachRadioSetSourceIDs(sets); err != nil {
		t.Fatalf("attach source ids: %v", err)
	}
	if len(sets[0].SourceIDs) != 1 || sets[0].SourceIDs[0] != "src-alpha" {
		t.Fatalf("talkgroup set sources = %#v", sets[0].SourceIDs)
	}
	if len(sets[1].SourceIDs) != 1 || sets[1].SourceIDs[0] != "src-alpha" {
		t.Fatalf("group set sources = %#v", sets[1].SourceIDs)
	}

	var indexName string
	if err := db.db.QueryRow(`
		SELECT indexname FROM pg_indexes
		WHERE tablename = 'calls' AND indexname = 'idx_calls_talkgroup_datetime'
	`).Scan(&indexName); err != nil {
		t.Fatalf("expected concurrent talkgroup datetime index: %v", err)
	}

	planRows, err := db.db.Query(`
		EXPLAIN
		SELECT DISTINCT ON (i.talkgroup) i.talkgroup, i.talkgroup_label, i.talkgroup_group, i.system_label
		FROM call_talkgroup_index i
		WHERE i.talkgroup > 0
		ORDER BY i.talkgroup, i.last_datetime DESC, i.last_call_id DESC`)
	if err != nil {
		t.Fatalf("explain distinct talkgroups: %v", err)
	}
	defer planRows.Close()
	var plan strings.Builder
	for planRows.Next() {
		var line string
		if err := planRows.Scan(&line); err != nil {
			t.Fatalf("scan plan: %v", err)
		}
		plan.WriteString(line)
		plan.WriteByte('\n')
	}
	if !strings.Contains(plan.String(), "call_talkgroup_index") {
		t.Fatalf("distinct talkgroup plan did not use catalog:\n%s", plan.String())
	}
	if strings.Contains(plan.String(), "Seq Scan on calls") {
		t.Fatalf("distinct talkgroup plan still scanned calls:\n%s", plan.String())
	}
}

func TestTalkgroupIndexUpdatesAfterCallDelete(t *testing.T) {
	db := openTestDB(t)

	first := &Call{DateTime: 10, Talkgroup: 321, TalkgroupLabel: "Old", TalkgroupGroup: "Ops", SystemLabel: "Sys"}
	firstID, err := db.InsertCall(first, []byte("a"))
	if err != nil {
		t.Fatalf("insert first: %v", err)
	}
	second := &Call{DateTime: 20, Talkgroup: 321, TalkgroupLabel: "New", TalkgroupGroup: "Ops", SystemLabel: "Sys"}
	if _, err := db.InsertCall(second, []byte("b")); err != nil {
		t.Fatalf("insert second: %v", err)
	}

	if _, err := db.DeleteCallsByIDs([]int64{firstID}); err != nil {
		t.Fatalf("delete first: %v", err)
	}
	talkgroups, err := db.ListDistinctTalkgroups("", true)
	if err != nil {
		t.Fatalf("list after partial delete: %v", err)
	}
	if len(talkgroups) != 1 || talkgroups[0].TalkgroupLabel != "New" {
		t.Fatalf("after deleting older call = %#v", talkgroups)
	}

	if _, err := db.DeleteTalkgroup(321); err != nil {
		t.Fatalf("delete talkgroup: %v", err)
	}
	talkgroups, err = db.ListDistinctTalkgroups("", true)
	if err != nil {
		t.Fatalf("list after talkgroup delete: %v", err)
	}
	if len(talkgroups) != 0 {
		t.Fatalf("expected no talkgroups after delete, got %#v", talkgroups)
	}
}

func TestCallStorageStatsAvoidToastRead(t *testing.T) {
	db := openTestDB(t)
	call := &Call{DateTime: 1, Talkgroup: 1, AudioName: "clip.mp3", AudioType: "audio/mpeg"}
	if _, err := db.InsertCall(call, []byte("abcdef")); err != nil {
		t.Fatalf("insert: %v", err)
	}
	stats, err := db.GetCallStorageStats()
	if err != nil {
		t.Fatalf("storage stats: %v", err)
	}
	if stats.CallCount < 1 {
		t.Fatalf("call count = %d", stats.CallCount)
	}
	if stats.AudioBytes <= 0 {
		t.Fatalf("audio bytes = %d", stats.AudioBytes)
	}
}
