# Backrun

用一个 Windows x64 EXE 管理当前用户的后台应用。任务计划程序保存配置并启动监管器，每个运行中的任务各有一个监管进程。关闭 CLI 或占位窗口不会停止任务。

目标平台为 Windows 11 和 Windows Server 2022 Desktop Experience。使用普通账户，无需安装或保存密码。机器上的任务计划程序必须允许当前用户在 `\Backrun` 下注册任务。程序不会提权或调整 ACL。实测环境及尚未验证的部分见 [Windows 验收记录](VALIDATION.md)。

## 快速开始

将 `backrun.exe` 放在打算长期使用的位置。双击只打开提示窗口。以下命令在 EXE 所在目录的 PowerShell 7 中运行，请替换示例程序和目录。

```powershell
.\backrun.exe help
.\backrun.exe help add
.\backrun.exe add "本地服务" "D:\Tools\worker.exe" --autostart --restart on-failure --stderr "D:\Logs\worker.err" -- --config "D:\Config A\worker.toml"
.\backrun.exe get "本地服务"
.\backrun.exe get "本地服务" restart
.\backrun.exe start "本地服务"
.\backrun.exe status "本地服务"
.\backrun.exe info "本地服务"
.\backrun.exe list -j | ConvertFrom-Json
```

直接在 PowerShell 里执行 CLI 命令，输出结束后会自动显示提示符，可用 `$LASTEXITCODE` 读取退出码。无参数从终端启动时，Shell 会等待窗口关闭。需要精确重定向时，见 [三种 Shell 的实测对照](scripts/T02.md)。

**试用版兼容性**　默认构建使用 Windows 控制台子系统，内嵌 `consoleAllocationPolicy=detached`。Windows 11 24H2 和 Windows Server 2025 起支持该策略。[微软文档](https://learn.microsoft.com/en-us/windows/console/console-allocation-policy)

在旧版 Windows 11 和 Server 2022 上（系统构建号低于 26100），无参启动和执行内部 `run <name>` 时，Backrun 会在打开窗口或启动监管前调用 `FreeConsole()` 脱离控制台。系统可能在此之前短暂显示黑框。管理命令、帮助和参数错误仍保留终端输出。

## 命令

`backrun help`、`backrun -h` 和 `backrun --help` 显示相同的全局帮助。查看子命令用法时，`backrun help add`、`backrun add -h` 和 `backrun add --help` 等价。帮助不会连接任务计划程序或更改任务。

| 命令 | 作用 |
|---|---|
| `help [<subcmd>]` | 查看全局帮助或指定子命令的用法。 |
| `add <name> <path> [options] [-- <parameters...>]` | 在注册时设置初始配置，不立即启动。名称忽略大小写，支持中文和内部空格，重名会失败。 |
| `list` | 列出可管理任务。`-j` 或 `--json` 输出 JSON 数组，警告单独写入 stderr。 |
| `info [-j \| --json] <name>` | 查看单个任务的完整配置、启动参数、调度器状态、上次运行结果和注册路径。 |
| `status <name>` | 显示调度器状态、登录自启、上次运行时间和结果。缺失信息显示未知。 |
| `start <name>` | 请求按需启动。已有实例时不重复启动。 |
| `stop <name>` | 停止监管器和 Job 内的进程，保留任务定义和登录设置。 |
| `restart <name>` | 等待旧实例停止后请求启动。超时返回错误。 |
| `get <name> [<key>]` | 省略键时列出所有非默认配置。指定键时只输出该项的值，未设置时输出默认值。 |
| `set <name> <key> <value>` | 只更改指定项。 |
| `reset <name> <key>` | 清除覆盖值，恢复默认行为。 |
| `remove <name>` | 删除已停止任务的定义，保留程序、目录和用户文件。 |
| `repair` | 逐项检查并修复已失效的监管 EXE 路径。 |

名称不能包含路径分隔符、控制字符、首尾空白、末尾句点或 Windows 保留文件名。可用长度也受调度器路径限制。如果任务名以 `-` 开头，请在名称前加 `--`，例如 `backrun status -- -worker`。

## 注册任务

推荐先写任务名和程序路径，再写 Backrun 选项。使用 `--` 分隔目标程序的参数。下例中 `-d` 及其后的路径原样传给目标程序。

```powershell
backrun add demo D:\Tools\worker.exe --autostart --working-directory D:\App --restart on-failure -- -d D:\Config
```

任务名始终在程序路径之前。选项也可以放在两者之前或之间，或分散在这三个位置。以下两条命令与上例等价，任选一种即可。

```powershell
backrun add -a -w D:\App -r on-failure demo D:\Tools\worker.exe -- -d D:\Config
backrun add demo -a -w D:\App --restart=on-failure D:\Tools\worker.exe -- -d D:\Config
```

- 每项配置只能指定一次。比如同时使用 `-r` 和 `--restart` 会报错。所有配置校验通过后才注册任务。注册后可以用 `backrun set demo restart always` 修改单项。
- `--autostart` 和 `-a` 是开关，不消耗下一个参数。省略即关闭，也可以用 `--autostart=true` 或 `--autostart=false` 显式指定。其他选项的值可用空格或等号分隔。值以 `-` 开头时使用等号，例如 `--description=-worker`。
- 任务名以 `-` 开头时，名称前的 `--` 只转义任务名。例如 `backrun add -- -worker .\worker.exe -a -- --help` 将任务注册为 `-worker`，开启登录自启，并向目标程序传递 `--help`。
- 相对程序、工作目录和文件路径均按调用时的当前目录解析，程序路径不会按 `PATH` 搜索。分隔符后的目标参数逐个保存在任务 XML 内，不展开相对路径。**不要把明文凭据写在参数中。** 旧版 PowerShell 可能在启动程序前丢失空参数或改变引号，复杂参数推荐使用 PowerShell 7.3+ 的标准参数传递或 .NET 的 `ProcessStartInfo.ArgumentList`。

## 查看任务详情

```powershell
backrun info "本地服务"
$task = backrun info -j "本地服务" | ConvertFrom-Json
$task.arguments
```

`info` 显示已保存的任务定义，包括各项默认值。运行期间修改配置后，当前实例可能仍在使用旧配置。监管程序路径取自计划任务注册的动作，因此也能用另一份 Backrun 检查原路径。**文本和 JSON 均完整显示启动参数，分享前请检查敏感信息。** 只需查看状态时可用 `backrun status <name>`。

- 文本按 Windows 命令行规则显示参数。没有参数时显示“（无）”，单个空参数显示为 `""`。
- `-j` 和 `--json` 均放在任务名前，输出单个 JSON 对象。`arguments` 为字符串数组，无参数时为 `[]`。`supervisor` 为注册的监管程序路径，`taskPath` 为任务计划程序中的路径。
- `lastRun` 使用本地时间，例如 `2026-12-25T09:30:00`。`lastResult` 为无符号整数。无法取得的历史信息在文本中显示“未知”，在 JSON 中为 `null`。

## 配置与生命周期

| `get`、`set`、`reset` 的键 | `add` 选项 | 取值 | 默认 |
|---|---|---|---|
| `description` | `-d`、`--description <text>` | 说明文字 | 空 |
| `autostart` | `-a`、`--autostart` | `set` 时使用 `true` 或 `false` | `false` |
| `working-directory` | `-w`、`--working-directory <dir>` | 目标程序的工作目录 | 目标 EXE 所在目录 |
| `stdin` | `-i`、`--stdin <file>` | 可读文件 | `NUL` |
| `stdout` | `-o`、`--stdout <file>` | 追加标准输出，父目录须存在 | `NUL` |
| `stderr` | `-e`、`--stderr <file>` | 追加标准错误，父目录须存在 | `NUL` |
| `restart` | `-r`、`--restart <policy>` | `never`、`on-failure`、`always` | `never` |
| `restart-delay` | `-t`、`--restart-delay <duration>` | 正时长，例如 `500ms`、`10s`、`1m` | `5s` |

`backrun get <name>` 按上表顺序输出与默认值不同的配置，每行一项，键和值用制表符分隔。值中含有换行或制表符时会加双引号并转义。全部为默认值时不输出内容，退出码为 0。查询的是已保存的任务配置，不包含目标程序路径和启动参数。

例如，显式设置 `restart-delay` 为 `5000ms` 后，该时长与默认的 `5s` 相同，汇总会省略此项。`backrun get <name> restart-delay` 仍输出 `5000ms`。

- `autostart` 只控制当前用户的登录触发器。关闭后仍可手动启动。用户必须已登录。
- 运行中的监管器保留启动时的配置，自动重启也沿用这份配置。如需立即应用，使用 `restart`。
- 输出按原始字节追加，两个流可以共用一个文件。打开显式配置的文件失败时，目标不会启动。Backrun 不创建默认日志目录，不轮转文件。
- `start` 成功表示调度器接受请求。`Running` 包括监管器等待接棒进程或等待下一轮的时间，不代表应用已就绪。每一轮由首进程的退出码决定结果，等待整个 Windows Job 清空后才决定是否重启。`on-failure` 只在首进程非零退出时重启。用户主动停止会结束整个监管实例。极短的重启周期内，CLI 启动到停止请求送达前仍可能开始新一轮。
- 目标主动创建的窗口、通过外部服务启动的进程不在隐藏窗口或进程树清理的保证范围内。`run <name>` 是调度器内部入口。

## 移动与排错

建议先停止任务，再移动或改名程序，从新位置运行 `.\backrun.exe repair`。只更新旧路径已失效的任务。仍可访问的另一份副本会保留并报告。无法确认归属、配置损坏或版本未知的任务会保留并给出诊断。

管理命令成功返回 0，语法或参数错误返回 2，操作失败返回 1。错误写 stderr。监管器正常结束时返回首进程的退出码。配置、进程、Job 和重定向错误分别返回 `0xE0000065` 到 `0xE0000068`，启动错误不会无限重试。

在事件查看器的“Windows 日志 → 应用程序”中按来源 `Backrun` 检查事件。错误 101–104 对应上述四类错误，警告 201 和 202 分别表示非零退出和计划重启。每个监管实例对同一事件每分钟最多写一次。未安装消息资源时可查看“详细信息”中的原始字符串。日志写入失败不会改变任务结果。

## 从源码构建

在 Windows x64 上安装 Go 1.27.3 或以上版本和 MinGW-w64，确保 `go` 和 `windres` 均在 `PATH` 中。本轮使用 Go 1.27.5。在仓库根目录依次执行以下命令。

```powershell
go mod download
go mod verify
go generate .
go test -count=1 ./...
go vet ./...
go build -trimpath -buildvcs=false -ldflags="-s -w" -o dist/backrun.exe .
```

构建前请运行 `go generate .`。它调用 `windres`，根据 [应用清单](assets/backrun.manifest) 和 [资源定义](assets/backrun.rc) 生成 `backrun_windows_amd64.syso`。Git 会忽略这个文件。`go build` 会自动链接已有的资源文件，但不会运行生成命令。运行时无需单独的 manifest 文件。

如需对照旧系统的窗口行为，可在构建命令中将链接选项改为 `-ldflags="-H=windowsgui -s -w"`，另存为 `dist/backrun-gui.exe`。这种构建在交互式 PowerShell 直调时可能提前返回，需要 `| Out-Host` 等待。

发布时只需 `dist\backrun.exe`。Go 测试使用自建进程和临时文件，不会注册任务。以下显式验收需要普通用户的交互桌面，以及 PowerShell 7.2+、Windows PowerShell 5.1 和 CMD。

```powershell
.\scripts\Test-Terminal.ps1 -Exe .\dist\backrun.exe
.\integration\Test-Windows.ps1 -Exe .\dist\backrun.exe
.\integration\Test-Windows.ps1 -Exe .\dist\backrun.exe -Cases T12 -DesktopSeconds 60
```

第二条命令覆盖 T03–T11、T13 和 T14，会在 `\Backrun` 下创建唯一命名的临时任务，运行自建演示进程，检查归属后清理。若有其他任务，T11 会跳过全局修复。T13 验证注册时指定配置的三种位置和目标参数透传。T14 核对 `info` 的文本和 JSON 输出及 `status` 的兼容性。测试可能产生 Windows 应用程序事件。第三条命令单独运行桌面观察场景，期间可无参数打开和关闭占位窗口。真实注销登录及任务计划程序界面编辑需单独验证。
