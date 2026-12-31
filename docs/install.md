# Putting Reverbox on an Echo 2nd gen

This guide installs Reverbox on an Amazon Echo 2nd gen and connects it to Home Assistant. One program does the work:
download it, double-click, follow the instructions. The wiki has the same guide in
[English](https://github.com/kewe87/reverbox/wiki/Installation) and
[German](https://github.com/kewe87/reverbox/wiki/Installation-Deutsch).

> [!WARNING]
> **Setting up a new Echo takes soldering, and it is not yet tested on a real device.** The Echo 2nd gen has no USB
> socket outside: you open it and solder three wires. An Echo that already runs Reverbox needs no cable; it
> [updates over Wi-Fi](#updates). An Echo with TECHO5 Dot [changes over](#coming-from-techo5-dot) over Wi-Fi too,
> without a cable; that way is not yet tested on a real device either.
>
> Unlocking uses a bootloader exploit and can make the Echo permanently unusable. Opening and soldering can damage it
> too. Use one you can live without, and don't pull the power or the USB cable while anything is being written.

## Requirements

> [!IMPORTANT]
> Reverbox runs only on the 2017 **Amazon Echo 2nd gen**: model **XC56PY**, also called `radar`. It does not run on an
> Echo Dot.

- The Echo and its own power adapter. The Echo runs from it the whole time.
- A USB cable you can cut up, that carries data. A soldering iron.
- A Windows, Linux or Mac computer with an internet connection and an SSH client, which current systems include.
  Windows needs nothing else: the program fetches Python and Android's platform tools when they are missing. macOS and
  Linux need [Python](https://www.python.org/downloads/) 3.8 or newer.
- A free XDA account, for the unlock download.
- Home Assistant with the ESPHome integration. It's built in.
- Time: about 30 minutes for the installation, plus opening and soldering.

On Linux, run `sudo usermod -aG dialout $USER`, then log in again. Stop ModemManager while you install:
`sudo systemctl stop ModemManager`.

## Install with the program

1. Download `Reverbox-<version>.zip` from the [latest release](https://github.com/kewe87/reverbox/releases/latest).
2. Unpack the whole ZIP. Do not start the program from inside it.
3. On Windows, double-click `Reverbox.cmd`. If Windows asks whether to run it, confirm.
4. On macOS or Linux, open a terminal in the folder and run `sh reverbox.sh`.
5. For a new Echo, the program finds none at first. Choose **4** (set up a new Echo with the USB cable).
6. Follow the instructions on the screen. They cover the cable, the unlock and, if needed, Fire OS 6.
   [Step 1](#step-1-wire-up-usb) and [step 2](#step-2-unlock-the-echo) below show the wiring and the unlock in detail.
7. Enter the name the Echo gets in Home Assistant, and confirm or enter the Wi-Fi network.
8. When the program has finished, [add the Echo to Home Assistant](#step-5-add-it-to-home-assistant).

**Result:** the program says that the software is on the Echo, and the Home Assistant key is in the clipboard. A new
installation gets Linux 6.18 in the same run; Rescue Mode runs Linux 6.1.

To check the result, leave the Echo powered for ten minutes, switch **SSH** on in Home Assistant and start the program
again. It shows whether Rescue Mode is ready.

If something does not work, the program says what to do and where its log is. Also see
[If something goes wrong](#if-something-goes-wrong). Run the program again after any interruption: it continues from the
state of the Echo.

The program keeps the Echo's backup and keys in `backups` in its folder. Keep that folder, and keep it private. When you
download a newer version, move `backups` into the new folder.

The steps below describe the same installation by hand, for advanced users. They use
[git](https://git-scm.com/downloads), `adb` and `fastboot` from Android's
[platform tools](https://developer.android.com/tools/releases/platform-tools), and your own SSH key
(`ssh-keygen -t ed25519`). On Windows, type `python` wherever this page says `python3`.

## Step 1: Wire up USB

The Echo has no USB port on the outside. You solder a cable to three pads on the amplifier board.

1. Unplug the Echo, then open the case. [LibreEcho](https://github.com/aslater3/LibreEcho)'s disassembly guide shows how.
2. Solder the D+ wire to **TP15**.
3. Solder the D− wire to **TP14**.
4. Solder the GND wire to **TP13**.

> [!WARNING]
> Leave the cable's red 5 V wire off. The Echo is powered by its own supply.

Solder the wires. A pogo-pin dock dropped out once TWRP started. Soldered wires were steady, and they can come off
afterwards.

## Step 2: Unlock the Echo

The unlock is [amonet-radar](https://github.com/R0rt1z2/amonet/tree/mt8163-radar) v1.0.0 by R0rt1z2. It also installs
TWRP, a small recovery system.

1. Download the ZIP from
   [the XDA thread](https://xdaforums.com/t/unlock-root-twrp-unbrick-amazon-echo-2nd-gen-2017-radar.4801290/) and follow
   it.
2. Connect the USB cable to your computer.
3. Hold the **Action** button while you plug in the power. The ring turns blue, then white.
4. Run `fastbrick.ps1` on Windows, or `fastbrick.sh`, until it prints `Exploit most likely successful!`.
5. If the ring stays green for minutes, unplug the power. Plug it in again while holding **+**, to get TWRP.

**Result:** TWRP shows a white ring, and this lists the Echo as `recovery`:

```
adb devices
```

> [!NOTE]
> Holding volume down at power-on gives amonet's fastboot, with a rainbow ring.

## Step 3: Check for Fire OS 6

Reverbox needs Fire OS 6 in both slots. If your Echo already has it, go to [step 4](#step-4-install-reverbox). The dry run
in step 4 checks only the slot in use.

### Coming from Fire OS 5

An Echo still on Fire OS 5 (5.4.2.5 has been seen) needs a Fire OS 6 update first. You need an Echo 2nd gen Fire OS 6
update file named `update-kindle-radar_puffin-…`.

The one used in [techo5-dot#92](https://github.com/HuskerMinion/techo5-dot/issues/92) was Fire OS 6575.1, NS65751
build 8888, from [FTVDB](https://ftvdb.com/echo/firmware/com.amazon.radar.android.os/).

Run this from amonet's TWRP, with `<build>` replaced by your file's name. On Windows, use PowerShell and not Command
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

The fifth command switches to the other slot, so the second install fills it. After `adb reboot recovery`, wait for
TWRP before the last command.

## Step 4: Install Reverbox

Keep the wires and the power connected throughout this step.

### Back up and do a dry run

1. Optional: take a full eMMC backup from TWRP. It's about 3.9 GB and takes about 30 minutes over soldered wires. The
   installer itself backs up every partition that boots the Echo.
2. Get the installer:

   ```
   git clone https://github.com/kewe87/reverbox
   cd reverbox
   ```

3. Do a dry run:

   ```
   python3 tools/install.py --dry-run
   ```

4. Look at the line under `device` near the top.

**Result:** the line names `radar` and a Fire OS 6 version. The installer only checks for Fire OS 6, not which build.

The dry run writes nothing to the Echo. It checks it, backs it up, downloads the release and builds the boot image. It
may ask the same questions the real run does.

### Run the installer

1. Install, with your public SSH key (for example `~/.ssh/id_ed25519.pub`):

   ```
   python3 tools/install.py --ssh-key <file.pub>
   ```

2. Choose the Wi-Fi network: the one Fire OS had saved, or your network and its password. `--wifi "<network name>"`
   names another one.
3. Enter what to call the Echo in Home Assistant.
4. Wait until the installer finishes. The first start can take several minutes.

That one run puts Reverbox on the Echo with Linux 6.18, and Rescue Mode with it. You don't build anything. With Rescue Mode, the Echo
then restarts once more by itself to test it, and the installer looks for the Echo on your network, for about eight
minutes.

> [!IMPORTANT]
> If the Echo stays dark for more than five minutes, pull the power plug, hold **+** and plug it in again.

That starts Reverbox. If it was the test that left it dark, Rescue Mode stays off. If the test had not begun yet,
Reverbox makes it after this start and restarts once more.

**Result:** the installer prints the Home Assistant key, and the Wi-Fi name and password of Rescue Mode.

The release's kernels have no USB console, so the installer can't ask the Echo how the start went. It looks for the Echo
on your network for a few minutes and says whether it answers. An answer isn't a health check: see that it shows up in
Home Assistant and reacts to the wake word.

### Rescue Mode

[Rescue Mode](rescue.md) is a second, small system that lets you repair the Echo over Wi-Fi, without opening it, if
Reverbox ever fails to start. While it is there, Fire OS no longer starts until you remove it.

It is part of every install and needs the Echo to start from slot B, which the installer checks. Where it can't be set
up, the installer says why and stops before it writes anything. If it fails later, Reverbox is installed, and the
installer reports the install as incomplete and how to finish it.

The installer ends with one of these:

| What it says | What it means |
| --- | --- |
| `Rescue Mode: ready (the one set up before).` or `Rescue Mode: ready. Its test passed.` | Nothing to do. |
| `INCOMPLETE: Rescue Mode is part of the install and is not set up` | The line says why. Reverbox runs on Linux 6.1. Finish with a command the installer printed. |
| `INCOMPLETE: the test of Rescue Mode did not pass` | The Echo runs as normal, without Rescue Mode. If it is dark, pull the plug, hold **+** and plug it in again. Then finish with a command the installer printed. |
| `Rescue Mode: whether its test passed could not be seen` | The usual end: there is no USB console, so only the Echo can say. Check as below. |

In the last case, leave the Echo powered for ten minutes, switch SSH on in Home Assistant and run the command the
installer printed:

```
python3 tools/install-rescue.py check --serial <serial> --address <address>
```

`counts on it` means Rescue Mode is ready.

> [!IMPORTANT]
> Keep the `backups/<serial>/` folder, and keep it private. It's your way back, and it holds the key and the rescue
> password.

## Step 5: Add it to Home Assistant

1. Go to **Settings** > **Devices & services**. The Echo should show up under **Discovered**.
2. Click **Add** and paste the key the installer printed. It's also in `backups/<serial>/home-assistant.key`.
3. Open its ESPHome entry, click **Configure**, and turn on **Allow the device to perform Home Assistant actions**.
4. Pick a wake word on its Assist satellite.
5. Turn on the **SSH** switch on the Echo's device page. Checking, step 6 and later updates need it.

**Result:** you say the wake word, ask something and get an answer.

If the Echo does not show up, or something else is unclear, see
[Setting up in Home Assistant](https://github.com/kewe87/reverbox/wiki/Home-Assistant).

## Step 6: Check the kernel

A new installation gets Linux 6.18, on trial: the Echo keeps it once it has started well. Should it not come up,
Rescue Mode puts Linux 6.1 back. If the Echo stays dark, pull the plug and plug it in again.

Run this step only if the installer printed an `update-boot.py` command at the end:

1. Wait at least ten minutes after the installer has finished, so that Rescue Mode is ready.
2. Check that SSH is on in Home Assistant.
3. In the `reverbox` folder, run:

   ```
   python3 tools/update-boot.py --serial <serial> --address <address>
   ```

   `<serial>` is the folder name under `backups/`, `<address>` the Echo's IP address.
4. Leave the Echo powered until the command ends.

**Result:** the last lines include `Done: <serial> booted the new image healthy`.

If it does not work, see [Updating the boot image](details.md#updating-the-boot-image). Read
[Linux 6.18 and 6.1 on the Echo 2nd gen](details.md#linux-618-and-61-on-the-echo-2nd-gen) for the limits of 6.18.

The wires are your way back to fastboot and TWRP if the Echo ever won't start. Wait a few days before you close the
case.

## Giving it to someone else

Decide this before you install. A device that already runs Reverbox has to
[go back to TWRP](details.md#going-back-to-twrp-or-fire-os) first.

1. In the program, choose **4** (more), then set up for someone else. By hand, add `--for-someone-else` to the install,
   and leave out `--wifi` and `--ssh-key`.
2. Leave it powered for five minutes after installing, before you pack it.
3. **Give the new owner the rescue password.** The installer does not print it then; it says which file holds it.

Rescue Mode is set up then too. It is tested at the first start after the new owner has set the Echo up, so it restarts
once more by itself then. The Echo gets Linux 6.18 in the same run.

See [Giving it to someone else](details.md#giving-it-to-someone-else).

## Coming from TECHO5 Dot

An Echo that runs [TECHO5 Dot](https://github.com/HuskerMinion/techo5-dot) changes to Reverbox **over Wi-Fi**: no USB
cable, and you don't open it. **This way has not been tested on a real device yet.** Home Assistant alone can't do it,
as each system only takes updates signed with its own key, so you use [the program](#install-with-the-program):

1. Start it, without any switches. It finds the Echo on your network; if it does not, type the Echo's address.
2. Switch SSH on for that Echo in Home Assistant and add the key the program shows. The program tells you where.
3. Answer yes when it asks whether to set up Reverbox.

It takes about 30 minutes and the Echo restarts several times. Leave it powered. Its name, Wi-Fi, Home Assistant key and
settings stay. Before the first change the program copies what it is about to write over, and the settings, into the
`backups/<serial>/` folder on your computer. Keep that folder private. TECHO5 Dot itself stays on the Echo until the
next Reverbox update. If a run was cut short, start the program again: it carries on.

If the power fails and the Echo does not show up for five minutes afterwards, unplug it and plug it in again. If that
does not help, do it once more while holding volume up.

The program does this for TECHO5 Dot 1.0.19 to 1.0.119, on an Echo set up the way TECHO5 Dot's installer leaves it.
With anything else it says so and writes nothing.

**Last resort, with the cable.** Wire up USB ([step 1](#step-1-wire-up-usb)), switch SSH on, log in with
`ssh root@<address>` and run `to-twrp --yes`. The Echo restarts into TWRP. Then start the program, or do
[step 4](#step-4-install-reverbox) and the steps after it by hand. The installer keeps the Echo's name and Home
Assistant key; if you aren't sure which Wi-Fi network it will use, name it with `--wifi`.

## Updates

Updates come through Home Assistant's update card. They install into the spare slot, and the Echo goes back on its own
if the new one doesn't start properly or doesn't get onto your Wi-Fi. While your router is off, it keeps the new
system and checks it once the network is back.

> [!IMPORTANT]
> An update from Home Assistant replaces the system only, never the boot image, which holds the kernel.

To update the software, the kernel and Rescue Mode over Wi-Fi, start the program again and choose **1**
(update everything). It tells you how to switch SSH on.

By hand: when the notes of a release say its kernel changed, update the boot image from your computer with
`tools/update-boot.py`, over SSH. It puts Linux 6.18 on the Echo unless you add `--linux-61`. See
[Updating the boot image](details.md#updating-the-boot-image).

An update from Home Assistant doesn't update Rescue Mode. `update-boot.py` does, before it writes Linux 6.18. To renew it
without that:

1. Go [back to TWRP](details.md#going-back-to-twrp-or-fire-os).
2. Run the installer again. It offers the newer one and keeps the password.
3. Answer `y` to take it.

The answer is no otherwise, since the newer one is tested only once it has replaced the one that works. A Rescue Mode an
earlier build set up, on the older kernel, is offered to be replaced with yes as the answer.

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
| The power or the cable went while it was installing | Follow the steps below this table. |
| `INCOMPLETE: ... Rescue Mode` | The line says why. Reverbox runs without it. To try again, go back to TWRP and run the command the installer printed, or, with SSH on, the `update-boot.py` command it printed. |
| You want TWRP or Fire OS back | See [Going back](details.md#going-back-to-twrp-or-fire-os). |

After a cut during the installation:

1. Hold volume down as you plug it in, for fastboot.
2. Run `fastboot flash recovery backups/<serial>/recovery.img`.
3. Unplug it, then plug it in holding **+** for TWRP.
4. Run the installer again.

With Rescue Mode already on the Echo, you may see its Wi-Fi network instead of a dark ring; the same steps apply.

Fire OS needs Rescue Mode removed first: `python3 tools/install-rescue.py remove --serial <serial> --address <address>`.

Stuck on something else? [Open an issue](https://github.com/kewe87/reverbox/issues) and paste what the installer said.
Leave out your Wi-Fi password, the Home Assistant key, the rescue password and the serial.

## Known limitations

- A new installation with the current installer has not been tested on a device yet.
- Setting up a new Echo with the program, over the USB cable, has not been tested on a real device yet.
- Changing from TECHO5 Dot over Wi-Fi has not been tested on a real device yet.
- The first setup of a given-away Echo over Bluetooth has not been tested with Linux 6.x yet.
- Linux 6.1 and 6.18 have no USB console.

The flags and recovery are in [the details page](details.md). The board is in [hardware.md](hardware.md).
