# Echo 2nd gen (2017) — `radar`

The Echo (2nd generation) has the SoC, partition table and boot chain of the Echo Dot 2nd gen, in a bigger
cabinet: a woofer and tweeter behind an external amp, and no USB port on the outside. **Status: supported, tested
on two units so far.** Install steps are in [the install guide](install.md). This page collects what has been
found on it.

The tables are read off the first unit on 2026-10-16 (TWRP, read only) unless a line names another source. Facts
marked "Dot 2" were read or measured on an Echo Dot 2nd gen, which shares the part. Per-unit values (serials, MAC
addresses, calibrations) are not recorded here.

## First tests

Tested on one unit, 2026-10-16, on Amazon's 3.18 kernel:

- Speaker: plays, through the unit's own speaker EQ (`audio_device.xml`, below).
- Headphone jack: plays, and output switches between jack and speaker on every plug and unplug. The
  jack is mono.
- Voice with Home Assistant.
- Bluetooth: a phone pairs and plays through it.
- Wi-Fi.
- Microphones: 9-channel capture, the 7 mics plus the loopback.
- Buttons: key codes 115 (volume up), 114 (volume down), 138 (action) and 113 (mute).
- LED ring: segment 0 sits between mute and volume down, and the ring runs clockwise.
- Light sensor: the `tsl2540` is found.

The speaker uses the vendor's tuning files (`audio-algorithms/`, below), read from the unit.

## Identity

| Item | Value |
|---|---|
| Model (on the label) | XC56PY |
| Fire OS `ro.product.device` / `ro.product.name` | `radar_puffin` |
| Fire OS `ro.product.model` | `AEORD` |
| `/proc/idme/device_type_id` | `A7WXQPH584YP`; NUL-terminated |
| fastboot `getvar product` | `RADAR` |
| Fire OS on the unit | 6.5.6.4 (NS6564/5403) in slot b, 6.5.6.3 in slot a |
| LK / preloader | `63cb91b-20221007_073612` / `642551b-20211203_021230` |
| Stock fastboot USB id | `0bb4:0c01` |
| idme fields | include seven mic calibrations (`miccal.0`–`6`), one per microphone |

## Board

| Item | Value |
|---|---|
| SoC / RAM | MediaTek MT8163 (4× Cortex-A53), 512 MB |
| PMIC | MT6323 |
| Playback codec | TI TLV320AIC3204 (`tlv320aic32x4`), I²C 2 `0x18`, card 0 device 23, 48 kHz |
| Speaker amp gate | the codec's MFP2 pin, mixer control `MFP Gpio Mute` (On = amp muted). The kernel boots it On and never toggles it, so the speaker is silent until userspace sets it Off. The control is in the shared codec driver; reported needed on radar by EchoLocal PR #64 and EchoMuse PR #687. Read and toggled on the unit: booted On, silent; Off, the speaker plays |
| Speaker gain | `HP Driver Gain Volume`, 0 to 35 (-6 to +29 dB, 1 dB a step), feeds the speaker amp: 6 is 0 dB |
| Ext-amp DAC mux | GPIO124 (`radar.dts`, `radar_evt.dts`) |
| Mic ADCs | 4× TLV320ADC3101 (`tlv320aic3101`), I²C 0 `0x18`–`0x1b`, card 0 device 24 |
| Microphones | 6 around the rim and 1 in the center |
| Capture format | 16 kHz, `S24_3LE`, 9 channels: the 7 microphones and the playback loopback (Dot 2: rim on 0–5, center on 6, loopback on 7 and 8) |
| LED ring | IS31FL3236, I²C 0 `0x3f`, 36 PWM channels = 12 RGB segments. The DT also binds 4× LP55231 (`0x32`–`0x35`) and an `lp855x-led` at `0x2c` |
| Light sensor | `tsl2584tsv` at I²C 0 `0x29` and `tsl2540` at `0x39`, both bound |
| Other I²C | `sym827-regulator` (I²C 1 `0x60`), `bq24297` charger (I²C 2 `0x6b`) |
| Inputs | `ACCDET` (jack), `mtk-kpd` (mute, action), `keys` (gpio-keys, volume) |
| Headphone jack | `/sys/class/switch/h2w/state` on Amazon's kernel |
| Thermal zones | `mtktswmt`, `mtktscpu`, `mtkts1`, `mtkts3`–`5`, `mtktspmic`, `tmp103` |
| Wi-Fi / BT | SoC CONSYS + MT6625L, one shared antenna; firmware `WIFI_RAM_CODE_8163`, `WMT_SOC.cfg`, `ROMv2_lm_patch_1_0_hdr.bin`, `ROMv2_lm_patch_1_1_hdr.bin` under `/system/vendor/firmware`. [`cmd/wmtup`](../cmd/wmtup) brings the chip up without Android |
| USB | **none outside.** D+, D- and GND pads on the amplifier board inside (TP15, TP14, TP13); power is a barrel jack |

## Audio files on the system partition

- `/system/etc/audio_device.xml`: the codec paths Fire OS sets per output. Its `ext_speaker_output`
  path carries the speaker's `biquad coefficients`. With them all zero the speaker is silent.
  `/system/vendor/etc/audio_device.xml` is a different, older file without them. `boot.sh` adopts the first into
  the store as `/store/techo5/audio_device.xml`, once, the same way as the firmware: it is Amazon's, so it is
  never in a published image.
- `/system/etc/VolumeCurves.xml`: the level from 0 to 100 that each of the 31 volume steps plays at,
  per output and stream. `boot.sh` adopts it into the store the same way, and the speaker's volume
  steps follow its speaker music row.
- `/system/vendor/etc/audio-algorithms/`: beamformer and filter-bank files (`AFE.cfg`, `asp.cfg`,
  `coefs_FBFV2_*`, `coefs_FilterBank_*`), plus the speaker tuning: `EQ_<n>.cfg` (one per volume step),
  `ParametricEQ.cfg`, `MBCL.cfg` and their VOIP variants, `UserEQ.cfg`.

`boot.sh` looks for a whole Fire OS on `system_b` first, then on `system_a`, then for the same files on a
partition without the `system/` folder. One unit had that on `system_b`, with its Wi-Fi firmware in
`etc/firmware` ([techo5-dot#178](https://github.com/HuskerMinion/techo5-dot/issues/178)).

## Partitions

The same 16 partitions with the same sizes as on the Echo Dot 2nd gen, where the table was read (eMMC
3 817 472 KiB):

| p | name | KiB |
|---|---|---|
| boot0 | preloader | 4 096 |
| 1, 2 | kb, dkb | 1 024 each |
| 3 | lk_a | 1 024 |
| 4 | tee1 (tee_a) | 5 120 |
| 5 | lk_b | 1 024 |
| 6 | tee2 (tee_b) | 5 120 |
| 7 | expdb | 10 240 |
| 8 | misc | 512.5 (1025 sectors) |
| 9 | persist | 16 384 |
| 10, 11 | boot_a, boot_b | 16 384 each |
| 12 | recovery | 16 384 |
| 13, 14 | system_a, system_b | 786 432 each |
| 15 | cache | 802 816 |
| 16 | userdata | 1 294 319 |

## Fire OS's kernel

Fire OS 6 runs a 32-bit 3.18.19 kernel, `bootopt=64S3,32N2,32N2`, with three device trees appended:
`radar`, `radar_evt` and `radar_min_evt`. The stock kernel carries its config (`IKCONFIG`):
[dumps/radar-fireos6-boot-3.18.19.config](dumps/radar-fireos6-boot-3.18.19.config), from the unit's
`boot_b`. amonet's TWRP kernel reports the same config. It has no devtmpfs and no `CONFIG_BT`, and its USB gadget
is Android's, not configfs.

Its stock zImage leaves the end offset at `0x2c` unset (`0xffffffff`); the device trees simply follow
it.

<a id="linux-61-the-default"></a>

## Linux 6.18 and 6.1

Reverbox runs Linux 6.18; Rescue Mode runs Linux 6.1. A new install gets 6.18, with 6.1 as the way back;
`tools/update-boot.py --linux-61` moves a unit back
([how](details.md#linux-618-and-61-on-the-echo-2nd-gen)). 6.18 is built with
`tools/linux/build-kernel-61.sh --linux-618`. On 6.18 the Echo cannot open its own sign-in hotspot, there is no USB
console, and a start counts as healthy without a check of the Wi-Fi connection. It runs on two units in daily use,
including one 24-hour test without errors. AirPlay 2, Bluetooth music, the headphone jack and a change of Wi-Fi over
Bluetooth have not been tested on it yet. The rest of this section is about 6.1.

Linux 6.1 is based on
[LibreEcho](https://github.com/aslater3/LibreEcho-Linux)'s kernel for the MT8163.
`tools/linux/build-kernel-61.sh` builds it at a pinned commit with its
`mt8163_arm32_defconfig` and `tools/linux/kernel-61-radar.fragment` (what Reverbox needs on top: 32 MMC
minors so the partition numbers match, eventfd and friends for Go, the firewall's netfilter matches,
`hci_vhci`, `uhid`, zram, and seccomp for the sandbox "Alexa (Amazon's engine)" runs in). Releases carry it as
`reverbox-kernel-61.zImage-dtb`:

```
python3 tools/install.py --linux-61                                             # a new install that stays on 6.1
python3 tools/update-boot.py --serial <serial> --address <address> --linux-61   # a unit installed already
```

An update from Home Assistant never changes the kernel. 6.1 has no USB console. [Rescue Mode](rescue.md)
runs on this kernel.

The 6.1 kernel boots from the recovery partition like Amazon's kernel, packed the same way (the unit's own
recovery header, no MediaTek header on the kernel).

The script merges Linux 6.1.196 (kernel.org's stable tree) into LibreEcho's 6.1.178 before it builds
(`tools/linux/kernel-61-stable/merge.sh`). The speaker's codec driver (`tlv320aic32x4`) stays as
LibreEcho has it, without stable's changes to it.

What changes for the daemon: the board comes from the device tree's `idme` node (6.1 has no
`/proc/idme`); the mute is LibreEcho's `amz_privacy` driver (`privacy_state` for the button,
`mute_lamp` for a mute set from Home Assistant; a mute set by the button is released only by the
button); the light ring has no global current setting; and the kernel applies the speaker's
crossover itself, so the filter controls of Amazon's kernel are skipped. The Wi-Fi driver reads its firmware from
`/lib/firmware`, which the initramfs and `boot.sh` link from the vendor partition.

Bluetooth goes the same way as on Amazon's kernel: `btbridge` reads `/dev/stpbt` and puts `hci0` behind
`hci_vhci`. LibreEcho's kernel has its own `hci0` on the same chip
(`CONFIG_MTK_MT8163_BLUEZ_HCI`), which the fragment turns off; with both there would be two adapters.

The watchdog: the bootloader leaves it running and the kernel feeds it until user space opens
`/dev/watchdog`. Nothing in Reverbox opens it on the Echo 2nd gen, so the fragment sets no deadline for
that (`CONFIG_WATCHDOG_OPEN_TIMEOUT=0`): a start that hangs with the kernel alive is not reset, and
needs the plug. A kernel panic or oops restarts the board.

The present 6.1 build, with hotspot support, has been in daily use on two units for voice and music. An earlier build
(2026-10-25) was also checked on one of them for the light ring, the buttons and the mute (button and Home
Assistant). Not tested on this kernel yet: the hotspot, AirPlay 2, Bluetooth and the headphone jack.

## Unlock and USB

- Unlocked with amonet-radar v1.0.0 (R0rt1z2, branch `mt8163-radar`) `fastbrick`, from stock Fire OS
  6. It leaves kaeru in `expdb` and TWRP (3.7.0, `omni_radar`) in `recovery`; TWRP swaps `lk`, `tee` and
  `preloader` for decoys while it runs.
- Volume-Up at power-on boots `recovery`, Volume-Down fastboot. `recovery` is TWRP until Reverbox is installed,
  then Reverbox.
- USB is only on the internal pads, so every adb, fastboot and USB-console step means opening the
  case. A three-pin pogo dock dropped out under TWRP (port resets, descriptor failures); wires soldered
  to the pads were steady.

## Sources

- Amazon's GPL kernel source, Echo_v2_src-6.5.7.1-20251024 (the `radar` board files and defconfig).
- [EchoLocal](https://github.com/ygelfand/echolocal) (MIT): hardware facts in its code, which the daemon began as.
- [EchoMuse / emOS](https://github.com/wilbowes/EchoMuse) (MIT): microphone layout and USB gadget findings.
- EchoLocal PR #64 (vithurshanselvarajah) and EchoMuse PR #687 (wilbowes, sascha-hemi): radar ports,
  #64 open and #687 closed unmerged at the time of writing; the `MFP Gpio Mute` and speaker EQ findings are theirs.
- amonet `mt8163-radar` and R0rt1z2's TWRP device tree.
