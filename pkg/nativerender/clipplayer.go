package nativerender

import (
	"fmt"
	"log"
	"math/rand"
	"time"
)

// ClipPlayer decides which clip frame, if any, is laid over the background
// loop. Everything is counted in loop frames derived from the clock, as the
// background is, so a skipped or repeated frame never puts a clip out of step
// with the loop.
//
// What it shows, in order: the clip that is playing, the track whose condition
// holds, nothing. A clip begins at the next loop frame it can start at.
// Reactions (and the wake clip) replace whatever else waits or plays at that
// moment; idle gestures are only picked while nothing else goes on.
type ClipPlayer struct {
	position func(time.Time) int64
	fps      float64
	loop     int64
	clips    map[string]*ManifestClip
	rng      *rand.Rand

	pools    []clipPool
	reaction *ReactionClips
	tracks   []TrackClip
	wake     *WakeClip

	playing, waiting clipRun
	sequence         string // the last reaction sequence seen
	sequenceKnown    bool
	idleSince        time.Time // when the panel went idle, zero while active
	started          bool
}

// clipRun is a clip on the time line; the zero value is none.
type clipRun struct {
	clip *ManifestClip
	from int64 // loop position of its first frame
	idle bool  // a random gesture: gives way to everything else
}

type clipPool struct {
	least, most time.Duration
	entries     []poolEntry
	next        time.Time
}

type poolEntry struct {
	clip     *ManifestClip
	weight   float64
	from, to int // minutes of the day
}

// NewClipPlayer returns a player for the loaded clips, or nil when there are
// none. rng makes the random choices; tests pass a seeded one.
func (r *Renderer) NewClipPlayer(rng *rand.Rand) *ClipPlayer {
	if r.clips == nil || len(r.clips.clips) == 0 {
		return nil
	}
	config := r.theme.Clips
	p := &ClipPlayer{
		position: r.loopPosition, fps: r.backgroundFPS, loop: int64(len(r.backgroundPaths)),
		clips: map[string]*ManifestClip{}, rng: rng, reaction: config.Reaction,
	}
	for id, clip := range r.clips.clips {
		p.clips[id] = clip.ManifestClip
	}
	// The manifest decides which clips exist; triggers for others do nothing.
	known := func(id string, track bool) *ManifestClip {
		clip := p.clips[id]
		if clip == nil || clip.Track != track {
			log.Printf("warning: theme clips use %q, which the manifest does not have (track: %t); ignoring it", id, track)
			return nil
		}
		return clip
	}
	for _, pool := range config.Idle {
		result := clipPool{least: seconds(pool.IntervalSeconds[0]), most: seconds(pool.IntervalSeconds[1])}
		for _, entry := range pool.Clips {
			clip := known(entry.Clip, false)
			from, to, err := parseHours(entry.Hours)
			if clip == nil || err != nil {
				continue
			}
			weight := entry.Weight
			if weight == 0 {
				weight = 1
			}
			result.entries = append(result.entries, poolEntry{clip: clip, weight: weight, from: from, to: to})
		}
		if len(result.entries) > 0 {
			p.pools = append(p.pools, result)
		}
	}
	for _, track := range config.Tracks {
		if known(track.Clip, true) != nil {
			p.tracks = append(p.tracks, track)
		}
	}
	if config.Wake != nil && known(config.Wake.Clip, false) != nil {
		p.wake = config.Wake
	}
	return p
}

func seconds(value float64) time.Duration { return time.Duration(value * float64(time.Second)) }

// Next returns the clip frame to show at now, and false for none. Call it for
// every frame with the data the frame shows. active is false while the panel
// is in idle mode: nothing plays then, and reactions that arrive are dropped.
// A nil player never shows a clip.
func (p *ClipPlayer) Next(now time.Time, data map[string]interface{}, active bool) (ClipFrame, bool) {
	if p == nil {
		return ClipFrame{}, false
	}
	position := p.position(now)
	reaction := p.newReaction(data)
	if !active {
		p.playing, p.waiting = clipRun{}, clipRun{}
		if p.idleSince.IsZero() {
			p.idleSince = now
		}
		return ClipFrame{}, false
	}
	if !p.started {
		p.started = true
		p.rollPools(now, true)
	}
	if !p.idleSince.IsZero() {
		if p.wake != nil && now.Sub(p.idleSince) >= seconds(p.wake.MinIdleSeconds) {
			p.waiting = p.plan(p.clips[p.wake.Clip], position, false)
		}
		p.idleSince = time.Time{}
		p.rollPools(now, true)
	}
	// The clock was set back.
	if p.playing.clip != nil && position < p.playing.from {
		p.playing = clipRun{}
	}
	if p.waiting.clip != nil && p.waiting.from-position >= p.loop {
		p.waiting = p.plan(p.waiting.clip, position, p.waiting.idle)
	}

	if reaction != nil {
		p.waiting = p.plan(reaction, position, false)
	}
	track := p.activeTrack(data)
	if track != nil && p.waiting.idle {
		p.waiting = clipRun{}
	}
	p.advance(position)
	if p.playing.clip == nil && p.waiting.clip == nil && track == nil {
		p.pickIdle(now, position)
		p.advance(position)
	}
	if p.playing.clip != nil {
		if !p.playing.idle {
			p.rollPools(now, false)
		}
		frame := position - p.playing.from
		return ClipFrame{Clip: p.playing.clip.ID, Start: int(p.playing.from % p.loop), Frame: int(frame)}, true
	}
	if track != nil {
		p.rollPools(now, false)
		return trackFrame(track, position, p.loop), true
	}
	return ClipFrame{}, false
}

func trackFrame(track *ManifestClip, position, loop int64) ClipFrame {
	start := track.Starts[0]
	return ClipFrame{Clip: track.ID, Start: start, Frame: int((position%loop - int64(start) + loop) % loop)}
}

// plan places a clip at its next start frame from position on.
func (p *ClipPlayer) plan(clip *ManifestClip, position int64, idle bool) clipRun {
	wait := p.loop
	for _, start := range clip.Starts {
		wait = min(wait, ((int64(start)-position)%p.loop+p.loop)%p.loop)
	}
	return clipRun{clip: clip, from: position + wait, idle: idle}
}

// advance ends the playing clip after its last frame and begins the waiting
// one when its start frame has come.
func (p *ClipPlayer) advance(position int64) {
	if p.waiting.clip != nil && position >= p.waiting.from {
		p.playing, p.waiting = p.waiting, clipRun{}
	}
	if p.playing.clip != nil && position-p.playing.from >= int64(p.playing.clip.Frames) {
		p.playing = clipRun{}
	}
}

// newReaction returns the clip to react with when the reaction sequence
// changed. The first value seen only sets the baseline: it belongs to a
// reaction from before the dashboard started.
func (p *ClipPlayer) newReaction(data map[string]interface{}) *ManifestClip {
	if p.reaction == nil {
		return nil
	}
	value, ok := resolveBinding(data, p.reaction.Sequence)
	if !ok || value == nil {
		return nil // the source went quiet; its next value is compared with the last one
	}
	sequence := fmt.Sprint(value)
	if p.sequenceKnown && sequence == p.sequence {
		return nil
	}
	first := !p.sequenceKnown
	p.sequence, p.sequenceKnown = sequence, true
	if first {
		return nil
	}
	name, _ := resolveBinding(data, p.reaction.Clip)
	id, _ := name.(string)
	if clip := p.clips[id]; clip != nil && !clip.Track {
		return clip
	}
	return nil
}

func (p *ClipPlayer) activeTrack(data map[string]interface{}) *ManifestClip {
	for _, track := range p.tracks {
		if bindingTruthy(data, track.While) {
			return p.clips[track.Clip]
		}
	}
	return nil
}

// rollPools draws new times for the pools that came due while something else
// went on, or for all of them.
func (p *ClipPlayer) rollPools(now time.Time, all bool) {
	for i := range p.pools {
		if pool := &p.pools[i]; all || !pool.next.After(now) {
			pool.next = now.Add(p.interval(pool))
		}
	}
}

func (p *ClipPlayer) interval(pool *clipPool) time.Duration {
	return pool.least + time.Duration(p.rng.Float64()*float64(pool.most-pool.least))
}

// pickIdle takes a gesture from the pool that has been due the longest.
func (p *ClipPlayer) pickIdle(now time.Time, position int64) {
	var due *clipPool
	for i := range p.pools {
		pool := &p.pools[i]
		if pool.next.Sub(now) > pool.most+time.Minute { // the clock was set back
			pool.next = now.Add(p.interval(pool))
		}
		if !pool.next.After(now) && (due == nil || pool.next.Before(due.next)) {
			due = pool
		}
	}
	if due == nil {
		return
	}
	due.next = now.Add(p.interval(due))
	total := 0.0
	for _, entry := range due.entries {
		if inHours(entry.from, entry.to, now) {
			total += entry.weight
		}
	}
	choice := p.rng.Float64() * total
	for _, entry := range due.entries {
		if !inHours(entry.from, entry.to, now) {
			continue
		}
		if choice -= entry.weight; choice < 0 {
			p.waiting = p.plan(entry.clip, position, true)
			// The next gesture is timed from the end of this one.
			frames := p.waiting.from - position + int64(entry.clip.Frames)
			due.next = due.next.Add(seconds(float64(frames) / p.fps))
			return
		}
	}
}

// ActiveTrack returns the frame of the track whose condition data meets, at
// the loop position of now.
func (r *Renderer) ActiveTrack(now time.Time, data map[string]interface{}) (ClipFrame, bool) {
	if r.clips == nil {
		return ClipFrame{}, false
	}
	for _, track := range r.theme.Clips.Tracks {
		if clip := r.clips.clips[track.Clip]; clip != nil && clip.Track && bindingTruthy(data, track.While) {
			return trackFrame(clip.ManifestClip, r.loopPosition(now), int64(len(r.backgroundPaths))), true
		}
	}
	return ClipFrame{}, false
}
