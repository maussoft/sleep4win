// Package load measures how busy the computer is: the processor, the
// graphics card, the network and the disks. It keeps the measurements of
// the last minutes and tells whether their average is above what the user
// set, which is when sleep4win keeps Windows awake.
//
// The measuring itself is in sampler_windows.go; what is here works on
// any platform and is tested there.
package load

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

// Kind is what is measured.
type Kind int

const (
	CPU     Kind = iota // percent of all processors
	GPU                 // percent of the busiest engine of a graphics card
	Network             // bytes per second, in and out of all interfaces
	Disk                // bytes per second, read and written on all disks
	Kinds               // how many there are
)

// Names are the names of the kinds as the window shows them.
var Names = [Kinds]string{"Processor", "Graphics card", "Network", "Disk"}

// Short names, for the tooltip and the menu.
var Short = [Kinds]string{"CPU", "GPU", "network", "disk"}

// Sample is one measurement of everything. A value below zero is not
// known: the counter does not exist on this computer (Wine has no GPU
// counters, for example), or it is the first measurement.
type Sample struct {
	Time   time.Time
	Values [Kinds]float64
}

// Unknown is the value of what could not be measured.
const Unknown = -1

// Thresholds are the levels above which Windows is kept awake. Zero is
// off. CPU and GPU are percentages, Network and Disk bytes per second.
type Thresholds [Kinds]float64

// Any reports whether a threshold is set.
func (t Thresholds) Any() bool {
	for _, v := range t {
		if v > 0 {
			return true
		}
	}
	return false
}

// History is the measurements of the last minutes, oldest first.
type History struct {
	Keep    time.Duration // how long a sample is kept
	samples []Sample
}

// Add adds a sample and forgets the ones that are too old. A sample from
// before the last one (the clock was set back) starts the history again.
func (h *History) Add(s Sample) {
	if n := len(h.samples); n > 0 && s.Time.Before(h.samples[n-1].Time) {
		h.samples = h.samples[:0]
	}
	h.samples = append(h.samples, s)
	keep := h.Keep
	if keep <= 0 {
		keep = 10 * time.Minute
	}
	cut := 0
	for cut < len(h.samples) && s.Time.Sub(h.samples[cut].Time) > keep {
		cut++
	}
	if cut > 0 {
		h.samples = append(h.samples[:0], h.samples[cut:]...)
	}
}

// Clear forgets everything, as after a sleep: what was busy before is not
// a reason to stay awake after.
func (h *History) Clear() { h.samples = h.samples[:0] }

// Last returns the newest sample.
func (h *History) Last() (Sample, bool) {
	if len(h.samples) == 0 {
		return Sample{}, false
	}
	return h.samples[len(h.samples)-1], true
}

// Samples returns the samples, oldest first. The caller does not change
// them.
func (h *History) Samples() []Sample { return h.samples }

// Average returns the average of a kind over the samples of the last
// span, and whether the samples cover enough of that span to tell: a
// computer that just woke up is not busy because of one high sample.
func (h *History) Average(k Kind, span time.Duration, now time.Time) (float64, bool) {
	var sum float64
	var n int
	var oldest time.Time
	for i := len(h.samples) - 1; i >= 0; i-- {
		s := h.samples[i]
		if now.Sub(s.Time) > span {
			break
		}
		if v := s.Values[k]; v >= 0 {
			sum += v
			n++
			oldest = s.Time
		}
	}
	if n == 0 {
		return 0, false
	}
	// Three quarters of the span, or a minute for a long span, is enough.
	need := min(span*3/4, span-time.Minute)
	need = max(need, span/2)
	return sum / float64(n), now.Sub(oldest) >= need
}

// Busy is what Check found.
type Busy struct {
	Kind    Kind
	Average float64
	Limit   float64
}

// String tells it as the tooltip does: "GPU 87% (above 30%)".
func (b Busy) String() string {
	return fmt.Sprintf("%s %s, above %s", Short[b.Kind], Format(b.Kind, b.Average), Format(b.Kind, b.Limit))
}

// Check tells which kinds are above their threshold on average over the
// span. The busiest one, relative to its threshold, comes first.
func (h *History) Check(t Thresholds, span time.Duration, now time.Time) []Busy {
	var out []Busy
	for k := range Kinds {
		if t[k] <= 0 {
			continue
		}
		if avg, ok := h.Average(k, span, now); ok && avg >= t[k] {
			out = append(out, Busy{k, avg, t[k]})
		}
	}
	// Few entries: a plain insertion sort on avg/limit.
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j].Average/out[j].Limit > out[j-1].Average/out[j-1].Limit; j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

// Format shows a value of a kind: "42%" or "3.2 Mbit/s" or "12 MB/s".
func Format(k Kind, v float64) string {
	if v < 0 {
		return "not available"
	}
	switch k {
	case CPU, GPU:
		return strconv.Itoa(int(math.Round(v))) + "%"
	case Network:
		return FormatRate(v*8, "bit/s")
	default:
		return FormatRate(v, "B/s")
	}
}

// FormatRate shows a rate with k, M or G before the unit.
func FormatRate(v float64, unit string) string {
	prefixes := []string{"", "k", "M", "G", "T"}
	i := 0
	for v >= 1000 && i < len(prefixes)-1 {
		v /= 1000
		i++
	}
	switch {
	case i == 0:
		return strconv.Itoa(int(math.Round(v))) + " " + unit
	case v < 10:
		return strconv.FormatFloat(v, 'f', 1, 64) + " " + prefixes[i] + unit
	default:
		return strconv.Itoa(int(math.Round(v))) + " " + prefixes[i] + unit
	}
}

// Unit is what the user types a threshold in: percent for the processor
// and the graphics card, Mbit/s for the network and MB/s for the disk.
var Unit = [Kinds]string{"%", "%", "Mbit/s", "MB/s"}

// FromUnit converts a number as the user typed it into a threshold.
func FromUnit(k Kind, v float64) float64 {
	switch k {
	case Network:
		return v * 1e6 / 8
	case Disk:
		return v * 1e6
	}
	return v
}

// ToUnit converts a threshold into the number the user sees.
func ToUnit(k Kind, v float64) float64 {
	switch k {
	case Network:
		return v * 8 / 1e6
	case Disk:
		return v / 1e6
	}
	return v
}

// FormatUnit shows a threshold as a number in its unit, without the unit:
// "30", "2.5".
func FormatUnit(k Kind, v float64) string {
	return strconv.FormatFloat(math.Round(ToUnit(k, v)*100)/100, 'f', -1, 64)
}

// ParseUnit reads a number in the unit of a kind; a comma is a decimal
// point too.
func ParseUnit(k Kind, s string) (float64, error) {
	s = strings.TrimSpace(strings.ReplaceAll(s, ",", "."))
	if s == "" {
		return 0, nil
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || v < 0 || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, fmt.Errorf("%q is not a number", s)
	}
	if (k == CPU || k == GPU) && v > 100 {
		return 0, fmt.Errorf("a percentage is at most 100")
	}
	return FromUnit(k, v), nil
}

// GPUInstance is what the name of an instance of the counter
// "\GPU Engine(*)\Utilization Percentage" tells: it looks like
// "pid_1234_luid_0x00000000_0x0000D1A5_phys_0_eng_3_engtype_VideoDecode".
// Engine is the engine of a card, the same for all processes.
func GPUEngine(instance string) (engine string, ok bool) {
	i := strings.Index(instance, "_luid_")
	j := strings.Index(instance, "_engtype_")
	if i < 0 || j < i {
		return "", false
	}
	return instance[i+1 : j], true
}

// GPUUsage adds up the utilisation of the instances per engine, as Task
// Manager does, and returns that of the busiest engine: a card that
// decodes video at full speed is busy, also when its 3D engine is idle.
func GPUUsage(values map[string]float64) float64 {
	engines := map[string]float64{}
	for name, v := range values {
		if e, ok := GPUEngine(name); ok && v > 0 {
			engines[e] += v
		}
	}
	busiest := 0.0
	for _, v := range engines {
		busiest = max(busiest, v)
	}
	return min(busiest, 100)
}

// IgnoredInterface reports whether a network interface of the counter
// "\Network Interface(*)" is counted twice or is not a network: the
// filters and virtual switches of Hyper-V, WSL and VPNs show the same
// traffic as the adapter under them.
func IgnoredInterface(name string) bool {
	n := strings.ToLower(name)
	for _, s := range []string{"loopback", "isatap", "teredo", "6to4", "-wfp ", "qos packet scheduler", "-0000", "filter"} {
		if strings.Contains(n, s) {
			return true
		}
	}
	return false
}
