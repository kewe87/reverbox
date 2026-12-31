package main

// The rescue system of an Echo Show is a signed package in the slot store: manifest.json, manifest.json.sig
// and rescue.tar.gz. The boot loader (tools/linux/rescue-show/loader.sh) starts nothing of it that this has
// not checked.
//
//	t5-sigverify rescue check  BOARD DIR      exit 0 if DIR holds a signed package for BOARD
//	t5-sigverify rescue unpack BOARD DIR OUT  check, then unpack into the empty OUT
//	t5-sigverify held CODE...                 exit 0 if every one of these keys is down right now
//
// The package is read into memory once and hashed there, and unpacked from that copy, as the rest of this
// program does.

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// rescueKey is who may sign a rescue package: the key the build's releases are signed with, which "" stands
// for in TECHO5's own builds (rescuekey_reverbox.go for Reverbox's). Without an initial value of its own, so
// that -X can give it another.
var rescueKey string

// believed is the key in force.
func believed() string {
	if rescueKey == "" {
		return releaseKey
	}
	return rescueKey
}

const (
	rescueKind   = "reverbox-rescue"
	rescueFormat = 1
	// maxPackage bounds the package, which is held in memory beside its unpacked tree.
	maxPackage = 48 << 20
)

type rescueManifest struct {
	Kind    string   `json:"kind"`
	Format  int      `json:"format"`
	Version string   `json:"version"`
	Boards  []string `json:"boards"`
	SHA256  string   `json:"sha256"`
	Size    int64    `json:"size"`
}

const rescueUsage = "usage: t5-sigverify rescue check BOARD DIR | rescue unpack BOARD DIR OUT"

func runRescue(args []string, out io.Writer) error {
	if len(args) < 3 || args[0] == "check" && len(args) != 3 || args[0] == "unpack" && len(args) != 4 ||
		args[0] != "check" && args[0] != "unpack" {
		return errors.New(rescueUsage)
	}
	m, tarball, err := rescuePackage(args[2], args[1])
	if err != nil {
		return err
	}
	if args[0] == "unpack" {
		if err := unpack(tarball, args[3]); err != nil {
			return err
		}
	}
	_, err = fmt.Fprintf(out, "version=%s\n", m.Version)
	return err
}

// rescuePackage is the package in dir, once its manifest is signed, names this board, and the tarball is the
// one it names.
func rescuePackage(dir, board string) (m rescueManifest, tarball []byte, err error) {
	raw, err := readSmall(filepath.Join(dir, "manifest.json"))
	if err != nil {
		return m, nil, err
	}
	sig, err := readSmall(filepath.Join(dir, "manifest.json.sig"))
	if err != nil {
		return m, nil, err
	}
	key, kerr := base64.StdEncoding.DecodeString(believed())
	s, serr := base64.StdEncoding.DecodeString(strings.TrimSpace(string(sig)))
	if kerr != nil || len(key) != ed25519.PublicKeySize || serr != nil || len(s) != ed25519.SignatureSize {
		return m, nil, errors.New("the manifest signature is malformed")
	}
	if !ed25519.Verify(key, raw, s) {
		return m, nil, errors.New("the manifest is not signed by the release key")
	}
	if err := json.Unmarshal(raw, &m); err != nil {
		return m, nil, fmt.Errorf("the manifest is not readable: %v", err)
	}
	// The kind, so that no other manifest the key ever signed passes for a rescue system.
	if m.Kind != rescueKind || m.Format != rescueFormat {
		return m, nil, errors.New("this is not a rescue package's manifest of a format known here")
	}
	if !slices.Contains(m.Boards, board) {
		return m, nil, fmt.Errorf("the package is not for %s", board)
	}
	if len(m.SHA256) != 64 || m.Size <= 0 || m.Size > maxPackage {
		return m, nil, errors.New("the manifest names no package of a usable size")
	}
	f, err := os.Open(filepath.Join(dir, "rescue.tar.gz"))
	if err != nil {
		return m, nil, err
	}
	defer f.Close()
	tarball, err = io.ReadAll(io.LimitReader(f, m.Size+1))
	if err != nil {
		return m, nil, err
	}
	if sum := sha256.Sum256(tarball); int64(len(tarball)) != m.Size || hex.EncodeToString(sum[:]) != m.SHA256 {
		return m, nil, errors.New("the package is not the one the manifest names")
	}
	return m, tarball, nil
}

// held is whether every key of the codes is down now, on whichever input device has it.
func held(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: t5-sigverify held CODE...")
	}
	var codes []int
	for _, a := range args {
		c, err := strconv.Atoi(a)
		if err != nil || c <= 0 || c >= keyBytes*8 {
			return fmt.Errorf("%q is not a key code", a)
		}
		codes = append(codes, c)
	}
	devices, _ := filepath.Glob(inputGlob)
	var down [keyBytes]byte
	for _, d := range devices {
		if bits, err := keyState(d); err == nil {
			for i := range down {
				down[i] |= bits[i]
			}
		}
	}
	for _, c := range codes {
		if down[c/8]&(1<<(c%8)) == 0 {
			return fmt.Errorf("key %d is not down", c)
		}
	}
	return nil
}

// keyBytes holds a bit for every key code there is (KEY_MAX 0x2ff).
const keyBytes = 96

// inputGlob is a variable for the tests.
var inputGlob = "/dev/input/event*"
