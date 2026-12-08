package harness

import (
	"context"
	"database/sql"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
)

// --- Minimal protobuf wire encoders for test fixtures ---

func pbTag(fieldNum uint64, wireType uint8) []byte {
	return binary.AppendUvarint(nil, (fieldNum<<3)|uint64(wireType))
}

func pbVarint(fieldNum uint64, v uint64) []byte {
	b := pbTag(fieldNum, protoWireVarint)
	return binary.AppendUvarint(b, v)
}

func pbBytes(fieldNum uint64, payload []byte) []byte {
	b := pbTag(fieldNum, protoWireBytes)
	b = binary.AppendUvarint(b, uint64(len(payload)))
	return append(b, payload...)
}

func pbString(fieldNum uint64, s string) []byte {
	return pbBytes(fieldNum, []byte(s))
}

func pbPackedVarints(fieldNum uint64, vals []int64) []byte {
	var packed []byte
	for _, v := range vals {
		packed = binary.AppendUvarint(packed, uint64(v))
	}
	return pbBytes(fieldNum, packed)
}

func pbTimeMsg(sec, nanos int64) []byte {
	var b []byte
	if sec != 0 {
		b = append(b, pbVarint(1, uint64(sec))...)
	}
	if nanos != 0 {
		b = append(b, pbVarint(2, uint64(nanos))...)
	}
	return b
}

func pbKV(k, v string) []byte {
	var b []byte
	b = append(b, pbString(1, k)...)
	b = append(b, pbString(2, v)...)
	return b
}

type agyGenSpec struct {
	idx         int64
	steps       []int64
	input       int64
	output      int64
	cacheWrite  int64
	cacheRead   int64
	reasoning   int64
	ttftSec     int64
	ttftNanos   int64
	genSec      int64
	genNanos    int64
	model       string
	modelEnum   string
	requestID   string
	cascadeID   string
	rootCascade string
	nonGemini   string
	errMsg      string
}

func pbGenMetadata(s agyGenSpec) []byte {
	var usage []byte
	usage = append(usage, pbVarint(1, 1532)...)
	if s.input > 0 {
		usage = append(usage, pbVarint(2, uint64(s.input))...)
	}
	if s.output > 0 {
		usage = append(usage, pbVarint(3, uint64(s.output))...)
	}
	if s.cacheWrite > 0 {
		usage = append(usage, pbVarint(4, uint64(s.cacheWrite))...)
	}
	if s.cacheRead > 0 {
		usage = append(usage, pbVarint(5, uint64(s.cacheRead))...)
	}
	if s.reasoning > 0 {
		usage = append(usage, pbVarint(9, uint64(s.reasoning))...)
	}
	if nonReasoning := s.output - s.reasoning; nonReasoning > 0 {
		usage = append(usage, pbVarint(10, uint64(nonReasoning))...)
	}

	var inner []byte
	inner = append(inner, pbBytes(4, usage)...)
	if s.ttftSec > 0 || s.ttftNanos > 0 {
		inner = append(inner, pbBytes(11, pbTimeMsg(s.ttftSec, s.ttftNanos))...)
	}
	if s.genSec > 0 || s.genNanos > 0 {
		inner = append(inner, pbBytes(12, pbTimeMsg(s.genSec, s.genNanos))...)
	}
	if s.errMsg != "" {
		inner = append(inner, pbBytes(17, pbString(3, s.errMsg))...)
	}
	if s.model != "" {
		inner = append(inner, pbString(19, s.model)...)
	}
	for _, pair := range [][2]string{
		{"request_id", s.requestID},
		{"cascade_id", s.cascadeID},
		{"root_cascade_id", s.rootCascade},
		{"model_enum", s.modelEnum},
		{"used_non_gemini_model", s.nonGemini},
	} {
		if pair[1] != "" {
			inner = append(inner, pbBytes(20, pbKV(pair[0], pair[1]))...)
		}
	}

	var outer []byte
	if len(s.steps) > 0 {
		outer = append(outer, pbPackedVarints(2, s.steps)...)
	}
	outer = append(outer, pbBytes(1, inner)...)
	return outer
}

func pbStepMeta(createdSec, createdNanos int64) []byte {
	return pbBytes(1, pbTimeMsg(createdSec, createdNanos))
}

func pbTrajectoryMeta(cascadeID, workspaceURI string, createdSec int64) []byte {
	var b []byte
	if createdSec > 0 {
		b = append(b, pbBytes(2, pbTimeMsg(createdSec, 0))...)
	}
	if cascadeID != "" {
		b = append(b, pbString(6, cascadeID)...)
	}
	if workspaceURI != "" {
		b = append(b, pbString(7, workspaceURI)...)
	}
	return b
}

type agyStepSpec struct {
	idx          int64
	stepType     int64
	status       int64
	createdSec   int64
	createdNanos int64
}

func writeAgyConvDB(t *testing.T, dbPath, cascadeID, workspaceURI string, createdSec int64, steps []agyStepSpec, gens []agyGenSpec) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	db, err := sql.Open("sqlite", "file:"+dbPath)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer db.Close()

	stmts := []string{
		`CREATE TABLE trajectory_meta (trajectory_id TEXT PRIMARY KEY, cascade_id TEXT, trajectory_type INTEGER, source INTEGER)`,
		`CREATE TABLE steps (idx INTEGER PRIMARY KEY, step_type INTEGER NOT NULL DEFAULT 0, status INTEGER NOT NULL DEFAULT 0, metadata BLOB, step_payload BLOB)`,
		`CREATE TABLE gen_metadata (idx INTEGER PRIMARY KEY, data BLOB, size INTEGER NOT NULL DEFAULT 0)`,
		`CREATE TABLE trajectory_metadata_blob (id TEXT PRIMARY KEY, data BLOB)`,
	}
	for _, s := range stmts {
		if _, err := db.Exec(s); err != nil {
			t.Fatalf("exec %q: %v", s, err)
		}
	}
	if cascadeID != "" {
		if _, err := db.Exec(`INSERT INTO trajectory_meta (trajectory_id, cascade_id, trajectory_type, source) VALUES ('t1', ?, 4, 17)`, cascadeID); err != nil {
			t.Fatalf("insert trajectory_meta: %v", err)
		}
	}
	if cascadeID != "" || workspaceURI != "" || createdSec > 0 {
		if _, err := db.Exec(`INSERT INTO trajectory_metadata_blob (id, data) VALUES ('main', ?)`, pbTrajectoryMeta(cascadeID, workspaceURI, createdSec)); err != nil {
			t.Fatalf("insert trajectory_metadata_blob: %v", err)
		}
	}
	for _, st := range steps {
		if _, err := db.Exec(`INSERT INTO steps (idx, step_type, status, metadata, step_payload) VALUES (?,?,?,?,?)`,
			st.idx, st.stepType, st.status, pbStepMeta(st.createdSec, st.createdNanos), []byte("SECRET PROMPT TEXT")); err != nil {
			t.Fatalf("insert step: %v", err)
		}
	}
	for _, g := range gens {
		blob := pbGenMetadata(g)
		if _, err := db.Exec(`INSERT INTO gen_metadata (idx, data, size) VALUES (?,?,?)`, g.idx, blob, len(blob)); err != nil {
			t.Fatalf("insert gen_metadata: %v", err)
		}
	}
}

type agySummaryRow struct {
	id, workspaceURIs, agentName, parentID string
	depth                                  int64
}

func writeAgySummariesDB(t *testing.T, dbPath string, rows []agySummaryRow) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	db, err := sql.Open("sqlite", "file:"+dbPath)
	if err != nil {
		t.Fatalf("open summaries: %v", err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE conversation_summaries (
		conversation_id TEXT PRIMARY KEY,
		title TEXT NOT NULL DEFAULT '',
		preview TEXT NOT NULL DEFAULT '',
		workspace_uris TEXT NOT NULL DEFAULT '',
		agent_name TEXT NOT NULL DEFAULT '',
		parent_conversation_id TEXT NOT NULL DEFAULT '',
		nesting_depth INTEGER NOT NULL DEFAULT 0
	)`); err != nil {
		t.Fatalf("create conversation_summaries: %v", err)
	}
	for _, r := range rows {
		if _, err := db.Exec(`INSERT INTO conversation_summaries (conversation_id, title, preview, workspace_uris, agent_name, parent_conversation_id, nesting_depth)
			VALUES (?, 'SECRET TITLE', 'SECRET PREVIEW', ?, ?, ?, ?)`,
			r.id, r.workspaceURIs, r.agentName, r.parentID, r.depth); err != nil {
			t.Fatalf("insert summary: %v", err)
		}
	}
}

func runAgyScan(t *testing.T, a *antigravityAdapter, roots []string, states map[string]ScanState, full bool) (events []Event, sessions []SessionInfo, deletes []SourceRef, next map[string]ScanState) {
	t.Helper()
	next = map[string]ScanState{}
	for k, v := range states {
		next[k] = v
	}
	err := a.Scan(context.Background(), ScanInput{
		Roots:  roots,
		States: states,
		Full:   full,
		Emit: func(b Batch) error {
			events = append(events, b.Events...)
			sessions = append(sessions, b.Sessions...)
			deletes = append(deletes, b.Deletes...)
			for _, st := range b.States {
				next[st.Key] = ScanState{
					Mtime:     st.Mtime,
					Size:      st.Size,
					Inode:     st.Inode,
					Offset:    st.Offset,
					Watermark: st.Watermark,
				}
			}
			return nil
		},
	})
	if err != nil {
		t.Fatalf("Scan: %v", err)
	}
	return events, sessions, deletes, next
}

func TestAntigravityReadsCLIAndIDE(t *testing.T) {
	home := t.TempDir()
	cliDB := filepath.Join(home, ".gemini", "antigravity-cli", "conversations", "conv-cli.db")
	ideDB := filepath.Join(home, ".gemini", "antigravity", "conversations", "conv-ide.db")

	writeAgyConvDB(t, cliDB, "conv-cli", "file:///Users/me/My%20Project", 1_796_741_426,
		[]agyStepSpec{
			{idx: 1, stepType: agyStepPlannerResponse, status: agyStepStatusDone, createdSec: 1_796_741_427, createdNanos: 148_000_000},
			{idx: 2, stepType: 132, status: agyStepStatusDone, createdSec: 1_796_741_436},
			{idx: 3, stepType: agyStepPlannerResponse, status: agyStepStatusDone, createdSec: 1_796_741_450, createdNanos: 500_000_000},
			{idx: 4, stepType: agyStepPlannerResponse, status: agyStepStatusDone, createdSec: 1_796_741_460},
			{idx: 5, stepType: agyStepErrorMessage, status: agyStepStatusDone, createdSec: 1_796_741_461},
		},
		[]agyGenSpec{
			{
				idx: 0, steps: []int64{1, 2},
				input: 30096, output: 726, cacheRead: 1000, cacheWrite: 200, reasoning: 435,
				ttftSec: 5, ttftNanos: 393_000_000, genSec: 4, genNanos: 345_000_000,
				model: "gemini-4-neon", requestID: "req-cli-0", cascadeID: "conv-cli", nonGemini: "false",
			},
			{
				idx: 1, steps: []int64{3},
				input: 1200, output: 300, reasoning: 100,
				ttftSec: 2, ttftNanos: 100_000_000, genSec: 1, genNanos: 250_000_000,
				model: "claude-sonnet-4-5", requestID: "req-cli-1", cascadeID: "conv-cli", nonGemini: "true",
			},
			{
				// Zero-token 429 error turn: must be skipped.
				idx: 2, steps: []int64{4, 5},
				modelEnum: "MODEL_PLACEHOLDER_M16", requestID: "req-cli-err",
				errMsg: "RESOURCE_EXHAUSTED (code 429)",
			},
		},
	)

	writeAgyConvDB(t, ideDB, "conv-ide", "file:///Users/me/ide-proj", 1_789_958_800,
		[]agyStepSpec{
			{idx: 1, stepType: agyStepPlannerResponse, status: agyStepStatusDone, createdSec: 1_789_958_827},
		},
		[]agyGenSpec{
			{
				idx: 0, steps: []int64{1},
				input: 5000, output: 200, cacheRead: 8000, reasoning: 150,
				model: "gemini-3.7-flash", requestID: "req-ide-0", cascadeID: "conv-ide",
			},
		},
	)

	a := newAntigravityAdapter(home)
	roots := a.Roots(context.Background(), nil)
	if !a.Available(roots) {
		t.Fatal("Available = false, want true")
	}

	events, sessions, _, _ := runAgyScan(t, a, roots, nil, true)
	if len(events) != 3 {
		t.Fatalf("events = %d, want 3", len(events))
	}
	if len(sessions) != 2 {
		t.Fatalf("sessions = %d, want 2", len(sessions))
	}

	byKey := map[string]Event{}
	for _, e := range events {
		byKey[e.EventKey] = e
	}

	e0, ok := byKey["antigravity|conv-cli|req-cli-0"]
	if !ok {
		t.Fatalf("missing req-cli-0; keys = %v", byKey)
	}
	if e0.Harness != "antigravity" || e0.SessionID != "conv-cli" || e0.Project != "/Users/me/My Project" {
		t.Errorf("e0 identity = (%q, %q, %q)", e0.Harness, e0.SessionID, e0.Project)
	}
	if e0.Model != "gemini-4-neon" || e0.Provider != "google" || e0.Outcome != "tool_use" || e0.AgentType != "main" {
		t.Errorf("e0 route/outcome = (%q, %q, %q, %q)", e0.Model, e0.Provider, e0.Outcome, e0.AgentType)
	}
	if e0.Input != 30096 || e0.Output != 726 || e0.CacheRead != 1000 || e0.CacheWrite != 200 || e0.Reasoning != 435 {
		t.Errorf("e0 tokens = (%d, %d, %d, %d, %d)", e0.Input, e0.Output, e0.CacheRead, e0.CacheWrite, e0.Reasoning)
	}
	// Total excludes Reasoning (already included in Output).
	if e0.Total != 30096+726+1000+200 {
		t.Errorf("e0.Total = %d, want %d", e0.Total, 30096+726+1000+200)
	}
	if e0.TS != 1_796_741_427_148 {
		t.Errorf("e0.TS = %d, want 1796741427148", e0.TS)
	}
	if e0.TTFTMs == nil || *e0.TTFTMs != 5393 {
		t.Errorf("e0.TTFTMs = %v, want 5393", e0.TTFTMs)
	}
	if e0.LatencyMs == nil || *e0.LatencyMs != 9738 {
		t.Errorf("e0.LatencyMs = %v, want 9738", e0.LatencyMs)
	}
	if e0.CostUSD != nil {
		t.Errorf("e0.CostUSD = %v, want nil", e0.CostUSD)
	}

	e1 := byKey["antigravity|conv-cli|req-cli-1"]
	if e1.Model != "claude-sonnet-4-5" || e1.Provider != "anthropic" || e1.Outcome != "ok" {
		t.Errorf("e1 = (%q, %q, %q), want (claude-sonnet-4-5, anthropic, ok)", e1.Model, e1.Provider, e1.Outcome)
	}

	eIDE, ok := byKey["antigravity|conv-ide|req-ide-0"]
	if !ok {
		t.Fatal("missing IDE event req-ide-0")
	}
	if eIDE.Project != "/Users/me/ide-proj" || eIDE.Model != "gemini-3.7-flash" || eIDE.Total != 13200 {
		t.Errorf("eIDE = (%q, %q, %d)", eIDE.Project, eIDE.Model, eIDE.Total)
	}
}

func TestAntigravitySubagentAndSummaryFallback(t *testing.T) {
	home := t.TempDir()
	cliDir := filepath.Join(home, ".gemini", "antigravity-cli")
	subDB := filepath.Join(cliDir, "conversations", "sub-1.db")
	subFallbackDB := filepath.Join(cliDir, "conversations", "sub-2.db")

	// sub-1 has no workspace in trajectory_metadata_blob; summary DB provides both project and parent/agent.
	writeAgyConvDB(t, subDB, "sub-1", "", 1_796_000_000,
		[]agyStepSpec{{idx: 1, stepType: agyStepPlannerResponse, status: agyStepStatusDone, createdSec: 1_796_000_005}},
		[]agyGenSpec{{
			idx: 0, steps: []int64{1}, input: 500, output: 100,
			model: "gemini-3.7-flash-tiered", requestID: "req-sub-1",
		}},
	)
	writeAgySummariesDB(t, filepath.Join(cliDir, "conversation_summaries.db"), []agySummaryRow{
		{
			id:            "sub-1",
			workspaceURIs: `["file:///Users/me/from-summary"]`,
			agentName:     "wiki_translator",
			parentID:      "parent-1",
			depth:         1,
		},
	})

	// sub-2 is absent from summaries DB but carries root_cascade_id != cascade_id in gen_metadata.
	writeAgyConvDB(t, subFallbackDB, "sub-2", "file:///Users/me/direct", 1_796_000_010,
		[]agyStepSpec{{idx: 1, stepType: agyStepPlannerResponse, status: agyStepStatusDone, createdSec: 1_796_000_015}},
		[]agyGenSpec{{
			idx: 0, steps: []int64{1}, input: 300, output: 50,
			model: "gemini-4-hydrogen", requestID: "req-sub-2",
			cascadeID: "sub-2", rootCascade: "parent-root",
		}},
	)

	a := newAntigravityAdapter(home)
	events, sessions, _, _ := runAgyScan(t, a, a.Roots(context.Background(), nil), nil, true)
	if len(events) != 2 || len(sessions) != 2 {
		t.Fatalf("got %d events, %d sessions; want 2, 2", len(events), len(sessions))
	}

	bySess := map[string]Event{}
	for _, e := range events {
		bySess[e.SessionID] = e
	}
	s1 := bySess["sub-1"]
	if s1.AgentType != "subagent" || s1.ParentSessionID != "parent-1" || s1.AgentName != "wiki_translator" || s1.Project != "/Users/me/from-summary" {
		t.Errorf("sub-1 = (%q, %q, %q, %q)", s1.AgentType, s1.ParentSessionID, s1.AgentName, s1.Project)
	}
	s2 := bySess["sub-2"]
	if s2.AgentType != "subagent" || s2.ParentSessionID != "parent-root" || s2.Project != "/Users/me/direct" {
		t.Errorf("sub-2 = (%q, %q, %q)", s2.AgentType, s2.ParentSessionID, s2.Project)
	}
}

func TestAntigravityIncrementalWALAndInodeReplace(t *testing.T) {
	home := t.TempDir()
	convDir := filepath.Join(home, ".gemini", "antigravity-cli", "conversations")
	dbPath := filepath.Join(convDir, "live.db")

	writeAgyConvDB(t, dbPath, "live", "file:///proj", 1_796_000_000,
		[]agyStepSpec{{idx: 1, stepType: agyStepPlannerResponse, status: agyStepStatusDone, createdSec: 1_796_000_001}},
		[]agyGenSpec{{idx: 0, steps: []int64{1}, input: 100, output: 20, model: "gemini-4-neon", requestID: "r0"}},
	)

	a := newAntigravityAdapter(home)
	roots := []string{convDir}

	// 1. Initial scan.
	ev1, _, del1, states := runAgyScan(t, a, roots, nil, false)
	if len(ev1) != 1 || len(del1) != 0 {
		t.Fatalf("first scan: events=%d deletes=%d, want 1, 0", len(ev1), len(del1))
	}
	key := sqlKey("antigravity", dbPath)
	if states[key].Watermark != 1 {
		t.Fatalf("watermark = %d, want 1", states[key].Watermark)
	}

	// 2. Empty 0-byte -wal file must not trigger a rescan.
	if err := os.WriteFile(dbPath+"-wal", nil, 0o644); err != nil {
		t.Fatalf("write empty wal: %v", err)
	}
	ev2, _, _, states := runAgyScan(t, a, roots, states, false)
	if len(ev2) != 0 {
		t.Fatalf("unchanged scan with 0-byte wal emitted %d events, want 0", len(ev2))
	}

	// 3. Switch DB to WAL mode and append a second generation while keeping a reader open
	// so the write remains in the non-empty -wal file rather than checkpointing.
	wdb, err := sql.Open("sqlite", "file:"+dbPath)
	if err != nil {
		t.Fatalf("open writer: %v", err)
	}
	if _, err := wdb.Exec(`PRAGMA journal_mode=WAL; PRAGMA wal_autocheckpoint=0;`); err != nil {
		wdb.Close()
		t.Fatalf("enable wal: %v", err)
	}
	if _, err := wdb.Exec(`INSERT INTO steps (idx, step_type, status, metadata) VALUES (2, 15, 3, ?)`, pbStepMeta(1_796_000_010, 0)); err != nil {
		wdb.Close()
		t.Fatalf("insert step 2: %v", err)
	}
	blob1 := pbGenMetadata(agyGenSpec{idx: 1, steps: []int64{2}, input: 200, output: 50, model: "gemini-4-neon", requestID: "r1"})
	if _, err := wdb.Exec(`INSERT INTO gen_metadata (idx, data, size) VALUES (1, ?, ?)`, blob1, len(blob1)); err != nil {
		wdb.Close()
		t.Fatalf("insert gen 1: %v", err)
	}

	ev3, _, del3, states := runAgyScan(t, a, roots, states, false)
	wdb.Close()
	if len(ev3) != 1 || ev3[0].EventKey != "antigravity|live|r1" || len(del3) != 0 {
		t.Fatalf("incremental WAL scan: events=%v deletes=%d, want only r1", ev3, len(del3))
	}
	if states[key].Watermark != 2 {
		t.Fatalf("watermark after WAL append = %d, want 2", states[key].Watermark)
	}

	// 4. Replacing the DB file with a new inode must emit a delete and rescan from idx=0.
	tmpPath := filepath.Join(convDir, "live-new.tmp")
	writeAgyConvDB(t, tmpPath, "live", "file:///proj", 1_796_000_100,
		[]agyStepSpec{{idx: 1, stepType: agyStepPlannerResponse, status: agyStepStatusDone, createdSec: 1_796_000_101}},
		[]agyGenSpec{{idx: 0, steps: []int64{1}, input: 999, output: 11, model: "gemini-4-neon", requestID: "r-fresh"}},
	)
	_ = os.Remove(dbPath + "-wal")
	_ = os.Remove(dbPath + "-shm")
	if err := os.Rename(tmpPath, dbPath); err != nil {
		t.Fatalf("rename replacement: %v", err)
	}

	ev4, _, del4, states := runAgyScan(t, a, roots, states, false)
	if len(del4) != 1 || del4[0].SourceFile != dbPath {
		t.Fatalf("replaced scan deletes = %v, want [%s]", del4, dbPath)
	}
	if len(ev4) != 1 || ev4[0].EventKey != "antigravity|live|r-fresh" || ev4[0].Input != 999 {
		t.Fatalf("replaced scan events = %v, want r-fresh(999)", ev4)
	}
	if states[key].Watermark != 1 {
		t.Fatalf("watermark after replace = %d, want 1", states[key].Watermark)
	}
}

func TestAntigravityGracefulHandlingAndMetadata(t *testing.T) {
	home := t.TempDir()
	cliDir := filepath.Join(home, ".gemini", "antigravity-cli")
	convDir := filepath.Join(cliDir, "conversations")
	if err := os.MkdirAll(convDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	// Summary DB inside a user-added parent root must not be treated as a conversation DB.
	writeAgySummariesDB(t, filepath.Join(cliDir, "conversation_summaries.db"), nil)

	// Corrupt DB and schema-less DB must be skipped gracefully.
	if err := os.WriteFile(filepath.Join(convDir, "corrupt.db"), []byte("not a sqlite file"), 0o644); err != nil {
		t.Fatalf("write corrupt: %v", err)
	}
	emptyDBPath := filepath.Join(convDir, "empty.db")
	edb, err := sql.Open("sqlite", "file:"+emptyDBPath)
	if err != nil {
		t.Fatalf("open empty: %v", err)
	}
	_, _ = edb.Exec(`CREATE TABLE other (id INTEGER)`)
	edb.Close()

	a := newAntigravityAdapter(home)
	if a.ID() != "antigravity" || a.DisplayName() != "Antigravity" || a.ParserVersion() != antigravityParserVersion {
		t.Errorf("metadata = (%q, %q, %d)", a.ID(), a.DisplayName(), a.ParserVersion())
	}

	// Passing parent app-data dir as root must discover conversations/*.db and ignore conversation_summaries.db.
	events, sessions, _, states := runAgyScan(t, a, []string{cliDir}, nil, false)
	if len(events) != 0 || len(sessions) != 0 {
		t.Errorf("got %d events, %d sessions; want 0, 0", len(events), len(sessions))
	}
	if _, ok := states[sqlKey("antigravity", filepath.Join(cliDir, "conversation_summaries.db"))]; ok {
		t.Errorf("conversation_summaries.db must not be scanned as a conversation")
	}
	if _, ok := states[sqlKey("antigravity", emptyDBPath)]; !ok {
		t.Errorf("empty.db should still record scan state so it is skipped on subsequent ticks")
	}
}
