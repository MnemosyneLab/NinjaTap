package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAppPairing(t *testing.T) {
	values := map[string]string{}
	err := parse(strings.NewReader("\ufeffNINJATAP_URL='https://phone:8787'\r\n"+
		"export NINJATAP_TLS_FINGERPRINT = \"ab:cd\" # comment\n"+
		`NINJATAP_SECRET='a\'b\\c#${HOME}'`), values)
	if err != nil || values[urlKey] != "https://phone:8787" || values[secretKey] != `a'b\c#${HOME}` || values[fingerprintKey] != "ab:cd" {
		t.Fatal(values, err)
	}
	err = parse(strings.NewReader("NINJATAP_SECRET='hidden"), values)
	if err == nil || strings.Contains(err.Error(), "hidden") {
		t.Fatal("bad secret was accepted or leaked")
	}
}

func TestLocationAndOverrides(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, ".env")
	exe := filepath.Join(root, "host", "bin", "ninjatap")
	link := filepath.Join(root, "nt")
	if err := os.MkdirAll(filepath.Dir(exe), 0700); err != nil {
		t.Fatal(err)
	}
	for path, data := range map[string]string{exe: "", filepath.Join(root, "host", "go.mod"): "", file: "NINJATAP_URL=https://file\nNINJATAP_SECRET=abc#xyz # comment\n"} {
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(exe, link); err != nil {
		t.Fatal(err)
	}
	real, _ := filepath.EvalSymlinks(file)
	if defaultPath(link) != real || defaultPath(file) != "" {
		t.Fatal("unexpected configuration discovery")
	}
	t.Setenv("NINJATAP_ENV_FILE", file)
	t.Setenv(urlKey, "https://env")
	t.Setenv(fingerprintKey, "ab")
	t.Setenv(secretKey, "")
	if _, err := Load(""); err == nil {
		t.Fatal("explicit empty environment value ignored")
	}
	os.Unsetenv(secretKey)
	p, err := Load("")
	if err != nil || p.URL != "https://env" || p.Secret != "abc#xyz" || p.Fingerprint != "ab" {
		t.Fatal("bad pairing precedence", err)
	}
	if _, err := Load(file + ".absent"); err == nil {
		t.Fatal("explicit path was ignored")
	}
}
