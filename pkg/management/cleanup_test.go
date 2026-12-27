package management

import (
	"bytes"
	"encoding/json"
	"image"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/oae/sensorpanel/pkg/paths"
)

const (
	setApplied    = "00000000000000a1"
	setDraft      = "00000000000000a2"
	setOther      = "00000000000000a3"
	setUnused     = "00000000000000b1"
	setRecent     = "00000000000000b2"
	setUnfinished = ".00000000000000b3.tmp"
)

func cleanupServer(t *testing.T) (*Server, http.Handler, string) {
	t.Helper()
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir()) // the cache is there on macOS
	root, err := paths.ThemeDir("studio")
	if err != nil {
		t.Fatal(err)
	}
	if err := createStudioTheme(root, "studio", 100, 200); err != nil {
		t.Fatal(err)
	}
	server, err := New(Options{Address: "127.0.0.1:0"})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	server.routes(mux)
	return server, server.securityHeaders(mux), root
}

func age(t *testing.T, path string, by time.Duration) {
	t.Helper()
	at := time.Now().Add(-by)
	if err := os.Chtimes(path, at, at); err != nil {
		t.Fatal(err)
	}
}

func makeSet(t *testing.T, root, name string, by time.Duration) string {
	t.Helper()
	dir := filepath.Join(root, "assets", "generated", name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "frame_0001.jpg"), []byte("frame"), 0o644); err != nil {
		t.Fatal(err)
	}
	age(t, dir, by)
	return dir
}

func names(t *testing.T, dir string) string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	list := make([]string, 0, len(entries))
	for _, entry := range entries {
		list = append(list, entry.Name())
	}
	return strings.Join(list, " ")
}

// withBackground returns the theme file at path with the set as its background.
func withBackground(t *testing.T, path, set string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var definition map[string]any
	if err := json.Unmarshal(data, &definition); err != nil {
		t.Fatal(err)
	}
	definition["background_sequence"] = map[string]any{
		"path": "assets/generated/" + set, "pattern": "frame_%04d.jpg", "fps": 24, "opacity": 1,
	}
	if data, err = json.Marshal(definition); err != nil {
		t.Fatal(err)
	}
	return data
}

func TestCleanRemovesOnlyUnusedMedia(t *testing.T) {
	server, _, root := cleanupServer(t)
	const old = 48 * time.Hour
	for _, set := range []string{setApplied, setDraft, setOther, setUnused, setUnfinished, "by-hand"} {
		makeSet(t, root, set, old)
	}
	makeSet(t, root, setRecent, time.Hour)
	native := filepath.Join(root, "native.theme.json")
	for file, data := range map[string][]byte{
		native: withBackground(t, native, setApplied),
		filepath.Join(root, "native.theme.draft.json"): withBackground(t, native, setDraft),
		filepath.Join(root, "backup.json"):             []byte(`{"background": "assets/generated/` + setOther + `"}`),
	} {
		if err := os.WriteFile(file, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	sources := filepath.Join(root, "assets", "source")
	if err := os.MkdirAll(sources, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"unused.mp4", "broken.mp4.part"} {
		if err := os.WriteFile(filepath.Join(sources, name), []byte(name), 0o644); err != nil {
			t.Fatal(err)
		}
		age(t, filepath.Join(sources, name), old)
	}

	server.clean(time.Now())
	want := strings.Join([]string{setApplied, setDraft, setOther, setRecent, "by-hand"}, " ")
	if got := names(t, filepath.Join(root, "assets", "generated")); got != want {
		t.Errorf("generated = %s, want %s", got, want)
	}
	if got := names(t, sources); got != "unused.mp4" {
		t.Errorf("uploads = %s, want the finished one only", got)
	}
}

func TestCleanLeavesAThemeItCannotRead(t *testing.T) {
	server, _, root := cleanupServer(t)
	makeSet(t, root, setUnused, 48*time.Hour)
	generated := filepath.Join(root, "assets", "generated")
	// Not a file: reading it fails whoever runs the test.
	unreadable := filepath.Join(root, "native.theme.draft.json")
	if err := os.Mkdir(unreadable, 0o755); err != nil {
		t.Fatal(err)
	}
	server.clean(time.Now())
	if got := names(t, generated); got != setUnused {
		t.Fatalf("with an unreadable draft: generated = %q", got)
	}
	if err := os.Remove(unreadable); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(root, "native.theme.json"), filepath.Join(root, "elsewhere")); err != nil {
		t.Fatal(err)
	}
	server.clean(time.Now())
	if got := names(t, generated); got != setUnused {
		t.Fatalf("without a theme file: generated = %q", got)
	}
}

// A background that was in use for long and is replaced now must stay for as
// long as a new one: undo can bring it back.
func TestReplacedBackgroundGetsAGracePeriod(t *testing.T) {
	server, handler, root := cleanupServer(t)
	native := filepath.Join(root, "native.theme.json")
	before := makeSet(t, root, setApplied, 30*24*time.Hour)
	makeSet(t, root, setDraft, time.Minute)
	replacement := withBackground(t, native, setDraft)
	if err := os.WriteFile(native, withBackground(t, native, setApplied), 0o644); err != nil {
		t.Fatal(err)
	}
	if response := externalCall(handler, http.MethodPut, "/api/v1/theme?name=studio", string(replacement), server.token); response.Code != http.StatusOK {
		t.Fatalf("save: %d %s", response.Code, response.Body)
	}
	if response := externalCall(handler, http.MethodPost, "/api/v1/theme/apply?name=studio", "", server.token); response.Code != http.StatusOK {
		t.Fatalf("apply: %d %s", response.Code, response.Body)
	}
	server.clean(time.Now())
	if _, err := os.Stat(before); err != nil {
		t.Fatalf("the replaced background is gone at once: %v", err)
	}
	server.clean(time.Now().Add(25 * time.Hour))
	if got := names(t, filepath.Join(root, "assets", "generated")); got != setDraft {
		t.Fatalf("a day later: generated = %q, want %q", got, setDraft)
	}
}

func TestUploadingAFileAgainReusesIt(t *testing.T) {
	server, handler, root := cleanupServer(t)
	upload := func(width int) string {
		t.Helper()
		var body bytes.Buffer
		writer := multipart.NewWriter(&body)
		part, err := writer.CreateFormFile("file", "wallpaper.png")
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(part, image.NewGray(image.Rect(0, 0, width, 8))); err != nil {
			t.Fatal(err)
		}
		_ = writer.Close()
		request := httptest.NewRequest(http.MethodPost, "http://127.0.0.1/api/v1/assets/upload?name=studio&type=image", &body)
		request.Host = "127.0.0.1"
		request.Header.Set("Content-Type", writer.FormDataContentType())
		request.Header.Set("X-SensorPanel-Token", server.token)
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		var result struct {
			Path string `json:"path"`
		}
		if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil || response.Code != http.StatusCreated {
			t.Fatalf("upload: %d %s", response.Code, response.Body)
		}
		if _, err := os.Stat(filepath.Join(root, result.Path)); err != nil {
			t.Fatal(err)
		}
		return result.Path
	}
	first, second, other := upload(8), upload(8), upload(9)
	if first != second || first == other {
		t.Fatalf("paths = %s, %s, %s", first, second, other)
	}
	if files := strings.Fields(names(t, filepath.Join(root, "assets", "source"))); len(files) != 2 {
		t.Fatalf("uploads = %v, want 2", files)
	}
}

func TestSameContent(t *testing.T) {
	dir := t.TempDir()
	block := 256 << 10
	long := bytes.Repeat([]byte("x"), 2*block)
	changed := append(append([]byte(nil), long[:len(long)-1]...), 'y')
	for name, test := range map[string]struct {
		a, b []byte
		want bool
	}{
		"empty": {nil, nil, true}, "equal blocks": {long, long, true},
		"last byte": {long, changed, false}, "longer": {long, long[:block], false},
	} {
		a, b := filepath.Join(dir, "a"), filepath.Join(dir, "b")
		_ = os.WriteFile(a, test.a, 0o644)
		_ = os.WriteFile(b, test.b, 0o644)
		if got, err := sameContent(a, b); got != test.want || err != nil {
			t.Errorf("%s: %v, %v", name, got, err)
		}
	}
}
