// Package startup starts sleep4win with the rights of an administrator
// when a user signs in, which it needs to tell which program or driver
// keeps Windows awake. Windows asks for those rights each time, except
// for a scheduled task that is set to run with the highest rights. So
// this start is such a task, and making it needs an administrator once.
// The ordinary start, without those rights, is in the Run key of the
// user, which the installer writes.
package startup

import (
	"encoding/xml"
	"strings"
)

// TaskName is the name of the task in the Task Scheduler of Windows.
const TaskName = "sleep4win"

// Flag is the argument that tells sleep4win that Windows started it: it
// then shows only its icon in the notification area.
const Flag = "--autostart"

// TaskXML is the task: when somebody signs in, start the program as that
// user, with the rights of an administrator when the user has them.
func TaskXML(exe string) string {
	var path strings.Builder
	xml.EscapeText(&path, []byte(`"`+exe+`"`))
	return `<?xml version="1.0" encoding="UTF-16"?>
<Task version="1.2" xmlns="http://schemas.microsoft.com/windows/2004/02/mit/task">
  <RegistrationInfo>
    <Description>Starts sleep4win as administrator, to show what keeps Windows awake. Made by sleep4win; switch it off in its settings.</Description>
    <URI>\` + TaskName + `</URI>
  </RegistrationInfo>
  <Triggers>
    <LogonTrigger>
      <Enabled>true</Enabled>
    </LogonTrigger>
  </Triggers>
  <Principals>
    <Principal id="Author">
      <GroupId>S-1-5-32-545</GroupId>
      <RunLevel>HighestAvailable</RunLevel>
    </Principal>
  </Principals>
  <Settings>
    <MultipleInstancesPolicy>IgnoreNew</MultipleInstancesPolicy>
    <DisallowStartIfOnBatteries>false</DisallowStartIfOnBatteries>
    <StopIfGoingOnBatteries>false</StopIfGoingOnBatteries>
    <AllowHardTerminate>true</AllowHardTerminate>
    <StartWhenAvailable>false</StartWhenAvailable>
    <RunOnlyIfNetworkAvailable>false</RunOnlyIfNetworkAvailable>
    <AllowStartOnDemand>true</AllowStartOnDemand>
    <Enabled>true</Enabled>
    <Hidden>false</Hidden>
    <RunOnlyIfIdle>false</RunOnlyIfIdle>
    <ExecutionTimeLimit>PT0S</ExecutionTimeLimit>
    <Priority>5</Priority>
  </Settings>
  <Actions Context="Author">
    <Exec>
      <Command>` + path.String() + `</Command>
      <Arguments>` + Flag + `</Arguments>
    </Exec>
  </Actions>
</Task>
`
}
