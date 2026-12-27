package cmd

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/oae/sensorpanel/pkg/external"
	"github.com/oae/sensorpanel/pkg/management"
)

func startManagement(t *testing.T) *external.Store {
	t.Helper()
	store := external.New()
	t.Setenv("XDG_DATA_HOME", t.TempDir()) // the server cleans up in both
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir()) // the cache is there on macOS
	server, err := management.New(management.Options{Address: "127.0.0.1:0", External: store})
	if err != nil {
		t.Fatal(err)
	}
	if err := server.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = server.Close() })
	externalAddress = strings.TrimPrefix(server.URL(), "http://")
	t.Cleanup(func() { externalAddress = "" })
	return store
}

const cliPush = `{"source":"cli","values":{"office_temp":23.5},
 "events":[{"id":"e1","text":"Agent finished","kind":"agent"}],
 "alerts":[{"id":"a1","title":"Charge the car","priority":3}]}`

func TestExternalPushAndShowThroughTheManagementAPI(t *testing.T) {
	store := startManagement(t)

	var out bytes.Buffer
	externalPushCmd.SetIn(strings.NewReader(cliPush))
	externalPushCmd.SetOut(&out)
	if err := externalPushCmd.RunE(externalPushCmd, nil); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), `"cli"`) {
		t.Fatalf("output = %q", out.String())
	}
	if state := store.State(); state.Values["office_temp"] != 23.5 || len(state.Events) != 1 || len(state.Alerts) != 1 {
		t.Fatalf("state = %+v", state)
	}

	// From a file, "-" meaning stdin is covered above.
	path := filepath.Join(t.TempDir(), "push.json")
	if err := os.WriteFile(path, []byte(`{"source":"file","values":{"pc_power_w":234}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := externalPushCmd.RunE(externalPushCmd, []string{path}); err != nil {
		t.Fatal(err)
	}
	if store.State().Values["pc_power_w"] != 234.0 {
		t.Fatal("file push not applied")
	}

	out.Reset()
	externalShowCmd.SetOut(&out)
	if err := externalShowCmd.RunE(externalShowCmd, nil); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"office_temp": 23.5`, `"alert1_title": "Charge the car"`, `"pc_power_w": 234`, `"Agent finished"`} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("show output lacks %s:\n%s", want, out.String())
		}
	}

	out.Reset()
	externalClearCmd.SetOut(&out)
	if err := externalClearCmd.RunE(externalClearCmd, []string{"cli"}); err != nil {
		t.Fatal(err)
	}
	if state := store.State(); state.Values["office_temp"] != nil || len(state.Events) != 0 || state.Values["pc_power_w"] != 234.0 {
		t.Fatalf("clear removed the wrong data: %+v", state)
	}
}

func TestExternalPushReportsErrors(t *testing.T) {
	startManagement(t)
	externalPushCmd.SetIn(strings.NewReader(`not json`))
	if err := externalPushCmd.RunE(externalPushCmd, nil); err == nil || !strings.Contains(err.Error(), "valid JSON") {
		t.Fatalf("invalid JSON: %v", err)
	}
	externalPushCmd.SetIn(strings.NewReader(`{"source":"bad name!"}`))
	if err := externalPushCmd.RunE(externalPushCmd, nil); err == nil || !strings.Contains(err.Error(), "source must be") {
		t.Fatalf("server validation not shown: %v", err)
	}
	if err := externalPushCmd.RunE(externalPushCmd, []string{filepath.Join(t.TempDir(), "missing.json")}); err == nil {
		t.Fatal("missing file accepted")
	}
	externalAddress = "127.0.0.1:1"
	externalPushCmd.SetIn(strings.NewReader(cliPush))
	if err := externalPushCmd.RunE(externalPushCmd, nil); err == nil || !strings.Contains(err.Error(), "cannot reach the dashboard") {
		t.Fatalf("no dashboard: %v", err)
	}
}
