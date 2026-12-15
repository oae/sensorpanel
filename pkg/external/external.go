// Package external holds data pushed to SensorPanel by other programs: live
// values, an event log and alerts. Themes read it through the "external"
// binding provider.
package external

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"sync"
	"time"
)

const (
	// DefaultTTL is how long a source's values and alerts stay valid after its
	// last push when the push does not say otherwise.
	DefaultTTL = 180 * time.Second
	// MaxTTL bounds ttl_seconds.
	MaxTTL = 7 * 24 * time.Hour
	// EventRetention is how long an event is kept, counted from its time.
	EventRetention = 24 * time.Hour
	// MaxEvents is the size of the merged event log.
	MaxEvents = 200
	// MaxProviderEvents and MaxProviderAlerts are how many entries reach the
	// renderer as numbered keys (event1_text, alert1_title and so on).
	MaxProviderEvents = 8
	MaxProviderAlerts = 3

	maxValueKeys   = 256
	maxStringBytes = 1024
	maxPushEvents  = 200
	maxPushAlerts  = 16
	stateVersion   = 1
)

var sourceName = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)

// Event is one entry of the merged event log.
type Event struct {
	ID   string    `json:"id"`
	At   time.Time `json:"at"`
	Text string    `json:"text"`
	// Detail is an optional second line: the subject the Text label is about.
	Detail string `json:"detail,omitempty"`
	Kind   string `json:"kind,omitempty"`
	Source string `json:"source,omitempty"`
}

// Alert is something that needs attention. A source's alerts are replaced by
// each push that carries an "alerts" list.
type Alert struct {
	ID        string    `json:"id"`
	Title     string    `json:"title"`
	Detail    string    `json:"detail,omitempty"`
	Kind      string    `json:"kind,omitempty"`
	Priority  int       `json:"priority,omitempty"`
	Source    string    `json:"source,omitempty"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Push is the body of POST /api/v1/external.
type Push struct {
	Source     string                 `json:"source"`
	TTLSeconds float64                `json:"ttl_seconds,omitempty"`
	Values     map[string]interface{} `json:"values,omitempty"`
	Events     []Event                `json:"events,omitempty"`
	// Alerts is nil when the push has no "alerts" key (the source's alerts are
	// kept) and non-nil, possibly empty, when it has (they are replaced).
	Alerts []Alert `json:"alerts"`
}

// SourceInfo describes one live source in State.
type SourceInfo struct {
	PushedAt   time.Time `json:"pushed_at"`
	ExpiresAt  time.Time `json:"expires_at"`
	TTLSeconds float64   `json:"ttl_seconds"`
	Values     int       `json:"values"`
	Alerts     int       `json:"alerts"`
}

// State is the merged view returned by GET /api/v1/external.
type State struct {
	Values   map[string]interface{} `json:"values"`
	Events   []Event                `json:"events"`
	Alerts   []Alert                `json:"alerts"`
	Sources  map[string]SourceInfo  `json:"sources"`
	Provider map[string]interface{} `json:"provider"`
}

type source struct {
	Values     map[string]interface{} `json:"values,omitempty"`
	Alerts     []Alert                `json:"alerts,omitempty"`
	PushedAt   time.Time              `json:"pushed_at"`
	ExpiresAt  time.Time              `json:"expires_at"`
	TTLSeconds float64                `json:"ttl_seconds"`
}

type persisted struct {
	Version int                `json:"version"`
	Sources map[string]*source `json:"sources"`
	Events  []Event            `json:"events"`
}

// Store merges pushed data from every source. It is safe for concurrent use.
// Maps returned from it are never modified afterwards.
type Store struct {
	mu      sync.Mutex
	path    string
	now     func() time.Time
	sources map[string]*source
	events  []Event

	version       uint64
	provider      map[string]interface{}
	providerAt    time.Time // the clock reading the provider map was built for
	providerUntil time.Time // when it must be rebuilt for the time to move on
	providerStale bool
}

// New returns a store that keeps its state in memory only.
func New() *Store {
	return &Store{now: time.Now, sources: map[string]*source{}, providerStale: true}
}

// Open returns a store backed by the JSON file at path, loading what it holds.
// A missing file is not an error. An unreadable one is reported, and the store
// starts empty and overwrites it on the next change.
func Open(path string) (*Store, error) {
	return OpenWithClock(path, time.Now)
}

// OpenWithClock is Open with a given time source.
func OpenWithClock(path string, now func() time.Time) (*Store, error) {
	store := New()
	store.now = now
	store.path = path
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return store, nil
		}
		return store, err
	}
	var saved persisted
	if err := json.Unmarshal(data, &saved); err != nil {
		return store, fmt.Errorf("parse %s: %w", path, err)
	}
	current := store.now()
	for name, src := range saved.Sources {
		if src == nil || !sourceName.MatchString(name) || !src.ExpiresAt.After(current) {
			continue
		}
		store.sources[name] = src
	}
	store.events = saved.Events
	store.pruneEventsLocked(current)
	return store, nil
}

// SetClock replaces the time source; it exists for tests.
func (s *Store) SetClock(now func() time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.now = now
	s.providerStale = true
}

// Push validates and applies one push.
func (s *Store) Push(push Push) error {
	if !sourceName.MatchString(push.Source) {
		return fmt.Errorf("source must be 1-64 characters of letters, digits, '.', '_' or '-'")
	}
	ttl := DefaultTTL
	if push.TTLSeconds < 0 || math.IsNaN(push.TTLSeconds) || push.TTLSeconds > MaxTTL.Seconds() {
		return fmt.Errorf("ttl_seconds must be between 0 and %d", int(MaxTTL.Seconds()))
	}
	if push.TTLSeconds > 0 {
		ttl = time.Duration(push.TTLSeconds * float64(time.Second))
	}
	values, err := cleanValues(push.Values)
	if err != nil {
		return err
	}
	if len(push.Events) > maxPushEvents {
		return fmt.Errorf("at most %d events per push", maxPushEvents)
	}
	if len(push.Alerts) > maxPushAlerts {
		return fmt.Errorf("at most %d alerts per push", maxPushAlerts)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	events := make([]Event, 0, len(push.Events))
	for i, event := range push.Events {
		if event.ID == "" || len(event.ID) > 128 {
			return fmt.Errorf("events[%d]: id is required (at most 128 characters)", i)
		}
		if len(event.Text) > maxStringBytes || len(event.Detail) > maxStringBytes || len(event.Kind) > 64 {
			return fmt.Errorf("events[%d]: text, detail or kind is too long", i)
		}
		if event.At.IsZero() {
			event.At = now
		}
		event.Source = push.Source
		events = append(events, event)
	}
	alerts := make([]Alert, 0, len(push.Alerts))
	for i, alert := range push.Alerts {
		if alert.ID == "" || len(alert.ID) > 128 {
			return fmt.Errorf("alerts[%d]: id is required (at most 128 characters)", i)
		}
		if alert.Title == "" {
			return fmt.Errorf("alerts[%d]: title is required", i)
		}
		if len(alert.Title) > maxStringBytes || len(alert.Detail) > maxStringBytes || len(alert.Kind) > 64 {
			return fmt.Errorf("alerts[%d]: title, detail or kind is too long", i)
		}
		alert.Source = push.Source
		alert.UpdatedAt = now
		alerts = append(alerts, alert)
	}

	src := s.sources[push.Source]
	if src == nil {
		src = &source{}
		s.sources[push.Source] = src
	}
	src.PushedAt, src.ExpiresAt, src.TTLSeconds = now, now.Add(ttl), ttl.Seconds()
	if push.Values != nil {
		src.Values = values
	}
	if push.Alerts != nil {
		src.Alerts = alerts
	}
	for _, event := range events {
		replaced := false
		for i := range s.events {
			if s.events[i].ID == event.ID {
				s.events[i], replaced = event, true
				break
			}
		}
		if !replaced {
			s.events = append(s.events, event)
		}
	}
	s.pruneEventsLocked(now)
	s.changedLocked()
	s.saveLocked()
	return nil
}

// Clear drops a source's values and alerts and the events it pushed. It
// reports whether the source had anything.
func (s *Store) Clear(name string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	found := false
	if _, ok := s.sources[name]; ok {
		delete(s.sources, name)
		found = true
	}
	kept := s.events[:0]
	for _, event := range s.events {
		if event.Source == name {
			found = true
			continue
		}
		kept = append(kept, event)
	}
	s.events = kept
	if found {
		s.changedLocked()
		s.saveLocked()
	}
	return found
}

// Provider returns the "external" provider map for the renderer and a version
// number that changes whenever the map does, including when data expires or
// an event's date label rolls over. The map must be treated as read-only.
func (s *Store) Provider(now time.Time) (map[string]interface{}, uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refreshLocked(now)
	return s.provider, s.version
}

// State returns the merged view for the API.
func (s *Store) State() State {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	s.refreshLocked(now)
	values, alerts := s.mergedLocked(now)
	state := State{
		Values:   values,
		Events:   append([]Event{}, s.events...),
		Alerts:   alerts,
		Sources:  map[string]SourceInfo{},
		Provider: s.provider,
	}
	for name, src := range s.sources {
		if !src.ExpiresAt.After(now) {
			continue
		}
		state.Sources[name] = SourceInfo{
			PushedAt: src.PushedAt, ExpiresAt: src.ExpiresAt, TTLSeconds: src.TTLSeconds,
			Values: len(src.Values), Alerts: len(src.Alerts),
		}
	}
	return state
}

func (s *Store) changedLocked() {
	s.providerStale = true
}

// refreshLocked rebuilds the provider map when something changed or time
// moved past a point where its content would differ.
func (s *Store) refreshLocked(now time.Time) {
	if !s.providerStale && s.provider != nil && !now.Before(s.providerAt) && now.Before(s.providerUntil) {
		return
	}
	// Expired sources disappear for good so the persisted file stays small.
	for name, src := range s.sources {
		if !src.ExpiresAt.After(now) {
			delete(s.sources, name)
		}
	}
	s.pruneEventsLocked(now)
	values, alerts := s.mergedLocked(now)
	provider := make(map[string]interface{}, len(values)+MaxProviderAlerts*3+MaxProviderEvents*4+2)
	for key, value := range values {
		provider[key] = value
	}
	provider["alert_count"] = float64(len(alerts))
	for i := 0; i < MaxProviderAlerts; i++ {
		prefix := "alert" + strconv.Itoa(i+1) + "_"
		var alert Alert
		if i < len(alerts) {
			alert = alerts[i]
		}
		provider[prefix+"title"] = alert.Title
		provider[prefix+"detail"] = alert.Detail
		provider[prefix+"kind"] = alert.Kind
	}
	provider["event_count"] = float64(len(s.events))
	for i := 0; i < MaxProviderEvents; i++ {
		prefix := "event" + strconv.Itoa(i+1) + "_"
		var event Event
		label := ""
		if i < len(s.events) {
			event = s.events[i]
			label = eventTime(event.At, now)
		}
		provider[prefix+"time"] = label
		provider[prefix+"text"] = event.Text
		provider[prefix+"detail"] = event.Detail
		provider[prefix+"kind"] = event.Kind
	}

	until := now.Add(24 * time.Hour)
	for _, src := range s.sources {
		if src.ExpiresAt.Before(until) {
			until = src.ExpiresAt
		}
	}
	if midnight := nextMidnight(now); midnight.Before(until) {
		until = midnight
	}
	for _, event := range s.events {
		if end := event.At.Add(EventRetention); end.After(now) && end.Before(until) {
			until = end
		}
	}
	s.provider, s.providerAt, s.providerUntil = provider, now, until
	s.providerStale = false
	s.version++
}

// mergedLocked combines the live sources. A key pushed by several sources
// takes the value of the one that pushed last.
func (s *Store) mergedLocked(now time.Time) (map[string]interface{}, []Alert) {
	names := make([]string, 0, len(s.sources))
	for name, src := range s.sources {
		if src.ExpiresAt.After(now) {
			names = append(names, name)
		}
	}
	sort.Slice(names, func(i, j int) bool {
		a, b := s.sources[names[i]], s.sources[names[j]]
		if !a.PushedAt.Equal(b.PushedAt) {
			return a.PushedAt.Before(b.PushedAt)
		}
		return names[i] < names[j]
	})
	values := map[string]interface{}{}
	alerts := []Alert{}
	for _, name := range names {
		src := s.sources[name]
		for key, value := range src.Values {
			values[key] = value
		}
		alerts = append(alerts, src.Alerts...)
	}
	sort.SliceStable(alerts, func(i, j int) bool {
		if alerts[i].Priority != alerts[j].Priority {
			return alerts[i].Priority > alerts[j].Priority
		}
		if !alerts[i].UpdatedAt.Equal(alerts[j].UpdatedAt) {
			return alerts[i].UpdatedAt.After(alerts[j].UpdatedAt)
		}
		return alerts[i].ID < alerts[j].ID
	})
	return values, alerts
}

func (s *Store) pruneEventsLocked(now time.Time) {
	cutoff := now.Add(-EventRetention)
	kept := s.events[:0]
	for _, event := range s.events {
		if event.At.After(cutoff) {
			kept = append(kept, event)
		}
	}
	s.events = kept
	sort.SliceStable(s.events, func(i, j int) bool {
		if !s.events[i].At.Equal(s.events[j].At) {
			return s.events[i].At.After(s.events[j].At)
		}
		return s.events[i].ID < s.events[j].ID
	})
	if len(s.events) > MaxEvents {
		s.events = s.events[:MaxEvents]
	}
}

func (s *Store) saveLocked() {
	if s.path == "" {
		return
	}
	if err := s.writeLocked(); err != nil {
		log.Printf("external data: cannot save %s: %v", s.path, err)
	}
}

func (s *Store) writeLocked() error {
	data, err := json.Marshal(persisted{Version: stateVersion, Sources: s.sources, Events: s.events})
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return err
	}
	temporary := s.path + ".tmp"
	if err := os.WriteFile(temporary, data, 0o600); err != nil {
		return err
	}
	return os.Rename(temporary, s.path)
}

// cleanValues checks a pushed value map. Numbers, strings and booleans are
// accepted; null drops the key.
func cleanValues(values map[string]interface{}) (map[string]interface{}, error) {
	if len(values) > maxValueKeys {
		return nil, fmt.Errorf("at most %d values per push", maxValueKeys)
	}
	cleaned := make(map[string]interface{}, len(values))
	for key, value := range values {
		if key == "" || len(key) > 64 {
			return nil, fmt.Errorf("value keys must be 1-64 characters")
		}
		switch typed := value.(type) {
		case nil:
		case bool:
			cleaned[key] = typed
		case float64:
			if math.IsNaN(typed) || math.IsInf(typed, 0) {
				return nil, fmt.Errorf("value %q is not a finite number", key)
			}
			cleaned[key] = typed
		case json.Number:
			number, err := typed.Float64()
			if err != nil {
				return nil, fmt.Errorf("value %q is not a number", key)
			}
			cleaned[key] = number
		case string:
			if len(typed) > maxStringBytes {
				return nil, fmt.Errorf("value %q is longer than %d bytes", key, maxStringBytes)
			}
			cleaned[key] = typed
		default:
			return nil, fmt.Errorf("value %q must be a number, string or boolean", key)
		}
	}
	return cleaned, nil
}

// eventTime formats an event time as "15:04" in now's zone, or "Mon 15:04"
// when it is from an earlier day.
func eventTime(at, now time.Time) string {
	local := at.In(now.Location())
	year, month, day := now.Date()
	midnight := time.Date(year, month, day, 0, 0, 0, 0, now.Location())
	if local.Before(midnight) {
		return local.Format("Mon 15:04")
	}
	return local.Format("15:04")
}

func nextMidnight(now time.Time) time.Time {
	year, month, day := now.Date()
	return time.Date(year, month, day+1, 0, 0, 0, 0, now.Location())
}
