package harness

import (
	"context"
	"database/sql"
	"encoding/binary"
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// antigravityParserVersion is bumped when the Antigravity parse rules change. The sync
// engine then clears this harness's stored cursors and events, because old watermarks no
// longer describe what the parser reads.
const antigravityParserVersion = 1

const (
	agyStepPlannerResponse = 15
	agyStepErrorMessage    = 17
	agyStepStatusDone      = 3

	agyStepQueryChunk = 500
)

// antigravityFile is one per-conversation SQLite database together with its WAL-aware
// signature used for incremental skip decisions.
type antigravityFile struct {
	Path  string
	Inode int64
	Mtime int64
	Size  int64
}

// antigravitySummary holds the non-content metadata read from a sibling
// conversation_summaries.db: project fallback and subagent hierarchy.
type antigravitySummary struct {
	Project         string
	AgentName       string
	ParentSessionID string
	NestingDepth    int64
}

// antigravityStep holds the whitelisted metadata of one row from a conversation DB's
// steps table. step_payload and task_details are never selected.
type antigravityStep struct {
	StepType  int64
	Status    int64
	CreatedMs int64
}

// antigravityGen holds the whitelisted fields decoded from one gen_metadata protobuf blob.
type antigravityGen struct {
	Idx           int64
	StepIdxs      []int64
	Input         int64
	Output        int64
	CacheWrite    int64
	CacheRead     int64
	Reasoning     int64
	TTFTMs        int64
	GenMs         int64
	Model         string
	ModelEnum     string
	RequestID     string
	CascadeID     string
	RootCascadeID string
	UsedNonGemini string
	HasError      bool
}

// antigravityTrajectoryMeta holds whitelisted fields from trajectory_metadata_blob.
type antigravityTrajectoryMeta struct {
	CascadeID string
	Project   string
	CreatedMs int64
}

// antigravityAdapter reads Antigravity's per-conversation SQLite databases from both the
// CLI (~/.gemini/antigravity-cli/conversations) and IDE (~/.gemini/antigravity/conversations).
// Both share the same schema and protobuf wire format, with disjoint conversation IDs.
type antigravityAdapter struct {
	home string
}

func newAntigravityAdapter(home string) *antigravityAdapter {
	return &antigravityAdapter{home: home}
}

func (a *antigravityAdapter) ID() string           { return "antigravity" }
func (a *antigravityAdapter) DisplayName() string  { return "Antigravity" }
func (a *antigravityAdapter) ParserVersion() int64 { return antigravityParserVersion }

// Roots returns Antigravity's CLI and IDE conversation directories plus user-added extras.
func (a *antigravityAdapter) Roots(_ context.Context, extra []string) []string {
	roots := []string{
		filepath.Join(a.home, ".gemini", "antigravity-cli", "conversations"),
		filepath.Join(a.home, ".gemini", "antigravity", "conversations"),
	}
	return append(roots, extra...)
}

func (a *antigravityAdapter) Available(roots []string) bool {
	return len(a.resolveDBs(roots)) > 0 || anyDirExists(roots)
}

// resolveDBs discovers every conversation *.db under the roots, newest first. A root may
// be a conversations directory, its parent app-data directory, or a single .db file.
// conversation_summaries.db is excluded because it is the summary index, not a session.
func (a *antigravityAdapter) resolveDBs(roots []string) []antigravityFile {
	var out []antigravityFile
	seen := map[string]struct{}{}
	add := func(p string) {
		p = filepath.Clean(p)
		if filepath.Base(p) == "conversation_summaries.db" || !strings.HasSuffix(p, ".db") {
			return
		}
		if _, dup := seen[p]; dup {
			return
		}
		inode, mtime, size, err := antigravityFileSig(p)
		if err != nil {
			return
		}
		seen[p] = struct{}{}
		out = append(out, antigravityFile{
			Path:  p,
			Inode: inode,
			Mtime: mtime,
			Size:  size,
		})
	}

	for _, root := range roots {
		fi, err := os.Stat(root)
		if err != nil {
			continue
		}
		if fi.Mode().IsRegular() {
			add(root)
			continue
		}
		if matches, err := filepath.Glob(filepath.Join(root, "*.db")); err == nil {
			for _, m := range matches {
				add(m)
			}
		}
		sub := filepath.Join(root, "conversations")
		if dirExists(sub) {
			if matches, err := filepath.Glob(filepath.Join(sub, "*.db")); err == nil {
				for _, m := range matches {
					add(m)
				}
			}
		}
	}

	sort.Slice(out, func(i, j int) bool {
		if out[i].Mtime != out[j].Mtime {
			return out[i].Mtime > out[j].Mtime
		}
		return out[i].Path < out[j].Path
	})
	return out
}

// antigravityFileSig returns a WAL-aware file signature. Antigravity opens conversation
// databases in WAL mode, so live turns land in <id>.db-wal before checkpointing into
// <id>.db. Only a non-empty -wal contributes to the signature: opening a cold WAL DB
// read-only can leave a 0-byte -wal file behind, and ignoring empty -wal files prevents
// that side effect from triggering a spurious rescan on the next tick.
func antigravityFileSig(dbPath string) (inode, mtime, size int64, err error) {
	inode, mtime, size, err = FileSignature(dbPath)
	if err != nil {
		return 0, 0, 0, err
	}
	if walInfo, werr := os.Stat(dbPath + "-wal"); werr == nil && walInfo.Size() > 0 {
		if wm := walInfo.ModTime().UnixMilli(); wm > mtime {
			mtime = wm
		}
		size += walInfo.Size()
	}
	return inode, mtime, size, nil
}

// loadSummaries reads workspace and subagent hierarchy metadata from any sibling
// conversation_summaries.db next to the configured roots. A missing or locked index is
// not an error: every conversation DB carries its own usage and most carry workspace URIs.
func (a *antigravityAdapter) loadSummaries(roots []string) map[string]antigravitySummary {
	out := map[string]antigravitySummary{}
	seen := map[string]struct{}{}
	for _, root := range roots {
		candidates := []string{
			filepath.Join(root, "conversation_summaries.db"),
			filepath.Join(filepath.Dir(root), "conversation_summaries.db"),
		}
		// If root is a direct .db file inside conversations/, the summary DB lives two
		// levels up.
		if strings.HasSuffix(root, ".db") {
			candidates = append(candidates, filepath.Join(filepath.Dir(filepath.Dir(root)), "conversation_summaries.db"))
		}
		for _, path := range candidates {
			path = filepath.Clean(path)
			if _, dup := seen[path]; dup || !fileExists(path) {
				continue
			}
			seen[path] = struct{}{}
			loadAntigravitySummaryDB(path, out)
		}
	}
	return out
}

func loadAntigravitySummaryDB(path string, out map[string]antigravitySummary) {
	db, err := OpenReadOnly(XDBSpec{Path: path})
	if err != nil {
		return
	}
	defer db.Close()
	if !TableExists(db, "conversation_summaries") {
		return
	}
	rows, err := db.Query(`
		SELECT conversation_id, COALESCE(workspace_uris,''), COALESCE(agent_name,''),
		       COALESCE(parent_conversation_id,''), COALESCE(nesting_depth,0)
		FROM conversation_summaries`)
	if err != nil {
		return
	}
	defer rows.Close()
	for rows.Next() {
		var id, workspaceURIs, agentName, parentID string
		var depth int64
		if err := rows.Scan(&id, &workspaceURIs, &agentName, &parentID, &depth); err != nil {
			return
		}
		if id == "" {
			continue
		}
		project := antigravityFirstWorkspace(workspaceURIs)
		cur := out[id]
		if cur.Project == "" && project != "" {
			cur.Project = project
		}
		if cur.AgentName == "" && agentName != "" {
			cur.AgentName = agentName
		}
		if cur.ParentSessionID == "" && parentID != "" {
			cur.ParentSessionID = parentID
		}
		if depth > cur.NestingDepth {
			cur.NestingDepth = depth
		}
		out[id] = cur
	}
}

func (a *antigravityAdapter) Scan(ctx context.Context, in ScanInput) error {
	snk := newSink(a.ID(), in.Emit, in.EmitProgress)
	files := a.resolveDBs(in.Roots)

	var summaries map[string]antigravitySummary
	summariesLoaded := false

	for _, f := range files {
		if err := ctx.Err(); err != nil {
			return err
		}
		snk.noteWalked()

		key := sqlKey(a.ID(), f.Path)
		st, seen := in.States[key]
		if !in.Full && seen && st.Unchanged(f.Inode, f.Mtime, f.Size) {
			continue
		}

		// Load summary indexes lazily so an idle tick where every conversation DB is
		// unchanged opens zero SQLite files.
		if !summariesLoaded {
			summaries = a.loadSummaries(in.Roots)
			summariesLoaded = true
		}

		replaced := !in.Full && seen && st.Inode != 0 && f.Inode != 0 && st.Inode != f.Inode
		watermark := st.Watermark
		if in.Full || !seen || replaced {
			watermark = 0
		}

		if err := a.scanConversationDB(ctx, snk, f, key, watermark, replaced, summaries); err != nil {
			return err
		}
		if snk.shouldFlush() {
			if err := snk.flush(); err != nil {
				return err
			}
		}
	}
	return snk.finish()
}

func (a *antigravityAdapter) scanConversationDB(
	ctx context.Context,
	snk *sink,
	f antigravityFile,
	stateKey string,
	watermark int64,
	replaced bool,
	summaries map[string]antigravitySummary,
) error {
	db, err := OpenReadOnly(XDBSpec{Path: f.Path})
	if err != nil {
		return nil // locked or unreadable: keep prior cursor and retry next sync
	}
	defer db.Close()

	if !TableExists(db, "gen_metadata") {
		snk.addState(ScanStateUpdate{
			Key:       stateKey,
			Kind:      "sqlite",
			Mtime:     f.Mtime,
			Size:      f.Size,
			Inode:     f.Inode,
			Watermark: watermark,
		})
		return nil
	}

	rows, err := db.QueryContext(ctx, `SELECT idx, data FROM gen_metadata WHERE idx >= ? ORDER BY idx`, watermark)
	if err != nil {
		if IsBusy(err) {
			return nil
		}
		return err
	}
	defer rows.Close()

	var gens []antigravityGen
	maxIdx := int64(-1)
	stepNeed := map[int64]struct{}{}

	for rows.Next() {
		if err := ctx.Err(); err != nil {
			return err
		}
		var idx int64
		var blob []byte
		if err := rows.Scan(&idx, &blob); err != nil {
			return err
		}
		if idx > maxIdx {
			maxIdx = idx
		}
		g := parseAntigravityGen(idx, blob)
		gens = append(gens, g)
		for _, si := range g.StepIdxs {
			stepNeed[si] = struct{}{}
		}
	}
	if err := rows.Err(); err != nil {
		if IsBusy(err) {
			return nil
		}
		return err
	}

	nextWatermark := watermark
	if maxIdx >= 0 && maxIdx+1 > nextWatermark {
		nextWatermark = maxIdx + 1
	}

	if len(gens) == 0 {
		// Nothing new beyond watermark (e.g. a WAL checkpoint changed file size/mtime).
		// Record the refreshed signature so subsequent ticks skip the file.
		snk.addState(ScanStateUpdate{
			Key:       stateKey,
			Kind:      "sqlite",
			Mtime:     f.Mtime,
			Size:      f.Size,
			Inode:     f.Inode,
			Watermark: nextWatermark,
		})
		return nil
	}

	stepMap, err := loadAntigravitySteps(ctx, db, stepNeed)
	if err != nil {
		if IsBusy(err) {
			return nil
		}
		return err
	}

	metaCascadeID := loadAntigravityCascadeID(ctx, db)
	tmb := loadAntigravityTrajectoryMeta(ctx, db)

	var genCascadeID, genRootCascadeID string
	for _, g := range gens {
		if genCascadeID == "" && g.CascadeID != "" {
			genCascadeID = g.CascadeID
		}
		if genRootCascadeID == "" && g.RootCascadeID != "" {
			genRootCascadeID = g.RootCascadeID
		}
	}

	fileStem := FileName(f.Path)
	sessionID := NonEmpty(metaCascadeID, tmb.CascadeID, genCascadeID, fileStem)

	sum := summaries[sessionID]
	if sum == (antigravitySummary{}) && fileStem != sessionID {
		sum = summaries[fileStem]
	}

	project := NonEmpty(tmb.Project, sum.Project)
	parentSessionID := sum.ParentSessionID
	agentName := sum.AgentName
	agentType := "main"
	if sum.NestingDepth > 0 || parentSessionID != "" {
		agentType = "subagent"
	} else if genRootCascadeID != "" && genRootCascadeID != sessionID {
		agentType = "subagent"
		parentSessionID = genRootCascadeID
	}

	if replaced {
		snk.addDelete(f.Path)
	}

	var minTS, maxTS int64
	var sessionModel string

	for _, g := range gens {
		input := ClampTokens(g.Input)
		output := ClampTokens(g.Output)
		cacheRead := ClampTokens(g.CacheRead)
		cacheWrite := ClampTokens(g.CacheWrite)
		reasoning := ClampTokens(g.Reasoning)
		total := Total(input, output, cacheRead, cacheWrite)
		if total == 0 {
			// API error turns (e.g. RESOURCE_EXHAUSTED 429) record a gen_metadata entry
			// with zero tokens. Skip them like every other harness skips zero-usage turns.
			continue
		}

		var ts int64
		if len(g.StepIdxs) > 0 {
			if st, ok := stepMap[g.StepIdxs[0]]; ok && st.CreatedMs > 0 {
				ts = st.CreatedMs
			}
		}
		if ts == 0 {
			ts = tmb.CreatedMs
		}
		if ts == 0 {
			ts = f.Mtime
		}
		if ts == 0 {
			continue
		}

		model := NonEmpty(g.Model, g.ModelEnum, "antigravity")
		provider := antigravityProvider(model, g.UsedNonGemini)
		outcome := antigravityOutcome(g, stepMap)

		var ttftMs, latencyMs *int64
		if g.TTFTMs > 0 {
			v := g.TTFTMs
			ttftMs = &v
		}
		if lat := g.TTFTMs + g.GenMs; lat > 0 {
			v := lat
			latencyMs = &v
		}

		eventKey := "antigravity|" + sessionID + "|" + g.RequestID
		if g.RequestID == "" {
			eventKey = "antigravity|" + sessionID + "|idx:" + strconv.FormatInt(g.Idx, 10)
		}

		if minTS == 0 || ts < minTS {
			minTS = ts
		}
		if ts > maxTS {
			maxTS = ts
		}
		if sessionModel == "" {
			sessionModel = model
		}

		snk.addEvent(Event{
			EventKey:        eventKey,
			SourceFile:      f.Path,
			SessionID:       sessionID,
			ParentSessionID: parentSessionID,
			Project:         project,
			Model:           model,
			Provider:        provider,
			AgentType:       agentType,
			AgentName:       agentName,
			Outcome:         outcome,
			TS:              ts,
			Input:           input,
			Output:          output,
			CacheRead:       cacheRead,
			CacheWrite:      cacheWrite,
			Reasoning:       reasoning,
			Total:           total,
			LatencyMs:       latencyMs,
			TTFTMs:          ttftMs,
		})
	}

	snk.addSession(SessionInfo{
		SessionID:       sessionID,
		ParentSessionID: parentSessionID,
		Project:         project,
		Model:           sessionModel,
		AgentType:       agentType,
		AgentName:       agentName,
		SourceFile:      f.Path,
		StartedAt:       minTS,
		UpdatedAt:       maxTS,
	})
	snk.noteChanged()
	snk.addState(ScanStateUpdate{
		Key:       stateKey,
		Kind:      "sqlite",
		Mtime:     f.Mtime,
		Size:      f.Size,
		Inode:     f.Inode,
		Watermark: nextWatermark,
	})
	return nil
}

func loadAntigravitySteps(ctx context.Context, db *sql.DB, need map[int64]struct{}) (map[int64]antigravityStep, error) {
	out := make(map[int64]antigravityStep, len(need))
	if len(need) == 0 || !TableExists(db, "steps") {
		return out, nil
	}
	idxs := make([]int64, 0, len(need))
	for idx := range need {
		idxs = append(idxs, idx)
	}
	sort.Slice(idxs, func(i, j int) bool { return idxs[i] < idxs[j] })

	for start := 0; start < len(idxs); start += agyStepQueryChunk {
		end := start + agyStepQueryChunk
		if end > len(idxs) {
			end = len(idxs)
		}
		chunk := idxs[start:end]
		placeholders := strings.Repeat("?,", len(chunk))
		placeholders = placeholders[:len(placeholders)-1]
		args := make([]any, len(chunk))
		for i, v := range chunk {
			args[i] = v
		}

		rows, err := db.QueryContext(ctx,
			`SELECT idx, step_type, status, metadata FROM steps WHERE idx IN (`+placeholders+`)`,
			args...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var idx, stepType, status int64
			var meta []byte
			if err := rows.Scan(&idx, &stepType, &status, &meta); err != nil {
				rows.Close()
				return nil, err
			}
			out[idx] = antigravityStep{
				StepType:  stepType,
				Status:    status,
				CreatedMs: parseAntigravityStepCreatedMs(meta),
			}
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return nil, err
		}
		rows.Close()
	}
	return out, nil
}

func loadAntigravityCascadeID(ctx context.Context, db *sql.DB) string {
	if !TableExists(db, "trajectory_meta") {
		return ""
	}
	var id string
	if err := db.QueryRowContext(ctx, `SELECT COALESCE(cascade_id,'') FROM trajectory_meta LIMIT 1`).Scan(&id); err != nil {
		return ""
	}
	return strings.TrimSpace(id)
}

func loadAntigravityTrajectoryMeta(ctx context.Context, db *sql.DB) antigravityTrajectoryMeta {
	if !TableExists(db, "trajectory_metadata_blob") {
		return antigravityTrajectoryMeta{}
	}
	var blob []byte
	if err := db.QueryRowContext(ctx, `SELECT data FROM trajectory_metadata_blob LIMIT 1`).Scan(&blob); err != nil || len(blob) == 0 {
		return antigravityTrajectoryMeta{}
	}
	return parseAntigravityTrajectoryMeta(blob)
}

// antigravityOutcome maps the generation attempt and its associated step sequence into
// the dashboard's normalized outcome set.
func antigravityOutcome(g antigravityGen, steps map[int64]antigravityStep) string {
	if g.HasError {
		return "error"
	}
	if len(g.StepIdxs) > 1 {
		for _, si := range g.StepIdxs[1:] {
			if st, ok := steps[si]; ok && st.StepType == agyStepErrorMessage {
				return "error"
			}
		}
		return "tool_use"
	}
	if len(g.StepIdxs) == 1 {
		if st, ok := steps[g.StepIdxs[0]]; ok {
			if st.StepType == agyStepErrorMessage {
				return "error"
			}
			if st.Status == agyStepStatusDone {
				return "ok"
			}
		}
	}
	return "unknown"
}

// antigravityProvider infers the upstream model vendor from the model slug or metadata.
func antigravityProvider(model, usedNonGemini string) string {
	m := strings.ToLower(strings.TrimSpace(model))
	switch {
	case strings.HasPrefix(m, "gemini"), strings.HasPrefix(m, "gemma"):
		return "google"
	case strings.HasPrefix(m, "claude"):
		return "anthropic"
	case strings.HasPrefix(m, "gpt-"), strings.HasPrefix(m, "o1"), strings.HasPrefix(m, "o3"), strings.HasPrefix(m, "o4"):
		return "openai"
	case strings.EqualFold(strings.TrimSpace(usedNonGemini), "false"):
		return "google"
	default:
		return ""
	}
}

func antigravityFirstWorkspace(rawJSON string) string {
	rawJSON = strings.TrimSpace(rawJSON)
	if rawJSON == "" || rawJSON == "[]" {
		return ""
	}
	var uris []string
	if err := json.Unmarshal([]byte(rawJSON), &uris); err != nil {
		return ""
	}
	for _, u := range uris {
		if p := antigravityURIPath(u); p != "" {
			return p
		}
	}
	return ""
}

func antigravityURIPath(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if !strings.HasPrefix(raw, "file://") {
		return raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "file" {
		return strings.TrimPrefix(raw, "file://")
	}
	p := u.Path
	// On Windows a file URI encodes drive letters as /C:/...
	if len(p) >= 3 && p[0] == '/' && p[2] == ':' {
		p = p[1:]
	}
	return p
}

// --- Whitelisted protobuf wire-format readers (zero external dependencies) ---

const (
	protoWireVarint  = 0
	protoWireFixed64 = 1
	protoWireBytes   = 2
	protoWireFixed32 = 5
)

// protoWalk visits every top-level field of a wire-encoded protobuf message. Unknown or
// non-whitelisted fields are skipped without decoding or allocating.
func protoWalk(data []byte, fn func(fieldNum uint64, wireType uint8, varint uint64, bytesVal []byte)) {
	for len(data) > 0 {
		tag, n := binary.Uvarint(data)
		if n <= 0 || tag == 0 {
			return
		}
		data = data[n:]
		fieldNum := tag >> 3
		wireType := uint8(tag & 7)
		if fieldNum == 0 {
			return
		}
		switch wireType {
		case protoWireVarint:
			val, vn := binary.Uvarint(data)
			if vn <= 0 {
				return
			}
			data = data[vn:]
			fn(fieldNum, wireType, val, nil)
		case protoWireFixed64:
			if len(data) < 8 {
				return
			}
			chunk := data[:8]
			data = data[8:]
			fn(fieldNum, wireType, 0, chunk)
		case protoWireBytes:
			ln, lnN := binary.Uvarint(data)
			if lnN <= 0 {
				return
			}
			data = data[lnN:]
			if ln > uint64(len(data)) {
				return
			}
			chunk := data[:ln]
			data = data[ln:]
			fn(fieldNum, wireType, 0, chunk)
		case protoWireFixed32:
			if len(data) < 4 {
				return
			}
			chunk := data[:4]
			data = data[4:]
			fn(fieldNum, wireType, 0, chunk)
		default:
			return
		}
	}
}

func parseAntigravityGen(idx int64, blob []byte) antigravityGen {
	g := antigravityGen{Idx: idx}
	protoWalk(blob, func(fieldNum uint64, wireType uint8, varint uint64, bytesVal []byte) {
		switch fieldNum {
		case 2: // step_idxs (packed repeated varint or unpacked varint)
			if wireType == protoWireBytes {
				b := bytesVal
				for len(b) > 0 {
					v, n := binary.Uvarint(b)
					if n <= 0 {
						break
					}
					b = b[n:]
					g.StepIdxs = append(g.StepIdxs, int64(v))
				}
			} else if wireType == protoWireVarint {
				g.StepIdxs = append(g.StepIdxs, int64(varint))
			}
		case 1: // generation stats submessage
			if wireType == protoWireBytes {
				parseAntigravityGenInner(bytesVal, &g)
			}
		}
	})
	return g
}

func parseAntigravityGenInner(data []byte, g *antigravityGen) {
	protoWalk(data, func(fieldNum uint64, wireType uint8, _ uint64, bytesVal []byte) {
		if wireType != protoWireBytes {
			return
		}
		switch fieldNum {
		case 4: // TokenUsage
			protoWalk(bytesVal, func(ufn uint64, uwt uint8, uv uint64, _ []byte) {
				if uwt != protoWireVarint {
					return
				}
				switch ufn {
				case 2:
					g.Input = int64(uv)
				case 3:
					g.Output = int64(uv)
				case 4:
					g.CacheWrite = int64(uv)
				case 5:
					g.CacheRead = int64(uv)
				case 9:
					g.Reasoning = int64(uv)
				}
			})
		case 11: // TTFT google.protobuf.Duration
			g.TTFTMs = parseProtoTimeMs(bytesVal)
		case 12: // streaming duration after TTFT google.protobuf.Duration
			g.GenMs = parseProtoTimeMs(bytesVal)
		case 17: // attempt info (f3 = error message string when present)
			protoWalk(bytesVal, func(afn uint64, awt uint8, _ uint64, ab []byte) {
				if afn == 3 && awt == protoWireBytes && len(ab) > 0 {
					g.HasError = true
				}
			})
		case 19: // canonical model slug
			g.Model = strings.TrimSpace(string(bytesVal))
		case 20: // metadata map<string, string> entry (f1 = key, f2 = value)
			var k, v string
			protoWalk(bytesVal, func(mfn uint64, mwt uint8, _ uint64, mb []byte) {
				if mwt != protoWireBytes {
					return
				}
				switch mfn {
				case 1:
					k = string(mb)
				case 2:
					v = string(mb)
				}
			})
			switch k {
			case "request_id":
				g.RequestID = strings.TrimSpace(v)
			case "cascade_id":
				g.CascadeID = strings.TrimSpace(v)
			case "root_cascade_id":
				g.RootCascadeID = strings.TrimSpace(v)
			case "model_enum":
				g.ModelEnum = strings.TrimSpace(v)
			case "used_non_gemini_model":
				g.UsedNonGemini = strings.TrimSpace(v)
			}
		}
	})
}

func parseAntigravityStepCreatedMs(meta []byte) int64 {
	var createdMs int64
	protoWalk(meta, func(fieldNum uint64, wireType uint8, _ uint64, bytesVal []byte) {
		if fieldNum == 1 && wireType == protoWireBytes {
			createdMs = parseProtoTimeMs(bytesVal)
		}
	})
	return createdMs
}

func parseAntigravityTrajectoryMeta(blob []byte) antigravityTrajectoryMeta {
	var out antigravityTrajectoryMeta
	var nestedWS string
	protoWalk(blob, func(fieldNum uint64, wireType uint8, _ uint64, bytesVal []byte) {
		if wireType != protoWireBytes {
			return
		}
		switch fieldNum {
		case 1: // workspace message (f1 = primary URI)
			if nestedWS == "" {
				protoWalk(bytesVal, func(sfn uint64, swt uint8, _ uint64, sb []byte) {
					if sfn == 1 && swt == protoWireBytes && nestedWS == "" {
						nestedWS = antigravityURIPath(string(sb))
					}
				})
			}
		case 2: // created_at google.protobuf.Timestamp
			out.CreatedMs = parseProtoTimeMs(bytesVal)
		case 6: // cascade_id
			out.CascadeID = strings.TrimSpace(string(bytesVal))
		case 7: // primary workspace URI
			if p := antigravityURIPath(string(bytesVal)); p != "" {
				out.Project = p
			}
		}
	})
	if out.Project == "" {
		out.Project = nestedWS
	}
	return out
}

// parseProtoTimeMs decodes google.protobuf.Timestamp or google.protobuf.Duration
// (f1 = seconds, f2 = nanos) into non-negative milliseconds.
func parseProtoTimeMs(data []byte) int64 {
	var sec, nanos int64
	protoWalk(data, func(fieldNum uint64, wireType uint8, varint uint64, _ []byte) {
		if wireType != protoWireVarint {
			return
		}
		switch fieldNum {
		case 1:
			sec = int64(varint)
		case 2:
			nanos = int64(varint)
		}
	})
	if sec < 0 || (sec == 0 && nanos <= 0) {
		return 0
	}
	return sec*1000 + nanos/1_000_000
}
