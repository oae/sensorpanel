package management

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/oae/sensorpanel/pkg/config"
	"github.com/oae/sensorpanel/pkg/external"
	"github.com/oae/sensorpanel/pkg/nativerender"
	"github.com/oae/sensorpanel/pkg/paths"
	"github.com/oae/sensorpanel/pkg/theme"
)

func TestManagementRequiresTokenForMutation(t *testing.T) {
	server, err := New(Options{Address: "127.0.0.1:0"})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	server.routes(mux)
	handler := server.securityHeaders(mux)
	request := httptest.NewRequest(http.MethodPut, "http://127.0.0.1/api/v1/config", bytes.NewReader([]byte("{}")))
	request.Host = "127.0.0.1"
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusForbidden)
	}
}

func TestConfigGetReturnsEffectiveRuntimeOverrides(t *testing.T) {
	server, err := New(Options{
		Address: "127.0.0.1:0",
		CurrentConfig: func() *config.Config {
			return &config.Config{Theme: "portrait", Orientation: 90, Brightness: 7, UpdateInterval: 1}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	server.routes(mux)
	request := httptest.NewRequest(http.MethodGet, "/api/v1/config", nil)
	request.Host = "127.0.0.1"
	response := httptest.NewRecorder()
	server.securityHeaders(mux).ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
	}
	var current config.Config
	if err := json.Unmarshal(response.Body.Bytes(), &current); err != nil {
		t.Fatal(err)
	}
	if current.Orientation != 90 || current.Theme != "portrait" {
		t.Fatalf("effective config = %+v", current)
	}
}

func TestThemePreviewUsesV2Renderer(t *testing.T) {
	dataRoot := t.TempDir()
	t.Setenv("XDG_DATA_HOME", dataRoot)
	themeDir := filepath.Join(dataRoot, "sensorpanel", "themes", "preview")
	if err := os.MkdirAll(themeDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(themeDir, "package.json"), []byte(`{"name":"preview","width":100,"height":200}`), 0o644); err != nil {
		t.Fatal(err)
	}
	definition := nativerender.Theme{
		SchemaVersion: 2, Name: "Preview", Layout: "freeform_v2",
		Width: 100, Height: 200, Background: "#000000",
		Text: "#ffffff", Accent: "#00ddff",
		Canvas: &nativerender.Canvas{Width: 100, Height: 200},
		Widgets: []nativerender.Widget{{
			ID: "label", Type: "text", Rect: nativerender.Rect{X: 4, Y: 4, Width: 80, Height: 20},
			Text: "HELLO", Style: nativerender.WidgetStyle{Color: "#ffffff", FontSize: 16},
		}},
	}
	body, _ := json.Marshal(definition)
	if err := os.WriteFile(filepath.Join(themeDir, "native.theme.json"), body, 0o644); err != nil {
		t.Fatal(err)
	}
	server, err := New(Options{Address: "127.0.0.1:0", ActiveTheme: func() string { return "preview" }})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	server.routes(mux)
	request := httptest.NewRequest(http.MethodPost, "/api/v1/theme/preview?name=preview", bytes.NewReader(body))
	request.Host = "127.0.0.1"
	request.Header.Set("X-SensorPanel-Token", server.token)
	response := httptest.NewRecorder()
	server.securityHeaders(mux).ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
	}
	if contentType := response.Header().Get("Content-Type"); contentType != "image/png" {
		t.Fatalf("content type = %q", contentType)
	}
}

func TestCloningV1ThemeMigratesCopyWithoutChangingSource(t *testing.T) {
	dataRoot := t.TempDir()
	t.Setenv("XDG_DATA_HOME", dataRoot)
	source, err := paths.ThemeDir("legacy")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(source, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(source, "package.json"),
		[]byte(`{"name":"legacy","width":462,"height":1920}`), 0o644); err != nil {
		t.Fatal(err)
	}
	legacy := []byte(`{
  "name": "Legacy",
  "layout": "trofeo_vertical_v1",
  "width": 462,
  "height": 1920,
  "accent": "#2de2ff",
  "accent2": "#ff4df3"
}
`)
	nativePath := filepath.Join(source, "native.theme.json")
	if err := os.WriteFile(nativePath, legacy, 0o644); err != nil {
		t.Fatal(err)
	}
	server, err := New(Options{Address: "127.0.0.1:0", ActiveTheme: func() string { return "legacy" }})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	server.routes(mux)
	request := httptest.NewRequest(http.MethodPost, "/api/v1/themes",
		bytes.NewReader([]byte(`{"name":"legacy-v2","clone_from":"legacy"}`)))
	request.Host = "127.0.0.1"
	request.Header.Set("X-SensorPanel-Token", server.token)
	response := httptest.NewRecorder()
	server.securityHeaders(mux).ServeHTTP(response, request)
	if response.Code != http.StatusCreated {
		t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
	}
	unchanged, err := os.ReadFile(nativePath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(unchanged, legacy) {
		t.Fatal("source V1 definition was modified")
	}
	migrated, err := nativerender.Load(filepath.Join(dataRoot, "sensorpanel", "themes", "legacy-v2", "native.theme.json"))
	if err != nil {
		t.Fatal(err)
	}
	if migrated.SchemaVersion != 2 || migrated.Layout != "freeform_v2" {
		t.Fatalf("migrated schema/layout = %d/%q", migrated.SchemaVersion, migrated.Layout)
	}
	if len(migrated.Widgets) < 40 {
		t.Fatalf("migrated widget count = %d, want complete editable layout", len(migrated.Widgets))
	}

	draft, err := json.Marshal(migrated)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(source, "native.theme.draft.json"), draft, 0o644); err != nil {
		t.Fatal(err)
	}
	applyRequest := httptest.NewRequest(http.MethodPost, "/api/v1/theme/apply?name=legacy", nil)
	applyRequest.Host = "127.0.0.1"
	applyRequest.Header.Set("X-SensorPanel-Token", server.token)
	applyResponse := httptest.NewRecorder()
	server.securityHeaders(mux).ServeHTTP(applyResponse, applyRequest)
	if applyResponse.Code != http.StatusConflict {
		t.Fatalf("legacy apply status = %d, want %d", applyResponse.Code, http.StatusConflict)
	}
	unchanged, err = os.ReadFile(nativePath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(unchanged, legacy) {
		t.Fatal("rejected V1 apply changed the source definition")
	}
}

func TestThemeArchiveRoundTripRenamesTheme(t *testing.T) {
	dataRoot := t.TempDir()
	t.Setenv("XDG_DATA_HOME", dataRoot)
	source, err := paths.ThemeDir("source")
	if err != nil {
		t.Fatal(err)
	}
	if err := createStudioTheme(source, "source", 100, 200); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(source, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(source, "assets", "marker.txt"), []byte("asset"), 0o644); err != nil {
		t.Fatal(err)
	}
	server, err := New(Options{Address: "127.0.0.1:0"})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	server.routes(mux)
	handler := server.securityHeaders(mux)

	exportRequest := httptest.NewRequest(http.MethodGet, "http://127.0.0.1/api/v1/themes/export?name=source", nil)
	exportRequest.Host = "127.0.0.1"
	exportResponse := httptest.NewRecorder()
	handler.ServeHTTP(exportResponse, exportRequest)
	if exportResponse.Code != http.StatusOK {
		t.Fatalf("export status = %d, body = %s", exportResponse.Code, exportResponse.Body.String())
	}

	var upload bytes.Buffer
	writer := multipart.NewWriter(&upload)
	part, err := writer.CreateFormFile("file", "source.zip")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(exportResponse.Body.Bytes()); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	importRequest := httptest.NewRequest(http.MethodPost, "http://127.0.0.1/api/v1/themes/import?name=copy", &upload)
	importRequest.Host = "127.0.0.1"
	importRequest.Header.Set("Content-Type", writer.FormDataContentType())
	importRequest.Header.Set("X-SensorPanel-Token", server.token)
	importResponse := httptest.NewRecorder()
	handler.ServeHTTP(importResponse, importRequest)
	if importResponse.Code != http.StatusCreated {
		t.Fatalf("import status = %d, body = %s", importResponse.Code, importResponse.Body.String())
	}
	imported, err := theme.Load("copy")
	if err != nil {
		t.Fatal(err)
	}
	if imported.Metadata.Name != "copy" {
		t.Fatalf("metadata name = %q", imported.Metadata.Name)
	}
	data, err := os.ReadFile(imported.NativePath())
	if err != nil {
		t.Fatal(err)
	}
	var definition nativerender.Theme
	if err := json.Unmarshal(data, &definition); err != nil {
		t.Fatal(err)
	}
	if definition.Name != "copy" {
		t.Fatalf("native name = %q", definition.Name)
	}
	if _, err := os.Stat(filepath.Join(imported.Path, "assets", "marker.txt")); err != nil {
		t.Fatal(err)
	}
}

func TestUploadRejectsInvalidImageContent(t *testing.T) {
	dataRoot := t.TempDir()
	t.Setenv("XDG_DATA_HOME", dataRoot)
	root, err := paths.ThemeDir("upload")
	if err != nil {
		t.Fatal(err)
	}
	if err := createStudioTheme(root, "upload", 100, 200); err != nil {
		t.Fatal(err)
	}
	server, err := New(Options{Address: "127.0.0.1:0"})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	server.routes(mux)

	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile("file", "not-an-image.png")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = part.Write([]byte("plain text"))
	_ = writer.Close()
	request := httptest.NewRequest(http.MethodPost, "http://127.0.0.1/api/v1/assets/upload?name=upload&type=image", &body)
	request.Host = "127.0.0.1"
	request.Header.Set("Content-Type", writer.FormDataContentType())
	request.Header.Set("X-SensorPanel-Token", server.token)
	response := httptest.NewRecorder()
	server.securityHeaders(mux).ServeHTTP(response, request)
	if response.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
	}
	entries, err := os.ReadDir(filepath.Join(root, "assets", "source"))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("invalid upload left %d files", len(entries))
	}
}

func externalTestServer(t *testing.T, store *external.Store) (http.Handler, string) {
	t.Helper()
	server, err := New(Options{
		Address:  "127.0.0.1:0",
		External: store,
		Activity: func() map[string]interface{} {
			return map[string]interface{}{"idle": true, "away_for": "5 min"}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	server.routes(mux)
	return server.securityHeaders(mux), server.token
}

func externalCall(handler http.Handler, method, target, body, token string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, "http://127.0.0.1"+target, bytes.NewReader([]byte(body)))
	request.Host = "127.0.0.1"
	if token != "" {
		request.Header.Set("X-SensorPanel-Token", token)
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return response
}

func TestExternalEndpointPushShowAndClear(t *testing.T) {
	store := external.New()
	// The event below has a date; a day later the store would drop it.
	store.SetClock(func() time.Time { return time.Date(2026, 12, 15, 20, 30, 0, 0, time.FixedZone("", 3*3600)) })
	handler, token := externalTestServer(t, store)
	body := `{"source":"feeder","ttl_seconds":120,
	  "values":{"office_temp":24.1,"agents_text":"1 agent waiting for input","agents_waiting":1},
	  "events":[{"id":"agent-123","at":"2026-12-15T20:11:00+03:00","text":"Agent finished","kind":"agent"}],
	  "alerts":[{"id":"charge-car","title":"Charge the car","detail":"26% left","kind":"car","priority":10}]}`

	if response := externalCall(handler, http.MethodPost, "/api/v1/external", body, ""); response.Code != http.StatusForbidden {
		t.Fatalf("push without a token = %d", response.Code)
	}
	if response := externalCall(handler, http.MethodDelete, "/api/v1/external?source=feeder", "", ""); response.Code != http.StatusForbidden {
		t.Fatalf("delete without a token = %d", response.Code)
	}
	if response := externalCall(handler, http.MethodPost, "/api/v1/external", body, token); response.Code != http.StatusOK {
		t.Fatalf("push = %d %s", response.Code, response.Body.String())
	}

	response := externalCall(handler, http.MethodGet, "/api/v1/external", "", "")
	if response.Code != http.StatusOK {
		t.Fatalf("show = %d", response.Code)
	}
	var state struct {
		Values   map[string]interface{}            `json:"values"`
		Events   []map[string]interface{}          `json:"events"`
		Alerts   []map[string]interface{}          `json:"alerts"`
		Sources  map[string]map[string]interface{} `json:"sources"`
		Provider map[string]interface{}            `json:"provider"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &state); err != nil {
		t.Fatal(err)
	}
	if state.Values["office_temp"] != 24.1 || len(state.Events) != 1 || state.Events[0]["id"] != "agent-123" ||
		len(state.Alerts) != 1 || state.Alerts[0]["title"] != "Charge the car" ||
		state.Sources["feeder"]["ttl_seconds"] != 120.0 || state.Provider["alert_count"] != 1.0 ||
		state.Provider["alert1_title"] != "Charge the car" {
		t.Fatalf("state = %s", response.Body.String())
	}

	if response := externalCall(handler, http.MethodDelete, "/api/v1/external?source=feeder", "", token); response.Code != http.StatusOK ||
		!bytes.Contains(response.Body.Bytes(), []byte(`"cleared":true`)) {
		t.Fatalf("delete = %d %s", response.Code, response.Body.String())
	}
	if response := externalCall(handler, http.MethodDelete, "/api/v1/external", "", token); response.Code != http.StatusBadRequest {
		t.Fatalf("delete without a source = %d", response.Code)
	}
	if state := store.State(); len(state.Sources) != 0 || len(state.Events) != 0 {
		t.Fatalf("source not cleared: %+v", state)
	}
}

func TestExternalEndpointRejectsBadPushes(t *testing.T) {
	handler, token := externalTestServer(t, external.New())
	for name, body := range map[string]string{
		"not json":      `{`,
		"unknown field": `{"source":"a","bogus":1}`,
		"no source":     `{"values":{"x":1}}`,
		"nested value":  `{"source":"a","values":{"x":{"y":1}}}`,
		"event no id":   `{"source":"a","events":[{"text":"x"}]}`,
		"bad time":      `{"source":"a","events":[{"id":"1","at":"yesterday","text":"x"}]}`,
		"negative ttl":  `{"source":"a","ttl_seconds":-1}`,
	} {
		if response := externalCall(handler, http.MethodPost, "/api/v1/external", body, token); response.Code != http.StatusBadRequest {
			t.Errorf("%s: status %d, want 400 (%s)", name, response.Code, response.Body.String())
		}
	}
	if response := externalCall(handler, http.MethodPut, "/api/v1/external", "{}", token); response.Code != http.StatusMethodNotAllowed {
		t.Errorf("PUT = %d", response.Code)
	}
}

func TestExternalEndpointNeedsAStore(t *testing.T) {
	server, err := New(Options{Address: "127.0.0.1:0"})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	server.routes(mux)
	response := externalCall(server.securityHeaders(mux), http.MethodGet, "/api/v1/external", "", "")
	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d", response.Code)
	}
}

func TestSnapshotIncludesExternalAndActivityProviders(t *testing.T) {
	store := external.New()
	if err := store.Push(external.Push{Source: "a", Values: map[string]interface{}{"office_temp": 21.0}}); err != nil {
		t.Fatal(err)
	}
	server, err := New(Options{
		Address: "127.0.0.1:0", External: store,
		Activity: func() map[string]interface{} { return map[string]interface{}{"idle": false} },
	})
	if err != nil {
		t.Fatal(err)
	}
	snapshot := server.snapshot()
	if provider, ok := snapshot["external"].(map[string]interface{}); !ok || provider["office_temp"] != 21.0 {
		t.Fatalf("external provider = %v", snapshot["external"])
	}
	if provider, ok := snapshot["activity"].(map[string]interface{}); !ok || provider["idle"] != false {
		t.Fatalf("activity provider = %v", snapshot["activity"])
	}
}
