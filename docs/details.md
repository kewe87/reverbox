# Installer details

What the [install guide](install.md) leaves out: the installer's flags, power cuts, the way back and boot image
updates. The [program](install.md#install-with-the-program) (`Reverbox.cmd`, `reverbox.sh`) runs the tools described
here for you. The commands are for advanced users.

- [What the installer does](#what-the-installer-does)
- [Installer flags](#installer-flags)
- [Giving it to someone else](#giving-it-to-someone-else)
- [Power cuts during boot](#power-cuts-during-boot)
- [Going back to TWRP or Fire OS](#going-back-to-twrp-or-fire-os)
- [Updating the boot image](#updating-the-boot-image)
- [Linux 6.18 and 6.1 on the Echo 2nd gen](#linux-618-and-61-on-the-echo-2nd-gen)
- [Changing Wi-Fi](#changing-wi-fi)
- [Further settings](#further-settings)

## What the installer does

1. Checks the device: that it is an Echo 2nd gen, Fire OS 6, `adb` as root, and a Wi-Fi network. The unit has to be in
   TWRP (from Fire OS with root `adb`: `adb reboot recovery`), because Rescue Mode can only be set up from there. It only
   checks for Fire OS 6, not which build.
2. Backs up every partition that boots the unit into `backups/<serial>/`, and checks each copy against the device. In
   TWRP it reads the real bootloader partitions, not amonet's decoys.
3. Downloads the signed release, and checks its signature and every checksum. It builds this unit's boot image from its
   own backup. No Amazon file is downloaded or published.
4. Keeps the unit's Home Assistant name and key if it has them, or makes new ones.
5. Writes the boot image to the `recovery` partition and reads it back. TWRP was there.
6. Unpacks the root filesystem into slot `a`, on the cache partition, and writes the Linux 6.18 image on trial. The
   Linux 6.1 image stays as the way back.
7. Restarts into Reverbox. The release's kernels have no USB console, so it looks for the Echo on the network. With a
   kernel of your own that has one, it waits there for a healthy start.

It also sets up [Rescue Mode](rescue.md) in `boot_b`, which is part of every install, and keeps a copy of your TWRP on
the unit, so you can get it back. Where Rescue Mode cannot be set up, the installer stops before it writes anything.

A release from before [Linux 6.18](#linux-618-and-61-on-the-echo-2nd-gen) has Linux 6.1 alone.

## Installer flags

Run it with nothing and it asks what it needs.

| Flag | What it does |
| --- | --- |
| `--dry-run` | Checks, backups, download and boot image. Writes nothing to the unit |
| `--serial <serial>` | Picks the unit, by its `adb devices` serial |
| `--name "Kitchen"` | The name in Home Assistant, for a unit that has none |
| `--wifi "<network name>"` | Joins this network instead of the one Fire OS saved |
| `--wifi-passphrase-file <file>` | Reads the `--wifi` password from a file, for scripts |
| `--ssh-key <file.pub>` | Lets this key log in once SSH is switched on. `update-boot.py` needs it |
| `--key-file <file>` | Where a new Home Assistant key is kept |
| `--for-someone-else` | See [below](#giving-it-to-someone-else) |
| `--release vX.Y.Z` | A certain release. Use the full tag |
| `--rootfs <file>` | A root filesystem you built ([building.md](building.md)) |
| `--kernel <file>` | A kernel you built |
| `--linux-61` | Stays on the release's Linux 6.1 instead of 6.18 |
| `--no-bluetooth-kernel` | Keeps the unit's own kernel, without Bluetooth |
| `--rescue` | Still accepted and changes nothing: [Rescue Mode](rescue.md) is part of every install |
| `--rescue-kernel <file>`, `--rescue-program <file>` | A Linux 6.1 kernel or a rescue program you built, for Rescue Mode, instead of the release's |
| `--wake-words <list>` | Which wake words go on a unit that has none |
| `--backups <folder>`, `--work <folder>` | Where backups and downloads go. `REVERBOX_BACKUPS` and `REVERBOX_WORK` set the same |
| `--adb <path>` | Which `adb` to use |

On Linux, the installer warns you if you aren't in the `dialout` group (`uucp` on some systems), or if ModemManager is
running. Either can keep it from seeing the unit's USB console.

On Windows, if the unit's USB console (`18d1:4ee7`) shows up under Google's ADB driver, pick **USB Serial Device** for it
in Device Manager.

## Giving it to someone else

```
python3 tools/install.py --for-someone-else
```

The backups and the install are the same. It asks for no Wi-Fi network, name or key, writes none, and clears any from an
earlier install. The first start clears anything an earlier owner left. You can't combine it with `--name`, `--wifi`,
`--wifi-passphrase-file`, `--key-file` or `--ssh-key`.

[Rescue Mode](rescue.md) is set up too. The installer does not print its password then: it is in
`backups/<serial>/rescue-password.txt`. Give it to the new owner with the Echo.

For the new owner:

1. Power it on and wait 45 seconds. The light breathes orange, then pulses teal.
2. Press any button on the device.
3. Send it the Wi-Fi details from Home Assistant or [improv-wifi.com](https://www.improv-wifi.com), over Bluetooth. Home
   Assistant then adds it with nothing to type.

An Echo without a key accepts the first Home Assistant only in the first 30 minutes after a start.

## Power cuts during boot

Each start counts as one try. The count goes back to zero once Reverbox has been up for about a minute and a half. A
power cut before that costs a try.

After five bad starts in a row, Reverbox stops trying the slots and stays in the boot image's fallback environment, with
the firewall, SSH if you saved a key, and a USB console where the kernel has one. The installer calls this state
`in rescue`. With [Rescue Mode](rescue.md) set up, that one takes over instead. The slots are usually fine. Log in over
SSH and run:

```
reverbox-retry
```

It clears the count and restarts into the slots.

A cut in the first seconds of a start can land in Fire OS instead
([techo5-dot#37](https://github.com/HuskerMinion/techo5-dot/issues/37)). The bootloader clears the request for Reverbox
on every start, and Reverbox hasn't asked again yet.

Some bootloader builds keep the request, so even an early cut comes back to Reverbox. The one from the September 2026
amonet kit (kaeru `2.0.0-g7673aa2`) is one of them. Other builds get the request they clear
([techo5-dot#101](https://github.com/HuskerMinion/techo5-dot/issues/101)). An older install picks this up with
[an updated boot image](#updating-the-boot-image).

If you land in Fire OS, you don't need to reinstall:

- Hold **+** as you plug it in.
- Or run `adb reboot recovery`, if Fire OS has `adb` over USB.

## Read-only root filesystem

Once a slot has started, `/` is read-only, as on TECHO5's Shows. The start itself writes what it has to first: program
links, the services' users, the system bus's machine id.

| What is written while it runs | Where it goes |
| --- | --- |
| `/etc/resolv.conf` (a link to `/run/resolv.conf`), logs, temporary files, sockets | RAM |
| SSH keys, Wi-Fi settings, Bluetooth pairings, time zone, add-on data, downloads | userdata (`/data`) |
| Slot states, updates into the other slot, Rescue Mode's files | the store (`/store`), which stays writable |

The running slot is read-only through the store too (`/store/techo5/slots/a` or `b`). Your own `rc.local` on userdata
can't write to `/`.

To change a file by hand until the next restart:

```
mount -o remount,bind,rw /
```

If the read-only mount fails, or userdata isn't mounted, the Echo starts anyway with `/` writable and says so in `dmesg`.

## Going back to TWRP or Fire OS

Reverbox lives where TWRP was, and asks for it on every start. So holding **+** at power-on starts Reverbox, not TWRP.
Flashing Fire OS again changes neither.

**While Reverbox runs.** Switch SSH on in Home Assistant. It needs a key, for example from `--ssh-key`. Log in with
`ssh root@<address>`, then:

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

Without Rescue Mode, `to-android` in the boot image's fallback environment starts Fire OS, and it stays there until you
run `adb reboot recovery`. Only do this if Fire OS has `adb` over USB, or you may not get back. Keep it off your network
too, because an update can close the hole the unlock uses.

**From amonet's fastboot.** Hold volume down as you plug it in. With your `backups/<serial>/` folder:

```
fastboot -s <serial> flash recovery backups/<serial>/recovery.img
fastboot -s <serial> flash misc backups/<serial>/misc.img
fastboot -s <serial> reboot
```

The first puts TWRP back. The second puts back the old boot setting, so the unit stops going straight to recovery. Then
hold **+** at power-on for TWRP, or power on normally for Fire OS.

> [!WARNING]
> Don't flash Fire OS 5 or an older amonet onto an unlocked unit to go back. It can hard-brick it.

## Updating the boot image

Home Assistant updates carry the root filesystem only. The boot image holds the kernel and the fallback environment, and
it's built from your unit's own backup. You update it from a computer, over SSH and your Wi-Fi: no USB cable, and the
Echo stays closed.

1. Switch SSH on in Home Assistant, with a key set. A key with a passphrase has to be loaded with `ssh-add`.
2. Get the current tools (`git pull`).
3. Run:

   ```
   python3 tools/update-boot.py --serial <serial> --address <address>
   ```

By default this puts [Linux 6.18](#linux-618-and-61-on-the-echo-2nd-gen) on the Echo, whichever kernel it runs now. Add
`--linux-61` for Linux 6.1.

**Result:** `Done: <serial> booted the new image healthy; it is now the unit's linux.img.`

It needs the `backups/<serial>/` folder from the install. If that's gone or on another computer, take a fresh set over SSH
first:

```
python3 tools/backup.py --serial <serial> --address <address>
```

It gets TWRP from the copy kept on the unit. `--boot-only` copies only what `update-boot.py` reads.

Before it writes Linux 6.18, `update-boot.py` sets up [Rescue Mode](rescue.md) or brings it up to date, and tests it on
the Echo. That restarts the unit and takes about 8 minutes; leave it powered. If the test does not pass, Linux 6.18 is not
written and the Echo keeps the kernel it had. Then it writes the new image, restarts the unit and waits for a healthy
start. It has no `--dry-run`.

### If the new image does not come up

A unit with Rescue Mode puts the last good image back by itself.

> [!WARNING]
> A start counts as healthy without a check of the Wi-Fi connection. A later problem is not undone by itself.

An Echo that has lost its network gets the new one [over Bluetooth](#changing-wi-fi). If that does not work, use
fastboot:

1. Hold volume down while powering on.
2. Run `fastboot flash recovery backups/<serial>/recovery.img`.
3. Unplug it, then plug it in while holding **+** to start TWRP.
4. [Run the installer](#what-the-installer-does) again, with `--wifi "<network name>"` for the new network.

The installer puts Linux 6.18 on it again. (`back-to-linux.sh` would bring the old image back.)

A unit without Rescue Mode can still be reached if the new image gets as far as its fallback environment. Log in over
SSH, or on the USB console where the kernel has one. If that is not possible:

1. Hold volume down while powering on, for fastboot.
2. Run `fastboot flash recovery backups/<serial>/recovery.img`.
3. Unplug it, then plug it in while holding **+** to start TWRP.
4. Run `adb shell sh /cache/techo5/back-to-linux.sh`.

You're back on the last image that started healthy.

## Changing from TECHO5 Dot over Wi-Fi

What the program does ([Coming from TECHO5 Dot](install.md#coming-from-techo5-dot) is the guide; not yet tested on a
real device). The signature check on updates does not apply to what root does over SSH, so no cable is needed.

1. It reads only: the TECHO5 Dot release (1.0.19 to 1.0.119), the partitions, the loader's slot (`_b`), and whether the
   image in p12 is TECHO5 Dot's own build for this board and the one its store keeps as `linux.img`.
2. It saves to your computer: the partitions (as `backup.py` does), p12 itself, the settings and the spare slot.
3. The Reverbox root filesystem goes into the spare slot with TECHO5 Dot's own `slotctl`, on trial. TECHO5 Dot's kernel
   starts it, and goes back to TECHO5 Dot when it does not become healthy.
4. Rescue Mode goes into boot_b (p11) and is tested.
5. Linux 6.18 goes into p12 with `update-boot.py`. When it does not come up, or the power goes while it is written,
   Rescue Mode puts TECHO5 Dot's kernel back.

A mark in the store (`/store/techo5/reverbox-switch`) says that the change has begun, so the next run carries on where
one was cut short. An older TECHO5 Dot boot image leaves a short moment at each start, before it has written the message
for the loader, in which a power cut leads to what is in boot_b. Volume up at power-on leads out, as it does on TECHO5
Dot without any of this.

## Linux 6.18 and 6.1 on the Echo 2nd gen

**Reverbox: Linux 6.18; Rescue Mode: Linux 6.1.** Both are Reverbox's own builds, based on
[LibreEcho](https://github.com/aslater3/LibreEcho-Linux)'s kernel and kernel.org's stable trees. Linux 6.1 is also the way
back.

A new installation gets Linux 6.18 in the same run, on trial: should it not start well, Rescue Mode puts 6.1 back. An
Echo installed earlier gets 6.18 over Wi-Fi, with SSH switched on. That needs no USB cable:

```
python3 tools/install.py                                                        # a new install: Linux 6.18
python3 tools/update-boot.py --serial <serial> --address <address>              # an Echo installed earlier: to 6.18
python3 tools/update-boot.py --serial <serial> --address <address> --linux-61   # back to Linux 6.1
```

`update-boot.py` needs a key on the Echo (`--ssh-key` at the installation, or the action in Home Assistant). It also
moves an Echo that is still on Linux 3.18. An update from Home Assistant never changes the kernel.
[Updating the boot image](#updating-the-boot-image) says what the command does.

[Rescue Mode](rescue.md) is part of every change to 6.18, and itself stays on Linux 6.1.

### Tested on devices

- Linux 6.18 runs on two units in daily use, including one 24-hour test without errors.
- The change with `update-boot.py` over Wi-Fi, with setup and test of Rescue Mode, worked on two units.

### Known limitations

- With Linux 6.18, the Echo cannot open its own hotspot, which it uses on networks with a sign-in page, as in hotels.
- A start counts as healthy without a check of the Wi-Fi connection. After that, a later problem is not undone by itself.
- There is no USB console, with 6.18 or 6.1.
- Changing the Wi-Fi [over Bluetooth](#changing-wi-fi) has not been tested with Linux 6.18 yet.
- AirPlay 2 and Bluetooth music have not been tested with Linux 6.x yet.
- The headphone jack has not been tested with Linux 6.x yet.
- The hotspot has not been tested with Linux 6.1 yet.

More is in [hardware.md](hardware.md#linux-618-and-61).

## Changing Wi-Fi

Hold the mute button for five seconds and send the new network over Bluetooth with Improv. Over SSH, `wifi-set` on the
unit changes it too:

```
wifi-set "MyNetwork" "passphrase"
```

With a kernel that has a USB console (not the release's), a computer can do it over USB:

```
python3 tools/set-wifi.py --serial <serial> --ssid "MyNetwork"
```

`--forget` in place of the network goes back to the one Fire OS saved, with either command.

## Further settings

Reverbox took over TECHO5's settings. TECHO5's guide
[Setting it up](https://github.com/HuskerMinion/techo5/blob/main/docs/setup.md) describes them; where it says TECHO5,
read Reverbox.
