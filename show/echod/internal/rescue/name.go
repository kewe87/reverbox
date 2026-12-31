//go:build linux

package rescue

import (
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	// defaultName is what this system is called, in every language, unless its image has another name for it.
	defaultName = "Rescue Mode"

	maxName        = 16                     // letters of a name
	maxSSID        = 32                     // bytes, by the standard
	maxNetworkName = maxSSID - len(" 0000") // letters of a network's name before its digits
)

var (
	errNameLines = errors.New("rescue: it has to be one line")
	errNameLong  = errors.New("rescue: it is too long")
	errNameChars = errors.New("rescue: only letters, digits, hyphens and spaces can be in it, and one letter or digit has to be")
)

// ReadName is what this system is called: what whoever built the image put into its file, or defaultName. A
// name that cannot be used is left out and logged, without its text: somebody may have put the wrong file
// there.
func ReadName(p Paths) string { return readName(p.Name, maxName, defaultName) }

// ReadNetworkName is what the device's own network is called, before its digits: the system's name where the
// image gives it one, otherwise what the image puts into the file for the network, or defaultName.
func ReadNetworkName(p Paths) string {
	name := ReadName(p)
	if name != defaultName {
		return name
	}
	return readName(p.NetworkName, maxNetworkName, defaultName)
}

func readName(file string, most int, fallback string) string {
	f, err := os.Open(file)
	if errors.Is(err, fs.ErrNotExist) {
		return fallback
	}
	var b []byte
	if err == nil {
		b, err = io.ReadAll(io.LimitReader(f, 256))
		f.Close()
	}
	name := ""
	if err == nil {
		name, err = nameIn(string(b), most)
	}
	if err != nil {
		slog.Warn("rescue: the name for this system is not used", "file", file, "err", err)
		return fallback
	}
	return name
}

// nameIn is the name in a file's text, of most letters.
func nameIn(text string, most int) (string, error) {
	name := strings.Trim(text, " \r\n")
	if strings.ContainsAny(name, "\r\n") {
		return "", errNameLines
	}
	if utf8.RuneCountInString(name) > most {
		return "", errNameLong
	}
	some := false
	for _, r := range name {
		word := unicode.IsLetter(r) || unicode.IsDigit(r)
		if !word && r != '-' && r != ' ' {
			return "", errNameChars
		}
		some = some || word
	}
	if !some {
		return "", errNameChars
	}
	return name, nil
}

// apName is what the device's own network is called: the name and four digits. The digits are the device's
// own, drawn from its Wi-Fi address, so they are the same every time and need nothing written down, and they
// tell one device from another nearby. Of a name in letters that take more than a byte the end may not fit.
func apName(name, mac string) string {
	sum := sha256.Sum256([]byte("rescue network " + strings.ToLower(strings.TrimSpace(mac))))
	end := fmt.Sprintf(" %04d", binary.BigEndian.Uint32(sum[:4])%10000)
	for len(name)+len(end) > maxSSID {
		_, n := utf8.DecodeLastRuneInString(name)
		name = name[:len(name)-n]
	}
	return strings.TrimRight(name, " ") + end
}
