// Package config reads the single-line pairing values exported by the phone.
// No shell evaluation, variable interpolation or current-directory search.
package config

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const (
	urlKey         = "NINJATAP_URL"
	secretKey      = "NINJATAP_SECRET"
	fingerprintKey = "NINJATAP_TLS_FINGERPRINT"
)

type Pairing struct{ URL, Secret, Fingerprint string }

func Load(path string) (Pairing, error) {
	if path == "" {
		path = os.Getenv("NINJATAP_ENV_FILE")
	}
	explicit := path != ""
	if !explicit {
		exe, err := os.Executable()
		if err != nil {
			return Pairing{}, err
		}
		path = defaultPath(exe)
	}
	values := make(map[string]string)
	if path != "" {
		f, err := os.Open(path)
		if err == nil {
			defer f.Close()
			if err := parse(f, values); err != nil {
				return Pairing{}, fmt.Errorf("%s: %w", path, err)
			}
		} else if explicit || !errors.Is(err, os.ErrNotExist) {
			return Pairing{}, err
		}
	}
	for _, key := range []string{urlKey, secretKey, fingerprintKey} {
		if v, ok := os.LookupEnv(key); ok {
			values[key] = v
		}
		if values[key] == "" {
			return Pairing{}, fmt.Errorf("%s is required (set it in the environment or use --env-file PATH)", key)
		}
	}
	return Pairing{values[urlKey], values[secretKey], values[fingerprintKey]}, nil
}

// The standard build lives at <checkout>/host/bin/ninjatap. Resolve links
// first so installing a symlink on PATH works from any working directory.
func defaultPath(exe string) string {
	real, err := filepath.EvalSymlinks(exe)
	if err != nil {
		return ""
	}
	dir := filepath.Dir(real)
	if filepath.Base(dir) == "bin" {
		dir = filepath.Dir(dir)
	}
	if filepath.Base(dir) == "host" {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return filepath.Join(filepath.Dir(dir), ".env")
		}
	}
	return ""
}

func parse(r io.Reader, values map[string]string) error {
	scanner := bufio.NewScanner(r)
	for line := 1; scanner.Scan(); line++ {
		raw := strings.TrimSpace(strings.TrimPrefix(scanner.Text(), "\ufeff"))
		raw = strings.TrimSpace(strings.TrimPrefix(raw, "export "))
		key, val, ok := strings.Cut(raw, "=")
		key = strings.TrimSpace(key)
		switch key {
		case urlKey, secretKey, fingerprintKey:
			v, valid := unquote(strings.TrimSpace(val))
			if !ok || !valid {
				return fmt.Errorf("invalid %s on line %d", key, line)
			}
			values[key] = v
		}
	}
	return scanner.Err()
}

// MainActivity.dotenvValue escapes backslashes and single quotes. Keep
// dollar signs and # within a token literal, even inside double quotes.
func unquote(s string) (string, bool) {
	if len(s) == 0 || s[0] != '\'' && s[0] != '"' {
		for i := 1; i < len(s); i++ {
			if s[i] == '#' && (s[i-1] == ' ' || s[i-1] == '\t') {
				s = strings.TrimSpace(s[:i])
				break
			}
		}
		return s, true
	}
	var out strings.Builder
	for i := 1; i < len(s); i++ {
		if s[i] == s[0] {
			tail := strings.TrimSpace(s[i+1:])
			return out.String(), tail == "" || strings.HasPrefix(tail, "#")
		}
		if s[i] == '\\' && i+1 < len(s) && (s[i+1] == '\\' || s[i+1] == s[0]) {
			i++
		}
		out.WriteByte(s[i])
	}
	return "", false
}
