// Command sleep4win shows when and why Windows sleeps, and keeps it awake
// while the computer is busy: the window, and its icon in the
// notification area.
//
//	sleep4win [--autostart] [--demo]
//	sleep4win --admin <verb> <arguments>
//
// --autostart is how Windows starts it when the user signs in: only the
// icon is shown, and it does not stay when that is switched off in its
// settings. --demo shows made-up data, for a screenshot, and changes
// nothing. --admin is the helper that sleep4win starts with the rights of
// an administrator for what needs them, see the admin package.
//
// It is built with -ldflags -H=windowsgui: a program with a window, which
// Windows gives no console.
package main

import (
	"errors"
	"fmt"
	"os"
	"runtime"
	"runtime/debug"
	"strings"
	"time"

	"github.com/maussoft/sleep4win/internal/admin"
	"github.com/maussoft/sleep4win/internal/config"
	"github.com/maussoft/sleep4win/internal/diag"
	"github.com/maussoft/sleep4win/internal/power"
	"github.com/maussoft/sleep4win/internal/startup"
	"github.com/maussoft/sleep4win/internal/ui"
	"github.com/maussoft/sleep4win/internal/update"
	"github.com/rodrigocfd/windigo/co"
	wui "github.com/rodrigocfd/windigo/ui"
	"github.com/rodrigocfd/windigo/win"
	"golang.org/x/sys/windows"
)

const appName = "sleep4win"

// version is set at build time by release.sh (-ldflags -X main.version=...).
var version = "dev"

func main() {
	args := os.Args[1:]
	if len(args) > 0 && strings.EqualFold(args[0], admin.Flag) {
		os.Exit(admin.Main(args[1:]))
	}
	var opts ui.Options
	for _, arg := range args {
		switch strings.ToLower(arg) {
		case startup.Flag, "-autostart", "/autostart":
			opts.Autostart = true
		case "--restarted":
			opts.Restarted = true
		case "--demo", "-demo", "/demo":
			opts.Demo = true
		default:
			wui.MsgError(nil, appName, "Unknown argument", arg+"\n\nUsage: sleep4win [--autostart] [--demo]")
			os.Exit(2)
		}
	}
	diag.Exit(run(opts))
}

func run(opts ui.Options) int {
	if !opts.Demo {
		if opts.Autostart {
			dir, _ := config.Dir()
			cfg, _ := config.Load(dir)
			if !cfg.Autostart {
				return 0
			}
			// The scheduled task starts it as administrator: the start of
			// the Run key leaves it to that one.
			if !power.Elevated() && startup.Enabled() {
				return 0
			}
		}
		if opts.Restarted {
			// The one that started this one is closing.
			for i := 0; i < 40 && ui.ShowRunning(false); i++ {
				time.Sleep(250 * time.Millisecond)
			}
		}
		if ui.ShowRunning(!opts.Autostart) {
			return 0
		}
		// Two that start at the same moment: the second waits for the
		// window of the first.
		if _, err := windows.CreateMutex(nil, false, windows.StringToUTF16Ptr(`Local\`+appName)); errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
			for i := 0; i < 20 && !ui.ShowRunning(!opts.Autostart); i++ {
				time.Sleep(250 * time.Millisecond)
			}
			return 0
		}
	}

	runtime.LockOSThread() // the Win32 GUI is single-threaded
	if !opts.Demo {
		diag.Start(appName, version, update.Verify)
	}
	defer func() {
		if r := recover(); r != nil {
			diag.Crash(r, debug.Stack())
			text := fmt.Sprintf("%v\n\n%s", r, debug.Stack())
			fmt.Fprintln(os.Stderr, appName+" crashed:", text)
			wui.MsgError(nil, appName, appName+" crashed", text)
			os.Exit(2)
		}
	}()
	win.CoInitializeEx(co.COINIT_APARTMENTTHREADED | co.COINIT_DISABLE_OLE1DDE)
	defer win.CoUninitialize()

	return ui.Run(version, opts)
}
