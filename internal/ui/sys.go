//go:build windows

package ui

// Functions of Windows that only sleep4win needs, next to the ones in
// api.go that the programs of the series share.

import "golang.org/x/sys/windows"

var (
	wtsapi32 = windows.NewLazySystemDLL("wtsapi32.dll")

	procWTSRegisterSessionNotification     = wtsapi32.NewProc("WTSRegisterSessionNotification")
	procWTSUnRegisterSessionNotification   = wtsapi32.NewProc("WTSUnRegisterSessionNotification")
	procRegisterPowerSettingNotification   = user32.NewProc("RegisterPowerSettingNotification")
	procUnregisterPowerSettingNotification = user32.NewProc("UnregisterPowerSettingNotification")
	procMoveToEx                           = gdi32.NewProc("MoveToEx")
	procLineTo                             = gdi32.NewProc("LineTo")
	procCreatePen                          = gdi32.NewProc("CreatePen")
	procPolyline                           = gdi32.NewProc("Polyline")
	procPolygon                            = gdi32.NewProc("Polygon")
	procGetStockObject                     = gdi32.NewProc("GetStockObject")
)
