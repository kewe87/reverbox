package setup

import "github.com/HuskerMinion/techo5/echod/internal/lib/palette"

// jarvisColors are the Jarvis look's five colors, as the screen wears them (display/skin_packs.go):
// dark ground, cyan accent. The page takes them where an edition says so (skinColors).
var jarvisColors = palette.Preset{Name: "Jarvis", Ground: 0x05080c, Accent: 0x4fd8ff, Text: 0xe6f6ff, Dim: 0x8fb4c6, Rules: 0x1f3d4d}
