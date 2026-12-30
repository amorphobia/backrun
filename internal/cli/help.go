package cli

import (
	"fmt"
	"strings"

	"github.com/amorphobia/backrun/internal/i18n"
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
	helpOption      = option{short: "-h", long: "--help"}
	versionOption   = option{short: "-v", long: "--version"}
	jsonOption      = option{short: "-j", long: "--json"}
	autostartOption = option{short: "-a", long: "--autostart"}
)

const (
	namedJSONUsage = "<name> [-j | --json]"
	stopUsage      = "<name> [-f | --force]"
)

type commandHelp struct {
	name, usage, summary, detail, example string
	options                               []option
	internal                              bool
}

func (c *commandHelp) flags() []option {
	return append([]option{helpOption.withDescription(i18n.Text().CLIOptionHelp)}, c.options...)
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
	return option{}, fmt.Errorf(i18n.Text().CLIUnsupportedOption, c.name, name)
}

// Descriptions are resolved after the entry point selects a language.
// Parsing and rendering use the same language-independent option names.
func commands() []commandHelp {
	m := i18n.Text()
	forceStopOption := option{"-f", "--force", "", m.CLIOptionForceStop}
	settings := m.CLISettings + "\n\n" + m.CLILogPolicyDetail
	return []commandHelp{
		{
			name: "add", usage: "<name> <path> [options] [-- <parameters...>]", summary: m.CLIAddSummary,
			detail: m.CLIAddDetail + "\n\n" + m.CLILogPolicyDetail,
			options: []option{
				{"-d", "--description", "<text>", m.CLIOptionDescription},
				autostartOption.withDescription(m.CLIOptionAutostart),
				{"-D", "--autostart-delay", "<duration>", m.CLIOptionAutostartDelay},
				{"-w", "--working-directory", "<dir>", m.CLIOptionWorkingDirectory},
				{"-i", "--stdin", "<file>", m.CLIOptionStdin},
				{"-o", "--stdout", "<file>", m.CLIOptionStdout},
				{"-e", "--stderr", "<file>", m.CLIOptionStderr},
				{"-p", "--log-timestamp", "<stream>", m.CLIOptionLogTimestamp},
				{"-R", "--log-rotate", "<mode>", m.CLIOptionLogRotate},
				{"-b", "--log-rotate-size", "<size>", m.CLIOptionLogRotateSize},
				{"-I", "--log-rotate-interval", "<interval>", m.CLIOptionLogRotateInterval},
				{"-k", "--log-rotate-keep", "<count>", m.CLIOptionLogRotateKeep},
				{"-r", "--restart", "<policy>", m.CLIOptionRestart},
				{"-t", "--restart-delay", "<duration>", m.CLIOptionRestartDelay},
				{"-m", "--restart-max-delay", "<duration>", m.CLIOptionMaxDelay},
				{"-n", "--restart-limit", "<count>", m.CLIOptionRestartLimit},
				{"-s", "--restart-reset-after", "<duration>", m.CLIOptionResetAfter},
				{"-S", "--stop-method", "<method>", m.CLIOptionStopMethod},
				{"-T", "--stop-timeout", "<duration>", m.CLIOptionStopTimeout},
				{"-E", "--env", "NAME=VALUE", m.CLIOptionEnv},
				{"-X", "--env-expand", "NAME=VALUE", m.CLIOptionEnvExpand},
				{"-U", "--unset-env", "NAME", m.CLIOptionUnsetEnv},
			},
			example: m.CLIAddExample,
		},
		{
			name: "list", usage: "[-j | --json]", summary: m.CLIListSummary,
			detail:  m.CLIListDetail,
			example: "list -j", options: []option{jsonOption.withDescription(m.CLIOptionListJSON)},
		},
		{
			name: "info", usage: namedJSONUsage, summary: m.CLIInfoSummary,
			detail:  m.CLIInfoDetail + m.CLIJSONPlacement,
			example: m.CLIInfoExample,
			options: []option{jsonOption.withDescription(m.CLIOptionInfoJSON)},
		},
		{
			name: "status", usage: namedJSONUsage, summary: m.CLIStatusSummary,
			detail:  m.CLIStatusDetail + m.CLIJSONPlacement,
			example: m.CLIStatusExample,
			options: []option{jsonOption.withDescription(m.CLIOptionStatusJSON)},
		},
		{
			name: "events", usage: "[<name>] [options]", summary: m.CLIEventsSummary,
			detail: m.CLIEventsDetail + m.CLIJSONPlacement,
			options: []option{
				{"-s", "--system", "", m.CLIOptionSystem},
				{"-n", "--limit", "<count>", m.CLIOptionLimit},
				{"-r", "--reverse", "", m.CLIOptionReverse},
				jsonOption.withDescription(m.CLIOptionEventsJSON),
			},
			example: m.CLIEventsExample,
		},
		{
			name: "log", usage: "<name> [options]", summary: m.CLILogSummary,
			detail: m.CLILogDetail,
			options: []option{
				{"-o", "--stdout", "", m.CLIOptionLogStdout},
				{"-e", "--stderr", "", m.CLIOptionLogStderr},
				{"-g", "--gui", "", m.CLIOptionLogGUI},
			},
			example: m.CLILogExample,
		},
		{
			name: "start", usage: "<name>", summary: m.CLIStartSummary,
			detail:  m.CLIStartDetail,
			example: m.CLIStartExample,
		},
		{
			name: "stop", usage: stopUsage, summary: m.CLIStopSummary,
			detail:  m.CLIStopBody + m.CLIStopDetail,
			options: []option{forceStopOption},
			example: m.CLIStopExample,
		},
		{
			name: "restart", usage: stopUsage, summary: m.CLIRestartSummary,
			detail:  m.CLIStopBody + m.CLIRestartDetail,
			options: []option{forceStopOption},
			example: m.CLIRestartExample,
		},
		{
			name: "get", usage: "<name> [<key> [<variable>]]", summary: m.CLIGetSummary,
			detail:  m.CLIGetDetail + settings,
			example: m.CLIGetExample,
		},
		{
			name: "set", usage: "<name> <key> <value>", summary: m.CLISetSummary,
			detail:  m.CLISetDetail + settings,
			example: m.CLISetExample,
		},
		{
			name: "reset", usage: "<name> <key> [<variable>]", summary: m.CLIResetSummary,
			detail:  m.CLIResetDetail + settings,
			example: m.CLIResetExample,
		},
		{
			name: "copy", usage: "<name> <new-name> [-a | --autostart]", summary: m.CLICopySummary,
			detail:  m.CLICopyDetail,
			options: []option{autostartOption.withDescription(m.CLIOptionCopyAutostart)},
			example: m.CLICopyExample,
		},
		{
			name: "rename", usage: "<name> <new-name>", summary: m.CLIRenameSummary,
			detail:  m.CLIRenameDetail,
			example: m.CLIRenameExample,
		},
		{
			name: "export", usage: "<name> <file|-> [options]", summary: m.CLIExportSummary,
			detail: m.CLIExportDetail,
			options: []option{
				{"-f", "--force", "", m.CLIOptionExportForce},
			},
			example: m.CLIExportExample,
		},
		{
			name: "import", usage: "<file|-> [options]", summary: m.CLIImportSummary,
			detail: m.CLIImportDetail,
			options: []option{
				{"-n", "--name", "<name>", m.CLIOptionImportName},
				{"-r", "--replace", "", m.CLIOptionImportReplace},
				{"-d", "--dry-run", "", m.CLIOptionImportPreview},
			},
			example: m.CLIImportExample,
		},
		{
			name: "remove", usage: "<name>", summary: m.CLIRemoveSummary,
			detail:  m.CLIRemoveDetail,
			example: m.CLIRemoveExample,
		},
		{
			name: "check", usage: "(<name> | -a | --all) [-j | --json]", summary: m.CLICheckSummary,
			detail: m.CLICheckDetail,
			options: []option{
				{"-a", "--all", "", m.CLIOptionAll},
				jsonOption.withDescription(m.CLIOptionCheckJSON),
			},
			example: m.CLICheckExample,
		},
		{
			name: "repair", usage: "[<name>] [options]", summary: m.CLIRepairSummary,
			detail: m.CLIRepairDetail,
			options: []option{
				{"-d", "--dry-run", "", m.CLIOptionRepairPreview},
				{"-b", "--rebind", "", m.CLIOptionRebind},
			},
			example: m.CLIRepairExample,
		},
		{
			name: "version", summary: m.CLIVersionSummary,
			detail:  m.CLIVersionDetail,
			example: "version",
		},
		{
			name: "help", usage: "[<subcmd>]", summary: m.CLIHelpSummary,
			detail:  m.CLIHelpDetail,
			example: "help add",
		},
		{
			name: "run", usage: "<name>", summary: m.CLIRunSummary, internal: true,
			detail: m.CLIRunDetail,
		},
	}
}

func findCommand(name string) *commandHelp {
	list := commands()
	for i := range list {
		if list[i].name == name {
			return &list[i]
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
		b.WriteString(i18n.Text().CLIHelpIntro)
		for _, cmd := range commands() {
			if !cmd.internal {
				fmt.Fprintf(&b, "  %-48s %s\n", strings.TrimSpace(cmd.name+" "+cmd.usage), cmd.summary)
			}
		}
		b.WriteString(i18n.Text().CLIHelpOptions)
		writeOptions(&b, []option{
			helpOption.withDescription(i18n.Text().CLIOptionHelp),
			versionOption.withDescription(i18n.Text().CLIOptionVersion),
			{"-L", "--lang", "<language>", i18n.Text().CLIOptionLanguage},
		})
		b.WriteString(i18n.Text().CLIHelpFooter)
		return b.String()
	}
	fmt.Fprintf(&b, i18n.Text().CLICommandHelp, c.summary, strings.TrimSpace(c.name+" "+c.usage), c.detail)
	writeOptions(&b, c.flags())
	if c.example != "" {
		fmt.Fprintf(&b, i18n.Text().CLIHelpExample, c.example)
	}
	return b.String()
}
