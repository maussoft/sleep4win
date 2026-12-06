//go:build windows

package admin

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unsafe"

	"github.com/maussoft/sleep4win/internal/power"
	"github.com/maussoft/sleep4win/internal/startup"
	"golang.org/x/sys/windows"
)

// Collect reads what needs an administrator: itself when it is one,
// otherwise through the helper.
func Collect() (Report, error) {
	if power.Elevated() {
		return collect(), nil
	}
	f, err := os.CreateTemp("", "sleep4win-report-*.json")
	if err != nil {
		return Report{}, err
	}
	path := f.Name()
	f.Close()
	defer os.Remove(path)
	if err := Run("report", path); err != nil {
		return Report{}, err
	}
	return ReadReport(path)
}

func collect() Report {
	var r Report
	var err error
	r.Requests, err = power.Requests()
	r.RequestsErr = errText(err)
	r.Overrides, err = power.Overrides()
	r.OverridesErr = errText(err)
	r.Timers, err = power.WakeTimers()
	r.TimersErr = errText(err)
	return r
}

// Do runs a verb with the rights of an administrator: itself when it has
// them, otherwise through the helper.
func Do(verb string, args ...string) error {
	if power.Elevated() {
		return do(append([]string{verb}, args...))
	}
	return Run(verb, args...)
}

// Run starts the helper as administrator and waits for it.
func Run(verb string, args ...string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	params := windows.ComposeCommandLine(append([]string{Flag, verb}, args...))
	info := shellExecuteInfo{
		mask:   0x00000040 | 0x00000400, // SEE_MASK_NOCLOSEPROCESS | SEE_MASK_FLAG_NO_UI
		verb:   windows.StringToUTF16Ptr("runas"),
		file:   windows.StringToUTF16Ptr(exe),
		params: windows.StringToUTF16Ptr(params),
		show:   0, // SW_HIDE
	}
	info.size = uint32(unsafe.Sizeof(info))
	if r, _, e := procShellExecuteExW.Call(uintptr(unsafe.Pointer(&info))); r == 0 {
		if errors.Is(e, windows.ERROR_CANCELLED) {
			return ErrCancelled
		}
		return e
	}
	defer windows.CloseHandle(info.process)
	windows.WaitForSingleObject(info.process, 120_000)
	var code uint32
	if err := windows.GetExitCodeProcess(info.process, &code); err != nil {
		return err
	}
	if code != 0 {
		// The helper wrote why next to the executable's temp file.
		if text, err := os.ReadFile(errorFile(verb)); err == nil && len(text) > 0 {
			os.Remove(errorFile(verb))
			return errors.New(strings.TrimSpace(string(text)))
		}
		return fmt.Errorf("the administrator helper failed (code %d)", code)
	}
	return nil
}

// errorFile is where the helper writes why it failed: in the temporary
// folder of the user, which the helper, started by the same user, shares.
func errorFile(verb string) string {
	return filepath.Join(os.TempDir(), "sleep4win-admin-"+verb+".txt")
}

type shellExecuteInfo struct {
	size      uint32
	mask      uint32
	hwnd      uintptr
	verb      *uint16
	file      *uint16
	params    *uint16
	dir       *uint16
	show      int32
	instApp   uintptr
	idList    uintptr
	class     *uint16
	keyClass  uintptr
	hotKey    uint32
	iconOrMon uintptr
	process   windows.Handle
}

var procShellExecuteExW = windows.NewLazySystemDLL("shell32.dll").NewProc("ShellExecuteExW")

// Main is the helper: it runs the verb in args and returns the exit code.
func Main(args []string) int {
	if len(args) == 0 {
		return 2
	}
	if err := do(args); err != nil {
		os.WriteFile(errorFile(args[0]), []byte(err.Error()), 0o600)
		return 1
	}
	return 0
}

func do(args []string) error {
	verb, rest := args[0], args[1:]
	need := func(n int) error {
		if len(rest) < n {
			return fmt.Errorf("%s: missing arguments", verb)
		}
		return nil
	}
	switch verb {
	case "report":
		if err := need(1); err != nil {
			return err
		}
		return WriteReport(rest[0], collect())
	case "override":
		if err := need(2); err != nil {
			return err
		}
		typ := strings.ToUpper(rest[0])
		switch typ {
		case "PROCESS", "SERVICE", "DRIVER":
		default:
			return fmt.Errorf("override: unknown type %q", rest[0])
		}
		for _, r := range rest[2:] {
			switch r {
			case "DISPLAY", "SYSTEM", "AWAYMODE", "EXECUTION":
			default:
				return fmt.Errorf("override: unknown request %q", r)
			}
		}
		return power.SetOverride(typ, rest[1], rest[2:]...)
	case "wake":
		if err := need(2); err != nil {
			return err
		}
		return power.SetDeviceWake(rest[1], rest[0] == "on")
	case "set":
		if err := need(4); err != nil {
			return err
		}
		s, ok := power.Find(rest[1])
		if !ok {
			return fmt.Errorf("set: unknown setting %q", rest[1])
		}
		ac, err1 := strconv.ParseUint(rest[2], 10, 32)
		dc, err2 := strconv.ParseUint(rest[3], 10, 32)
		if err := errors.Join(err1, err2); err != nil {
			return err
		}
		return power.Write(rest[0], s, uint32(ac), uint32(dc))
	case "task":
		if err := need(1); err != nil {
			return err
		}
		if rest[0] == "on" {
			exe, err := os.Executable()
			if err != nil {
				return err
			}
			return startup.Enable(exe)
		}
		return startup.Disable()
	}
	return fmt.Errorf("unknown verb %q", verb)
}
