#requires -Version 7.2
# Explicit opt-in only. Use a non-elevated interactive account and the real CLI.
[CmdletBinding()]
param(
    [Parameter(Mandatory)] [string] $Exe,
    [ValidateSet('T03', 'T04', 'T05', 'T06', 'T07', 'T08', 'T09', 'T10', 'T11', 'T12', 'T13', 'T14', 'T15', 'T16', 'T17', 'T18', 'T19', 'T20', 'T21', 'T22', 'T23', 'T24', 'T25', 'T26', 'T27', 'T28', 'T29', 'T30', 'T31', 'T32')]
    [string[]] $Cases = @('T03', 'T04', 'T05', 'T06', 'T07', 'T08', 'T09', 'T10', 'T11', 'T13', 'T14', 'T15', 'T16', 'T17', 'T18', 'T19', 'T20', 'T21', 'T22', 'T23', 'T24', 'T25', 'T26', 'T27', 'T28', 'T29', 'T30', 'T31', 'T32'),
    [ValidateRange(3, 1000)] [int] $Cycles = 6,
    [ValidateRange(15, 300)] [int] $DesktopSeconds = 60
)

$ErrorActionPreference = 'Stop'
Set-StrictMode -Version 3

function Assert-Result([bool] $Success, [string] $Message) {
    if (-not $Success) { throw $Message }
}

function Wait-Result([scriptblock] $Condition, [string] $Message, [int] $Seconds = 15) {
    $timer = [Diagnostics.Stopwatch]::StartNew()
    do {
        if (& $Condition) { return }
        Start-Sleep -Milliseconds 80
    } while ($timer.Elapsed.TotalSeconds -lt $Seconds)
    throw "Timed out waiting for $Message"
}

# Explicitly wait and inspect each exit code. ArgumentList preserves the
# Windows argv boundary even when the invoking shell would drop empty strings.
function Invoke-CLI([string[]] $Argv, [switch] $Fail, [string] $Program = $runner, [switch] $CheckError,
    [ref] $ProcessID, [string] $Editor, [switch] $Details, [string] $Language = 'zh-CN') {
    $info = [Diagnostics.ProcessStartInfo]::new($Program)
    $info.UseShellExecute = $false
    $info.WorkingDirectory = $scratch
    $info.RedirectStandardOutput = $true
    $info.RedirectStandardError = $true
    $info.StandardOutputEncoding = $info.StandardErrorEncoding = [Text.Encoding]::UTF8
    # Existing text assertions cover Chinese. T30 also switches the language
    # without changing Windows preferences or the environment of the runner.
    $info.Environment['BACKRUN_LANG'] = $Language
    if ($Editor) { $info.Environment['EDITOR'] = $Editor }
    foreach ($arg in $Argv) { $info.ArgumentList.Add($arg) }
    $proc = [Diagnostics.Process]::Start($info)
    try {
        if ($null -ne $ProcessID) { $ProcessID.Value = $proc.Id }
        $output = $proc.StandardOutput.ReadToEndAsync()
        $diagnostic = $proc.StandardError.ReadToEndAsync()
        if (-not $proc.WaitForExit(30000)) {
            $proc.Kill()
            throw "Timed out invoking $Argv"
        }
        $text = $output.Result.Trim()
        $err = $diagnostic.Result.Trim()
        if ($CheckError) {
            Assert-Result ($proc.ExitCode -eq 1 -and $text.Length -gt 0) "Expected a check report and exit 1 for $Argv"
        } elseif ($Fail) {
            Assert-Result ($proc.ExitCode -ne 0 -and $err.Length -gt 0) "Expected a nonzero exit and stderr for $Argv"
        } else {
            Assert-Result ($proc.ExitCode -eq 0) "Exit $($proc.ExitCode) for $Argv | $err"
        }
        if ($Details) {
            return [pscustomobject]@{
                Code = $proc.ExitCode; Diagnostic = $err; Output = $text; PID = $proc.Id
                ExitMillis = ([DateTimeOffset] $proc.ExitTime).ToUnixTimeMilliseconds()
            }
        }
        return $text
    } finally {
        $proc.Dispose()
    }
}

function Test-Principal([string] $UserId) {
    if ($UserId -like 'S-1-*') { return $UserId -eq $sid }
    return [Security.Principal.NTAccount]::new($UserId).Translate([Security.Principal.SecurityIdentifier]).Value -eq $sid
}

function Get-Task([string] $Name) {
    return $scheduler.GetFolder('\Backrun').GetTask($Name)
}

function Confirm-TestTask([string] $Name) {
    $task = Get-Task $Name
    $def = $task.Definition
    $action = $def.Actions.Item(1)
    $safe = $Name.StartsWith("$prefix ") -and $task.Path -eq "\Backrun\$Name" -and
        $def.RegistrationInfo.Source -ceq 'Backrun' -and (Test-Principal $def.Principal.UserId) -and
        $def.Actions.Count -eq 1 -and $action.Type -eq 0 -and $action.Path -in @($original, $moved, $repairCopy) -and
        $action.Arguments -eq ('run "{0}"' -f $Name)
    Assert-Result $safe "Unrecognized task. Refusing to manage $Name"
    return $task
}

function New-Demo([string] $Name, [int] $Code = 0, [string] $Hold = '0s', [string[]] $Extra = @()) {
    $arguments = @('add', $Name, $helper, '--', (Join-Path $scratch $Name), "$Code", $Hold) + $Extra
    # Register first for cleanup in case add fails during its read-back.
    $pending.Add($Name)
    $null = Invoke-CLI $arguments
    $task = Confirm-TestTask $Name
    Assert-Result ($task.Definition.Actions.Item(1).Path -eq $runner) "Wrong supervisor path for $Name"
}

function Remove-Demo([string] $Name) {
    $null = Confirm-TestTask $Name
    $null = Invoke-CLI @('remove', $Name)
    $null = $pending.Remove($Name)
    $null = Invoke-CLI @('status', $Name) -Fail
}

function Get-Observations([string] $Name, [string] $Kind = 'start') {
    Get-ChildItem -LiteralPath $scratch -Filter "$Name.$Kind-*.json" |
        ForEach-Object {
            # The new name can be visible before the publisher closes its
            # rename handle. Share delete so we can read the completed JSON.
            $share = [IO.FileShare]::ReadWrite -bor [IO.FileShare]::Delete
            $file = [IO.File]::Open($_.FullName, 'Open', 'Read', $share)
            try {
                $reader = [IO.StreamReader]::new($file, [Text.Encoding]::UTF8)
                try { $reader.ReadToEnd() | ConvertFrom-Json } finally { $reader.Dispose() }
            } finally { $file.Dispose() }
        } |
        Sort-Object Millis
}

function Wait-Observation([string] $Name, [int] $Count = 1, [string] $Kind = 'start') {
    try {
        Wait-Result { @(Get-Observations $Name $Kind).Count -ge $Count } "$Name $Kind #$Count"
    } catch {
        $task = Get-Task $Name
        throw "$_ (state $($task.State), last result $($task.LastTaskResult))"
    }
    return @(Get-Observations $Name $Kind)[$Count-1]
}

function Wait-Ready([string] $Name, [long] $Code = 0) {
    Wait-Result {
        $task = Get-Task $Name
        $task.State -eq 3 -and ($task.LastTaskResult -band 0xffffffffL) -eq $Code
    } "$Name Ready with result $Code"
}

function Test-Alive([int] $ProcessID) {
    return $null -ne (Get-Process -Id $ProcessID -ErrorAction SilentlyContinue)
}

function Test-T03([string] $Name) {
    New-Demo $Name
    $before = (Get-Task $Name).Xml
    $def = (Get-Task $Name).Definition
    Assert-Result ($def.Principal.LogonType -eq 3 -and $def.Principal.RunLevel -eq 0 -and $def.Triggers.Count -eq 0 -and
        $def.Settings.MultipleInstances -eq 2 -and $def.Settings.ExecutionTimeLimit -eq 'PT0S' -and
        $def.Settings.RestartCount -eq 0) 'Unexpected principal, triggers, runtime limit or scheduler restart policy'
    $null = Invoke-CLI @('add', $Name.ToLowerInvariant(), $helper, '--', 'different') -Fail
    Assert-Result ((Get-Task $Name).Xml -ceq $before) 'Duplicate add modified the existing definition'
    # Other tasks may start, stop or disappear between the two snapshots.
    $listed = foreach ($option in '--json', '-j') {
        $tasks = ConvertFrom-Json -InputObject (Invoke-CLI @('list', $option)) -NoEnumerate
        $own = @($tasks | Where-Object name -ceq $Name)
        Assert-Result ($tasks -is [array] -and $own.Count -eq 1) "Expected one entry for $Name in list $option"
        ConvertTo-Json -InputObject $own[0] -Compress
    }
    Assert-Result ($listed[0] -ceq $listed[1]) 'JSON aliases differ for the test task'
    Assert-Result ((Invoke-CLI @('get', $Name)) -ceq '') 'Fresh task has non-default settings'
    Assert-Result ((Invoke-CLI @('get', $Name, 'restart')) -ceq 'never') 'Missing single-key default'
    $null = Invoke-CLI @('set', $Name, 'restart-delay', '5000ms')
    $null = Invoke-CLI @('set', $Name, 'working-directory', (Split-Path $helper))
    $null = Invoke-CLI @('set', $Name, 'restart', 'on-failure')
    $null = Invoke-CLI @('set', $Name, 'description', '本地 服务')
    $before = (Get-Task $Name).Xml
    Assert-Result ((Invoke-CLI @('get', $Name)) -ceq "description`t本地 服务`nrestart`ton-failure") 'Unexpected non-default settings'
    Assert-Result ((Invoke-CLI @('get', $Name, 'restart-delay')) -ceq '5000ms') 'Single-key query changed the saved duration'
    Assert-Result ((Get-Task $Name).Xml -ceq $before) 'Reading settings modified the task'
    $null = Invoke-CLI @('reset', $Name, 'description')
    $null = Invoke-CLI @('set', $Name, 'restart', 'never')
    Assert-Result ((Invoke-CLI @('get', $Name)) -ceq '') 'Reset or explicit defaults still listed'
    Remove-Demo $Name
    $null = Invoke-CLI @('get', $Name) -Fail

    # A disabled, triggerless task of our own, deliberately outside the Backrun format.
    $def = $scheduler.NewTask(0)
    $def.RegistrationInfo.Source = $prefix
    $def.Principal.UserId = $sid
    $def.Principal.LogonType = 3
    $def.Settings.Enabled = $false
    $def.Actions.Create(0).Path = $helper
    $folder = $scheduler.GetFolder('\Backrun')
    $foreign = $folder.RegisterTaskDefinition($Name, $def, 2, $sid, $null, 3, $null)
    try {
        $before = $foreign.Xml
        $null = Invoke-CLI @('add', $Name, $helper) -Fail
        $null = Invoke-CLI @('remove', $Name) -Fail
        $null = Invoke-CLI @('repair', $Name, '--rebind') -Fail
        Assert-Result ((Invoke-CLI @('check', '-j', $Name) -Fail) -ceq '') 'Foreign task produced a check report'
        $listed = @(Invoke-CLI @('list', '--json') | ConvertFrom-Json | Where-Object name -eq $Name)
        Assert-Result ($listed.Count -eq 0 -and (Get-Task $Name).Xml -ceq $before) 'Foreign task listed or modified'
    } finally {
        $current = (Get-Task $Name).Definition
        Assert-Result ($current.RegistrationInfo.Source -ceq $prefix -and (Test-Principal $current.Principal.UserId) -and
            $current.Actions.Item(1).Path -eq $helper) 'Refusing to delete an unrecognized fixture'
        $folder.DeleteTask($Name, 0)
    }
}

function Test-T04([string] $Name) {
    $extra = @('', 'two words', 'a"b', 'end\', 'with space\', '&', '<', '中文', '--arg', '-h', '--help', '-j', '--json')
    New-Demo $Name -Extra $extra
    $null = Invoke-CLI @('set', $Name, 'description', '说明 & <demo>')
    $data = [xml](Get-Task $Name).Definition.Data
    $items = @($data.GetElementsByTagName('Arg', 'urn:backrun:task') | ForEach-Object { $_.InnerText })
    $expected = @((Join-Path $scratch $Name), '0', '0s') + $extra
    Assert-Result ((ConvertTo-Json -InputObject $items) -ceq (ConvertTo-Json -InputObject $expected)) 'Data/Arg did not round-trip'
    # Exercise export and re-registration via COM. Manual MMC edits need a desktop check.
    $export = (Get-Task $Name).Xml
    Remove-Demo $Name
    $pending.Add($Name)
    $null = $scheduler.GetFolder('\Backrun').RegisterTask($Name, $export, 2, $sid, $null, 3, $null)
    $null = Confirm-TestTask $Name
    Assert-Result ((Invoke-CLI @('get', $Name, 'description')) -ceq '说明 & <demo>') 'Failed to read back description'
    $null = Invoke-CLI @('start', $Name)
    $seen = Wait-Observation $Name
    Wait-Ready $Name
    $success = Invoke-CLI @('status', $Name, '-j') | ConvertFrom-Json
    Assert-Result ($success.lastResult -eq 0 -and $success.lastResultMessage) 'Missing Windows success description'
    $status = Invoke-CLI @('status', $Name)
    Assert-Result (($status -split '\r?\n') -ccontains "上次结果`t$($success.lastResultMessage)(0x0)") 'Unexpected success result format'
    Assert-Result ((ConvertTo-Json -InputObject $seen.Arguments) -ceq (ConvertTo-Json -InputObject $extra)) 'Child received different arguments'
    Assert-Result ($seen.Directory -eq (Split-Path $helper)) 'Unexpected default working directory'
    Remove-Demo $Name
}

function Test-T05([string] $Name) {
    New-Demo $Name -Hold '45s'
    $null = Invoke-CLI @('set', $Name, 'autostart', 'true')
    $def = (Get-Task $Name).Definition
    $trigger = $def.Triggers.Item(1)
    Assert-Result ($def.Triggers.Count -eq 1 -and $trigger.Type -eq 9 -and $trigger.Enabled -and
        (Test-Principal $trigger.UserId)) 'Unexpected logon trigger'
    Assert-Result ((Invoke-CLI @('get', $Name)) -ceq "autostart`ttrue") 'Missing login trigger in get'
    $null = Invoke-CLI @('reset', $Name, 'autostart')
    $def = (Get-Task $Name).Definition
    Assert-Result ($def.Triggers.Count -eq 0 -and $def.Settings.Enabled) 'Disabling autostart disabled manual start'
    $null = Invoke-CLI @('stop', $Name)
    $null = Invoke-CLI @('start', $Name)
    $first = Wait-Observation $Name 1 child
    $null = Invoke-CLI @('start', $Name)
    $null = Invoke-CLI @('remove', $Name) -Fail
    $null = Invoke-CLI @('set', $Name, 'working-directory', '.')
    Assert-Result ((Test-Alive $first.PID) -and @(Get-Observations $Name).Count -eq 1 -and
        (Get-Task $Name).GetInstances(0).Count -eq 1) 'Repeated start or update disrupted the active task'
    $null = Invoke-CLI @('restart', $Name)
    $second = Wait-Observation $Name 2 child
    Assert-Result (-not (Test-Alive $first.PID) -and $second.Directory -eq $scratch) 'Restart left old process or ignored updated directory'
    $null = Invoke-CLI @('stop', $Name)
    $null = Invoke-CLI @('stop', $Name)
    Wait-Result { -not (Test-Alive $second.PID) } 'second child exit'
    $null = Invoke-CLI @('restart', $Name)
    $null = Wait-Observation $Name 3 child
    $null = Invoke-CLI @('stop', $Name)
    Remove-Demo $Name
}

function Test-T06([string] $Name) {
    New-Demo $Name 23 '8s'
    $null = Invoke-CLI @('start', $Name)
    $child = Wait-Observation $Name 1 child
    while ([DateTimeOffset]::UtcNow.ToUnixTimeMilliseconds() -lt $child.Millis + 7850) {
        Assert-Result ((Get-Task $Name).State -eq 4 -and (Test-Alive $child.PID)) 'Handoff ended too soon'
        Start-Sleep -Milliseconds 200
    }
    $done = Wait-Observation $Name 1 done
    Assert-Result ($done.Millis -ge $child.Millis + 7950) 'Successor ran for less than 8s'
    Wait-Ready $Name 23
    $status = Invoke-CLI @('status', $Name.ToLowerInvariant())
    Assert-Result ($status -match 'Ready' -and $status -cmatch '(?m)^上次结果[ \t]+0x17\r?$' -and
        $status -match '\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2}') "Wrong CLI status: $status"
    Remove-Demo $Name
}

function Test-T07([string] $Name) {
    New-Demo $Name 23 '45s'
    $null = Invoke-CLI @('start', $Name)
    $first = Wait-Observation $Name 1 child
    $null = Invoke-CLI @('stop', $Name)
    Wait-Result { -not (Test-Alive $first.PID) } 'child exit on stop'

    $null = Invoke-CLI @('start', $Name)
    $root = Wait-Observation $Name 2
    $second = Wait-Observation $Name 2 child
    $null = Confirm-TestTask $Name
    $supervisor = Get-Process -Id $root.Parent
    try {
        # Pin the process handle before checking its unique image path and creation time.
        $null = $supervisor.Handle
        Assert-Result ($supervisor.Path -eq $runner -and
            ([DateTimeOffset]$supervisor.StartTime).ToUnixTimeMilliseconds() -le $root.Millis) 'Refusing to terminate unknown supervisor'
        $supervisor.Kill()
    } finally {
        $supervisor.Dispose()
    }
    Wait-Result { -not (Test-Alive $second.PID) -and (Get-Task $Name).State -eq 3 } 'child exit on supervisor termination'
    Remove-Demo $Name
}

function Test-T08([string] $Base) {
    foreach ($policy in 'never', 'on-failure', 'always') {
        foreach ($code in 0, 23) {
            $name = "$Base $policy $code"
            $handoff = $policy -eq 'on-failure' -and $code -eq 23
            $stress = $policy -eq 'always' -and $code -eq 0
            $hold = if ($handoff) { '1400ms' } else { '0s' }
            # Also exercise a timer longer than a cold CLI launch. With a
            # one-second timer, another round may start before Stop reaches COM.
            $seconds = if ($policy -eq 'always' -and $code -eq 23) { 5 } else { 1 }
            New-Demo $name $code $hold
            $null = Invoke-CLI @('set', $name, 'restart', $policy)
            $null = Invoke-CLI @('set', $name, 'restart-delay', "${seconds}s")
            $null = Invoke-CLI @('start', $name)
            $first = Wait-Observation $name
            if ($policy -eq 'never' -or ($policy -eq 'on-failure' -and $code -eq 0)) {
                Wait-Ready $name $code
                Assert-Result (@(Get-Observations $name).Count -eq 1) "Unexpected restart for $name"
            } else {
                $previous = if ($handoff) { Wait-Observation $name 1 done } else { $first }
                $count = if ($stress) { $Cycles } else { 2 }
                $handles = @()
                for ($i = 2; $i -le $count; $i++) {
                    $current = Wait-Observation $name $i
                    Assert-Result ($current.Parent -eq $first.Parent -and $current.Millis -ge $previous.Millis + ($seconds * 1000 - 50)) "Early or duplicate restart for $name"
                    $previous = $current
                    Wait-Result { -not (Test-Alive $current.PID) } 'starter exit'
                    $handles += (Get-Process -Id $first.Parent).HandleCount
                }
                if ($stress) {
                    Write-Host "Supervisor handles across rounds: $handles"
                    Assert-Result ($handles[-1] -le $handles[0] + 8) 'Supervisor handle growth'
                }
                # During handoff this kills the child. For the other cases the
                # supervisor is waiting for the restart timer with an empty Job.
                $requestTime = [DateTimeOffset]::UtcNow.ToUnixTimeMilliseconds()
                $null = Invoke-CLI @('stop', $name)
                $stopped = [DateTimeOffset]::UtcNow.ToUnixTimeMilliseconds()
                $before = @(Get-Observations $name)
                Write-Host "$policy/$code stop after $($requestTime - $current.Millis)ms, completed in $($stopped - $requestTime)ms, launches $($before.Count) / $count"
                Assert-Result (-not (Test-Alive $first.Parent)) 'Old supervisor still running when stop returned'
                if ($requestTime - $current.Millis -lt 500) {
                    Assert-Result ($before.Count -eq $count) 'Extra launch while stop was being processed'
                }
                if ($seconds -gt 1) {
                    Assert-Result ($before.Count -eq $count -and $stopped -lt $current.Millis + $seconds * 1000) 'Stop did not interrupt the long restart delay'
                }
                $count = $before.Count
                if ($stress) {
                    $null = Invoke-CLI @('start', $name)
                    $again = Wait-Observation $name ($count + 1)
                    Assert-Result ($again.Parent -ne $first.Parent) 'Unexpected launch by the old supervisor'
                    $elapsed = [DateTimeOffset]::UtcNow.ToUnixTimeMilliseconds() - $again.Millis
                    $null = Invoke-CLI @('stop', $name)
                    $newRounds = @(Get-Observations $name | Select-Object -Skip $count)
                    if ($elapsed -lt 500) {
                        Assert-Result ($newRounds.Count -eq 1) 'Extra launch on fast stop-start-stop'
                    }
                    Assert-Result (-not (Test-Alive $again.Parent) -and @($newRounds | Where-Object Parent -ne $again.Parent).Count -eq 0) 'Overlapping supervisors'
                    $count += $newRounds.Count
                }
                Start-Sleep -Milliseconds ($seconds * 1000 + 300)
                $actual = @(Get-Observations $name)
                $state = (Get-Task $name).State
                Assert-Result ($state -eq 3 -and $actual.Count -eq $count) "Restart after manual stop for $name, state $state, expected $count, got $($actual.Count), supervisor PIDs $($actual.Parent)"
            }
            Remove-Demo $name
        }
    }
}

function Test-T09([string] $Name) {
    New-Demo $Name
    $outFile = Join-Path $scratch 'out.bin'
    $errFile = Join-Path $scratch 'err.bin'
    $inFile = Join-Path $scratch 'in.bin'
    [IO.File]::WriteAllBytes($inFile, [byte[]](0, 255, 1))
    $null = Invoke-CLI @('start', $Name)
    $first = Wait-Observation $Name
    Wait-Ready $Name
    Assert-Result ($first.Input -eq '' -and @(Get-ChildItem -LiteralPath (Split-Path $helper)).Count -eq 1) 'Default I/O not connected to NUL'
    [IO.File]::WriteAllBytes($outFile, [byte[]](1, 2))
    $null = Invoke-CLI @('set', $Name, 'stdout', 'out.bin')
    $null = Invoke-CLI @('start', $Name)
    $null = Wait-Observation $Name 2
    Wait-Ready $Name
    Assert-Result ([Convert]::ToHexString([IO.File]::ReadAllBytes($outFile)) -eq '0102FF4F000A') 'stdout append failed'
    $null = Invoke-CLI @('set', $Name, 'stderr', 'err.bin')
    $null = Invoke-CLI @('set', $Name, 'stdin', 'in.bin')
    Assert-Result ((Invoke-CLI @('get', $Name)) -ceq "stdin`t$inFile`nstdout`t$outFile`nstderr`t$errFile") 'Unexpected stream settings'
    $null = Invoke-CLI @('start', $Name)
    $third = Wait-Observation $Name 3
    Wait-Ready $Name
    Assert-Result ($third.Input -ceq 'AP8B' -and [Convert]::ToHexString([IO.File]::ReadAllBytes($errFile)) -eq 'FE45000A') 'Separate I/O failed'
    $null = Invoke-CLI @('set', $Name, 'stderr', 'out.bin')
    $null = Invoke-CLI @('start', $Name)
    $null = Wait-Observation $Name 4
    Wait-Ready $Name
    $null = Invoke-CLI @('reset', $Name, 'stdout')
    Remove-Demo $Name
    Assert-Result ([Convert]::ToHexString([IO.File]::ReadAllBytes($outFile)) -eq '0102FF4F000AFF4F000AFF4F000AFE45000A') 'Merged stream or file retention failed'
    Assert-Result ((Test-Path -LiteralPath $inFile) -and (Test-Path -LiteralPath $errFile)) 'Removal deleted a user file'
}

function Test-T10([string] $Name) {
    New-Demo $Name -Extra @('must-not-be-logged')
    $null = Invoke-CLI @('set', $Name, 'env', 'BACKRUN_T10_HIDDEN=environment-must-not-be-logged')
    $locked = Join-Path $scratch 'locked.bin'
    $null = Invoke-CLI @('set', $Name, 'stdout', $locked)
    $null = Invoke-CLI @('set', $Name, 'restart', 'always')
    $since = Get-Date
    $lock = [IO.File]::Open($locked, 'Create', 'Write', 'None')
    try {
        $null = Invoke-CLI @('start', $Name)
        Wait-Ready $Name (0xe0000000L + 104)
        Assert-Result (@(Get-Observations $Name).Count -eq 0) 'Target launched with an inaccessible output path'
    } finally {
        $lock.Dispose()
    }
    $status = Invoke-CLI @('status', $Name, '-j') | ConvertFrom-Json
    $info = Invoke-CLI @('--lang', 'en', 'info', '-j', $Name) | ConvertFrom-Json
    $listed = @(Invoke-CLI @('list', '-j') | ConvertFrom-Json | Where-Object name -eq $Name)
    Assert-Result ($status.lastResult -eq 0xe0000068L -and $info.lastResult -eq $status.lastResult -and
        $status.lastResultMessage -match '标准流重定向' -and $info.lastResultMessage -match 'stream redirection' -and
        $listed.Count -eq 1 -and $listed[0].lastResultMessage -ceq $status.lastResultMessage) 'Missing supervisor result descriptions'
    Remove-Demo $Name
    try {
        $events = @(Get-WinEvent -FilterHashtable @{ LogName = 'Application'; Id = 104; StartTime = $since } -ErrorAction Stop |
            Where-Object { $_.ProviderName -eq 'Backrun' -and $_.Properties[0].Value.Contains($Name) })
    } catch {
        Write-Warning "T10 event verification unavailable: $_"
        return
    }
    if ($events.Count -eq 0) {
        Write-Warning 'T10 event not observed. Check Application log policy.'
        return
    }
    $message = $events[0].Properties[0].Value
    Assert-Result ($message -notlike '*must-not-be-logged*' -and $message -match 'stdout.*Win32 32\b') 'Missing error code or arguments or environment leaked into event'
    Assert-Result ($events[0].Properties.Count -eq 2) 'Expected original English text and structured details'
    $encoded = $events[0].Properties[1].Value
    $payload = $encoded | ConvertFrom-Json
    Assert-Result ($encoded -notlike '*must-not-be-logged*' -and $payload.v -eq 1 -and $payload.key -ceq 'task-failed' -and
        $payload.name -ceq $Name -and $payload.args.stage -ceq 'stdout' -and $payload.args.win32 -eq 32) 'Invalid task failure details or leaked secrets'
    $history = @(Invoke-CLI @('events', $Name, '-j') | ConvertFrom-Json)
    $english = @(Invoke-CLI @('--lang', 'en', 'events', $Name, '-j') | ConvertFrom-Json)
    Assert-Result ($history.Count -eq 1 -and $history[0].id -eq 104 -and $history[0].level -eq 'error' -and
        $history[0].message -match '打开 stdout 失败.*Win32 32\s+\S' -and $english.Count -eq 1 -and
        "[$Name] $($english[0].message)".StartsWith("$message ", [StringComparison]::Ordinal) -and
        $message.EndsWith('(Win32 32)')) 'Missing system description on read or modified original event'
    Write-Host "Application event 104: $message"
}

function Invoke-IsolatedRepair([string] $Name, [string] $Program) {
    $null = Confirm-TestTask $Name
    Assert-Result ($scheduler.GetFolder('\Backrun').GetTasks(1).Count -eq 1) 'Repair aborted. Task folder contents changed.'
    $null = Invoke-CLI @('repair') -Program $Program
}

function Test-T11([string] $Name) {
    New-Demo $Name -Extra @('a b', '中文')
    $report = Join-Path $scratch 'repair.bin'
    [IO.File]::WriteAllBytes($report, [byte[]](42))
    $null = Invoke-CLI @('set', $Name, 'stdout', $report)
    $before = (Get-Task $Name).Definition.Data
    # Repair scans the entire namespace. Never run it alongside unrelated tasks.
    if ($scheduler.GetFolder('\Backrun').GetTasks(1).Count -ne 1) {
        Remove-Demo $Name
        Write-Warning 'SKIP T11. Other tasks are present in \Backrun.'
        return
    }
    Copy-Item -LiteralPath $original -Destination $moved
    Invoke-IsolatedRepair $Name $moved
    Assert-Result ((Get-Task $Name).Definition.Actions.Item(1).Path -eq $original) 'Repair replaced a valid supervisor path'
    Rename-Item -LiteralPath $original -NewName '旧副本.exe'
    $script:runner = $moved
    Invoke-IsolatedRepair $Name $runner
    $after = Confirm-TestTask $Name
    Assert-Result ($after.Definition.Actions.Item(1).Path -eq $runner -and $after.Definition.Data -ceq $before) 'Repair changed config or failed to update path'
    $xml = $after.Xml
    Invoke-IsolatedRepair $Name $runner
    Assert-Result ((Get-Task $Name).Xml -ceq $xml) 'Second repair modified XML'
    $null = Invoke-CLI @('start', $Name)
    $null = Wait-Observation $Name
    Wait-Ready $Name
    Remove-Demo $Name
    Assert-Result ([Convert]::ToHexString([IO.File]::ReadAllBytes($report)) -eq '2AFF4F000A') 'Repair changed user file or stream configuration'
}

# Explicit desktop observation only. No system settings or logon changes.
function Test-T12([string] $Name) {
    New-Demo $Name 0 '5s'
    $null = Invoke-CLI @('set', $Name, 'restart', 'always')
    $null = Invoke-CLI @('set', $Name, 'restart-delay', '1s')
    $null = Invoke-CLI @('start', $Name)
    $first = Wait-Observation $Name
    Write-Host "Open and close the no-argument GUI during the next $DesktopSeconds seconds. Supervisor PID $($first.Parent)."
    Start-Sleep -Seconds $DesktopSeconds
    $seen = @(Get-Observations $Name)
    Assert-Result ($seen.Count -ge 2 -and $seen[-1].Parent -eq $first.Parent -and (Get-Task $Name).State -eq 4) 'Supervisor did not survive the desktop check'
    Write-Host "Same supervisor PID $($first.Parent) after $($seen.Count) launches."
    $null = Invoke-CLI @('stop', $Name)
    Remove-Demo $Name
}

function Test-T13([string] $Base) {
    $description = '中文 说明 & <demo>=1'
    $inFile = Join-Path $scratch 'add-in.bin'
    $outFile = Join-Path $scratch 'add-out.bin'
    $errFile = Join-Path $scratch 'add-err.bin'
    [IO.File]::WriteAllBytes($inFile, [byte[]](0, 255, 1))
    $long = @("--description=$description", '--autostart', '--working-directory', '.',
        '--stdin', 'add-in.bin', '--stdout', 'add-out.bin', '--stderr', 'add-err.bin',
        '--restart=on-failure', '--restart-delay', '750ms')
    $short = @('-d', $description, '-a', '-w', '.', '-i', 'add-in.bin', '-o', 'add-out.bin',
        '-e', 'add-err.bin', '-r', 'on-failure', '-t', '750ms')
    $expected = @("description`t$description", "autostart`ttrue", "working-directory`t$scratch",
        "stdin`t$inFile", "stdout`t$outFile", "stderr`t$errFile", "restart`ton-failure", "restart-delay`t750ms") -join "`n"
    $extra = @('-d', 'target value', '--autostart', '--restart=always', '--', '--help', '')
    foreach ($position in 'after', 'before', 'between') {
        $name = "$Base $position"
        $pending.Add($name)
        if ($position -eq 'after') {
            # A successful add with the same name below confirms no partial task was registered.
            $null = Invoke-CLI @('add', $name, $helper, '-a', '--restart-delay=0s') -Fail
            $null = Invoke-CLI @('add', $name, $helper, '-r', 'always', '--restart=never') -Fail
        }
        $arguments = switch ($position) {
            'after'   { @('add', $name, $helper) + $long }
            'before'  { @('add') + $short + @($name, $helper) }
            'between' { @('add', $name) + $long + @($helper) }
        }
        $null = Invoke-CLI ($arguments + @('--', (Join-Path $scratch $name), '0', '0s') + $extra)
        $task = Confirm-TestTask $name
        Assert-Result ((Invoke-CLI @('get', $name)) -ceq $expected) "Unexpected settings for $position"
        $triggers = $task.Definition.Triggers
        Assert-Result ($triggers.Count -eq 1 -and $triggers.Item(1).Type -eq 9 -and $triggers.Item(1).Enabled -and
            (Test-Principal $triggers.Item(1).UserId)) "Incorrect logon trigger for $position"
        Assert-Result ($task.State -eq 3 -and @(Get-Observations $name).Count -eq 0) "add started $name"
        if ($position -eq 'after') {
            $null = Invoke-CLI @('start', $name)
            $seen = Wait-Observation $name
            Wait-Ready $name
            Assert-Result ((ConvertTo-Json -InputObject $seen.Arguments) -ceq (ConvertTo-Json -InputObject $extra)) 'Target options changed'
            Assert-Result ($seen.Directory -eq $scratch -and $seen.Input -ceq 'AP8B' -and
                [Convert]::ToHexString([IO.File]::ReadAllBytes($outFile)) -eq 'FF4F000A' -and
                [Convert]::ToHexString([IO.File]::ReadAllBytes($errFile)) -eq 'FE45000A') 'add directory or I/O settings not applied'
        }
        Remove-Demo $name
    }
}

function Test-T14([string] $Name) {
    # Register without target arguments and inspect the task from a different copy of Backrun.
    $pending.Add($Name)
    $null = Invoke-CLI @('add', $Name, $helper)
    $task = Confirm-TestTask $Name
    $before = $task.Xml
    $json = Invoke-CLI @('info', '-j', $Name)
    $sourceExe = (Resolve-Path -LiteralPath $Exe).ProviderPath
    Assert-Result ($json -ceq (Invoke-CLI @('info', $Name, '--json') -Program $sourceExe)) 'info JSON aliases or supervisor paths differ'
    $info = ConvertFrom-Json -InputObject $json -NoEnumerate
    Assert-Result ($info -is [pscustomobject] -and $info.name -ceq $Name -and $info.state -ceq 'Ready' -and
        $info.executable -ceq $helper -and $info.supervisor -ceq $runner -and $info.taskPath -ceq $task.Path) 'Unexpected info task identity or state'
    Assert-Result ($info.arguments -is [array] -and $info.arguments.Count -eq 0 -and $info.description -ceq '' -and
        $info.autostart -is [bool] -and !$info.autostart -and $info.workingDirectory -ceq (Split-Path $helper) -and
        $info.stdin -ceq 'NUL' -and $info.stdout -ceq 'NUL' -and $info.stderr -ceq 'NUL' -and
        $info.restart -ceq 'never' -and $info.restartDelay -ceq '5s' -and
        $info.stopMethod -ceq 'auto' -and $info.stopTimeout -ceq '10s') 'Missing default info settings'
    Assert-Result ($null -eq $info.lastRun -and $null -eq $info.lastResult -and $null -eq $info.lastResultMessage) "Unexpected history for a new task: $($info.lastRun), $($info.lastResult)"
    foreach ($command in 'info', 'status') {
        $fresh = Invoke-CLI @($command, $Name)
        Assert-Result ($fresh -match '上次运行\s+未知' -and $fresh -match '上次结果\s+未知') "Unexpected $command history for a new task"
    }
    Assert-Result ((Get-Task $Name).Xml -ceq $before) 'info changed the task definition'
    Remove-Demo $Name

    $extra = @('', 'two words', 'a"b', 'with space\', '中文', '--help')
    New-Demo $Name -Code 23 -Extra $extra
    $null = Invoke-CLI @('set', $Name, 'description', '任务 & <demo>')
    $null = Invoke-CLI @('set', $Name, 'stderr', 'info.err')
    $null = Invoke-CLI @('start', $Name)
    $null = Wait-Observation $Name
    Wait-Ready $Name 23
    $json = Invoke-CLI @('info', '--json', $Name.ToLowerInvariant())
    $info = ConvertFrom-Json -InputObject $json -NoEnumerate
    $expected = @((Join-Path $scratch $Name), '23', '0s') + $extra
    Assert-Result ((ConvertTo-Json -InputObject $info.arguments) -ceq (ConvertTo-Json -InputObject $expected)) 'info lost argument boundaries'
    Assert-Result ($info.name -ceq $Name -and $info.description -ceq '任务 & <demo>' -and
        $info.stderr -ceq (Join-Path $scratch 'info.err')) 'info lost registered casing or saved settings'
    # Check the raw timestamp because ConvertFrom-Json can turn ISO strings into DateTime.
    Assert-Result ($json -cmatch '"lastRun"\s*:\s*"\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}"' -and
        $info.lastResult -is [long] -and $info.lastResult -eq 23 -and $null -eq $info.lastResultMessage) 'Unexpected info history'
    $text = Invoke-CLI @('info', $Name)
    Assert-Result ($text -match '启动参数\s+' -and $text.Contains('"" "two words" a\"b "with space\\" 中文 --help') -and
        $text -cmatch '(?m)^上次结果[ \t]+0x17\r?$' -and $text.Contains($runner) -and $text.Contains("\Backrun\$Name")) 'Incomplete text info'
    $status = Invoke-CLI @('status', $Name)
    Assert-Result ($status -cmatch '(?m)^上次结果[ \t]+0x17\r?$' -and !$status.Contains('two words')) 'status lost the result or exposed arguments'
    Remove-Demo $Name
    Assert-Result ((Invoke-CLI @('info', '-j', $Name) -Fail) -ceq '') 'Missing task produced JSON on stdout'
}

function Test-T15([string] $Name) {
    $literal = 'LiteralT15=中文 & <tag> %SystemRoot%'
    $template = 'ExpandT15=%sYsTeMrOoT%;%BACKRUN_T15_LITERAL%'
    $extra = @('--probe-env', '--env', 'BACKRUN_T15_ARG=target')
    $pending.Add($Name)
    $null = Invoke-CLI @('add', $Name, $helper, '-E', 'BACKRUN_T15_EMPTY=', '-U', 'backrun_t15_empty') -Fail
    $null = Invoke-CLI (@('add', $Name, $helper,
        '--env', "BACKRUN_T15_LITERAL=$literal", '-E', 'BACKRUN_T15_EMPTY=',
        '--env-expand', "BACKRUN_T15_EXPANDED=$template", '--unset-env', 'PATHEXT',
        '--', (Join-Path $scratch $Name), '0', '0s') + $extra)
    $null = Confirm-TestTask $Name
    $null = Invoke-CLI @('set', $Name, 'description', 'Environment test')
    Assert-Result ((Invoke-CLI @('get', $Name, 'env', 'backrun_t15_literal')) -ceq $literal) 'Saved literal value changed'
    Assert-Result ((Invoke-CLI @('get', $Name, 'env', 'BACKRUN_T15_EXPANDED')) -ceq $template) 'Saved template changed'
    Assert-Result ((Invoke-CLI @('get', $Name, 'env', 'BACKRUN_T15_EMPTY')) -ceq '') 'Empty variable was lost'
    $null = Invoke-CLI @('get', $Name, 'env', 'pathext') -Fail

    foreach ($summary in (Invoke-CLI @('get', $Name)), (Invoke-CLI @('get', $Name, 'env'))) {
        Assert-Result ($summary -match 'BACKRUN_T15_LITERAL' -and $summary -notmatch 'LiteralT15|ExpandT15') 'Missing rule name or exposed value'
    }
    $text = Invoke-CLI @('info', $Name)
    Assert-Result ($text.Contains("set BACKRUN_T15_LITERAL=$literal") -and $text.Contains("expand BACKRUN_T15_EXPANDED=$template") -and
        $text -cmatch '(?m)set BACKRUN_T15_EMPTY=\r?$' -and $text -cmatch '(?m)unset PATHEXT\r?$') 'Unexpected info environment text'
    $json = Invoke-CLI @('info', '-j', $Name)
    $rules = (ConvertFrom-Json -InputObject $json).environment
    $actions = @($rules | ForEach-Object { "$($_.name)=$($_.action)" } | Sort-Object)
    Assert-Result (($actions -join ',') -eq 'BACKRUN_T15_EMPTY=set,BACKRUN_T15_EXPANDED=expand,BACKRUN_T15_LITERAL=set,PATHEXT=unset') 'Unexpected info environment rules'
    $values = @{}
    foreach ($rule in $rules) { $values[$rule.name] = $rule.value }
    Assert-Result ($values.BACKRUN_T15_LITERAL -ceq $literal -and $values.BACKRUN_T15_EXPANDED -ceq $template -and
        $values.BACKRUN_T15_EMPTY -ceq '' -and $null -eq $values.PATHEXT) 'Unexpected info environment values'

    $null = Invoke-CLI @('start', $Name)
    $seen = Wait-Observation $Name
    Wait-Ready $Name
    Assert-Result ((ConvertTo-Json -InputObject $seen.Arguments) -ceq (ConvertTo-Json -InputObject $extra)) 'Target --env argument changed'
    $checks = $seen.Environment
    Assert-Result ($checks.Literal -and $checks.Empty -and $checks.Expanded -and !$checks.PathExt) 'Target did not receive the requested environment'

    $null = Invoke-CLI @('set', $Name, 'env', 'backrun_t15_literal=changed')
    $null = Invoke-CLI @('set', $Name, 'env-expand', 'BACKRUN_T15_EXPANDED=%SystemRoot%')
    $null = Invoke-CLI @('set', $Name, 'unset-env', 'BACKRUN_T15_EMPTY')
    $null = Invoke-CLI @('reset', $Name, 'env', 'pathext')
    Assert-Result ((Invoke-CLI @('get', $Name, 'env', 'BACKRUN_T15_LITERAL')) -ceq 'changed') 'Case-insensitive update failed'
    Assert-Result ((Invoke-CLI @('get', $Name, 'env', 'BACKRUN_T15_EXPANDED')) -ceq '%SystemRoot%') 'Template update failed'
    $null = Invoke-CLI @('get', $Name, 'env', 'BACKRUN_T15_EMPTY') -Fail
    Assert-Result ((Invoke-CLI @('get', $Name, 'env')) -notmatch 'PATHEXT') 'Single reset kept a rule'
    $null = Invoke-CLI @('reset', $Name, 'env')
    $null = Invoke-CLI @('get', $Name, 'env', 'BACKRUN_T15_LITERAL') -Fail
    Assert-Result ((Get-Task $Name).Definition.Data -notmatch '<Environment\b') 'Reset retained environment XML'
    $null = Invoke-CLI @('start', $Name)
    $again = Wait-Observation $Name 2
    Wait-Ready $Name
    Assert-Result ($again.Environment.Cleared) 'Reset retained task variables'
    Remove-Demo $Name
}

function Test-T16([string] $Name) {
    $file = Join-Path $scratch '任务 备份.xml'
    $extra = @('', 'two words', 'a"b', 'with space\', '中文 & <demo>', 'hidden-arg-16')
    $pending.Add($Name)
    $null = Invoke-CLI (@('add', $Name, $helper, '-a', '-d', '说明 & <任务>', '-w', '.', '-e', 'T16.err',
        '-r', 'on-failure', '-t', '750ms', '-E', 'EMPTY=', '-X', 'TEMPLATE=%SystemRoot%;hidden-value-16',
        '-U', 'BACKRUN_T16_HIDE', '--', (Join-Path $scratch $Name), '0', '45s') + $extra)
    $source = Confirm-TestTask $Name
    $before = $source.Xml
    $data = $source.Definition.Data
    $null = Invoke-CLI @('export', $Name, $file)
    $xml = [Text.UTF8Encoding]::new($false, $true).GetString([IO.File]::ReadAllBytes($file)).TrimStart([char]0xfeff).Trim()
    $root = ([xml]$xml).DocumentElement
    Assert-Result ($root.LocalName -ceq 'BackrunTask' -and $root.NamespaceURI -ceq 'urn:backrun:export' -and
        $root.GetAttribute('version') -ceq '1' -and !$xml.Contains($runner) -and !$xml.Contains($sid)) 'Unexpected export format or machine-specific fields'
    Assert-Result ((Invoke-CLI @('export', $Name, '-')) -ceq $xml) 'File and stdout exports differ'
    [IO.File]::WriteAllText($file, 'preserve')
    $null = Invoke-CLI @('export', $Name, $file) -Fail
    Assert-Result ([IO.File]::ReadAllText($file) -ceq 'preserve') 'Default export overwrote an existing file'
    $null = Invoke-CLI @('export', $Name, $file, '-f')
    Assert-Result ([IO.File]::ReadAllText($file).Trim() -ceq $xml) 'Forced export failed'
    $null = Invoke-CLI @('export', '--force', $Name, $file)
    $null = Invoke-CLI @('import', $file) -Fail
    $null = Invoke-CLI @('import', '-d', $file) -Fail
    Assert-Result ((Get-Task $Name).Xml -ceq $before) 'Duplicate import changed an existing task'
    Remove-Demo $Name

    $pending.Add($Name)
    $null = Invoke-CLI @('import', $file, '--replace') -Fail
    $preview = Invoke-CLI @('import', $file, '--dry-run')
    Assert-Result ($preview.Contains($Name) -and $preview.Contains($helper) -and
        $preview -notmatch 'hidden-arg-16|hidden-value-16') 'Preview incomplete or exposed argument or environment values'
    $null = Invoke-CLI @('status', $Name) -Fail
    $null = Invoke-CLI @('import', $file)
    $restored = Confirm-TestTask $Name
    $def = $restored.Definition
    Assert-Result ($restored.State -eq 3 -and @(Get-Observations $Name).Count -eq 0 -and $def.Data -ceq $data -and
        $def.RegistrationInfo.Description -ceq '说明 & <任务>' -and $def.Triggers.Count -eq 1 -and
        $def.Triggers.Item(1).Enabled -and (Test-Principal $def.Triggers.Item(1).UserId)) 'Import started a task or lost saved settings'

    # An omitted setting in the replacement must revert to its default.
    $minimal = '<BackrunTask xmlns="urn:backrun:export" version="1"><Name>{0}</Name><Process><Executable>.\target\demo.exe</Executable></Process></BackrunTask>' -f $Name
    [IO.File]::WriteAllText($file, $minimal)
    $null = Invoke-CLI @('start', $Name)
    $seen = Wait-Observation $Name
    $child = Wait-Observation $Name 1 child
    Assert-Result ((ConvertTo-Json -InputObject $seen.Arguments) -ceq (ConvertTo-Json -InputObject $extra)) 'Restored arguments changed'
    $before = (Get-Task $Name).Xml
    $null = Invoke-CLI @('import', '-r', $file) -Fail
    Assert-Result ((Get-Task $Name).Xml -ceq $before -and (Test-Alive $child.PID)) 'Replacement changed or stopped a running task'
    $null = Invoke-CLI @('stop', $Name)
    $before = (Get-Task $Name).Xml
    $null = Invoke-CLI @('import', '-d', $file, '-r')
    Assert-Result ((Get-Task $Name).Xml -ceq $before) 'Replacement preview changed the task'
    [IO.File]::WriteAllText($file, $minimal.Replace('</Process>', '<Unknown/></Process>'))
    $null = Invoke-CLI @('import', $file, '--replace') -Fail
    Assert-Result ((Get-Task $Name).Xml -ceq $before) 'Invalid XML changed an existing task'

    # Replace from the other test copy. The registered supervisor must stay put.
    $alternate = if ($runner -eq $original) { $moved } else { $original }
    Copy-Item -LiteralPath $runner -Destination $alternate
    [IO.File]::WriteAllText($file, $minimal)
    $null = Invoke-CLI @('import', '--replace', $file, '--name', $Name.ToLowerInvariant()) -Program $alternate
    $updated = Confirm-TestTask $Name
    $info = Invoke-CLI @('info', '-j', $Name) | ConvertFrom-Json
    Assert-Result ($updated.Definition.Triggers.Count -eq 0 -and $info.name -ceq $Name -and $info.supervisor -ceq $runner -and
        $info.state -ceq 'Ready' -and $info.executable -ceq $helper -and $info.arguments.Count -eq 0 -and
        (Invoke-CLI @('get', $Name)) -ceq '') 'Replacement merged old settings, changed identity, or started the task'
    Remove-Demo $Name
}

function Test-T17([string] $Name) {
    $dir = Join-Path $scratch '配置 目录'
    $null = New-Item -ItemType Directory -Path $dir
    $file = Join-Path $dir 'relative.xml'
    $xml = @"
<BackrunTask xmlns="urn:backrun:export" version="1">
  <Name>$Name</Name>
  <Description>相对路径 &amp; 管道</Description>
  <Process>
    <Executable>..\target\demo.exe</Executable>
    <Arguments><Arg>.\keep.ini</Arg></Arguments>
    <WorkingDirectory>.</WorkingDirectory>
    <Stdin>.\in.bin</Stdin><Stdout>.\out.log</Stdout><Stderr>.\err.log</Stderr>
  </Process>
</BackrunTask>
"@
    [IO.File]::WriteAllText($file, $xml)
    $pending.Add($Name)
    $preview = Invoke-CLI @('import', $file, '-d')
    Assert-Result ($preview.Contains($helper) -and $preview.Contains((Join-Path $dir 'out.log'))) 'Preview did not resolve file-relative paths'
    $null = Invoke-CLI @('import', $file)
    $task = Confirm-TestTask $Name
    $clone = "$Name clone"
    $stdinName = "$Name stdin"
    $pending.Add($clone)
    $pending.Add($stdinName)
    $OutputEncoding = [Text.UTF8Encoding]::new($false)
    Push-Location -LiteralPath $scratch
    try {
        $null = & $runner export $Name - | & $runner import - -n $clone
        Assert-Result ($LASTEXITCODE -eq 0) 'PowerShell export/import pipeline failed'
        $null = $xml.Replace('..\target\demo.exe', '.\target\demo.exe') | & $runner import --name $stdinName -
        Assert-Result ($LASTEXITCODE -eq 0) 'Standard input import failed'
    } finally {
        Pop-Location
    }
    $copy = Confirm-TestTask $clone
    Assert-Result ($copy.Definition.Data -ceq $task.Definition.Data -and
        $copy.Definition.RegistrationInfo.Description -ceq '相对路径 & 管道') 'Pipeline lost saved data or Unicode text'
    $null = Confirm-TestTask $stdinName
    foreach ($item in $Name, $stdinName) {
        $base = if ($item -eq $Name) { $dir } else { $scratch }
        $info = Invoke-CLI @('info', '-j', $item) | ConvertFrom-Json
        Assert-Result ($info.executable -ceq $helper -and $info.arguments[0] -ceq '.\keep.ini' -and
            $info.workingDirectory -ceq $base -and $info.stdin -ceq (Join-Path $base 'in.bin') -and
            $info.stdout -ceq (Join-Path $base 'out.log') -and $info.stderr -ceq (Join-Path $base 'err.log')) "Wrong relative path base for $item"
    }
    Remove-Demo $stdinName
    Remove-Demo $clone
    Remove-Demo $Name
}

function Test-T18([string] $Name) {
    New-Demo $Name -Extra @('private-arg-18')
    $null = Invoke-CLI @('set', $Name, 'env', 'BACKRUN_T18=private-value-18')
    $before = (Get-Task $Name).Xml
    $json = Invoke-CLI @('check', '-j', $Name)
    $text = Invoke-CLI @('check', $Name)
    Assert-Result ($json -ceq (Invoke-CLI @('check', $Name, '--json'))) 'Check JSON options differ'
    Assert-Result ($text.Contains($helper) -and ($json + $text) -notmatch 'private-arg-18|private-value-18') 'Incomplete check or exposed secrets'
    $report = ConvertFrom-Json -InputObject $json
    $keys = @($report.checks.key | Sort-Object)
    Assert-Result ($report.name -ceq $Name -and $report.errors -eq 0 -and $report.warnings -eq 0 -and
        ($keys -join ',') -ceq 'definition,executable,stderr,stdin,stdout,supervisor,working-directory' -and
        @($report.checks | Where-Object level -cne 'ok').Count -eq 0) 'Unexpected checks for a healthy task'
    $sourceExe = (Resolve-Path -LiteralPath $Exe).ProviderPath
    $report = Invoke-CLI @('check', $Name, '-j') -Program $sourceExe | ConvertFrom-Json
    $supervisor = $report.checks | Where-Object key -eq 'supervisor'
    Assert-Result ($report.errors -eq 0 -and $report.warnings -eq 1 -and $supervisor.level -ceq 'warning' -and
        $supervisor.path -eq $runner -and (Get-Task $Name).Xml -ceq $before) 'Different supervisor was not reported or check changed the task'

    $outFile = Join-Path $scratch 'T18.log'
    $null = Invoke-CLI @('set', $Name, 'stdout', $outFile)
    $null = Invoke-CLI @('check', $Name)
    Assert-Result (!(Test-Path -LiteralPath $outFile) -and @(Get-Observations $Name).Count -eq 0) 'Check started the task or created a log'
    Remove-Demo $Name

    $missing = Join-Path $scratch 'missing-18'
    $pending.Add($Name)
    $null = Invoke-CLI @('add', $Name, 'absent-18.exe', '-o', (Join-Path $missing 'out.log'), '-i', 'absent-18.in')
    $before = (Confirm-TestTask $Name).Xml
    $report = Invoke-CLI @('check', '-j', $Name) -CheckError | ConvertFrom-Json
    $failed = @($report.checks | Where-Object level -eq 'error' | Select-Object -ExpandProperty key | Sort-Object)
    Assert-Result ($report.errors -eq 3 -and $report.checks.Count -eq 7 -and
        ($failed -join ',') -ceq 'executable,stdin,stdout') 'Check did not report all missing paths'
    $null = Invoke-CLI @('check', $Name) -CheckError
    $file = Join-Path $scratch 'T18.xml'
    $null = Invoke-CLI @('export', $Name, $file)
    $preview = Invoke-CLI @('import', $file, '--dry-run', '--replace')
    Assert-Result ($preview.Contains('3 个错误') -and $preview.Contains('absent-18.exe')) 'Import preview lost advisory runtime checks'
    Assert-Result (!(Test-Path -LiteralPath $missing) -and (Get-Task $Name).Xml -ceq $before) 'Failed checks changed the task or created a directory'
    Remove-Demo $Name
    Assert-Result ((Invoke-CLI @('check', $Name, '--json') -Fail) -ceq '') 'Missing task produced a check report'
}

function Test-T19([string] $Name) {
    # Keep both copies independent of the earlier global repair and XML fixtures.
    Copy-Item -LiteralPath $runner -Destination $repairCopy
    $peer = "$Name peer"
    New-Demo $peer
    $other = (Get-Task $peer).Xml
    New-Demo $Name -Extra @('--probe-runtime', 'a b', '中文')
    $null = Invoke-CLI @('set', $Name, 'description', '保留说明')
    $null = Invoke-CLI @('set', $Name, 'env', 'BACKRUN_T19=keep')
    $settings = Invoke-CLI @('export', $Name, '-')
    $before = (Get-Task $Name).Xml
    $null = Invoke-CLI @('repair', $Name) -Program $repairCopy
    $preview = Invoke-CLI @('repair', '-d', $Name, '--rebind') -Program $repairCopy
    Assert-Result ($preview.Contains($runner) -and $preview.Contains($repairCopy) -and
        (Get-Task $Name).Xml -ceq $before) 'Repair changed a valid supervisor or rebind preview failed'

    # The EXEs have identical fingerprints. Check the actual process paths
    # as well as the registration, before and after the next start.
    $null = Invoke-CLI @('start', $Name)
    $first = Wait-Observation $Name
    $live = Wait-RuntimePhase $Name 'running'
    Assert-Result ($live.supervisorPid -eq $first.Parent -and $live.processPid -eq $first.PID -and
        (Get-Process -Id $first.Parent).Path -eq $runner) 'Unexpected initial supervisor or target'
    $before = (Get-Task $Name).Xml
    $null = Invoke-CLI @('repair', $Name) -Program $repairCopy
    $preview = Invoke-CLI @('repair', $Name, '--rebind', '--dry-run') -Program $repairCopy
    Assert-Result ($preview.Contains($runner) -and $preview.Contains($repairCopy) -and
        (Get-Task $Name).Xml -ceq $before) 'Ordinary repair or rebind preview changed a running task'
    $null = Invoke-CLI @('repair', '--rebind', $Name.ToLowerInvariant()) -Program $repairCopy
    Assert-Result ((Confirm-TestTask $Name).Definition.Actions.Item(1).Path -eq $repairCopy -and
        (Invoke-CLI @('export', $Name, '-')) -ceq $settings -and (Get-Task $peer).Xml -ceq $other) 'Rebind changed settings or another task'
    $current = Wait-RuntimePhase $Name 'running'
    Assert-Result ($current.supervisorPid -eq $first.Parent -and $current.processPid -eq $first.PID -and
        $current.startedAt -eq $live.startedAt -and (Get-Process -Id $first.Parent).Path -eq $runner -and
        (Test-Alive $first.PID)) 'Rebind interrupted the running supervisor or target'
    $null = Invoke-CLI @('stop', $Name) -Program $repairCopy
    Wait-Result { !(Test-Alive $first.Parent) -and !(Test-Alive $first.PID) } 'original instance to stop after rebind'

    $null = Invoke-CLI @('start', $Name)
    $second = Wait-Observation $Name 2
    $next = Wait-RuntimePhase $Name 'running'
    Assert-Result ($next.supervisorPid -eq $second.Parent -and $next.processPid -eq $second.PID -and
        (Get-Process -Id $second.Parent).Path -eq $repairCopy) 'New supervisor was not used on the next start'
    $null = Invoke-CLI @('stop', $Name)

    # Break both paths deliberately. A named repair may only change its target.
    $null = Invoke-CLI @('repair', $peer, '-b') -Program $repairCopy
    $other = (Confirm-TestTask $peer).Xml
    $before = (Get-Task $Name).Xml
    Rename-Item -LiteralPath $repairCopy -NewName 'T19 已移动.exe'
    $preview = Invoke-CLI @('repair', $Name, '--dry-run')
    Assert-Result ($preview.Contains($runner) -and $preview.Contains($repairCopy) -and
        (Get-Task $Name).Xml -ceq $before) 'Named repair preview wrote the task or omitted paths'
    $null = Invoke-CLI @('repair', $Name)
    $repaired = Confirm-TestTask $Name
    Assert-Result ($repaired.Definition.Actions.Item(1).Path -eq $runner -and
        (Invoke-CLI @('export', $Name, '-')) -ceq $settings -and (Get-Task $peer).Xml -ceq $other) 'Named repair changed settings or another task'
    Remove-Demo $peer
    Remove-Demo $Name
    $null = Invoke-CLI @('repair', $Name) -Fail
}

function Test-T20([string] $Name) {
    $normal = "$Name] O'Brien & 服务"
    Assert-Result ((Invoke-CLI @('events', '-j', $Name)) -ceq '[]') 'Expected an empty event history'
    New-Demo $normal -Extra @('must-not-be-logged')
    $null = Invoke-CLI @('set', $normal, 'env', 'BACKRUN_T20_HIDDEN=must-not-be-logged')
    $null = Invoke-CLI @('start', $normal)
    $null = Wait-Observation $normal
    Wait-Ready $normal
    Remove-Demo $normal

    # Generate newer events for the shorter, similarly named task. A filtered
    # limit must be applied only after matching the complete task name.
    New-Demo $Name -Extra @('--probe-stop')
    $null = Invoke-CLI @('start', $Name)
    $null = Wait-Observation $Name
    $null = Invoke-CLI @('stop', $Name)
    $null = Invoke-CLI @('stop', $Name)
    Remove-Demo $Name

    $records = @(Invoke-CLI @('events', '--json') | ConvertFrom-Json |
        Where-Object { $_.name -cin @($Name, $normal) })
    Assert-Result (($records.id -join ',') -ceq '301,302,301,304,303') 'Wrong lifecycle order, missing records or duplicate stop'
    foreach ($record in $records) {
        Assert-Result ($record.scope -ceq 'task' -and $record.level -ceq 'info' -and $record.time -and $record.message -and
            $record.message -notlike '*must-not-be-logged*') 'Missing lifecycle fields or sensitive values logged'
    }
    $reverse = @(Invoke-CLI @('events', '--reverse', '-j', $normal) | ConvertFrom-Json)
    Assert-Result (($reverse.id -join ',') -ceq '302,301') 'Reverse order or named task scope incorrect'
    $one = @(Invoke-CLI @('events', '-n', '1', $normal.ToLowerInvariant(), '-j') | ConvertFrom-Json)
    Assert-Result ($one.Count -eq 1 -and $one[0].name -ceq $normal -and $one[0].id -eq 302) 'Limit before name filter or deleted task history lost'
    $text = Invoke-CLI @('events', $Name, '--limit=0')
    $newest = Invoke-CLI @('events', $Name, '-r')
    Assert-Result ($text.Contains($Name) -and -not $text.Contains($normal) -and
        $text -match '(?s)\t301\t.*\t303\t' -and $newest -match '(?s)\t303\t.*\t301\t') 'Wrong task name or text order'
}

function Test-T21([string] $Name) {
    $secret = "T21-hidden-$id"
    $file = Join-Path $scratch 'T21.xml'
    New-Demo $Name -Extra @($secret)
    $null = Invoke-CLI @('set', $Name, 'env', "BACKRUN_T21=$secret")
    $null = Invoke-CLI @('export', $Name, $file)
    $null = Invoke-CLI @('import', $file, '--replace', '--dry-run')
    Remove-Demo $Name

    # Use the emitting process IDs to distinguish other concurrent CLI or GUI activity.
    $since = Get-Date
    $failed = $first = $second = 0
    $null = Invoke-CLI @('import', (Join-Path $scratch "$secret.xml")) -Fail -ProcessID ([ref] $failed)
    $system = @(Invoke-CLI @('events', '-s', '-j') -ProcessID ([ref] $first) | ConvertFrom-Json)
    $all = @(Invoke-CLI @('events', '-j') -ProcessID ([ref] $second) | ConvertFrom-Json)
    $events = @(Get-WinEvent -FilterHashtable @{LogName='Application'; StartTime=$since} |
        Where-Object { $_.ProviderName -ceq 'Backrun' })
    $failure = @($events | Where-Object ProcessId -EQ $failed)
    foreach ($item in $failure) {
        Assert-Result ($item.Properties.Count -eq 2 -and !$item.Properties[1].Value.Contains($secret) -and
            ($item.Properties[1].Value | ConvertFrom-Json).v -eq 1) 'Missing structured program event or secret in event data'
    }
    Assert-Result (($failure.Id -join ',') -ceq '402,501,401' -and
        $failure[1].Properties[0].Value.Contains('import')) 'CLI failure lifecycle or command missing'
    Assert-Result (@($events | Where-Object { $_.ProcessId -in @($first, $second) }).Count -eq 0) 'Event queries wrote new events'
    Assert-Result (@($system | Where-Object { $_.scope -cne 'system' -or $_.name }).Count -eq 0) 'Task event in system-only history'
    foreach ($history in $system, $all) {
        $changes = @($history | Where-Object { $_.scope -ceq 'system' -and $_.message.Contains($Name) })
        Assert-Result (($changes.id -join ',') -ceq '403,404,405') 'Missing task change or preview logged a write'
        Assert-Result (@($history | Where-Object { $_.message.Contains($secret) }).Count -eq 0) 'Argument, environment or error details leaked'
    }
    Assert-Result ((Invoke-CLI @('events', $Name, '-j')) -ceq '[]') 'Named task history included management events'
    $null = Invoke-CLI @('events', '--system', $Name) -Fail
}

function Wait-RuntimePhase([string] $Name, [string] $Phase) {
    $timer = [Diagnostics.Stopwatch]::StartNew()
    do {
        $status = Invoke-CLI @('status', $Name.ToLowerInvariant(), '-j') | ConvertFrom-Json
        if ($null -ne $status.runtime -and $status.runtime.phase -ceq $Phase) {
            Assert-Result ($status.name -ceq $Name -and $status.state -ceq 'Running') "Lost scheduler state during $Phase"
            return $status.runtime
        }
        Start-Sleep -Milliseconds 100
    } while ($timer.Elapsed.TotalSeconds -lt 10)
    throw "Timed out waiting for $Name runtime phase $Phase"
}

function Test-T22([string] $Name) {
    New-Demo $Name -Code 23 -Hold '3s' -Extra @('--probe-runtime', 'private-arg-22')
    $null = Invoke-CLI @('set', $Name, 'restart', 'on-failure')
    $null = Invoke-CLI @('set', $Name, 'restart-delay', '4s')
    $before = (Get-Task $Name).Xml
    $json = Invoke-CLI @('status', '--json', $Name)
    Assert-Result ($json -ceq (Invoke-CLI @('status', $Name, '-j')) -and !$json.Contains('private-arg-22')) 'status JSON aliases differ or arguments exposed'
    $fresh = ConvertFrom-Json -InputObject $json -NoEnumerate
    Assert-Result ($fresh -is [pscustomobject] -and $fresh.name -ceq $Name -and $fresh.state -ceq 'Ready' -and
        !$fresh.autostart -and $null -eq $fresh.lastRun -and $null -eq $fresh.lastResult -and $null -eq $fresh.runtime) 'Unexpected fresh status'

    $null = Invoke-CLI @('start', $Name)
    $first = Wait-Observation $Name
    $live = Wait-RuntimePhase $Name 'running'
    $info = Invoke-CLI @('info', $Name, '--json') -Program (Resolve-Path -LiteralPath $Exe).ProviderPath | ConvertFrom-Json
    $build = Invoke-CLI @('version')
    Assert-Result ($live.version -match '^\d+\.\d+\.\d+$' -and $build.StartsWith("Backrun $($live.version)") -and
        $live.revision -is [string] -and (!$live.revision -or $build.Contains($live.revision)) -and
        $live.modified -is [bool]) 'Unexpected supervisor build metadata'
    Assert-Result ($live.supervisorPid -eq $first.Parent -and $live.processPid -eq $first.PID -and
        $live.startedAt -and $live.uptimeSeconds -ge 0 -and $live.restartCount -eq 0 -and $null -eq $live.nextRestartAt -and
        $info.runtime.supervisorPid -eq $first.Parent -and $info.runtime.processPid -eq $first.PID -and
        $info.runtime.startedAt -eq $live.startedAt) 'Wrong first round or inconsistent runtime from another CLI copy'
    $text = Invoke-CLI @('status', $Name)
    Assert-Result ($text.Contains([string]$first.Parent) -and $text.Contains([string]$first.PID) -and
        !$text.Contains('private-arg-22')) 'Missing PIDs or unexpected arguments in text status'

    # Release only this starter. Its successor stays in the Job after the starter exits.
    [IO.File]::WriteAllText((Join-Path $scratch "$Name.release-$($first.PID)"), '')
    $child = Wait-Observation $Name 1 child
    $handoff = Wait-RuntimePhase $Name 'handoff'
    Assert-Result ((Test-Alive $child.PID) -and $handoff.supervisorPid -eq $first.Parent -and
        $null -eq $handoff.processPid -and $handoff.startedAt -eq $live.startedAt -and
        $null -eq $handoff.nextRestartAt -and $handoff.restartCount -eq 0) 'Handoff reported stale PID or a premature restart'

    $null = Wait-Observation $Name 1 done
    $waiting = Wait-RuntimePhase $Name 'waiting'
    Start-Sleep -Milliseconds 1100
    $still = (Invoke-CLI @('info', '-j', $Name) | ConvertFrom-Json).runtime
    Assert-Result ($waiting.supervisorPid -eq $first.Parent -and $null -eq $waiting.processPid -and
        $waiting.restartCount -eq 0 -and $waiting.nextRestartAt -and $waiting.uptimeSeconds -ge 2 -and
        $still.phase -ceq 'waiting' -and $still.nextRestartAt -eq $waiting.nextRestartAt -and
        $still.uptimeSeconds -eq $waiting.uptimeSeconds) 'Incorrect restart deadline or uptime included retry delay'

    $second = Wait-Observation $Name 2
    $again = Wait-RuntimePhase $Name 'running'
    Assert-Result ($again.supervisorPid -eq $first.Parent -and $again.processPid -eq $second.PID -and
        $again.startedAt -ne $live.startedAt -and $again.restartCount -eq 1 -and $null -eq $again.nextRestartAt) 'Automatic restart retained stale round details'
    $null = Invoke-CLI @('stop', $Name)
    foreach ($command in 'status', 'info') {
        $stopped = Invoke-CLI @($command, $Name, '--json') | ConvertFrom-Json
        Assert-Result ($stopped.state -ceq 'Ready' -and $null -eq $stopped.runtime) "$command retained runtime after stop"
    }
    Assert-Result ((Get-Task $Name).Xml -ceq $before) 'Runtime changed the task definition'
    Remove-Demo $Name
}

function Test-T23([string] $Name) {
    # Query from alternate CLIs without touching the registered supervisor.
    $other = Join-Path $scratch 'T23 version.exe'
    & go -C $PSScriptRoot build -ldflags '-X=github.com/amorphobia/backrun/internal/version.Number=0.0.0-test' -o $other ..
    Assert-Result ($LASTEXITCODE -eq 0) 'Could not build the alternate query program'
    $alternate = 'target\T23 alternate.exe'
    Copy-Item -LiteralPath $helper -Destination (Join-Path $scratch $alternate)
    $base = @((Join-Path $scratch $Name), '23', '0s')
    $initial = @('--probe-runtime', 'private-original-23')
    $edited = @('--probe-runtime', 'private-edited-23', '', 'two words', 'a"b', '--help', '--')
    New-Demo $Name -Code 23 -Extra $initial
    $null = Invoke-CLI @('set', $Name, 'restart', 'on-failure')
    $null = Invoke-CLI @('set', $Name, 'restart-delay', '1s')
    $null = Invoke-CLI @('start', $Name)
    $first = Wait-Observation $Name
    $live = Wait-RuntimePhase $Name 'running'
    Assert-Result ($live.configState -ceq 'applied' -and $live.changedKeys -is [array] -and $live.changedKeys.Count -eq 0 -and
        $live.versionState -ceq 'same') 'Unexpected initial configuration or build comparison'
    # The runner is a byte-for-byte copy of $Exe, even for builds with uncommitted changes.
    $copy = (Invoke-CLI @('status', $Name, '-j') -Program (Resolve-Path -LiteralPath $Exe).ProviderPath | ConvertFrom-Json).runtime
    Assert-Result ($copy.versionState -ceq 'same' -and $copy.supervisorPid -eq $first.Parent) 'Identical EXE at a different path did not match'
    # Appending data changes the file digest while preserving the embedded build metadata.
    $changed = Join-Path $scratch 'T23 changed.exe'
    Copy-Item -LiteralPath $runner -Destination $changed
    [IO.File]::AppendAllText($changed, 'T23')
    Assert-Result ((Invoke-CLI @('version') -Program $changed) -ceq (Invoke-CLI @('version'))) 'Build metadata changed unexpectedly'
    $changedView = (Invoke-CLI @('status', $Name, '-j') -Program $changed | ConvertFrom-Json).runtime
    Assert-Result ($changedView.versionState -ceq 'different' -and $changedView.supervisorPid -eq $first.Parent) 'Changed EXE with identical build metadata matched'
    $otherView = (Invoke-CLI @('info', $Name, '-j') -Program $other | ConvertFrom-Json).runtime
    Assert-Result ($otherView.versionState -ceq 'different' -and $otherView.configState -ceq 'applied' -and
        $otherView.supervisorPid -eq $first.Parent) 'Different CLI version changed the configuration comparison'

    $null = Invoke-CLI @('set', $Name, 'description', 'T23 metadata')
    $null = Invoke-CLI @('set', $Name, 'autostart', 'true')
    $null = Invoke-CLI @('set', $Name, 'restart-delay', '1000ms')
    $null = Invoke-CLI @('set', $Name, 'working-directory', (Split-Path $helper))
    $meta = Wait-RuntimePhase $Name 'running'
    Assert-Result ($meta.configState -ceq 'applied' -and $meta.changedKeys.Count -eq 0 -and
        $meta.processPid -eq $first.PID) 'Metadata or equivalent settings marked the running configuration as changed'
    $null = Invoke-CLI @('reset', $Name, 'autostart')

    $null = Invoke-CLI @('set', $Name, 'executable', $alternate)
    Assert-Result ((Invoke-CLI @('get', $Name, 'executable')) -ceq (Join-Path $scratch $alternate)) 'Relative executable not resolved'
    $null = Invoke-CLI @('reset', $Name, 'executable') -Fail
    $null = Invoke-CLI (@('set', $Name, 'arguments', '--') + $base + $edited)
    $line = Invoke-CLI @('get', $Name, 'arguments')
    Assert-Result ($line.EndsWith(' --probe-runtime private-edited-23 "" "two words" a\"b --help --')) 'Lost Windows argument boundaries'
    $null = Invoke-CLI @('set', $Name, 'env', 'BACKRUN_T23_PRIVATE=private-value-23')
    $null = Invoke-CLI @('set', $Name, 'working-directory', '.')
    $json = Invoke-CLI @('status', '-j', $Name)
    $text = Invoke-CLI @('status', $Name)
    Assert-Result (($json + $text) -notmatch 'private-|BACKRUN_T23_PRIVATE|T23 alternate') 'Status disclosed a configuration value or variable name'
    $saved = Invoke-CLI @('info', $Name, '--json') | ConvertFrom-Json
    foreach ($runtime in (ConvertFrom-Json -InputObject $json).runtime, $saved.runtime) {
        $keys = ($runtime.changedKeys | Sort-Object) -join ','
        Assert-Result ($runtime.configState -ceq 'pending' -and $runtime.processPid -eq $first.PID -and
            $runtime.supervisorPid -eq $first.Parent -and $keys -ceq 'arguments,env,executable,working-directory') 'Expected only changed keys without a restart'
    }

    $null = Invoke-CLI @('set', $Name, 'executable', $helper)
    $null = Invoke-CLI @('reset', $Name, 'working-directory')
    $null = Invoke-CLI @('reset', $Name, 'env')
    $null = Invoke-CLI (@('set', $Name, 'arguments', '--') + $base + $initial)
    $restored = Wait-RuntimePhase $Name 'running'
    Assert-Result ($restored.configState -ceq 'applied' -and $restored.changedKeys.Count -eq 0 -and
        $restored.processPid -eq $first.PID) 'Restoring the initial settings did not clear the pending state'

    # Automatic retries reuse the supervisor's first configuration. An explicit restart reads the edit.
    $null = Invoke-CLI (@('set', $Name, 'arguments', '--') + $base + $edited)
    [IO.File]::WriteAllText((Join-Path $scratch "$Name.release-$($first.PID)"), '')
    $second = Wait-Observation $Name 2
    $retry = Wait-RuntimePhase $Name 'running'
    Assert-Result ($retry.supervisorPid -eq $first.Parent -and $retry.processPid -eq $second.PID -and $retry.restartCount -eq 1 -and
        $retry.configState -ceq 'pending' -and ($retry.changedKeys -join ',') -ceq 'arguments' -and
        ($second.Arguments -join ',') -ceq ($initial -join ',')) 'Automatic retry lost the original configuration'
    $null = Invoke-CLI @('restart', $Name)
    $third = Wait-Observation $Name 3
    $applied = Wait-RuntimePhase $Name 'running'
    Assert-Result ($applied.processPid -eq $third.PID -and $applied.restartCount -eq 0 -and
        $applied.configState -ceq 'applied' -and $applied.changedKeys.Count -eq 0 -and
        (ConvertTo-Json -InputObject $third.Arguments) -ceq (ConvertTo-Json -InputObject $edited)) 'Explicit restart did not apply edited arguments'
    $null = Invoke-CLI @('stop', $Name)
    $null = Invoke-CLI @('reset', $Name, 'arguments')
    Assert-Result ((Invoke-CLI @('get', $Name, 'arguments')) -ceq '') 'Reset did not clear arguments'
    $null = Invoke-CLI @('set', $Name, 'arguments', '--', 'test')
    $null = Invoke-CLI @('set', $Name, 'arguments', '--')
    Assert-Result ((Invoke-CLI @('info', '-j', $Name) | ConvertFrom-Json).arguments.Count -eq 0) 'Empty replacement left arguments'
    Remove-Demo $Name
}

function Test-T24([string] $Name) {
    $pending.Add($Name)
    $null = Invoke-CLI @('add', $Name, $helper, '-r', 'on-failure', '-t', '2s', '-m', '5s', '-n', '3', '-s', '2m',
        '--', (Join-Path $scratch $Name), '23', '0s', '--probe-runtime')
    $null = Confirm-TestTask $Name
    $file = Join-Path $scratch 'T24.xml'
    $null = Invoke-CLI @('export', $Name, $file)
    $null = Invoke-CLI @('set', $Name, 'restart-delay', '6s') -Fail
    $null = Invoke-CLI @('reset', $Name, 'restart-limit')
    Assert-Result ((Invoke-CLI @('get', $Name, 'restart-limit')) -ceq '0') 'Reset did not remove the restart limit'
    $null = Invoke-CLI @('import', $file, '--replace')
    $null = Confirm-TestTask $Name
    $info = Invoke-CLI @('info', $Name, '-j') | ConvertFrom-Json
    Assert-Result ($info.restartMaxDelay -ceq '5s' -and $info.restartLimit -eq 3 -and
        $info.restartResetAfter -ceq '2m') 'Restart settings lost in XML round trip'

    # A scheduled retry does not count until its process actually starts.
    $null = Invoke-CLI @('start', $Name)
    $run = Wait-Observation $Name
    $delays = @(2, 4, 5)
    for ($i = 0; $i -lt $delays.Count; $i++) {
        $released = [DateTimeOffset]::UtcNow.ToUnixTimeMilliseconds()
        [IO.File]::WriteAllText((Join-Path $scratch "$Name.release-$($run.PID)"), '')
        $waiting = Wait-RuntimePhase $Name 'waiting'
        Assert-Result ($waiting.supervisorPid -eq $run.Parent -and $waiting.restartCount -eq $i -and
            $waiting.consecutiveRestarts -eq $i -and $waiting.restartLimit -eq 3 -and
            $waiting.restartDelay -ceq "$($delays[$i])s") "Wrong backoff or counters after $i restarts"
        $run = Wait-Observation $Name ($i + 2)
        Assert-Result ($run.Parent -eq $waiting.supervisorPid -and
            $run.Millis -ge $released + 1000 * $delays[$i] - 50) "Early or duplicate launch after $i restarts"
    }
    [IO.File]::WriteAllText((Join-Path $scratch "$Name.release-$($run.PID)"), '')
    Wait-Ready $Name 23
    Assert-Result (@(Get-Observations $Name).Count -eq 4) 'Expected one initial launch and exactly three retries'
    $events = @(Invoke-CLI @('events', $Name, '-j') | ConvertFrom-Json)
    $limit = @($events | Where-Object id -EQ 105)
    Assert-Result (202 -in $events.id -and $limit.Count -eq 1 -and $limit[0].level -ceq 'error' -and
        $limit[0].message -match '3.*23') 'Missing retry warning, limit or final exit code in the task log'
    Remove-Demo $Name

    # A stable second run restores the retry budget and initial delay, even with pending edits.
    $stable = "$Name stable"
    $pending.Add($stable)
    $null = Invoke-CLI @('add', $stable, $helper, '--restart', 'always', '--restart-delay', '4s',
        '--restart-max-delay', '8s', '--restart-limit', '1', '--restart-reset-after', '4s',
        '--', (Join-Path $scratch $stable), '0', '0s', '--probe-runtime')
    $null = Confirm-TestTask $stable
    $null = Invoke-CLI @('start', $stable)
    $first = Wait-Observation $stable
    [IO.File]::WriteAllText((Join-Path $scratch "$stable.release-$($first.PID)"), '')
    $second = Wait-Observation $stable 2
    $live = Wait-RuntimePhase $stable 'running'
    Assert-Result ($live.consecutiveRestarts -eq 1 -and $live.restartCount -eq 1) 'First retry not counted'
    $null = Invoke-CLI @('set', $stable, 'restart-limit', '2')
    $null = Invoke-CLI @('set', $stable, 'restart-max-delay', '10s')
    $null = Invoke-CLI @('set', $stable, 'restart-reset-after', '2m')
    Wait-Result {
        $runtime = (Invoke-CLI @('status', $stable, '-j') | ConvertFrom-Json).runtime
        $null -ne $runtime -and $runtime.uptimeSeconds -ge 4 -and $runtime.consecutiveRestarts -eq 0
    } 'stable run to reset the consecutive restart count'
    $live = Wait-RuntimePhase $stable 'running'
    Assert-Result ($live.restartCount -eq 1 -and $live.restartLimit -eq 1 -and $live.configState -ceq 'pending' -and
        (($live.changedKeys | Sort-Object) -join ',') -ceq 'restart-limit,restart-max-delay,restart-reset-after') 'Pending edits changed the active policy'
    [IO.File]::WriteAllText((Join-Path $scratch "$stable.release-$($second.PID)"), '')
    $waiting = Wait-RuntimePhase $stable 'waiting'
    Assert-Result ($waiting.restartDelay -ceq '4s' -and $waiting.consecutiveRestarts -eq 0 -and
        $waiting.restartCount -eq 1) 'Stable run did not reset the backoff or lost the lifetime count'
    $null = Invoke-CLI @('stop', $stable)
    Assert-Result (@(Get-Observations $stable).Count -eq 2 -and !(Test-Alive $first.Parent)) 'Stop did not interrupt the retry'
    Remove-Demo $stable
}

function Test-T25([string] $Name) {
    # Only the CLI under test gets EDITOR. Never launch the user's real editor.
    $editor = '"{0}" "{1}" editor 250ms --flag "带 空格"' -f $helper, (Join-Path $scratch $Name)
    $outFile = Join-Path $scratch 'T25 输出 & (1).log'
    $errFile = Join-Path $scratch 'T25 错误.err'

    function Assert-Editor([string[]] $Argv, [string] $Path, [switch] $Changed) {
        $result = Invoke-CLI (@('log') + $Argv) -Editor $editor -Details
        $seen = @(Get-Observations $Name 'editor' | Where-Object Parent -EQ $result.PID)
        Assert-Result ($seen.Count -eq 1 -and $seen[0].Millis -le $result.ExitMillis) "CLI did not wait for one EDITOR invocation for $Argv"
        $received = $seen[0].Arguments
        Assert-Result ($received.Count -eq 3 -and $received[0] -ceq '--flag' -and $received[1] -ceq '带 空格' -and
            $received[2] -ceq $Path) "Unexpected editor arguments for $Argv"
        if ($Changed) {
            Assert-Result ($result.Diagnostic.Contains('stdout') -and $result.Diagnostic.Contains('已保存')) 'Missing pending output path warning'
        } else {
            Assert-Result (!$result.Diagnostic) "Unexpected editor warning for $Argv"
        }
    }

    New-Demo $Name -Extra @('--probe-runtime')
    $null = Invoke-CLI @('log', $Name) -Editor $editor -Fail
    $null = Invoke-CLI @('set', $Name, 'stderr', $errFile)
    [IO.File]::WriteAllText($errFile, 'errors')
    $null = Invoke-CLI @('log', $Name, '-o') -Editor $editor -Fail
    Assert-Editor @($Name) $errFile
    $null = Invoke-CLI @('set', $Name, 'stdout', $outFile)
    $null = Invoke-CLI @('log', $Name) -Editor $editor -Fail
    Assert-Result (!(Test-Path -LiteralPath $outFile)) 'Missing stdout was created'
    [IO.File]::WriteAllText($outFile, 'output')
    $before = (Get-Task $Name).Xml
    foreach ($flag in '-s', '-j', '--reverse', '--limit=2') {
        $bad = Invoke-CLI @('log', $Name, $flag) -Editor $editor -Fail -Details
        Assert-Result ($bad.Code -eq 2) "log still accepts event flag $flag"
    }
    Assert-Result (@(Get-Observations $Name 'editor').Count -eq 1) 'An invalid request opened the editor'
    Assert-Editor @($Name) $outFile
    Assert-Editor @('-o', $Name) $outFile
    Assert-Editor @($Name, '--stdout') $outFile
    Assert-Editor @($Name, '-e') $errFile
    Assert-Editor @('--stderr', '--', $Name) $errFile
    Assert-Result ((Get-Task $Name).Xml -ceq $before -and [IO.File]::ReadAllText($outFile) -ceq 'output' -and
        [IO.File]::ReadAllText($errFile) -ceq 'errors') 'log modified the task or its output files'

    $null = Invoke-CLI @('start', $Name)
    $null = Wait-Observation $Name
    $null = Invoke-CLI @('set', $Name, 'stdout', $errFile)
    Assert-Editor @($Name) $errFile -Changed
    Assert-Editor @('-e', $Name) $errFile
    $null = Invoke-CLI @('stop', $Name)
    Remove-Demo $Name
}

function Test-T26([string] $Name) {
    $clone = "$Name 副本"
    $login = "$Name 自启副本"
    $renamed = "$Name 新名称"
    $disabled = "$Name 禁用"
    $alternate = if ($runner -eq $original) { $moved } else { $original }
    if (!(Test-Path -LiteralPath $alternate)) { Copy-Item -LiteralPath $runner -Destination $alternate }
    $base = @((Join-Path $scratch $Name), '0', '0s')
    $edited = @('', 'two words', 'a"b', '中文', '--help')
    [IO.File]::WriteAllText((Join-Path $scratch 'T26.in'), 'test input')
    $pending.Add($Name)
    $null = Invoke-CLI (@('add', $Name, $helper, '-a', '-d', '说明 & <T26>', '-w', '.', '-i', 'T26.in',
        '-o', 'T26.log', '-e', 'T26.err', '-E', 'EMPTY=', '-X', 'TEMPLATE=%SystemRoot%', '-U', 'BACKRUN_T26_HIDE',
        '-r', 'on-failure', '-t', '3s', '-m', '12s', '-n', '2', '-s', '2m', '--') + $base + '--probe-runtime') -Program $alternate
    $null = Confirm-TestTask $Name
    $null = Invoke-CLI @('start', $Name)
    $first = Wait-Observation $Name
    $null = Invoke-CLI (@('set', $Name, 'arguments', '--') + $base + $edited)
    $source = Confirm-TestTask $Name
    $before = $source.Xml
    $data = $source.Definition.Data

    # Copy the saved edit without interrupting the original or inheriting its run history.
    $pending.Add($clone)
    $null = Invoke-CLI @('copy', $Name.ToLowerInvariant(), $clone)
    $copy = Confirm-TestTask $clone
    $copyXml = $copy.Xml
    $info = Invoke-CLI @('info', $clone, '-j') | ConvertFrom-Json
    Assert-Result ($copy.Definition.Data -ceq $data -and $info.description -ceq '说明 & <T26>' -and
        $copy.Definition.Triggers.Count -eq 0 -and !$info.autostart -and $info.supervisor -ceq $runner -and
        $info.state -ceq 'Ready' -and $null -eq $info.runtime -and $null -eq $info.lastRun -and
        $null -eq $info.lastResult) 'Copy lost settings, inherited autostart or shared runtime state'
    $pending.Add($renamed)
    $null = Invoke-CLI @('rename', $Name, $renamed) -Fail
    $null = Invoke-CLI @('status', $renamed) -Fail
    Assert-Result ((Get-Task $Name).Xml -ceq $before -and (Test-Alive $first.PID) -and
        @(Get-Observations $Name).Count -eq 1) 'Copy or rejected rename changed the running instance'
    [IO.File]::WriteAllText((Join-Path $scratch "$Name.release-$($first.PID)"), '')
    Wait-Ready $Name

    $before = (Confirm-TestTask $Name).Xml
    foreach ($command in 'copy', 'rename') {
        $null = Invoke-CLI @($command, $Name, $Name.ToLowerInvariant()) -Fail
        $null = Invoke-CLI @($command, $Name, $clone.ToUpperInvariant()) -Fail
        Assert-Result ((Get-Task $Name).Xml -ceq $before -and (Get-Task $clone).Xml -ceq $copyXml) "$command changed a conflicting registration"
    }

    function Assert-Renamed([string] $Old, [string] $New, [string] $Supervisor) {
        $task = Confirm-TestTask $New
        $def = $task.Definition
        Assert-Result ($task.Name -ceq $New -and $def.RegistrationInfo.URI -ceq $task.Path -and
            $def.Actions.Item(1).Path -ceq $Supervisor -and $def.Actions.Item(1).Arguments -ceq ('run "{0}"' -f $New) -and
            $def.Data -ceq $data -and $def.RegistrationInfo.Description -ceq '说明 & <T26>' -and
            $def.Triggers.Count -eq 1 -and $def.Triggers.Item(1).Enabled -and
            (Test-Principal $def.Triggers.Item(1).UserId)) "Rename changed settings or retained stale task identity for $New"
        try {
            $null = Get-Task $Old
            throw "Old registration still present after rename: $Old"
        } catch {
            if ($_.Exception.GetBaseException().HResult -notin 0x80070002, 0x80070003) { throw }
        }
        $null = $pending.Remove($Old)
        return $task
    }

    $null = Invoke-CLI @('rename', $Name.ToLowerInvariant(), $renamed)
    $new = Assert-Renamed $Name $renamed $alternate
    $events = @(Invoke-CLI @('events', $Name, '-j') | ConvertFrom-Json)
    Assert-Result ($new.State -eq 3 -and 301 -in $events.id -and 302 -in $events.id -and
        (Invoke-CLI @('events', $renamed, '-j')) -ceq '[]') 'Rename started the task or moved its event history'
    $null = Invoke-CLI @('start', $renamed)
    # The program's own arguments still name the original observation file.
    Wait-Result { @(Get-Observations $Name).Count -ge 2 } 'renamed task to launch'
    Wait-Ready $renamed
    $runs = @(Get-Observations $Name)
    Assert-Result ($runs.Count -eq 2 -and $runs[1].Directory -eq $scratch -and
        (ConvertTo-Json -InputObject $runs[1].Arguments) -ceq (ConvertTo-Json -InputObject $edited)) 'Renamed task did not run with the saved arguments'
    Remove-Demo $renamed

    # Explicit autostart on a copy is independent of whether the task is enabled.
    $pending.Add($login)
    $null = Invoke-CLI @('copy', $clone, '-a', $login)
    $auto = Confirm-TestTask $login
    Assert-Result ($auto.State -eq 3 -and $auto.Definition.Triggers.Count -eq 1 -and
        (Get-Task $clone).Xml -ceq $copyXml) 'Explicit autostart changed the source or started the copy'
    $auto.Enabled = $false
    Wait-Result { (Get-Task $login).State -eq 1 } 'temporary copy to become disabled'
    $pending.Add($disabled)
    $null = Invoke-CLI @('rename', $login, $disabled) -Program $alternate
    $off = Assert-Renamed $login $disabled $runner
    Assert-Result ($off.State -eq 1 -and !$off.Enabled) 'Rename re-enabled a disabled task'
    Remove-Demo $disabled
    Remove-Demo $clone
}

function Test-T27([string] $Name) {
    $broken = "$Name 故障"
    $active = "$Name 运行"
    $log = Join-Path $scratch 'T27.log'
    New-Demo $Name
    $null = Invoke-CLI @('set', $Name, 'stdout', $log)
    # Two failed paths on the same task must count as just one failed task.
    $pending.Add($broken)
    $null = Invoke-CLI @('add', $broken, 'absent-27.exe', '-i', 'absent-27.in')
    New-Demo $active -Hold '3m' -Extra @('private-arg-27')
    $null = Invoke-CLI @('start', $active)
    $child = Wait-Observation $active 1 child
    $live = Wait-RuntimePhase $active 'handoff'
    $null = Invoke-CLI @('set', $active, 'env', 'BACKRUN_T27_PRIVATE=private-value-27')
    $before = @{}
    foreach ($task in $Name, $broken, $active) { $before[$task] = (Confirm-TestTask $task).Xml }

    $since = (Get-Date).AddSeconds(-1)
    $queryPids = @()
    $single = Invoke-CLI @('check', $active, '-j') | ConvertFrom-Json
    Assert-Result ((($single.PSObject.Properties.Name | Sort-Object) -join ',') -ceq 'checks,errors,name,warnings' -and
        $single.checks.Count -eq 7 -and $single.errors -eq 0 -and $single.warnings -eq 0) 'Single-task check contract changed'
    # Inspect each snapshot independently. Other tasks need not be healthy or stable.
    foreach ($options in @('-j', '--all'), @('-a', '--json'), @('--all')) {
        $result = Invoke-CLI (@('check') + $options) -CheckError -Details
        $queryPids += $result.PID
        Assert-Result (($result.Output + $result.Diagnostic) -notmatch 'private-arg-27|private-value-27|BACKRUN_T27_PRIVATE') 'All-task check exposed private data'
        if ($options.Count -eq 1) {
            Assert-Result ($result.Output -cmatch ([regex]::Escape($Name) + '\s+正常') -and
                $result.Output -cmatch ([regex]::Escape($broken) + '\s+错误') -and
                $result.Output -cmatch ([regex]::Escape($active) + '\s+提示') -and $result.Output.Contains('待重启') -and
                $result.Output.Contains('环境变量')) 'All-task text report omitted tasks or pending settings'
            continue
        }
        try { $report = ConvertFrom-Json -InputObject $result.Output -NoEnumerate }
        catch { throw 'Invalid all-task report JSON' }
        Assert-Result ($report.tasks -is [array] -and $report.skipped -ge 0 -and
            $report.errors -eq @($report.tasks | Where-Object level -ceq 'error').Count -and
            $report.warnings -eq @($report.tasks | Where-Object level -ceq 'warning').Count -and
            $report.notices -eq @($report.tasks | Where-Object level -ceq 'notice').Count) 'Incorrect task totals'
        $ok = @($report.tasks | Where-Object name -ceq $Name)
        $bad = @($report.tasks | Where-Object name -ceq $broken)
        $running = @($report.tasks | Where-Object name -ceq $active)
        Assert-Result ($ok.Count -eq 1 -and $ok[0].level -ceq 'ok' -and $ok[0].state -ceq 'Ready' -and
            $null -eq $ok[0].runtime -and $ok[0].checks.Count -eq 7) 'Unexpected report for healthy task'
        Assert-Result ($bad.Count -eq 1 -and $bad[0].level -ceq 'error' -and $bad[0].errors -eq 2 -and
            (($bad[0].checks | Where-Object level -ceq 'error' | Select-Object -ExpandProperty key | Sort-Object) -join ',') -ceq 'executable,stdin') 'Missing path errors'
        Assert-Result ($running.Count -eq 1 -and $running[0].state -ceq 'Running' -and $running[0].level -ceq 'notice' -and
            $running[0].runtime.configState -ceq 'pending' -and ($running[0].runtime.changedKeys -join ',') -ceq 'env' -and
            $running[0].runtime.versionState -ceq 'same' -and @($running[0].checks | Where-Object key -ceq 'version').Count -eq 0 -and
            @($running[0].checks | Where-Object { $_.key -ceq 'config' -and $_.level -ceq 'notice' }).Count -eq 1) 'Missing pending configuration notice'
    }
    $events = @(Get-WinEvent -FilterHashtable @{LogName='Application'; StartTime=$since} |
        Where-Object { $_.ProviderName -ceq 'Backrun' -and $_.ProcessId -in $queryPids })
    Assert-Result ($events.Count -eq 0) 'All-task check wrote program events'
    foreach ($task in $before.Keys) {
        Assert-Result ((Confirm-TestTask $task).Xml -ceq $before[$task]) 'All-task check modified a task definition'
    }
    Assert-Result (!(Test-Path -LiteralPath $log) -and @(Get-Observations $Name).Count -eq 0 -and
        (Test-Alive $child.PID) -and (Wait-RuntimePhase $active 'handoff').supervisorPid -eq $live.supervisorPid) 'All-task check created output or changed a running instance'
    $null = Invoke-CLI @('stop', $active)
    foreach ($task in $active, $broken, $Name) { Remove-Demo $task }
}

function Test-T28([string] $Name) {
    function Assert-Logon([string] $TaskName, [bool] $Enabled, [int] $Seconds) {
        $def = (Confirm-TestTask $TaskName).Definition
        $count = [int]($Enabled -or $Seconds -gt 0)
        Assert-Result ($def.Settings.Enabled -and $def.Triggers.Count -eq $count -and
            $def.Data -notmatch 'AutostartDelay') "Unexpected task or trigger count for $TaskName"
        if ($count) {
            $trigger = $def.Triggers.Item(1)
            $delay = if ($trigger.Delay) { [Xml.XmlConvert]::ToTimeSpan($trigger.Delay).TotalSeconds } else { 0 }
            Assert-Result ($trigger.Type -eq 9 -and (Test-Principal $trigger.UserId) -and
                $trigger.Enabled -eq $Enabled -and $delay -eq $Seconds) "Wrong logon settings for $TaskName"
        }
    }

    $copy = "$Name 副本"
    $login = "$Name 自启"
    $renamed = "$Name 改名"
    $file = Join-Path $scratch 'T28.xml'
    $pending.Add($Name)
    $null = Invoke-CLI @('add', $Name, $helper, '-D', '1m30s', '-r', 'on-failure', '-t', '1s',
        '--', (Join-Path $scratch $Name), '28', '0s', '--probe-runtime')
    Assert-Logon $Name $false 90
    $data = (Get-Task $Name).Definition.Data
    $info = Invoke-CLI @('info', $Name, '-j') | ConvertFrom-Json
    Assert-Result (!$info.autostart -and $info.autostartDelay -ceq '1m30s' -and
        (Invoke-CLI @('get', $Name)) -match '(?m)^autostart-delay\s+1m30s\s*$') 'Disabled trigger lost its saved delay'
    $null = Invoke-CLI @('set', $Name, 'autostart-delay', '500ms') -Fail
    $null = Invoke-CLI @('set', $Name, 'autostart', 'true')
    Assert-Logon $Name $true 90
    $pending.Add($copy)
    $null = Invoke-CLI @('copy', $Name, $copy)
    Assert-Logon $copy $false 90
    $pending.Add($login)
    $null = Invoke-CLI @('copy', $copy, '-a', $login)
    Assert-Logon $login $true 90
    $pending.Add($renamed)
    $null = Invoke-CLI @('rename', $copy, $renamed)
    Assert-Logon $renamed $false 90
    $null = Invoke-CLI @('status', $copy) -Fail
    $null = $pending.Remove($copy)

    $null = Invoke-CLI @('export', $renamed, $file)
    Assert-Result (([xml][IO.File]::ReadAllText($file)).DocumentElement.AutostartDelay -ceq '1m30s') 'Missing exported logon delay'
    $pending.Add($copy)
    $null = Invoke-CLI @('import', $file, '-n', $copy)
    Assert-Logon $copy $false 90
    $null = Invoke-CLI @('import', $file, '-n', $login, '--replace')
    Assert-Logon $login $false 90
    foreach ($task in $copy, $login, $renamed) { Remove-Demo $task }

    $null = Invoke-CLI @('reset', $Name, 'autostart')
    Assert-Logon $Name $false 90
    $null = Invoke-CLI @('reset', $Name, 'autostart-delay')
    Assert-Logon $Name $false 0
    Assert-Result ((Invoke-CLI @('get', $Name, 'autostart-delay')) -ceq '0s' -and
        (Invoke-CLI @('export', $Name, '-')) -notmatch 'AutostartDelay') 'Zero delay must use the original XML format'
    $null = Invoke-CLI @('set', $Name, 'autostart-delay', '30s')
    Assert-Logon $Name $false 30
    $null = Invoke-CLI @('set', $Name, 'autostart', 'true')
    Assert-Logon $Name $true 30
    $null = Invoke-CLI @('reset', $Name, 'autostart-delay')
    Assert-Logon $Name $true 0
    $null = Invoke-CLI @('set', $Name, 'autostart-delay', '60s')
    Assert-Logon $Name $true 60
    Assert-Result ((Get-Task $Name).Definition.Data -ceq $data) 'Trigger edits changed the process definition'

    # Both the CLI timeout and the observation timeout are shorter than the logon delay.
    $null = Invoke-CLI @('start', $Name)
    $first = Wait-Observation $Name
    $null = Invoke-CLI @('set', $Name, 'autostart-delay', '90s')
    $status = Invoke-CLI @('status', '-j', $Name) | ConvertFrom-Json
    Assert-Result ($status.autostart -and $status.autostartDelay -ceq '1m30s' -and
        $status.runtime.configState -ceq 'applied' -and $status.runtime.changedKeys.Count -eq 0 -and
        $status.runtime.processPid -eq $first.PID) 'Delay edit disrupted the running task or marked it pending'
    [IO.File]::WriteAllText((Join-Path $scratch "$Name.release-$($first.PID)"), '')
    $retry = Wait-Observation $Name 2
    Assert-Result ($retry.Parent -eq $first.Parent) 'Automatic retry replaced the supervisor'
    $null = Invoke-CLI @('restart', $Name)
    $third = Wait-Observation $Name 3
    $live = Wait-RuntimePhase $Name 'running'
    Assert-Result ($live.processPid -eq $third.PID -and $live.restartCount -eq 0 -and
        $live.configState -ceq 'applied') 'Manual restart did not start a fresh instance'
    $null = Invoke-CLI @('stop', $Name)
    Remove-Demo $Name

    $pending.Add($login)
    $null = Invoke-CLI @('add', '--autostart-delay=60s', $login, '-a', $helper, '--', (Join-Path $scratch $login), '0', '0s')
    Assert-Logon $login $true 60
    Assert-Result ((Invoke-CLI @('get', $login, 'autostart-delay')) -ceq '1m') 'Delay read-back was not normalized'
    $null = Invoke-CLI @('set', $login, 'autostart', 'false')
    Assert-Logon $login $false 60
    $null = Invoke-CLI @('start', $login)
    $null = Wait-Observation $login
    Wait-Ready $login
    Remove-Demo $login
}

function Test-T29([string] $Name) {
    # The console handler deliberately takes longer than half the auto budget.
    New-Demo $Name -Hold '1400ms' -Extra @('--probe-stop')
    $null = Invoke-CLI @('set', $Name, 'restart', 'always')
    $null = Invoke-CLI @('set', $Name, 'restart-delay', '100ms')
    $null = Invoke-CLI @('set', $Name, 'stop-timeout', '2s')
    $null = Invoke-CLI @('start', $Name)
    $first = Wait-Observation $Name
    $null = Invoke-CLI @('set', $Name, 'stop-method', 'force')
    $null = Invoke-CLI @('set', $Name, 'stop-timeout', '300ms')
    $live = Wait-RuntimePhase $Name 'running'
    Assert-Result ($live.stopMethod -ceq 'auto' -and $live.stopTimeout -ceq '2s' -and
        ($live.changedKeys -join ',') -ceq 'stop-method,stop-timeout') 'Running stop settings changed before restart'
    $null = Invoke-CLI @('restart', $Name)
    $second = Wait-Observation $Name 2
    $done = Wait-Observation $Name 1 done
    Assert-Result ($done.PID -eq $first.PID -and $done.Millis -le $second.Millis -and
        !(Test-Alive $first.PID) -and $second.Parent -ne $first.Parent) 'Graceful restart overlapped or skipped cleanup'
    $null = Invoke-CLI @('stop', $Name)
    Assert-Result (!(Test-Alive $second.PID) -and @(Get-Observations $Name interrupt).Count -eq 1) 'Configured force sent an interrupt'

    $null = Invoke-CLI @('set', $Name, 'stop-method', 'ctrl-c')
    $null = Invoke-CLI @('start', $Name)
    $third = Wait-Observation $Name 3
    $null = Invoke-CLI @('stop', $Name)
    $events = @(Invoke-CLI @('events', $Name, '-j') | ConvertFrom-Json)
    Assert-Result (!(Test-Alive $third.PID) -and @(Get-Observations $Name interrupt).Count -eq 2 -and
        @(Get-Observations $Name done).Count -eq 1 -and 203 -in $events.id -and 304 -in $events.id -and
        305 -in $events.id -and 202 -notin $events.id) 'Stop timeout failed or scheduled another attempt'
    $null = Invoke-CLI @('set', $Name, 'stop-method', 'wm-close')
    $null = Invoke-CLI @('start', $Name)
    $null = Wait-Observation $Name 4
    $null = Invoke-CLI @('stop', $Name)
    Assert-Result (@(Get-Observations $Name interrupt).Count -eq 2) 'wm-close unexpectedly sent Ctrl+C'
    Remove-Demo $Name

    # Escalation is issued by a second CLI while the first one waits.
    $slow = "$Name slow"
    $pending.Add($slow)
    $null = Invoke-CLI @('add', $slow, $helper, '-S', 'ctrl-c', '--stop-timeout', '30s', '--',
        (Join-Path $scratch $slow), '0', '20s', '--probe-stop')
    $xml = Join-Path $scratch 'T29.xml'
    $null = Invoke-CLI @('export', $slow, $xml)
    $null = Invoke-CLI @('import', $xml, '--replace')
    $null = Invoke-CLI @('start', $slow)
    $target = Wait-Observation $slow
    $info = [Diagnostics.ProcessStartInfo]::new($runner)
    $info.UseShellExecute = $false
    $info.CreateNoWindow = $true
    $info.RedirectStandardOutput = $true
    $info.ArgumentList.Add('stop')
    $info.ArgumentList.Add($slow)
    $pendingStop = [Diagnostics.Process]::Start($info)
    try {
        $null = Wait-Observation $slow 1 interrupt
        $live = Wait-RuntimePhase $slow 'stopping'
        Assert-Result ($live.stopMethod -ceq 'ctrl-c' -and $live.stopTimeout -ceq '30s') 'Stop policy lost in XML'
        $peer = "$Name peer"
        New-Demo $peer
        Remove-Demo $peer
        Assert-Result (!$pendingStop.HasExited) 'Stopping one task blocked changes to another task'
        $null = Invoke-CLI @('stop', '-f', $slow)
        Assert-Result ($pendingStop.WaitForExit(5000) -and $pendingStop.ExitCode -eq 0 -and
            !(Test-Alive $target.PID) -and @(Get-Observations $slow done).Count -eq 0) 'Force did not interrupt graceful stop'
    } finally {
        $pendingStop.Dispose()
    }
    $null = Invoke-CLI @('start', $slow)
    $null = Wait-Observation $slow 2
    $null = Invoke-CLI @('restart', $slow, '--force')
    $null = Wait-Observation $slow 3
    $null = Invoke-CLI @('stop', $slow, '-f')
    Assert-Result (@(Get-Observations $slow interrupt).Count -eq 1) 'Temporary force attempted graceful shutdown'

    # A later edit must not silently change what a pending restart launches.
    $null = Invoke-CLI @('start', $slow)
    $target = Wait-Observation $slow 4
    $info.ArgumentList[0] = 'restart'
    $info.RedirectStandardError = $true
    $restart = [Diagnostics.Process]::Start($info)
    try {
        $null = Wait-Observation $slow 2 interrupt
        $null = Invoke-CLI @('set', $slow, 'stop-timeout', '15s')
        $null = Invoke-CLI @('stop', $slow, '--force')
        Assert-Result ($restart.WaitForExit(5000) -and $restart.ExitCode -eq 1 -and
            !(Test-Alive $target.PID) -and (Get-Task $slow).State -eq 3 -and
            @(Get-Observations $slow).Count -eq 4) 'Restart launched a changed task definition'
    } finally {
        $restart.Dispose()
    }
    Remove-Demo $slow
}

function Test-T30([string] $Base) {
    $Name = "$Base ] sample"
    $secret = "T30-private-$id"
    New-Demo $Name -Code 23 -Extra @('--lang', 'en', $secret)
    $null = Invoke-CLI @('set', $Name, 'restart', 'on-failure')
    $null = Invoke-CLI @('set', $Name, 'restart-delay', '1m')
    $null = Invoke-CLI @('set', $Name, 'env', "T30=$secret")
    $cn = Invoke-CLI @('info', $Name) -Language 'zh'
    $us = Invoke-CLI @('info', $Name) -Language 'en'
    Assert-Result ($cn.Contains('启动参数') -and $us.Contains('Arguments') -and
        $cn -ceq (Invoke-CLI @('--lang=zh-Hans', 'info', $Name) -Language 'en-US') -and
        $us -ceq (Invoke-CLI @('-L', 'en-US', 'info', $Name))) 'Language aliases or precedence failed'
    foreach ($command in 'info', 'status') {
        $zhJSON = Invoke-CLI @($command, $Name, '-j')
        $enJSON = Invoke-CLI @($command, '-j', $Name) -Language 'en-US'
        Assert-Result ($zhJSON -ceq $enJSON) "Language affected $command JSON"
    }
    $xml = Invoke-CLI @('export', $Name, '-')
    Assert-Result ($xml -ceq (Invoke-CLI @('export', $Name, '-') -Language 'en-US') -and
        $xml.Contains('--lang')) 'Language affected XML or swallowed an application argument'
    $since = Get-Date
    $null = Invoke-CLI @('start', $Name) -Language 'en'
    $null = Wait-RuntimePhase $Name 'waiting'
    $null = Invoke-CLI @('stop', $Name)
    Remove-Demo $Name
    $zh = @(Invoke-CLI @('events', $Name, '-j') | ConvertFrom-Json)
    $en = @(Invoke-CLI @('-L=en', 'events', '-j', $Name) | ConvertFrom-Json)
    Assert-Result (($zh.id -join ',') -ceq '301,201,202,303' -and $en.Count -eq $zh.Count) 'Lifecycle events missing'
    for ($i = 0; $i -lt $zh.Count; $i++) {
        Assert-Result ($en[$i].time -eq $zh[$i].time -and $en[$i].id -eq $zh[$i].id -and
            $en[$i].name -ceq $Name -and $zh[$i].name -ceq $Name -and $en[$i].level -ceq $zh[$i].level -and
            $en[$i].message -cne $zh[$i].message) 'Task filtering, language or event identity changed'
    }
    Assert-Result ($zh[2].message -match '退出码 23.*1m0s' -and $en[2].message -match 'code 23.*1m0s') 'Missing localized retry data'
    $raw = @(Get-WinEvent -FilterHashtable @{ LogName='Application'; Id=202; StartTime=$since } |
        Where-Object { $_.ProviderName -eq 'Backrun' -and $_.Properties[0].Value.Contains($Name) })
    Assert-Result ($raw.Count -eq 1 -and $raw[0].Properties.Count -eq 2 -and
        $raw[0].Properties[0].Value -ceq "[$Name] $($en[2].message)" -and
        !$raw[0].Properties[1].Value.Contains($secret)) 'Unexpected raw event text, payload or count'
    $entry = $raw[0].Properties[1].Value | ConvertFrom-Json
    Assert-Result ($entry.v -eq 1 -and $entry.name -ceq $Name -and $entry.args.code -eq 23 -and
        $entry.args.count -eq 0 -and $entry.args.delay -ceq '1m0s') 'Missing structured retry data'
}

function Test-T31([string] $Name) {
    function Assert-StampedLine([string] $Path, [string] $Payload) {
        $bytes = [IO.File]::ReadAllBytes($Path)
        Assert-Result ($bytes.Length -eq 28 -and
            [Text.Encoding]::ASCII.GetString($bytes, 0, 24) -cmatch '^\d{4}-\d\d-\d\d \d\d:\d\d:\d\d\.\d{3} $' -and
            [Convert]::ToHexString($bytes, 24, 4) -ceq $Payload) "Wrong timestamp or payload in $Path"
    }
    function Get-OnlyArchive {
        $files = @(Get-ChildItem -LiteralPath $scratch -File -Filter 'T31.*.log' |
            Where-Object { $_.FullName -ne $other -and $_.Name -cmatch '^T31\.\d{8}-\d{6}\.\d{3}\.log$' })
        Assert-Result ($files.Count -eq 1) "Expected one archive, found $($files.Count)"
        return $files[0].FullName
    }

    $log = Join-Path $scratch 'T31.log'
    # An unrelated file that matches the archive pattern must survive pruning.
    $other = Join-Path $scratch 'T31.20000101-123456.789.log'
    [IO.File]::WriteAllText($other, 'untouched')
    $pending.Add($Name)
    $null = Invoke-CLI @('add', $Name, $helper, '-o', $log, '-e', $log, '--log-timestamp', 'both',
        '--log-rotate=online', '--log-rotate-size', '28B', '--log-rotate-interval', '1d', '-k', '1',
        '--', (Join-Path $scratch $Name), '0', '0s', '--probe-runtime')
    $null = Confirm-TestTask $Name
    $null = Invoke-CLI @('set', $Name, 'log-timestamp', 'stdout') -Fail
    $info = Invoke-CLI @('info', $Name, '-j') | ConvertFrom-Json
    Assert-Result ($info.logTimestamp -ceq 'both' -and $info.logRotate -ceq 'online' -and
        $info.logRotateSize -ceq '28B' -and $info.logRotateInterval -ceq 'daily' -and
        $info.logRotateKeep -eq 1) 'Unexpected log settings in info'
    $settings = ([xml](Invoke-CLI @('export', $Name, '-'))).DocumentElement.Log
    Assert-Result ($settings.Timestamp -ceq 'both' -and $settings.Rotate -ceq 'online' -and
        $settings.RotateSize -ceq '28B' -and $settings.RotateInterval -ceq 'daily' -and
        $settings.RotateKeep -ceq '1') 'Missing log settings in XML'
    $null = Invoke-CLI @('check', $Name)
    Assert-Result (!(Test-Path -LiteralPath $log)) 'Checking the log created it'

    # Each binary line is 4 bytes plus the 24-byte timestamp. The first line
    # reaches the size limit before the second is written to the same stream.
    $null = Invoke-CLI @('start', $Name)
    $seen = Wait-Observation $Name
    $live = Wait-RuntimePhase $Name 'running'
    Assert-Result ($live.configState -ceq 'applied') 'Initial log settings not applied'
    $null = Invoke-CLI @('check', $Name)
    # The live process must keep the old size until the next start.
    $null = Invoke-CLI @('set', $Name, 'log-rotate-size', '0')
    $live = Wait-RuntimePhase $Name 'running'
    Assert-Result ($live.configState -ceq 'pending' -and
        ($live.changedKeys -join ',') -ceq 'log-rotate-size') 'Incorrect pending log settings'
    [IO.File]::WriteAllText((Join-Path $scratch "$Name.release-$($seen.PID)"), '')
    Wait-Ready $Name
    $first = Get-OnlyArchive
    Assert-StampedLine $first 'FF4F000A'
    Assert-StampedLine $log 'FE45000A'
    $last = [Convert]::ToHexString([IO.File]::ReadAllBytes($log))

    # Cross local midnight without waiting for 24 hours. The startup-only
    # path must rotate before launch, then let the target write directly.
    $null = Invoke-CLI @('set', $Name, 'log-rotate', 'startup')
    $null = Invoke-CLI @('reset', $Name, 'log-timestamp')
    [IO.File]::SetLastWriteTime($log, [DateTime]::Today.AddSeconds(-1))
    $null = Invoke-CLI @('check', $Name)
    Assert-Result ((Get-OnlyArchive) -ceq $first -and
        [Convert]::ToHexString([IO.File]::ReadAllBytes($log)) -ceq $last) 'Check rotated or changed a log'
    $null = Invoke-CLI @('start', $Name)
    $seen = Wait-Observation $Name 2
    $live = Wait-RuntimePhase $Name 'running'
    Assert-Result ($live.configState -ceq 'applied') 'New log settings not applied after restart'
    [IO.File]::WriteAllText((Join-Path $scratch "$Name.release-$($seen.PID)"), '')
    Wait-Ready $Name
    $second = Get-OnlyArchive
    Assert-Result (!(Test-Path -LiteralPath $first) -and [IO.File]::ReadAllText($other) -ceq 'untouched' -and
        [Convert]::ToHexString([IO.File]::ReadAllBytes($second)) -ceq $last -and
        [Convert]::ToHexString([IO.File]::ReadAllBytes($log)) -ceq 'FF4F000AFE45000A') 'Startup rotation or retention failed'
    Remove-Demo $Name
}

function Test-T32([string] $Name) {
    New-Demo $Name -Hold '2m'
    $null = Invoke-CLI @('start', $Name)
    $child = Wait-Observation $Name 1 child

    # Simulate a user clearing the on-demand checkbox on a live task.
    $def = (Confirm-TestTask $Name).Definition
    Assert-Result $def.Settings.AllowDemandStart 'New task disallows on-demand start'
    $def.Settings.AllowDemandStart = $false
    $null = $scheduler.GetFolder('\Backrun').RegisterTaskDefinition($Name, $def, 4, $sid, $null, 3, $null)
    $null = Invoke-CLI @('start', $Name)
    foreach ($argsForRestart in @('restart', $Name), @('restart', '--force', $Name)) {
        $result = Invoke-CLI $argsForRestart -Fail -Details
        Assert-Result ($result.Code -eq 1 -and $result.Diagnostic.Contains('允许按需运行任务') -and
            (Test-Alive $child.PID) -and @(Get-Observations $Name).Count -eq 1) 'Restart disrupted the running task'
    }
    $null = Invoke-CLI @('stop', $Name, '--force')
    Wait-Result { !(Test-Alive $child.PID) } 'stop with on-demand start disabled'
    $result = Invoke-CLI @('start', $Name) -Fail -Details -Language 'en-US'
    Assert-Result ($result.Code -eq 1 -and $result.Diagnostic.Contains('Allow task to be run on demand')) 'Start reported false success'
    $report = Invoke-CLI @('check', $Name, '-j') | ConvertFrom-Json
    $warning = $report.checks | Where-Object key -ceq 'definition'
    Assert-Result ($report.errors -eq 0 -and $report.warnings -eq 1 -and $report.checks.Count -eq 7 -and
        $warning.level -ceq 'warning' -and $warning.message.Contains('允许按需运行任务')) 'Missing demand-start warning'

    $null = Invoke-CLI @('set', $Name, 'description', 'T32')
    Copy-Item -LiteralPath $runner -Destination $repairCopy -Force
    $null = Invoke-CLI @('repair', $Name, '--rebind') -Program $repairCopy
    $renamed = "$Name renamed"
    $pending.Add($renamed)
    $null = Invoke-CLI @('rename', $Name, $renamed)
    $null = $pending.Remove($Name)
    $saved = (Confirm-TestTask $renamed).Definition
    Assert-Result (!$saved.Settings.AllowDemandStart -and $saved.RegistrationInfo.Description -ceq 'T32' -and
        $saved.Actions.Item(1).Path -eq $repairCopy) 'Edit, repair or rename lost the demand-start setting'
    Remove-Demo $renamed
}

$identity = [Security.Principal.WindowsIdentity]::GetCurrent()
$sid = $identity.User.Value
$principal = [Security.Principal.WindowsPrincipal]::new($identity)
Assert-Result (-not $principal.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)) 'Run from a non-elevated terminal'
$scheduler = New-Object -ComObject Schedule.Service
$scheduler.Connect()
$id = [guid]::NewGuid().ToString('N')
$prefix = "Backrun 验收 $id"
$scratch = Join-Path ([IO.Path]::GetTempPath()) $prefix
$original = Join-Path $scratch '监管 程序.exe'
$runner = $original
$moved = Join-Path $scratch '已移动.exe'
$repairCopy = Join-Path $scratch 'T19 监管副本.exe'
$helper = Join-Path $scratch 'target\demo.exe'
$pending = [Collections.Generic.List[string]]::new()
$null = New-Item -ItemType Directory -Path $scratch
Write-Host "Windows $([Environment]::OSVersion.Version), PowerShell $($PSVersionTable.PSVersion), non-elevated, $prefix"
try {
    Copy-Item -LiteralPath $Exe -Destination $original
    $null = New-Item -ItemType Directory -Path (Split-Path $helper)
    & go -C $PSScriptRoot build -o $helper ./helper
    Assert-Result ($LASTEXITCODE -eq 0) 'Could not build the demo target'
    foreach ($case in $Cases | Select-Object -Unique | Sort-Object) {
        Write-Host "Running $case"
        & "Test-$case" "$prefix $case"
        Write-Host "Finished $case"
    }
} finally {
    # Even after CLI failures, remove only this run's exact source, principal,
    # action, path and task name. Never remove the shared Backrun folder.
    foreach ($name in $pending.ToArray()) {
        try {
            $task = Confirm-TestTask $name
        } catch {
            if ($_.Exception.GetBaseException().HResult -in 0x80070002, 0x80070003) { continue }
            throw
        }
        if ($task.State -in 2, 4) {
            $task.Stop(0)
            Wait-Result { (Get-Task $name).State -notin 2, 4 } "cleanup of $name"
        }
        $null = Confirm-TestTask $name
        $scheduler.GetFolder('\Backrun').DeleteTask($name, 0)
    }
    $resolved = (Resolve-Path -LiteralPath $scratch).ProviderPath
    Assert-Result ($resolved -eq (Join-Path ([IO.Path]::GetTempPath()) $prefix)) 'Unexpected scratch path'
    Assert-Result (-not ((Get-Item -LiteralPath $resolved).Attributes -band [IO.FileAttributes]::ReparsePoint)) 'Refusing to clean a redirected path'
    # The OS or a scanner can retain a newly stopped image briefly.
    for ($attempt = 0; $attempt -lt 20; $attempt++) {
        try {
            if (Test-Path -LiteralPath $resolved) { Remove-Item -LiteralPath $resolved -Recurse -Force }
            break
        } catch {
            if ($attempt -eq 19) { throw }
            Start-Sleep -Milliseconds 250
        }
    }
}
