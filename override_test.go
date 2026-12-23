package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFullConfigForCoreOverride(t *testing.T) {
	d := t.TempDir()
	a := &App{}
	a.cfg.RetroArchDir = d
	g := &Game{Path: filepath.Join(d, "roms", "nes", "Game (U).zip")}
	if a.hasCoreOverride("nestopia", g) || a.hasCoreOverride("no-such-core", g) {
		t.Fatal("no override yet")
	}
	for _, n := range []string{"Nestopia", "nes", "Game (U)"} {
		p := filepath.Join(d, "config", "Nestopia", n+".cfg")
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte("x"), 0o644)
		if !a.hasCoreOverride("nestopia", g) {
			t.Fatal("override not seen:", n)
		}
		os.Remove(p)
	}
	dst := filepath.Join(d, "run.cfg")
	if a.writeFullConfig(dst, []byte("a = \"1\"\n")) == nil {
		t.Fatal("no retroarch.cfg should be an error")
	}
	os.WriteFile(filepath.Join(d, "retroarch.cfg"), []byte("a = \"0\"\r\nab = \"2\"\r\nnetwork_cmd_enable = \"false\"\r\n"), 0o644)
	if err := a.writeFullConfig(dst, []byte("a = \"1\"\nnetwork_cmd_enable = \"true\"\n")); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(dst)
	s := string(b)
	for _, want := range []string{"a = \"1\"\n", "ab = \"2\"\n", "network_cmd_enable = \"true\"\n", "core_options_path = \"" + filepath.Join(d, "retroarch-core-options.cfg") + "\"\n"} {
		if strings.Count(s, want) != 1 {
			t.Fatalf("want %q once in:\n%s", want, s)
		}
	}
	if strings.Contains(s, "false") || strings.Contains(s, "a = \"0\"") {
		t.Fatalf("old values left:\n%s", s)
	}

	// a core options file the owner chose stays in use; an empty setting does not count as one
	os.WriteFile(filepath.Join(d, "retroarch.cfg"), []byte("core_options_path = \"D:\\mine.cfg\"\n"), 0o644)
	a.writeFullConfig(dst, nil)
	if b, _ := os.ReadFile(dst); string(b) != "core_options_path = \"D:\\mine.cfg\"\n" {
		t.Fatalf("own core options path: %s", b)
	}
	os.WriteFile(filepath.Join(d, "retroarch.cfg"), []byte("core_options_path = \"\"\n"), 0o644)
	a.writeFullConfig(dst, nil)
	if b, _ := os.ReadFile(dst); strings.Count(string(b), "core_options_path") != 1 || !strings.Contains(string(b), "retroarch-core-options.cfg") {
		t.Fatalf("empty core options path: %s", b)
	}
}
