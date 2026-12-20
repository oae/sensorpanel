package nativerender

import (
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	bitmap "github.com/oae/sensorpanel/pkg/renderer"
	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

// LoadAssets loads V2 image assets from a theme directory. Video sequences
// continue to use LoadBackgroundSequence so they retain the optimized JPEG path.
func (r *Renderer) LoadAssets(baseDir string) error {
	r.invalidateV2Caches()
	for id, asset := range r.theme.Assets {
		if asset.Type == "font" {
			path := filepath.Join(baseDir, filepath.Clean(asset.Path))
			rel, err := filepath.Rel(baseDir, path)
			if err != nil || strings.HasPrefix(rel, "..") {
				return fmt.Errorf("asset %q escapes theme directory", id)
			}
			data, err := os.ReadFile(path)
			if err != nil {
				return fmt.Errorf("open font %q: %w", id, err)
			}
			parsed, err := opentype.Parse(data)
			if err != nil {
				return fmt.Errorf("parse font %q: %w", id, err)
			}
			r.assetFonts[id] = parsed
			continue
		}
		if asset.Type != "image" {
			continue
		}
		path := filepath.Join(baseDir, filepath.Clean(asset.Path))
		rel, err := filepath.Rel(baseDir, path)
		if err != nil || strings.HasPrefix(rel, "..") {
			return fmt.Errorf("asset %q escapes theme directory", id)
		}
		file, err := os.Open(path)
		if err != nil {
			return fmt.Errorf("open asset %q: %w", id, err)
		}
		decoded, _, decodeErr := image.Decode(file)
		_ = file.Close()
		if decodeErr != nil {
			return fmt.Errorf("decode asset %q: %w", id, decodeErr)
		}
		bounds := decoded.Bounds()
		rgba := image.NewRGBA(image.Rect(0, 0, bounds.Dx(), bounds.Dy()))
		draw.Draw(rgba, rgba.Bounds(), decoded, bounds.Min, draw.Src)
		r.assetImages[id] = rgba
	}
	return nil
}

func (r *Renderer) drawV2CanvasBackground(dst *image.RGBA) {
	if r.theme.Canvas == nil || r.theme.Canvas.Background == "" {
		return
	}
	if src := r.assetImages[r.theme.Canvas.Background]; src != nil {
		r.drawImageCover(dst, dst.Bounds(), src, 1)
	}
}

// buildStaticBackground paints the background colour and wallpaper at logical
// size, like the widgets, and rotates the result into the output orientation.
func (r *Renderer) buildStaticBackground() *image.RGBA {
	canvas := image.NewRGBA(image.Rect(0, 0, r.width, r.height))
	draw.Draw(canvas, canvas.Bounds(), &image.Uniform{r.bg}, image.Point{}, draw.Src)
	r.drawV2CanvasBackground(canvas)
	if !r.wireOutput {
		return canvas
	}
	output := image.NewRGBA(image.Rect(0, 0, r.outputWidth, r.outputHeight))
	rotateRGBAInto(output, canvas, r.wireAngle)
	return output
}

// invalidateV2Caches drops everything derived from assets or the wire
// orientation. The theme itself is immutable after New.
func (r *Renderer) invalidateV2Caches() {
	r.v2Layers = [2]*image.RGBA{}
	r.idleScene.v2Layers = [2]*image.RGBA{}
	r.staticBackground = nil
	clear(r.ringPictures)
}

// v2Scene is one widget list prepared for drawing: sorted by z index, and
// divided into the widgets baked into a cached static layer and those drawn on
// every render.
type v2Scene struct {
	sortedWidgets []Widget
	v2Static      []Widget
	v2Dynamic     []Widget
	v2Layers      [2]*image.RGBA
}

// split sorts the widgets by z index and divides the visible ones into those
// baked into the static layer and those drawn on every frame. Painting the
// baked ones first changes the result only if a baked widget overlaps an
// earlier widget that stays per-frame, so such a widget stays in the list too.
func (r *Renderer) split(scene *v2Scene, widgets []Widget) {
	if scene.sortedWidgets != nil {
		return
	}
	scene.sortedWidgets = append([]Widget{}, widgets...)
	sort.SliceStable(scene.sortedWidgets, func(i, j int) bool {
		return scene.sortedWidgets[i].ZIndex < scene.sortedWidgets[j].ZIndex
	})
	var unbaked []image.Rectangle
	for _, widget := range scene.sortedWidgets {
		if widget.Visible != nil && !*widget.Visible {
			continue
		}
		bounds := r.v2PaintBounds(widget)
		if isStaticV2Widget(widget) && !overlapsAny(bounds, unbaked) {
			scene.v2Static = append(scene.v2Static, widget)
			continue
		}
		unbaked = append(unbaked, bounds)
		scene.v2Dynamic = append(scene.v2Dynamic, widget)
	}
}

// isStaticV2Widget reports whether a widget's pixels depend only on the theme,
// its assets and the palette: no sensor data, history, clock or visibility
// condition.
func isStaticV2Widget(widget Widget) bool {
	if widget.Group != "" || widget.VisibleIf != nil {
		return false
	}
	switch widget.Type {
	case "panel", "image":
		return true
	case "text":
		return widget.Binding == nil && len(widget.Bindings) == 0
	}
	return false
}

// widgetShown reports whether a widget is drawn for this data: it is not
// switched off, and its group and its own condition (when it has them) hold.
func (r *Renderer) widgetShown(widget Widget, data map[string]interface{}) bool {
	if widget.Visible != nil && !*widget.Visible {
		return false
	}
	if widget.Group != "" {
		if group, ok := r.theme.Groups[widget.Group]; ok && group.VisibleIf != nil &&
			!bindingTruthy(data, *group.VisibleIf) {
			return false
		}
	}
	return widget.VisibleIf == nil || bindingTruthy(data, *widget.VisibleIf)
}

// bindingTruthy reports whether a condition holds: the binding resolves to a
// non-zero number, true, or a non-empty string or, when it has equals, to
// exactly that text. An unresolved binding is false either way.
func bindingTruthy(data map[string]interface{}, binding Binding) bool {
	raw, ok := resolveBinding(data, binding)
	if !ok {
		return false
	}
	if binding.Equals != "" {
		text, ok := conditionText(raw)
		return ok && text == binding.Equals
	}
	switch value := raw.(type) {
	case nil:
		return false
	case bool:
		return value
	case string:
		return strings.TrimSpace(value) != ""
	case []interface{}:
		return len(value) > 0
	case []map[string]interface{}:
		return len(value) > 0
	case map[string]interface{}:
		return len(value) > 0
	}
	number, ok := numericValue(raw)
	if !ok {
		return false
	}
	scale := binding.Scale
	if scale == 0 {
		scale = 1
	}
	number = number*scale + binding.Offset
	return number != 0 && !math.IsNaN(number)
}

// conditionText is a value as equals compares it: a string as it is, a
// boolean as "true" or "false", a number in its shortest form (3, 2.5).
// Lists, maps and nil have no text.
func conditionText(raw interface{}) (string, bool) {
	switch value := raw.(type) {
	case nil, []interface{}, []map[string]interface{}, map[string]interface{}:
		return "", false
	case string:
		return value, true
	case bool:
		return strconv.FormatBool(value), true
	}
	if number, ok := numericValue(raw); ok {
		return strconv.FormatFloat(number, 'f', -1, 64), true
	}
	return fmt.Sprint(raw), true
}

func overlapsAny(rect image.Rectangle, others []image.Rectangle) bool {
	for _, other := range others {
		if rect.Overlaps(other) {
			return true
		}
	}
	return false
}

// v2PaintBounds returns a rectangle that contains every pixel drawV2Widget can
// touch for the widget. Text is not clipped to its rect, so text widgets claim
// the full canvas width and a band around their line, and rotated text claims
// the whole canvas.
func (r *Renderer) v2PaintBounds(widget Widget) image.Rectangle {
	canvas := image.Rect(0, 0, r.width, r.height)
	rect := image.Rect(widget.Rect.X, widget.Rect.Y, widget.Rect.X+widget.Rect.Width, widget.Rect.Y+widget.Rect.Height)
	drawsText := widget.Type == "text" || widget.Type == "clock" || widget.Type == "value"
	rotation := ((widget.Rotation % 360) + 360) % 360
	if rotation != 0 {
		if drawsText {
			return canvas
		}
		// Same box as drawV2Widget: the unrotated layer, centred on the rect.
		w, h := widget.Rect.Width, widget.Rect.Height
		if rotation == 90 || rotation == 270 {
			w, h = h, w
		}
		cx, cy := rect.Min.X+widget.Rect.Width/2, rect.Min.Y+widget.Rect.Height/2
		return image.Rect(cx-w/2-1, cy-h/2-1, cx+(w+1)/2+1, cy+(h+1)/2+1)
	}
	if drawsText {
		size := max(widget.Style.FontSize, 24)
		// Shadow and outline reach past the glyphs.
		reach := abs(widget.Style.ShadowDY) + widget.Style.StrokeWidth
		line := image.Rect(0, rect.Min.Y-size-reach, r.width, rect.Min.Y+2*size+reach)
		return rect.Union(line)
	}
	// Lines are drawn with a thickness around points inside the rect.
	return rect.Inset(-(max(widget.Style.BorderWidth, widget.Style.LineWidth) + 1))
}

// chartFillAlpha is the alpha of an area chart's fill: fill_opacity, or 45
// (about 0.18) when it is unset.
func chartFillAlpha(style WidgetStyle) uint8 {
	if style.FillOpacity <= 0 {
		return 45
	}
	return uint8(math.Round(style.FillOpacity * 255))
}

// maxChartLineWidth bounds style.line_width.
const maxChartLineWidth = 16

// chartLineWidth is the thickness of a chart's line: line_width, or the
// border's width for themes written before line_width existed.
func chartLineWidth(style WidgetStyle) int {
	if style.LineWidth > 0 {
		return style.LineWidth
	}
	return max(1, style.BorderWidth)
}

func (r *Renderer) drawV2(img *image.RGBA, data map[string]interface{}, now time.Time) {
	r.drawScene(&r.v2Scene, r.theme.Widgets, r.v2Base, img, data, now)
}

// drawScene draws a widget list. Static widgets come from a cached layer when
// img is the logical canvas; base prepares the canvas under them.
func (r *Renderer) drawScene(scene *v2Scene, widgets []Widget, base func(*image.RGBA), img *image.RGBA, data map[string]interface{}, now time.Time) {
	r.split(scene, widgets)
	if img.Rect != image.Rect(0, 0, r.width, r.height) || img.Stride != r.width*4 {
		// Not the logical canvas: draw everything in order.
		base(img)
		for _, widget := range scene.sortedWidgets {
			if r.widgetShown(widget, data) {
				r.drawV2Widget(img, data, now, widget)
			}
		}
		return
	}
	mode := 0
	if r.v2Monochrome {
		mode = 1
	}
	layer := scene.v2Layers[mode]
	if layer == nil {
		layer = image.NewRGBA(img.Rect)
		base(layer)
		for _, widget := range scene.v2Static {
			r.drawV2Widget(layer, nil, time.Time{}, widget)
		}
		scene.v2Layers[mode] = layer
	}
	copyCached(img.Pix, layer.Pix)
	for _, widget := range scene.v2Dynamic {
		if r.widgetShown(widget, data) {
			r.drawV2Widget(img, data, now, widget)
		}
	}
}

// copyCached copies a large buffer that is read again straight away. One big
// copy goes around the CPU caches (the runtime uses non-temporal stores above
// about a megabyte), and whoever reads the copy next then waits for memory;
// in pieces it stays cached.
func copyCached(dst, src []byte) {
	const piece = 128 << 10
	for len(src) > piece && len(dst) > piece {
		copy(dst[:piece], src[:piece])
		dst, src = dst[piece:], src[piece:]
	}
	copy(dst, src)
}

// HasIdleLayout reports whether the theme draws its own idle screen.
func (r *Renderer) HasIdleLayout() bool {
	return r.theme.Layout == "freeform_v2" && r.theme.Idle != nil
}

// RenderIdleInto draws the theme's idle layout, in full colour, into img in
// the output orientation. Call it only when HasIdleLayout is true.
func (r *Renderer) RenderIdleInto(img *image.RGBA, data map[string]interface{}, now time.Time) {
	if !r.HasIdleLayout() {
		return
	}
	if !r.wireOutput {
		r.drawScene(&r.idleScene, r.theme.Idle.Widgets, r.idleBase, img, data, now)
		return
	}
	if r.logicalScratch == nil {
		r.logicalScratch = image.NewRGBA(image.Rect(0, 0, r.width, r.height))
	}
	r.drawScene(&r.idleScene, r.theme.Idle.Widgets, r.idleBase, r.logicalScratch, data, now)
	rotateRGBAInto(img, r.logicalScratch, r.wireAngle)
}

// idleBase paints the opaque idle background.
func (r *Renderer) idleBase(img *image.RGBA) {
	draw.Draw(img, img.Bounds(), &image.Uniform{r.bg}, image.Point{}, draw.Src)
	if r.theme.Idle.Background == "" {
		return
	}
	if src := r.assetImages[r.theme.Idle.Background]; src != nil {
		r.drawImageCover(img, img.Bounds(), src, 1)
	}
}

// v2Base prepares the canvas under the widgets: transparent for the overlay,
// opaque black in low-power mode.
func (r *Renderer) v2Base(img *image.RGBA) {
	if r.v2Monochrome {
		draw.Draw(img, img.Bounds(), image.Black, image.Point{}, draw.Src)
		return
	}
	clear(img.Pix)
}

func (r *Renderer) drawV2Widget(img *image.RGBA, data map[string]interface{}, now time.Time, widget Widget) {
	rotation := ((widget.Rotation % 360) + 360) % 360
	if rotation != 0 {
		local := widget
		local.Rotation = 0
		local.Rect = Rect{Width: widget.Rect.Width, Height: widget.Rect.Height}
		layer := image.NewRGBA(image.Rect(0, 0, widget.Rect.Width, widget.Rect.Height))
		r.drawV2Widget(layer, data, now, local)
		rotated := rotateV2Layer(layer, rotation)
		centerX := widget.Rect.X + widget.Rect.Width/2
		centerY := widget.Rect.Y + widget.Rect.Height/2
		target := image.Rect(
			centerX-rotated.Bounds().Dx()/2,
			centerY-rotated.Bounds().Dy()/2,
			centerX+(rotated.Bounds().Dx()+1)/2,
			centerY+(rotated.Bounds().Dy()+1)/2,
		)
		draw.Draw(img, target, rotated, rotated.Bounds().Min, draw.Over)
		return
	}
	rect := image.Rect(widget.Rect.X, widget.Rect.Y, widget.Rect.X+widget.Rect.Width, widget.Rect.Y+widget.Rect.Height)
	opacity := widget.Opacity
	if opacity <= 0 {
		opacity = 1
	}
	fg := r.v2Color(widget.Style.Color, r.text, opacity)
	bg := r.v2Color(widget.Style.Background, color.RGBA{}, opacity)
	track := r.v2Color(widget.Style.TrackColor, withAlpha(r.text, 38), opacity)
	if bg.A > 0 {
		r.roundedRect(img, rect, widget.Style.Radius, bg)
	}
	if widget.Style.BorderWidth > 0 {
		border := r.v2Color(widget.Style.BorderColor, r.panelLine, opacity)
		r.roundedBorder(img, rect, widget.Style.Radius, widget.Style.BorderWidth, border)
	}

	switch widget.Type {
	case "panel":
		return
	case "image":
		if src := r.assetImages[widget.Asset]; src != nil {
			r.drawImageCover(img, rect, src, opacity)
		}
		return
	case "text":
		r.v2Text(img, rect, r.widgetText(widget, data), widget.Style, fg, opacity)
		return
	case "clock":
		value := now.Format("15:04")
		if widget.Text != "" {
			value = now.Format(widget.Text)
		}
		value = transformWidgetText(value, widget)
		r.v2Text(img, rect, value, widget.Style, fg, opacity)
		return
	case "line", "area", "sparkline":
		// Charts plot stored history, so they draw even while the current
		// reading is missing, and may use series without a binding.
		r.drawV2Chart(img, rect, widget, data, now, fg)
		return
	case "ring":
		// A ring without a value is its empty track.
		r.drawV2Ring(img, rect, widget, data, fg, track, opacity)
		return
	}

	binding := derefBinding(widget.Binding)
	value, ok := resolveNumericBinding(data, binding)
	if !ok {
		if widget.Type == "value" {
			// A binding to text (a pushed string, a name) is shown as it is;
			// "--", or the binding's own text, stands for a reading that is
			// missing.
			text := missingText(binding)
			if raw, found := resolveBinding(data, binding); found {
				if _, isText := raw.(string); isText {
					text = transformWidgetText(formatResolvedBinding(raw, binding), widget)
				}
			}
			r.v2Text(img, rect, text, widget.Style, fg, opacity)
		}
		return
	}
	switch widget.Type {
	case "value":
		raw, _ := resolveBinding(data, binding)
		r.v2Text(img, rect, transformWidgetText(formatResolvedBinding(raw, binding), widget), widget.Style, fg, opacity)
	case "bar":
		minimum, maximum := bindingRange(binding)
		if widget.MaxBinding != nil {
			if dynamicMaximum, found := resolveNumericBinding(data, *widget.MaxBinding); found {
				maximum = dynamicMaximum
			}
		}
		r.drawV2Bar(img, rect, widget.Style, percentage(value, minimum, maximum), fg, track)
		if widget.MarkerBinding != nil {
			if marked, found := resolveNumericBinding(data, *widget.MarkerBinding); found {
				marker := r.v2Color(widget.Style.MarkerColor, r.text, opacity)
				r.drawV2BarMarker(img, rect, widget.Style, percentage(marked, minimum, maximum), marker)
			}
		}
	case "gauge":
		minimum, maximum := bindingRange(binding)
		size := min(rect.Dx(), rect.Dy())
		r.gauge(img, rect.Min.X+(rect.Dx()-size)/2, rect.Min.Y+(rect.Dy()-size)/2, size, percentage(value, minimum, maximum), fg)
	}
}

// drawV2Bar draws a bar filled to pct percent: one track and one fill, or
// style.segments blocks of which the nearest whole number are lit. It grows to
// the right, or upwards with style.direction "up".
func (r *Renderer) drawV2Bar(img *image.RGBA, rect image.Rectangle, style WidgetStyle, pct float64, fg, track color.RGBA) {
	up := style.Direction == "up"
	length := rect.Dx()
	if up {
		length = rect.Dy()
	}
	if style.Segments <= 1 {
		r.roundedRect(img, rect, style.Radius, track)
		fill := rect
		filled := int(float64(length) * pct / 100)
		if up {
			fill.Min.Y = fill.Max.Y - filled
			r.roundedRect(img, fill, min(style.Radius, fill.Dy()/2), fg)
		} else {
			fill.Max.X = fill.Min.X + filled
			r.roundedRect(img, fill, min(style.Radius, fill.Dx()/2), fg)
		}
		return
	}
	gap := max(0, style.SegmentGap)
	// Every block is at least a pixel long.
	segments := min(style.Segments, (length+gap)/(1+gap))
	if segments < 1 {
		segments = 1
	}
	block := float64(length-gap*(segments-1)) / float64(segments)
	lit := int(math.Round(pct / 100 * float64(segments)))
	for index := 0; index < segments; index++ {
		from := int(math.Round(float64(index) * (block + float64(gap))))
		to := int(math.Round(float64(index)*(block+float64(gap)) + block))
		segment := rect
		if up {
			segment.Max.Y, segment.Min.Y = rect.Max.Y-from, rect.Max.Y-to
		} else {
			segment.Min.X, segment.Max.X = rect.Min.X+from, rect.Min.X+to
		}
		c := track
		if index < lit {
			c = fg
		}
		r.roundedRect(img, segment, style.Radius, c)
	}
}

// drawV2BarMarker draws a tick across a bar at pct percent of its length,
// style.marker_width pixels wide (default 2) and sticking out
// style.marker_overhang pixels past the bar on both sides. It goes on top of
// the fill and stays inside the bar's length.
func (r *Renderer) drawV2BarMarker(img *image.RGBA, rect image.Rectangle, style WidgetStyle, pct float64, c color.RGBA) {
	width := style.MarkerWidth
	if width <= 0 {
		width = 2
	}
	over := max(0, style.MarkerOverhang)
	up := style.Direction == "up"
	length := rect.Dx()
	if up {
		length = rect.Dy()
	}
	offset := int(math.Round(float64(length)*pct/100)) - width/2
	offset = max(0, min(offset, length-width))
	var tick image.Rectangle
	if up {
		top := rect.Max.Y - offset - width
		tick = image.Rect(rect.Min.X-over, top, rect.Max.X+over, top+width)
	} else {
		left := rect.Min.X + offset
		tick = image.Rect(left, rect.Min.Y-over, left+width, rect.Max.Y+over)
	}
	r.roundedRect(img, tick, min(width, 2)/2, c)
}

func (r *Renderer) roundedRect(img *image.RGBA, rect image.Rectangle, radius int, fill color.RGBA) {
	rect = rect.Intersect(img.Bounds())
	if rect.Empty() {
		return
	}
	radius = min(max(0, radius), min(rect.Dx(), rect.Dy())/2)
	if radius == 0 {
		r.rect(img, rect.Min.X, rect.Min.Y, rect.Dx(), rect.Dy(), fill)
		return
	}
	for y := rect.Min.Y; y < rect.Max.Y; y++ {
		for x := rect.Min.X; x < rect.Max.X; x++ {
			if insideRoundedRect(x, y, rect, radius) {
				r.blend(img, x, y, fill)
			}
		}
	}
}

func (r *Renderer) roundedBorder(img *image.RGBA, rect image.Rectangle, radius, width int, stroke color.RGBA) {
	rect = rect.Intersect(img.Bounds())
	if rect.Empty() || width <= 0 {
		return
	}
	radius = min(max(0, radius), min(rect.Dx(), rect.Dy())/2)
	width = min(width, min(rect.Dx(), rect.Dy())/2)
	inner := image.Rect(rect.Min.X+width, rect.Min.Y+width, rect.Max.X-width, rect.Max.Y-width)
	innerRadius := max(0, radius-width)
	for y := rect.Min.Y; y < rect.Max.Y; y++ {
		for x := rect.Min.X; x < rect.Max.X; x++ {
			// Rows between the inner corners are inside the inner shape
			// from its left edge to its right one: nothing is painted there.
			if x == inner.Min.X && y >= inner.Min.Y+innerRadius && y < inner.Max.Y-innerRadius && inner.Max.X > x {
				x = inner.Max.X - 1
				continue
			}
			if insideRoundedRect(x, y, rect, radius) && !insideRoundedRect(x, y, inner, innerRadius) {
				r.blend(img, x, y, stroke)
			}
		}
	}
}

func insideRoundedRect(x, y int, rect image.Rectangle, radius int) bool {
	if rect.Empty() || !image.Pt(x, y).In(rect) {
		return false
	}
	if radius <= 0 || (x >= rect.Min.X+radius && x < rect.Max.X-radius) ||
		(y >= rect.Min.Y+radius && y < rect.Max.Y-radius) {
		return true
	}
	centerX := rect.Min.X + radius
	if x >= rect.Max.X-radius {
		centerX = rect.Max.X - radius - 1
	}
	centerY := rect.Min.Y + radius
	if y >= rect.Max.Y-radius {
		centerY = rect.Max.Y - radius - 1
	}
	dx, dy := x-centerX, y-centerY
	return dx*dx+dy*dy <= radius*radius
}

func rotateV2Layer(source *image.RGBA, degrees int) *image.RGBA {
	width, height := source.Bounds().Dx(), source.Bounds().Dy()
	switch degrees {
	case 90:
		target := image.NewRGBA(image.Rect(0, 0, height, width))
		for y := 0; y < height; y++ {
			for x := 0; x < width; x++ {
				target.SetRGBA(height-1-y, x, source.RGBAAt(x, y))
			}
		}
		return target
	case 180:
		target := image.NewRGBA(image.Rect(0, 0, width, height))
		for y := 0; y < height; y++ {
			for x := 0; x < width; x++ {
				target.SetRGBA(width-1-x, height-1-y, source.RGBAAt(x, y))
			}
		}
		return target
	case 270:
		target := image.NewRGBA(image.Rect(0, 0, height, width))
		for y := 0; y < height; y++ {
			for x := 0; x < width; x++ {
				target.SetRGBA(y, width-1-x, source.RGBAAt(x, y))
			}
		}
		return target
	default:
		return source
	}
}

func (r *Renderer) drawV2Chart(img *image.RGBA, rect image.Rectangle, widget Widget, data map[string]interface{}, now time.Time, fg color.RGBA) {
	bindings := make([]Binding, 0, len(widget.Series)+1)
	if widget.Binding != nil {
		bindings = append(bindings, *widget.Binding)
	}
	bindings = append(bindings, widget.Series...)
	palette := []color.RGBA{fg, r.v2Color(r.theme.Accent2, r.accent2, 1), r.v2Color(r.theme.Accent3, r.accent3, 1)}
	thickness := chartLineWidth(widget.Style)
	// An auto-scaled chart shares one top across its series (and group).
	autoTop, autoScaled := 0.0, false
	if widget.Style.AutoMax {
		if first := firstChartBinding(widget); first.Min != 0 || first.Max != 0 {
			_, maximum := bindingRange(first)
			autoTop, autoScaled = r.chartCeiling(widget, maximum, now), true
		}
	}
	for seriesIndex, binding := range bindings {
		points := r.history[bindingKey(binding)]
		if len(points) < 2 && !widget.Style.TimeAxis {
			// Not enough history to draw a line: show the current reading flat.
			value, ok := resolveNumericBinding(data, binding)
			if !ok {
				continue
			}
			points = []historyPoint{{value: value}, {value: value}}
		}
		if len(points) == 0 {
			continue
		}
		minimum, maximum := bindingRange(binding)
		if binding.Min == 0 && binding.Max == 0 {
			minimum, maximum = points[0].value, points[0].value
			for _, point := range points[1:] {
				minimum = math.Min(minimum, point.value)
				maximum = math.Max(maximum, point.value)
			}
			if maximum <= minimum {
				maximum = minimum + 1
			}
		}
		if autoScaled && (binding.Min != 0 || binding.Max != 0) {
			maximum = autoTop
		}
		columns := r.plotColumns(widget, points, rect.Dx(), now)
		lineColor := palette[seriesIndex%len(palette)]
		fillColor := withAlpha(lineColor, chartFillAlpha(widget.Style))
		lastX, lastY := -1, 0
		for column, value := range columns {
			if math.IsNaN(value) {
				lastX = -1
				continue
			}
			x, y := rect.Min.X+column, chartY(value, minimum, maximum, rect)
			if widget.Type == "area" {
				r.line(img, x, y, x, rect.Max.Y-1, fillColor, 1)
			}
			if lastX >= 0 {
				r.line(img, lastX, lastY, x, y, lineColor, thickness)
			} else {
				r.line(img, x, y, x, y, lineColor, thickness)
			}
			lastX, lastY = x, y
		}
	}
	if autoScaled && widget.Style.ScaleLabel {
		label := strconv.FormatFloat(autoTop, 'f', -1, 64)
		if minimum, maximum := bindingRange(firstChartBinding(widget)); minimum == 0 && maximum == 100 {
			label += "%"
		}
		labelColor := withAlpha(fg, 170)
		if widget.Style.TrackColor != "" {
			labelColor = r.v2Color(widget.Style.TrackColor, labelColor, 1)
		}
		size := widget.Style.FontSize
		if size <= 0 {
			size = 16
		}
		r.v2Text(img, image.Rect(rect.Min.X+5, rect.Min.Y+3, rect.Min.X+5+rect.Dx()/2, rect.Min.Y+3+size+6), label, widget.Style, labelColor, 1)
	}
}

// firstChartBinding is the main binding of a chart, else its first series.
func firstChartBinding(widget Widget) Binding {
	if widget.Binding != nil {
		return *widget.Binding
	}
	if len(widget.Series) > 0 {
		return widget.Series[0]
	}
	return Binding{}
}

func chartY(value, minimum, maximum float64, rect image.Rectangle) int {
	pct := percentage(value, minimum, maximum)
	return rect.Max.Y - 1 - int(float64(rect.Dy()-1)*pct/100)
}

// v2Text draws one line of text. A style with shadow_color adds a drop shadow
// under it and one with stroke_color and stroke_width an outline around it.
func (r *Renderer) v2Text(img *image.RGBA, rect image.Rectangle, value string, style WidgetStyle, c color.RGBA, opacity float64) {
	var paint func(dx, dy int, c color.RGBA)
	x, y := rect.Min.X, rect.Min.Y
	var face font.Face
	if style.Font != "" {
		face = r.fontFace(style)
	}
	if face != nil {
		if style.Ellipsis {
			value = fitEllipsis(value, rect.Dx(), "\u2026", func(s string) int { return font.MeasureString(face, s).Ceil() })
		}
		width := font.MeasureString(face, value).Ceil()
		baseline := y + face.Metrics().Ascent.Ceil()
		if style.ShrinkToFit && width > rect.Dx() {
			face, width = r.shrunkFace(style, value, rect.Dx(), face, width)
		}
		switch style.Align {
		case "center":
			x += (rect.Dx() - width) / 2
		case "right":
			x += rect.Dx() - width
		}
		paint = func(dx, dy int, c color.RGBA) {
			drawer := font.Drawer{
				Dst: img, Src: image.NewUniform(r.textColour(c)), Face: face,
				Dot: fixed.P(x+dx, baseline+dy),
			}
			drawer.DrawString(value)
		}
	} else {
		scale := max(1, style.FontSize/8)
		if style.FontSize == 0 {
			scale = 2
		}
		if style.Ellipsis {
			value = fitEllipsis(value, rect.Dx(), "...", func(s string) int { w, _ := bitmapTextSize(s, scale); return w })
		}
		width, _ := bitmapTextSize(value, scale)
		switch style.Align {
		case "center":
			x += (rect.Dx() - width) / 2
		case "right":
			x += rect.Dx() - width
		}
		paint = func(dx, dy int, c color.RGBA) { r.textAt(img, x+dx, y+dy, scale, value, r.textColour(c)) }
	}

	stroke := style.StrokeWidth > 0 && style.StrokeColor != ""
	strokeWidth := min(style.StrokeWidth, maxStrokeWidth)
	// silhouette draws the outlined shape, or the plain text without a stroke.
	silhouette := func(dx, dy int, c color.RGBA) {
		if !stroke {
			paint(dx, dy, c)
			return
		}
		for oy := -strokeWidth; oy <= strokeWidth; oy++ {
			for ox := -strokeWidth; ox <= strokeWidth; ox++ {
				if (ox != 0 || oy != 0) && ox*ox+oy*oy <= strokeWidth*strokeWidth {
					paint(dx+ox, dy+oy, c)
				}
			}
		}
	}
	if style.ShadowColor != "" {
		silhouette(style.ShadowDX, style.ShadowDY, r.v2Color(style.ShadowColor, color.RGBA{}, opacity))
	}
	if stroke {
		silhouette(0, 0, r.v2Color(style.StrokeColor, color.RGBA{}, opacity))
	}
	paint(0, 0, c)
}

// fitEllipsis returns value unchanged when measure says it fits in width
// pixels, otherwise the longest prefix followed by ellipsis that does.
func fitEllipsis(value string, width int, ellipsis string, measure func(string) int) string {
	if width <= 0 || measure(value) <= width {
		return value
	}
	runes := []rune(value)
	low, high := 0, len(runes) // the largest n whose prefix plus ellipsis fits
	for low < high {
		mid := (low + high + 1) / 2
		if measure(strings.TrimRight(string(runes[:mid]), " ")+ellipsis) <= width {
			low = mid
		} else {
			high = mid - 1
		}
	}
	if low == 0 {
		return ""
	}
	return strings.TrimRight(string(runes[:low]), " ") + ellipsis
}

// fontFace returns the cached face of a style's font asset, or nil when the
// asset is not loaded.
// shrunkFace returns the largest face of style's font, at most its size, in
// which value is no wider than maxWidth, and the text's width in it. If none
// fits it returns the smallest it tried.
func (r *Renderer) shrunkFace(style WidgetStyle, value string, maxWidth int, face font.Face, width int) (font.Face, int) {
	size := style.FontSize
	if size <= 0 {
		size = 24
	}
	for size > 6 && width > maxWidth {
		next := size * maxWidth / width
		if next >= size {
			next = size - 1
		}
		size = max(next, 6)
		smaller := style
		smaller.FontSize = size
		if f := r.fontFace(smaller); f != nil {
			face = f
			width = font.MeasureString(face, value).Ceil()
		}
	}
	return face, width
}

func (r *Renderer) fontFace(style WidgetStyle) font.Face {
	parsed := r.assetFonts[style.Font]
	if parsed == nil {
		return nil
	}
	size := style.FontSize
	if size <= 0 {
		size = 24
	}
	key := fmt.Sprintf("%s:%d", style.Font, size)
	if face := r.fontFaces[key]; face != nil {
		return face
	}
	created, err := opentype.NewFace(parsed, &opentype.FaceOptions{
		Size: float64(size), DPI: 72, Hinting: font.HintingFull,
	})
	if err != nil {
		return nil
	}
	r.fontFaces[key] = created
	return created
}

// premultiplied converts a colour with straight alpha to the premultiplied
// form image/draw expects from an image.Uniform source.
func premultiplied(c color.RGBA) color.RGBA {
	if c.A == 255 {
		return c
	}
	alpha := uint32(c.A)
	return color.RGBA{
		R: uint8((uint32(c.R)*alpha + 127) / 255),
		G: uint8((uint32(c.G)*alpha + 127) / 255),
		B: uint8((uint32(c.B)*alpha + 127) / 255),
		A: c.A,
	}
}

func bitmapTextSize(value string, scale int) (int, int) {
	return bitmap.MeasureBitmapText(ascii(value), scale)
}

func (r *Renderer) v2Color(value string, fallback color.RGBA, opacity float64) color.RGBA {
	result := fallback
	if value != "" {
		result = parseColor(value)
	}
	if r.v2Monochrome {
		if semantic, ok := r.monochromePaletteColor(result); ok {
			result = semantic
		} else {
			luma := uint8((uint16(result.R)*54 + uint16(result.G)*183 + uint16(result.B)*19) >> 8)
			result.R, result.G, result.B = luma, luma, luma
		}
	}
	result.A = uint8(float64(result.A) * clamp(opacity, 0, 1))
	return result
}

func (r *Renderer) monochromePaletteColor(input color.RGBA) (color.RGBA, bool) {
	roles := []struct {
		configured string
		current    color.RGBA
	}{
		{r.theme.Accent, r.accent},
		{r.theme.Accent2, r.accent2},
		{r.theme.Accent3, r.accent3},
		{r.theme.Text, r.text},
		{r.theme.Muted, r.muted},
		{r.theme.Panel, r.panel},
		{r.theme.PanelLine, r.panelLine},
	}
	for _, role := range roles {
		if role.configured == "" {
			continue
		}
		configured := parseColor(role.configured)
		if input.R != configured.R || input.G != configured.G || input.B != configured.B {
			continue
		}
		result := role.current
		if input.A != configured.A {
			result.A = input.A
		}
		return result, true
	}
	return color.RGBA{}, false
}

func derefBinding(binding *Binding) Binding {
	if binding == nil {
		return Binding{}
	}
	return *binding
}

func bindingRange(binding Binding) (float64, float64) {
	minimum, maximum := binding.Min, binding.Max
	if maximum <= minimum {
		minimum, maximum = 0, 100
	}
	return minimum, maximum
}

func resolveNumericBinding(data map[string]interface{}, binding Binding) (float64, bool) {
	raw, ok := resolveBinding(data, binding)
	if !ok {
		return 0, false
	}
	var value float64
	switch number := raw.(type) {
	case float64:
		value = number
	case float32:
		value = float64(number)
	case int:
		value = float64(number)
	case int64:
		value = float64(number)
	case uint64:
		value = float64(number)
	case json.Number:
		value, _ = number.Float64()
	default:
		parsed, err := strconv.ParseFloat(fmt.Sprint(raw), 64)
		if err != nil {
			return 0, false
		}
		value = parsed
	}
	scale := binding.Scale
	if scale == 0 {
		scale = 1
	}
	value = value*scale + binding.Offset
	if binding.Clamp {
		minimum, maximum := bindingRange(binding)
		value = math.Max(minimum, math.Min(maximum, value))
	}
	return value, true
}

func resolveBinding(data map[string]interface{}, binding Binding) (interface{}, bool) {
	raw, ok := resolveBindingDirect(data, binding)
	if ok && (!binding.FallbackOnZero || !isZeroValue(raw)) {
		return raw, true
	}
	for _, fallback := range binding.Fallbacks {
		if raw, found := resolveBinding(data, fallback); found &&
			(!binding.FallbackOnZero || !isZeroValue(raw)) {
			return raw, true
		}
	}
	return raw, ok
}

func resolveBindingDirect(data map[string]interface{}, binding Binding) (interface{}, bool) {
	if binding.Provider == "system" {
		switch binding.Field {
		case "hostname":
			hostname, err := os.Hostname()
			return hostname, err == nil && hostname != ""
		}
	}
	provider, ok := data[binding.Provider].(map[string]interface{})
	if !ok {
		return nil, false
	}
	if binding.Select == "best" {
		provider = firstItem(provider, "disks", "interfaces", "_items")
	}
	if binding.ItemKey == "" {
		if value, exists := provider[binding.Field]; exists {
			return value, true
		}
		return findField(provider, binding.Field)
	}
	var find func(interface{}) (interface{}, bool)
	find = func(value interface{}) (interface{}, bool) {
		switch collection := value.(type) {
		case map[string]interface{}:
			if fmt.Sprint(collection[binding.ItemKey]) == binding.ItemValue {
				result, exists := collection[binding.Field]
				return result, exists
			}
			for _, nested := range collection {
				if result, found := find(nested); found {
					return result, true
				}
			}
		case []interface{}:
			for _, nested := range collection {
				if result, found := find(nested); found {
					return result, true
				}
			}
		case []map[string]interface{}:
			for _, nested := range collection {
				if result, found := find(nested); found {
					return result, true
				}
			}
		}
		return nil, false
	}
	return find(provider)
}

func isZeroValue(value interface{}) bool {
	switch typed := value.(type) {
	case float64:
		return typed == 0
	case float32:
		return typed == 0
	case int:
		return typed == 0
	case int64:
		return typed == 0
	case uint64:
		return typed == 0
	case json.Number:
		number, err := typed.Float64()
		return err == nil && number == 0
	}
	return false
}

func findField(value interface{}, field string) (interface{}, bool) {
	switch collection := value.(type) {
	case map[string]interface{}:
		if result, exists := collection[field]; exists {
			return result, true
		}
		for _, nested := range collection {
			if result, found := findField(nested, field); found {
				return result, true
			}
		}
	case []interface{}:
		for _, nested := range collection {
			if result, found := findField(nested, field); found {
				return result, true
			}
		}
	case []map[string]interface{}:
		for _, nested := range collection {
			if result, found := findField(nested, field); found {
				return result, true
			}
		}
	}
	return nil, false
}

// MigrateV1ToV2 expands the fixed Trofeo V1 layout into independently editable
// V2 layers. The source definition is never mutated.
func MigrateV1ToV2(source *Theme) *Theme {
	if source.SchemaVersion >= 2 {
		result := *source
		if result.Assets == nil {
			result.Assets = map[string]Asset{}
		}
		if result.Widgets == nil {
			result.Widgets = []Widget{}
		}
		return &result
	}
	width, height := source.Width, source.Height
	if width <= 0 {
		width = 462
	}
	if height <= 0 {
		height = 1920
	}
	result := *source
	result.SchemaVersion = 2
	result.Layout = "freeform_v2"
	result.Width, result.Height = width, height
	result.Canvas = &Canvas{Width: width, Height: height}
	result.Assets = make(map[string]Asset, len(source.Assets))
	for id, asset := range source.Assets {
		result.Assets[id] = asset
	}
	if source.Layout != "trofeo_vertical_v1" {
		result.Widgets = []Widget{}
		return &result
	}

	accent := colorDefault(source.Accent, "#00d8ff")
	accent2 := colorDefault(source.Accent2, "#ff4df3")
	accent3 := colorDefault(source.Accent3, "#71ffa8")
	text := colorDefault(source.Text, "#f8fbff")
	muted := colorDefault(source.Muted, "#8ea1bb")
	panel := colorDefault(source.Panel, "#071427cc")
	panelLine := colorDefault(source.PanelLine, "#1d5cff88")
	track := colorWithAlpha(text, 34)
	result.Accent, result.Accent2, result.Accent3 = accent, accent2, accent3
	result.Text, result.Muted = text, muted
	result.Panel, result.PanelLine = panel, panelLine

	style := func(color string, scale int) WidgetStyle {
		return WidgetStyle{Color: color, FontSize: scale * 8}
	}
	textLayer := func(id, value string, x, y, w, h, scale int, color, align string) Widget {
		return Widget{
			ID: id, Type: "text", Rect: Rect{X: x, Y: y, Width: w, Height: h}, Text: value,
			Style: WidgetStyle{Color: color, FontSize: scale * 8, Align: align},
		}
	}
	valueLayer := func(id string, binding Binding, x, y, w, h, scale int, color, align string) Widget {
		return Widget{
			ID: id, Type: "value", Rect: Rect{X: x, Y: y, Width: w, Height: h},
			Binding: &binding, Style: WidgetStyle{Color: color, FontSize: scale * 8, Align: align},
		}
	}
	barLayer := func(id string, binding Binding, maximum *Binding, x, y, w, h int, color string) Widget {
		return Widget{
			ID: id, Type: "bar", Rect: Rect{X: x, Y: y, Width: w, Height: h},
			Binding: &binding, MaxBinding: maximum,
			Style: WidgetStyle{Color: color, TrackColor: track},
		}
	}

	cpu := func(field string, fallbacks ...string) Binding {
		binding := Binding{Provider: "cpu", Field: field}
		for _, fallback := range fallbacks {
			binding.Fallbacks = append(binding.Fallbacks, Binding{Provider: "cpu", Field: fallback})
		}
		return binding
	}
	gpu := func(field string, fallbacks ...string) Binding {
		binding := Binding{Provider: "nvidia_gpu", Field: field}
		for _, fallback := range fallbacks {
			binding.Fallbacks = append(binding.Fallbacks,
				Binding{Provider: "nvidia_gpu", Field: fallback})
		}
		binding.Fallbacks = append(binding.Fallbacks, Binding{Provider: "amd_gpu", Field: field})
		for _, fallback := range fallbacks {
			binding.Fallbacks = append(binding.Fallbacks,
				Binding{Provider: "amd_gpu", Field: fallback})
		}
		return binding
	}
	memory := func(field string, fallbacks ...string) Binding {
		binding := Binding{Provider: "memory", Field: field}
		for _, fallback := range fallbacks {
			binding.Fallbacks = append(binding.Fallbacks, Binding{Provider: "memory", Field: fallback})
		}
		return binding
	}
	best := func(provider, field string, fallbacks ...string) Binding {
		binding := Binding{Provider: provider, Field: field, Select: "best"}
		for _, fallback := range fallbacks {
			binding.Fallbacks = append(binding.Fallbacks,
				Binding{Provider: provider, Field: fallback, Select: "best"})
		}
		return binding
	}

	var widgets []Widget
	add := func(widget Widget) {
		widget.ZIndex = len(widgets)
		widgets = append(widgets, widget)
	}
	addPanel := func(id string, x, y, w, h int) {
		add(Widget{ID: id, Type: "panel", Rect: Rect{X: x, Y: y, Width: w, Height: h},
			Style: WidgetStyle{Background: panel}})
		add(Widget{ID: id + "-top", Type: "panel", Rect: Rect{X: x, Y: y, Width: w, Height: 2},
			Style: WidgetStyle{Background: panelLine}})
		side := colorWithAlpha(panelLine, 80)
		add(Widget{ID: id + "-bottom", Type: "panel", Rect: Rect{X: x, Y: y + h - 2, Width: w, Height: 2},
			Style: WidgetStyle{Background: side}})
		add(Widget{ID: id + "-left", Type: "panel", Rect: Rect{X: x, Y: y, Width: 2, Height: h},
			Style: WidgetStyle{Background: side}})
		add(Widget{ID: id + "-right", Type: "panel", Rect: Rect{X: x + w - 2, Y: y, Width: 2, Height: h},
			Style: WidgetStyle{Background: side}})
	}

	host := Binding{Provider: "system", Field: "hostname", Uppercase: true, MaxLength: 13}
	add(Widget{ID: "host", Type: "text", Rect: Rect{X: 18, Y: 18, Width: 230, Height: 32},
		Binding: &host, Style: style(text, 3)})
	add(Widget{ID: "clock", Type: "clock", Rect: Rect{X: 260, Y: 18, Width: 184, Height: 40},
		Text: "15:04", Style: WidgetStyle{Color: text, FontSize: 32, Align: "right"}})
	add(Widget{ID: "date", Type: "clock", Rect: Rect{X: 18, Y: 76, Width: 300, Height: 24},
		Text: "Mon, Jan 2", Uppercase: true, Style: style(muted, 2)})

	addPanel("summary-panel", 18, 134, width-36, 420)
	cpuLoad := cpu("load", "load_percent")
	cpuLoad.Min, cpuLoad.Max = 0, 100
	gpuLoad := gpu("load", "load_percent")
	gpuLoad.Min, gpuLoad.Max = 0, 100
	add(Widget{ID: "cpu-gauge", Type: "gauge", Rect: Rect{X: 56, Y: 196, Width: 150, Height: 150},
		Binding: &cpuLoad, Style: WidgetStyle{Color: accent}})
	add(Widget{ID: "gpu-gauge", Type: "gauge", Rect: Rect{X: 256, Y: 196, Width: 150, Height: 150},
		Binding: &gpuLoad, Style: WidgetStyle{Color: accent2}})
	cpuTemp := cpu("temperature", "temperature_c")
	cpuTemp.Format = "%.0fC"
	gpuTemp := gpu("temperature", "temperature_c")
	gpuTemp.Format = "%.0fC"
	add(valueLayer("cpu-temp", cpuTemp, 56, 266, 150, 40, 4, text, "center"))
	add(valueLayer("gpu-temp", gpuTemp, 256, 266, 150, 40, 4, text, "center"))
	cpuSummaryLoad := cpuLoad
	cpuSummaryLoad.Format = "CPU %.0f%%"
	gpuSummaryLoad := gpuLoad
	gpuSummaryLoad.Format = "GPU %.0f%%"
	add(valueLayer("cpu-summary-load", cpuSummaryLoad, 56, 339, 150, 24, 2, muted, "center"))
	add(valueLayer("gpu-summary-load", gpuSummaryLoad, 256, 339, 150, 24, 2, muted, "center"))
	cpuModel := cpu("name", "model")
	cpuModel.MaxLength = 30
	gpuModel := gpu("name", "model")
	gpuModel.MaxLength = 30
	add(Widget{ID: "cpu-model", Type: "text", Rect: Rect{X: 42, Y: 426, Width: 378, Height: 24},
		Binding: &cpuModel, Style: style(muted, 2)})
	add(Widget{ID: "gpu-model", Type: "text", Rect: Rect{X: 42, Y: 468, Width: 378, Height: 24},
		Binding: &gpuModel, Style: style(muted, 2)})

	addPanel("compute-panel", 18, 578, width-36, 620)
	add(textLayer("cpu-title", "CPU", 42, 602, 180, 32, 3, accent, ""))
	addMetricRow := func(id, label string, binding Binding, maximum *Binding, y int, color string) {
		add(textLayer(id+"-label", label, 42, y, 180, 24, 2, muted, ""))
		add(valueLayer(id+"-value", binding, 222, y-4, 198, 32, 3, text, "right"))
		add(barLayer(id+"-bar", binding, maximum, 42, y+42, 378, 18, color))
	}
	cpuLoad.Format = "%.0f%%"
	addMetricRow("cpu-load", "LOAD", cpuLoad, nil, 654, accent)
	cpuClock := cpu("frequency", "frequency_mhz")
	cpuClock.Min, cpuClock.Max, cpuClock.Formatter = 0, 6000, "clock"
	addMetricRow("cpu-clock", "CLOCK", cpuClock, nil, 734, accent)
	cpuFan := cpu("fan_speed", "fan_rpm")
	cpuFan.FallbackOnZero = true
	cpuFan.Fallbacks = append(cpuFan.Fallbacks,
		Binding{Provider: "motherboard", Field: "cpu_fan"},
		Binding{Provider: "motherboard", Field: "system_fan1"})
	cpuFan.Min, cpuFan.Max, cpuFan.Formatter = 0, 6000, "rpm"
	addMetricRow("cpu-fan", "FAN", cpuFan, nil, 814, accent)

	add(textLayer("gpu-title", "GPU", 42, 904, 180, 32, 3, accent2, ""))
	gpuLoad.Format = "%.0f%%"
	addMetricRow("gpu-load", "LOAD", gpuLoad, nil, 956, accent2)
	gpuVRAM := gpu("memory_used", "memory_used_mb")
	gpuVRAM.Formatter = "gb_mb"
	gpuVRAMTotal := gpu("memory_total", "memory_total_mb")
	addMetricRow("gpu-vram", "VRAM", gpuVRAM, &gpuVRAMTotal, 1036, accent2)
	gpuPower := gpu("power", "power_watts")
	gpuPower.Min, gpuPower.Max, gpuPower.Format = 0, 650, "%.0fW"
	addMetricRow("gpu-power", "POWER", gpuPower, nil, 1116, accent2)

	addPanel("memory-panel", 18, 1222, width-36, 380)
	add(textLayer("memory-title", "MEMORY", 42, 1246, 200, 32, 3, accent, ""))
	memPercent := memory("percent")
	memPercent.Min, memPercent.Max, memPercent.Format = 0, 100, "%.0f%%"
	add(valueLayer("memory-percent", memPercent, 42, 1308, 250, 72, 8, text, ""))
	memUsed := memory("used", "used_mb")
	memUsed.Scale, memUsed.Format = 1.0/1024, "%.1f"
	memTotal := memory("total", "total_mb")
	memTotal.Scale, memTotal.Format = 1.0/1024, "%.0f"
	add(Widget{ID: "memory-usage", Type: "text", Rect: Rect{X: 42, Y: 1398, Width: 378, Height: 32},
		Text: "{used} / {total} GB", Bindings: map[string]Binding{"used": memUsed, "total": memTotal},
		Style: style(muted, 3)})
	add(barLayer("memory-bar", memPercent, nil, 42, 1460, 378, 22, accent))
	socketLabels := []string{"A1", "A2", "B1", "B2"}
	socketFields := []string{"dimm1_temp", "dimm2_temp", "dimm3_temp", "dimm4_temp"}
	for index, label := range socketLabels {
		x := 42 + (index%2)*197
		y := 1502 + (index/2)*38
		add(Widget{ID: "memory-" + strings.ToLower(label) + "-panel", Type: "panel",
			Rect:  Rect{X: x, Y: y, Width: 181, Height: 32},
			Style: WidgetStyle{Background: colorWithAlpha(text, 28)}})
		add(textLayer("memory-"+strings.ToLower(label)+"-label", label, x+10, y+8, 50, 18, 2, accent, ""))
		socket := Binding{Provider: "motherboard", Field: socketFields[index], Formatter: "temperature_or_dash"}
		add(valueLayer("memory-"+strings.ToLower(label)+"-value", socket, x+60, y+8, 111, 18, 2, text, "right"))
	}

	storageY := 1626
	addPanel("storage-panel", 18, storageY, width-36, height-storageY-18)
	add(textLayer("storage-title", "STORAGE / NETWORK", 42, 1650, 370, 32, 3, accent2, ""))
	diskName := best("disk", "mount_point", "mount", "name", "label")
	diskName.MaxLength = 14
	add(Widget{ID: "disk-name", Type: "text", Rect: Rect{X: 42, Y: 1700, Width: 190, Height: 24},
		Binding: &diskName, Style: style(text, 2)})
	diskPercent := best("disk", "percent", "used_percent")
	diskPercent.Min, diskPercent.Max, diskPercent.Format = 0, 100, "%.0f%%"
	add(valueLayer("disk-percent", diskPercent, 232, 1692, 188, 32, 3, text, "right"))
	add(barLayer("disk-bar", diskPercent, nil, 42, 1748, 378, 22, accent3))
	add(textLayer("network-down-label", "DOWN", 42, 1806, 100, 24, 2, muted, ""))
	netDown := best("network", "rx_bytes_per_sec", "rx_rate")
	netDown.Formatter = "bps"
	add(valueLayer("network-down", netDown, 142, 1800, 278, 32, 3, text, "right"))
	add(textLayer("network-up-label", "UP", 42, 1862, 100, 24, 2, muted, ""))
	netUp := best("network", "tx_bytes_per_sec", "tx_rate")
	netUp.Formatter = "bps"
	add(valueLayer("network-up", netUp, 142, 1856, 278, 32, 3, text, "right"))

	result.Widgets = widgets
	return &result
}

// EditableV2 returns a non-destructive Studio representation.
func EditableV2(source *Theme) *Theme {
	return MigrateV1ToV2(source)
}

func colorDefault(value, fallback string) string {
	if value == "" {
		return fallback
	}
	return value
}

func colorWithAlpha(value string, alpha uint8) string {
	parsed := parseColor(value)
	return fmt.Sprintf("#%02x%02x%02x%02x", parsed.R, parsed.G, parsed.B, alpha)
}

func (r *Renderer) widgetText(widget Widget, data map[string]interface{}) string {
	value := widget.Text
	if widget.Binding != nil {
		if raw, ok := resolveBinding(data, *widget.Binding); ok {
			value = formatResolvedBinding(raw, *widget.Binding)
		} else {
			value = missingText(*widget.Binding)
		}
	}
	for name, binding := range widget.Bindings {
		replacement := missingText(binding)
		if raw, ok := resolveBinding(data, binding); ok {
			replacement = formatResolvedBinding(raw, binding)
		}
		value = strings.ReplaceAll(value, "{"+name+"}", replacement)
	}
	return transformWidgetText(value, widget)
}

// missingText is what stands for a binding without a value.
func missingText(binding Binding) string {
	if binding.Missing != nil {
		return *binding.Missing
	}
	return "--"
}

func transformWidgetText(value string, widget Widget) string {
	if widget.Uppercase {
		value = strings.ToUpper(value)
	}
	if widget.MaxLength > 0 {
		value = short(value, widget.MaxLength)
	}
	return value
}

func formatResolvedBinding(raw interface{}, binding Binding) string {
	if text, ok := raw.(string); ok {
		if binding.Uppercase {
			text = strings.ToUpper(text)
		}
		if binding.MaxLength > 0 {
			text = short(text, binding.MaxLength)
		}
		// A format around a text: "away since {value}" or "%s min".
		if text != "" {
			switch {
			case strings.Contains(binding.Format, "{value}"):
				text = strings.ReplaceAll(binding.Format, "{value}", text)
			case strings.Contains(binding.Format, "%s"):
				text = fmt.Sprintf(binding.Format, text)
			}
		}
		return text
	}
	value, ok := numericValue(raw)
	if !ok {
		return fmt.Sprint(raw)
	}
	scale := binding.Scale
	if scale == 0 {
		scale = 1
	}
	value = value*scale + binding.Offset
	switch binding.Formatter {
	case "clock":
		return formatClock(value)
	case "rpm":
		return formatRPM(value)
	case "gb_mb":
		return formatGB(value * 1024 * 1024)
	case "bps":
		return formatBPS(value)
	case "temperature_or_dash":
		if value <= 0 {
			return "--"
		}
		return fmt.Sprintf("%.0fC", value)
	}
	if binding.Format == "" {
		return strconv.FormatFloat(value, 'f', 0, 64)
	}
	if strings.Contains(binding.Format, "%") {
		return fmt.Sprintf(binding.Format, value)
	}
	return strings.ReplaceAll(binding.Format, "{value}", strconv.FormatFloat(value, 'f', -1, 64))
}

func numericValue(raw interface{}) (float64, bool) {
	switch number := raw.(type) {
	case float64:
		return number, true
	case float32:
		return float64(number), true
	case int:
		return float64(number), true
	case int64:
		return float64(number), true
	case uint64:
		return float64(number), true
	case json.Number:
		value, err := number.Float64()
		return value, err == nil
	default:
		value, err := strconv.ParseFloat(fmt.Sprint(raw), 64)
		return value, err == nil
	}
}

func bindingKey(binding Binding) string {
	encoded, _ := json.Marshal(binding)
	return string(encoded)
}

func percentage(value, minimum, maximum float64) float64 {
	if maximum <= minimum {
		return 0
	}
	return clamp((value-minimum)*100/(maximum-minimum), 0, 100)
}

// drawImageCover scales src to cover rect, centred, and draws it over dst with
// the theme's blend mode.
func (r *Renderer) drawImageCover(dst *image.RGBA, rect image.Rectangle, src *image.RGBA, opacity float64) {
	rect = rect.Intersect(dst.Bounds())
	if rect.Empty() || src.Bounds().Empty() {
		return
	}
	sw, sh := src.Bounds().Dx(), src.Bounds().Dy()
	scale := math.Max(float64(rect.Dx())/float64(sw), float64(rect.Dy())/float64(sh))
	scaledW, scaledH := float64(sw)*scale, float64(sh)*scale
	offsetX, offsetY := (scaledW-float64(rect.Dx()))/2, (scaledH-float64(rect.Dy()))/2
	alpha := clamp(opacity, 0, 1)
	fade := uint32(alpha*255 + 0.5)
	// The source column of every destination column is the same in each row.
	columns := r.coverColumns[:0]
	for x := 0; x < rect.Dx(); x++ {
		columns = append(columns, int32(min(sw-1, max(0, int((float64(x)+offsetX)/scale)))))
	}
	r.coverColumns = columns
	atOrigin := src.Rect.Min == image.Point{}
	for y := 0; y < rect.Dy(); y++ {
		sy := min(sh-1, max(0, int((float64(y)+offsetY)/scale)))
		targetRow := dst.Pix[dst.PixOffset(rect.Min.X, rect.Min.Y+y):]
		for x, sx := range columns {
			source := src.RGBAAt(int(sx), sy)
			if atOrigin {
				pixel := src.Pix[sy*src.Stride+int(sx)*4:][:4]
				source = color.RGBA{R: pixel[0], G: pixel[1], B: pixel[2], A: pixel[3]}
			}
			if !r.accurateBlend {
				// Legacy: the premultiplied pixel is blended as if it were straight.
				source.A = uint8(float64(source.A) * alpha)
				blendPixel(dst, rect.Min.X+x, rect.Min.Y+y, source)
				continue
			}
			if fade != 255 {
				source = color.RGBA{
					R: uint8((uint32(source.R)*fade + 127) / 255), G: uint8((uint32(source.G)*fade + 127) / 255),
					B: uint8((uint32(source.B)*fade + 127) / 255), A: uint8((uint32(source.A)*fade + 127) / 255),
				}
			}
			target := targetRow[x*4:][:4]
			switch source.A {
			case 0:
				continue
			case 255:
				target[0], target[1], target[2], target[3] = source.R, source.G, source.B, source.A
				continue
			}
			inverse := 255 - uint32(source.A)
			target[0] = uint8(min(255, uint32(source.R)+(uint32(target[0])*inverse+127)/255))
			target[1] = uint8(min(255, uint32(source.G)+(uint32(target[1])*inverse+127)/255))
			target[2] = uint8(min(255, uint32(source.B)+(uint32(target[2])*inverse+127)/255))
			target[3] = uint8(min(255, uint32(source.A)+(uint32(target[3])*inverse+127)/255))
		}
	}
}

// signatureTerm is one value the V2 view signature watches: the resolved
// value of a binding, or, for visibility conditions, whether it holds.
type signatureTerm struct {
	label   string
	binding Binding
	truthy  bool
}

// buildSignatureTerms lists everything that can change what a V2 theme draws:
// the bindings of the dashboard's widgets and of the idle layout's, and the
// conditions that show or hide them.
func (r *Renderer) buildSignatureTerms() []signatureTerm {
	terms := []signatureTerm{}
	addWidgets := func(prefix string, widgets []Widget) {
		for _, widget := range widgets {
			id := prefix + widget.ID
			if widget.Binding != nil {
				terms = append(terms, signatureTerm{label: id, binding: *widget.Binding})
			}
			for _, binding := range widget.Series {
				terms = append(terms, signatureTerm{label: id, binding: binding})
			}
			if widget.MaxBinding != nil {
				terms = append(terms, signatureTerm{label: id + ":max", binding: *widget.MaxBinding})
			}
			if widget.MarkerBinding != nil {
				terms = append(terms, signatureTerm{label: id + ":marker", binding: *widget.MarkerBinding})
			}
			for _, binding := range widget.SegmentBindings {
				terms = append(terms, signatureTerm{label: id + ":segment", binding: binding})
			}
			names := make([]string, 0, len(widget.Bindings))
			for name := range widget.Bindings {
				names = append(names, name)
			}
			sort.Strings(names)
			for _, name := range names {
				terms = append(terms, signatureTerm{label: id + ":" + name, binding: widget.Bindings[name]})
			}
			if widget.VisibleIf != nil {
				terms = append(terms, signatureTerm{label: id + ":visible_if", binding: *widget.VisibleIf, truthy: true})
			}
		}
	}
	groups := make([]string, 0, len(r.theme.Groups))
	for name := range r.theme.Groups {
		groups = append(groups, name)
	}
	sort.Strings(groups)
	for _, name := range groups {
		if binding := r.theme.Groups[name].VisibleIf; binding != nil {
			terms = append(terms, signatureTerm{label: "group:" + name, binding: *binding, truthy: true})
		}
	}
	addWidgets("", r.theme.Widgets)
	if r.theme.Idle != nil {
		addWidgets("idle:", r.theme.Idle.Widgets)
	}
	return terms
}

// SensorReadings returns the readings the theme can show, as provider ids
// ("cpu") and provider fields ("cpu.load"): every binding of the dashboard
// and the idle layout, with their fallbacks. It returns nil for layouts that
// read fixed fields, for which every reading has to be taken as shown.
func (r *Renderer) SensorReadings() map[string]bool {
	if r.theme.Layout != "freeform_v2" {
		return nil
	}
	readings := map[string]bool{}
	var add func(binding Binding)
	add = func(binding Binding) {
		readings[binding.Provider] = true
		readings[binding.Provider+"."+binding.Field] = true
		for _, fallback := range binding.Fallbacks {
			add(fallback)
		}
	}
	for _, term := range r.buildSignatureTerms() {
		add(term.binding)
	}
	for _, binding := range r.theme.Clips.bindings() {
		add(binding)
	}
	return readings
}

func (r *Renderer) viewSignatureV2(data map[string]interface{}, now time.Time) string {
	if r.signatureTerms == nil {
		r.signatureTerms = r.buildSignatureTerms()
	}
	values := make([]string, 0, len(r.signatureTerms)+1)
	values = append(values, now.Format("2006-01-02 15:04"))
	for _, term := range r.signatureTerms {
		if term.truthy {
			values = append(values, term.label+"="+strconv.FormatBool(bindingTruthy(data, term.binding)))
		} else if value, ok := resolveBinding(data, term.binding); ok {
			values = append(values, term.label+"="+fmt.Sprint(value))
		}
	}
	return strings.Join(values, "\x00")
}

func abs(value int) int {
	if value < 0 {
		return -value
	}
	return value
}
