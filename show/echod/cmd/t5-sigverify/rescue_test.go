package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

// pack writes a rescue package into a new folder, signed with a key made up here, and has that key believed.
func pack(t *testing.T, change func(*rescueManifest)) (dir string, priv ed25519.PrivateKey) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	was := rescueKey
	t.Cleanup(func() { rescueKey = was })
	rescueKey = base64.StdEncoding.EncodeToString(pub)

	var tarball bytes.Buffer
	z := gzip.NewWriter(&tarball)
	w := tar.NewWriter(z)
	body := "#!/bin/sh\n"
	if err := w.WriteHeader(&tar.Header{Name: "start.sh", Mode: 0o755, Size: int64(len(body)), ModTime: time.Unix(1, 0)}); err != nil {
		t.Fatal(err)
	}
	w.Write([]byte(body))
	w.Close()
	z.Close()

	sum := sha256.Sum256(tarball.Bytes())
	m := rescueManifest{Kind: rescueKind, Format: rescueFormat, Version: "v1", Boards: []string{"athena"},
		SHA256: hex.EncodeToString(sum[:]), Size: int64(tarball.Len())}
	if change != nil {
		change(&m)
	}
	raw, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	dir = t.TempDir()
	for name, b := range map[string][]byte{"manifest.json": raw, "rescue.tar.gz": tarball.Bytes(),
		"manifest.json.sig": []byte(base64.StdEncoding.EncodeToString(ed25519.Sign(priv, raw)) + "\n")} {
		if err := os.WriteFile(filepath.Join(dir, name), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir, priv
}

func TestRescuePackage(t *testing.T) {
	dir, _ := pack(t, nil)
	out := t.TempDir()
	for _, args := range [][]string{{"rescue", "check", "athena", dir}, {"rescue", "unpack", "athena", dir, out}} {
		if err := run(args, io.Discard, time.Now()); err != nil {
			t.Fatal(args, err)
		}
	}
	if b, err := os.ReadFile(filepath.Join(out, "start.sh")); err != nil || string(b) != "#!/bin/sh\n" {
		t.Errorf("unpacked %q, %v", b, err)
	}
}

func TestRescuePackageRefused(t *testing.T) {
	spoil := func(name string, change func([]byte) []byte) func(*testing.T, string) {
		return func(t *testing.T, dir string) {
			p := filepath.Join(dir, name)
			b, err := os.ReadFile(p)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, change(b), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	flip := func(b []byte) []byte { b[len(b)/2] ^= 1; return b }
	for name, c := range map[string]struct {
		board    string
		manifest func(*rescueManifest)
		after    func(*testing.T, string)
	}{
		"another board":        {board: "cronos"},
		"another kind":         {manifest: func(m *rescueManifest) { m.Kind = "" }},
		"a later format":       {manifest: func(m *rescueManifest) { m.Format = 2 }},
		"too large":            {manifest: func(m *rescueManifest) { m.Size = maxPackage + 1 }},
		"a changed package":    {after: spoil("rescue.tar.gz", flip)},
		"a longer package":     {after: spoil("rescue.tar.gz", func(b []byte) []byte { return append(b, 0) })},
		"a changed manifest":   {after: spoil("manifest.json", func(b []byte) []byte { return append(b, ' ') })},
		"a stranger's key":     {after: func(*testing.T, string) { rescueKey = base64.StdEncoding.EncodeToString(make([]byte, 32)) }},
		"no signature":         {after: func(t *testing.T, dir string) { os.Remove(filepath.Join(dir, "manifest.json.sig")) }},
		"a broken signature":   {after: spoil("manifest.json.sig", func([]byte) []byte { return []byte("x") })},
		"no package":           {after: func(t *testing.T, dir string) { os.Remove(filepath.Join(dir, "rescue.tar.gz")) }},
		"the release key only": {after: func(*testing.T, string) { rescueKey = releaseKey }},
	} {
		t.Run(name, func(t *testing.T) {
			dir, _ := pack(t, c.manifest)
			if c.after != nil {
				c.after(t, dir)
			}
			board := c.board
			if board == "" {
				board = "athena"
			}
			out := t.TempDir()
			if err := run([]string{"rescue", "unpack", board, dir, out}, io.Discard, time.Now()); err == nil {
				t.Error("taken")
			}
			if left, _ := os.ReadDir(out); len(left) != 0 {
				t.Errorf("unpacked %d entries of a refused package", len(left))
			}
		})
	}
}

func TestHeld(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("input devices are Linux's")
	}
	was, glob := keyState, inputGlob
	t.Cleanup(func() { keyState, inputGlob = was, glob })
	dir := t.TempDir()
	inputGlob = filepath.Join(dir, "event*")
	for _, n := range []string{"event0", "event1"} {
		os.WriteFile(filepath.Join(dir, n), nil, 0o644)
	}
	keyState = func(dev string) (bits [keyBytes]byte, err error) {
		code := 114
		if filepath.Base(dev) == "event1" {
			code = 115
		}
		bits[code/8] |= 1 << (code % 8)
		return bits, nil
	}
	if err := held([]string{"114", "115"}); err != nil {
		t.Error(err)
	}
	for _, args := range [][]string{{"116"}, {"114", "116"}, {}, {"x"}, {"9999"}} {
		if held(args) == nil {
			t.Error(args, "counts as held")
		}
	}
}
