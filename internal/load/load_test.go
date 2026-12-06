package load

import (
	"testing"
	"time"
)

func TestAverageNeedsEnoughHistory(t *testing.T) {
	var h History
	start := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	h.Add(Sample{Time: start, Values: [Kinds]float64{90, Unknown, 0, 0}})
	if _, ok := h.Average(CPU, 2*time.Minute, start); ok {
		t.Fatal("one sample should not be enough")
	}
	for i := 1; i <= 120; i++ {
		h.Add(Sample{Time: start.Add(time.Duration(i) * time.Second), Values: [Kinds]float64{50, Unknown, 1e6, 0}})
	}
	now := start.Add(120 * time.Second)
	avg, ok := h.Average(CPU, 2*time.Minute, now)
	if !ok || avg < 50 || avg > 51 {
		t.Fatalf("avg = %v, %v", avg, ok)
	}
	if _, ok := h.Average(GPU, 2*time.Minute, now); ok {
		t.Fatal("unknown values should give no average")
	}
}

func TestCheckOrdersByRatio(t *testing.T) {
	h := History{Keep: time.Hour}
	start := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	for i := 0; i <= 60; i++ {
		h.Add(Sample{Time: start.Add(time.Duration(i) * time.Second), Values: [Kinds]float64{40, 90, 200_000, 0}})
	}
	busy := h.Check(Thresholds{30, 30, 125_000, 0}, time.Minute, start.Add(time.Minute))
	if len(busy) != 3 || busy[0].Kind != GPU || busy[1].Kind != Network || busy[2].Kind != CPU {
		t.Fatalf("busy = %+v", busy)
	}
	if got := busy[0].String(); got != "GPU 90%, above 30%" {
		t.Errorf("String = %q", got)
	}
}

func TestHistoryForgets(t *testing.T) {
	h := History{Keep: time.Minute}
	start := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	for i := range 300 {
		h.Add(Sample{Time: start.Add(time.Duration(i) * time.Second)})
	}
	if n := len(h.Samples()); n != 61 {
		t.Fatalf("kept %d samples", n)
	}
	h.Add(Sample{Time: start}) // clock set back
	if n := len(h.Samples()); n != 1 {
		t.Fatalf("kept %d samples after the clock went back", n)
	}
}

func TestGPUUsage(t *testing.T) {
	values := map[string]float64{
		"pid_100_luid_0x00000000_0x0000D1A5_phys_0_eng_0_engtype_3D":          30,
		"pid_200_luid_0x00000000_0x0000D1A5_phys_0_eng_0_engtype_3D":          25,
		"pid_200_luid_0x00000000_0x0000D1A5_phys_0_eng_3_engtype_VideoDecode": 40,
		"pid_300_luid_0x00000000_0x0000AAAA_phys_0_eng_1_engtype_Compute_0":   80,
		"garbage": 99,
	}
	if got := GPUUsage(values); got != 80 {
		t.Fatalf("GPUUsage = %v", got)
	}
	values["pid_300_luid_0x00000000_0x0000AAAA_phys_0_eng_1_engtype_Compute_0"] = 10
	if got := GPUUsage(values); got != 55 {
		t.Fatalf("GPUUsage = %v", got)
	}
}

func TestFormat(t *testing.T) {
	for _, tc := range []struct {
		k    Kind
		v    float64
		want string
	}{
		{CPU, 42.4, "42%"},
		{Network, 125_000, "1.0 Mbit/s"},
		{Network, 50, "400 bit/s"},
		{Disk, 12_500_000, "13 MB/s"},
		{GPU, Unknown, "not available"},
	} {
		if got := Format(tc.k, tc.v); got != tc.want {
			t.Errorf("Format(%v, %v) = %q, want %q", tc.k, tc.v, got, tc.want)
		}
	}
}

func TestUnits(t *testing.T) {
	v, err := ParseUnit(Network, "2,5")
	if err != nil || v != 312_500 {
		t.Fatalf("ParseUnit = %v, %v", v, err)
	}
	if FormatUnit(Network, v) != "2.5" {
		t.Errorf("FormatUnit = %q", FormatUnit(Network, v))
	}
	if _, err := ParseUnit(CPU, "120"); err == nil {
		t.Error("120% accepted")
	}
	if _, err := ParseUnit(Disk, "x"); err == nil {
		t.Error("x accepted")
	}
}

func TestIgnoredInterface(t *testing.T) {
	if IgnoredInterface("Intel[R] Ethernet Connection I219-V") {
		t.Error("ethernet ignored")
	}
	if !IgnoredInterface("Intel[R] Ethernet Connection I219-V-WFP 802.3 MAC Layer LightWeight Filter-0000") {
		t.Error("filter counted")
	}
}
