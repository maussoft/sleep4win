//go:build windows

package power

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	powrprof = windows.NewLazySystemDLL("powrprof.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")
	user32   = windows.NewLazySystemDLL("user32.dll")

	procCallNtPowerInformation = powrprof.NewProc("CallNtPowerInformation")
	procPowerGetActiveScheme   = powrprof.NewProc("PowerGetActiveScheme")
	procPowerSetActiveScheme   = powrprof.NewProc("PowerSetActiveScheme")
	procPowerReadFriendlyName  = powrprof.NewProc("PowerReadFriendlyName")
	procPowerReadACValueIndex  = powrprof.NewProc("PowerReadACValueIndex")
	procPowerReadDCValueIndex  = powrprof.NewProc("PowerReadDCValueIndex")
	procPowerWriteACValueIndex = powrprof.NewProc("PowerWriteACValueIndex")
	procPowerWriteDCValueIndex = powrprof.NewProc("PowerWriteDCValueIndex")
	procPowerEnumerate         = powrprof.NewProc("PowerEnumerate")

	procGetSystemPowerStatus = kernel32.NewProc("GetSystemPowerStatus")
	procPowerCreateRequest   = kernel32.NewProc("PowerCreateRequest")
	procPowerSetRequest      = kernel32.NewProc("PowerSetRequest")
	procPowerClearRequest    = kernel32.NewProc("PowerClearRequest")
	procGetTickCount64       = kernel32.NewProc("GetTickCount64")
	procMultiByteToWideChar  = kernel32.NewProc("MultiByteToWideChar")

	procGetLastInputInfo = user32.NewProc("GetLastInputInfo")
)

// Execution state flags.
const (
	esSystemRequired  = 0x00000001
	esDisplayRequired = 0x00000002
	esAwayModeReq     = 0x00000040
)

// Status is what is read every second.
type Status struct {
	Idle            time.Duration // since the last input
	OnAC            bool
	HasBattery      bool
	BatteryPercent  int // -1 when not known
	SystemRequired  bool
	DisplayRequired bool
	AwayMode        bool
}

// ReadStatus reads the input, the power source and the execution state.
func ReadStatus() Status {
	s := Status{OnAC: true, BatteryPercent: -1}
	type lastInput struct{ size, time uint32 }
	li := lastInput{size: 8}
	if r, _, _ := procGetLastInputInfo.Call(uintptr(unsafe.Pointer(&li))); r != 0 {
		// GetLastInputInfo has the 32-bit tick count, which wraps after
		// 49 days: compare in 32 bits.
		ticks, _, _ := procGetTickCount64.Call()
		s.Idle = time.Duration(uint32(ticks)-li.time) * time.Millisecond
	}
	var ps struct {
		acLine, flag, percent, saver uint8
		life, full                   uint32
	}
	if r, _, _ := procGetSystemPowerStatus.Call(uintptr(unsafe.Pointer(&ps))); r != 0 {
		s.OnAC = ps.acLine != 0 // 1 online, 255 unknown: a desktop
		s.HasBattery = ps.flag&128 == 0 && ps.flag != 255
		if ps.percent <= 100 {
			s.BatteryPercent = int(ps.percent)
		}
	}
	var state uint32
	if r, _, _ := procCallNtPowerInformation.Call(16, 0, 0, uintptr(unsafe.Pointer(&state)), 4); r == 0 { // SystemExecutionState
		s.SystemRequired = state&esSystemRequired != 0
		s.DisplayRequired = state&esDisplayRequired != 0
		s.AwayMode = state&esAwayModeReq != 0
	}
	return s
}

func parseGUID(s string) (windows.GUID, error) {
	return windows.GUIDFromString("{" + strings.Trim(s, "{}") + "}")
}

func guidString(g windows.GUID) string {
	return strings.ToLower(strings.Trim(g.String(), "{}"))
}

// ActivePlan returns the active power plan.
func ActivePlan() (Plan, error) {
	var p *windows.GUID
	if r, _, _ := procPowerGetActiveScheme.Call(0, uintptr(unsafe.Pointer(&p))); r != 0 {
		return Plan{}, syscall.Errno(r)
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(p)))
	g := *p
	return Plan{GUID: guidString(g), Name: friendlyName(&g)}, nil
}

func friendlyName(scheme *windows.GUID) string {
	var size uint32
	procPowerReadFriendlyName.Call(0, uintptr(unsafe.Pointer(scheme)), 0, 0, 0, uintptr(unsafe.Pointer(&size)))
	if size == 0 {
		return ""
	}
	buf := make([]uint16, size/2+1)
	if r, _, _ := procPowerReadFriendlyName.Call(0, uintptr(unsafe.Pointer(scheme)), 0, 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size))); r != 0 {
		return ""
	}
	return windows.UTF16ToString(buf)
}

// Plans returns the power plans of the computer.
func Plans() []Plan {
	var out []Plan
	for i := uint32(0); i < 64; i++ {
		var g windows.GUID
		size := uint32(unsafe.Sizeof(g))
		if r, _, _ := procPowerEnumerate.Call(0, 0, 0, 16, uintptr(i), uintptr(unsafe.Pointer(&g)), uintptr(unsafe.Pointer(&size))); r != 0 { // ACCESS_SCHEME
			break
		}
		out = append(out, Plan{GUID: guidString(g), Name: friendlyName(&g)})
	}
	return out
}

// SetActivePlan makes a plan the active one.
func SetActivePlan(guid string) error {
	g, err := parseGUID(guid)
	if err != nil {
		return err
	}
	if r, _, _ := procPowerSetActiveScheme.Call(0, uintptr(unsafe.Pointer(&g))); r != 0 {
		return syscall.Errno(r)
	}
	return nil
}

// Read reads the AC and DC value of a setting in a plan.
func Read(plan string, s Setting) Value {
	scheme, err1 := parseGUID(plan)
	sub, err2 := parseGUID(s.Subgroup)
	set, err3 := parseGUID(s.GUID)
	if err := errors.Join(err1, err2, err3); err != nil {
		return Value{Err: err}
	}
	var v Value
	for _, x := range []struct {
		proc *windows.LazyProc
		out  *uint32
	}{{procPowerReadACValueIndex, &v.AC}, {procPowerReadDCValueIndex, &v.DC}} {
		if r, _, _ := x.proc.Call(0, uintptr(unsafe.Pointer(&scheme)), uintptr(unsafe.Pointer(&sub)), uintptr(unsafe.Pointer(&set)), uintptr(unsafe.Pointer(x.out))); r != 0 {
			return Value{Err: syscall.Errno(r)}
		}
	}
	return v
}

// ReadAll reads all settings of a plan, by key.
func ReadAll(plan string) map[string]Value {
	out := map[string]Value{}
	for _, s := range Settings {
		out[s.Key] = Read(plan, s)
	}
	return out
}

// Write changes the AC and DC value of a setting in a plan, and applies
// the plan when it is the active one. Some plans can only be changed by
// an administrator: IsAccessDenied tells.
func Write(plan string, s Setting, ac, dc uint32) error {
	scheme, err1 := parseGUID(plan)
	sub, err2 := parseGUID(s.Subgroup)
	set, err3 := parseGUID(s.GUID)
	if err := errors.Join(err1, err2, err3); err != nil {
		return err
	}
	if r, _, _ := procPowerWriteACValueIndex.Call(0, uintptr(unsafe.Pointer(&scheme)), uintptr(unsafe.Pointer(&sub)), uintptr(unsafe.Pointer(&set)), uintptr(ac)); r != 0 {
		return syscall.Errno(r)
	}
	if r, _, _ := procPowerWriteDCValueIndex.Call(0, uintptr(unsafe.Pointer(&scheme)), uintptr(unsafe.Pointer(&sub)), uintptr(unsafe.Pointer(&set)), uintptr(dc)); r != 0 {
		return syscall.Errno(r)
	}
	// A plan that is changed is only in effect after it is made active.
	if active, err := ActivePlan(); err == nil && active.GUID == guidString(scheme) {
		return SetActivePlan(active.GUID)
	}
	return nil
}

// IsAccessDenied reports whether an error is for want of the rights of an
// administrator.
func IsAccessDenied(err error) bool {
	return errors.Is(err, windows.ERROR_ACCESS_DENIED) || errors.Is(err, ErrNeedsAdmin)
}

// ErrNeedsAdmin is what powercfg says without the rights it needs.
var ErrNeedsAdmin = errors.New("this needs the rights of an administrator")

// Elevated reports whether this program runs with the rights of an
// administrator.
func Elevated() bool { return windows.GetCurrentProcessToken().IsElevated() }

// Powercfg runs powercfg.exe without a window and returns its output.
func Powercfg(args ...string) (string, error) {
	return system(15*time.Second, "powercfg.exe", args...)
}

// system runs a program of Windows without a window and returns its
// output, in the code page of the console converted to UTF-8.
func system(timeout time.Duration, name string, args ...string) (string, error) {
	dir, err := windows.GetSystemDirectory()
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, filepath.Join(dir, name), args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err = cmd.Run()
	text := oemToUTF8(stdout.Bytes())
	if err != nil {
		msg := strings.TrimSpace(text + "\n" + oemToUTF8(stderr.Bytes()))
		// powercfg exits with 1 and tells in its output that it needs an
		// administrator, in the language of Windows. Access denied is
		// the code it uses for that.
		var exit *exec.ExitError
		if errors.As(err, &exit) && !Elevated() && (strings.Contains(strings.ToLower(msg), "administra") || exit.ExitCode() == 5) {
			return text, fmt.Errorf("%w: %s", ErrNeedsAdmin, firstLine(msg))
		}
		if msg != "" {
			return text, fmt.Errorf("%s: %s", name, firstLine(msg))
		}
		return text, err
	}
	return text, nil
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexAny(s, "\r\n"); i >= 0 {
		return s[:i]
	}
	return s
}

// oemToUTF8 converts what a console program wrote, in the OEM code page,
// to UTF-8.
func oemToUTF8(b []byte) string {
	if len(b) == 0 {
		return ""
	}
	ascii := true
	for _, c := range b {
		if c >= 0x80 {
			ascii = false
			break
		}
	}
	if ascii {
		return string(b)
	}
	n, _, _ := procMultiByteToWideChar.Call(1, 0, uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)), 0, 0) // CP_OEMCP
	if n == 0 {
		return string(b)
	}
	w := make([]uint16, n)
	procMultiByteToWideChar.Call(1, 0, uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)), uintptr(unsafe.Pointer(&w[0])), n)
	return windows.UTF16ToString(w)
}

// Requests reads the power requests: powercfg /requests, which needs an
// administrator.
func Requests() ([]Request, error) {
	out, err := Powercfg("/requests")
	if err != nil {
		return nil, err
	}
	return ParseRequests(out), nil
}

// Overrides reads the requests that Windows ignores. It needs an
// administrator.
func Overrides() ([]Override, error) {
	out, err := Powercfg("/requestsoverride")
	if err != nil {
		return nil, err
	}
	return ParseOverrides(out), nil
}

// SetOverride makes Windows ignore requests of a program, service or
// driver; without requests it stops ignoring them. It needs an
// administrator.
func SetOverride(typ, name string, requests ...string) error {
	_, err := Powercfg(append([]string{"/requestsoverride", typ, name}, requests...)...)
	return err
}

// WakeTimers reads the timers that will wake the computer. It needs an
// administrator.
func WakeTimers() ([]WakeTimer, error) {
	out, err := Powercfg("/waketimers")
	if err != nil {
		return nil, err
	}
	return ParseWakeTimers(out), nil
}

// WakeDevices lists the devices that may wake the computer.
func WakeDevices() ([]string, error) {
	out, err := Powercfg("/devicequery", "wake_armed")
	if err != nil {
		return nil, err
	}
	return ParseDevices(out), nil
}

// SetDeviceWake allows or stops a device to wake the computer. It needs
// an administrator.
func SetDeviceWake(device string, on bool) error {
	arg := "/devicedisablewake"
	if on {
		arg = "/deviceenablewake"
	}
	_, err := Powercfg(arg, device)
	return err
}

// SleepStates reads the sleep states of the computer: powercfg /a.
func SleepStates() ([]SleepState, error) {
	out, err := Powercfg("/a")
	if err != nil && out == "" {
		return nil, err
	}
	return ParseSleepStates(out), nil
}

// History reads the events of sleeping and waking of a number of days,
// newest first. The System log is readable without the rights of an
// administrator.
func History(days int) ([]Entry, error) {
	out, err := system(30*time.Second, "wevtutil.exe", "qe", "System", "/q:"+EventQuery(days), "/f:RenderedXml", "/rd:true", "/c:2000")
	if err != nil {
		return nil, err
	}
	// wevtutil writes UTF-8 XML when its output is a pipe.
	events, err := ParseEvents([]byte(out))
	var list []Entry
	for _, e := range events {
		if en, ok := Describe(e); ok {
			list = append(list, en)
		}
	}
	return list, err
}

// KeepAwake is a power request of sleep4win: it shows in powercfg
// /requests with its reason, so that whoever looks there sees why.
type KeepAwake struct {
	h       windows.Handle
	reason  string
	display bool
}

// reasonContext is REASON_CONTEXT with a simple string.
type reasonContext struct {
	version uint32
	flags   uint32
	text    *uint16
}

// Set keeps Windows awake, and with display the display on too, for a
// reason. An empty reason lets Windows sleep again. A new reason needs a
// new request: the old one is cleared after the new one is set, so that
// there is no moment without one.
func (k *KeepAwake) Set(reason string, display bool) error {
	if reason == k.reason && display == k.display && (reason != "" || k.h == 0) {
		return nil
	}
	old := k.h
	oldDisplay := k.display
	k.h, k.reason, k.display = 0, "", false
	if reason != "" {
		text, _ := syscall.UTF16PtrFromString("sleep4win: " + reason)
		rc := reasonContext{version: 0, flags: 1, text: text} // POWER_REQUEST_CONTEXT_SIMPLE_STRING
		h, _, e := procPowerCreateRequest.Call(uintptr(unsafe.Pointer(&rc)))
		if windows.Handle(h) == windows.InvalidHandle || h == 0 {
			k.h, k.reason, k.display = old, "", oldDisplay // still set; replaced next time
			return e
		}
		k.h, k.reason, k.display = windows.Handle(h), reason, display
		procPowerSetRequest.Call(h, 1) // PowerRequestSystemRequired
		if display {
			procPowerSetRequest.Call(h, 0) // PowerRequestDisplayRequired
		}
	}
	if old != 0 {
		procPowerClearRequest.Call(uintptr(old), 1)
		if oldDisplay {
			procPowerClearRequest.Call(uintptr(old), 0)
		}
		windows.CloseHandle(old)
	}
	return nil
}

// Reason is what the request tells, "" when there is none.
func (k *KeepAwake) Reason() string { return k.reason }

// Display reports whether it keeps the display on.
func (k *KeepAwake) Display() bool { return k.display }

// Clear lets Windows sleep again.
func (k *KeepAwake) Clear() { k.Set("", false) }

// Uptime is the time since Windows started, without sleep: what Windows
// counts its interrupt time in.
func Uptime() time.Duration {
	t, _, _ := procGetTickCount64.Call()
	return time.Duration(t) * time.Millisecond
}
