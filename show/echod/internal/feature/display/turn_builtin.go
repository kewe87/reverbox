//go:build !dot

package display

import (
	"bytes"
	"embed"
	"encoding/json"
	"fmt"
	"path"
	"sync"

	"github.com/HuskerMinion/techo5/echod/internal/feature/addonhost"
	"github.com/HuskerMinion/techo5/echod/pkg/addonapi"
	"github.com/HuskerMinion/techo5/echod/pkg/addonapi/serve"
)

// Built-in turn looks: turn packs in turnpacks/<id>/ (turn.json and its frames), the same format an
// add-on puts (addon_turn.go), embedded in the binary and drawn by the same code. The Turn screen
// value is the id, without the add-ons' prefix, so none collides with an add-on's.

//go:embed turnpacks
var embeddedTurnPacks embed.FS

// turnJarvis is the Jarvis ring's Turn screen value, and its pack's folder.
const turnJarvis = "jarvis"

// builtinTurnPacks is each built-in look, decoded the first time it is asked for: its frames take a
// few megabytes that a screen not wearing it need not hold.
var builtinTurnPacks = map[string]func() *turnPackView{
	turnJarvis: sync.OnceValue(func() *turnPackView { return loadBuiltinTurnPack(turnJarvis) }),
}

// builtinTurnFrames reads the pack id and the frames it names. One that an add-on could not have put
// is a bug that every test run catches, so it panics.
func builtinTurnFrames(id string) addonhost.TurnFrames {
	dir := path.Join("turnpacks", id)
	read := func(name string) []byte {
		data, err := embeddedTurnPacks.ReadFile(path.Join(dir, name))
		if err != nil {
			panic(fmt.Sprintf("display: built-in turn pack %q: %v", id, err))
		}
		return data
	}
	var pack addonapi.TurnPack
	dec := json.NewDecoder(bytes.NewReader(read("turn.json")))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&pack); err != nil {
		panic(fmt.Sprintf("display: built-in turn pack %q: %v", id, err))
	}
	frames := map[string]serve.TurnFrameBytes{}
	for _, n := range pack.Names() {
		frames[n] = serve.TurnFrameBytes{Data: read(n + ".png"), Key: "builtin:" + id + "/" + n}
	}
	if err := addonapi.ValidTurnPack(&pack, func(n string) bool { _, ok := frames[n]; return ok }); err != nil {
		panic(fmt.Sprintf("display: built-in turn pack %q: %v", id, err))
	}
	return addonhost.TurnFrames{Pack: pack, Frames: frames}
}

func loadBuiltinTurnPack(id string) *turnPackView {
	v := decodeTurnFrames(id, builtinTurnFrames(id))
	if v == nil {
		panic(fmt.Sprintf("display: a frame of the built-in turn pack %q does not decode", id))
	}
	return v
}

// preloadBuiltinTurn decodes the chosen look ahead of the first turn, off the draw path, when it is
// a built-in one.
func preloadBuiltinTurn() {
	if load := builtinTurnPacks[turnStyleValue()]; load != nil {
		go load()
	}
}
