package nativerender

import (
	"math"
	"math/rand"
	"testing"
	"time"
)

// playerSim drives a player one loop frame at a time.
type playerSim struct {
	t      *testing.T
	p      *ClipPlayer
	frame  int64 // loop frames since clipEpoch
	base   time.Time
	values map[string]interface{}
	active bool
}

func newPlayerSim(t *testing.T, triggers *Clips, seed int64) *playerSim {
	t.Helper()
	theme := clipTheme()
	theme.Clips = triggers
	if err := theme.Validate(); err != nil {
		t.Fatal(err)
	}
	r := New(theme, clipWidth, clipHeight)
	r.backgroundPaths = make([]string, clipLoop)
	r.clips = &clipSet{clips: map[string]*loadedClip{}}
	manifest := testManifest()
	for i := range manifest.Clips {
		r.clips.clips[manifest.Clips[i].ID] = &loadedClip{ManifestClip: &manifest.Clips[i]}
	}
	return &playerSim{t: t, p: r.NewClipPlayer(rand.New(rand.NewSource(seed))), base: clipEpoch, active: true,
		values: map[string]interface{}{"react_seq": 1.0, "react": "wave"}}
}

func (s *playerSim) now() time.Time {
	return s.base.Add(time.Duration(s.frame)*time.Second/24 + time.Millisecond)
}

// step shows one frame and returns its clip ("" for none) and clip frame.
func (s *playerSim) step() (string, int) {
	s.t.Helper()
	clip, ok := s.p.Next(s.now(), map[string]interface{}{"external": s.values}, s.active)
	position := s.p.position(s.now()) % clipLoop
	s.frame++
	if !ok {
		return "", 0
	}
	if int64(clip.Start+clip.Frame)%clipLoop != position {
		s.t.Fatalf("%+v over loop frame %d", clip, position)
	}
	return clip.Clip, clip.Frame
}

// run shows frames and requires each to carry the named clip ("" for none).
func (s *playerSim) run(frames int, want string) {
	s.t.Helper()
	for i := 0; i < frames; i++ {
		at := s.frame
		if got, _ := s.step(); got != want {
			s.t.Fatalf("loop frame %d: playing %q, want %q", at, got, want)
		}
	}
}

func reactionsOnly() *Clips {
	c := clipTriggers()
	c.Idle, c.Wake = nil, nil
	return c
}

func (s *playerSim) react(clip string) {
	s.values["react"] = clip
	s.values["react_seq"] = s.values["react_seq"].(float64) + 1
}

func TestReactionPlaysAtItsNextStart(t *testing.T) {
	s := newPlayerSim(t, reactionsOnly(), 1)
	s.run(3, "") // the sequence number found at the start is old news
	s.react("wave")
	s.run(9, "") // until loop frame 12
	if clip, frame := s.step(); clip != "wave" || frame != 0 {
		t.Fatalf("got %q frame %d", clip, frame)
	}
	s.run(7, "wave")
	s.run(40, "") // once only
	s.react("nonsense")
	s.run(40, "")
	s.react("talk") // a track is not a reaction
	s.run(40, "")
	// The same name with a new number plays again; the same number does not.
	s.react("wave")
	seen := 0
	for i := 0; i < 48; i++ {
		if clip, _ := s.step(); clip == "wave" {
			seen++
		}
	}
	if seen != 8 {
		t.Fatalf("wave played %d frames, want 8", seen)
	}
}

func TestReactionSequenceSurvivesAQuietSource(t *testing.T) {
	s := newPlayerSim(t, reactionsOnly(), 1)
	s.run(2, "")
	values := s.values
	s.values = map[string]interface{}{} // the source expired
	s.run(30, "")
	s.values = values // and came back with nothing new
	s.run(48, "")
}

func TestNewestReactionWinsWithinOneStartInterval(t *testing.T) {
	s := newPlayerSim(t, reactionsOnly(), 1)
	s.run(1, "")
	s.react("vibe")
	s.run(5, "")
	s.react("vibe")
	s.run(6, "")
	s.run(2, "vibe") // loop frames 12, 13 of a clip that would last until 28
	s.react("wave")
	s.run(10, "vibe")
	s.run(8, "wave") // from loop frame 0, the next start
	s.run(30, "")    // vibe does not come back
}

func TestTrackIsEnteredAndLeftAtAnyFrame(t *testing.T) {
	s := newPlayerSim(t, clipTriggers(), 1)
	s.p.pools = nil
	s.run(5, "")
	s.values["talking"] = true
	if clip, frame := s.step(); clip != "talk" || frame != 5 {
		t.Fatalf("got %q frame %d, want talk frame 5", clip, frame)
	}
	s.run(4, "talk")
	s.react("wave") // plays over the track, which then goes on
	s.run(2, "talk")
	s.run(8, "wave")
	s.run(24, "talk")
	s.values["talking"] = false
	s.run(24, "")
}

func TestReactionReplacesAWaitingGesture(t *testing.T) {
	triggers := clipTriggers()
	triggers.Idle = []IdleClips{{IntervalSeconds: []float64{0.01, 0.02}, Clips: []IdleClip{{Clip: "odd"}}}}
	s := newPlayerSim(t, triggers, 1)
	s.run(3, "") // odd waits for loop frame 0 (24)
	if s.p.waiting.clip == nil || !s.p.waiting.idle {
		t.Fatal("no gesture is waiting")
	}
	s.react("wave")
	s.run(9, "")
	s.run(8, "wave")
	s.run(28, "") // odd was dropped; the pool picks it again later
	s.run(5, "odd")

	// A track drops it as well.
	s.run(3, "")
	s.values["talking"] = true
	s.run(40, "talk")
}

func TestIdleGesturesOnlyInActiveModeAndNeverTogether(t *testing.T) {
	s := newPlayerSim(t, clipTriggers(), 5)
	last, frame := "", -1
	counts := map[string]int{}
	for i := 0; i < 24*600; i++ {
		clip, at := s.step()
		if clip != "" && at == 0 {
			counts[clip]++
			if last != "" && frame != s.p.clips[last].Frames-1 {
				t.Fatalf("%s cut %s off at frame %d", clip, last, frame)
			}
		}
		last, frame = clip, at
	}
	if counts["blink"] < 3*(counts["odd"]+counts["vibe"]) || counts["odd"] == 0 || counts["vibe"] == 0 {
		t.Fatalf("over ten minutes: %v", counts)
	}
	s.active = false
	s.run(24*60, "")
}

func TestIdleIntervals(t *testing.T) {
	triggers := clipTriggers()
	triggers.Idle = []IdleClips{{IntervalSeconds: []float64{8, 25}, Clips: []IdleClip{{Clip: "blink"}}}}
	s := newPlayerSim(t, triggers, 2)
	end, least, most := int64(0), math.Inf(1), 0.0
	for i := 0; i < 24*3600; i++ {
		clip, frame := s.step()
		if clip == "" {
			continue
		}
		if frame == 0 {
			gap := float64(s.frame-1-end) / 24
			least, most = min(least, gap), max(most, gap)
		}
		end = s.frame
	}
	// Up to one start interval (6 frames) is added by waiting for the start.
	if least < 7.9 || least > 9 || most > 25.4 || most < 24 {
		t.Fatalf("gaps between gestures are %.2f to %.2f s, want 8 to 25", least, most)
	}
}

func TestIdleWeights(t *testing.T) {
	triggers := clipTriggers()
	triggers.Idle = []IdleClips{{IntervalSeconds: []float64{0.01, 0.02}, Clips: []IdleClip{
		{Clip: "blink", Weight: 3}, {Clip: "wave"}, {Clip: "missing", Weight: 50},
	}}}
	s := newPlayerSim(t, triggers, 9)
	counts := map[string]float64{}
	for i := 0; i < 24*3600; i++ {
		if clip, frame := s.step(); clip != "" && frame == 0 {
			counts[clip]++
		}
	}
	if ratio := counts["blink"] / counts["wave"]; ratio < 2.7 || ratio > 3.3 {
		t.Fatalf("blink to wave is %.2f (%v), want 3", ratio, counts)
	}
}

func TestIdleHours(t *testing.T) {
	triggers := clipTriggers()
	triggers.Idle = []IdleClips{{IntervalSeconds: []float64{1, 2}, Clips: []IdleClip{{Clip: "odd", Hours: "22:00-06:00"}}}}
	for hour, want := range map[int]bool{12: false, 21: false, 22: true, 23: true, 0: true, 5: true, 6: false} {
		s := newPlayerSim(t, triggers, 3)
		s.base = time.Date(2026, 3, 4, hour, 30, 0, 0, time.UTC)
		played := false
		for i := 0; i < 24*60; i++ {
			if clip, _ := s.step(); clip == "odd" {
				played = true
			}
		}
		if played != want {
			t.Errorf("at %02d:30 the gesture played: %t, want %t", hour, played, want)
		}
	}
	for hours, minute := range map[string]int{"09:00-17:30": 17*60 + 30, "20:00-24:00": 0} {
		from, to, err := parseHours(hours)
		if err != nil {
			t.Fatal(err)
		}
		at := time.Date(2026, 3, 4, 0, minute, 0, 0, time.UTC)
		if inHours(from, to, at) || !inHours(from, to, at.Add(-time.Minute)) {
			t.Errorf("%s: the end is not exclusive", hours)
		}
	}
}

func TestWakeClip(t *testing.T) {
	triggers := clipTriggers()
	triggers.Idle = nil
	triggers.Wake.MinIdleSeconds = 10
	s := newPlayerSim(t, triggers, 1)
	s.run(24, "") // starting is not waking
	s.active = false
	s.run(24*5, "")
	s.active = true
	s.run(24, "") // too short a break
	s.active = false
	s.run(24*11, "")
	s.react("odd") // while the panel slept: dropped, not played late
	s.run(1, "")
	s.active = true
	s.run(11, "")
	s.run(8, "wave")
	s.run(48, "")
}

func TestPlayerSurvivesStallsAndClockChanges(t *testing.T) {
	s := newPlayerSim(t, reactionsOnly(), 1)
	s.run(1, "")
	s.react("wave")
	s.run(2, "")
	s.frame = 14 // the loop stalled past the start: the clip is joined, not delayed
	if clip, frame := s.step(); clip != "wave" || frame != 2 {
		t.Fatalf("got %q frame %d", clip, frame)
	}
	s.react("wave")
	s.run(1, "wave")
	s.frame = 24 * 100 // it stalled past the whole clip
	s.run(5, "")
	s.react("wave")
	s.run(1, "")
	s.base = s.base.Add(-time.Hour) // the clock was set back
	seen := 0
	for i := 0; i < clipLoop+8; i++ {
		if clip, _ := s.step(); clip == "wave" {
			seen++
		}
	}
	if seen != 8 {
		t.Fatalf("after the clock change wave played %d frames, want 8", seen)
	}
	idle := newPlayerSim(t, clipTriggers(), 1)
	idle.step()
	idle.base = idle.base.Add(-time.Hour)
	for i := 0; i < 24*10; i++ {
		if clip, _ := idle.step(); clip != "" {
			return
		}
	}
	t.Fatal("no gestures after the clock was set back")
}
