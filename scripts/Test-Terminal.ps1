# T02. Run from an actual terminal to see console output and marker order.
# These are script hosts. Repeat direct calls at each interactive prompt too.
param([Parameter(Mandatory)][string]$Exe)

$ErrorActionPreference = 'Stop'
$Exe = (Resolve-Path -LiteralPath $Exe).ProviderPath

# Read the two pipes concurrently as strict UTF-8, outside any shell pipeline.
function Invoke-Reference([string]$Argument, [string]$Language = '') {
    $start = [Diagnostics.ProcessStartInfo]::new($Exe, $Argument)
    $start.UseShellExecute = $false
    if ($Language) { $start.EnvironmentVariables['BACKRUN_LANG'] = $Language }
    $start.RedirectStandardOutput = $true
    $start.RedirectStandardError = $true
    $start.StandardOutputEncoding = $start.StandardErrorEncoding = [Text.UTF8Encoding]::new($false, $true)
    $p = [Diagnostics.Process]::Start($start)
    try {
        $stdout = $p.StandardOutput.ReadToEndAsync()
        $stderr = $p.StandardError.ReadToEndAsync()
        if (!$p.WaitForExit(15000)) {
            $p.Kill()
            $null = $p.WaitForExit(5000)
            throw "Timeout for $Argument"
        }
        [pscustomobject]@{Code = $p.ExitCode; Out = $stdout.GetAwaiter().GetResult(); Err = $stderr.GetAwaiter().GetResult()}
    } finally {
        $p.Dispose()
    }
}

function Get-ReferenceHelp([string]$Command = '') {
    $prefix = if ($Command) { "$Command " } else { '' }
    $long = Invoke-Reference ($prefix + '--help')
    $short = Invoke-Reference ($prefix + '-h')
    $topic = Invoke-Reference ("help $Command".TrimEnd())
    if ($long.Code -ne 0 -or $short.Code -ne 0 -or $topic.Code -ne 0 -or
        $long.Err -or $short.Err -or $topic.Err -or !$long.Out -or
        $long.Out -cne $short.Out -or $long.Out -cne $topic.Out) {
        throw "Expected identical help on stdout, empty stderr and exit 0 for backrun $prefix-h, --help and help $Command."
    }
    if ($Command -and !$long.Out.Contains("backrun $Command")) {
        throw "Missing usage for backrun $Command."
    }
    return $long
}

# Check global help and incomplete add first, before any command taking a name.
# Use only help forms for repair and run. Never invoke either command directly.
$help = Get-ReferenceHelp
$english = Invoke-Reference 'help' 'en-US'
$chinese = Invoke-Reference 'help' 'zh-CN'
# Keep the script itself ASCII for Windows PowerShell 5.1 (UTF-8 without BOM).
if (!$english.Out.Contains('Usage') -or $chinese.Out -notmatch '\u7528\u6cd5' -or
    $english.Out -cne (Invoke-Reference '--lang en --help' 'zh-CN').Out -or
    $chinese.Out -cne (Invoke-Reference '-L zh -h' 'en-US').Out -or
    $chinese.Out -cne (Invoke-Reference '--lang=zh-Hans help' 'en-US').Out) {
    throw 'Language aliases or precedence failed.'
}
foreach ($invalid in '--lang', '--lang=', '--lang=de-DE version', '-L en --lang zh help') {
    $result = Invoke-Reference $invalid 'en-US'
    if ($result.Code -ne 2 -or $result.Out -or !$result.Err.Contains('--lang')) {
        throw "Unexpected output for $invalid."
    }
}
Write-Output 'Verified en-US and zh-CN help, language aliases, overrides and invalid language options.'
$bad = Invoke-Reference 'add'
if ($bad.Code -ne 2 -or $bad.Out -or !$bad.Err.Contains('backrun add <name> <path> [options] [-- <parameters...>]')) {
    throw 'Expected incomplete add to print its usage on stderr with a nonzero exit and empty stdout.'
}
$commands = 'add', 'list', 'info', 'status', 'events', 'log', 'start', 'stop', 'restart', 'get', 'set', 'reset', 'copy', 'rename', 'export', 'import', 'remove', 'check', 'repair', 'version', 'help', 'run'
foreach ($command in $commands) {
    $specific = Get-ReferenceHelp $command
    if ($specific.Out -ceq $help.Out) { throw "Expected command-specific help for backrun $command." }
}
foreach ($invalid in 'help unknown', 'help add extra') {
    $result = Invoke-Reference $invalid
    if ($result.Code -ne 2 -or $result.Out -or !$result.Err.Contains('backrun help [<subcmd>]')) {
        throw "Expected backrun $invalid to print help usage on stderr and exit 2."
    }
}
foreach ($command in 'info', 'status', 'check') {
    $incomplete = Invoke-Reference "$command -j"
    $target = if ($command -eq 'check') { '(<name> | -a | --all)' } else { '<name>' }
    if ($incomplete.Code -ne 2 -or $incomplete.Out -or !$incomplete.Err.Contains("backrun $command $target [-j | --json]")) {
        throw "Expected incomplete $command -j to print usage on stderr and exit 2 without JSON output."
    }
}
foreach ($invalid in 'export demo', 'import --dry-run', 'import demo.xml -n', 'repair --rebind', 'version extra',
    'add demo app.exe -D 500ms', 'add demo app.exe -D 1s --autostart-delay 2s', 'set demo autostart-delay -1s',
    'add demo app.exe -S wm-quit', 'add demo app.exe -T 0s', 'stop demo -f --force', 'restart --force',
    'check --all demo', 'check demo -a', 'check -a --all',
    'copy demo', 'copy demo -a --autostart', 'rename demo', 'rename -a',
    'events -n -1', 'log', 'log -s', 'log -j', 'log -g', 'log --gui', 'log -o -e') {
    $result = Invoke-Reference $invalid
    $command = $invalid.Split(' ')[0]
    if ($result.Code -ne 2 -or $result.Out -or $result.Err -notmatch "(?m)^  backrun $command\b") {
        throw "Expected backrun $invalid to print usage on stderr and exit 2."
    }
}
$version = Invoke-Reference 'version'
foreach ($alias in '-v', '--version') {
    $result = Invoke-Reference $alias
    if ($result.Code -ne 0 -or $result.Err -or $result.Out -cne $version.Out) {
        throw "Expected backrun $alias to print the version on stdout and exit 0."
    }
}
$resource = [Diagnostics.FileVersionInfo]::GetVersionInfo($Exe)
if ($version.Code -ne 0 -or $version.Err -or $version.Out -notmatch '^Backrun (\d+\.\d+\.\d+)\r?\n' -or
    $resource.FileVersion -cne $Matches[1] -or $resource.ProductVersion -cne $Matches[1] -or
    $resource.FileVersionRaw.ToString() -cne "$($Matches[1]).0" -or $resource.ProductVersionRaw.ToString() -cne "$($Matches[1]).0") {
    throw 'Expected CLI version and Windows version resources to match. Run go generate . before building.'
}
Write-Output "Verified version and Windows file resources: $($resource.FileVersion)"
Write-Output "Verified help, -h and --help globally and for $($commands.Count) commands."
Write-Output "Reference (strict UTF-8): help=$($help.Code), add=$($bad.Code). A 77 below means a stale exit code."

function Show-Stream([string]$File, [string]$Expected) {
    $bytes = [IO.File]::ReadAllBytes((Join-Path $PWD $File))
    $encoding = [Text.Encoding]::UTF8
    if ($bytes.Length -ge 2 -and $bytes[0] -eq 255 -and $bytes[1] -eq 254) {
        $encoding = [Text.Encoding]::Unicode
    }
    $value = $encoding.GetString($bytes).TrimStart([char]0xfeff)
    $sameBytes = [Convert]::ToBase64String($bytes) -ceq [Convert]::ToBase64String([Text.Encoding]::UTF8.GetBytes($Expected))
    $sameText = ($value -replace '\r\n', "`n") -ceq ($Expected -replace '\r\n', "`n")
    '{0,-20} {1,6} bytes  utf8Exact={2,-5}  textMatch={3,-5}  CJK={4}' -f $File, $bytes.Length, $sameBytes, $sameText, ($value -match '[\u4e00-\u9fff]')
}

$psProbe = {
    'PowerShell ' + $PSVersionTable.PSVersion + ', console=' + [Console]::OutputEncoding.WebName
    $exe = $env:BACKRUN_TEST_EXE
    & cmd.exe /d /c exit 77
    & $exe --help
    'after direct help: ' + $LASTEXITCODE
    if ($LASTEXITCODE -ne 0) { exit 11 }
    & cmd.exe /d /c exit 77
    & $exe add
    'after direct add: ' + $LASTEXITCODE
    if ($LASTEXITCODE -ne 2) { exit 12 }
    $p = Start-Process -FilePath $exe -ArgumentList add -WindowStyle Hidden -Wait -PassThru -RedirectStandardOutput wait.out -RedirectStandardError wait.err
    'explicit wait: ' + $p.ExitCode
    $p.Dispose()
    & cmd.exe /d /c exit 77
    & $exe --help | Out-File pipe.txt -Encoding utf8
    'pipe: ' + $LASTEXITCODE
    & cmd.exe /d /c exit 77
    & $exe --help > help.out
    'stdout only (help): ' + $LASTEXITCODE
    & cmd.exe /d /c exit 77
    & $exe add > bad.out
    'stdout only (add): ' + $LASTEXITCODE
    & cmd.exe /d /c exit 77
    & $exe add > split.out 2> split.err
    'split: ' + $LASTEXITCODE
    & cmd.exe /d /c exit 77
    & $exe add > merged.txt 2>&1
    'merged: ' + $LASTEXITCODE
    exit 0
}

$cmdProbe = @'
@echo off
ver
chcp
cmd.exe /d /c exit 77
"%BACKRUN_TEST_EXE%" --help
echo after direct help: %errorlevel%
if not "%errorlevel%"=="0" exit /b 11
cmd.exe /d /c exit 77
"%BACKRUN_TEST_EXE%" add
echo after direct add: %errorlevel%
if not "%errorlevel%"=="2" exit /b 12
start "" /wait /b "%BACKRUN_TEST_EXE%" add > wait.out 2> wait.err
echo explicit wait: %errorlevel%
"%BACKRUN_TEST_EXE%" --help | findstr /r "^" > pipe.txt
echo pipe (findstr): %errorlevel%
"%BACKRUN_TEST_EXE%" --help > help.out
echo stdout only (help): %errorlevel%
"%BACKRUN_TEST_EXE%" add > bad.out
echo stdout only (add): %errorlevel%
"%BACKRUN_TEST_EXE%" add > split.out 2> split.err
echo split: %errorlevel%
"%BACKRUN_TEST_EXE%" add > merged.txt 2>&1
echo merged: %errorlevel%
exit /b 0
'@

$previous = $env:BACKRUN_TEST_EXE
$root = Join-Path ([IO.Path]::GetTempPath()) ('Backrun-T02-' + [guid]::NewGuid().ToString('N'))
$null = New-Item -ItemType Directory -Path $root
try {
    $env:BACKRUN_TEST_EXE = $Exe
    foreach ($shell in 'powershell.exe', 'pwsh.exe', 'cmd.exe') {
        if (!(Get-Command $shell -ErrorAction SilentlyContinue)) { Write-Warning "$shell unavailable"; continue }
        $dir = New-Item -ItemType Directory -Path (Join-Path $root $shell)
        Push-Location -LiteralPath $dir.FullName
        try {
            if ($shell -eq 'cmd.exe') {
                Set-Content -LiteralPath probe.cmd -Encoding Ascii -Value ($cmdProbe -replace '\r?\n', ([Environment]::NewLine))
                & cmd.exe /d /c probe.cmd
            } else {
                & $shell -NoProfile -NonInteractive -Command $psProbe.ToString()
            }
            if ($LASTEXITCODE -ne 0) { throw "$shell failed: $LASTEXITCODE" }
            Show-Stream wait.out ''
            Show-Stream wait.err $bad.Err
            Show-Stream pipe.txt $help.Out
            Show-Stream help.out $help.Out
            Show-Stream bad.out ''
            Show-Stream split.out ''
            Show-Stream split.err $bad.Err
            Show-Stream merged.txt $bad.Err
        } finally {
            Pop-Location
        }
    }
} finally {
    $env:BACKRUN_TEST_EXE = $previous
    $resolved = (Resolve-Path -LiteralPath $root).ProviderPath
    if ($resolved -ne $root -or ((Get-Item -LiteralPath $resolved).Attributes -band [IO.FileAttributes]::ReparsePoint)) { throw "Unexpected temporary directory" }
    Remove-Item -LiteralPath $resolved -Recurse -Force
}
