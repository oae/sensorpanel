// Package nativerender draws JSON-native themes without a headless browser.
package nativerender

import (
	"encoding/json"
	"fmt"
	"image/color"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Theme is a lightweight native theme definition.
type Theme struct {
	SchemaVersion      int                 `json:"schema_version,omitempty"`
	Name               string              `json:"name,omitempty"`
	Layout             string              `json:"layout"`
	Width              int                 `json:"width,omitempty"`
	Height             int                 `json:"height,omitempty"`
	Background         string              `json:"background,omitempty"`
	BackgroundSequence *BackgroundSequence `json:"background_sequence,omitempty"`
	Accent             string              `json:"accent,omitempty"`
	Accent2            string              `json:"accent2,omitempty"`
	Accent3            string              `json:"accent3,omitempty"`
	Text               string              `json:"text,omitempty"`
	Muted              string              `json:"muted,omitempty"`
	Panel              string              `json:"panel,omitempty"`
	PanelLine          string              `json:"panel_line,omitempty"`
	Performance        *Performance        `json:"performance,omitempty"`
	// BlendMode chooses how translucent widget colours land on the overlay:
	// "legacy" (the default) keeps the original look, where such a colour adds
	// all of its colour to the background; "accurate" mixes it with the
	// background by its alpha.
	BlendMode string           `json:"blend_mode,omitempty"`
	Canvas    *Canvas          `json:"canvas,omitempty"`
	Widgets   []Widget         `json:"widgets,omitempty"`
	Assets    map[string]Asset `json:"assets,omitempty"`
	// Groups names sets of widgets that are shown or hidden together by data.
	// A widget joins a group with its "group" field.
	Groups map[string]Group `json:"groups,omitempty"`
	// Idle replaces the monochrome low-power dashboard with a full-colour
	// layout while the panel is idle.
	Idle *IdleLayout `json:"idle,omitempty"`
	// Sleep, when set, replaces Idle: the normal widgets, tinted, over a
	// sleep background loop. See SleepScene.
	Sleep *SleepScene `json:"sleep,omitempty"`
	// Clips plays gestures over the background loop.
	Clips *Clips `json:"clips,omitempty"`
	// Variants offers alternative art the user can choose between; see
	// Theme.ApplyVariant.
	Variants *Variants `json:"variants,omitempty"`
}

// Group shows its widgets while VisibleIf holds. A binding holds when it
// resolves to a non-zero number, true, or a non-empty string; one with Equals
// holds when its value, as text, is exactly that.
type Group struct {
	VisibleIf *Binding `json:"visible_if,omitempty"`
}

// IdleLayout is the screen drawn in idle (low-power) mode: an opaque
// background image and its own widgets, in full colour.
type IdleLayout struct {
	Background string   `json:"background,omitempty"` // image asset id
	Widgets    []Widget `json:"widgets,omitempty"`
}

// Canvas defines the fixed logical editing surface for a V2 native theme.
type Canvas struct {
	Width      int    `json:"width"`
	Height     int    `json:"height"`
	Background string `json:"background,omitempty"`
}

// Asset references a file contained inside a theme directory.
type Asset struct {
	Type string `json:"type"` // image, video-sequence, or font
	Path string `json:"path"`
}

// Rect is a widget's logical pixel rectangle.
type Rect struct {
	X      int `json:"x"`
	Y      int `json:"y"`
	Width  int `json:"width"`
	Height int `json:"height"`
}

// Binding selects and transforms one sensor field.
type Binding struct {
	Provider       string    `json:"provider"`
	Field          string    `json:"field"`
	ItemKey        string    `json:"item_key,omitempty"`
	ItemValue      string    `json:"item_value,omitempty"`
	Select         string    `json:"select,omitempty"`
	Scale          float64   `json:"scale,omitempty"`
	Offset         float64   `json:"offset,omitempty"`
	Min            float64   `json:"min,omitempty"`
	Max            float64   `json:"max,omitempty"`
	Clamp          bool      `json:"clamp,omitempty"`
	Format         string    `json:"format,omitempty"`
	Formatter      string    `json:"formatter,omitempty"`
	MaxLength      int       `json:"max_length,omitempty"`
	Uppercase      bool      `json:"uppercase,omitempty"`
	FallbackOnZero bool      `json:"fallback_on_zero,omitempty"`
	Fallbacks      []Binding `json:"fallbacks,omitempty"`
	// Equals turns a condition (visible_if, a clip track's while) from "the
	// value is truthy" into "the value, as text, is exactly this": a string as
	// it is, a boolean as "true" or "false", a number in its shortest form.
	Equals string `json:"equals,omitempty"`
	// Missing is what text and value widgets show while the binding has no
	// value, instead of "--". An empty string shows nothing.
	Missing *string `json:"missing,omitempty"`
}

// WidgetStyle contains renderer-independent visual properties.
type WidgetStyle struct {
	Color       string `json:"color,omitempty"`
	Background  string `json:"background,omitempty"`
	TrackColor  string `json:"track_color,omitempty"`
	BorderColor string `json:"border_color,omitempty"`
	BorderWidth int    `json:"border_width,omitempty"`
	Radius      int    `json:"radius,omitempty"`
	FontSize    int    `json:"font_size,omitempty"`
	Font        string `json:"font,omitempty"`
	Align       string `json:"align,omitempty"`
	Fill        bool   `json:"fill,omitempty"`

	// Bars: Segments splits the bar into that many blocks separated by
	// SegmentGap pixels; Direction is "right" (default) or "up".
	Segments   int    `json:"segments,omitempty"`
	SegmentGap int    `json:"segment_gap,omitempty"`
	Direction  string `json:"direction,omitempty"`
	// Bars with a marker_binding draw a tick at that value, after the fill:
	// MarkerWidth pixels wide (default 2), MarkerOverhang pixels longer than
	// the bar on both sides, in MarkerColor (default the text color).
	MarkerColor    string `json:"marker_color,omitempty"`
	MarkerWidth    int    `json:"marker_width,omitempty"`
	MarkerOverhang int    `json:"marker_overhang,omitempty"`
	// Rings: RingWidth is the thickness of the stroke (default 8) and Radius
	// the radius of its middle (default: the largest that fits the rect).
	// SegmentGap separates the arcs of a ring with segment_bindings, in pixels
	// along the ring (default 6). The marker fields draw the tick.
	RingWidth int `json:"ring_width,omitempty"`
	// Charts: LineWidth is the thickness of the plotted line in pixels
	// (default BorderWidth, at least 1). Unlike BorderWidth it draws no frame
	// around the chart.
	LineWidth int `json:"line_width,omitempty"`
	// Area charts: FillOpacity is how opaque the area under the line is,
	// 0-1 (default about 0.18).
	FillOpacity float64 `json:"fill_opacity,omitempty"`

	// Text: a drop shadow offset by ShadowDX/ShadowDY and an outline of
	// StrokeWidth pixels.
	ShadowColor string `json:"shadow_color,omitempty"`
	ShadowDX    int    `json:"shadow_dx,omitempty"`
	ShadowDY    int    `json:"shadow_dy,omitempty"`
	StrokeColor string `json:"stroke_color,omitempty"`
	StrokeWidth int    `json:"stroke_width,omitempty"`
	// Ellipsis cuts text that is wider than the widget's rect and ends it with
	// an ellipsis, measured in pixels with the widget's font.
	Ellipsis bool `json:"ellipsis,omitempty"`
	// ShrinkToFit draws text that is wider than the widget's rect at a smaller
	// font size, on the same baseline, so it fits. Needs a font.
	ShrinkToFit bool `json:"shrink_to_fit,omitempty"`

	// Charts: place samples by their age across the history window instead of
	// spreading the samples that exist over the full width.
	TimeAxis bool `json:"time_axis,omitempty"`
	// AutoMax scales the top of a chart to a round ceiling (1, 2, 2.5, 4, 5,
	// 7.5 times a power of ten) of the largest sample in the visible window,
	// never below AutoMaxFloor and never above the binding's max. Charts with
	// the same ScaleGroup share one ceiling, computed over all of them.
	// ScaleLabel writes the ceiling in the chart's top-left corner, in the
	// widget's font and in track_color (default: the text colour, faded).
	AutoMax      bool    `json:"auto_max,omitempty"`
	AutoMaxFloor float64 `json:"auto_max_floor,omitempty"`
	ScaleGroup   string  `json:"scale_group,omitempty"`
	ScaleLabel   bool    `json:"scale_label,omitempty"`
	// SmoothSeconds draws a time-axis chart as a centred rolling average over
	// about this many seconds, so bursty load reads as a trend. Auto-scaling
	// then follows the smoothed line.
	SmoothSeconds float64 `json:"smooth_seconds,omitempty"`
}

// Widget is one layer on a V2 freeform canvas.
type Widget struct {
	ID            string             `json:"id"`
	Type          string             `json:"type"`
	Rect          Rect               `json:"rect"`
	ZIndex        int                `json:"z_index,omitempty"`
	Rotation      int                `json:"rotation,omitempty"`
	Opacity       float64            `json:"opacity,omitempty"`
	Visible       *bool              `json:"visible,omitempty"`
	Group         string             `json:"group,omitempty"`
	VisibleIf     *Binding           `json:"visible_if,omitempty"`
	Locked        bool               `json:"locked,omitempty"`
	Text          string             `json:"text,omitempty"`
	Uppercase     bool               `json:"uppercase,omitempty"`
	MaxLength     int                `json:"max_length,omitempty"`
	Asset         string             `json:"asset,omitempty"`
	Binding       *Binding           `json:"binding,omitempty"`
	Bindings      map[string]Binding `json:"bindings,omitempty"`
	MaxBinding    *Binding           `json:"max_binding,omitempty"`
	MarkerBinding *Binding           `json:"marker_binding,omitempty"`
	// SegmentBindings cuts a ring into equal arcs, one per binding that has a
	// value, each filled to its own percentage.
	SegmentBindings []Binding   `json:"segment_bindings,omitempty"`
	Series          []Binding   `json:"series,omitempty"`
	HistorySeconds  int         `json:"history_seconds,omitempty"`
	Style           WidgetStyle `json:"style,omitempty"`
}

// Performance controls the native renderer's resource budget. Themes may
// override these values, while the command line can still supply a temporary
// target FPS override.
type Performance struct {
	Profile            string  `json:"profile,omitempty"` // power-saver, balanced, smooth
	TargetFPS          float64 `json:"target_fps,omitempty"`
	ActiveFPS          float64 `json:"active_fps,omitempty"`
	IdleFPS            float64 `json:"idle_fps,omitempty"`
	IdleTimeoutSeconds int     `json:"idle_timeout_seconds,omitempty"`
	JPEGQuality        int     `json:"jpeg_quality,omitempty"`
	PrefetchFrames     int     `json:"prefetch_frames,omitempty"`
	JPEGEncoder        string  `json:"jpeg_encoder,omitempty"` // auto, stdlib, turbo
}

// BackgroundSequence configures a pre-rendered animated background.
type BackgroundSequence struct {
	Path    string  `json:"path"`
	Pattern string  `json:"pattern,omitempty"`
	Frames  int     `json:"frames,omitempty"`
	FPS     float64 `json:"fps,omitempty"`
	Opacity float64 `json:"opacity,omitempty"`
	Cache   string  `json:"cache,omitempty"` // lru or memory
}

// Load reads a native.theme.json file.
func Load(path string) (*Theme, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var t Theme
	if err := json.Unmarshal(data, &t); err != nil {
		return nil, fmt.Errorf("parse native theme: %w", err)
	}
	if t.SchemaVersion >= 2 && t.Canvas != nil {
		if t.Layout == "" {
			t.Layout = "freeform_v2"
		}
		if t.Width == 0 {
			t.Width = t.Canvas.Width
		}
		if t.Height == 0 {
			t.Height = t.Canvas.Height
		}
	}
	if t.Layout == "" {
		return nil, fmt.Errorf("native theme missing layout")
	}
	if t.Background == "" {
		t.Background = "#000000"
	}
	if t.Accent == "" {
		t.Accent = "#00d8ff"
	}
	if t.Accent2 == "" {
		t.Accent2 = "#ff4df3"
	}
	if t.Accent3 == "" {
		t.Accent3 = "#71ffa8"
	}
	if t.Text == "" {
		t.Text = "#f8fbff"
	}
	if t.Muted == "" {
		t.Muted = "#8ea1bb"
	}
	if t.Panel == "" {
		t.Panel = "#071427cc"
	}
	if t.PanelLine == "" {
		t.PanelLine = "#1d5cff88"
	}
	if t.BackgroundSequence != nil {
		if t.BackgroundSequence.Pattern == "" {
			t.BackgroundSequence.Pattern = "frame_%04d.jpg"
		}
		if t.BackgroundSequence.FPS <= 0 {
			t.BackgroundSequence.FPS = 24
		}
		if t.BackgroundSequence.Opacity <= 0 {
			t.BackgroundSequence.Opacity = 0.3
		}
		if t.BackgroundSequence.Cache == "" {
			t.BackgroundSequence.Cache = "lru"
		}
	}
	t.Sleep.normalize()
	if t.Performance == nil {
		t.Performance = &Performance{}
	}
	if t.Performance.Profile == "" {
		t.Performance.Profile = "balanced"
	}
	switch t.Performance.Profile {
	case "power-saver":
		if t.Performance.TargetFPS <= 0 {
			t.Performance.TargetFPS = 6
		}
		if t.Performance.JPEGQuality <= 0 {
			t.Performance.JPEGQuality = 72
		}
		if t.Performance.PrefetchFrames <= 0 {
			t.Performance.PrefetchFrames = 6
		}
	case "smooth":
		if t.Performance.TargetFPS <= 0 {
			t.Performance.TargetFPS = 12
		}
		if t.Performance.JPEGQuality <= 0 {
			t.Performance.JPEGQuality = 80
		}
		if t.Performance.PrefetchFrames <= 0 {
			t.Performance.PrefetchFrames = 12
		}
	default:
		t.Performance.Profile = "balanced"
		if t.Performance.TargetFPS <= 0 {
			t.Performance.TargetFPS = 8
		}
		if t.Performance.JPEGQuality <= 0 {
			t.Performance.JPEGQuality = 78
		}
		if t.Performance.PrefetchFrames <= 0 {
			t.Performance.PrefetchFrames = 10
		}
	}
	if t.Performance.JPEGEncoder == "" {
		t.Performance.JPEGEncoder = "auto"
	}
	if t.Performance.IdleTimeoutSeconds <= 0 {
		t.Performance.IdleTimeoutSeconds = 20
	}
	return &t, nil
}

// Limits for the V2 style fields and history.
const (
	// MaxHistorySeconds is the longest chart history a widget can ask for.
	MaxHistorySeconds = 10800
	maxSegments       = 200
	maxStrokeWidth    = 8
	maxShadowOffset   = 64
)

// Validate checks a loaded native theme before preview or activation.
func (t *Theme) Validate() error {
	if t.Layout == "" {
		return fmt.Errorf("layout is required")
	}
	if t.BlendMode != "" && t.BlendMode != "legacy" && t.BlendMode != "accurate" {
		return fmt.Errorf("blend_mode must be %q or %q", "legacy", "accurate")
	}
	if err := t.validateVariants(); err != nil {
		return fmt.Errorf("variants: %w", err)
	}
	if err := t.validateSleep(); err != nil {
		return err
	}
	if err := t.validateClips(); err != nil {
		return fmt.Errorf("clips: %w", err)
	}
	if t.SchemaVersion < 2 {
		return nil
	}
	if t.Canvas == nil || t.Canvas.Width <= 0 || t.Canvas.Height <= 0 {
		return fmt.Errorf("V2 theme requires a positive canvas size")
	}
	if err := t.validateWidgets(t.Widgets, "widget"); err != nil {
		return err
	}
	for id, asset := range t.Assets {
		if id == "" || asset.Path == "" {
			return fmt.Errorf("asset id and path are required")
		}
		if asset.Type != "image" && asset.Type != "font" {
			return fmt.Errorf("asset %q has unsupported type %q", id, asset.Type)
		}
		if filepath.IsAbs(asset.Path) || strings.Contains(filepath.Clean(asset.Path), "..") {
			return fmt.Errorf("asset %q has an unsafe path", id)
		}
	}
	if t.Canvas.Background != "" {
		asset, exists := t.Assets[t.Canvas.Background]
		if !exists || asset.Type != "image" {
			return fmt.Errorf("canvas background %q is not an image asset", t.Canvas.Background)
		}
	}
	for name, group := range t.Groups {
		if name == "" {
			return fmt.Errorf("group name is required")
		}
		if group.VisibleIf == nil {
			return fmt.Errorf("group %q needs a visible_if binding", name)
		}
		if err := validateBinding(*group.VisibleIf); err != nil {
			return fmt.Errorf("group %q: %w", name, err)
		}
	}
	if t.Idle != nil {
		if t.Idle.Background != "" {
			asset, exists := t.Assets[t.Idle.Background]
			if !exists || asset.Type != "image" {
				return fmt.Errorf("idle background %q is not an image asset", t.Idle.Background)
			}
		}
		if err := t.validateWidgets(t.Idle.Widgets, "idle widget"); err != nil {
			return err
		}
	}
	if t.BackgroundSequence != nil {
		cleanPath := filepath.Clean(t.BackgroundSequence.Path)
		cleanPattern := filepath.Clean(t.BackgroundSequence.Pattern)
		if filepath.IsAbs(t.BackgroundSequence.Path) || strings.Contains(cleanPath, "..") ||
			filepath.IsAbs(t.BackgroundSequence.Pattern) || strings.Contains(cleanPattern, "..") {
			return fmt.Errorf("background sequence has an unsafe path")
		}
	}
	return nil
}

// validateWidgets checks one widget list; label names it in errors.
func (t *Theme) validateWidgets(widgets []Widget, label string) error {
	ids := make(map[string]struct{}, len(widgets))
	for _, widget := range widgets {
		if widget.ID == "" {
			return fmt.Errorf("%s id is required", label)
		}
		if _, exists := ids[widget.ID]; exists {
			return fmt.Errorf("duplicate %s id %q", label, widget.ID)
		}
		ids[widget.ID] = struct{}{}
		if widget.Rect.Width <= 0 || widget.Rect.Height <= 0 {
			return fmt.Errorf("widget %q has invalid dimensions", widget.ID)
		}
		rotation := ((widget.Rotation % 360) + 360) % 360
		if rotation != 0 && rotation != 90 && rotation != 180 && rotation != 270 {
			return fmt.Errorf("widget %q rotation must be 0, 90, 180, or 270", widget.ID)
		}
		switch widget.Type {
		case "text", "value", "clock", "bar", "gauge", "ring", "line", "area", "sparkline", "panel", "image":
		default:
			return fmt.Errorf("widget %q has unsupported type %q", widget.ID, widget.Type)
		}
		if widget.Binding != nil {
			if err := validateBinding(*widget.Binding); err != nil {
				return fmt.Errorf("widget %q: %w", widget.ID, err)
			}
		}
		if widget.MaxBinding != nil {
			if err := validateBinding(*widget.MaxBinding); err != nil {
				return fmt.Errorf("widget %q maximum: %w", widget.ID, err)
			}
		}
		if widget.MarkerBinding != nil {
			if widget.Type != "bar" && widget.Type != "ring" {
				return fmt.Errorf("widget %q: marker_binding is only for bars and rings", widget.ID)
			}
			if err := validateBinding(*widget.MarkerBinding); err != nil {
				return fmt.Errorf("widget %q marker: %w", widget.ID, err)
			}
		}
		if len(widget.SegmentBindings) > 0 {
			if widget.Type != "ring" {
				return fmt.Errorf("widget %q: segment_bindings is only for rings", widget.ID)
			}
			if len(widget.SegmentBindings) > maxRingSegments {
				return fmt.Errorf("widget %q: a ring takes at most %d segment_bindings", widget.ID, maxRingSegments)
			}
			for _, binding := range widget.SegmentBindings {
				if err := validateBinding(binding); err != nil {
					return fmt.Errorf("widget %q segment: %w", widget.ID, err)
				}
			}
		}
		for name, binding := range widget.Bindings {
			if name == "" {
				return fmt.Errorf("widget %q has an empty template binding name", widget.ID)
			}
			if err := validateBinding(binding); err != nil {
				return fmt.Errorf("widget %q binding %q: %w", widget.ID, name, err)
			}
		}
		for _, binding := range widget.Series {
			if err := validateBinding(binding); err != nil {
				return fmt.Errorf("widget %q chart series: %w", widget.ID, err)
			}
		}
		if widget.VisibleIf != nil {
			if err := validateBinding(*widget.VisibleIf); err != nil {
				return fmt.Errorf("widget %q visible_if: %w", widget.ID, err)
			}
		}
		if widget.Group != "" {
			if _, exists := t.Groups[widget.Group]; !exists {
				return fmt.Errorf("widget %q is in undefined group %q", widget.ID, widget.Group)
			}
		}
		if widget.HistorySeconds < 0 {
			return fmt.Errorf("widget %q history_seconds must not be negative", widget.ID)
		}
		if err := validateStyle(widget); err != nil {
			return err
		}
		if widget.Type == "image" {
			asset, exists := t.Assets[widget.Asset]
			if widget.Asset == "" || !exists || asset.Type != "image" {
				return fmt.Errorf("widget %q does not reference an image asset", widget.ID)
			}
		}
		if widget.Style.Font != "" {
			asset, exists := t.Assets[widget.Style.Font]
			if !exists || asset.Type != "font" {
				return fmt.Errorf("widget %q does not reference a font asset", widget.ID)
			}
		}
	}
	return nil
}

func validateStyle(widget Widget) error {
	style := widget.Style
	if style.Segments < 0 || style.Segments > maxSegments {
		return fmt.Errorf("widget %q segments must be 0-%d", widget.ID, maxSegments)
	}
	if style.MarkerWidth < 0 || style.MarkerWidth > 32 {
		return fmt.Errorf("widget %q marker_width must be 0-32", widget.ID)
	}
	if style.MarkerOverhang < 0 || style.MarkerOverhang > 64 {
		return fmt.Errorf("widget %q marker_overhang must be 0-64", widget.ID)
	}
	if style.LineWidth < 0 || style.LineWidth > maxChartLineWidth {
		return fmt.Errorf("widget %q line_width must be 0-%d", widget.ID, maxChartLineWidth)
	}
	if style.FillOpacity < 0 || style.FillOpacity > 1 || math.IsNaN(style.FillOpacity) {
		return fmt.Errorf("widget %q fill_opacity must be 0-1", widget.ID)
	}
	if style.RingWidth < 0 || style.RingWidth > maxRingWidth {
		return fmt.Errorf("widget %q ring_width must be 0-%d", widget.ID, maxRingWidth)
	}
	if style.SmoothSeconds < 0 || style.SmoothSeconds > MaxHistorySeconds || math.IsNaN(style.SmoothSeconds) {
		return fmt.Errorf("widget %q smooth_seconds must be 0-%d", widget.ID, MaxHistorySeconds)
	}
	if style.SegmentGap < 0 {
		return fmt.Errorf("widget %q segment_gap must not be negative", widget.ID)
	}
	if style.Direction != "" && style.Direction != "right" && style.Direction != "up" {
		return fmt.Errorf("widget %q direction must be %q or %q", widget.ID, "right", "up")
	}
	if style.StrokeWidth < 0 || style.StrokeWidth > maxStrokeWidth {
		return fmt.Errorf("widget %q stroke_width must be 0-%d", widget.ID, maxStrokeWidth)
	}
	if style.ShadowDX < -maxShadowOffset || style.ShadowDX > maxShadowOffset ||
		style.ShadowDY < -maxShadowOffset || style.ShadowDY > maxShadowOffset {
		return fmt.Errorf("widget %q shadow offsets must be within %d pixels", widget.ID, maxShadowOffset)
	}
	return nil
}

func validateBinding(binding Binding) error {
	if binding.Provider == "" || binding.Field == "" {
		return fmt.Errorf("binding provider and field are required")
	}
	if binding.Select != "" && binding.Select != "best" {
		return fmt.Errorf("binding select must be empty or %q", "best")
	}
	for _, fallback := range binding.Fallbacks {
		if err := validateBinding(fallback); err != nil {
			return fmt.Errorf("invalid fallback: %w", err)
		}
	}
	return nil
}

func parseColor(value string) color.RGBA {
	value = strings.TrimPrefix(strings.TrimSpace(value), "#")
	alpha := uint8(0xff)
	if len(value) == 8 {
		if n, err := strconv.ParseUint(value[6:8], 16, 8); err == nil {
			alpha = uint8(n)
		}
		value = value[:6]
	}
	if len(value) != 6 {
		return color.RGBA{}
	}
	n, err := strconv.ParseUint(value, 16, 32)
	if err != nil {
		return color.RGBA{}
	}
	return color.RGBA{R: uint8(n >> 16), G: uint8(n >> 8), B: uint8(n), A: alpha}
}
