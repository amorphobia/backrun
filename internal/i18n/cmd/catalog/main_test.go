package main

import (
	"bytes"
	"os"
	"testing"
	"testing/fstest"
)

func TestGenerate(t *testing.T) {
	for _, tc := range []struct {
		base, other string
		ok          bool
	}{
		{`{"Format":"use %s (%08X) and %%"}`, `{"Format":"使用 %s (%08X) 和 %%"}`, true},
		{`{"Format":"%s"}`, `{"Format":"%d"}`, false},
		{`{"Format":"%s %d"}`, `{"Format":"%s"}`, false},
		{`{"Format":"%s %d"}`, `{"Format":"%d %s"}`, false},
		{`{"X":"a","X":"b"}`, `{"X":"b"}`, false},
		{`{"X":"a"}`, `{"X":""}`, false},
		{`{"X":"a"}`, `{"X":"b"}{}`, false},
		{`{"X":"a"}`, `{"Y":"a"}`, false},
		{`{"X":"a"}`, `{"X":"a","Z":"b"}`, false},
		{`{"bad":"a"}`, `{"bad":"b"}`, false},
	} {
		fs := fstest.MapFS{
			"en-US/f.json": &fstest.MapFile{Data: []byte(tc.base)},
			"zh-CN/f.json": &fstest.MapFile{Data: []byte(tc.other)},
		}
		if _, err := generate(fs); (err == nil) != tc.ok {
			t.Errorf("%+v: %v", tc, err)
		}
	}
}

func TestCatalogCurrent(t *testing.T) {
	want, err := generate(os.DirFS("../../locales"))
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile("../../messages_gen.go")
	if err != nil || !bytes.Equal(bytes.ReplaceAll(got, []byte("\r\n"), []byte("\n")), want) {
		t.Fatal("outdated translation fields, run go generate .")
	}
}
