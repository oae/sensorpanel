package external

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

var zone = time.FixedZone("test", 3*3600)

type clock struct{ now time.Time }

func (c *clock) Now() time.Time          { return c.now }
func (c *clock) Advance(d time.Duration) { c.now = c.now.Add(d) }

func newTestStore(t *testing.T) (*Store, *clock) {
	t.Helper()
	c := &clock{now: time.Date(2026, 12, 15, 20, 30, 0, 0, zone)}
	s := New()
	s.SetClock(c.Now)
	return s, c
}

func decodePush(t *testing.T, body string) Push {
	t.Helper()
	var push Push
	if err := json.Unmarshal([]byte(body), &push); err != nil {
		t.Fatal(err)
	}
	return push
}

const samplePush = `{"source":"feeder","ttl_seconds":180,
 "values":{"office_temp":24.1,"agents_text":"1 agent waiting for input","agents_waiting":1,"claude_5h_pct":62,"flag":true},
 "events":[{"id":"agent-123","at":"2026-12-15T20:11:00+03:00","text":"Agent finished","detail":"Fix the new tab layout","kind":"agent"}],
 "alerts":[{"id":"charge-car","title":"Charge the car","detail":"26% left, 90 km, charger free","kind":"car","priority":10}]}`

func TestPushExposesValuesAlertsAndEvents(t *testing.T) {
	s, c := newTestStore(t)
	if err := s.Push(decodePush(t, samplePush)); err != nil {
		t.Fatal(err)
	}
	provider, _ := s.Provider(c.now)
	want := map[string]interface{}{
		"office_temp": 24.1, "agents_text": "1 agent waiting for input", "agents_waiting": 1.0,
		"claude_5h_pct": 62.0, "flag": true,
		"alert_count": 1.0, "alert1_title": "Charge the car", "alert1_detail": "26% left, 90 km, charger free",
		"alert1_kind": "car", "alert2_title": "", "alert3_kind": "",
		"event_count": 1.0, "event1_time": "20:11", "event1_text": "Agent finished", "event1_detail": "Fix the new tab layout", "event1_kind": "agent",
		"event2_time": "", "event8_text": "", "event8_detail": "",
	}
	for key, value := range want {
		if provider[key] != value {
			t.Errorf("%s = %#v, want %#v", key, provider[key], value)
		}
	}
}

func TestValuesExpireAfterTTLButEventsStay(t *testing.T) {
	s, c := newTestStore(t)
	if err := s.Push(decodePush(t, samplePush)); err != nil {
		t.Fatal(err)
	}
	_, before := s.Provider(c.now)
	c.Advance(179 * time.Second)
	if provider, version := s.Provider(c.now); provider["office_temp"] != 24.1 || version != before {
		t.Fatalf("data expired early or version moved: %v %d", provider["office_temp"], version)
	}
	c.Advance(2 * time.Second)
	provider, version := s.Provider(c.now)
	if _, ok := provider["office_temp"]; ok {
		t.Fatal("value outlived its ttl")
	}
	if provider["alert_count"] != 0.0 || provider["alert1_title"] != "" {
		t.Fatalf("alerts outlived the ttl: %v", provider["alert_count"])
	}
	if provider["event1_text"] != "Agent finished" {
		t.Fatal("events must not expire with the ttl")
	}
	if version == before {
		t.Fatal("expiry did not change the version")
	}
}

func TestDefaultTTLAndRefreshByNewPush(t *testing.T) {
	s, c := newTestStore(t)
	push := Push{Source: "a", Values: map[string]interface{}{"x": 1.0}}
	if err := s.Push(push); err != nil {
		t.Fatal(err)
	}
	c.Advance(170 * time.Second)
	if err := s.Push(push); err != nil {
		t.Fatal(err)
	}
	c.Advance(170 * time.Second) // 340 s after the first push, 170 after the second
	if provider, _ := s.Provider(c.now); provider["x"] != 1.0 {
		t.Fatal("a new push did not extend the lifetime")
	}
	c.Advance(20 * time.Second)
	if provider, _ := s.Provider(c.now); provider["x"] != nil {
		t.Fatal("default ttl of 180 s not applied")
	}
}

func TestValuesOfOneSourceAreReplacedByItsNextPush(t *testing.T) {
	s, c := newTestStore(t)
	_ = s.Push(Push{Source: "a", Values: map[string]interface{}{"x": 1.0, "y": 2.0}})
	_ = s.Push(Push{Source: "a", Values: map[string]interface{}{"x": 3.0}})
	provider, _ := s.Provider(c.now)
	if provider["x"] != 3.0 || provider["y"] != nil {
		t.Fatalf("x=%v y=%v", provider["x"], provider["y"])
	}
	// A push without "values" keeps them.
	_ = s.Push(Push{Source: "a"})
	if provider, _ = s.Provider(c.now); provider["x"] != 3.0 {
		t.Fatal("a push without values dropped them")
	}
}

func TestSourcesMergeAndLatestPushWins(t *testing.T) {
	s, c := newTestStore(t)
	_ = s.Push(Push{Source: "a", Values: map[string]interface{}{"shared": "a", "only_a": 1.0}})
	c.Advance(time.Second)
	_ = s.Push(Push{Source: "b", Values: map[string]interface{}{"shared": "b", "only_b": 2.0}})
	provider, _ := s.Provider(c.now)
	if provider["shared"] != "b" || provider["only_a"] != 1.0 || provider["only_b"] != 2.0 {
		t.Fatalf("merge wrong: %v", provider)
	}
	if !s.Clear("b") {
		t.Fatal("Clear reported nothing")
	}
	if provider, _ = s.Provider(c.now); provider["shared"] != "a" || provider["only_b"] != nil {
		t.Fatalf("clear wrong: %v", provider)
	}
	if s.Clear("b") {
		t.Fatal("clearing twice reported data")
	}
}

func TestAlertsReplaceSortAndLimit(t *testing.T) {
	s, c := newTestStore(t)
	alert := func(id string, priority int) Alert {
		return Alert{ID: id, Title: "T " + id, Priority: priority}
	}
	_ = s.Push(Push{Source: "a", Alerts: []Alert{alert("low", 1), alert("high", 9)}})
	c.Advance(time.Second)
	_ = s.Push(Push{Source: "b", Alerts: []Alert{alert("mid-new", 5), alert("high2", 9), alert("extra", 0)}})
	state := s.State()
	var ids []string
	for _, a := range state.Alerts {
		ids = append(ids, a.ID)
	}
	if got := strings.Join(ids, ","); got != "high2,high,mid-new,low,extra" {
		t.Fatalf("order = %s", got)
	}
	provider, _ := s.Provider(c.now)
	if provider["alert_count"] != 5.0 || provider["alert3_title"] != "T mid-new" {
		t.Fatalf("provider alerts: %v %v", provider["alert_count"], provider["alert3_title"])
	}
	if _, ok := provider["alert4_title"]; ok {
		t.Fatal("more than three alerts exposed")
	}
	// An empty list clears the source's alerts; a push without one keeps them.
	_ = s.Push(Push{Source: "a"})
	if provider, _ = s.Provider(c.now); provider["alert_count"] != 5.0 {
		t.Fatalf("push without alerts changed them: %v", provider["alert_count"])
	}
	_ = s.Push(Push{Source: "a", Alerts: []Alert{}})
	if provider, _ = s.Provider(c.now); provider["alert_count"] != 3.0 {
		t.Fatalf("empty list did not clear: %v", provider["alert_count"])
	}
}

func TestEventsDedupeSortRetentionAndLimit(t *testing.T) {
	s, c := newTestStore(t)
	at := func(minutesAgo int) time.Time { return c.now.Add(-time.Duration(minutesAgo) * time.Minute) }
	_ = s.Push(Push{Source: "a", Events: []Event{
		{ID: "one", At: at(30), Text: "first"}, {ID: "two", At: at(10), Text: "second"},
		{ID: "old", At: at(25 * 60), Text: "stale"},
	}})
	_ = s.Push(Push{Source: "b", Events: []Event{{ID: "one", At: at(30), Text: "first again"}, {ID: "three", At: at(1), Text: "third"}}})
	events := s.State().Events
	var ids []string
	for _, event := range events {
		ids = append(ids, event.ID)
	}
	if got := strings.Join(ids, ","); got != "three,two,one" {
		t.Fatalf("events = %s", got)
	}
	if events[2].Text != "first again" {
		t.Fatalf("duplicate id was not merged: %q", events[2].Text)
	}

	// Cap at 200, newest kept.
	many := make([]Event, 0, 200)
	for i := 0; i < 200; i++ {
		many = append(many, Event{ID: "m" + string(rune('a'+i%26)) + string(rune('a'+i/26)), At: at(100 + i), Text: "m"})
	}
	_ = s.Push(Push{Source: "a", Events: many})
	if got := len(s.State().Events); got != MaxEvents {
		t.Fatalf("kept %d events", got)
	}
	if s.State().Events[0].ID != "three" {
		t.Fatal("newest event was dropped by the cap")
	}

	// Events leave after 24 hours.
	c.Advance(24*time.Hour + time.Minute)
	if provider, _ := s.Provider(c.now); provider["event_count"] != 0.0 {
		t.Fatalf("events kept past 24 h: %v", provider["event_count"])
	}
}

func TestEventTimeLabels(t *testing.T) {
	s, c := newTestStore(t) // Tue 2026-12-15 20:30 +03
	_ = s.Push(Push{Source: "a", Events: []Event{
		{ID: "today", At: time.Date(2026, 12, 15, 0, 5, 0, 0, zone), Text: "t"},
		{ID: "yesterday", At: time.Date(2026, 12, 14, 23, 55, 0, 0, zone), Text: "y"},
		{ID: "utc", At: time.Date(2026, 12, 15, 17, 0, 0, 0, time.UTC), Text: "u"}, // 20:00 local
	}})
	provider, _ := s.Provider(c.now)
	if provider["event1_time"] != "20:00" || provider["event2_time"] != "00:05" || provider["event3_time"] != "Mon 23:55" {
		t.Fatalf("labels: %v %v %v", provider["event1_time"], provider["event2_time"], provider["event3_time"])
	}
	// After midnight the same events read as older.
	c.now = time.Date(2026, 12, 16, 0, 1, 0, 0, zone)
	provider, version := s.Provider(c.now)
	if provider["event2_time"] != "Tue 00:05" {
		t.Fatalf("labels did not roll over at midnight: %v", provider["event2_time"])
	}
	if _, again := s.Provider(c.now); again != version {
		t.Fatal("version changed without a change")
	}
}

func TestPushValidation(t *testing.T) {
	s, _ := newTestStore(t)
	bad := map[string]Push{
		"no source":    {},
		"bad source":   {Source: "a b"},
		"negative ttl": {Source: "a", TTLSeconds: -1},
		"huge ttl":     {Source: "a", TTLSeconds: 1e9},
		"nested value": {Source: "a", Values: map[string]interface{}{"x": map[string]interface{}{}}},
		"list value":   {Source: "a", Values: map[string]interface{}{"x": []interface{}{1.0}}},
		"event no id":  {Source: "a", Events: []Event{{Text: "x"}}},
		"alert no id":  {Source: "a", Alerts: []Alert{{Title: "x"}}},
		"alert no tit": {Source: "a", Alerts: []Alert{{ID: "x"}}},
	}
	for name, push := range bad {
		if err := s.Push(push); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if len(s.State().Sources) != 0 {
		t.Fatal("rejected pushes left data behind")
	}
	if err := s.Push(Push{Source: "a", Values: map[string]interface{}{"gone": nil, "kept": 1.0}}); err != nil {
		t.Fatal(err)
	}
	if values := s.State().Values; len(values) != 1 || values["kept"] != 1.0 {
		t.Fatalf("null handling: %v", values)
	}
}

func TestStatePersistsAcrossRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state", "external.json")
	start := time.Date(2026, 12, 15, 20, 30, 0, 0, zone)
	first, err := OpenWithClock(path, func() time.Time { return start })
	if err != nil {
		t.Fatal(err)
	}
	if err := first.Push(decodePush(t, samplePush)); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(path); err != nil || (runtime.GOOS != "windows" && info.Mode().Perm() != 0o600) {
		t.Fatalf("state file: %v %v", err, info) // Windows has no Unix permission bits
	}

	second, err := OpenWithClock(path, func() time.Time { return start.Add(60 * time.Second) })
	if err != nil {
		t.Fatal(err)
	}
	provider, _ := second.Provider(start.Add(60 * time.Second))
	if provider["office_temp"] != 24.1 || provider["event1_text"] != "Agent finished" || provider["alert1_title"] != "Charge the car" {
		t.Fatalf("restart lost data: %v", provider)
	}
	// Past the ttl only the events survive a restart.
	later := start.Add(10 * time.Minute)
	third, err := OpenWithClock(path, func() time.Time { return later })
	if err != nil {
		t.Fatal(err)
	}
	provider, _ = third.Provider(later)
	if provider["office_temp"] != nil || provider["event1_text"] != "Agent finished" {
		t.Fatalf("after ttl: %v", provider)
	}
}

func TestOpenReportsCorruptFileAndStartsEmpty(t *testing.T) {
	path := filepath.Join(t.TempDir(), "external.json")
	if err := os.WriteFile(path, []byte("{nope"), 0o600); err != nil {
		t.Fatal(err)
	}
	store, err := Open(path)
	if err == nil {
		t.Fatal("expected an error for a corrupt file")
	}
	if store == nil || len(store.State().Sources) != 0 {
		t.Fatal("corrupt file did not give an empty store")
	}
	if err := store.Push(Push{Source: "a", Values: map[string]interface{}{"x": 1.0}}); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(path); err != nil {
		t.Fatalf("file not repaired by the next change: %v", err)
	}
}

func TestEventDetailIsLimited(t *testing.T) {
	s, _ := newTestStore(t)
	ok := Push{Source: "a", Events: []Event{{ID: "e", Text: "Game started", Detail: strings.Repeat("x", 1024)}}}
	if err := s.Push(ok); err != nil {
		t.Fatalf("1024-byte detail rejected: %v", err)
	}
	bad := Push{Source: "a", Events: []Event{{ID: "f", Text: "Game started", Detail: strings.Repeat("x", 1025)}}}
	if err := s.Push(bad); err == nil {
		t.Fatal("1025-byte detail accepted")
	}
}
