// Command mkrescue signs an Echo Show's rescue package: from the tarball tools/build-rescue-show.py assembled
// it writes rescue.tar.gz, manifest.json and manifest.json.sig into a folder, as the device's loader expects
// them (cmd/t5-sigverify, rescue.go).
//
//	mkrescue -package FILE -version v1.2.3 -key SEEDFILE -out DIR
//
// SEEDFILE holds the release key's base64 ed25519 seed. It is read and never printed.
package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/HuskerMinion/techo5/echod/internal/update"
)

func main() {
	pkg := flag.String("package", "", "the package's tarball")
	version := flag.String("version", "", "its version")
	boards := flag.String("boards", "cronos,checkers,athena", "the boards it is for")
	key := flag.String("key", "", "the file with the signing key's base64 seed")
	out := flag.String("out", "", "the folder to write")
	flag.Parse()
	if err := build(*pkg, *version, *boards, *key, *out); err != nil {
		fmt.Fprintln(os.Stderr, "mkrescue:", err)
		os.Exit(1)
	}
}

func build(pkg, version, boards, key, out string) error {
	if pkg == "" || version == "" || boards == "" || key == "" || out == "" {
		return fmt.Errorf("-package, -version, -boards, -key and -out are all needed")
	}
	tarball, err := os.ReadFile(pkg)
	if err != nil {
		return err
	}
	seed, err := os.ReadFile(key)
	if err != nil {
		return err
	}
	sum := sha256.Sum256(tarball)
	// The fields cmd/t5-sigverify reads.
	manifest, err := json.Marshal(map[string]any{
		"kind": "reverbox-rescue", "format": 1, "version": version, "boards": strings.Split(boards, ","),
		"sha256": hex.EncodeToString(sum[:]), "size": len(tarball),
	})
	if err != nil {
		return err
	}
	sig, err := update.Sign(manifest, string(seed))
	if err != nil {
		return err
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		return err
	}
	// The manifest last: a folder that was not written whole has no package in it.
	for _, f := range []struct {
		name string
		data []byte
	}{{"rescue.tar.gz", tarball}, {"manifest.json.sig", []byte(sig)}, {"manifest.json", manifest}} {
		if err := os.WriteFile(filepath.Join(out, f.name), f.data, 0o644); err != nil {
			return err
		}
	}
	return nil
}
