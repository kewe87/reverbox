# TECHO5 Dot's start scripts, unchanged

Copies from [TECHO5 Dot](https://github.com/HuskerMinion/techo5-dot) (MIT License, Copyright (c) 2026 TECHO5
contributors; the license text is in the `LICENSE` of this repository). The tests run them on the modelled unit, to
check the change from TECHO5 Dot to Reverbox over Wi-Fi (`tools/reverbox_switch.py`) against what such an Echo really
does. They are for tests only and go into no image and no download.

| File | Where it comes from |
| --- | --- |
| `v1.0.19/init`, `slotctl`, `boot.sh` | `tools/linux/` at the tag `dot-v1.0.19` |
| `v1.0.119/slotctl`, `boot.sh` | the root filesystem of the release `dot-v1.0.119` |
| `v1.0.119/init` | `tools/linux/init` at commit `8c3b757` (the boot image is built per unit, so no release carries it) |

The range `tools/reverbox_switch.py` accepts ends at the newest version here: raise it only with newer copies, and
with the tests green on them.
