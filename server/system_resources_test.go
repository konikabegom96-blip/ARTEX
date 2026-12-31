package server

import (
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestParseCPUStat(t *testing.T) {
	counter, err := parseCPUStat([]byte("cpu  100 0 50 850 0 0 0 0 0 0\ncpu0 10 0 5 85 0 0 0 0 0 0\n"))
	if err != nil {
		t.Fatal(err)
	}
	if counter.Total != 1000 || counter.Idle != 850 {
		t.Fatalf("counter=%+v, want total=1000 idle=850", counter)
	}
	if _, err := parseCPUStat([]byte("cpu0 1 2 3 4\n")); err == nil {
		t.Fatal("missing aggregate line should fail")
	}
	if _, err := parseCPUStat([]byte("cpu x 0 0 0\n")); err == nil {
		t.Fatal("bad counter should fail")
	}
}

func TestParseMemInfo(t *testing.T) {
	total, available, err := parseMemInfo([]byte("MemTotal: 8192000 kB\nMemFree: 1024000 kB\nMemAvailable: 4096000 kB\n"))
	if err != nil {
		t.Fatal(err)
	}
	if total != 8192000*1024 || available != 4096000*1024 {
		t.Fatalf("total=%d available=%d", total, available)
	}
	total, available, err = parseMemInfo([]byte("MemTotal: 10 kB\nMemFree: 1 kB\nBuffers: 2 kB\nCached: 3 kB\n"))
	if err != nil || total != 10*1024 || available != 6*1024 {
		t.Fatalf("fallback total=%d available=%d err=%v", total, available, err)
	}
	if _, _, err := parseMemInfo([]byte("MemFree: 1 kB\n")); err == nil {
		t.Fatal("missing MemTotal should fail")
	}
}

func TestResourcePercent(t *testing.T) {
	if got := resourcePercent(25, 100); got != 25 {
		t.Fatalf("percentage=%v, want 25", got)
	}
	if got := resourcePercent(150, 100); got != 100 {
		t.Fatalf("clamped percentage=%v, want 100", got)
	}
	if got := resourcePercent(1, 0); got != 0 {
		t.Fatalf("zero-total percentage=%v, want 0", got)
	}
	if got := clampPercent(math.NaN()); got != 0 {
		t.Fatalf("NaN percentage=%v, want 0", got)
	}
}

func TestSystemResourcesEndpoint(t *testing.T) {
	s := &Server{}
	rec := httptest.NewRecorder()
	s.systemResources(rec, httptest.NewRequest(http.MethodGet, "/api/system-resources", nil))
	if rec.Code != 200 {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	var body systemResourceSnapshot
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Runtime.GoVersion == "" || !strings.HasPrefix(body.Runtime.GoVersion, "go") {
		t.Fatalf("go_version=%q", body.Runtime.GoVersion)
	}
	if body.Runtime.CPUs <= 0 || body.Runtime.GOMAXPROCS <= 0 || body.Runtime.Goroutines <= 0 {
		t.Fatalf("runtime counters not populated: %+v", body.Runtime)
	}
	if body.Runtime.UptimeSeconds < 0 {
		t.Fatalf("uptime_seconds=%v", body.Runtime.UptimeSeconds)
	}
	if body.Host.Available {
		for name, pct := range map[string]float64{
			"cpu": body.Host.CPUPercent, "memory": body.Host.MemoryPercent, "disk": body.Host.DiskPercent,
		} {
			if pct < 0 || pct > 100 {
				t.Errorf("%s percent=%v, want 0..100", name, pct)
			}
		}
		if body.Host.MemoryTotalBytes == 0 || body.Host.DiskTotalBytes == 0 {
			t.Fatalf("host totals not populated: %+v", body.Host)
		}
	}
}
