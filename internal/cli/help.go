package cli

import (
	"fmt"
	"strings"
)

// Each option declares both spellings once, shared by parsing and help.
type option struct {
	short, long, metavar, description string
}

func (o option) matches(arg string) bool {
	return arg == o.short || arg == o.long
}

func (o option) withDescription(text string) option {
	o.description = text
	return o
}

var (
	helpOption      = option{"-h", "--help", "", "显示帮助并退出"}
	versionOption   = option{"-v", "--version", "", "显示版本和构建信息并退出"}
	jsonOption      = option{"-j", "--json", "", "以 JSON 数组输出任务"}
	autostartOption = option{"-a", "--autostart", "", "当前用户登录时启动，默认关闭"}
	forceStopOption = option{"-f", "--force", "", "本次直接终止进程树，不更改已保存的停止方式"}
)

const (
	namedJSONUsage = "<name> [-j | --json]"
	jsonPlacement  = "\n-j 或 --json 可放在任务名前后。任务名以 - 开头时，请按“选项 -- 任务名”的顺序填写。"
	stopUsage      = "<name> [-f | --force]"
	stopDetail     = `按当前实例启动时的停止设置结束整个进程树，同时取消自动重启。
默认使用 auto，先尝试 Ctrl+C，再尝试 WM_CLOSE。两阶段平分总超时（默认 10s），只有一种方式可用时分配全部时间。
无可用方式或超时后强制终止。force 不等待优雅退出。
-f 或 --force 可放在任务名前后。任务名以 - 开头时，请按“选项 -- 任务名”的顺序填写。`
)

const settings = `配置项
  executable           目标程序路径，必填，不能重置
  arguments            目标程序启动参数，默认无参数
  description          任务说明，默认空
  autostart            true / false，默认 false
  autostart-delay      登录自启延迟，非负整秒时长，如 30s 或 1m30s，默认 0s
  working-directory    默认使用目标程序所在目录
  stdin                输入文件，默认 NUL
  stdout、stderr       分别追加到指定文件，默认各自写入 NUL
  restart              never（默认）、on-failure、always
  restart-delay        初始延迟，正时长，例如 500ms 或 5s，默认 5s
  restart-max-delay    设置后延迟逐次翻倍至此上限，不能小于初始延迟，默认留空使用固定延迟
  restart-limit        连续自动重启次数上限，不含首次启动，默认 0 表示不限
  restart-reset-after  进程树稳定运行指定时长后重置连续次数和延迟，默认 1m
  stop-method          auto（默认）、ctrl-c、wm-close、force
  stop-timeout         优雅停止总超时，正时长，默认 10s，force 时保留但不使用`

type commandHelp struct {
	name, usage, summary, detail, example string
	options                               []option
	internal                              bool
}

func (c *commandHelp) flags() []option {
	return append([]option{helpOption}, c.options...)
}

func (c *commandHelp) findOption(name string) (option, error) {
	if helpOption.matches(name) {
		return helpOption, nil
	}
	for _, opt := range c.options {
		if opt.matches(name) {
			return opt, nil
		}
	}
	return option{}, fmt.Errorf("%s 不支持选项 %q", c.name, name)
}

var commands = []commandHelp{
	{
		name: "add", usage: "<name> <path> [options] [-- <parameters...>]", summary: "注册后台任务",
		detail: `任务名在前，程序路径在后。选项可放在两者之前、之间或之后。
环境选项可以重复，但变量名不能重复（忽略大小写）。其他配置项只能指定一次。
选项值可用空格或等号分隔，如 --restart=always。相对路径按调用目录解析。
单独设置登录自启延迟不会开启自启。手动启动、手动重启和自动重试均不等待此延迟。
连续重启次数用尽且仍需重启时，监管器记录错误并停止。always 下正常退出也计入重启。
任务名以 - 开头时，在名称前加 --。程序路径和选项之后的 -- 用于分隔目标参数。
启动参数和环境变量规则以明文保存，请勿放入凭据。注册后不会立即启动程序。`,
		options: []option{
			{"-d", "--description", "<text>", "任务说明，默认空"},
			autostartOption,
			{"-D", "--autostart-delay", "<duration>", "登录自启延迟，非负整秒时长，例如 30s 或 1m30s，默认 0s"},
			{"-w", "--working-directory", "<dir>", "工作目录，默认使用目标程序所在目录"},
			{"-i", "--stdin", "<file>", "输入文件，默认 NUL"},
			{"-o", "--stdout", "<file>", "追加标准输出，默认 NUL"},
			{"-e", "--stderr", "<file>", "追加标准错误，默认 NUL"},
			{"-r", "--restart", "<policy>", "never（默认）、on-failure、always"},
			{"-t", "--restart-delay", "<duration>", "初始延迟，例如 500ms 或 5s，默认 5s"},
			{"-m", "--restart-max-delay", "<duration>", "延迟逐次翻倍至此上限，不能小于初始延迟，默认固定延迟"},
			{"-n", "--restart-limit", "<count>", "连续自动重启次数上限，不含首次启动，默认 0 表示不限"},
			{"-s", "--restart-reset-after", "<duration>", "进程树稳定运行多久后重置连续次数和延迟，默认 1m"},
			{"-S", "--stop-method", "<method>", "auto（默认）、ctrl-c、wm-close、force"},
			{"-T", "--stop-timeout", "<duration>", "优雅停止总超时，正时长，默认 10s"},
			{"-E", "--env", "NAME=VALUE", "设置字面值，NAME= 表示空值"},
			{"-X", "--env-expand", "NAME=VALUE", "对继承环境中的 %变量名% 展开一次"},
			{"-U", "--unset-env", "NAME", "对目标程序屏蔽指定变量"},
		},
		example: `add 本地服务 D:\Tools\worker.exe -a -D 30s -r on-failure -E MODE=prod -- --config "D:\Config A\app.toml"
  backrun add 同步任务 D:\Tools\sync.exe -r always -t 5s -m 1m -n 5 -s 2m -S ctrl-c -T 30s`,
	},
	{
		name: "list", usage: "[-j | --json]", summary: "列出当前用户的 Backrun 任务",
		detail:  "默认显示名称、调度器状态和登录自启设置。JSON 模式下警告仍写入 stderr。",
		example: "list -j", options: []option{jsonOption},
	},
	{
		name: "info", usage: namedJSONUsage, summary: "查看任务的完整配置和运行信息",
		detail: `显示已保存的配置（含默认值）、调度器状态、当前实例详情、上次运行结果和注册路径。
文本和 JSON 均完整显示启动参数及任务环境变量的操作、名称和原值，分享前请检查敏感信息。
expand 保留未展开的模板。unset 没有值，JSON 中的 value 为 null。
登录自启关闭时仍显示保留的延迟。JSON 中 autostartDelay 为时长字符串，默认 "0s"。
重启和停止策略显示已保存的配置。当前实例单独显示停止策略、连续重启次数及等待中的实际延迟。
配置状态列出待重启的配置项名称。运行中的监管器与当前程序版本不同会单独提示。
无法读取实例详情时显示未知。` + jsonPlacement,
		example: "info 本地服务\n  backrun info 本地服务 -j",
		options: []option{jsonOption.withDescription("输出单个 JSON 对象，启动参数为字符串数组")},
	},
	{
		name: "status", usage: namedJSONUsage, summary: "查看任务状态、当前实例和上次运行结果",
		detail: `显示调度器状态、登录自启及延迟、上次运行时间和结果。JSON 中 autostartDelay 默认为 "0s"。
Running 包括首进程运行、后继进程运行、等待自动重启和正在停止（stopping）。
实例详情包括当前阶段、监管器版本、进程 ID、运行时长、停止策略和累计自动重启次数。
0.13 起的监管器还显示连续重启次数和上限，等待时显示本次延迟和下次重启时间。
配置状态列出待重启的配置项名称，不显示启动参数、环境变量名或值。
运行中的监管器与当前程序版本不同会单独提示。无法比较时配置状态显示未知。` + jsonPlacement,
		example: "status 本地服务\n  backrun status 本地服务 -j\n  backrun status --json -- -worker",
		options: []option{jsonOption.withDescription("输出单个 JSON 对象，实例详情位于 runtime 字段")},
	},
	{
		name: "events", usage: "[<name>] [options]", summary: "查看 Backrun 事件记录",
		detail: `从 Windows 应用程序日志读取 Backrun 事件，默认同时显示程序和任务事件。
指定任务名时只显示该任务的事件，忽略大小写，也可查询已删除任务的记录。
先筛选并取最近的指定条数，再按从旧到新的顺序显示。JSON 使用相同顺序。
打开目标程序的输出文件请使用 backrun log <name>。` + jsonPlacement,
		options: []option{
			{"-s", "--system", "", "只显示 Backrun 程序事件，不能与任务名同时使用"},
			{"-n", "--limit", "<count>", "只显示最近的指定条数，省略或设为 0 时显示全部"},
			{"-r", "--reverse", "", "从新到旧显示"},
			jsonOption.withDescription("以 JSON 数组输出事件记录"),
		},
		example: "events\n  backrun events 本地服务 -n 10\n  backrun events -s -r\n  backrun events --limit 50 --json",
	},
	{
		name: "log", usage: "<name> [options]", summary: "用编辑器打开目标程序的输出文件",
		detail: `默认打开标准输出文件，未配置时改用标准错误文件。-o 和 -e 只能选一个。
使用任务已保存的路径。指定的输出流未配置或文件不存在时返回错误，不创建文件。
优先使用当前终端的 EDITOR，其次使用系统目录中的 edit.exe，最后使用默认图形文本编辑器。
选项可放在任务名前后。任务名以 - 开头时，请按“选项 -- 任务名”的顺序填写。
0.14 起，查看 Backrun 事件记录请使用 backrun events。`,
		options: []option{
			{"-o", "--stdout", "", "只打开标准输出文件"},
			{"-e", "--stderr", "", "只打开标准错误文件"},
			{"-g", "--gui", "", "跳过 EDITOR 和 edit.exe，使用默认图形文本编辑器"},
		},
		example: "log 本地服务\n  backrun log 本地服务 -e -g\n  backrun log --stdout -- -worker",
	},
	{
		name: "start", usage: "<name>", summary: "请求调度器启动任务",
		detail:  "手动启动不等待登录自启延迟。已有实例时不会重复启动。请求成功后，可用 backrun status <name> 查看调度器状态。",
		example: "start 本地服务",
	},
	{
		name: "stop", usage: stopUsage, summary: "停止监管器和受管进程",
		detail:  stopDetail + "\n任务定义和下次登录自启设置会保留。正在等待优雅停止时，可用 -f 立即强制停止。",
		options: []option{forceStopOption},
		example: "stop 本地服务\n  backrun stop 本地服务 -f",
	},
	{
		name: "restart", usage: stopUsage, summary: "停止旧实例并按最新配置启动",
		detail:  stopDetail + "\n确认旧实例退出后再启动。任务已停止时直接请求启动。手动重启不等待登录自启延迟。新实例的重启次数和重试延迟重新计算。",
		options: []option{forceStopOption},
		example: "restart 本地服务\n  backrun restart --force 本地服务",
	},
	{
		name: "get", usage: "<name> [<key> [<variable>]]", summary: "列出非默认配置或读取单项值",
		detail: `省略 key 时逐行列出非默认配置，省略程序路径和启动参数，全部为默认值时无输出。
指定普通配置项时输出已保存的值或默认值。运行中的监管器可能仍使用旧配置。
get <name> executable 输出目标程序的绝对路径。
get <name> arguments 按 Windows 命令行规则输出参数，无参数时输出空行。
get <name> autostart-delay 返回登录自启延迟，含关闭自启后保留的值。
get <name> restart-max-delay 未设置时输出空行，表示固定延迟。
get <name> env 仅列出变量名和操作（set、expand、unset）。
get <name> env NAME 显示未展开的原值。已屏蔽或未配置时返回错误。

` + settings,
		example: "get 本地服务\n  backrun get 本地服务 arguments\n  backrun get 本地服务 env MODE",
	},
	{
		name: "set", usage: "<name> <key> <value>", summary: "设置一个配置项",
		detail: `相对路径按调用目录解析。进程、环境、重启和停止配置在下次启动监管器时生效。
set <name> executable <path> 更换目标程序，保留参数和显式指定的工作目录。
set <name> arguments -- [<parameters...>] 整组替换启动参数，-- 后无参数时清空。
设置 autostart-delay 不会开启自启，关闭 autostart 也会保留延迟。两项均在下次登录时生效。
连续重启次数用尽且仍需重启时，监管器记录错误并停止。always 下正常退出也计入重启。
启动参数和环境变量以明文保存，请勿放入凭据。一次可更新一个变量，名称忽略大小写。
  env NAME=VALUE         设置字面值，NAME= 表示空值
  env-expand NAME=VALUE  从原始继承环境展开一次 %变量名%，未定义的引用保留原文
  unset-env NAME         让目标程序看不到该变量

` + settings,
		example: `set 本地服务 executable D:\Tools\worker.exe
  backrun set 本地服务 arguments -- --config "D:\Config A\app.toml"
  backrun set 本地服务 autostart-delay 30s
  backrun set 本地服务 restart on-failure
  backrun set 本地服务 restart-max-delay 1m
  backrun set 本地服务 restart-limit 5
  backrun set 本地服务 stop-method ctrl-c
  backrun set 本地服务 stop-timeout 30s
  backrun set 本地服务 env MODE=prod
  backrun set 本地服务 env-expand 'PATH=D:\Tools\bin;%PATH%'
  backrun set 本地服务 unset-env HTTP_PROXY`,
	},
	{
		name: "reset", usage: "<name> <key> [<variable>]", summary: "重置配置项或环境变量规则",
		detail: `重置标准流只解除重定向，保留用户文件。需要立即应用时请执行 restart。
reset <name> arguments 清空全部启动参数。
reset <name> autostart 关闭登录自启并保留延迟。reset <name> autostart-delay 仅将延迟清零。
reset <name> restart-max-delay 恢复固定延迟。reset <name> restart-limit 取消重启次数限制。
reset <name> env NAME 撤销指定变量的规则，恢复继承。
reset <name> env 撤销此任务的全部环境变量规则。

` + settings,
		example: "reset 本地服务 arguments\n  backrun reset 本地服务 stderr\n  backrun reset 本地服务 env HTTP_PROXY",
	},
	{
		name: "copy", usage: "<name> <new-name> [-a | --autostart]", summary: "复制任务的已保存配置",
		detail: `可复制正在运行的任务，不影响原实例。副本使用当前 Backrun 注册，不会立即启动。
副本默认关闭登录自启并保留延迟。工作目录和标准流沿用原路径，启动前请确认是否需要改用其他文件。
选项可放在两个名称之前、之间或之后。名称以 - 开头时，请在两个名称前加 --。
新任务名不能与已有任务重名，名称比较忽略大小写。`,
		options: []option{autostartOption.withDescription("为副本开启登录自启")},
		example: "copy 本地服务 测试服务\n  backrun copy 本地服务 备用服务 -a\n  backrun copy -- -worker -test",
	},
	{
		name: "rename", usage: "<name> <new-name>", summary: "重命名已停止的任务",
		detail: `保留原监管程序路径、任务配置、登录自启及延迟。运行中的任务请先执行 backrun stop <name>。
新任务名不能与已有任务重名，也不能只更改大小写。名称以 - 开头时，请在两个名称前加 --。
重命名前的事件仍可用 backrun events <name> 按原名称查询。`,
		example: "rename 本地服务 同步服务\n  backrun rename -- -worker -sync",
	},
	{
		name: "export", usage: "<name> <file|-> [options]", summary: "导出单个任务的 Backrun XML",
		detail: `将已保存的配置写入 UTF-8 文件。使用 - 时只向标准输出写入 XML。
导出包含完整启动参数和环境变量明文，请妥善保管。不会导出账户或运行历史。
非零登录自启延迟会随配置导出，即使自启已关闭。
任务名或文件名以 - 开头时，将选项放在前面，用 -- 结束选项解析。`,
		options: []option{
			{"-f", "--force", "", "允许覆盖已有的导出文件"},
		},
		example: `export 本地服务 .\demo.xml
  backrun export 本地服务 - | backrun import - --name 副本`,
	},
	{
		name: "import", usage: "<file|-> [options]", summary: "从 Backrun XML 注册单个任务",
		detail: `读取 UTF-8 文件或标准输入（-），上限 16 MiB。默认按 XML 中的名称新建，重名时报错。
程序、工作目录和标准流的相对路径以 XML 所在目录为准，标准输入使用当前目录。
预览时附带运行条件检查，跳过 UNC 路径。文件缺失不影响配置导入。
只接受 BackrunTask 格式。导入会恢复登录自启及延迟，不会立即启动程序。
替换时保留原监管程序路径，省略的配置恢复默认。请只导入可信的配置。`,
		options: []option{
			{"-n", "--name", "<name>", "指定目标任务名，覆盖文件中的名称"},
			{"-r", "--replace", "", "完整替换已存在且已停止的 Backrun 任务配置"},
			{"-d", "--dry-run", "", "检查配置和任务冲突，预览结果，不写入任务"},
		},
		example: `import .\demo.xml --dry-run
  backrun import .\demo.xml
  backrun import .\demo.xml -n 副本
  backrun import .\demo.xml --replace`,
	},
	{
		name: "remove", usage: "<name>", summary: "删除已停止任务的定义",
		detail:  "运行中的任务请先执行 backrun stop <name>。目标程序、工作目录和用户文件会保留。",
		example: "remove 本地服务",
	},
	{
		name: "check", usage: "(<name> | -a | --all) [-j | --json]", summary: "检查单个或全部任务的运行条件",
		detail: `检查已保存的定义、监管程序、目标程序、工作目录和标准流。不会启动任务或创建文件。
尚未创建的输出文件只检查父目录。检测到其他监管程序副本时给出警告。
--all 还会提示待重启的配置项名称和监管器版本差异。每个任务按最高级别计入汇总。
只有警告或提示时返回 0。发现错误时返回 1，检查报告仍写入标准输出。
-j 或 --json 可放在任务名或 --all 前后。任务名以 - 开头时，请按“选项 -- 任务名”的顺序填写。`,
		options: []option{
			{"-a", "--all", "", "检查全部可管理任务，不能与任务名同时使用"},
			jsonOption.withDescription("以 JSON 对象输出检查结果及统计"),
		},
		example: "check 本地服务\n  backrun check 本地服务 -j\n  backrun check --all\n  backrun check -j -a",
	},
	{
		name: "repair", usage: "[<name>] [options]", summary: "修复监管程序路径或重新绑定单个任务",
		detail: `移动或改名后从新位置执行。省略名称时检查全部可管理任务。
默认仅修复失效路径，保留仍可访问的其他副本。选项可以放在任务名之前或之后。
--rebind 仅用于单个已停止的任务。不会停止、启动任务或更改应用配置。`,
		options: []option{
			{"-d", "--dry-run", "", "预览注册路径、当前 EXE 和计划操作，不写入任务"},
			{"-b", "--rebind", "", "将指定任务的监管程序切换为当前 EXE"},
		},
		example: "repair --dry-run\n  backrun repair 本地服务\n  backrun repair 本地服务 -b -d\n  backrun repair 本地服务 --rebind",
	},
	{
		name: "version", summary: "查看 Backrun 版本和构建信息",
		detail:  "显示当前 EXE 的版本、Git 提交、构建平台和 Go 版本。也可用 -v 或 --version。",
		example: "version",
	},
	{
		name: "help", usage: "[<subcmd>]", summary: "查看全局帮助或子命令用法",
		detail:  "不指定子命令时显示全局帮助。backrun help add 与 backrun add -h、backrun add --help 等价。",
		example: "help add",
	},
	{
		name: "run", usage: "<name>", summary: "运行监管器（内部命令）", internal: true,
		detail: "仅供 Windows 任务计划程序调用。手动启动任务请使用 backrun start <name>。",
	},
}

func findCommand(name string) *commandHelp {
	for i := range commands {
		if commands[i].name == name {
			return &commands[i]
		}
	}
	return nil
}

func writeOptions(b *strings.Builder, flags []option) {
	width := 0
	for _, o := range flags {
		width = max(width, len(o.short)+2+len(o.long)+1+len(o.metavar))
	}
	for _, o := range flags {
		label := strings.TrimSpace(o.short + ", " + o.long + " " + o.metavar)
		fmt.Fprintf(b, "  %-*s  %s\n", width, label, o.description)
	}
}

// HelpFor also supplies the appropriate usage text on argument errors.
func HelpFor(command string) string {
	var b strings.Builder
	c := findCommand(command)
	if c == nil {
		b.WriteString("Backrun · 当前用户的 Windows 后台应用管理器\n\n用法\n  backrun                 打开任务管理窗口\n  backrun <命令> [选项] [参数...]\n\n命令\n")
		for _, cmd := range commands {
			if !cmd.internal {
				fmt.Fprintf(&b, "  %-48s %s\n", strings.TrimSpace(cmd.name+" "+cmd.usage), cmd.summary)
			}
		}
		b.WriteString("\n选项\n")
		writeOptions(&b, []option{helpOption, versionOption})
		b.WriteString("\n运行 backrun help <命令> 或 backrun <命令> -h 查看详细用法。\n")
		return b.String()
	}
	fmt.Fprintf(&b, "%s\n\n用法\n  backrun %s\n\n%s\n\n选项\n", c.summary, strings.TrimSpace(c.name+" "+c.usage), c.detail)
	writeOptions(&b, c.flags())
	if c.example != "" {
		fmt.Fprintf(&b, "\n示例\n  backrun %s\n", c.example)
	}
	return b.String()
}
