package nativerender

import (
	"image"
	"image/color"
	"math"
)

const (
	// maxRingSegments is how many segment_bindings a ring takes.
	maxRingSegments = 4
	// maxRingWidth bounds style.ring_width.
	maxRingWidth = 64

	defaultRingWidth = 8
	defaultRingGap   = 6
	// ringCacheSize is how many ring pictures are kept. A dashboard shows a
	// handful of rings, each in a few states (active, idle, low power).
	ringCacheSize = 32
)

// ringKey is everything a ring's picture depends on. Rings with equal keys
// share one picture, so the map of pictures needs no widget identity.
type ringKey struct {
	width, height int
	radius        float32 // of the middle of the stroke
	stroke        float32
	gap           float32 // between segments, in pixels along the middle of the stroke

	// Percentages are rounded to quarters: a quarter of a percent is less than
	// a pixel on any ring that fits a panel.
	fill     float32 // percent filled, -1 without a value
	marker   float32 // percent the tick sits at, -1 without one
	segments int     // number of segments, 0 for a ring in one piece
	segment  [maxRingSegments]float32

	markerWidth, markerOver float32
	color, track, tick      color.RGBA // straight alpha
}

// ringPercent rounds a percentage to the precision a ring is drawn with.
func ringPercent(pct float64) float32 {
	return float32(math.Round(clamp(pct, 0, 100)*4) / 4)
}

// drawV2Ring draws a ring widget: a circular track with an arc filled
// clockwise from 12 o'clock to the binding's percentage, and a tick across the
// ring at marker_binding's. With segment_bindings the ring is cut into one arc
// per binding that has a value, each filled to its own percentage.
//
// The picture depends on a few slow values, so it is drawn once per state and
// kept: a frame only copies it.
func (r *Renderer) drawV2Ring(img *image.RGBA, rect image.Rectangle, widget Widget, data map[string]interface{}, fg, track color.RGBA, opacity float64) {
	style := widget.Style
	stroke := float64(style.RingWidth)
	if stroke <= 0 {
		stroke = defaultRingWidth
	}
	over := float64(max(0, style.MarkerOverhang))
	radius := float64(style.Radius)
	if radius <= 0 {
		// The largest ring whose tick still fits the rect.
		radius = float64(min(rect.Dx(), rect.Dy()))/2 - stroke/2 - over
	}
	if radius < stroke/2 || rect.Empty() {
		return
	}
	gap := float64(style.SegmentGap)
	if gap <= 0 {
		gap = defaultRingGap
	}
	key := ringKey{
		width: rect.Dx(), height: rect.Dy(), radius: float32(radius), stroke: float32(stroke), gap: float32(gap),
		fill: -1, marker: -1, color: fg, track: track,
	}
	if widget.Binding != nil {
		if value, ok := resolveNumericBinding(data, *widget.Binding); ok && !math.IsNaN(value) {
			minimum, maximum := bindingRange(*widget.Binding)
			key.fill = ringPercent(percentage(value, minimum, maximum))
		}
	}
	for _, binding := range widget.SegmentBindings {
		if key.segments == maxRingSegments {
			break
		}
		value, ok := resolveNumericBinding(data, binding)
		if !ok || math.IsNaN(value) {
			continue // an account that does not exist takes no room
		}
		minimum, maximum := bindingRange(binding)
		key.segment[key.segments] = ringPercent(percentage(value, minimum, maximum))
		key.segments++
	}
	if widget.MarkerBinding != nil {
		if value, ok := resolveNumericBinding(data, *widget.MarkerBinding); ok && !math.IsNaN(value) {
			minimum, maximum := bindingRange(derefBinding(widget.Binding))
			key.marker = ringPercent(percentage(value, minimum, maximum))
			key.markerWidth = float32(style.MarkerWidth)
			if key.markerWidth <= 0 {
				key.markerWidth = 2
			}
			key.markerOver = float32(over)
			key.tick = r.v2Color(style.MarkerColor, r.text, opacity)
		}
	}
	picture := r.ringPictures[key]
	if picture == nil {
		if len(r.ringPictures) >= ringCacheSize {
			clear(r.ringPictures)
		}
		if r.ringPictures == nil {
			r.ringPictures = map[ringKey]*image.NRGBA{}
		}
		picture = ringPicture(key)
		r.ringPictures[key] = picture
	}
	visible := rect.Intersect(img.Bounds())
	for y := visible.Min.Y; y < visible.Max.Y; y++ {
		row := picture.Pix[(y-rect.Min.Y)*picture.Stride:]
		for x := visible.Min.X; x < visible.Max.X; x++ {
			pixel := row[(x-rect.Min.X)*4:][:4]
			if pixel[3] != 0 {
				r.blend(img, x, y, color.RGBA{R: pixel[0], G: pixel[1], B: pixel[2], A: pixel[3]})
			}
		}
	}
}

// overlap1 is how much of the unit interval centred on x lies within
// [low, high]: the coverage of a pixel by a strip, along one axis.
func overlap1(low, high, x float64) float64 {
	return clamp(math.Min(high, x+0.5)-math.Max(low, x-0.5), 0, 1)
}

// ringPicture draws a ring with straight alpha, antialiased, centred in a
// picture of the key's size. What does not fit is cut off.
func ringPicture(key ringKey) *image.NRGBA {
	picture := image.NewNRGBA(image.Rect(0, 0, key.width, key.height))
	radius, half := float64(key.radius), float64(key.stroke)/2
	centerX, centerY := float64(key.width)/2, float64(key.height)/2
	reach := half + float64(key.markerOver) + 1

	// Arcs as angles clockwise from 12 o'clock, in radians.
	type arc struct{ from, to, filled float64 }
	var arcs []arc
	if key.segments > 0 {
		span := 2 * math.Pi / float64(key.segments)
		gap := math.Min(float64(key.gap)/radius, span/2)
		for i := 0; i < key.segments; i++ {
			from, to := float64(i)*span+gap/2, float64(i+1)*span-gap/2
			arcs = append(arcs, arc{from, to, from + (to-from)*float64(key.segment[i])/100})
		}
	}
	fill := 2 * math.Pi * float64(key.fill) / 100 // of a ring in one piece
	capX, capY := radius*math.Sin(fill), -radius*math.Cos(fill)
	markerAngle := 2 * math.Pi * float64(key.marker) / 100
	markerSin, markerCos := math.Sin(markerAngle), math.Cos(markerAngle)

	for y := 0; y < key.height; y++ {
		dy := float64(y) + 0.5 - centerY
		for x := 0; x < key.width; x++ {
			dx := float64(x) + 0.5 - centerX
			distance := math.Hypot(dx, dy)
			if math.Abs(distance-radius) > reach {
				continue
			}
			var out [4]float64 // premultiplied, 0-1
			if band := overlap1(radius-half, radius+half, distance); band > 0 {
				angle := math.Atan2(dx, -dy)
				if angle < 0 {
					angle += 2 * math.Pi
				}
				along := angle * distance // pixels from 12 o'clock at this distance
				trackPart, fillPart := 0.0, 0.0
				if key.segments > 0 {
					for _, a := range arcs {
						trackPart = math.Max(trackPart, overlap1(a.from*distance, a.to*distance, along))
						if a.filled > a.from {
							fillPart = math.Max(fillPart, overlap1(a.from*distance, a.filled*distance, along))
						}
					}
				} else {
					trackPart = 1
					switch {
					case key.fill >= 100:
						fillPart = 1
					case key.fill > 0:
						// Round ends: a disc at the start and one at the end.
						fillPart = overlap1(0, fill*distance, along)
						fillPart = math.Max(fillPart, clamp(half-math.Hypot(dx, dy+radius)+0.5, 0, 1))
						fillPart = math.Max(fillPart, clamp(half-math.Hypot(dx-capX, dy-capY)+0.5, 0, 1))
					}
				}
				paintOver(&out, key.track, band*trackPart)
				paintOver(&out, key.color, band*fillPart)
			}
			if key.marker >= 0 {
				// The tick: a bar along the radius at the marker's angle.
				radial := dx*markerSin - dy*markerCos
				across := dx*markerCos + dy*markerSin
				tick := overlap1(radius-half-float64(key.markerOver), radius+half+float64(key.markerOver), radial) *
					overlap1(-float64(key.markerWidth)/2, float64(key.markerWidth)/2, across)
				paintOver(&out, key.tick, tick)
			}
			if out[3] <= 0 {
				continue
			}
			pixel := picture.Pix[y*picture.Stride+x*4:][:4]
			for channel := 0; channel < 3; channel++ {
				pixel[channel] = uint8(clamp(out[channel]/out[3], 0, 1)*255 + 0.5)
			}
			pixel[3] = uint8(clamp(out[3], 0, 1)*255 + 0.5)
		}
	}
	return picture
}

// paintOver lays a colour with straight alpha, covering the given share of
// the pixel, over a premultiplied accumulator.
func paintOver(out *[4]float64, c color.RGBA, coverage float64) {
	alpha := float64(c.A) / 255 * coverage
	if alpha <= 0 {
		return
	}
	out[0] = float64(c.R)/255*alpha + out[0]*(1-alpha)
	out[1] = float64(c.G)/255*alpha + out[1]*(1-alpha)
	out[2] = float64(c.B)/255*alpha + out[2]*(1-alpha)
	out[3] = alpha + out[3]*(1-alpha)
}
