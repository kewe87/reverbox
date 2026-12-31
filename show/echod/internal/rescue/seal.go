//go:build linux

package rescue

import (
	"crypto/rand"
	_ "embed"
	"encoding/base64"
	"errors"
	"net/http"

	"golang.org/x/crypto/nacl/box"
)

// The Wi-Fi password does not cross the network as it is: the device's own is open, and the page goes over
// plain http, where a browser gives a script no crypto.subtle. The page has a key pair of its own for each
// session, and the browser makes one for each send (NaCl box, with TweetNaCl.js, unchanged, in web/). Without
// a script nothing is sent at all. The network's name is sealed with the password, a zero byte between them, so
// what was sealed for one network cannot be sent on with the name of another.
//
// This keeps the password from whoever listens. It does not keep it from somebody who stands in for the
// device's network with a page of their own.

//go:embed web/nacl.min.js
var naclJS []byte

//go:embed web/seal.js
var sealJS []byte

type sealKey struct{ pub, priv *[32]byte }

func newSealKey() (*sealKey, error) {
	pub, priv, err := box.GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	return &sealKey{pub, priv}, nil
}

var errSeal = errors.New("rescue: what was sent sealed does not open")

// maxSealed is more than the base64 of a sealed name of 32 bytes and password of 64.
const maxSealed = 512

// open is what a browser sealed for k: base64 of its public key, the nonce and the box.
func (k *sealKey) open(sealed string) (string, error) {
	b, err := base64.StdEncoding.DecodeString(sealed)
	if k == nil || err != nil || len(sealed) > maxSealed || len(b) < 32+24+box.Overhead {
		return "", errSeal
	}
	var from [32]byte
	var nonce [24]byte
	copy(from[:], b)
	copy(nonce[:], b[32:])
	plain, ok := box.Open(nil, b[56:], &nonce, &from, k.priv)
	if !ok {
		return "", errSeal
	}
	return string(plain), nil
}

// sealFor is the public key, in base64, a session's browser seals for.
func (s *Server) sealFor(x *session) string {
	s.smu.Lock()
	defer s.smu.Unlock()
	if x.seal == nil {
		k, err := newSealKey()
		if err != nil {
			return ""
		}
		x.seal = k
	}
	return base64.StdEncoding.EncodeToString(x.seal.pub[:])
}

func (s *Server) sealOf(x *session) *sealKey {
	s.smu.Lock()
	defer s.smu.Unlock()
	return x.seal
}

func script(b []byte) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		_, _ = w.Write(b)
	}
}
