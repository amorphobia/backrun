# Backrun

To use Backrun in English, run `backrun --lang en` for the GUI or `backrun --lang en help` for the CLI. Set `BACKRUN_LANG=en-US` to override your Windows language preferences.

用一个 Windows x64 EXE 通过图形界面或命令行管理当前用户的后台应用。任务计划程序保存配置并启动监管器，每个运行中的任务各有一个监管进程。关闭管理窗口或退出 CLI 不会停止任务。

目标平台为 Windows 11 和 Windows Server 2022 Desktop Experience。使用普通账户，无需安装或保存密码。机器上的任务计划程序必须允许当前用户在 `\Backrun` 下注册任务。程序不会提权或调整 ACL。实测环境及尚未验证的部分见 [Windows 验收记录](VALIDATION.md)。

> **从 1 KiB 共享内存版本升级**　请先记下正在运行的任务，用旧版停止这些任务并退出 GUI，再替换各任务注册路径上的 EXE，最后用新版启动原先运行的任务。新旧版本沿用同一共享内存名称，但容量和校验范围不同，混用时无法可靠读取实例详情。已保存的任务配置无需迁移。
>
> **0.14 命令变更**　查询 Backrun 事件的命令已从 `log` 改名为 `events`，旧脚本请同步修改。`backrun log <name>` 现在会打开应用的输出文件。详见[版本说明](CHANGELOG.md)。

## 快速开始

将 `backrun.exe` 放在打算长期使用的位置。双击打开[任务管理窗口](#图形界面)，点击“新建”，填写名称和目标程序，保存后点击“启动”。也可以在 EXE 所在目录的 PowerShell 7 中运行以下命令，请替换示例程序和目录。

```powershell
.\backrun.exe help
.\backrun.exe version
.\backrun.exe help add
.\backrun.exe add "本地服务" "D:\Tools\worker.exe" --autostart --restart on-failure --stderr "D:\Logs\worker.err" -- --config "D:\Config A\worker.toml"
.\backrun.exe get "本地服务"
.\backrun.exe get "本地服务" restart
.\backrun.exe check "本地服务"
.\backrun.exe start "本地服务"
.\backrun.exe status "本地服务"
.\backrun.exe info "本地服务"
.\backrun.exe events "本地服务" -n 20
.\backrun.exe log "本地服务" --stderr
.\backrun.exe list -j | ConvertFrom-Json
```

直接在 PowerShell 里执行 CLI 命令，输出结束后会自动显示提示符，可用 `$LASTEXITCODE` 读取退出码。无参数从终端启动时，Shell 会等待窗口关闭。需要精确重定向时，见 [三种 Shell 的实测对照](scripts/T02.md)。

**试用版兼容性**　默认构建使用 Windows 控制台子系统，内嵌 `consoleAllocationPolicy=detached`。Windows 11 24H2 和 Windows Server 2025 起支持该策略。[微软文档](https://learn.microsoft.com/en-us/windows/console/console-allocation-policy)

在旧版 Windows 11 和 Server 2022 上（系统构建号低于 26100），无参启动和执行内部 `run <name>` 时，Backrun 会在打开窗口或启动监管前调用 `FreeConsole()` 脱离控制台。系统可能在此之前短暂显示黑框。管理命令、帮助和参数错误仍保留终端输出。

## 界面和命令行语言

Backrun 内置简体中文（`zh-CN`）和英语（`en-US`）。语言在启动时确定，按以下顺序选择。

1. 全局选项 `-L` 或 `--lang`，放在子命令之前。省略子命令时以指定语言打开 GUI。
2. 当前进程的 `BACKRUN_LANG` 环境变量。
3. 当前 Windows 用户的首选显示语言列表，依次尝试，跳过不支持的语言。
4. 没有匹配项时使用英语。

| 语言标签示例 | 使用的翻译 |
|---|---|
| `en`、`en-US`、`en-GB` | `en-US` |
| `zh`、`zh-CN`、`zh-Hans`、`zh-SG` | `zh-CN` |

语言标签按主语言匹配，忽略大小写。目前所有 `zh` 变体（包括 `zh-Hant` 和 `zh-TW`）均使用简体中文。显式指定不支持的语言、缺少选项值或重复指定选项时返回 2。环境变量无效时继续匹配 Windows 偏好。

```powershell
backrun --lang en
backrun -L zh-Hans help add
backrun --lang=en-US events demo
$env:BACKRUN_LANG = 'zh-CN'
backrun info demo
```

语言选择只影响当前 Backrun 进程。它不会写入任务配置，也不会改变 Windows 的语言偏好。命令名、选项、配置键、`get` 的原始值、XML、JSON 字段名和枚举值保持一致。JSON 中供人阅读的 `message` 和 `lastResultMessage` 会随语言变化，脚本应使用事件 ID、状态、结果码、级别或检查项键判断。Windows 原生对话框和系统返回的错误详情可能沿用系统语言。

## 图形界面

双击或无参数启动会打开 Backrun 主窗口。左侧列出当前用户可管理的任务，右侧显示所选任务的概览、启动配置、运行检查和事件记录。概览中显示调度器状态及[当前运行实例](#当前运行实例)。窗口在前台时约每 5 秒刷新一次，也可以按 `F5` 手动刷新。任务右键菜单打开期间暂停刷新，`F5` 和“刷新”按钮暂时不可用。菜单关闭后恢复刷新。点击“检查运行条件”执行一次只读检查。

左侧工具栏的“检查全部”会在独立窗口中列出[全部任务的检查结果](#检查全部任务)。勾选“仅显示异常和提示”可隐藏正常任务。双击任务、按 `Enter` 或点击“查看任务”可跳转到该任务的“运行检查”页。点击“重新检查”或按 `F5` 获取新报告，按 `Esc` 关闭。

- 在“启动配置”中，标准输出和标准错误旁的“打开”按钮显示默认文本编辑器的图标，悬停可查看应用名称。点击下拉箭头可选用 Windows 为该扩展名和 `.txt` 推荐的应用，也可选择其他应用、打开所在文件夹或复制路径。未配置文件时按钮禁用。
- 首次展开菜单时读取对应扩展名的推荐应用，后续打开同类文件会复用列表和图标。定时刷新保留缓存。安装新编辑器或更改默认应用后，点击“刷新”或按 `F5` 可更新打开方式。
- 打开“事件记录”，选择“当前任务”“全部事件”或“程序事件”。每个视图显示最近 50 条，最新的排在最前。切换左侧任务会恢复按名称筛选。点击“刷新事件”或按 `F5` 重新读取。任务列表为空或调度器不可用时，点击“查看事件记录”仍可浏览全部事件和程序事件。
- 点击左上角的“新建”或按 `Ctrl+N` 创建任务。点击“新建”右侧的下拉箭头可选择“新建任务…”或“导入 XML…”。
- 双击任务或按列表中的 `Enter` 编辑。独立弹窗打开期间，主窗口暂停接收操作。按 `Ctrl+S` 保存，按 `Esc` 或点击“取消”关闭。有未保存的修改时会要求确认。
- 在“概览”中点击“复制…”或“重命名…”，也可以右键单击左侧的任务。复制时会打开预填配置的编辑窗口，填入新名称后可以调整参数、环境变量和日志路径。重命名只需输入新名称，任务未停止时该操作不可用。
- 在“基本设置”中选择目标程序，工作目录留空使用目标程序所在目录。手填相对路径以 Backrun 的当前工作目录为基准。“标准流”留空使用 `NUL`，浏览可选已有文件，新日志路径请手填并先创建父目录。可在同一页设置[时间戳和日志轮转](#时间戳和日志轮转)。
- 勾选“登录时自动启动”后，可在同一行设置[登录自启延迟](#登录自启延迟)，单位可选秒、分钟或小时。关闭自启后，延迟控件变灰，保留最近一次有效的数值和单位。即使输入框为空或数值无效，也能关闭自启并保存。
- 在“重启与停止”中选择何时[自动重启](#自动重启)。可以分别勾选“指数退避”和“限制连续重启次数”。修改初始延迟、最大延迟或次数上限时，下方会预览连续退出时的重启间隔。
- 同一页可设置[停止方式和超时](#停止和手动重启)。概览显示已保存的停止策略，当前实例采用不同策略时会单独列出。只想这一次直接终止进程树时，右键单击左侧任务，选择“强制停止”。
- “启动配置”按行列出环境变量，左列为操作，右列为变量名。点击“显示值”可在变量名后查看保存的值或展开模板。点击“隐藏值”、切换任务或更新任务定义后会重新隐藏。启动参数和变量值可分别显示。
- 编辑窗口的“环境变量”支持设置、展开和屏蔽，删除规则后恢复继承。已有变量值默认隐藏。**参数和环境变量以明文保存，请勿放入凭据。**
- 保存不会自动启动或打断任务。概览会列出待重启的配置项名称。要立即应用这些修改，点击“立即重启”。改回原配置后提示会消失。旧版监管器无法比对配置时，仍可使用“重启”。
- 删除仅限已停止的任务，需要确认，程序和用户文件会保留。如果其他窗口或 CLI 已修改同名任务，过期的保存、复制、重命名、启停或删除会被拒绝。请刷新后核对。
- “导入 XML…”会按 XML 所在目录解析相对路径，打开新建弹窗供核对和改名。保存前不会写入调度器。遇到重名时请换名，需要替换已停止的任务时使用 `import --replace`。“导出…”保存所选任务的完整配置，包含参数和环境变量明文。
- 在“概览”或“运行检查”中查看监管程序路径。原路径失效时点“修复”，仍指向其他可用副本时点“重新绑定”。请先核对界面列出的当前 Backrun 路径。点击后直接更新注册路径，不弹确认框，任务下次启动时使用新路径。
- “检查全部”会在发现失效路径时显示“修复失效路径”和数量。点击后只处理报告中路径失效的任务，保留其他可用的 Backrun 副本。完成后自动重新检查。仅打开报告不会修改任务。

窗口保留系统标题栏。MyGo 绘制窗口内的控件，Windows 11 客户端使用接近 WinUI 的样式，Windows 10 和 Windows Server 使用传统样式。两套样式共享操作和布局，跟随系统明暗设置。

### 启动参数

只填写目标程序的参数，无需重复程序路径或 CLI 的分隔符 `--`。单行输入按 Windows 命令行规则解析，下面实时显示参数个数和每项内容。这里不执行 PowerShell 或 CMD 的表达式。双引号未闭合时不能保存。

| 单行输入 | 保存的参数数组 |
|---|---|
| 留空 | `[]` |
| `""` | `[""]` |
| `--profile "Work Files" --verbose ""` | `["--profile", "Work Files", "--verbose", ""]` |

“逐项编辑”可添加、删除、上移或下移参数。每项原文保存，空格和引号属于内容。清空一项会留下一个空参数，点击“删除”才移除该项。预览用 `␠` 标出首尾空格，用 `⇥`、`␍`、`␊` 标出制表符、回车和换行。

向单行框粘贴多行文本会打开“多行导入”。可将换行转为空格后解析、每行原样作为一项，或将整段保存为一项。按行导入时空行也算一项，包括末尾换行产生的空行。确认“替换全部”后才会替换原有参数。包含换行的参数使用逐项编辑，移除换行后可以切回单行输入。

## 命令

`backrun help`、`backrun -h` 和 `backrun --help` 显示相同的全局帮助。查看子命令用法时，`backrun help add`、`backrun add -h` 和 `backrun add --help` 等价。帮助不会连接任务计划程序或更改任务。

| 命令 | 作用 |
|---|---|
| `help [<subcmd>]` | 查看全局帮助或指定子命令的用法。 |
| `version` | 显示当前 EXE 的版本、Git 提交、构建平台和 Go 版本。可直接用 `-v` 或 `--version`，无需连接调度器。 |
| `add <name> <path> [options] [-- <parameters...>]` | 在注册时设置初始配置，不立即启动。名称忽略大小写，支持中文和内部空格，重名会失败。 |
| `list [-j \| --json]` | 列出可管理任务。JSON 输出为数组，警告单独写入 stderr。 |
| `info <name> [-j \| --json]` | 查看完整配置、启动参数、注册路径及 `status` 的全部信息。 |
| `status <name> [-j \| --json]` | 查看调度器状态、当前运行实例、登录自启及延迟、上次运行时间和结果。 |
| `events [<name>] [options]` | 按时间从旧到新查看 [Backrun 事件](#退出码和事件日志)。支持按任务名或程序级筛选、倒序、限制条数和 JSON 输出。 |
| `log <name> [options]` | 用编辑器[打开应用输出文件](#打开应用输出文件)。默认优先标准输出。 |
| `start <name>` | 请求按需启动。已有实例时不重复启动。 |
| `stop <name> [-f \| --force]` | 按[停止策略](#停止和手动重启)结束监管器和 Job 内的进程，保留任务定义和登录设置。`-f` 直接终止进程树。 |
| `restart <name> [-f \| --force]` | 确认旧实例停止后请求启动。`-f` 只强制结束旧实例。 |
| `get <name> [<key> [<variable>]]` | 省略键时列出所有非默认配置。普通键输出保存的值或默认值。`env` 可按变量名查询。 |
| `set <name> <key> <value>` | 只更改指定项。 |
| `set <name> arguments -- [<parameters...>]` | 整组替换启动参数，保留每一项的边界。 |
| `reset <name> <key> [<variable>]` | 恢复默认行为。`env` 可撤销单个变量或全部变量的规则。 |
| `copy <name> <new-name> [-a \| --autostart]` | 按已保存的配置新建任务，默认关闭登录自启。 |
| `rename <name> <new-name>` | 更改已停止任务的名称，保留原配置和登录自启设置。 |
| `export <name> <file\|-> [options]` | 将单个任务的已保存配置导出为 Backrun XML。`-` 表示标准输出。 |
| `import <file\|-> [options]` | 导入单个任务，支持改名、预览和替换。`-` 表示标准输入。 |
| `remove <name>` | 删除已停止任务的定义，保留程序、目录和用户文件。 |
| `check <name> [-j \| --json]` | 只读检查任务定义、监管程序、目标程序、工作目录和三个标准流。 |
| `check (-a \| --all) [-j \| --json]` | 检查全部可管理任务，汇总运行条件、待生效配置项和监管器版本差异。 |
| `repair [<name>] [options]` | 修复失效的监管程序路径，支持预览和单个任务的显式重新绑定。 |

`info`、`status`、`check` 和 `events` 都允许把 `-j` 或 `--json` 放在任务名前后。例如 `backrun status demo -j` 和 `backrun status --json demo` 等价。`list` 不接受任务名。每条命令只能指定一次 JSON 选项。

名称不能包含路径分隔符、控制字符、首尾空白、末尾句点或 Windows 保留文件名。可用长度也受调度器路径限制。如果任务名以 `-` 开头，请在名称前加 `--`。查询时把选项放在 `--` 之前，例如 `backrun status -j -- -worker`。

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

- [环境变量选项](#任务环境变量)可重复使用。其他配置只能指定一次，比如同时使用 `-r` 和 `--restart` 会报错。所有配置校验通过后才注册任务。注册后可以用 `backrun set demo restart always` 修改单项。
- `--autostart` 和 `-a` 是开关，不消耗下一个参数。省略即关闭，也可以用 `--autostart=true` 或 `--autostart=false` 显式指定。其他选项的值可用空格或等号分隔。值以 `-` 开头时使用等号，例如 `--description=-worker`。
- 任务名以 `-` 开头时，名称前的 `--` 只转义任务名。例如 `backrun add -- -worker .\worker.exe -a -- --help` 将任务注册为 `-worker`，开启登录自启，并向目标程序传递 `--help`。
- 相对程序、工作目录和文件路径均按调用时的当前目录解析，程序路径不会按 `PATH` 搜索。分隔符后的目标参数逐个保存在任务 XML 内，不展开相对路径。**不要把明文凭据写在参数中。** 旧版 PowerShell 可能在启动程序前丢失空参数或改变引号，复杂参数推荐使用 PowerShell 7.3+ 的标准参数传递或 .NET 的 `ProcessStartInfo.ArgumentList`。

## 复制和重命名任务

```powershell
backrun copy demo demo-test
backrun set demo-test stdout D:\Logs\demo-test.log
backrun rename demo-test demo-dev
```

`copy` 可复制运行中的任务，使用已保存的配置，包括尚未对当前实例生效的修改。副本由当前执行的 `backrun.exe` 注册，不会立即启动。即使原任务启用了登录自启，副本也默认关闭，但保留原任务的登录延迟。需要自启时用 `backrun copy demo demo-login -a`。`-a` 或 `--autostart` 可放在两个名称之前、之间或之后。

**副本沿用原任务的文件路径。** 复制不会创建程序、工作目录或日志文件的副本。要同时运行两个实例，请先检查端口、数据目录和标准输出、标准错误路径。

`rename` 要求任务已停止。它保留原监管程序路径、登录自启设置（含延迟）和禁用状态。Backrun 先注册并核对新任务，再删除原任务。若中途失败，会在确认安全时撤销新任务。若无法回滚，请按错误提示核对两个名称。

两条命令都不会覆盖已有任务，也不接受仅大小写不同的新名称。若名称以 `-` 开头，请在两个名称前加 `--`，例如 `backrun copy -a -- -worker -test`。

新名称下的调度器运行时间和结果从头记录。重命名前的事件仍可用旧名称查询，例如 `backrun events demo-test`。

## 查看任务详情

```powershell
backrun info "本地服务"
$task = backrun info "本地服务" -j | ConvertFrom-Json
$task.arguments
```

`info` 显示已保存的任务定义，包括各项默认值。运行期间修改配置后，当前实例可能仍在使用旧配置。监管程序路径取自计划任务注册的动作，因此也能用另一份 Backrun 检查原路径。**文本和 JSON 均完整显示启动参数和任务自定义的环境变量值，分享前请检查敏感信息。** 只需查看状态时可用 `backrun status <name>`。

- 文本按 Windows 命令行规则显示参数。没有参数时显示“（无）”，单个空参数显示为 `""`。
- `info -j` 输出单个 JSON 对象。`arguments` 为字符串数组，无参数时为 `[]`。`supervisor` 为注册的监管程序路径，`taskPath` 为任务计划程序中的路径。
- 环境变量逐行显示操作、变量名和保存的原值，例如 `set MODE=prod`、`expand PATH=D:\Tools;%PATH%`。展开模板保留原文，不读取继承的环境。`set MODE=` 表示空字符串，`unset MODE` 表示屏蔽。
- `info -j` 的 `logTimestamp`、`logRotate`、`logRotateSize`、`logRotateInterval` 为字符串，`logRotateKeep` 为整数。周期使用完整名称。
- `info -j` 的 `environment` 为规则数组，例如 `[{"name":"MODE","action":"set","value":"prod"}]`。`set` 和 `expand` 的 `value` 是字符串，`unset` 的 `value` 为 `null`。没有规则时数组为 `[]`。
- `lastRun` 使用本地时间，例如 `2026-12-25T09:30:00`。`lastResult` 为无符号整数。无法取得的历史信息在文本中显示“未知”，在 JSON 中为 `null`。

### 上次结果

`status`、`info` 和 GUI 概览显示任务计划程序记录的上次结果。说明后面用括号标出十六进制结果码，省略前导零。以下是两次运行的示例。

```text
上次结果    任务的最后一次运行被用户终止。(0x41306)
上次结果    操作成功完成。(0x0)
```

Backrun 向 Windows 查询成功码、任务计划程序状态码、失败 HRESULT 和常见 NTSTATUS 的说明。优先使用 Backrun 当前界面语言，缺少相应资源时由 Windows 选择可用语言。四种[监管器失败码](#退出码和事件日志)由 Backrun 自行解释。

上次结果也可能是目标程序自行定义的退出码。没有可靠说明时只显示十六进制数值，例如退出码 `23` 显示为 `0x17`。任务计划程序没有单独标记结果来源，程序若恰好返回与系统或监管器相同的特殊代码，说明仅供参考。

`list -j`、`status -j` 和 `info -j` 的 `lastResultMessage` 仅含说明文字。没有运行记录、无法识别或系统消息需要额外参数时，该字段为 `null`。脚本请使用 `lastResult` 的数值。

### 当前运行实例

```powershell
backrun status "本地服务"
$status = backrun status "本地服务" -j | ConvertFrom-Json
$status.state
$status.runtime
```

`status -j` 输出单个对象，包含 `name`、`state`、`autostart`、`autostartDelay`、`lastRun`、`lastResult`、`lastResultMessage` 和 `runtime`，不含目标程序的启动参数或环境变量。`info -j` 提供相同的字段。调度器的 `state` 为 `Running` 时，可以通过 `runtime.phase` 区分以下阶段。

| 阶段 | 含义 |
|---|---|
| `running` | 首进程正在运行，`processPid` 为它的 PID。 |
| `handoff` | 首进程已经退出，Job 内仍有后继进程。`processPid` 为 `null`。 |
| `waiting` | 上一轮进程树已结束，正在等待自动重启。`processPid` 为 `null`，`nextRestartAt` 给出计划重启时间，其他阶段该字段为 `null`。 |
| `stopping` | 监管器正在停止进程树，不会再自动重启。 |

- `startedAt` 和 `uptimeSeconds` 记录本轮启动时间和已运行的整秒数，包含后继进程运行时间。等待重启时保留上轮数据，时长不再增长。实例中的时间带时区偏移。
- `restartCount` 只统计当前监管器成功启动的新一轮次数，首次启动为 0。手动重启任务后重新计数。
- `runtime.consecutiveRestarts` 表示连续重启次数，`runtime.restartLimit` 表示当前实例采用的上限，0 表示不限。等待第一次重启时，累计和连续次数都为 0。仅在 `waiting` 阶段，`runtime.restartDelay` 给出本次计划等待的总时长。
- `runtime.stopMethod` 和 `runtime.stopTimeout` 是当前监管器启动时读取的停止方式和总超时。`info -j` 顶层的 `stopMethod` 和 `stopTimeout` 是已保存的设置。
- `supervisorPid`、`version`、`revision` 和 `modified` 来自运行中的监管器。没有 Git 提交信息时 `revision` 为空字符串。替换磁盘上的 EXE 后，已有监管器仍运行原来的代码，直至该任务下次启动监管器。

每个运行中的监管器使用独立的 4 KiB 共享内存提供实例详情，包括等待自动重启期间。GUI 和 CLI 在同一账户、同一 Windows 会话内按需读取。实例详情不会写入任务 XML 或额外文件。

任务已停止、尚未启动、处于另一会话或无法读取实例详情时，`runtime` 为 `null`。活动任务在文本和 GUI 中显示“运行实例 未知”。此时仍可查询调度器状态和历史结果。运行阶段不能说明应用是否已就绪。

### 配置何时生效

`status`、`info` 和 GUI 概览会将已保存的任务定义与监管器启动时读取的配置比较。例如运行中改了参数和环境变量，会显示“待重启（启动参数、环境变量）”。变更提示仅列配置项名称。需要查看配置值时使用 `info`。

| 配置状态 | `runtime.configState` | `runtime.changedKeys` |
|---|---|---|
| 已生效 | `applied` | `[]` |
| 待重启 | `pending` | 变化的配置键，例如 `["arguments","env"]` |
| 未知 | `unknown` | `null`，例如快照中缺少配置摘要 |

监管器在共享内存中保留各项启动配置的摘要。比较范围包括目标程序、参数、实际工作目录、任务环境变量规则、三个标准流、时间戳和日志轮转、自动重启的各项设置、停止方式和停止超时。环境变量合并为 `env`，不显示具体变量名。比较的是保存的规则，不跟踪继承环境或磁盘文件的内容。修改任务说明、登录自启或登录延迟不会提示重启，等价的时长写法（如 `5s` 和 `5000ms`）也不会。

程序自动重试时沿用原配置。执行 `backrun restart <name>` 会先停止当前任务，再由新监管器读取已保存的配置。也可以等任务下次正常启动。

`runtime.versionState` 比较当前 CLI 或 GUI 与正在运行的监管器。双方都能取得完整 EXE 的 SHA-256 指纹时，指纹相同为 `same`，不同为 `different`。同一文件改名或复制后仍会匹配，即使构建时有未提交的修改。版本号和 Git 提交相同的两个 EXE 也可能因编译参数不同而被判为不同构建。

监管器和 GUI 在启动时计算指纹，CLI 在需要比较时计算，每个进程只计算一次。替换磁盘上的 EXE 不会改变已运行进程的指纹。若任务注册的是另一份 EXE，重启仍会使用注册路径，详见[切换到另一份 Backrun](#切换到另一份-backrun)。

已读到实例详情，但任一方缺少指纹时，沿用原有判断。版本号不同为 `different`。版本号相同时，若缺少 Git 提交则为 `unknown`，否则比较完整提交号和工作区修改标志。任一项不同为 `different`，两项都相同且构建时均无未提交修改为 `same`，两边都带有未提交修改为 `unknown`。

## 配置与生命周期

### 修改目标程序和启动参数

```powershell
backrun get demo executable
backrun set demo executable D:\Tools\worker.exe
backrun set demo arguments -- --config "D:\Config A\worker.toml" --verbose
backrun get demo arguments
backrun status demo
backrun reset demo arguments
```

- `executable` 是目标程序的绝对路径。设置时相对路径按调用目录解析，保留已有参数和显式设置的工作目录。默认工作目录跟随目标程序所在目录。目标程序必填，不能重置。
- `set demo arguments` 后必须写 `--`。它后面的所有参数（包括 `--help`、空字符串和另一个 `--`）逐项保存。`set demo arguments --` 和 `reset demo arguments` 都会清空参数。
- `get demo arguments` 按 Windows 命令行规则显示整组参数。无参数时输出空行，单个空参数显示为 `""`。脚本应使用 `info -j` 的 `arguments` 数组读取原始各项。

### 其他配置项

| `get`、`set`、`reset` 的键 | `add` 选项 | 取值 | 默认 |
|---|---|---|---|
| `description` | `-d`、`--description <text>` | 说明文字 | 空 |
| `autostart` | `-a`、`--autostart` | `set` 时使用 `true` 或 `false` | `false` |
| `autostart-delay` | `-D`、`--autostart-delay <duration>` | 登录后等待的时长，非负整秒，例如 `30s`、`1m30s` | `0s` |
| `working-directory` | `-w`、`--working-directory <dir>` | 目标程序的工作目录 | 目标 EXE 所在目录 |
| `stdin` | `-i`、`--stdin <file>` | 可读文件 | `NUL` |
| `stdout` | `-o`、`--stdout <file>` | 追加标准输出，父目录须存在 | `NUL` |
| `stderr` | `-e`、`--stderr <file>` | 追加标准错误，父目录须存在 | `NUL` |
| `log-timestamp` | `-p`、`--log-timestamp <stream>` | `off`、`stdout`、`stderr`、`both` | `off` |
| `log-rotate` | `-R`、`--log-rotate <mode>` | `off`、`startup`、`online` | `off` |
| `log-rotate-size` | `-b`、`--log-rotate-size <size>` | 非负整数字节数，可带 `B`、`KiB`、`MiB`、`GiB`，`0` 禁用大小条件 | `50MiB` |
| `log-rotate-interval` | `-I`、`--log-rotate-interval <interval>` | `off`、`hourly`、`daily`、`weekly`、`monthly` | `off` |
| `log-rotate-keep` | `-k`、`--log-rotate-keep <count>` | 每个文件保留的归档份数，`0` 不限 | `0` |
| `restart` | `-r`、`--restart <policy>` | `never`、`on-failure`、`always` | `never` |
| `restart-delay` | `-t`、`--restart-delay <duration>` | 初始延迟，正时长，例如 `500ms`、`10s`、`1m` | `5s` |
| `restart-max-delay` | `-m`、`--restart-max-delay <duration>` | 指数退避的最大延迟，不小于初始延迟 | 空，固定延迟 |
| `restart-limit` | `-n`、`--restart-limit <count>` | 连续自动重启的次数上限，非负整数 | `0`，不限 |
| `restart-reset-after` | `-s`、`--restart-reset-after <duration>` | 重置连续次数和延迟所需的稳定运行时长，正时长 | `1m` |
| `stop-method` | `-S`、`--stop-method <method>` | `auto`、`ctrl-c`、`wm-close`、`force` | `auto` |
| `stop-timeout` | `-T`、`--stop-timeout <duration>` | 等待进程树退出的总时长，须为正值，例如 `500ms`、`30s`、`1m` | `10s` |

`backrun get <name>` 按上表顺序输出与默认值不同的配置，再列出环境变量规则。普通配置每行一项，键和值用制表符分隔。值中含有换行或制表符时会加双引号并转义。全部为默认值时不输出内容，退出码为 0。查询的是已保存的任务配置，不包含目标程序路径和启动参数。

例如，显式设置 `restart-delay` 为 `5000ms` 后，该时长与默认的 `5s` 相同，汇总会省略此项。`backrun get <name> restart-delay` 仍输出 `5000ms`。

- `autostart` 只控制当前用户的登录触发器。关闭后不影响手动启动。用户必须已登录。
- 运行中的监管器保留启动时的配置，自动重启也沿用这份配置。如需立即应用，使用 `restart`。
- 默认按原始字节直接追加，两个流可以共用一个文件。打开显式配置的文件失败时，目标不会启动。Backrun 不创建默认日志目录。
- `start` 成功表示调度器接受请求。`Running` 包括监管器等待接棒进程或等待下一轮的时间，不代表应用已就绪。每一轮由首进程的退出码决定结果，等待整个 Windows Job 清空后才决定是否重启。`on-failure` 只在首进程非零退出时重启。用户主动停止会结束整个监管实例。极短的重启周期内，CLI 启动到停止请求送达前仍可能开始新一轮。
- 目标主动创建的窗口、通过外部服务启动的进程不在隐藏窗口或进程树清理的保证范围内。`run <name>` 是调度器内部入口。

### 时间戳和日志轮转

下面的任务把两个流写到同一文件，逐行加时间戳，保留最近 7 份归档。**文件达到 50 MiB 或跨过本地午夜，满足任一条件就轮转**。白天按大小轮转后，午夜仍是下一个时间边界。

```powershell
backrun add demo D:\Tools\worker.exe -o D:\Logs\worker.log -e D:\Logs\worker.log --log-timestamp both --log-rotate online --log-rotate-interval daily --log-rotate-keep 7
```

每个输出文件独立计算大小、周期和保留份数。未重定向的流仍送往 `NUL`。时间戳和轮转可以分别启用。运行中的任务要手动重启才会使用新设置。例如，将上例改成仅按自然周轮转。

```powershell
backrun set demo log-rotate-interval weekly
backrun set demo log-rotate-size 0
backrun restart demo
```

- **时间戳**按监管器收到行首字节的本地时间写入，例如 `2026-12-29 09:30:12.789 ready`。以 LF 分行，保留 CRLF 和原始内容，不转换编码。没有换行符的内容也会及时写出。程序自带时间戳或输出二进制数据时建议关闭。共用文件时只能选 `off` 或 `both`。
- **启动前轮转**（`startup`）在每次启动目标进程前检查非空文件，包括自动重启。根据现有大小和最后写入时间判断。时间戳关闭时，程序仍直接写入文件。
- **在线轮转**（`online`）还在运行中检查写入。达到阈值后在下一行开始前切换，避免拆行。空闲时不定时创建文件，也不补齐跳过的周期。异常长的行超出阈值约 1 MiB 后允许分割。大小包括时间戳。时间戳和在线轮转使用匿名管道转发相应输出，可能改变应用自身的缓冲行为。
- **自然周期**按本地时间计算。`hourly` 从整点开始，`daily` 从零点开始，`weekly` 从周一零点开始，`monthly` 从每月 1 日零点开始。也可写成 `1h`、`1d`、`1w`、`1mo`。启用轮转时至少要有一个有效条件。只按时间轮转时，先指定周期再把大小设为 `0`。
- **归档**放在原目录中，例如 `worker.20261229-093012.789.log`，重名时顺延毫秒，不覆盖已有文件。当前文件仍叫 `worker.log`，不计入保留份数。成功轮转后才清理旧归档。Backrun 使用 NTFS 备用数据流 `:Backrun.Rotation` 标记归档并核对文件身份，不按通配符删除文件。文件系统不支持标记或标记丢失时，无法确认的归档会保留。
- 为每个启用轮转的任务指定独立的普通文件，避免多任务同时写入、硬链接别名和重解析点。编辑器暂时阻止改名时继续向原文件追加，在线模式下等待至少 5 秒后随新输出重试。管道转发写盘失败时继续读取并丢弃无法保存的输出，5 秒后随新输出重试。可用 `backrun events demo` 查看错误或警告。

### 登录自启延迟

让任务在当前用户登录 30 秒后启动。`-a` 开启自启，`-D` 设置延迟。两条注册命令等价，任选一条即可。

```powershell
backrun add demo D:\Tools\worker.exe --autostart --autostart-delay 30s
backrun add demo D:\Tools\worker.exe -a -D 30s
```

延迟和开关可以分别设置。下面的操作会先保存 90 秒的延迟，关闭自启后再开启仍使用这个值。

```powershell
backrun set demo autostart-delay 1m30s
backrun set demo autostart false
backrun get demo autostart-delay
backrun set demo autostart true
```

- 只设置延迟不会开启自启。`reset demo autostart` 关闭自启并保留延迟。`reset demo autostart-delay` 清除延迟，保持开关不变。`0` 和 `0s` 都表示不延迟。不足整秒的时长会被拒绝。
- Windows 任务计划程序通过[登录触发器的 Delay 属性](https://learn.microsoft.com/en-us/windows/win32/taskschd/logontrigger-delay)负责等待。自启关闭且延迟非零时，只禁用登录触发器。自启关闭且没有延迟时无需触发器。
- 修改登录设置不会中断当前实例。手动 `start`、`restart` 不等待登录延迟。异常退出后的自动重试由 `restart-delay` 等重启策略控制。
- `info`、`status` 和 GUI 概览会显示关闭时保留的延迟。JSON 保留 `autostart` 布尔值，`autostartDelay` 是时长字符串。查询和导出采用统一写法，例如 `90s` 显示为 `1m30s`。

### 自动重启

默认 `never` 不自动重启。`on-failure` 仅在首进程非零退出时重启，`always` 也会重启正常退出的程序。已有任务继续使用原来的固定延迟和不限次数的设置。

```powershell
backrun add demo D:\Tools\worker.exe --restart on-failure --restart-delay 5s --restart-max-delay 1m --restart-limit 5 --restart-reset-after 1m
```

如果程序每次都很快失败，上例会依次等待 **5 秒、10 秒、20 秒、40 秒、1 分钟**。首次启动不占额度，最多再启动 5 次。第 5 次重启后，若进程树运行不足 1 分钟就结束且仍需重启，监管器记录错误事件 105 并退出。此后不会定时再试，手动启动或下次登录自启会重新计数。

- 一轮从首进程启动算到整个进程树结束，包含接棒进程的运行时间，等待重启的时间不计入。运行达到稳定时长时，连续次数归零，下次重启恢复初始延迟。累计次数保持不变。
- 两项限制可以单独使用。`backrun reset demo restart-max-delay` 恢复固定延迟，`backrun reset demo restart-limit` 取消次数上限。调整初始延迟和最大延迟时，每次 `set` 都要满足最大延迟不小于初始延迟。
- `backrun info demo -j` 顶层的 `restartDelay`、`restartMaxDelay`、`restartLimit`、`restartResetAfter` 是已保存的设置。未启用退避时，`restartMaxDelay` 为空字符串。查看当前实例使用 `backrun status demo -j`，查看触限原因使用 `backrun events demo`。
- 达到上限时，任务结果仍为最后一轮首进程的退出码。使用 `always` 时该值可能为 0。配置错误、进程创建失败等启动错误会直接结束监管器。

### 停止和手动重启

通过 Backrun 手动停止或重启任务时，默认使用 `auto`，最多等待 **10 秒**让应用自行退出。已有任务升级后也采用这个默认值。停止期间不会自动重启。若正在等待重试，监管器会直接取消等待并退出。

| 停止方式 | 行为 |
|---|---|
| `auto` | 先尝试 Ctrl+C，再尝试 `WM_CLOSE`。两阶段平分总超时。只有一种方式可用时，它可以用完全部时间。 |
| `ctrl-c` | 向任务独占的控制台发送 Ctrl+C。与任务外进程共用的控制台会被跳过。 |
| `wm-close` | 向任务进程的顶层窗口发送 `WM_CLOSE`，包括隐藏的窗口。 |
| `force` | 直接终止进程树，保留超时设置供以后切换方式时使用。 |

超时适用于整个进程树。无法发送所选请求，或到期后仍有进程运行时，Backrun 会强制终止进程树。如果监管器版本过旧、无法通信或没有响应，Backrun 会通过任务计划程序强制停止。可用 `backrun events demo` 查看停止结果。

应用如何响应取决于它自己的退出逻辑。有些程序收到 Ctrl+C 就会立即退出，有些程序收到 `WM_CLOSE` 只会隐藏窗口。请先用实际程序验证它能否完成保存和清理。直接在任务计划程序中结束任务、注销或关机时，Backrun 无法保证执行这套停止流程。

```powershell
backrun add demo D:\Tools\worker.exe --stop-method ctrl-c --stop-timeout 30s
backrun start demo
backrun set demo stop-method auto
backrun set demo stop-timeout 20s
backrun restart demo
```

上例中，旧实例仍按 `ctrl-c` 和 `30s` 停止，新实例才采用 `auto` 和 `20s`。如果无法确认旧实例已退出，或等待期间任务定义发生变化，`restart` 会报错并放弃启动。任务已停止时，`restart` 直接请求启动。

如果在 Windows 任务计划程序的任务属性中取消了“设置”下的“允许按需运行任务”，GUI 会在概览中提示原因，禁用启动和重启。`start` 对已运行或排队的任务仍返回 0，其他启动请求返回 1。`restart` 和 `restart --force` 都会在停止原实例前拒绝重启。停止、登录触发和运行中监管器的自动重试不受影响。`repair` 会保留该设置。

只想这一次跳过等待，可在任务名前后加 `-f` 或 `--force`，例如 `backrun stop demo -f` 或 `backrun restart --force demo`。这不会修改已保存的配置。等待应用退出期间，可以从另一个终端执行 `backrun stop -f demo`，也可以在 GUI 中右键该任务选择“强制停止”。**如果原命令是 `restart`，它仍会继续尝试启动新实例。**

## 任务环境变量

默认继承任务计划程序启动监管器时提供的环境。以下 PowerShell 示例为目标程序设置 `MODE`，在原有 `PATH` 前加入工具目录，并屏蔽 `HTTP_PROXY`。这些操作只影响该任务启动的程序及其子进程，不修改系统、用户或当前终端的环境。

```powershell
backrun add demo D:\Tools\worker.exe -E MODE=prod -X 'PATH=D:\Tools\bin;%PATH%' -U HTTP_PROXY -- --port 8080
```

| `add` 选项 | 修改已有任务 | 启动时的行为 |
|---|---|---|
| `-E`、`--env NAME=VALUE` | `backrun set demo env MODE=prod` | 按字面值设置，保留值中的等号和 `%变量名%`。 |
| `-X`、`--env-expand NAME=VALUE` | `backrun set demo env-expand 'PATH=D:\Tools\bin;%PATH%'` | 使用监管器继承的环境展开一次 `%变量名%`。 |
| `-U`、`--unset-env NAME` | `backrun set demo unset-env HTTP_PROXY` | 让目标程序看不到该变量。 |

变量名忽略大小写。一次 `add` 可以设置多个变量，同名规则会报错。`set` 每次新增或替换一个变量的规则。注意大写 `-E` 设置环境变量，小写 `-e` 指定标准错误文件。

`env-expand` 在任务启动时展开。它只读取原始继承环境，不能引用同一任务中其他规则设置的新值。未定义的引用保留原文，展开结果中的引用不会递归展开。运行中的监管器自动重启程序时复用首次启动的环境。修改后可用 `backrun restart demo` 立即应用。

```powershell
backrun set demo env 'MODE='       # 变量存在，值为空
backrun set demo unset-env MODE    # 变量不存在
backrun reset demo env MODE        # 撤销 MODE 的规则，恢复继承
backrun get demo env               # 列出其余规则
backrun get demo env PATH          # 输出保存的模板，保留 %PATH%
backrun reset demo env             # 撤销此任务的所有环境变量规则
```

`get demo` 和 `get demo env` 每条规则输出三列，依次为 `env`、变量名和操作（`set`、`expand`、`unset`），以制表符分隔。按名查询 `get demo env NAME` 输出保存的原值。空值输出空行并返回 0。变量被屏蔽或没有规则时返回 1，原因写入 stderr。查询不会读取当前终端或正在运行的进程环境。

**环境变量规则以明文保存在计划任务 XML 中，命令也可能留在终端历史中。请勿用它们保存凭据。** 使用环境规则前，请确保任务注册的监管程序也已升级到支持这些规则的版本。

## XML 导入导出

`export` 保存单个任务的名称、说明、登录自启设置（含延迟）和全部进程配置。**XML 含有完整启动参数和环境变量明文。请妥善保管，只导入可信的文件。** 导出的内容不含继承的环境、Windows 账户、监管器路径、运行状态或历史，也不打包 EXE 和日志等用户文件。

### 备份、恢复和复制

在原机器上导出任务。已有同名文件时默认报错，需要覆盖时加 `-f` 或 `--force`。

```powershell
backrun export demo .\demo.xml
```

将 XML 和应用文件复制到目标机器，检查并调整路径。从打算长期使用的 Backrun 位置运行导入命令。先预览，再注册。

```powershell
backrun import .\demo.xml --dry-run
backrun import .\demo.xml
```

新任务使用当前用户和执行导入的 `backrun.exe`。导入成功后不会立即启动程序。若恢复了登录自启，下次登录时会启动任务。

如需从 XML 恢复到另一个名称，可以用 `-n` 或 `--name` 指定新名称。以下两种方式任选一种。第二条命令在 PowerShell 7 中直接传递 UTF-8 XML。

```powershell
backrun import .\demo.xml --name demo2
backrun export demo - | backrun import - -n demo2
```

`export demo -` 的标准输出只含 XML。`import -` 从标准输入读取到流结束。诊断写入 stderr。旧版 Shell 可能改变管道或重定向文本的编码，跨环境备份建议直接指定文件路径。

### 替换已有任务

默认导入遇到重名会失败。编辑导出文件后，可以对已停止的任务使用 `-r` 或 `--replace`。它会**完整替换**配置，省略的项恢复默认值。任务名的原始大小写、已注册的监管程序路径及无关调度器属性保留。不存在、运行中、排队中、状态未知或无法确认归属的任务均不能替换。Backrun 不会自动停止或重启任务。

```powershell
backrun import .\demo.xml --replace --dry-run
backrun import .\demo.xml --replace
```

`-d` 或 `--dry-run` 使用相同的配置和冲突检查，显示目标任务、解析后的路径、登录自启、重启和停止策略等信息，不写入调度器。预览只显示启动参数数量和环境变量名称、操作。`--name` 可与 `--replace` 和 `--dry-run` 组合，指定要检查或替换的目标。

预览还会列出[运行条件检查](#检查运行条件)发现的问题，跳过 XML 中的 UNC 网络路径和设备路径。为方便先迁移配置、再部署文件，这部分结果仅供参考。缺少目标 EXE 等运行条件不会导致导入失败。注册后可用 `check` 单独检查并读取退出码。

### 手写 XML 和相对路径

导出使用绝对路径。手写文件时，可以将下例保存为应用目录内的 `demo.xml`。文件输入以 XML 所在目录为基准，标准输入以导入命令的当前工作目录为基准。这一规则适用于程序、工作目录和三个标准流。启动参数和环境变量值保持原样，不做路径转换。请先为输出文件准备好父目录。

```xml
<?xml version="1.0" encoding="UTF-8"?>
<BackrunTask xmlns="urn:backrun:export" version="1">
  <Name>demo</Name>
  <Description>本地服务</Description>
  <Autostart>false</Autostart>
  <AutostartDelay>30s</AutostartDelay>
  <Process>
    <Executable>.\worker.exe</Executable>
    <Arguments>
      <Arg>--config</Arg>
      <Arg>.\config.toml</Arg>
    </Arguments>
    <WorkingDirectory>.</WorkingDirectory>
    <Stdout>.\logs\worker.log</Stdout>
    <Stderr>.\logs\worker.err</Stderr>
  </Process>
  <Log>
    <Timestamp>both</Timestamp>
    <Rotate>online</Rotate>
    <RotateSize>50MiB</RotateSize>
    <RotateInterval>daily</RotateInterval>
    <RotateKeep>7</RotateKeep>
  </Log>
  <Restart>
    <Policy>on-failure</Policy>
    <Delay>5s</Delay>
    <MaxDelay>1m</MaxDelay>
    <Limit>5</Limit>
    <ResetAfter>1m</ResetAfter>
  </Restart>
  <Stop>
    <Method>ctrl-c</Method>
    <Timeout>30s</Timeout>
  </Stop>
  <Environment>
    <Variable name="MODE">prod</Variable>
    <Variable name="PATH" expand="true">D:\Tools\bin;%PATH%</Variable>
    <Unset name="HTTP_PROXY"/>
  </Environment>
</BackrunTask>
```

- 必须保留根元素、命名空间、版本、`Name` 和 `Process/Executable`。可选字段及默认值见[配置与生命周期](#配置与生命周期)。布尔值使用 `true` 或 `false`。
- `Log` 是 0.21 新增的可选元素。旧版无法读取含 `Log` 的任务和导出文件。需要回退时，使用新版先重置 `log-rotate`，再重置其余四个 `log-` 键，确认导出文件已省略 `Log`。
- `Stop` 是 0.18 新增的可选元素。`Method` 和 `Timeout` 可以单独设置，省略时分别使用 `auto` 和 `10s`。旧版无法读取含 `Stop` 的任务和导出文件。需要回退时，先用新版分别执行 `backrun reset demo stop-method` 和 `backrun reset demo stop-timeout`，之后导出也会省略 `Stop`。
- `AutostartDelay` 是 0.17 新增的可选元素。上例只保存 30 秒延迟，自启仍关闭。零延迟时导出会省略此元素，旧版 Backrun 不能导入包含它的 XML。已注册任务的延迟单独保存在登录触发器上，任务的 `Data` 格式没有变化。
- `MaxDelay`、`Limit` 和 `ResetAfter` 是 0.13 新增的可选元素。旧版无法读取含这些元素的任务，即使显式填写的是默认值。使用前请先升级任务注册路径上的 Backrun，或[切换到另一份 Backrun](#切换到另一份-backrun)。需要回退时，先用新版对这三个键分别执行 `reset`。
- 每个 `Arg` 保存一个参数，`<Arg/>` 表示空参数。`<Variable name="MODE"/>` 设置空值，`<Unset name="MODE"/>` 屏蔽变量。
- 文件和标准输入均使用 UTF-8，可带 BOM，单次导入上限 16 MiB。只接受上述 Backrun 格式。Windows 任务计划程序的原生 XML、未知版本、未知字段和重复的单值字段会被拒绝。
- 选项可放在文件路径之前或之后。任务名或文件名以 `-` 开头时，用 `--` 结束选项解析，例如 `backrun export -- -worker .\worker.xml`。导入时可用 `--name=-worker`。

## 检查运行条件

### 检查单个任务

```powershell
backrun check demo
$report = backrun check demo --json | ConvertFrom-Json
$report.checks | Where-Object level -ne 'ok'
```

`check` 检查已保存的任务定义，不启动程序，不写入文件或修改任务，也不显示启动参数和环境变量值。它反映当前账户在检查时的访问情况，无法保证目标程序成功启动或持续运行。

| 检查项 | 检查内容 |
|---|---|
| 任务定义 | 核对归属和配置。任务被禁用、禁止按需启动或调度器状态未知时给出警告。 |
| 监管程序 | 检查已注册的路径。指向另一份有效 EXE 时给出警告，便于确认是否要切换副本。 |
| 目标程序和工作目录 | 检查程序是否为普通文件，工作目录是否存在且为目录。 |
| 标准输入、输出和错误 | 默认 `NUL` 视为正常。若配置的日志功能没有可用输出流则提示警告。对已有普通文件检查读取或追加权限及共享冲突。运行中的任务可能独占写入，遇到共享冲突会说明未验证追加权限。输出文件尚未创建时仅确认父目录存在，不试写。特殊设备和命名管道会跳过并给出警告。 |

`-j` 和 `--json` 可放在任务名前后。JSON 包含 `name`、`checks`、`errors` 和 `warnings`，每项检查包含 `key`、`level`（`ok`、`warning` 或 `error`）、`path` 和 `message`。无错误时返回 0，只有警告也返回 0。有错误时返回 1，完整报告仍输出到 stdout。任务不存在、无法确认归属或定义不可读取时，只向 stderr 报错。

### 检查全部任务

升级 Backrun 或修改多项配置后，可以一次查看哪些任务有启动问题，哪些运行实例还在使用旧配置或不同版本的监管器。

```powershell
backrun check --all
$report = backrun check -a -j | ConvertFrom-Json
$report.tasks | Where-Object level -ne 'ok' | Select-Object name, state, level
```

`-a` 和 `--all` 等价，不能与任务名同时使用。`-j` 或 `--json` 可以放在这两个选项之前或之后。全量检查不会修复路径、重启任务或写入 Backrun 事件。运行中的任务还会与当前保存的配置及执行检查的 Backrun 版本进行比对。

| 级别 | 含义 |
|---|---|
| 错误 `error` | 例如目标程序不存在或无法打开输出文件。 |
| 警告 `warning` | 例如任务已禁用，或注册的监管程序指向另一份 EXE。 |
| 提示 `notice` | 配置待重启生效、监管器版本不同，或暂时无法取得实例信息或完成比对。配置变更只列出项目名称。 |
| 正常 `ok` | 未发现上述问题。已停止的任务不做运行实例比对。 |

每个任务按最高级别统计一次，报告仍列出该任务的其他问题。存在错误时返回 1，只有警告或提示时返回 0。无法确认归属或读取定义的任务会跳过，原因写入 stderr。无法枚举任务时返回 1。

JSON 的 `tasks` 是任务数组，`errors`、`warnings`、`notices` 分别是各级别的任务数，`skipped` 是跳过的注册项数。每个任务包含 `name`、`state`、`level`、`checks`、`errors`、`warnings` 和 `runtime`。任务内的错误和警告数按检查项统计。取得实例信息时，`runtime` 包含 `configState`、`changedKeys` 和 `versionState`，含义见[配置何时生效](#配置何时生效)。否则为 `null`。

## 移动与排错

### 修复失效路径

移动或改名 Backrun 后，从新位置运行以下命令。省略任务名会检查全部可管理任务，指定名称只处理该任务。`-d` 或 `--dry-run` 列出原注册路径、当前 EXE 和计划操作，不写入任务。

```powershell
.\backrun.exe repair --dry-run
.\backrun.exe repair demo
```

普通修复只更新已失效的监管程序路径。仍可访问的另一份副本会保留并报告。无法确认归属、配置损坏、配置版本未知或无法判断原文件是否存在时，保留任务并给出诊断。`repair --dry-run` 不占用管理锁，其他窗口可以同时操作任务，预览只反映读取时的状态。

### 切换到另一份 Backrun

复制 Backrun 到其他位置后，从新副本点击“启动”仍会使用任务原先注册的监管程序。要切换到新副本，从准备长期使用的新目录启动 GUI，点击“重新绑定”，或执行以下命令。

```powershell
.\backrun.exe version
.\backrun.exe info demo
.\backrun.exe repair demo --rebind --dry-run
.\backrun.exe repair demo -b
.\backrun.exe check demo
```

`-b` 或 `--rebind` 只允许指定一个归属明确的任务。修复和重新绑定都只更新监管程序路径，保留应用配置、参数、环境变量及登录自启，不会启停任务。

**注册路径立即更新，下次启动任务时生效。** 当前监管器和目标进程继续运行。即使目标进程退出后由当前监管器自动重试，也沿用原监管器。若新旧 EXE 的构建指纹不同，当前实例仍会显示版本差异，直到下一次由任务计划程序启动新监管器。

### 打开应用输出文件

```powershell
backrun log demo
backrun log demo --stdout
backrun log demo -e -g
backrun log --gui --stderr demo
```

默认打开已配置的 `stdout` 文件。仅在未配置 `stdout` 时回退到 `stderr`。`-o` / `--stdout` 和 `-e` / `--stderr` 可显式指定其中一个流。未配置所选流、文件不存在或路径指向目录时会报错。Backrun 不会创建文件或补录输出。两个流写入同一文件时，打开的是同一份内容。

CLI 优先使用当前终端的 `EDITOR`，支持带参数的命令，如 `$env:EDITOR = 'code --wait'`。带空格的程序路径可用双引号包裹。Backrun 等待编辑器命令退出，命令配置错误或运行失败时报告错误。任务自身的环境变量不参与选择编辑器。

未设置 `EDITOR` 时，CLI 尝试运行 Windows 系统目录中的 `edit.exe`。该文件不存在时，使用当前用户的 `.txt` 默认应用。`-g` / `--gui` 和 GUI 的“打开”按钮直接使用这一默认应用。没有指定默认应用时使用记事本。若已指定的编辑器启动失败，Backrun 会提示应用名称和失败原因。

命令和 GUI 都使用任务已保存的路径。如果该路径有待重启的修改，会提示当前实例可能仍在写入旧文件。编辑器可以修改原文件，查看时请避免覆盖正在追加的日志。

### 退出码和事件日志

管理命令成功返回 0，语法或参数错误返回 2，操作失败返回 1。错误写 stderr。进程树自行结束时，监管器返回首进程的退出码。监管器成功处理手动停止请求后返回 0。配置、进程、Job 和重定向错误分别返回 `0xE0000065` 到 `0xE0000068`，启动错误不会无限重试。

如果管道读端提前关闭，导致管理命令无法写出结果，命令返回 1。**写出失败不会回滚已完成的操作。** 例如 `restart` 可能已重启任务，批量 `repair` 可能已更新部分路径。重试前请先用 `status` 或 `info` 核对。

`events` 读取本机 Windows 应用程序日志中来源为 `Backrun`、当前账户有权查看的事件。它不会连接任务计划程序，也不会读取目标程序的 `stdout` 或 `stderr` 文件。

```powershell
.\backrun.exe events
.\backrun.exe events "本地服务"
.\backrun.exe events -s
.\backrun.exe events --system --reverse -n 20
.\backrun.exe events -n 20
.\backrun.exe events "本地服务" --limit 10 --json | ConvertFrom-Json
```

默认显示程序和任务两类事件。指定任务名时只显示该任务的监管器事件，按完整名称匹配，忽略大小写。查询结果可能包含本机其他账户或以前同名任务的事件。删除任务后仍能查询 Windows 保留的历史。

- `-s` 或 `--system` 只看 Backrun 自身的程序事件，不能同时指定任务名。创建、修改和删除任务属于程序事件。
- `-n` 或 `--limit` 先从筛选结果中取最近的指定条数。省略或设为 `0` 时不限制条数。
- CLI 默认从旧到新显示，`-r` 或 `--reverse` 改为从新到旧。例如 `events -n 20` 和 `events -n 20 -r` 选中相同的 20 条记录，显示顺序相反。
- `-j` 或 `--json` 按相同顺序输出 JSON 数组。每条包含带时区的时间 `time`、级别 `level`（`info`、`warning`、`error` 或 `unknown`）、事件号 `id`、类别 `scope`（`task` 或 `system`）、任务名 `name`（程序事件为空）和详情 `message`。没有匹配记录时返回 `[]`，读取失败时返回 1 并将错误写入 stderr。

| 事件 ID | 级别 | 含义 |
|---|---|---|
| 101–104 | 错误 | 分别为配置与环境准备、进程操作、Job 操作、标准流重定向失败。 |
| 105 | 错误 | 连续重启次数已用尽，监管器停止重试。记录上限和最后一轮首进程的退出码。 |
| 106 | 错误 | 管道转发日志时读写失败，可能丢失部分输出。 |
| 201 | 警告 | 首进程以非零退出码结束。 |
| 202 | 警告 | 已计划自动重启。记录连续重启次数和本次延迟。等待期间可以停止任务。 |
| 203 | 警告 | 停止请求无法送达、监管器不可用或等待超时，已转为强制终止。 |
| 204 | 警告 | 日志轮转失败，继续写入原文件。 |
| 205 | 警告 | 无法标记或清理日志归档，可能多保留一些文件。 |
| 301 | 信息 | 监管器已启动目标进程。 |
| 302 | 信息 | 进程树已结束，首进程退出码为 0。 |
| 303 | 信息 | Backrun 执行停止或重启，已确认原活动实例停止。重复停止已停止的任务不会产生新事件。 |
| 304 | 信息 | 发送 Ctrl+C 或 `WM_CLOSE` 后，整个进程树在超时前退出。 |
| 305 | 信息 | 按 `force` 设置或用户本次请求强制终止进程树。 |
| 401、402 | 信息 | Backrun GUI 或 CLI 启动、退出。包含版本、进程 ID 和运行方式，退出时记录退出码。 |
| 403–405 | 信息 | 依次为已创建、修改、删除任务。只在实际写入成功后记录任务名，预览和未改动的配置不会产生变更事件。 |
| 501 | 错误 | CLI 参数解析或命令执行失败。 |
| 502 | 错误 | GUI 运行或操作失败。连续刷新时遇到同一次调度器故障，只记录首次失败。 |

查询事件和执行 `check --all` 不会产生新事件。帮助、版本查询和调度器内部的 `run` 不写程序启停事件。程序失败事件只记录操作阶段和可用的系统错误码，完整错误显示在终端或窗口中。事件日志可能被同机其他账户读取，请勿在任务名称中包含敏感信息。

每个监管实例对相同事件 ID 每分钟最多写一次。日志写入失败不会改变任务结果。在任务计划程序中直接结束实例或强制终止监管器时，可能没有停止记录。Backrun 不安装系统级事件源或消息资源，事件查看器可能提示找不到描述，可在“Windows 日志 → 应用程序”的事件“详细信息”中查看原始字符串。

从 0.19 起，一条事件包含两条字符串。第一条是可直接阅读的英文原文，任务事件保留 `[任务名]` 前缀。第二条是含格式版本、消息标识、名称和必要参数的 JSON。以下是一次自动重试（事件 202）的结构化数据示例。

```json
{"v":1,"key":"restart","name":"demo","args":{"code":23,"count":0,"delay":"5s"}}
```

`events` 和 GUI 在读取时用所选语言显示同一条记录，无需重启任务。旧版 Backrun 仍能读取第一条原文。旧事件只保留原来的语言，结构化数据损坏或版本和消息标识无法识别时也会显示原文。Windows 事件中的参数不含目标程序的启动参数或环境变量值。

从 0.20 起，读取结构化事件时，Backrun 会为明确记录为 Win32 或 HRESULT 的错误码附上可用的 Windows 说明。`events -j` 的 `message` 也包含此说明。目标进程的退出码不作系统错误解释。此操作不会改写 Windows 事件日志。

## 下载与自动发布

[正式版](https://github.com/amorphobia/backrun/releases/latest)和 [master 预览版](https://github.com/amorphobia/backrun/releases/tag/latest)均提供 Windows x64 的 `backrun.exe`、校验文件 `backrun.exe.sha256` 和 `LICENSE`。可用 `Get-FileHash .\backrun.exe -Algorithm SHA256` 核对下载文件。

[GitHub Actions](.github/workflows/release.yml) 在 Windows 上生成资源、运行静态检查和全量 Go 单元测试、构建 EXE，再用 Windows PowerShell、PowerShell 7 和 CMD 测试命令行。全部通过后发布同一份 EXE。

| 推送内容 | 发布行为 |
|---|---|
| `master` 分支 | 将固定 Git 标签 `latest` 移到通过测试的分支头，更新同名预发布。程序版本沿用源码中的版本号，可用 `backrun version` 核对 Git 提交。 |
| `vX.Y.Z` 标签 | 发布到该标签的正式 Release。例如 `v1.2.3` 会将程序版本和 Windows 文件版本设为 `1.2.3`，保留其他标签的制品。 |

发布任务只使用仓库自带的 `GITHUB_TOKEN`。仓库需允许工作流写入 Release、更新 `latest` 标签及替换同名制品。重跑旧构建时，如果分支或标签已指向其他提交，就会跳过发布。

## 从源码构建

在 Windows x64 上安装 Go 1.27.3 或以上版本和 MinGW-w64，确保 `go` 和 `windres` 均在 `PATH` 中。本轮使用 Go 1.27.5。在仓库根目录依次执行以下命令。

**首次克隆或解压源码后，请先执行 `go generate .`，再运行测试、静态检查或构建。** Git 忽略生成的 `internal/i18n/messages_gen.go` 和 `backrun_windows_amd64.syso`。如果编辑器提示 `undefined: Messages`，请先生成这两个文件。

```powershell
go mod download
go mod verify
go generate .
go test -count=1 ./...
go vet ./...
go build -trimpath -ldflags="-s -w" -o dist/backrun.exe .
```

翻译源文件在 [internal/i18n/locales](internal/i18n/locales) 中，按语言和模块拆分。两种语言使用相同的键名和 Go 格式占位符。[消息生成器](internal/i18n/cmd/catalog/main.go) 校验重复键、缺失翻译和占位符，并生成 `Messages` 结构体。构建时通过 `go:embed` 将 JSON 嵌入 EXE，无需分发语言文件。

[资源生成程序](assets/generate.go) 用 MyGo 从 [`assets/backrun.svg`](assets/backrun.svg) 渲染九种尺寸的图标。16、20 px 只使用 `#gear` 组中的绿色齿轮和白色圆心，上下各留 1 px。24、32、40、48、64、128 和 256 px 保留叠放窗口和齿轮。程序将这些图标打包为临时 ICO，再由 `windres` 按照[资源定义](assets/backrun.rc)，将图标、[应用清单](assets/backrun.manifest)和[版本号](internal/version/version.go) 编译到 `backrun_windows_amd64.syso`。临时 ICO 会自动清理。

`go build` 和 `go test` 不会自动执行生成命令。修改翻译、SVG、清单或版本号后，请重新运行 `go generate .` 再测试和构建。主窗口和各对话框按窗口 DPI 从 EXE 的图标组中加载标题栏小图标，运行时无需额外的资源文件。

`version` 与 Windows 文件属性共用版本号。构建时有未提交修改，提交号会带上 `-dirty` 后缀。GUI、`status` 和 `info` 显示短提交号，例如 `0e4bcc6-dirty`，`version` 保留完整提交号。JSON 仍分别提供 `revision` 和 `modified`。使用源码压缩包或显式指定 `-buildvcs=false` 时，缺少提交记录会显示“未知”。运行时无需安装 Git。

如需对照旧系统的窗口行为，可在构建命令中将链接选项改为 `-ldflags="-H=windowsgui -s -w"`，另存为 `dist/backrun-gui.exe`。这种构建在交互式 PowerShell 直调时可能提前返回，需要 `| Out-Host` 等待。

运行时只需 `dist\backrun.exe`。Go 测试使用自建进程和临时文件，不会注册任务。以下显式验收需要普通用户的交互桌面，以及 PowerShell 7.2+、Windows PowerShell 5.1 和 CMD。

```powershell
.\scripts\Test-Terminal.ps1 -Exe .\dist\backrun.exe
.\integration\Test-Windows.ps1 -Exe .\dist\backrun.exe
.\integration\Test-Windows.ps1 -Exe .\dist\backrun.exe -Cases T12 -DesktopSeconds 60
```

第二条命令覆盖 T03–T11 和 T13–T32，会在 `\Backrun` 下创建唯一命名的临时任务，运行自建演示进程，检查归属后清理。若有其他任务，T11 会跳过全局修复。

- T13–T15 分别验证注册选项与参数透传、任务详情、环境变量管理。T16–T17 验证 XML 往返、预览、替换保护、相对路径和管道复制。
- T18 核对运行条件报告和只读行为。T19 使用独立 EXE 副本验证按名修复、运行中重新绑定、当前进程保持不变和下次启动的实际路径。T20 验证任务事件、筛选和排序。T21 验证程序事件、错误信息脱敏和查询只读性。
- T22 验证运行实例详情、进程接棒、等待自动重启、重启计数和停止后的状态。T23 验证目标程序和参数编辑、配置还原、监管器版本差异及自动重试和手动重启时的配置生效行为。T24 验证指数退避、触限停止、稳定运行后重置、配置变更和等待期间手动停止。
- T25 用模拟编辑器验证输出流选择、路径传递、错误处理、等待编辑器退出以及待生效路径提示。T26 验证运行中复制、重名保护、重命名后的监管路径、登录自启、禁用状态和历史事件归属。T27 验证全部任务检查的汇总、故障与待重启提示、单任务兼容性及只读行为。
- T28 检查自启和延迟的四种组合、禁用后保留延迟、XML 往返、复制和重命名，以及手动启动、重启和自动重试的独立性。
- T29 验证停止策略、超时强制终止、等待期间管理其他任务和强制停止、重启顺序与配置变更保护、停止事件及 XML 往返。
- T30 验证语言偏好与别名、参数边界、JSON 和 XML 的稳定性，以及同一条 Windows 事件的双语显示与原始数据。
- T31 验证双流合并、时间戳、大小和自然日触发的轮转、保留数量、同名格式普通文件保护以及配置查询与导出。
- T32 验证禁止按需启动时的启停保护和检查警告，以及编辑、重新绑定和重命名后该限制仍然生效。

T20、T21、T24、T26、T27、T29 和 T30 需要允许读写 Windows 应用程序日志。测试产生的事件按系统保留策略清理。

第三条命令单独运行桌面观察场景，期间可无参数打开和关闭管理窗口。真实注销登录及任务计划程序界面编辑需单独验证。

默认的 `go test ./...` 使用 MyGo 的离线测试器验证列表、详情和编辑控件。如需在真实任务计划程序中验证整份配置保存、复制、重命名和过期操作保护，可以在普通账户下执行下列命令。测试只注册随机名称的临时任务，无触发器、不启动，结束时核对身份并清理。

```powershell
$env:BACKRUN_TEST_SCHEDULER = '1'
try {
    go test -count=1 -run '^Test(SaveConfig|CopyRename)Scheduler$' ./internal/core
} finally {
    Remove-Item Env:BACKRUN_TEST_SCHEDULER
}
```

## 开源许可

Backrun 采用 [GNU 通用公共许可证第 3 版](LICENSE)（`GPL-3.0-only`）授权。
