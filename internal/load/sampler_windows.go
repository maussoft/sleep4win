//go:build windows

package load

import (
	"errors"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Sampler measures the load. The processor is measured with
// GetSystemTimes, the rest with the performance counters of Windows
// (PDH), under their English names so that they are found in every
// language of Windows.
type Sampler struct {
	query uintptr
	gpu   uintptr // \GPU Engine(*)\Utilization Percentage
	net   uintptr // \Network Interface(*)\Bytes Total/sec
	disk  uintptr // \PhysicalDisk(_Total)\Disk Bytes/sec

	idle, kernel, user uint64 // of the last GetSystemTimes
	first              bool
}

var (
	pdh                      = windows.NewLazySystemDLL("pdh.dll")
	procPdhOpenQuery         = pdh.NewProc("PdhOpenQueryW")
	procPdhAddEnglishCounter = pdh.NewProc("PdhAddEnglishCounterW")
	procPdhCollectQueryData  = pdh.NewProc("PdhCollectQueryData")
	procPdhGetFormattedValue = pdh.NewProc("PdhGetFormattedCounterValue")
	procPdhGetFormattedArray = pdh.NewProc("PdhGetFormattedCounterArrayW")
	procPdhCloseQuery        = pdh.NewProc("PdhCloseQuery")
	procGetSystemTimes       = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetSystemTimes")
	errNoPdh                 = errors.New("the performance counters of Windows are not available")
)

const (
	pdhFmtDouble   = 0x00000200
	pdhFmtNoCap100 = 0x00008000
	pdhMoreData    = 0x800007D2
	pdhCstatusOK   = 0 // PDH_CSTATUS_VALID_DATA
	pdhCstatusNew  = 1 // PDH_CSTATUS_NEW_DATA
)

// NewSampler opens the counters. What does not exist on this computer is
// left out and measured as Unknown.
func NewSampler() *Sampler {
	s := &Sampler{first: true}
	if procPdhOpenQuery.Find() != nil {
		return s
	}
	if r, _, _ := procPdhOpenQuery.Call(0, 0, uintptr(unsafe.Pointer(&s.query))); r != 0 {
		s.query = 0
		return s
	}
	add := func(path string) uintptr {
		var c uintptr
		p, _ := syscall.UTF16PtrFromString(path)
		if r, _, _ := procPdhAddEnglishCounter.Call(s.query, uintptr(unsafe.Pointer(p)), 0, uintptr(unsafe.Pointer(&c))); r != 0 {
			return 0
		}
		return c
	}
	s.gpu = add(`\GPU Engine(*)\Utilization Percentage`)
	s.net = add(`\Network Interface(*)\Bytes Total/sec`)
	s.disk = add(`\PhysicalDisk(_Total)\Disk Bytes/sec`)
	procPdhCollectQueryData.Call(s.query) // a rate needs two collections
	return s
}

// Close closes the counters.
func (s *Sampler) Close() {
	if s.query != 0 {
		procPdhCloseQuery.Call(s.query)
		s.query = 0
	}
}

// Sample measures everything since the last call. The first call only
// starts the measuring: its values are Unknown.
func (s *Sampler) Sample(now time.Time) Sample {
	out := Sample{Time: now}
	for k := range out.Values {
		out.Values[k] = Unknown
	}
	out.Values[CPU] = s.cpu()
	if s.query != 0 {
		if r, _, _ := procPdhCollectQueryData.Call(s.query); r == 0 && !s.first {
			if s.gpu != 0 {
				if values, err := s.array(s.gpu); err == nil {
					out.Values[GPU] = GPUUsage(values)
				}
			}
			if s.net != 0 {
				if values, err := s.array(s.net); err == nil {
					sum := 0.0
					for name, v := range values {
						if !IgnoredInterface(name) && v > 0 {
							sum += v
						}
					}
					out.Values[Network] = sum
				}
			}
			if s.disk != 0 {
				if v, err := s.value(s.disk); err == nil {
					out.Values[Disk] = v
				}
			}
		}
	}
	s.first = false
	return out
}

// cpu is the part of the time since the last call that the processors
// were not idle, in percent.
func (s *Sampler) cpu() float64 {
	var idle, kernel, user windows.Filetime
	if r, _, _ := procGetSystemTimes.Call(uintptr(unsafe.Pointer(&idle)), uintptr(unsafe.Pointer(&kernel)), uintptr(unsafe.Pointer(&user))); r == 0 {
		return Unknown
	}
	ft := func(f windows.Filetime) uint64 { return uint64(f.HighDateTime)<<32 | uint64(f.LowDateTime) }
	i, k, u := ft(idle), ft(kernel), ft(user)
	di, dk, du := i-s.idle, k-s.kernel, u-s.user
	known := s.kernel != 0
	s.idle, s.kernel, s.user = i, k, u
	if !known || dk+du == 0 {
		return Unknown
	}
	// The kernel time includes the idle time.
	busy := float64(dk+du-di) / float64(dk+du) * 100
	return max(0, min(busy, 100))
}

// pdhValue is PDH_FMT_COUNTERVALUE with a double.
type pdhValue struct {
	status uint32
	_      uint32
	value  float64
}

// pdhItem is PDH_FMT_COUNTERVALUE_ITEM_W.
type pdhItem struct {
	name *uint16
	pdhValue
}

func (s *Sampler) value(counter uintptr) (float64, error) {
	var v pdhValue
	if r, _, _ := procPdhGetFormattedValue.Call(counter, pdhFmtDouble|pdhFmtNoCap100, 0, uintptr(unsafe.Pointer(&v))); r != 0 {
		return 0, errNoPdh
	}
	if v.status != pdhCstatusOK && v.status != pdhCstatusNew {
		return 0, errNoPdh
	}
	return v.value, nil
}

// array reads a counter with instances: name to value.
func (s *Sampler) array(counter uintptr) (map[string]float64, error) {
	var size, count uint32
	r, _, _ := procPdhGetFormattedArray.Call(counter, pdhFmtDouble|pdhFmtNoCap100, uintptr(unsafe.Pointer(&size)), uintptr(unsafe.Pointer(&count)), 0)
	if uint32(r) != pdhMoreData {
		if r == 0 { // no instances
			return map[string]float64{}, nil
		}
		return nil, errNoPdh
	}
	// The items come first, the names after them in the same buffer.
	itemSize := unsafe.Sizeof(pdhItem{})
	buf := make([]uintptr, (uintptr(size)+itemSize)/unsafe.Sizeof(uintptr(0))+1)
	r, _, _ = procPdhGetFormattedArray.Call(counter, pdhFmtDouble|pdhFmtNoCap100, uintptr(unsafe.Pointer(&size)), uintptr(unsafe.Pointer(&count)), uintptr(unsafe.Pointer(&buf[0])))
	if r != 0 {
		return nil, errNoPdh
	}
	items := unsafe.Slice((*pdhItem)(unsafe.Pointer(&buf[0])), count)
	out := make(map[string]float64, count)
	for _, it := range items {
		if it.status != pdhCstatusOK && it.status != pdhCstatusNew {
			continue
		}
		out[windows.UTF16PtrToString(it.name)] += it.value
	}
	return out, nil
}
