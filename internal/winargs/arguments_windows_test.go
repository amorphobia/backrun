package winargs

import (
	"slices"
	"testing"
)

func TestArgumentRoundTrip(t *testing.T) {
	for _, args := range [][]string{
		nil, {""}, {"", " "}, {"\t", " a b ", "c\\"},
		{"a\"b", "", "a b", "c d\\", `D:\目录\`, "a\tb", "路径", "--help", "--"},
		{"\"\"", "\\\"", "\\\\\"", "abc\" def\\", "\"带空格\""},
	} {
		got, err := Parse(Format(args))
		if err != nil || !slices.Equal(got, args) {
			t.Errorf("round trip %q: got %q, %v", args, got, err)
		}
	}
}

func TestArgumentInput(t *testing.T) {
	line := "   --profile\t\"Work Files\"   --flag=\"a b\"   \"\"  "
	got, err := Parse(line)
	if err != nil || !slices.Equal(got, []string{"--profile", "Work Files", "--flag=a b", ""}) {
		t.Fatalf("Parse: %q, %v", got, err)
	}
	for _, bad := range []string{"\"open", "a \"b\\\"", "a\r\nb", "x\x00y"} {
		if _, err := Parse(bad); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}
