package pokemon

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/vietlubu/agents-dashboard/internal/config"
	"github.com/vietlubu/agents-dashboard/internal/store"
)

type fixture struct {
	*Companion
	db     *store.DB
	events []string
	clock  time.Time

	pollCount sync.Mutex
}

func openFixture(t *testing.T) *fixture {
	t.Helper()
	t.Setenv("AGENTS_DASHBOARD_HOME", t.TempDir())
	t.Setenv("AGENTS_DASHBOARD_TZ", "Asia/Ho_Chi_Minh")
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(cfg.DBPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	f := &fixture{db: db, clock: time.Date(2026, 8, 1, 5, 0, 0, 0, time.UTC)}
	f.Companion = Open(Deps{DB: db, Cfg: cfg, Dir: filepath.Join(cfg.Home, "pokemon"),
		ImportPath: filepath.Join(cfg.Home, "ptb.json"),
		Emit: func(name string, payload any) {
			if e, ok := payload.(Event); ok {
				name += ":" + e.Kind
			}
			f.events = append(f.events, name)
		}})
	f.roll, f.now = seeded(11), func() time.Time { return f.clock }
	return f
}

func (f *fixture) use(t *testing.T, key string, at time.Time, tokens int64) {
	t.Helper()
	ctx := context.Background()
	loc := f.deps.Cfg.Snapshot().Location
	dirty, _, err := f.db.InsertEvents(ctx, []store.Event{{EventKey: key, Harness: "claude",
		SourceFile: "/a.jsonl", SessionID: "s", Model: "m", AgentType: "main", Outcome: "ok",
		TS: at.UnixMilli(), Input: tokens, Total: tokens}}, loc)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.db.RefreshRollups(ctx, dirty); err != nil {
		t.Fatal(err)
	}
}

func (f *fixture) refreshNow(t *testing.T) {
	t.Helper()
	if err := f.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestRefreshCreditsOnlyNewUsageOnce(t *testing.T) {
	f := openFixture(t)
	f.use(t, "before", f.clock, 900)
	f.use(t, "yesterday", f.clock.AddDate(0, 0, -1), 5000)
	f.refreshNow(t)
	if got := f.save.State.UsedSinceInstall; got != 0 {
		t.Fatalf("usage from before the first refresh was credited: %d", got)
	}
	f.use(t, "after", f.clock, 1234)
	f.refreshNow(t)
	events := len(f.events)
	f.refreshNow(t)
	if st := f.save.State; st.UsedSinceInstall != 1234 || st.EggUsage != 1234 {
		t.Fatalf("credited %d, egg %d; want 1234", st.UsedSinceInstall, st.EggUsage)
	}
	if len(f.events) != events {
		t.Error("a refresh that changed nothing announced a change")
	}

	// Wiping the derived database and scanning again must not credit anything twice.
	if err := f.db.TruncateAll(context.Background()); err != nil {
		t.Fatal(err)
	}
	f.refreshNow(t)
	f.use(t, "before", f.clock, 900)
	f.use(t, "after", f.clock, 1234)
	f.refreshNow(t)
	if got := f.save.State.UsedSinceInstall; got != 1234 {
		t.Fatalf("a rescan changed the total to %d", got)
	}

	// The progress survives a restart, and the next local day keeps counting.
	reopened := Open(f.deps)
	reopened.now = func() time.Time { return f.clock.AddDate(0, 0, 1) }
	f.use(t, "tomorrow", f.clock.AddDate(0, 0, 1), 66)
	if err := reopened.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := reopened.save.State.UsedSinceInstall; got != 1300 {
		t.Fatalf("after a restart the total is %d, want 1300", got)
	}
}

func TestRefreshHatchesAndAnnounces(t *testing.T) {
	f := openFixture(t)
	f.refreshNow(t)
	f.use(t, "a", f.clock, eggHatchTokens+7)
	f.refreshNow(t)
	m := f.save.State.Active
	if m == nil || m.UsedAtStage != 7 {
		t.Fatalf("active = %+v", m)
	}
	if got := strings.Join(f.events, " "); !strings.HasSuffix(got, "pokemon:changed pokemon:moment:hatch") {
		t.Errorf("events = %s", got)
	}
}

func TestDamagedAndUnreadableStateFiles(t *testing.T) {
	f := openFixture(t)
	path := f.statePath()
	if err := os.MkdirAll(f.deps.Dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"version":1,"state":`), 0o600); err != nil {
		t.Fatal(err)
	}
	if c := Open(f.deps); c.loadErr != nil {
		t.Fatal(c.loadErr)
	}
	if _, err := os.Stat(path + ".corrupt"); err != nil {
		t.Errorf("the damaged file was not kept: %v", err)
	}
	// A directory in its place is an error that is not "missing" and not "corrupt".
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	c := Open(f.deps)
	if c.loadErr == nil || c.Refresh(context.Background()) == nil || c.Import(sampleRaw) == nil {
		t.Error("an unreadable state file did not stop the companion")
	}
}

// The same progress as PokeTokenBar's own file (numeric dates) and as an export (ISO dates).
const sampleState = `{"usedSinceInstall":42000000000,"spentTokens":2000000000,"eggUsage":0,"language":"en",
"inventory":{"rareCandy":83,"shinyCharm":1,"mint":-4,"masterBall":7},"collectedFinals":["21:22"],
"candyGrantTier":{"claude.sevenDay":1},"candyWindowEpoch":{"claude.sevenDay":"2026-08-05T00:00:00Z"},"candyFeatureSeeded":true,
"active":{"baseID":21,"pathIDs":[21],"plannedPathIDs":[21,22],"stageIndex":0,"usedAtStage":1000,"rarity":"common","totalForms":2,"isShiny":false,"nature":"bashful"},
"dex":[
 {"id":"A","baseID":172,"finalID":26,"chainOrder":[172,25,26],"rarity":"common","caughtAt":%s,"isShiny":false,"nature":"modest"},
 {"id":"A","baseID":622,"finalID":623,"chainOrder":[622,623],"rarity":"common","caughtAt":%s,"isShiny":true,"nature":"grumpy"},
 {"id":"C","baseID":172,"finalID":26,"chainOrder":[172,26],"rarity":"common","isShiny":false},
 {"id":"D","baseID":700,"finalID":700,"chainOrder":[700],"rarity":"rare","isShiny":false},
 {"id":"E","baseID":1,"finalID":1,"chainOrder":[],"rarity":"rare","isShiny":false},
 {"id":"F","baseID":"one"}]}`

var (
	sampleRaw      = fmt.Sprintf(sampleState, "809279844", "809279844.5")
	sampleEnvelope = `{"format":"poketokenbar.save","schema":2,"appVersion":"1","exportedAt":"2026-09-01T00:00:00Z","sourceDevice":"m","state":` +
		fmt.Sprintf(sampleState, `"2026-08-24T15:57:24Z"`, `"2026-08-24T15:57:24.5Z"`) + `}`
)

func TestImportReadsBothSaveShapes(t *testing.T) {
	var states []string
	for name, content := range map[string]string{"raw": sampleRaw, "envelope": sampleEnvelope} {
		st, skipped, err := decodeSave([]byte(content), scripted(9))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if skipped != 4 || len(st.Dex) != 2 {
			t.Fatalf("%s: kept %d, skipped %d", name, len(st.Dex), skipped)
		}
		first, second := st.Dex[0], st.Dex[1]
		if first.ID != "A" || second.ID == "A" || second.ID == "" {
			t.Errorf("%s: ids %q and %q", name, first.ID, second.ID)
		}
		if got := first.CaughtAt.UTC().Format(time.RFC3339); got != "2026-08-24T15:57:24Z" {
			t.Errorf("%s: caught at %s", name, got)
		}
		if first.Nature != "modest" || second.Nature != "" || !second.IsShiny || first.Profile.Level != 100 {
			t.Errorf("%s: entries %+v / %+v", name, first, second)
		}
		if st.Inventory[itemCandy] != 83 || len(st.Inventory) != 2 {
			t.Errorf("%s: inventory %v", name, st.Inventory)
		}
		st.Dex[1].ID, st.Active.Profile.InstanceID = "", "" // random by design
		st.Dex[1].Profile.InstanceID = ""
		data, _ := json.Marshal(st)
		states = append(states, string(data))
	}
	if states[0] != states[1] {
		t.Errorf("the two shapes differ:\n%s\n%s", states[0], states[1])
	}
}

func TestImportRejectsWhatIsNotASave(t *testing.T) {
	f := openFixture(t)
	f.use(t, "seed", f.clock, 1)
	f.refreshNow(t)
	before, _ := os.ReadFile(f.statePath())
	cases := map[string]struct {
		content string
		want    error
	}{
		"newer schema":   {strings.Replace(sampleEnvelope, `"schema":2`, `"schema":3`, 1), errNewerSave},
		"other json":     {`{"hello":"world"}`, errNotSave},
		"other format":   {`{"format":"other","schema":1,"state":{}}`, errNotSave},
		"empty envelope": {`{"format":"poketokenbar.save","schema":2}`, errNotSave},
		"not json":       {`hello`, errNotSave},
		"too large":      {strings.Repeat(" ", maxImportBytes+1), errSaveTooLarge},
		"no local save":  {"", errNoLocalSave},
	}
	for name, tc := range cases {
		if _, err := f.InspectImport(tc.content); err != tc.want {
			t.Errorf("%s: inspect = %v, want %v", name, err, tc.want)
		}
		if err := f.Import(tc.content); err != tc.want {
			t.Errorf("%s: import = %v, want %v", name, err, tc.want)
		}
	}
	after, _ := os.ReadFile(f.statePath())
	if string(before) != string(after) || len(f.backupNames()) != 0 {
		t.Error("a rejected import touched the progress")
	}
}

func TestImportReplacesAndRestoreBringsBack(t *testing.T) {
	f := openFixture(t)
	f.refreshNow(t)
	f.use(t, "mine", f.clock, 777)
	f.refreshNow(t)
	if err := f.mutate(func(g *game) error {
		g.setGrowthPercent(50)
		g.st().CandyGrantTier["claude.fiveHour"] = 1
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f.deps.ImportPath, []byte(sampleRaw), 0o600); err != nil {
		t.Fatal(err)
	}
	preview, err := f.InspectImport("")
	if want := (ImportPreview{DexCount: 2, Candy: 83, Skipped: 4, LifetimeTokens: 42_000_000_000, Active: "Spearow"}); err != nil || preview != want {
		t.Fatalf("preview = %+v, %v; want %+v", preview, err, want)
	}
	f.events = nil
	if err := f.Import(""); err != nil {
		t.Fatal(err)
	}
	if len(f.events) != 1 || f.events[0] != "pokemon:changed" {
		t.Errorf("an import announced %v", f.events)
	}
	s := f.save
	if len(s.State.Dex) != 2 || s.GrowthPercent != 50 || len(s.Ledger) == 0 {
		t.Fatalf("after import: dex %d, growth %d, ledger %v", len(s.State.Dex), s.GrowthPercent, s.Ledger)
	}
	// 1000 tokens banked at 100% are worth 500 here, where everything costs half.
	if m := s.State.Active; m.UsedAtStage != 500 || m.Profile.Level != 5 {
		t.Errorf("growth banked at another difficulty: %d tokens, level %d", m.UsedAtStage, m.Profile.Level)
	}
	if tiers := s.State.CandyGrantTier; tiers["claude.fiveHour"] != 1 || tiers["claude.sevenDay"] != 1 {
		t.Errorf("rewarded windows were forgotten: %v", tiers)
	}
	f.refreshNow(t)
	if got := f.save.State.UsedSinceInstall; got != 42_000_000_000 {
		t.Errorf("the import was credited with local usage: %d", got)
	}

	backups, err := f.Backups()
	if err != nil || len(backups) != 1 || backups[0].LifetimeTokens != 777 {
		t.Fatalf("backups = %+v, %v", backups, err)
	}
	for _, name := range []string{"../state.json", "../x", "", "20200101-000000.000.json"} {
		if err := f.Restore(name); err != errUnknownBackup {
			t.Errorf("Restore(%q) = %v", name, err)
		}
	}
	// Restoring the oldest of a full set must not delete it.
	for range backupsToKeep - 1 {
		if err := f.Import(""); err != nil {
			t.Fatal(err)
		}
	}
	oldest := backups[0].Name
	if err := f.Restore(oldest); err != nil {
		t.Fatal(err)
	}
	if got := f.save.State; got.UsedSinceInstall != 777 || len(got.Dex) != 0 {
		t.Fatalf("restored %+v", got)
	}
	if names := f.backupNames(); len(names) != backupsToKeep+1 || names[len(names)-1] != oldest {
		t.Errorf("backups after restore = %v", names)
	}
}

func TestRestoreRepricesGrowthFromTheBackupsDifficulty(t *testing.T) {
	f := openFixture(t)
	if err := f.mutate(func(g *game) error { g.st().EggUsage = eggHatchTokens / 2; return nil }); err != nil {
		t.Fatal(err)
	}
	if err := f.Import(sampleRaw); err != nil { // backs the half-done egg up at 100%
		t.Fatal(err)
	}
	if err := f.UpdateSettings(Settings{GrowthPercent: 10, ShopPercent: 100}); err != nil {
		t.Fatal(err)
	}
	if err := f.Restore(f.backupNames()[0]); err != nil {
		t.Fatal(err)
	}
	if st := f.save.State; st.Active != nil || st.EggUsage != 250_000 || f.save.GrowthPercent != 10 {
		t.Fatalf("a half-done egg came back as %d tokens, hatched %v, at %d%%", st.EggUsage, st.Active != nil, f.save.GrowthPercent)
	}
}

func TestImportStopsWithoutABackup(t *testing.T) {
	f := openFixture(t)
	if err := os.MkdirAll(f.deps.Dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f.backupDir(), nil, 0o600); err != nil { // a file where the folder goes
		t.Fatal(err)
	}
	if err := f.Import(sampleRaw); err == nil || len(f.save.State.Dex) != 0 {
		t.Fatalf("imported without a backup: %v", err)
	}
}
