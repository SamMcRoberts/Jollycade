package main

import (
	"strings"
	"testing"
)

func TestWhatsNew(t *testing.T) {
	// every release has its section: the screen after an update is read from it
	intro, items := whatsNew(version)
	if len(items) == 0 {
		t.Fatalf("README.txt has no usable NEW IN %s section (intro %q)", version, intro)
	}
	for _, it := range items {
		if it[0] == "" || it[1] == "" || len(it[0]) > 14 {
			t.Errorf("odd row in NEW IN %s: %q", version, it)
		}
	}
	_, old := whatsNew("2.0.0")
	got := map[string]string{}
	for _, it := range old {
		got[it[0]] = it[1]
	}
	if len(old) != 11 || !strings.HasPrefix(got["Attract Speed"], "Settings > Screensavers, when Attract Mode is on:") || !strings.HasSuffix(got["Lock"], `delete "lockCode" from data\state.json.`) {
		t.Fatalf("2.0.0 section read wrong: %d rows, %q", len(old), old)
	}
	intro, rows := whatsNew("2.1.0")
	if !strings.HasPrefix(intro, "All of it sent in by") || len(rows) != 9 || rows[5][0] != "Fixed" {
		t.Fatalf("2.1.0 section: %q %q", intro, rows)
	}
	if i, r := whatsNew("0.0.1"); i != "" || r != nil {
		t.Fatal("a version with no section should give nothing")
	}
}
