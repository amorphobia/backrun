# Backrun 1.0 发布前代码审查 · 第一阶段

2026-12-30 · Backrun 0.22.0 · `master` · `4bf3c57aeb8a916f09b23ee051a2153baeb3234a`

**21 项均已评审，5 项已修复，16 项归档。** 正文保留初审时的复现条件及修复结果。初审基线为上方提交，修复记录见[验证结果](#修复验证)。

| 评审状态 | 数量 | 编号 |
| --- | ---: | --- |
| 已修复 | 5 | R07 按需启动限制、R09 右键菜单刷新、R10 输出前解锁、R17 CLI 输出失败、R19 自启延迟校验 |
| [归档（暂时搁置）](#归档) | 11 | R05、R06、R11–R16、R18、R20、R21 |
| [归档（不处理）](#归档) | 5 | R01–R04、R08 |

**判断依据** 以普通 Windows 账户、本地程序和日志、GUI 编辑及 CLI 脚本为主要场景。依据代码路径、复现记录和触发条件作定性判断，未统计实际用户发生率。多项条件需同时满足、依赖短暂并发时序或特殊输入的问题暂时搁置。原 P0–P3 表示初审时评估的后果，归档项保留原编号、证据和评审结论。

**实测**指实际执行相关代码，**模拟**指使用替身、构造数据或注入延迟验证某个环节，**静态**指根据调用链和 API 约定推演。详见[审查范围与验证记录](#审查范围与验证记录)。

## 启动、停止与任务控制（初审 P1）

### R07 禁止按需启动的任务仍能执行重启，可能停下后无法恢复（已修复）

**模拟与 API 核对** · [定义解析](internal/scheduler/definition_windows.go#L40) · [重启顺序](internal/core/service_windows.go#L290) · [启动调用](internal/scheduler/store_windows.go#L360)

新建任务显式允许按需启动。若后来在任务计划程序取消该选项，登录触发器仍可运行任务。给现有测试 XML 加入 `<AllowStartOnDemand>false</AllowStartOnDemand>` 后，解析成功，`SameDefinition` 仍返回 `true`。执行 `restart` 会先停原实例，再调用 `Run`。微软说明此设置为假时，`Run` 可以无错误返回而不执行任务，Backrun 因而可能报告启动请求成功。[Run](https://learn.microsoft.com/en-us/windows/win32/taskschd/registeredtask-run) 和 [AllowDemandStart](https://learn.microsoft.com/en-us/windows/win32/taskschd/tasksettings-allowdemandstart)

**修复（方案 A）** 读取并尊重任务计划程序的按需启动设置，缺省视为允许。只增加检测、提示和操作保护，不增加 Backrun 配置项，`repair` 不改动该设置。保留任务的读取、编辑、登录触发和监管器内部自动重试能力。

- **CLI** 禁止按需启动时，`start` 对已运行或排队的任务仍返回 0，其他启动请求报错并返回 1。`restart` 和 `restart --force` 都须在停止原实例之前拒绝请求，退出码为 1。`--force` 只跳过优雅停止等待。`stop` 和 `stop --force` 沿用现有流程。
- **GUI** 顶部和右键菜单均禁用“启动”“重启”和“立即重启”，在概览中说明原因。保留“停止”“强制停止”和配置待生效提示。
- **检查** 单项和全部检查都在现有的 `definition` 项报告警告，无其他错误时返回 0。提示用户到任务计划程序的任务属性中启用“允许按需运行任务”。
- **重启保护** 停止前先检查，调用 `Run` 前再次读取并核对。若等待期间设置变成禁止启动，放弃启动并明确告知原实例已停止。用[控制器替身](internal/core/service_windows_test.go#L52)验证禁止启动时不先停止，以及等待期间设置变化时不再启动。

### R09 右键菜单在自动刷新后可能启动同名任务的新程序（已修复）

**离线实测** · [自动刷新与 F5](internal/desktop/view_windows.go#L29) · [5 秒间隔](internal/desktop/desktop_windows.go#L179) · [右键菜单](internal/desktop/view_windows.go#L169) · [菜单派发](internal/desktop/view_windows.go#L292) · [过期操作约定](README.md#L84)

主窗口处于活动、可见、空闲且未编辑的状态时，上次刷新完成约 5 秒后会自动重新读取任务列表。右键菜单打开期间也可能收到新列表，无需按 `F5` 或点击“刷新”。离线测试保持“日志归档”的右键菜单打开，直接向 `setTasks` 传入同名但 `Executable` 已变更的任务列表，模拟刷新结果到达。下一帧点击“启动”，两种主题都派发了新程序的快照，`ControlUnchanged` 也会以这份新快照为准。测试在派发处截获请求，没有启动程序。

**修复** 任务右键菜单打开时暂停主窗口的自动刷新，忽略 `F5` 和工具栏刷新请求。若菜单打开前已有[异步刷新](internal/desktop/desktop_windows.go#L157)在进行，菜单关闭前暂缓应用结果，避免菜单操作切换到新配置。

菜单操作使用打开时的任务快照，执行前沿用现有的定义校验。若同名任务已被修改，拒绝过期操作。菜单关闭后恢复刷新，若期间已到刷新时间或有待处理的结果，合并为一次更新。若菜单操作已触发更新，丢弃更早的结果。扩展 [TestTaskActions](internal/desktop/tasks_windows_test.go#L70)，覆盖自动刷新到期、按 `F5`、先前的刷新返回、选择操作和取消菜单。

### R10 CLI 输出阻塞时会占住管理锁，影响其他任务（已修复）

**静态** · [打开与延迟关闭服务](internal/cli/execute_windows.go#L142) · [打印修复结果](internal/cli/execute_windows.go#L190) · [锁的范围](internal/core/service_windows.go#L31)

`repair --dry-run` 也持有当前账户的全局管理锁。若下游进程不再读取管道，大量结果写满管道后，`defer s.Close()` 无法执行。另一终端操作无关任务也可能在等待 20 秒后报忙。`start` 和 `restart` 打印结果时还持有该任务的重试锁。若此时输出阻塞且应用很快退出，监管器等待重试许可 30 秒后会按配置错误结束。

**修复** CLI 先取回结果、关闭服务，再写 stdout 和 stderr。`repair --dry-run` 只读任务定义，不再申请管理锁。[阻塞测试](internal/cli/execute_windows_test.go)用同步管道暂停输出，通过服务和锁替身验证成功消息与修复警告写出前已释放相应的锁。

## CLI 输出与 GUI 编辑（初审 P2）

### R17 部分命令写出失败仍返回成功（已修复）

**静态** · [repair 输出](internal/cli/execute_windows.go#L198) · [启停、注册和删除](internal/cli/execute_windows.go#L241) · [进程返回值](main_windows.go#L91)

`repair`、`add`、`remove`、`start`、`stop`、`restart` 的成功消息忽略 `fmt.Fprint*` 返回的错误。若下游关闭管道，`repair --dry-run` 可能只交付部分结果，调用者仍看到退出码 0。相邻的 `copy`、`rename` 等分支会返回写入错误。

**保留依据** 脚本按需读取部分结果后提前关闭管道，就可能使后续写入失败。这里不要求管道长时间堵塞，也不要求两条管理命令并发。只有写入实际失败才受影响，普通短消息可能早已写完。

**修复** 管理命令写出失败时返回 1，并区分已完成的操作与预览。批量修复保留各任务的操作错误，即使故障发生在输出中断后的结果行。[断管及部分写入测试](internal/cli/execute_windows_test.go)分别覆盖关闭读端、部分写入后失败，以及 stdout、stderr 与操作同时出错。

### R19 关闭登录自启后，非法的延迟值会锁在灰色输入框里（已修复）

**实测** · [延迟控件](internal/desktop/autostart_windows.go#L50) · [保存校验](internal/desktop/editor_windows.go#L174)

在已启用登录自启的任务中将延迟改为 `-1`，取消勾选后保存。MyGo 离线测试确认 `Autostart=false`，输入框已禁用，保存仍提示延迟须为非负整数。用户必须重新启用才能修改。

**保留依据** 清空原延迟、改为关闭自启、保存，是正常编辑时可能连续进行的操作，无需故意输入负数。补充离线复测中，经典和现代主题都在延迟为空且自启已关闭时拒绝保存。

**修复** 关闭自启时保留合法修改。输入为空、负数或换算后溢出时，恢复最近一次有效的数值和单位。[TestLogonDelayControls](internal/desktop/autostart_windows_test.go#L40) 覆盖关闭后保存、重新启用、合法的零延迟和变更判断。

## 审查范围与验证记录

主审与三个子代理按模块并行阅读实现和现有测试，主审复核交叉调用、合并重复发现并进行定向验证。所有行号都对应本报告开头的提交。下表中未单列缺陷的内容仅表示本轮没有找到足够证据。

| 范围 | 重点与依据 |
| --- | --- |
| 监管器与共享内存 | [Job 和句柄](internal/supervisor/job_windows.go)、[停止与进程树](internal/supervisor/stop_windows.go)、[4 KiB 快照](internal/instance/snapshot_windows.go)、[字段比较](internal/instance/config.go)。核对接棒、退避、停止信号、快照校验、PID 与创建时间、构建指纹及旧元数据回退。按名停止的并发边界见归档 R06。 |
| 调度器与配置 | [COM 生命周期](internal/scheduler/com_windows.go)、[定义归属](internal/scheduler/definition_windows.go)、[保存与回读](internal/scheduler/store_windows.go)、[XML](internal/config/xml.go)、[环境变量块](internal/supervisor/environment_windows.go)。核对 SID、操作锁、注册更新、触发器、复制和改名、相对路径、参数与变量往返。 |
| 输出与诊断 | [文件轮转](internal/logfile/file_windows.go)、[管道](internal/supervisor/streams_windows.go)、[编辑器选择](internal/logfile/editor_windows.go)、[事件读取](internal/eventlog/read_windows.go)。核对时间戳、自然周期和大小条件、文件共享、写入失败、清理、排序及本地化降级。 |
| CLI、GUI 与 Windows | [入口](main_windows.go)、[参数解析](internal/cli/parse.go)、[桌面异步操作](internal/desktop/desktop_windows.go)、[语言](internal/i18n/language_windows.go)、[结果码](internal/resultcode/result_windows.go)、[控制台](internal/console/console_windows.go)。核对 JSON 选项位置、退出码、过期快照、双语、经典与现代主题、已有 DPI 测试及系统差异。 |
| 构建与维护 | [资源生成](assets/generate.go)、[CI](.github/workflows/release.yml)、[Windows 验收记录](VALIDATION.md)。版本、资源、测试与发布链路均有检查。跨层问题集中在文件归属、操作对象的身份和锁的释放时机。 |

### 初审运行结果

Windows 11 x64，系统构建 26200，Go 1.27.5。使用现有生成资源，清空测试子进程的 `BACKRUN_TEST_SCHEDULER` 开关。下列命令均返回 0。

```powershell
go test -count=1 ./...
go vet ./...
go vet ./assets/generate.go
go test -race -count=1 ./...
```

另外通过 Go `-overlay` 在仓库外临时加载针对性测试，包含 NTFS 临时文件、测试 Job、MyGo 离线窗口、内存调度器替身和合成的错误与事件。定向测试用于观察当前行为，未纳入仓库的长期测试集。通过原有测试与竞态检测仍可能存在跨进程的时序问题。

初审阶段未注册、改写或启停真实计划任务，未重跑 [Windows 集成脚本](integration/Test-Windows.ps1)，未重新生成资源、发版或修改业务代码。Windows Server 2022 Desktop Experience、真实注销登录与自启延迟、MMC 保存后再读取、跨物理显示器 DPI 切换和旧系统启动闪窗仍需独立验收。

### 修复验证

2026-12-31，Windows 11 x64 普通账户。构建和运行记录见 [Windows 验收记录](VALIDATION.md)。

- R07 用 [T32](integration/Test-Windows.ps1) 在真实调度器上修改独立临时任务，验证两种重启均不会停止原进程、强制停止仍有效、单项检查仅报告警告，以及编辑、修复和重命名保留该限制。停止期间设置变化用控制器替身验证。
- R09、R19 通过 MyGo 的经典和现代主题离线测试。菜单测试覆盖取消、选中操作、已在途的刷新和更晚的操作结果。
- R10、R17 的管道与写入错误定向测试连续运行 50 轮通过。未对用户的任务做阻塞或断管实验。

## 归档

以下 16 项均保留原编号。R01–R03 初审为 P0，R04–R06、R08、R11 为 P1，R12–R16、R18、R20 为 P2，R21 为 P3。暂时搁置的项目在出现相应使用场景或实际故障时再评估。

### R01 旧归档被改写或从别处移入后仍可能被删除（不处理）

**实测** · [标记与校验](internal/logfile/archive_windows.go#L149) · [按句柄删除](internal/logfile/archive_windows.go#L201) · [保留清理](internal/logfile/archive_windows.go#L228)

归档标记包含卷序列号、文件 ID、长度和基本文件名。清理前虽有二次校验，但两次都无法识别等长的原位修改，也不能证明归档来自当前日志目录。只在启用保留上限且有新归档产生时触发。默认 `log-rotate-keep=0` 不清理。

- 在临时 NTFS 目录设置 `online`、大小 `2` 字节、保留 `1` 份。写入 `1\n2\n` 后，将首份归档第一个字节原位改为 `X`，确认内容为 `X\n`。再写 `3\n`，修改后的归档消失。
- 分别在 A、B 两个同卷目录使用 `worker.log`。将 A 的归档原名移入 B，保留文件 ID 和备用数据流。B 按保留 1 份轮转后，移入的归档也被删除。

**评审结论** 人工原位修改归档和将其他目录的归档移入当前目录均超出 Backrun 应保护的使用范围。保留现有归档标记与清理规则，无需增加内容摘要、来源目录校验或额外读盘。

### R02 重命名遇到外部并发修改时可能丢失原配置（暂不处理）

**模拟** · [finishRename](internal/scheduler/rename_windows.go#L43) · [保存回读](internal/scheduler/store_windows.go#L261) · [删除前检查](internal/scheduler/store_windows.go#L398)

场景假设是同一账户下还有工具直接写入 Windows 任务计划程序，例如管理脚本在 Backrun 改名时恰好同步任务定义。无需假设恶意软件介入。正常通过 Backrun CLI 或 GUI 发起的写操作受[同一把管理锁](internal/core/service_windows.go#L50)串行保护。外部工具绕开该锁，才可能在 Backrun 创建并核对 B、删除 A 的短暂间隔内改变任一侧。

| 在 A 改名为 B 的过程中插入外部操作 | 用内存替身执行 `finishRename` 的结果 |
| --- | --- |
| B 回读成功后被删除，A 仍是原定义 | 返回成功，A 和 B 都不存在 |
| A 被替换为另一份可管理定义，B 仍保存原配置 | 删除 A 被拒绝。回滚只确认 A 可读，随后删除 B 并称已保留原任务。剩下的是替换后的 A |

**评审结论** 这两种情况都要求外部工具恰好在改名过程中修改任务，发生频率低，暂不处理。保留现有管理锁、回读和回滚逻辑。

### R03 GUI 导出可能覆盖保存对话框关闭后才出现的文件（不处理）

**模拟** · [GUI 导出](internal/desktop/desktop_windows.go#L382) · [临时文件提交](internal/taskfile/file_windows.go#L18)

保存对话框能对当时已存在的文件提示覆盖。返回路径后，GUI 异步编码 XML 并无条件调用 `taskfile.Write(path, data, true)`，最终使用 `MOVEFILE_REPLACE_EXISTING`。若另一窗口在这段时间创建同名文件，本次操作也会替换它。

**复查** 在临时目录记录一个不存在的目标，模拟另一个窗口先写入 `other window`。按 GUI 的参数调用写入函数后文件变为 `export`，改用 `force=false` 则返回文件已存在。未自动操作原生保存对话框。

**评审结论** GUI 导出 XML 维持现状，保留原生覆盖确认和临时文件提交，不增加二次确认。

[Windows 保存对话框](https://learn.microsoft.com/en-us/windows/win32/api/shobjidl_core/ne-shobjidl_core-_fileopendialogoptions)默认提示覆盖。[WinForms 的 OpenFile](https://github.com/dotnet/winforms/blob/main/src/System.Windows.Forms/System/Windows/Forms/Dialogs/CommonDialogs/SaveFileDialog.cs#L69-L74)随后用 `FileMode.Create` 写入，也存在同类间隔。对于持续编辑的文件，[VS Code](https://github.com/microsoft/vscode/blob/main/src/vs/platform/files/common/fileService.ts#L468-L502)还可依据上次读取的文件信息检查冲突。

### R04 把输出路径误设为目标程序时，启动前轮转会移走程序（不处理）

**实测** · [配置校验](internal/config/log.go#L112) · [运行检查](internal/core/check_windows.go#L120) · [准备标准流](internal/supervisor/job_windows.go#L16) · [启动时轮转](internal/logfile/file_windows.go#L80)

在临时目录创建一份非空占位文件 `dummy.exe`，把 `executable` 与 `stdout` 都指向它，设置 `startup` 和 1 字节阈值。配置校验和 `Check` 都通过。打开输出后，原内容进入可清理的归档，原路径只剩空文件。测试没有运行该占位文件。正常启动流程随后才调用 `CreateProcessW`，此时已没有可执行内容。

**评审结论** 将目标程序本身选作输出文件属于误配置，Backrun 无需为此增加路径相同或文件别名检查。

### R05 日志收尾耗时会重置连续重启次数（暂时搁置）

**模拟** · [Job 清空](internal/supervisor/job_windows.go#L77) · [等待管道结束](internal/supervisor/streams_windows.go#L20) · [稳定时间与次数判断](internal/supervisor/supervisor_windows.go#L44) · [约定](README.md#L362)

`runOnce` 发现 Job 中进程数为零后返回，延迟执行的 `std.close()` 会先等待输出转发结束。调用者随后才记录 `ended`，`nextDelay` 先按运行时长清零计数，再判断上限。慢盘、轮转或事件写入拖慢最后一批输出时，短命程序也可能被视为稳定运行。若每次都触发，有限重试会持续下去。

**复查** 用真实测试子进程输出短记录，令重启上限和当前连续次数均为 1，稳定阈值 700 ms。在轮转失败回调模拟 1.1 秒延迟。实测计入约 1.18 秒，计数被清零并允许再试。验证了单轮决策，未运行无限重试。

**评审结论** 问题已在模拟条件下复现。默认稳定运行阈值为 1 分钟，预计实际任务因日志收尾跨过阈值的情况较少。暂不安排修复。若实际任务因日志收尾误将连续重启次数清零或重置退避延迟，再评估修复。对于经常在阈值附近退出的任务，用户可按需调长 `restart-reset-after`。

**备选方案（未定案）** 首次确认 Job 清空时记录结束时间，统一用于稳定时长、快照和延迟起点。仍在日志排空后才允许下一轮启动。把慢收尾与 [TestRetryLimit](internal/supervisor/supervisor_windows_test.go#L320) 组合，验证额度耗尽时写入事件 105。

### R06 停止超时后可能强制终止同名的新实例（暂时搁置）

**静态** · [请求停止](internal/instance/stop_windows.go#L86) · [超时兜底](internal/core/service_windows.go#L235) · [调度器停止](internal/scheduler/store_windows.go#L374)

首次请求按监管器 PID 和创建时间等待。请求超时后只返回布尔值，控制端重新取得管理锁并检查定义及活动状态。若旧实例在此期间退出，登录触发器或任务计划程序又启动了相同定义的新实例，检查仍通过。注册任务上的 `Stop(0)` 会停止该注册下的所有实例。[微软对 IRegisteredTask::Stop 的说明](https://learn.microsoft.com/en-us/windows/win32/api/taskschd/nf-taskschd-iregisteredtask-stop)

**搁置依据** 旧实例须先超时、随后退出，外部触发还要赶在按名兜底前启动同名新实例。正常的 Backrun 启停受同任务锁保护。若出现旧停止请求误停新实例的记录，优先复核两次启动的实例标识和时间。

**备选方案（未定案）** 在发出停止请求前保存调度器实例身份，超时后只对原实例执行停止。原实例已退出时不得按名称终止继任者，`restart` 也应重新判断是否仍适合启动。可用 [InstanceGuid](https://learn.microsoft.com/en-us/windows/win32/api/taskschd/nf-taskschd-irunningtask-get_instanceguid) 和 [IRunningTask::Stop](https://learn.microsoft.com/en-us/windows/win32/api/taskschd/nf-taskschd-irunningtask-stop)。测试应模拟定义相同、实例标识不同的切换，并断言新实例未收到停止请求。

### R08 普通修复会把某些网络离线错误当作路径失效（不处理）

**模拟** · [路径判定](internal/core/repair_windows.go#L44) · [普通修复](internal/core/repair_windows.go#L150) · [GUI 批量筛选](internal/desktop/repair_windows.go#L38) · [约定](README.md#L581)

对 `\\server\share\backrun.exe` 验证了绝对路径检查通过且未被判为特殊设备。用 `os.PathError` 包装 Win32 错误 53 后，`errors.Is(err, os.ErrNotExist)` 返回 `true`。这是 [Go 的 Windows 错误映射](https://go.dev/src/syscall/syscall_windows.go#L201)。若 `Stat` 因共享暂时不可达返回该错误，当前分支会建议 `repair`。执行普通修复时若仍离线，就会把有效的远端绑定改至本地 EXE。未连接网络共享或写入真实注册。

**评审结论** 对用户而言，离线和文件缺失都会使原路径暂时无法执行。保留现有判定，不为错误 53 单独分支。执行修复后，新路径会保留到下一次主动更改，网络恢复不会自动切回原路径。

### R11 自动重试卡在创建进程时，强制停止也可能一直报忙（暂时搁置）

**静态** · [重试临界区](internal/supervisor/job_windows.go#L43) · [创建与发布](internal/supervisor/job_windows.go#L133) · [控制端取锁](internal/core/service_windows.go#L36) · [升级条件](internal/instance/stop_windows.go#L86)

重试持锁执行 `CreateProcessW`、Job 校验、恢复线程和发布快照。若进程创建因路径访问等原因长时间不返回，快照仍处于等待重试阶段。普通停止等锁 15 秒后失败。`stop -f` 等锁 100 ms 后走[仅升级已有停止请求](internal/core/service_windows.go#L213)的路径，而监管器尚未进入 `stopping`，因此也不会发送停止信号。阻塞解除后程序仍可能启动。

**搁置依据** 需要在自动重试持锁创建进程时碰上停止操作。普通停止需等待超过 15 秒才报忙，强制停止单次只等 100 ms，但要持续报忙还需创建长时间卡住。若正常部署中出现重试阶段连续无法停止，再评估。

**备选方案（未定案）** 让控制端在创建期间也能向原实例提交停止意图。利用挂起创建，在恢复线程前用短临界区再次确认许可与停止状态，超时按 R06 的实例身份处理。补与 [TestStopInterruptsRetryMutex](internal/core/service_windows_test.go#L17) 相反的顺序，模拟重试方先持锁并卡住，再发起停止和强制停止。避免将耗时文件操作一起移进这把锁。

### R12 未获启动许可的重试已经轮转了文件（暂时搁置）

**模拟** · [先准备再取锁](internal/supervisor/job_windows.go#L16) · [打开日志](internal/supervisor/streams_windows.go#L77) · [轮转与清理](internal/logfile/archive_windows.go#L103)

让首轮测试进程输出 `round`，使用 `startup`、1 字节阈值，第二轮让 `RetryGuard` 拒绝启动。实测当前文件变空，`round` 进入归档，第二轮没有启动。若启用保留上限，这次轮转还可能淘汰旧归档。实际停止操作若先占住重试锁，也可能在重试准备文件之后才取消该轮。

**搁置依据** 需同时启用重试和轮转、文件已满足轮转条件，且重试在准备文件后才被取消或拒绝。测试主动拒绝许可可稳定复现，日常停止很少同时满足这些条件。若停止后未启动新一轮却多出归档或触发旧日志清理，再评估。

**备选方案（未定案）** 将无副作用的准备与轮转提交分开，用可取消的启动许可协调 R11。扩展 [TestBlockedRetry](internal/supervisor/supervisor_windows_test.go#L362)，断言在许可被拒绝或停止已到达时，当前文件与旧归档都不变。

### R13 轮转失败且回滚改名也失败后，输出可能一直写进归档（暂时搁置）

**静态** · [创建与回滚](internal/logfile/archive_windows.go#L116) · [文件身份比较](internal/logfile/archive_windows.go#L53)

旧文件已改名后，另一进程抢先创建原路径。创建新文件失败，回滚也因目标已存在而失败，但第二个错误被忽略。旧追加句柄继续指向已改名文件。后续若原路径仍指向另一文件，重试会因文件 ID 不符失败，用户打开活动日志时看不到后续输出。

**搁置依据** 在各任务独占各自日志的常规配置下，旧文件成功改名后，新建和回滚同时失败的机会很小。编辑器阻止初次改名不属于此情形。若活动文件停止增长而归档仍在追加，再核对轮转失败记录。

**备选方案（未定案）** 保留第二个错误，明确报告输出去向并进入可恢复状态。未确认文件身份时不覆盖抢占者。测试在改名后、创建前插入同名文件，检查两边字节、诊断和冲突解除后的恢复。

### R14 慢路径会拖住列表刷新，批量修复后的只读复查还会阻止关窗（暂时搁置）

**静态** · [主窗口刷新](internal/desktop/desktop_windows.go#L157) · [逐路径探测](internal/desktop/repair_windows.go#L21) · [批量修复与复查](internal/desktop/check_all_windows.go#L107) · [关闭限制](internal/desktop/check_all_windows.go#L61)

列表发布前逐个探测不同的监管器路径。一个缓慢的共享就会推迟整张列表更新。批量修复完成后，`writing` 还要等重新枚举、`CheckAll` 和路径探测全部结束才清除。若其中一次访问长时间无响应，报告无法关闭，主窗口也因处于模态编辑状态而拒绝关闭。UI 线程本身仍可绘制。

**搁置依据** 按监管程序、任务和日志主要部署在本地评估。主列表要遇到明显延迟，通常需监管程序路径响应很慢。无法关闭报告还需进入批量修复后的复查阶段。若开始常用网络共享、可移动盘，或遇到刷新长时间不返回、复查期间无法关窗，再评估。

**备选方案（未定案）** 先发布任务列表，异步补路径状态并按请求序号丢弃过期结果。批量写入结束时立即标记已变更并解除关闭限制。用阻塞的路径探测替身验证刷新中的其他任务仍可见、只读复查期间可关窗，且晚到的结果不会更新已销毁窗口。

### R15 配置与检查可放过 Windows 无法启动的命令行（暂时搁置）

**实测与 API 核对** · [参数与路径校验](internal/config/config.go#L200) · [XML 导入](internal/config/export.go#L58) · [运行检查](internal/core/check_windows.go#L100) · [构造实际命令](internal/supervisor/job_windows.go#L99)

- 通过 XML 往返一个 33,000 个 ASCII 字符的参数，指向存在的临时占位文件。合成命令行连同终止符共 33,138 个 UTF-16 单元，`Check` 返回 0 错误、0 警告。Windows 限制为 32,767 个单元，包含结尾 NUL。未向真实调度器提交超长任务。[CreateProcessW](https://learn.microsoft.com/en-us/windows/win32/api/processthreadsapi/nf-processthreadsapi-createprocessw)
- [通用文本校验](internal/config/config.go#L67)允许制表符和换行。普通文件路径含换行时，XML 往返和定义校验仍成功，路径探测才报错。普通 Windows 文件名不允许这些字符。[Windows 文件命名规则](https://learn.microsoft.com/en-us/windows/win32/fileio/naming-a-file)

**搁置依据** 经 XML 或 GUI 构造接近 32,767 个 UTF-16 单元的命令行，或把控制字符带入普通文件路径，都属于少见输入。路径异常通常还会被文件探测发现。若接入自动生成的长参数配置，或出现检查通过却因命令长度无法启动的实际任务，再评估。

**备选方案（未定案）** 将实际的命令拼接逻辑用于写入前校验和 `check`，按转义后的 UTF-16 长度计算。路径单独拒绝非法控制字符，保留参数、环境值和描述中的合法换行。旧任务应仍可读取和修正。测试含终止符的 32,767 与 32,768 边界、非 BMP 字符、引号、尾反斜杠和 XML 字符引用。

### R16 名称里的环境变量引用可能改变调度器传给监管器的任务名（暂时搁置）

**静态** · [名称规则](internal/config/config.go#L41) · [动作参数](internal/scheduler/definition_windows.go#L49) · [注册动作](internal/scheduler/store_windows.go#L205) · [监管器查找](internal/core/service_windows.go#L161)

例如 `worker-%USERNAME%` 可通过当前名称校验，`EscapeArg` 处理命令行边界，但会保留百分号。调度器的动作参数支持使用环境变量，若执行时发生展开，监管器收到的名字将与注册名不同，可能查找失败。这里讨论的是调度器传递的任务名，目标应用参数保存在 Data 中。[微软 ExecAction 文档](https://learn.microsoft.com/en-us/windows/win32/taskschd/execaction)

**搁置依据** 触发条件是任务名本身含可展开的变量引用，且调度器实际展开了它。普通启动参数或环境变量使用百分号不涉及此问题。若确有这类命名需求或发生注册名与实际接收名称不一致，再用隔离任务核对。

**备选方案（未定案）** 先在隔离账户核对动作中原始值与实际接收值。若确认展开，优先考虑可逆编码内部任务名，并兼容旧动作。另一选择是只对新名称限制歧义写法。覆盖普通百分号、成对百分号、空格与前导短横线。

### R18 任务自然结束后仍可能记录强制停止（暂时搁置）

**静态** · [停止前复查](internal/scheduler/store_windows.go#L374) · [控制器记录](internal/core/service_windows.go#L263) · [事件 203 和 305](internal/supervisor/events_windows.go#L35)

例如执行 `stop -f` 时首次查询任务还在运行，第二次查询前任务刚好自行结束。`Store.Stop` 跳过 COM 停止调用并返回 `nil`，上层仍记录 305。优雅停止转调度器兜底时也可能留下误导性的 203。事件 303 表示确认停止，可单独保留。

**搁置依据** 需在两次读取之间恰好自然退出，同时走到强制停止或超时兜底分支。此时任务已经结束，偏差主要在事件归因。若同一轮出现自然退出和强制停止两种记录，或要将事件用于精确审计，再评估。

**备选方案（未定案）** 返回是否实际提交停止请求，区分已结束、已提交和失败。测试通过替身在两次查询间切换到 `Ready`，核对停止调用次数及事件 ID。

### R20 发布中途失败时，latest 标签和制品可能不一致（暂时搁置）

**静态** · [发布顺序](.github/workflows/release.yml#L94)

工作流会先校验下载的构建产物和分支头，再移动 `latest` 标签，然后以 `gh release upload --clobber` 替换同名制品。移动标签后若上传失败，标签可能已指向新版，EXE 和校验文件可能缺失或分属两次构建。GitHub CLI 明确说明同名旧资产会在重新上传前删除。[gh release upload](https://cli.github.com/manual/gh_release_upload)

**搁置依据** 每次更新都可能短暂出现标签先于制品变化的窗口。本项搁置的是发布中断造成的持续错配，需要在标签移动后、制品替换完成前发生故障。构建或测试阶段失败不会触发。若实际发布中断后制品缺失、校验不符，或自动更新程序开始依赖这套文件，再评估。

**备选方案（未定案）** 用模拟的 `gh` 命令分别在替换 EXE、校验文件及更新标签时注入失败。先暂存并验证新制品，保留上一套可恢复文件，再切换公开名称与标签，失败时恢复并告警。最终从发布侧重新核对提交、EXE 和校验文件。并发队列和分支头检查仍应保留。本轮未触发任何发布。

### R21 结构化数据与事件 ID 冲突时可能翻译成另一种故障（暂时搁置）

**模拟** · [本地化入口](internal/eventlog/message_windows.go#L121) · [错误分派](internal/eventlog/message_windows.go#L278) · [原文回退](internal/eventlog/read_windows.go#L139)

给事件 104 提供第一段 `[demo] Opening stdout failed`，第二段使用合法格式的 `program-failed`、`CLI add`、退出码 1 和任务名 `demo`。读取结果保留 ID 104，却显示为 CLI 注册失败。`(id == GUIFailed) == (a.Label == "GUI")` 对任务 ID 和 CLI 标签同时为假，使这一组合通过。正常写入路径未观察到产生该组合。

**搁置依据** 需出现格式有效但消息类型与 ID 矛盾的结构化数据。现有正常写入流程未发现产生这类记录的路径。若真实事件出现类型错配，或引入其他事件写入端，再评估。

**备选方案（未定案）** 将程序失败分支明确限定在 501 和 502。扩展 [TestFallbackToOriginalInsertion](internal/eventlog/message_windows_test.go#L142)，让结构合法但 ID 与消息类型冲突的记录回退至第一段。
