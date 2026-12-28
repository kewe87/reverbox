# Putting Reverbox on an Echo 2nd gen

This page is for the 2017 Echo: model **XC56PY**, also called `radar`. It isn't an Echo Dot.

The USB connection is inside the case, so you open it and solder three wires. It has been tested on two units so
far.

One warning first. Unlocking uses a bootloader exploit, and it can brick the Echo. Opening it and soldering
can damage it too. Use one you can live without, and don't pull the power or the USB cable while anything is
being written.

## What you'll need

- The Echo and its own power adapter. The Echo runs from it the whole time.
- A USB cable you can cut up, that carries data. A soldering iron.
- A Windows, Linux or Mac computer with Python 3, git and `adb`.
  [Getting started](https://github.com/HuskerMinion/techo5/blob/main/docs/getting-started.md#set-up-your-computer-once)
  shows how to set it up. On Linux, run `sudo usermod -aG dialout $USER`, log in again, and stop
  ModemManager while you install: `sudo systemctl stop ModemManager`.
- A free XDA account, for the unlock download.
- Home Assistant with the ESPHome integration. It's built in.

On Windows, type `python` wherever this page says `python3`.

## Step 1: Wire up USB

1. Unplug the Echo, then open the case. [LibreEcho](https://github.com/aslater3/LibreEcho)'s disassembly guide shows how.
2. Find the USB pads on the amplifier board: **TP15** is D+, **TP14** is D− and **TP13** is GND.
3. Solder a short wire from your USB cable to each of the three.

**Leave the cable's red 5 V wire off.** The Echo is powered by its own supply.

Solder the wires. A pogo-pin dock dropped out once TWRP started. Soldered wires were steady, and they can
come off afterwards.

## Step 2: Unlock it

The unlock isn't my work. It's [amonet-radar](https://github.com/R0rt1z2/amonet/tree/mt8163-radar) v1.0.0 by
R0rt1z2. Download the ZIP from
[the XDA thread](https://xdaforums.com/t/unlock-root-twrp-unbrick-amazon-echo-2nd-gen-2017-radar.4801290/)
and follow it.

1. Hold the **Action** button while you plug in the power. The ring turns blue, then white.
2. Run `fastbrick.ps1` on Windows, or `fastbrick.sh`, until it prints `Exploit most likely successful!`.
3. If the ring stays green for minutes, unplug the power. Plug it in again while holding **+**, to get TWRP.

TWRP shows a white ring. Check that your computer sees the Echo:

```
adb devices
```

It should be listed as `recovery`.

Holding volume down at power-on gives amonet's fastboot, with a rainbow ring.

## Step 3: Make sure it's on Fire OS 6

Reverbox needs Fire OS 6 in both slots. If your Echo already has it, go to
[step 4](#step-4-install-reverbox). The dry run in step 4 checks only the slot in use.

### Coming from Fire OS 5

An Echo still on Fire OS 5 (we've seen 5.4.2.5) needs a Fire OS 6 update first. Get an Echo 2nd gen Fire OS
6 update file named `update-kindle-radar_puffin-…`.

The one used in [techo5-dot#92](https://github.com/HuskerMinion/techo5-dot/issues/92) was Fire OS 6575.1,
NS65751 build 8888, from [FTVDB](https://ftvdb.com/echo/firmware/com.amazon.radar.android.os/). Thanks
@PhagoZ.

From amonet's TWRP, with `<build>` replaced by your file's name. On Windows, use PowerShell and not Command
Prompt:

```
adb shell twrp wipe cache
adb shell twrp wipe data
adb push update-kindle-radar_puffin-<build>.bin /sdcard/update.zip
adb shell twrp install /sdcard/update.zip
adb shell 's=$(bcbtool get_active); case $s in a) bcbtool set_active b;; b) bcbtool set_active a;; esac'
adb reboot recovery
adb shell twrp install /sdcard/update.zip
```

The fifth command switches to the other slot, so the second install fills it. After `adb reboot recovery`,
wait for TWRP before the last command.

## Step 4: Install Reverbox

A full eMMC backup from TWRP is worth taking first. It's about 3.9 GB and takes about 30 minutes over
soldered wires. The installer itself backs up every partition that boots the Echo.

Get the installer and do a dry run:

```
git clone https://github.com/kewe87/reverbox
cd reverbox
python3 tools/install.py --dry-run
```

The dry run writes nothing to the Echo. It checks it, backs it up, downloads the release and builds the boot
image. It may ask the same questions the real run does.

Look at the line under `device` near the top. It should name `radar` and a Fire OS 6 version. The installer
only checks for Fire OS 6, not which build.

Then install:

```
python3 tools/install.py
```

That one run puts Reverbox on the Echo, and Rescue Mode with it. You don't build anything. Along the way it
asks:

- whether to join the Wi-Fi network Fire OS had saved, or for your network and its password. `--wifi
  "<network name>"` names another one.
- what to call the Echo in Home Assistant.

Add `--ssh-key <file.pub>` if you want to log in over SSH later.

[Rescue Mode](rescue.md) is a second, small system that lets you repair the Echo over Wi-Fi, without
opening it, if Reverbox ever fails to start. While it is there, Fire OS no longer starts until you remove it. It
is part of every install. It needs the Echo to start from slot B, which the installer checks; where it can't be
set up, the installer says why and stops before it writes anything. If it fails later, Reverbox is installed, and
the installer reports the install as incomplete and how to finish it.

**Keep the power and the wires connected until it finishes.** The first start can take several minutes. With
Rescue Mode, the Echo then restarts once more by itself to test it, and the installer looks for the Echo on your
network, for about eight minutes. **If the Echo stays dark for more than five minutes, pull the power plug, hold
\+ and plug it in again.** That starts Reverbox. If it was the test that left it dark, Rescue Mode stays off. If
the test had not begun yet, Reverbox makes it after this start and restarts once more.

At the end it prints the Home Assistant key, and for Rescue Mode the name of its Wi-Fi network and its
password.

The Linux 6.1 kernel has no USB console, so the installer can't ask the Echo how the start went. It looks for
the Echo on your network for a few minutes and says whether it answers. An answer isn't a health check: see
that it shows up in Home Assistant and reacts to the wake word.

For Rescue Mode, the installer ends with one of these:

| What it says | What it means |
| --- | --- |
| `Rescue Mode: ready (the one set up before).` | It was there already and has passed its test. Nothing to do. |
| `INCOMPLETE: Rescue Mode is part of the install and is not set up` | The line says why. Reverbox runs on Linux 6.1. Finish with a command the installer printed. |
| `INCOMPLETE: the test of Rescue Mode did not pass` | The Echo runs as normal, without Rescue Mode. If it is dark, pull the plug, hold **+** and plug it in again. Then finish with a command the installer printed. |
| `Rescue Mode: whether its test passed could not be seen` | The usual end: Linux 6.1 has no USB console, so only the Echo can say. Check as below. |

In the last case, check later: switch SSH on in Home Assistant, with a key set (`--ssh-key` at install), and run
the command the installer printed. It is this one:

```
python3 tools/install-rescue.py check --serial <serial> --address <address>
```

`counts on it` means Rescue Mode is ready.

**Keep the `backups/<serial>/` folder.** It's your way back, and it holds the key and the Rescue Mode password.
Keep it private.

A new install runs Reverbox's own build of Linux 6.1. Once Rescue Mode is ready, switch SSH on, with a key set, and
move the Echo to Linux 6.18:

```
python3 tools/update-boot.py --serial <serial> --address <address>
```

Read [Linux 6.18 and 6.1 on the Echo 2nd gen](details.md#linux-618-and-61-on-the-echo-2nd-gen) first: on 6.18 the Echo
cannot open its own setup hotspot.

## Step 5: Add it to Home Assistant

1. Go to Settings → Devices & services. The Echo should show up under Discovered.
2. Click **Add** and paste the key the installer printed. It's also in
   `backups/<serial>/home-assistant.key`.
3. Open its ESPHome entry, click **Configure**, and turn on **Allow the device to perform Home Assistant
   actions**.
4. Pick a wake word on its Assist satellite.

Now say the wake word and ask it something. The rest is in
[Setting it up](https://github.com/HuskerMinion/techo5/blob/main/docs/setup.md). That is TECHO5's guide: Reverbox
took over TECHO5's settings, so where it says TECHO5, read Reverbox.

Once it works, you can close the case. I'd wait a few days: the wires are your way back to fastboot and TWRP
if it ever won't start.

Giving it away? Add `--for-someone-else` to the install, and leave out `--wifi` and `--ssh-key`. See
[Giving it to someone else](details.md#giving-it-to-someone-else). Rescue Mode is set up then too: **give the
new owner its password**, which the installer does not print then; it says which file holds it. It is tested at
the first start after the new owner has set the Echo up, so it restarts once more by itself then. Leave it
powered for five minutes after installing, before you pack it. Decide this before you install. A device that
already runs Reverbox has to [go back to TWRP](details.md#going-back-to-twrp-or-fire-os) first.

## Coming from TECHO5 Dot

An Echo that runs [TECHO5 Dot](https://github.com/HuskerMinion/techo5-dot) can't change to Reverbox through
Home Assistant: each only takes updates signed with its own key. You install Reverbox from your computer, and
you need the USB wires again.

1. Wire up USB ([step 1](#step-1-wire-up-usb)).
2. Switch SSH on in Home Assistant, log in with `ssh root@<address>`, and run `to-twrp --yes`. The Echo
   restarts into TWRP, and `adb devices` shows `recovery`.
3. Do [step 4](#step-4-install-reverbox). If you still have the `backups/<serial>/` folder from your first
   install, point the installer at it with `--backups <folder that holds it>`.

The installer keeps the Echo's name and Home Assistant key. If you aren't sure which Wi-Fi network it will
use, name it with `--wifi`. This way over hasn't been tried on a unit yet.

## Updates

Updates come through Home Assistant's update card. They install into the spare slot, and the Echo goes back
on its own if the new one doesn't start properly.

**An update from Home Assistant replaces the system only, never the boot image,** which holds the kernel. When
the notes of a release say its kernel changed, update the boot image from your computer with
`tools/update-boot.py`, over SSH. It puts Linux 6.18 on the Echo unless you add `--linux-61`. See
[Updating the boot image](details.md#updating-the-boot-image).

An update from Home Assistant doesn't update Rescue Mode. `update-boot.py` does, before it writes Linux 6.18.
Without that, to renew it, go [back to TWRP](details.md#going-back-to-twrp-or-fire-os)
and run the installer again: it offers the newer one and keeps the password. Answer `y` to take it: the answer is
no otherwise, since the newer one is tested only once it has replaced the one that works. A Rescue Mode an earlier
build set up, on the older kernel, is offered to be replaced with yes as the answer.

## If something goes wrong

| What you see | What to do |
| --- | --- |
| `no Echo is connected over adb` | Check the three wires. In TWRP, `adb devices` should say `recovery`. |
| `needs Fire OS 6 there first` | Do [Coming from Fire OS 5](#coming-from-fire-os-5). |
| A backup copy `does not match the device` | Check the soldering and the cable, then run it again. |
| `partition reads back ..., wanted ...` | Don't unplug. Your TWRP backup is at the path it prints. Ask in the issues. |
| The installer says it `is in rescue` | Run `reverbox-retry` over SSH, or on the USB console where the kernel has one. See [Power cuts during boot](details.md#power-cuts-during-boot). |
| You see no USB console | Neither Linux 6.1 nor 6.18 has one. Wait a few minutes and look in Home Assistant. |
| Home Assistant doesn't find it | Add the ESPHome integration by hand: the Echo's address, port 6053 and the key. |
| It came up in Fire OS | Hold **+** as you plug it in. No reinstall needed. If the power or the cable went while it was installing, see that row below. |
| It stays dark for more than five minutes after installing | Pull the power plug, hold **+** and plug it in again. |
| The power or the cable went while it was installing | Hold volume down as you plug it in, for fastboot, and run `fastboot flash recovery backups/<serial>/recovery.img`. Unplug it, plug it in holding **+** for TWRP, and run the installer again. With Rescue Mode already on the Echo, you may see its Wi-Fi network instead of a dark ring; the same steps apply. |
| `INCOMPLETE: ... Rescue Mode` | The line says why. Reverbox runs without it. To try again, go back to TWRP and run the command the installer printed, or, with SSH on, the `update-boot.py` command it printed. |
| You want TWRP or Fire OS back | See [Going back](details.md#going-back-to-twrp-or-fire-os). Fire OS needs Rescue Mode removed first: `python3 tools/install-rescue.py remove --serial <serial> --address <address>`. |

Stuck on something else? Open an issue and paste what the installer said. Leave out your Wi-Fi password, the
Home Assistant key, the Rescue Mode password and the serial.

The flags and recovery are in [the details page](details.md). The board is in [hardware.md](hardware.md).
