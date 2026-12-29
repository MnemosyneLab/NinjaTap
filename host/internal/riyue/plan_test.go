package riyue

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPlan(t *testing.T) {
	d := dictionary{}
	seen := map[string]bool{}
	for i, rows := range []string{"甲\tb\n甲乙\tc\n", "乙\tdu\n丙\tdu\n", "丁\tc\n戊\tb\n甲\tbbbbu\t1\n丙\tffe\t0\n"} {
		if err := d.add(strings.NewReader(rows), seen, i == 0); err != nil {
			t.Fatal(err)
		}
	}
	for text, want := range map[string]string{"甲乙丙": "b duffe ", "乙，甲。": "du ,b .", "乙 乙": "du  du ", "甲甲": "b b "} {
		if got, err := d.encode(text); err != nil || got != want {
			t.Errorf("%s: %q %v", text, got, err)
		}
	}
	for _, text := range []string{"", "丁", "戊", "甲A1", "乙\n", "甲🙂", "丙！", "1"} {
		if got, err := d.encode(text); err == nil || got != "" {
			t.Errorf("%s partial %q", text, got)
		}
	}
}
func TestRejectModifiedZip(t *testing.T) {
	p := filepath.Join(t.TempDir(), "bad.zip")
	if err := os.WriteFile(p, []byte("wrong"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("NINJATAP_RIYUE_ZIP", p)
	if _, err := Plan("甲"); err == nil || !strings.Contains(err.Error(), "SHA-256") {
		t.Fatal(err)
	}
}
