package desktop

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestArgumentImport(t *testing.T) {
	const raw = "--name \"A B\"\r\n--verbose\n\t \r"
	for mode, want := range map[int][]string{
		importCommand: {"--name", "A B", "--verbose"},
		importLines:   {"--name \"A B\"", "--verbose", "\t ", ""},
		importSingle:  {raw},
	} {
		p := argumentImport{text: raw, mode: mode}
		if got, err := p.preview(); err != nil || !slices.Equal(got, want) {
			t.Errorf("mode %d: got %q, %v", mode, got, err)
		}
	}
	if visibleArgument("  x \t\r\n ") != "␠␠x ⇥␍␊␠" || visibleArgument("") == visibleArgument("  ") {
		t.Error("whitespace hidden in argument preview")
	}
}

func TestArgumentEditor(t *testing.T) {
	original := []string{"a b", ""}
	e := newArgumentEditor(original)
	w := ui.NewTester(e.view, 540, 600)
	click := func(label string) {
		t.Helper()
		if err := w.Click(label); err != nil {
			t.Fatal(err, w.Texts())
		}
	}
	check := func(args ...string) {
		t.Helper()
		if got, err := e.values(); err != nil || !slices.Equal(got, args) {
			t.Fatalf("wanted %q, got %q, %v", args, got, err)
		}
	}
	click("逐项编辑")
	check("a b", "")
	if e.dirty() {
		t.Error("switching modes changed values")
	}
	click("下移")
	check("", "a b")
	click("删除")
	check("a b")
	click("添加参数")
	check("a b", "")
	click("单行输入")
	click("启动参数命令行")
	const raw = "--name \"Work Files\"\r\n--verbose"
	w.SetClipboard(raw)
	w.Command("paste")
	if _, err := e.values(); err == nil || !e.dirty() || !w.HasText("3 个参数") {
		t.Fatalf("pending import not previewed: %v", w.Texts())
	}
	click("取消导入")
	check("a b", "")
	click("启动参数命令行")
	w.Command("selectAll")
	w.Type("--port 8080")
	check("--port", "8080")
	if !w.HasText("2  8080") {
		t.Errorf("preview is stale: %v", w.Texts())
	}
	click("多行导入…")
	click("要导入的内容")
	w.Command("paste")
	click("整体作为一项")
	click("替换全部")
	check(raw)
	if !e.dirty() || !slices.Equal(original, []string{"a b", ""}) {
		t.Error("modified original or lost changes")
	}
	click("第 1 个参数")
	w.Command("selectAll")
	w.SetClipboard("甲\r\n乙")
	w.Command("paste")
	w.Type("尾")
	check("甲\r\n乙尾")
}
