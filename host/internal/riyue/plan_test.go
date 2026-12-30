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

func TestKeyboard(t *testing.T) {
	for _, keys := range []string{"", strings.Repeat("a", 33), "a1", "a\n"} {
		if pts, err := Points(keys); err == nil || len(pts) > 0 {
			t.Fatal(keys, pts)
		}
	}
	pts, err := Points("qwertyuiopasdfghjklzxcvbnm ,.   ")
	if err != nil || len(pts) != 32 {
		t.Fatal(pts, err)
	}
	if pts[0].X != 63 || pts[10].X != 126 || pts[19].X != 252 || pts[25].Y != 2250 || pts[26].X != 695 || pts[27].X != 253 || pts[28].X != 1011 {
		t.Fatal(pts)
	}
}

func TestSymlinkedExecutable(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "ninjatap")
	if err := os.WriteFile(exe, nil, 0700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "ninjatap")
	if err := os.Symlink(exe, link); err != nil {
		t.Fatal(err)
	}
	want, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := adjacentArchive(link); err != nil || got != filepath.Join(want, archive) {
		t.Fatal(got, err)
	}
}
