# Installer details

What the [install guide](install.md) leaves out: the installer's flags, power cuts, the way back and boot image
updates.

- [What the installer does](#what-the-installer-does)
- [Installer flags](#installer-flags)
- [Giving it to someone else](#giving-it-to-someone-else)
- [Power cuts during boot](#power-cuts-during-boot)
- [Going back to TWRP or Fire OS](#going-back-to-twrp-or-fire-os)
- [Updating the boot image](#updating-the-boot-image)
- [Linux 6.18 and 6.1 on the Echo 2nd gen](#linux-618-and-61-on-the-echo-2nd-gen)
- [Changing Wi-Fi](#changing-wi-fi)

## What the installer does

1. Checks the device: that it is an Echo 2nd gen, Fire OS 6, `adb` as root, and a Wi-Fi network. The unit has to
   be in TWRP (from Fire OS with root `adb`: `adb reboot recovery`), because Rescue Mode can only be set up from
   there. It only checks for Fire OS 6, not which build.
2. Backs up every partition that boots the unit into `backups/<serial>/`, and checks each copy against the
   device. In TWRP it reads the real bootloader partitions, not amonet's decoys.
3. Downloads the signed release, and checks its signature and every checksum. It builds this unit's boot
   image from its own backup. No Amazon file is downloaded or published.
4. Keeps the unit's Home Assistant name and key if it has them, or makes new ones.
5. Writes the boot image to the `recovery` partition and reads it back. TWRP was there.
6. Unpacks the root filesystem into slot `a`, on the cache partition.
7. Restarts into Reverbox. The release's kernel has no USB console, so it looks for the Echo on the network.
   With a kernel of your own that has one, it waits there for a healthy start.

It also sets up [Rescue Mode](rescue.md) in `boot_b`, which is part of every install, and keeps a copy of your TWRP
on the unit, so you can get it back. Where Rescue Mode cannot be set up, the installer stops before it writes
anything.

A new install runs Linux 6.1. [Move it to Linux 6.18](#linux-618-and-61-on-the-echo-2nd-gen) afterwards.

## Installer flags

Run it with nothing and it asks what it needs.

| Flag | What it does |
| --- | --- |
| `--dry-run` | Checks, backups, download and boot image. Writes nothing to the unit |
| `--serial <serial>` | Picks the unit, by its `adb devices` serial |
| `--name "Kitchen"` | The name in Home Assistant, for a unit that has none |
| `--wifi "<network name>"` | Joins this network instead of the one Fire OS saved |
| `--wifi-passphrase-file <file>` | Reads the `--wifi` password from a file, for scripts |
| `--ssh-key <file.pub>` | Lets this key log in once SSH is switched on |
| `--key-file <file>` | Where a new Home Assistant key is kept |
| `--for-someone-else` | See [below](#giving-it-to-someone-else) |
| `--release vX.Y.Z` | A certain release. Use the full tag |
| `--rootfs <file>` | A root filesystem you built ([building.md](building.md)) |
| `--kernel <file>` | A kernel you built |
| `--no-bluetooth-kernel` | Keeps the unit's own kernel, without Bluetooth |
| `--rescue` | Still accepted and changes nothing: [Rescue Mode](rescue.md) is part of every install |
| `--rescue-kernel <file>`, `--rescue-program <file>` | A Linux 6.1 kernel or a rescue program you built, for Rescue Mode, instead of the release's |
| `--wake-words <list>` | Which wake words go on a unit that has none |
| `--backups <folder>`, `--work <folder>` | Where backups and downloads go. `REVERBOX_BACKUPS` and `REVERBOX_WORK` set the same |
| `--adb <path>` | Which `adb` to use |

On Linux, the installer warns you if you aren't in the `dialout` group (`uucp` on some systems), or if
ModemManager is running. Either can keep it from seeing the unit's USB console.

On Windows, if the unit's USB console (`18d1:4ee7`) shows up under Google's ADB driver, pick **USB Serial
Device** for it in Device Manager.

## Giving it to someone else

```
python3 tools/install.py --for-someone-else
```

The backups and the install are the same. It asks for no Wi-Fi network, name or key, writes none, and clears
any from an earlier install. The first start clears anything an earlier owner left. You can't combine it
with `--name`, `--wifi`, `--wifi-passphrase-file`, `--key-file` or `--ssh-key`.

[Rescue Mode](rescue.md) is set up too. The installer does not print its password then: it is in
`backups/<serial>/rescue-password.txt`. Give it to the new owner with the Echo.

For the new owner:

1. Power it on and wait 45 seconds. The light breathes orange, then pulses teal.
2. Press any button on the device.
3. Send it the Wi-Fi details from Home Assistant or [improv-wifi.com](https://www.improv-wifi.com), over
   Bluetooth. Home Assistant then adds it with nothing to type.

## Power cuts during boot

Each start counts as one try. The count goes back to zero once Reverbox has been up for about a minute and a
half. A power cut before that costs a try.

After five bad starts in a row, Reverbox stops trying the slots and stays in the boot image's rescue
environment, with the firewall, SSH if you saved a key, and a USB console where the kernel has one. With
[Rescue Mode](rescue.md) set up, that one takes over instead. The slots are usually fine. Log in over SSH and
run:

```
reverbox-retry
```

It clears the count and restarts into the slots.

A cut in the first seconds of a start can land in Fire OS instead
([techo5-dot#37](https://github.com/HuskerMinion/techo5-dot/issues/37)). The bootloader clears the request for
Reverbox on every start, and Reverbox hasn't asked again yet.

Some bootloader builds keep the request, so even an early cut comes back to Reverbox. The one from the September
2026 amonet kit (kaeru `2.0.0-g7673aa2`) is one of them. Other builds get the request they clear
([techo5-dot#101](https://github.com/HuskerMinion/techo5-dot/issues/101)). An older install picks this up with
[an updated boot image](#updating-the-boot-image).

If you land in Fire OS, you don't need to reinstall:

- Hold **+** as you plug it in.
- Or run `adb reboot recovery`, if Fire OS has `adb` over USB.

## Going back to TWRP or Fire OS

Reverbox lives where TWRP was, and asks for it on every start. So holding **+** at power-on starts Reverbox, not
TWRP. Flashing Fire OS again changes neither.

**While Reverbox runs.** Switch SSH on in Home Assistant. It needs a key, for example from `--ssh-key`. Log in
with `ssh root@<address>`, then:

```
to-twrp --yes
```

It puts your own TWRP back and restarts into it. To return to Reverbox from TWRP:

```
adb shell sh /cache/techo5/back-to-linux.sh
```

**Fire OS.** With Rescue Mode set up, Fire OS does not start until you remove it, from the running system:

```
python3 tools/install-rescue.py remove --serial <serial> --address <address>
```

Without Rescue Mode, `to-android` in the boot image's rescue environment starts Fire OS, and it stays there
until you run `adb reboot recovery`. Only do this if Fire OS has `adb` over USB, or you may not get back. Keep it
off your network too, because an update can close the hole the unlock uses.

**From amonet's fastboot.** Hold volume down as you plug it in. With your `backups/<serial>/` folder:

```
fastboot -s <serial> flash recovery backups/<serial>/recovery.img
fastboot -s <serial> flash misc backups/<serial>/misc.img
fastboot -s <serial> reboot
```

The first puts TWRP back. The second puts back the old boot setting, so the unit stops going straight to
recovery. Then hold **+** at power-on for TWRP, or power on normally for Fire OS.

**Don't flash Fire OS 5 or an older amonet** onto an unlocked unit to go back. It can hard-brick it.

## Updating the boot image

Home Assistant updates carry the root filesystem only. The boot image holds the kernel and the boot image's
rescue environment, and it's built from your unit's own backup. You update it from a computer, over SSH and your
Wi-Fi: no USB cable, and the Echo stays closed.

Switch SSH on in Home Assistant, with a key set. Then:

```
python3 tools/update-boot.py --serial <serial> --address <address>
```

By default this puts [Linux 6.18](#linux-618-and-61-on-the-echo-2nd-gen) on the Echo, whichever kernel it runs now.
Add `--linux-61` for Linux 6.1. Get the current tools first (`git pull`).

It needs the `backups/<serial>/` folder from the install. If that's gone or on another computer, take a
fresh set over SSH first:

```
python3 tools/backup.py --serial <serial> --address <address>
```

It gets TWRP from the copy kept on the unit. `--boot-only` copies only what `update-boot.py` reads.

Before it writes Linux 6.18, `update-boot.py` sets up [Rescue Mode](rescue.md) or brings it up to date, and tests it
on the Echo. That restarts the unit and takes about 8 minutes; leave it powered. If the test does not pass, Linux 6.18
is not written and the Echo keeps the kernel it had. Then it writes the new image, restarts the unit and waits for a
healthy start. It has no `--dry-run`.

If the new image doesn't come up, a unit with Rescue Mode puts the last good image back by itself. A start counts as
healthy without a check of the Wi-Fi connection, though: a later problem is not undone by itself.

An Echo that has lost its network gets the new one [over Bluetooth](#changing-wi-fi), which has not been tried on Linux
6.18 yet. If that does not work, use fastboot: hold volume down while powering on, run
`fastboot flash recovery backups/<serial>/recovery.img`, unplug it, plug it in while holding **+** to start TWRP, and
[run the installer](#what-the-installer-does) again, with `--wifi "<network name>"` for the new network. That puts it
back on Linux 6.1. (`back-to-linux.sh` would bring the 6.18 image back.)

On a unit without Rescue Mode, if a new image doesn't come up:

- If it gets as far as the boot image's rescue environment, reach it over SSH, or on the USB console where the
  kernel has one.
- If not, hold volume down while powering on, for fastboot. Run
  `fastboot flash recovery backups/<serial>/recovery.img`, unplug it, plug it in while holding **+** to start
  TWRP, then run `adb shell sh /cache/techo5/back-to-linux.sh`. You're back on the last image that started
  healthy.

## Linux 6.18 and 6.1 on the Echo 2nd gen

A new install starts on Linux 6.1, Reverbox's own build, based on
[LibreEcho](https://github.com/aslater3/LibreEcho-Linux)'s. Then you move it to Linux 6.18, once, from a computer on
the same network, with SSH switched on. That needs no USB cable:

```
python3 tools/install.py                                                        # a new install: Linux 6.1
python3 tools/update-boot.py --serial <serial> --address <address>              # to Linux 6.18
python3 tools/update-boot.py --serial <serial> --address <address> --linux-61   # back to Linux 6.1
```

The second command also moves an Echo that is still on Linux 3.18. An update from Home Assistant never changes the
kernel. [Updating the boot image](#updating-the-boot-image) says what the command does.

[Rescue Mode](rescue.md) is part of the change to 6.18, and itself stays on Linux 6.1.

Known limits of Linux 6.18:

- The Echo cannot open its own hotspot, which it uses on networks with a sign-in page, as in hotels. A network at home
  is changed [over Bluetooth](#changing-wi-fi); that has not been tried on 6.18 yet.
- A start counts as healthy without a check of the Wi-Fi connection. After that, a later problem is not undone by
  itself.
- There is no USB console, as on Linux 6.1.

On two units, 6.1 with hotspot support is in daily use for voice and music. The hotspot, AirPlay 2 and
Bluetooth have not been tried on 6.1 yet, nor has the headphone jack. More is
in [hardware.md](hardware.md#linux-61-the-default).

## Changing Wi-Fi

Hold the mute button for five seconds and send the new network over Bluetooth with Improv. Over SSH, `wifi-set`
on the unit changes it too:

```
wifi-set "MyNetwork" "passphrase"
```

With a kernel that has a USB console (not the release's), a computer can do it over USB:

```
python3 tools/set-wifi.py --serial <serial> --ssid "MyNetwork"
```

`--forget` in place of the network goes back to the one Fire OS saved, with either command.
