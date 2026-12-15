package sensors

import (
	"testing"
	"time"
)

func TestFieldType_String(t *testing.T) {
	tests := []struct {
		ft   FieldType
		want string
	}{
		{FieldTypeNumber, "number"},
		{FieldTypeOptionalNumber, "number | undefined"},
		{FieldTypeString, "string"},
		{FieldTypeOptionalString, "string | undefined"},
		{FieldTypeBool, "boolean"},
	}

	for _, tt := range tests {
		if string(tt.ft) != tt.want {
			t.Errorf("FieldType %v: got %q, want %q", tt.ft, string(tt.ft), tt.want)
		}
	}
}

func TestCollectorState(t *testing.T) {
	state := NewCollectorState()

	// Test Set and Get
	state.Set("key1", "value1")
	state.Set("key2", 42)

	v1, ok := state.Get("key1")
	if !ok || v1 != "value1" {
		t.Errorf("Get key1: got %v, ok=%v", v1, ok)
	}

	v2, ok := state.Get("key2")
	if !ok || v2 != 42 {
		t.Errorf("Get key2: got %v, ok=%v", v2, ok)
	}

	// Test missing key
	_, ok = state.Get("missing")
	if ok {
		t.Error("Get missing: expected ok=false")
	}
}

func TestGetTyped(t *testing.T) {
	state := NewCollectorState()
	state.Set("int", 42)
	state.Set("string", "hello")
	state.Set("float", 3.14)

	// Test typed get
	i, ok := GetTyped[int](state, "int")
	if !ok || i != 42 {
		t.Errorf("GetTyped int: got %v, ok=%v", i, ok)
	}

	s, ok := GetTyped[string](state, "string")
	if !ok || s != "hello" {
		t.Errorf("GetTyped string: got %v, ok=%v", s, ok)
	}

	f, ok := GetTyped[float64](state, "float")
	if !ok || f != 3.14 {
		t.Errorf("GetTyped float: got %v, ok=%v", f, ok)
	}

	// Test missing key
	_, ok = GetTyped[int](state, "missing")
	if ok {
		t.Error("GetTyped missing: expected ok=false")
	}

	// Test wrong type
	_, ok = GetTyped[int](state, "string")
	if ok {
		t.Error("GetTyped wrong type: expected ok=false")
	}
}

func TestRegistry(t *testing.T) {
	reg := NewRegistry()

	// Create a mock provider
	mock := &mockProvider{
		meta: SensorMeta{
			ID:          "test_sensor",
			Name:        "Test Sensor",
			Description: "A test sensor",
			Category:    "test",
			Platforms:   []string{"linux"},
		},
		available: true,
	}

	// Register
	reg.Register(mock)

	// Get
	p, ok := reg.Get("test_sensor")
	if !ok {
		t.Fatal("Get: expected to find test_sensor")
	}
	if p.Meta().ID != "test_sensor" {
		t.Errorf("Get: got ID %q, want 'test_sensor'", p.Meta().ID)
	}

	// All
	all := reg.All()
	if len(all) != 1 {
		t.Errorf("All: got %d providers, want 1", len(all))
	}

	// Available
	available := reg.Available()
	if len(available) != 1 {
		t.Errorf("Available: got %d providers, want 1", len(available))
	}

	// IDs
	ids := reg.IDs()
	if len(ids) != 1 || ids[0] != "test_sensor" {
		t.Errorf("IDs: got %v, want ['test_sensor']", ids)
	}

	// Categories
	cats := reg.Categories()
	if len(cats) != 1 || len(cats["test"]) != 1 {
		t.Errorf("Categories: got %v", cats)
	}
}

func TestRegistry_Available(t *testing.T) {
	reg := NewRegistry()

	available := &mockProvider{
		meta:      SensorMeta{ID: "available", Category: "test"},
		available: true,
	}
	unavailable := &mockProvider{
		meta:      SensorMeta{ID: "unavailable", Category: "test"},
		available: false,
	}

	reg.Register(available)
	reg.Register(unavailable)

	avail := reg.Available()
	if len(avail) != 1 {
		t.Errorf("Available: got %d, want 1", len(avail))
	}
	if len(avail) > 0 && avail[0].Meta().ID != "available" {
		t.Errorf("Available: got wrong provider")
	}
}

func TestGlobalRegistry(t *testing.T) {
	// Global registry should be initialized
	reg := GlobalRegistry()
	if reg == nil {
		t.Fatal("GlobalRegistry returned nil")
	}

	// Should return same instance
	reg2 := GlobalRegistry()
	if reg != reg2 {
		t.Error("GlobalRegistry should return same instance")
	}

	// Should have providers registered (from init functions)
	all := reg.All()
	if len(all) == 0 {
		t.Error("GlobalRegistry should have providers from init()")
	}
}

func TestGenerateTypeScriptTypes(t *testing.T) {
	reg := NewRegistry()

	mock := &mockProvider{
		meta: SensorMeta{
			ID:          "test",
			Name:        "Test",
			Description: "Test sensor",
			Category:    "test",
			Fields: []FieldDef{
				{Name: "Value", JSONName: "value", TSName: "value", Type: FieldTypeNumber, Unit: "%", Description: "A value"},
				{Name: "Name", JSONName: "name", TSName: "name", Type: FieldTypeOptionalString, Description: "A name"},
			},
		},
	}

	reg.Register(mock)

	ts := reg.GenerateTypeScriptTypes()

	// Check for interface
	if !contains(ts, "export interface TestData") {
		t.Error("Missing TestData interface")
	}

	// Check for fields
	if !contains(ts, "value: number") {
		t.Error("Missing value field")
	}
	if !contains(ts, "name?: string") {
		t.Error("Missing optional name field")
	}

	// Check for SensorData
	if !contains(ts, "export interface SensorData") {
		t.Error("Missing SensorData interface")
	}
	if !contains(ts, "test?: TestData") {
		t.Error("Missing test field in SensorData")
	}
}

func TestToPascalCase(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{"hello", "Hello"},
		{"hello_world", "HelloWorld"},
		{"nvidia_gpu", "NvidiaGpu"},
		{"amd-gpu", "AmdGpu"},
		{"CPU", "CPU"},
	}

	for _, tt := range tests {
		got := toPascalCase(tt.input)
		if got != tt.want {
			t.Errorf("toPascalCase(%q) = %q, want %q", tt.input, got, tt.want)
		}
	}
}

func TestToCamelCase(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{"hello", "hello"},
		{"hello_world", "helloWorld"},
		{"nvidia_gpu", "nvidiaGpu"},
		{"rx_rate", "rxRate"},
	}

	for _, tt := range tests {
		got := toCamelCase(tt.input)
		if got != tt.want {
			t.Errorf("toCamelCase(%q) = %q, want %q", tt.input, got, tt.want)
		}
	}
}

func TestToSnakeCase(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{"hello", "hello"},
		{"HelloWorld", "hello_world"},
		{"NvidiaGPU", "nvidia_g_p_u"},
		{"CPULoad", "c_p_u_load"},
	}

	for _, tt := range tests {
		got := toSnakeCase(tt.input)
		if got != tt.want {
			t.Errorf("toSnakeCase(%q) = %q, want %q", tt.input, got, tt.want)
		}
	}
}

// mockProvider is a test implementation of Provider
type mockProvider struct {
	meta           SensorMeta
	available      bool
	data           map[string]interface{}
	availableCalls int
	collectCalls   int
}

func (m *mockProvider) Meta() SensorMeta {
	return m.meta
}

func (m *mockProvider) Available() bool {
	m.availableCalls++
	return m.available
}

func (m *mockProvider) Collect(state *CollectorState) map[string]interface{} {
	m.collectCalls++
	return m.data
}

func contains(s, substr string) bool {
	return len(s) >= len(substr) && (s == substr || len(s) > 0 && containsHelper(s, substr))
}

func TestCollectorScheduledCadenceAndDiscoveryCache(t *testing.T) {
	reg := NewRegistry()
	cpu := &mockProvider{
		meta:      SensorMeta{ID: "cpu", Category: "system"},
		available: true,
		data:      map[string]interface{}{"load": float64(42)},
	}
	disk := &mockProvider{
		meta:      SensorMeta{ID: "disk", Category: "storage"},
		available: true,
		data:      map[string]interface{}{"percent": float64(20)},
	}
	reg.Register(cpu)
	reg.Register(disk)
	collector := &Collector{
		registry:          reg,
		state:             NewCollectorState(),
		config:            &Config{},
		lastCollected:     make(map[string]time.Time),
		snapshot:          make(map[string]interface{}),
		discoveryInterval: time.Minute,
	}

	start := time.Unix(100, 0)
	snapshot, collected := collector.CollectScheduled(start, false)
	if !collected || len(snapshot) != 2 {
		t.Fatalf("first collection = (%v, %v), want two sensors and collected", snapshot, collected)
	}
	if cpu.availableCalls != 1 || disk.availableCalls != 1 {
		t.Fatalf("availability calls = cpu:%d disk:%d, want one each", cpu.availableCalls, disk.availableCalls)
	}

	_, collected = collector.CollectScheduled(start.Add(2*time.Second), false)
	if !collected {
		t.Fatal("CPU should be due after two seconds")
	}
	if cpu.collectCalls != 2 || disk.collectCalls != 1 {
		t.Fatalf("collect calls = cpu:%d disk:%d, want 2/1", cpu.collectCalls, disk.collectCalls)
	}
	if cpu.availableCalls != 1 || disk.availableCalls != 1 {
		t.Fatal("provider discovery ran before its cache expired")
	}

	_, _ = collector.CollectScheduled(start.Add(7*time.Second), true)
	if cpu.collectCalls != 3 || disk.collectCalls != 1 {
		t.Fatalf("idle collect calls = cpu:%d disk:%d, want 3/1", cpu.collectCalls, disk.collectCalls)
	}
}

func containsHelper(s, substr string) bool {
	for i := 0; i <= len(s)-len(substr); i++ {
		if s[i:i+len(substr)] == substr {
			return true
		}
	}
	return false
}

func TestIsSensorEnabled(t *testing.T) {
	tests := []struct {
		name            string
		enabledSensors  map[string]bool
		disabledSensors []string
		sensorID        string
		want            bool
	}{
		{
			name:            "nil EnabledSensors enables all",
			enabledSensors:  nil,
			disabledSensors: nil,
			sensorID:        "cpu",
			want:            true,
		},
		{
			name:            "nil EnabledSensors enables unknown sensors",
			enabledSensors:  nil,
			disabledSensors: nil,
			sensorID:        "custom_sensor",
			want:            true,
		},
		{
			name:            "empty map disables all",
			enabledSensors:  map[string]bool{},
			disabledSensors: nil,
			sensorID:        "cpu",
			want:            false,
		},
		{
			name:            "explicit enable",
			enabledSensors:  map[string]bool{"cpu": true, "memory": true},
			disabledSensors: nil,
			sensorID:        "cpu",
			want:            true,
		},
		{
			name:            "explicit disable in map",
			enabledSensors:  map[string]bool{"cpu": false, "memory": true},
			disabledSensors: nil,
			sensorID:        "cpu",
			want:            false,
		},
		{
			name:            "not in map when map provided",
			enabledSensors:  map[string]bool{"memory": true},
			disabledSensors: nil,
			sensorID:        "cpu",
			want:            false,
		},
		{
			name:            "DisabledSensors overrides nil EnabledSensors",
			enabledSensors:  nil,
			disabledSensors: []string{"cpu"},
			sensorID:        "cpu",
			want:            false,
		},
		{
			name:            "DisabledSensors overrides enabled in map",
			enabledSensors:  map[string]bool{"cpu": true, "memory": true},
			disabledSensors: []string{"cpu"},
			sensorID:        "cpu",
			want:            false,
		},
		{
			name:            "sensor not in DisabledSensors",
			enabledSensors:  nil,
			disabledSensors: []string{"network"},
			sensorID:        "cpu",
			want:            true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Create a collector with a fresh registry
			reg := NewRegistry()
			reg.Register(&mockProvider{
				meta:      SensorMeta{ID: tt.sensorID, Category: "test"},
				available: true,
			})

			config := &Config{
				EnabledSensors:  tt.enabledSensors,
				DisabledSensors: tt.disabledSensors,
			}

			c := &Collector{
				registry: reg,
				state:    NewCollectorState(),
				config:   config,
			}

			got := c.isSensorEnabled(tt.sensorID)
			if got != tt.want {
				t.Errorf("isSensorEnabled(%q) = %v, want %v", tt.sensorID, got, tt.want)
			}
		})
	}
}

// A provider the display does not use is collected at the idle cadence until
// somebody takes a snapshot, which may show any reading.
func TestCollectorDemand(t *testing.T) {
	reg := NewRegistry()
	cpu := &mockProvider{meta: SensorMeta{ID: "cpu"}, available: true, data: map[string]interface{}{"load": float64(42)}}
	board := &mockProvider{meta: SensorMeta{ID: "motherboard"}, available: true, data: map[string]interface{}{"cpu_fan": float64(900)}}
	gpu := &mockProvider{meta: SensorMeta{ID: "amd_gpu"}, available: true, data: map[string]interface{}{"load": float64(3)}}
	reg.Register(cpu)
	reg.Register(board)
	reg.Register(gpu)
	collector := &Collector{
		registry: reg, state: NewCollectorState(), config: &Config{},
		lastCollected: make(map[string]time.Time), snapshot: make(map[string]interface{}),
		discoveryInterval: time.Hour,
	}
	state := collector.state
	if !state.Wanted("cpu", "") || !state.Wanted("nvidia_gpu", "fan_speed") {
		t.Fatal("without a demand every reading is wanted")
	}
	collector.SetDemand(map[string]bool{"cpu": true, "cpu.load": true})
	if !state.Wanted("cpu", "") || !state.Wanted("cpu", "load") || state.Wanted("cpu", "temperature") ||
		state.Wanted("motherboard", "") || state.Wanted("nvidia_gpu", "fan_speed") {
		t.Fatal("demand not applied")
	}

	start := time.Unix(1000, 0)
	collector.CollectScheduled(start, false)
	for second := 1; second <= 29; second++ {
		collector.CollectScheduled(start.Add(time.Duration(second)*time.Second), false)
	}
	// 30 collections: cpu every second, the others at the idle cadence.
	if cpu.collectCalls != 30 || gpu.collectCalls != 6 || board.collectCalls != 1 {
		t.Fatalf("collect calls = cpu:%d amd_gpu:%d motherboard:%d, want 30/6/1", cpu.collectCalls, gpu.collectCalls, board.collectCalls)
	}

	// A snapshot is someone looking at everything.
	collector.Snapshot()
	if !state.Wanted("motherboard", "") || !state.Wanted("nvidia_gpu", "fan_speed") {
		t.Fatal("readings are not wanted after a snapshot")
	}
	for second := 30; second <= 39; second++ {
		collector.CollectScheduled(start.Add(time.Duration(second)*time.Second), false)
	}
	if cpu.collectCalls != 40 || gpu.collectCalls != 16 || board.collectCalls != 3 {
		t.Fatalf("watched collect calls = cpu:%d amd_gpu:%d motherboard:%d, want 40/16/3", cpu.collectCalls, gpu.collectCalls, board.collectCalls)
	}
	state.watchedUntil.Store(0)
	if state.Wanted("motherboard", "") {
		t.Fatal("the watch does not end")
	}
	collector.SetDemand(nil)
	if !state.Wanted("motherboard", "") {
		t.Fatal("clearing the demand does not restore the default")
	}
}
