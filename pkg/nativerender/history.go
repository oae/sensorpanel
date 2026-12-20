package nativerender

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"time"
)

const (
	defaultHistorySeconds = 300
	// maxHistoryPoints bounds the samples kept per series. A longer window
	// is thinned by averaging samples into buckets of window/maxHistoryPoints
	// seconds (6 s for the 3 h maximum), so memory, drawing and the saved file
	// stay the same size whatever the window.
	maxHistoryPoints = 1800
	historyFileVer   = 1
)

// historyPoint is one history sample. When the window is long, n samples
// recorded in the same bucket are averaged into it.
type historyPoint struct {
	at    time.Time
	value float64
	n     int
}

// historySeries is a binding that some chart widget plots, with the longest
// window any chart gives it.
type historySeries struct {
	key     string
	binding Binding
	seconds int
}

func (s historySeries) window() time.Duration { return time.Duration(s.seconds) * time.Second }

// bucket is the minimum spacing of two stored samples.
func (s historySeries) bucket() time.Duration { return s.window() / maxHistoryPoints }

func chartWindowSeconds(widget Widget) int {
	seconds := widget.HistorySeconds
	if seconds <= 0 {
		seconds = defaultHistorySeconds
	}
	return min(seconds, MaxHistorySeconds)
}

func isChartWidget(widget Widget) bool {
	return widget.Type == "line" || widget.Type == "area" || widget.Type == "sparkline"
}

// collectHistorySeries lists every binding plotted by a chart of the theme.
func collectHistorySeries(theme *Theme) []historySeries {
	if theme.Layout != "freeform_v2" {
		return nil
	}
	var series []historySeries
	index := map[string]int{}
	add := func(widget Widget) {
		if !isChartWidget(widget) {
			return
		}
		bindings := make([]Binding, 0, len(widget.Series)+1)
		if widget.Binding != nil {
			bindings = append(bindings, *widget.Binding)
		}
		bindings = append(bindings, widget.Series...)
		for _, binding := range bindings {
			key := bindingKey(binding)
			seconds := chartWindowSeconds(widget)
			if at, ok := index[key]; ok {
				series[at].seconds = max(series[at].seconds, seconds)
				continue
			}
			index[key] = len(series)
			series = append(series, historySeries{key: key, binding: binding, seconds: seconds})
		}
	}
	for _, widget := range theme.Widgets {
		add(widget)
	}
	if theme.Idle != nil {
		for _, widget := range theme.Idle.Widgets {
			add(widget)
		}
	}
	return series
}

// RecordSnapshot appends one sample for every binding a chart plots. It should
// be called at sensor cadence, not animation cadence; the cost does not depend
// on how much history is kept.
func (r *Renderer) RecordSnapshot(data map[string]interface{}, now time.Time) {
	if r.historyOwner != nil {
		r.historyOwner.RecordSnapshot(data, now)
		return
	}
	for _, series := range r.historySeries {
		value, ok := resolveNumericBinding(data, series.binding)
		if !ok || math.IsNaN(value) || math.IsInf(value, 0) {
			continue
		}
		points := r.history[series.key]
		if count := len(points); count > 0 && now.Sub(points[count-1].at) < series.bucket() {
			last := &points[count-1]
			last.value = (last.value*float64(last.n) + value) / float64(last.n+1)
			last.n++
		} else {
			points = append(points, historyPoint{at: now, value: value, n: 1})
		}
		cutoff := now.Add(-series.window())
		first := 0
		for first < len(points) && points[first].at.Before(cutoff) {
			first++
		}
		if first > 0 {
			points = append(points[:0], points[first:]...)
		}
		r.history[series.key] = points
		r.historyChanged = true
	}
}

type historyFile struct {
	Version int                     `json:"version"`
	SavedAt time.Time               `json:"saved_at"`
	Series  map[string][][2]float64 `json:"series"` // key hash -> [unix ms, value]
}

func historyFileKey(key string) string {
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:8])
}

// SaveHistory writes the chart history to path, replacing it atomically. It
// does nothing, and reports false, when nothing was recorded since the last
// save or load.
func (r *Renderer) SaveHistory(path string, now time.Time) (bool, error) {
	if !r.historyChanged {
		return false, nil
	}
	file := historyFile{Version: historyFileVer, SavedAt: now, Series: map[string][][2]float64{}}
	for _, series := range r.historySeries {
		points := r.history[series.key]
		if len(points) == 0 {
			continue
		}
		encoded := make([][2]float64, len(points))
		for i, point := range points {
			encoded[i] = [2]float64{float64(point.at.UnixMilli()), point.value}
		}
		file.Series[historyFileKey(series.key)] = encoded
	}
	data, err := json.Marshal(file)
	if err != nil {
		return false, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return false, err
	}
	temporary := path + ".tmp"
	if err := os.WriteFile(temporary, data, 0o600); err != nil {
		return false, err
	}
	if err := os.Rename(temporary, path); err != nil {
		return false, err
	}
	r.historyChanged = false
	return true, nil
}

// LoadHistory restores history saved by SaveHistory. Only series the theme
// plots are taken, and only samples still inside their window. A missing file
// is not an error.
func (r *Renderer) LoadHistory(path string, now time.Time) error {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	var file historyFile
	if err := json.Unmarshal(data, &file); err != nil {
		return fmt.Errorf("parse history %s: %w", path, err)
	}
	if file.Version != historyFileVer {
		return nil
	}
	for _, series := range r.historySeries {
		saved := file.Series[historyFileKey(series.key)]
		cutoff := now.Add(-series.window())
		points := make([]historyPoint, 0, len(saved))
		for _, sample := range saved {
			at := time.UnixMilli(int64(sample[0]))
			if at.Before(cutoff) || at.After(now) || math.IsNaN(sample[1]) || math.IsInf(sample[1], 0) {
				continue
			}
			points = append(points, historyPoint{at: at, value: sample[1], n: 1})
		}
		sort.SliceStable(points, func(i, j int) bool { return points[i].at.Before(points[j].at) })
		if len(points) > maxHistoryPoints {
			points = points[len(points)-maxHistoryPoints:]
		}
		if len(points) > 0 {
			r.history[series.key] = points
		}
	}
	return nil
}

// chartScratch holds the per-column buffers drawChart reuses.
type chartScratch struct {
	sum   []float64
	count []int
	time  []float64 // sum of sample times in a column, in seconds
	value []float64 // the column's value, NaN when it has no data
	eased []float64 // value after smoothing
}

func (c *chartScratch) reset(width int) {
	if cap(c.sum) < width {
		c.sum = make([]float64, width)
		c.count = make([]int, width)
		c.time = make([]float64, width)
		c.value = make([]float64, width)
	}
	c.sum, c.count, c.time, c.value = c.sum[:width], c.count[:width], c.time[:width], c.value[:width]
	clear(c.sum)
	clear(c.count)
	clear(c.time)
	for i := range c.value {
		c.value[i] = math.NaN()
	}
}

// chartColumns turns samples into one value per pixel column. In index mode
// the samples spread over the full width; in time mode they sit where their
// age puts them in the window ending at now, and columns are only joined
// across a stretch without samples when it is short enough to be a pause in
// sampling rather than a restart. Columns without a value stay NaN.
func (r *Renderer) chartColumns(points []historyPoint, width int, timeAxis bool, window time.Duration, now time.Time) []float64 {
	c := &r.chart
	c.reset(width)
	if width <= 0 || len(points) == 0 {
		return c.value
	}
	start := now.Add(-window)
	for index, point := range points {
		var x int
		if timeAxis {
			fraction := float64(point.at.Sub(start)) / float64(window)
			if fraction < 0 || fraction > 1 {
				continue
			}
			x = int(fraction * float64(width-1))
		} else if len(points) == 1 {
			x = width - 1
		} else {
			x = index * (width - 1) / (len(points) - 1)
		}
		c.sum[x] += point.value
		c.count[x]++
		c.time[x] += float64(point.at.UnixNano()) / 1e9
	}
	maxGap := math.MaxFloat64
	if timeAxis {
		column := window.Seconds() / float64(width)
		maxGap = math.Max(10, 3*column)
	}
	lastColumn := -1
	for x := 0; x < width; x++ {
		if c.count[x] == 0 {
			continue
		}
		c.value[x] = c.sum[x] / float64(c.count[x])
		c.time[x] /= float64(c.count[x])
		if lastColumn >= 0 && x-lastColumn > 1 && c.time[x]-c.time[lastColumn] <= maxGap {
			for fill := lastColumn + 1; fill < x; fill++ {
				fraction := float64(fill-lastColumn) / float64(x-lastColumn)
				c.value[fill] = c.value[lastColumn] + (c.value[x]-c.value[lastColumn])*fraction
			}
		}
		lastColumn = x
	}
	return c.value
}

// smoothColumns replaces each column with the mean of the columns within
// radius on either side that have a value, using a running sum so the cost
// does not grow with the radius. Columns without a value stay NaN. The result
// is a scratch buffer, valid until the next call.
func (c *chartScratch) smoothColumns(columns []float64, radius int) []float64 {
	if radius <= 0 || len(columns) == 0 {
		return columns
	}
	width := len(columns)
	if cap(c.eased) < width {
		c.eased = make([]float64, width)
	}
	c.eased = c.eased[:width]
	sum, count := 0.0, 0
	add := func(x int, sign int) {
		if x < 0 || x >= width || math.IsNaN(columns[x]) {
			return
		}
		sum += float64(sign) * columns[x]
		count += sign
	}
	for x := 0; x < radius && x < width; x++ {
		add(x, 1)
	}
	for x := 0; x < width; x++ {
		add(x+radius, 1)
		add(x-radius-1, -1)
		if math.IsNaN(columns[x]) || count == 0 {
			c.eased[x] = math.NaN()
			continue
		}
		c.eased[x] = sum / float64(count)
	}
	return c.eased
}

// smoothRadius is how many columns on each side style.smooth_seconds spans
// on a chart of the given width.
func smoothRadius(widget Widget, width int) int {
	if widget.Style.SmoothSeconds <= 0 || width <= 0 {
		return 0
	}
	perColumn := float64(chartWindowSeconds(widget)) / float64(width)
	if !widget.Style.TimeAxis || perColumn <= 0 {
		return 0
	}
	return int(math.Round(widget.Style.SmoothSeconds / perColumn / 2))
}

// plotColumns is chartColumns followed by the widget's smoothing.
func (r *Renderer) plotColumns(widget Widget, points []historyPoint, width int, now time.Time) []float64 {
	window := time.Duration(chartWindowSeconds(widget)) * time.Second
	columns := r.chartColumns(points, width, widget.Style.TimeAxis, window, now)
	return r.chart.smoothColumns(columns, smoothRadius(widget, width))
}

// FillDemoHistory fills every plotted series with a smooth made-up curve
// covering its window, ending at now. It exists for theme previews, where no
// real history has been recorded yet.
func (r *Renderer) FillDemoHistory(now time.Time) {
	for index, series := range r.historySeries {
		minimum, maximum := bindingRange(series.binding)
		count := min(maxHistoryPoints, series.seconds)
		points := make([]historyPoint, 0, count)
		for i := 0; i < count; i++ {
			fraction := float64(i) / float64(count-1)
			at := now.Add(-series.window()).Add(time.Duration(fraction * float64(series.window())))
			wave := 0.5 + 0.28*math.Sin(fraction*14+float64(index)) + 0.12*math.Sin(fraction*47+float64(index)*2)
			points = append(points, historyPoint{at: at, value: minimum + (maximum-minimum)*wave, n: 1})
		}
		r.history[series.key] = points
	}
	r.historyChanged = true
}

// collectScaleGroups lists the auto-scaled charts of each scale_group.
func collectScaleGroups(theme *Theme) map[string][]Widget {
	if theme.Layout != "freeform_v2" {
		return nil
	}
	groups := map[string][]Widget{}
	add := func(widget Widget) {
		if isChartWidget(widget) && widget.Style.AutoMax && widget.Style.ScaleGroup != "" {
			groups[widget.Style.ScaleGroup] = append(groups[widget.Style.ScaleGroup], widget)
		}
	}
	for _, widget := range theme.Widgets {
		add(widget)
	}
	if theme.Idle != nil {
		for _, widget := range theme.Idle.Widgets {
			add(widget)
		}
	}
	return groups
}

// niceCeiling rounds value up to 1, 2, 2.5, 4, 5 or 7.5 times a power of ten.
func niceCeiling(value float64) float64 {
	if value <= 0 || math.IsNaN(value) || math.IsInf(value, 0) {
		return 0
	}
	scale := math.Pow(10, math.Floor(math.Log10(value)))
	for _, step := range [...]float64{1, 2, 2.5, 4, 5, 7.5, 10} {
		if value <= step*scale*(1+1e-9) {
			return step * scale
		}
	}
	return 10 * scale
}

// windowMax is the largest sample of the widget's series inside its window
// (all samples when the chart has no time axis).
func (r *Renderer) windowMax(widget Widget, now time.Time) (float64, bool) {
	start := now.Add(-time.Duration(chartWindowSeconds(widget)) * time.Second)
	bindings := make([]Binding, 0, len(widget.Series)+1)
	if widget.Binding != nil {
		bindings = append(bindings, *widget.Binding)
	}
	bindings = append(bindings, widget.Series...)
	best, found := 0.0, false
	if radius := smoothRadius(widget, widget.Rect.Width); radius > 0 {
		// A smoothed chart scales to the line it draws, not to raw spikes.
		for _, binding := range bindings {
			for _, value := range r.plotColumns(widget, r.history[bindingKey(binding)], widget.Rect.Width, now) {
				if !math.IsNaN(value) && (!found || value > best) {
					best, found = value, true
				}
			}
		}
		return best, found
	}
	for _, binding := range bindings {
		points := r.history[bindingKey(binding)]
		// Samples are in time order: walk back from the newest and stop at
		// the window's start instead of scanning the whole series.
		for i := len(points) - 1; i >= 0; i-- {
			if widget.Style.TimeAxis && points[i].at.Before(start) {
				break
			}
			if !found || points[i].value > best {
				best, found = points[i].value, true
			}
		}
	}
	return best, found
}

// chartCeiling returns the top of an auto-scaled chart: the nice ceiling of
// the largest sample of the widget, or of its whole scale group, raised to
// auto_max_floor and cut at the binding's max.
func (r *Renderer) chartCeiling(widget Widget, maximum float64, now time.Time) float64 {
	members := r.scaleGroups[widget.Style.ScaleGroup]
	if widget.Style.ScaleGroup == "" || len(members) == 0 {
		members = []Widget{widget}
	}
	peak, found := 0.0, false
	for _, member := range members {
		if value, ok := r.windowMax(member, now); ok && (!found || value > peak) {
			peak, found = value, true
		}
	}
	ceiling := math.Max(niceCeiling(peak), widget.Style.AutoMaxFloor)
	if ceiling <= 0 || ceiling > maximum {
		ceiling = maximum
	}
	return ceiling
}
