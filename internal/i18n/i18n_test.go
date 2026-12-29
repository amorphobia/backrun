package i18n

import (
	"reflect"
	"testing"
)

func TestMatch(t *testing.T) {
	for _, tc := range []struct {
		names []string
		want  string
	}{
		{nil, ""},
		{[]string{"fr-FR", "ja-JP"}, ""},
		{[]string{"en"}, "en-US"},
		{[]string{"EN-us"}, "en-US"},
		{[]string{"en-GB", "zh-CN"}, "en-US"},
		{[]string{"zh"}, "zh-CN"},
		{[]string{"zh-Hans"}, "zh-CN"},
		{[]string{"zh-Hans-SG"}, "zh-CN"},
		{[]string{"zh-TW"}, "zh-CN"},
		{[]string{"ja-JP", "zh-CN", "en-US"}, "zh-CN"},
		{[]string{"zh-@", "english", "en-US", "zh"}, "en-US"},
	} {
		if got := Match(tc.names...); got != tc.want {
			t.Errorf("Match(%v) = %q, want %q", tc.names, got, tc.want)
		}
	}
}

func TestEmbeddedCatalogs(t *testing.T) {
	defer Set("zh-CN")
	for _, locale := range []string{"en-US", "zh-CN"} {
		Set(locale)
		values := reflect.ValueOf(*Text())
		if values.NumField() == 0 {
			t.Fatal("empty catalog")
		}
		for i := 0; i < values.NumField(); i++ {
			if values.Field(i).String() == "" {
				t.Errorf("%s: empty %s", locale, values.Type().Field(i).Name)
			}
		}
		if (locale == "en-US") != (Text() == English()) {
			t.Fatal("catalog selection", locale)
		}
	}
}
