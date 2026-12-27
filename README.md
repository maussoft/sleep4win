# sleep4win

**Alpha.** sleep4win has not been run on many computers yet.

Shows when and why Windows sleeps, and keeps it awake while the computer is
busy. Written in Go with [Windigo](https://github.com/rodrigocfd/windigo).

The power management of Windows is hard to follow. A computer does not sleep
because a sound driver keeps an audio stream open, or it does go to sleep in
the middle of a download or while a language model answers on the graphics
card. Why it did either is spread over `powercfg` commands, hidden settings
and the event log. sleep4win puts all of that in one window, tells when the
display goes off and when Windows sleeps, and keeps Windows awake while the
processor, the graphics card, the network or the disk is busy.

![sleep4win](screenshot1.png)

## Features

- A moon in the notification area: blue when Windows will sleep on time,
  amber while sleep4win keeps it awake, red while something else keeps it
  awake, and grey when it never sleeps by itself. The tooltip and the menu
  tell when the display goes off and when Windows sleeps, and why not.
- **Now** counts down to the display going off and to sleep, from the
  settings of the power plan and the time since the last input. It lists the
  programs, services and drivers that ask Windows to stay awake or to keep
  the display on (`powercfg /requests`), and lets Windows ignore one of
  them (`powercfg /requestsoverride`). Findings explain what in the settings
  matters, such as a wake timer of Windows Update or an audio stream that
  keeps the computer awake, and fix a setting with one click where that is
  the solution.
- **Keep awake** for 30 minutes to 4 hours or until you stop it, with or
  without the display. And by itself while the average load of the last
  minutes is above a threshold: processor and graphics card in percent,
  network in Mbit/s and disk in MB/s, each with a graph of the last ten
  minutes. Or while a program runs, such as `ollama.exe`. sleep4win asks
  Windows with a power request that names the reason, so `powercfg
  /requests` shows "sleep4win: GPU 86%, above 20%".
- **Waking** shows what woke the computer lately, the devices that may wake
  it (and stops one from doing so), and the wake timers that will.
- **History** lists sleeping, waking, starting and shutting down of the last
  days from the event log of Windows, with what sleep4win saw itself while
  it ran: the display going off, programs that started or stopped asking to
  keep Windows awake, and its own keeping awake.
- **Power plan** shows the settings that matter for sleep in one list, for
  plugged in and on battery, including the ones that Windows hides:
  "Sleep again after an unattended wake" (2 minutes by default, the reason
  why a computer that a timer woke goes back to sleep before its backup is
  done), "Turn off the display when locked after", "Programs may keep the
  computer awake", "Allow away mode" and others. Select one to read what it
  does and change it.
- Follows the light and dark app mode of Windows.
- Checks for a newer release on request (Check for updates in the menu) and
  installs it, or opens the download page in a portable copy. Nothing is
  checked automatically.

![Keep awake](screenshot2.png)

## Using it

Start sleep4win: the window opens and the moon is in the notification area.
Closing the window keeps the moon; Quit is in its menu. Windows 11 hides new
icons behind the arrow; drag the moon next to the clock to keep it in view.

Keeping Windows awake while busy is on from the start, at 30% for the
processor, 20% for the graphics card and 1 Mbit/s for the network, averaged
over 2 minutes. Change the thresholds on the tab Keep awake; an empty
threshold is off. The average has to cover most of that time first, so a
computer that just woke up does not stay awake because of one busy second.
"Not on battery" leaves a laptop on battery alone.

### Administrator

Windows only tells an administrator which program or driver asks it to stay
awake, which wake timers are set and which requests it ignores. Without
those rights the tab Now has a Show button, which asks Windows for them
once and shows the requests of that moment. Settings in the menu of the
icon has two other ways:

- "Restart as administrator now", for this session.
- "Start as administrator, to see what keeps Windows awake", which makes a
  scheduled task that starts sleep4win with those rights when you sign in.
  Windows asks once, when the task is made. sleep4win then reads the
  requests every 5 seconds and notes in the history when one starts or
  stops.

Ignoring the requests of a program, letting a device no longer wake the
computer and changing some settings of a plan need those rights as well;
sleep4win asks Windows for them when it comes to that.

### What the estimates can and cannot know

Windows has no way to ask how long its own timers have left. sleep4win
counts from the last keyboard or mouse input with the timeouts of the active
plan, takes the unattended timeout after a wake by a timer or the network,
and the lock screen timeout while Windows is locked. A program can reset the
timers of Windows without a lasting request, as a video player does every
few seconds; then the countdown reaches zero and nothing happens. With the
rights of an administrator sleep4win sees the lasting requests.

On a computer with Modern Standby, Windows ignores the requests of programs
on battery from 5 minutes after the sleep timeout, also those of sleep4win.

## Install

Download `sleep4win-<version>-amd64.msi` from the
[releases](https://github.com/maussoft/sleep4win/releases) and run it. It
installs `sleep4win.exe` in `%LOCALAPPDATA%\Programs\sleep4win` and adds a
"sleep4win" shortcut to the Start menu. It installs for the current user
only, so it does not need admin rights. Newer versions replace older ones.
The installer is signed by Maussoft B.V., see "Code signing" below.

After the install sleep4win starts each time you sign in to Windows, with
only its icon. "Start when I sign in" in Settings in the menu switches that
off. `sleep4win` also works in the Run box.

To use it without installing, download `sleep4win-<version>-amd64.exe`
instead and run it from anywhere. It is the same program the installer
installs. For Windows on ARM there is `sleep4win-<version>-arm64.exe`, a
native build that is only available as a portable exe; the installer works
there too, but runs the amd64 build emulated. A portable copy does not start
with Windows until you switch that on in the menu, the settings still go to
`%APPDATA%\sleep4win`, and Check for updates opens the download page instead
of installing.

Each release has a `SHA256SUMS` file. To check a download, compare its hash
with the one listed there, for example in PowerShell:

    Get-FileHash sleep4win-<version>-amd64.exe

### Code signing

The installer and the exes are signed with a Certum code signing certificate
issued to Maussoft B.V. To check, right-click the file in Explorer, choose
Properties and open the "Digital Signatures" tab. SmartScreen may still warn
about a new release until enough people have downloaded it ("More info", "Run
anyway"). Do not run a file that is not signed by Maussoft B.V. The source
and the build script are in this repository, so you can also build the exe
yourself.

It runs on 64-bit Windows 10 and 11.

## Data

The settings are in `%APPDATA%\sleep4win\settings.json`. Nothing else is
stored: the history is read from the event log of Windows each time, and
what sleep4win saw itself is kept in memory while it runs. The only network
access is the update check you start yourself.

sleep4win keeps no log. When you record a problem in bugs4win, sleep4win sends to
it what you do and what it does, with pictures of its windows, until you stop the
recording. What you type in password boxes is left out.

## Build (on Linux)

Install the tools once:

    sudo apt install jq wixl msitools wine
    go install github.com/tc-hib/go-winres@latest

The icons, manifest (visual styles, DPI awareness) and version info are
compiled from `winres/` into `cmd/sleep4win/rsrc_windows_<arch>.syso`, which
is not committed. `run.sh` and `release.sh` generate it.

    go test ./...
    ./run.sh
    ./run.sh --demo

`run.sh` builds `sleep4win.exe` and runs it with Wine. Wine has no power
plans, power requests or graphics card counters to speak of, so most of the
window is empty there; `--demo` fills it with made-up data, which is what
the screenshots show. `SLEEP4WIN_THEME=dark ./run.sh` shows the dark colours.

`./screenshot.sh` makes the pictures in this readme, with `--demo`
in Wine and the title bar of Windows 11 drawn around it.

`go test ./...` tests on Linux what does not need Windows: the parsing of
the output of `powercfg` and of the event log, the estimates, the findings,
the averages of the load and the decision to keep Windows awake.

The icon is `winres/icon.svg`. After changing it, run `go run ./tools/genicon`
(needs Inkscape) to render the PNG files next to it, also the amber, red and
grey moons.

## Release

    ./release.sh          # 0.1.0 -> 0.1.1 (build, the default)
    ./release.sh minor    # 0.1.1 -> 0.2.0
    ./release.sh major    # 0.2.0 -> 1.0.0
    ./release.sh msi      # only build the MSI of the current version

`release.sh` needs a clean working tree. It raises the version in
`winres/winres.json` (`file_version`, as `major.minor.build.revision`; the
revision goes up on every release), runs the tests, builds
`dist/sleep4win-<version>-amd64.msi`, the portable
`dist/sleep4win-<version>-amd64.exe` and `dist/sleep4win-<version>-arm64.exe`
and `dist/SHA256SUMS`, commits and pushes the version bump and creates the
GitHub release with those four files. wixl cannot build an arm64 MSI, so
arm64 is only a portable exe. Besides the build tools above it needs the
GitHub CLI (`gh`). The installer is defined in `installer/sleep4win.wxs`.
`release.sh` signs the exes and the MSI with
[ssctl](https://github.com/mevdschee/simplysign-go) and the Certum
certificate in SimplySign; run `ssctl login` first and log in with a token
from the SimplySign mobile app. SimplySign Desktop is not needed.

## Layout

- `internal/power`: what Windows does about sleep. The settings that matter
  and their GUIDs, the parsing of `powercfg` and of the event log, the
  estimates of the countdowns and the findings, and in `power_windows.go`
  the calls into Windows and the power request of sleep4win.
- `internal/load`: the load of the processor (GetSystemTimes), the graphics
  card, the network and the disk (performance counters), and its averages.
- `internal/awake`: the decision to keep Windows awake, and why.
- `internal/admin`: what needs an administrator, done by sleep4win itself
  when it is one, or by `sleep4win.exe --admin <verb>` started with those
  rights.
- `internal/ui`: the window, its tabs (one file each) and the tray icon.
  `demo.go` is the made-up data of `--demo`.
- `internal/config`, `internal/startup`, `internal/update`: settings, the
  scheduled task for the start as administrator, and the update check.
