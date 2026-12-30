// Package riyue plans first-candidate input for stock yuming (original order).
package riyue

import (
	"archive/zip"
	"bufio"
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"
)

const archive = "riyue_v3.13.0.zip"
const digest = "5f26866ba23b89e48581aec9a86ecdbe36a7aadb96f05911471b54e4a1964780"

type dictionary map[rune]string

func adjacentArchive(exe string) (string, error) {
	real, err := filepath.EvalSymlinks(exe)
	if err != nil {
		return "", err
	}
	return filepath.Join(filepath.Dir(real), archive), nil
}

func load() (dictionary, error) {
	path := os.Getenv("NINJATAP_RIYUE_ZIP")
	if path == "" {
		exe, err := os.Executable()
		if err != nil {
			return nil, err
		}
		path, err = adjacentArchive(exe)
		if err != nil {
			return nil, err
		}
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("set NINJATAP_RIYUE_ZIP to %s: %w", archive, err)
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 20<<20))
	if err != nil {
		return nil, err
	}
	if fmt.Sprintf("%x", sha256.Sum256(data)) != digest {
		return nil, errors.New("expected unmodified " + archive + " (SHA-256 mismatch)")
	}
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, err
	}
	d := dictionary{}
	seen := map[string]bool{}
	// Follow yuming.dict.yaml import precedence. Even a phrase or symbol
	// ahead of a single character makes that code unavailable to us.
	for _, table := range []string{"quick", "pop", "full"} {
		r, err := z.Open("schema/yuhao/yuming." + table + ".dict.yaml")
		if err != nil {
			return nil, err
		}
		err = d.add(r, seen, table == "quick")
		r.Close()
		if err != nil {
			return nil, err
		}
	}
	return d, nil
}

func (d dictionary) add(r io.Reader, seen map[string]bool, quick bool) error {
	s := bufio.NewScanner(r)
	for s.Scan() {
		word, rest, ok := strings.Cut(s.Text(), "\t")
		if !ok {
			continue
		}
		code, _, _ := strings.Cut(rest, "\t")
		if seen[code] {
			continue
		}
		seen[code] = true
		ch, n := utf8.DecodeRuneInString(word)
		if n != len(word) || !unicode.Is(unicode.Han, ch) || len(code) == 0 || len(code) > 5 || strings.Trim(code, "abcdefghijklmnopqrstuvwxyz") != "" {
			continue
		}
		if quick {
			code += " "
		}
		if old := d[ch]; old == "" || len(code) < len(old) {
			d[ch] = code
		}
	}
	return s.Err()
}

func Plan(text string) (string, error) {
	d, err := load()
	if err != nil {
		return "", err
	}
	return d.encode(text)
}

func (d dictionary) encode(text string) (string, error) {
	if text == "" {
		return "", errors.New("empty input")
	}
	var b strings.Builder
	pending := false
	for i, ch := range text {
		switch ch {
		case '，', '。', ' ':
			if pending {
				b.WriteByte(' ')
				pending = false
			}
			b.WriteByte(map[rune]byte{'，': ',', '。': '.', ' ': ' '}[ch])
		default:
			code := d[ch]
			if code == "" {
				return "", fmt.Errorf("no supported first candidate at byte %d (%U), use manual selection or write_clipboard for the whole text", i, ch)
			}
			// A following letter commits the preceding vowel-ended or five-key
			// code. Quick codes already contain their required space.
			b.WriteString(code)
			pending = !strings.HasSuffix(code, " ")
		}
	}
	if pending {
		b.WriteByte(' ')
	}
	return b.String(), nil
}
