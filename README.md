<p align="center">
  <img src="docs/images/banner.png" alt="Reverbox: open-source voice for the Echo you already own. Built for Home Assistant." width="860">
</p>

<p align="center">
  <img src="images/flag-gb.svg" alt="English" height="18"> &nbsp; <a href="README.de.md"><img src="images/flag-de.svg" alt="Deutsch" height="18"></a>
</p>

<p align="center">
  <a href="https://github.com/kewe87/reverbox/releases"><img alt="Release" src="https://img.shields.io/github/v/release/kewe87/reverbox?include_prereleases&label=release&color=DE8F3C&labelColor=0F2A2C"></a>
  <img alt="Status: stable" src="https://img.shields.io/badge/status-stable-DE8F3C?labelColor=0F2A2C">
  <img alt="Devices: Echo 2nd gen, Echo Show 5 1st and 2nd gen, Echo Show 8 2nd gen, Android tablets" src="https://img.shields.io/badge/devices-Echo%202nd%20gen%20%7C%20Show%205%201st%20%26%202nd%20gen%20%7C%20Show%208%202nd%20gen%20%7C%20Android%20tablets-DE8F3C?labelColor=0F2A2C">
  <a href="LICENSE"><img alt="License: MIT" src="https://img.shields.io/badge/license-MIT-DE8F3C?labelColor=0F2A2C"></a>
</p>

<p align="center">
  <a href="#getting-started">Getting started</a> ·
  <a href="#what-you-get">What you get</a> ·
  <a href="#status">Status</a> ·
  <a href="#what-comes-from-where">What comes from where</a> ·
  <a href="CHANGELOG.md">Changelog</a> ·
  <a href="#license">License</a>
</p>

---

**Reverbox: the independent operating system for Echo devices. The best free building blocks, kept current, secured
and closely connected to [Home Assistant](https://www.home-assistant.io).**

It replaces Fire OS and Alexa with a small Linux system. Your Echo becomes a voice satellite and music player, and an
Echo Show also shows your dashboard.

| Device | State |
|---|---|
| Echo 2nd gen (2017, model **XC56PY**) | Released |
| Echo Show 8 2nd gen | Released; [installer](docs/install-show.md) not yet tested on a device |
| Echo Show 5 2nd gen | Released; [installer](docs/install-show.md) not yet tested on a device |
| Echo Show 5 1st gen | Released; [set up with the program](docs/install-show.md#install-on-a-show-5-1st-gen), tested on one device |
| Android tablet (ARM, Android 7.1 or later) | [An app](docs/install-tablet.md) attached to each release, installed over `adb`; Android stays |

Other Echo devices are not supported. Reverbox is for people who run Home Assistant.

> [!WARNING]
> **Setting up a new Echo 2nd gen takes soldering, and it is not yet tested on a real device.** It has no USB socket
> outside, so you open it and solder three wires to it. The unlock uses a bootloader exploit and can leave the speaker
> permanently unusable. Only use a device you can afford to lose. An Echo that already runs Reverbox updates over Wi-Fi.
> An Echo with [TECHO5 Dot](docs/install.md#coming-from-techo5-dot) changes to Reverbox over Wi-Fi.

## Requirements

The table is for the Echo 2nd gen. What you need for an **Echo Show 5 or 8** is in the
[guide for the Echo Shows](docs/install-show.md); those need no soldering.

| | |
|---|---|
| **Echo** | Amazon Echo 2nd gen with its power adapter, on Fire OS 6 (the guide shows how to update from Fire OS 5) |
| **Tools** | For a new Echo: soldering iron, a USB cable with data wires that you can cut open |
| **Computer** | Windows, macOS or Linux, with internet and an SSH client (part of current systems). macOS and Linux also need Python 3.8 or newer |
| **Accounts** | A free XDA account for the unlock download |
| **Smart home** | A running Home Assistant with the ESPHome integration (built in) |
| **Time** | Several waits of up to about ten minutes each, plus about 30 minutes for the optional full backup, plus opening and soldering |

## Getting started

One program sets up a new Echo 2nd gen, updates it and reinstalls it. Download, unpack, double-click. The Echo Shows
have their own installers in the same download: [Putting Reverbox on an Echo Show](docs/install-show.md).

1. Download `Reverbox-<version>.zip` from the [latest release](https://github.com/kewe87/reverbox/releases/latest).
2. Unpack the whole ZIP.
3. Start the program:
   - Windows: double-click `Reverbox.cmd`.
   - macOS and Linux: open a terminal in the folder and run `sh reverbox.sh`.
4. Follow the instructions on the screen. For a new Echo, they cover the cable, the unlock and the installation. An
   Echo with TECHO5 Dot needs neither cable nor unlock: the program changes it over Wi-Fi.

The program then shows the key for Home Assistant and how to add the Echo there.

Read the [installation guide](docs/install.md) to the end before you open the case. It is also in the wiki, in
[English](https://github.com/kewe87/reverbox/wiki/Installation) and
[German](https://github.com/kewe87/reverbox/wiki/Installation-Deutsch). Commands for advanced users are further down in
the guide.

Later system updates appear in Home Assistant like those of any other device. To update the kernel and Rescue Mode, start
the program again. Keep the `backups` folder in the program's folder, and keep it private.

## What you get

|     |     |
|---|---|
| 🐧 **A current kernel** | Reverbox runs on Linux 6.18, a long-term kernel. On the Echo 2nd gen, Rescue Mode runs on Linux 6.1. |
| 🔒 **Hardened and private** | Only signed updates, a firewall, tighter system settings and SSH off by default. No Amazon account, no telemetry. On its own, the Echo goes online only to look for updates and add-ons, and to set its clock. Without a connection to Home Assistant it also sends a short request to a Google test address, to notice a sign-in page. |
| 🎙️ **Voice, on your terms** | The wake word is recognized on the device. What you say goes to your Home Assistant and the voice pipeline you chose there. |
| 🎵 **Music** | A Home Assistant media player. Plays from Music Assistant, over AirPlay 2, and from your phone over Bluetooth. |
| 🖥️ **Dashboard** | An Echo Show displays your Home Assistant dashboard in a browser. |
| 💡 **The whole Echo** | Light, buttons, light sensor and microphones show up in Home Assistant. On the Echo 2nd gen, the microphones are evened out with the values measured for your unit at the factory. |
| 🔄 **Updates that wait for you** | Signed updates that can install themselves once nobody is using the device. If a new version does not start properly, the Echo returns to the previous one. |
| 🛟 **Rescue Mode** | A second system for repairs over Wi-Fi, for the day the main one no longer starts. |

## Status

What changed in each version is in the changelog:
<a href="CHANGELOG.md"><img src="images/flag-gb.svg" alt="English" height="18"></a> &nbsp; <a href="CHANGELOG.de.md"><img src="images/flag-de.svg" alt="Deutsch" height="18"></a>

**Tested on devices**

- Echo 2nd gen: Linux 6.18 runs on two units in daily use, including one 24-hour test without errors.
- Echo 2nd gen: the change to 6.18 over Wi-Fi, with setup and test of Rescue Mode, worked on two units.
- Echo Show 8 and Show 5 2nd gen: they run on our units.
- Echo Show 5 1st gen: the setup with the program worked on one device, from a Windows computer.

**Known limitations**

- Echo Shows: installing a 2nd gen Show with the Show installers, updating from a release and Rescue Mode from a
  release are not tested on a device yet. The 1st gen Show 8 is not supported.
- Echo Show 5 1st gen: the way back to Fire OS and Rescue Mode are not tested on a device yet.
- A new installation with the current installer has not been tested on a device yet.
- Setting up a new Echo 2nd gen with the program, over the USB cable, has not been tested on a real device yet.
- Rescue Mode's own Wi-Fi network has not been tested on a device yet.
- Echo 2nd gen: changing the Wi-Fi over Bluetooth has not been tested with Linux 6.18 yet.
- Echo 2nd gen: AirPlay 2 and Bluetooth music have not been tested with Linux 6.x yet.
- Echo 2nd gen: with Linux 6.18, it cannot open its own hotspot for networks with a sign-in page.

More limits are listed in [the details](docs/details.md#linux-618-and-61-on-the-echo-2nd-gen).

## Help

| Documentation | |
|---|---|
| [Wiki](https://github.com/kewe87/reverbox/wiki) | Installation, Home Assistant, updates, Rescue Mode and troubleshooting, in English and German |
| [Installing](docs/install.md) | Tools, wiring, unlocking, first start |
| [Installer and going back](docs/details.md) | All options, and the way back to Fire OS |
| [Rescue Mode](docs/rescue.md) | How it works |
| [Hardware](docs/hardware.md) | The board, sound, and what we know about it |
| [Building it yourself](docs/building.md) | From source to a finished image |

If something does not work, start with [Troubleshooting](https://github.com/kewe87/reverbox/wiki/Troubleshooting).
Then [open an issue](https://github.com/kewe87/reverbox/issues) and say which version you run and what you did.
Report **security problems** privately, as described in [SECURITY.md](SECURITY.md).

## What we contributed

Reverbox is our own project. It stands on the work of others and adds the following.

- **Kernels:** Linux 6.18 for the Echo 2nd gen. The kernels of all devices are kept at the current 6.18 release.
- **One program** to set up, update and repair an Echo 2nd gen, including the change from TECHO5 Dot over Wi-Fi.
  It also sets up an Echo Show 5 1st gen.
- **Rescue Mode:** repairs over Wi-Fi on the Echo 2nd gen, and on the Echo Shows with a screen of its own.
- **Updates:** releases are built and signed by GitHub. Updates can install themselves while the device is idle.
- **Add-ons:** an add-on can provide the home screen and show what an answer is about. It declares its network access,
  and on the Echo Shows it runs isolated. Reverbox has its own add-on source.
- **Voice without Home Assistant:** timers, alarms, stop and the time, in English and German. This needs a speech-to-text
  server of your own.
- **Privacy:** the microphones can switch off while the room is empty. You can turn off the wake word during replies.
- **Reliability:** a hung voice service is restarted, crash reports are kept for a week, and timers ring without Home
  Assistant.
- **Microphones of the Echo 2nd gen:** the factory's per-microphone values are applied.
- **Look:** the Jarvis screen design and the Reverbox name on the Echo Shows.
- **A smaller core:** parts that few people use, such as Cast, Snapcast or the baby monitor, are left out.

## What comes from where

| Part | Project | License | What we changed |
|---|---|---|---|
| Voice software and device support | [TECHO5](https://github.com/HuskerMinion/techo5) and [TECHO5 Dot](https://github.com/HuskerMinion/techo5-dot) | MIT | The contributions above. Parts we do not use are left out. |
| Origin of the voice software | [EchoLocal](https://github.com/ygelfand/echolocal), by way of TECHO5 | MIT | Changed as part of the voice software. |
| Kernel, Echo 2nd gen | [LibreEcho-Linux](https://github.com/aslater3/LibreEcho-Linux) on [Linux](https://git.kernel.org) | GPL-2.0 | Linux 6.18.71 and 6.1 with later stable updates and our own changes. |
| Kernels, Echo Shows | [Linux](https://git.kernel.org) 6.18.71 with [TECHO5](https://github.com/HuskerMinion/techo5)'s patches | GPL-2.0 | Updated to 6.18.71; two patches adapted on the Show 5. |
| Base system | [Alpine Linux](https://alpinelinux.org) 3.25.1 | Per package | Packages are unchanged, except those built from source. |
| Wi-Fi | [wpa_supplicant](https://w1.fi/wpa_supplicant/) 2.12.2 | BSD-3-Clause | Updated to 2.12.2, built from source. |
| AirPlay 2 | [Shairport Sync](https://github.com/mikebrady/shairport-sync) 5.9 and [nqptp](https://github.com/mikebrady/nqptp) | MIT, GPL-2.0 | Updated to Shairport Sync 5.9. TECHO5's patches are kept where still needed. |
| Bluetooth | [BlueZ](https://www.bluez.org) 5.88 | GPL-2.0 | Unchanged. |
| Bluetooth audio | [bluez-alsa](https://github.com/arkq/bluez-alsa) 5.0.0 | MIT | Unchanged. |
| Browser, Echo Shows | [WebKitGTK](https://webkitgtk.org) 2.54 | LGPL-2.1, BSD | Unchanged. It runs isolated. |
| Home Assistant connection | [ESPHome](https://esphome.io) native API, through [go-esphome-device](https://github.com/ygelfand/go-esphome-device) | MIT | Unchanged. |
| Wake words | [microWakeWord](https://github.com/kahrendt/microWakeWord), Go engine by [zserge](https://github.com/zserge/microwakeword) | Apache-2.0, MIT | Unchanged by us. |
| Sounds | [Home Assistant Voice PE sounds](https://github.com/esphome/home-assistant-voice-pe/tree/dev/sounds) | CC BY 4.0 | Unchanged by us. |
| Programming language | [Go](https://go.dev) 1.27.5 | BSD-3-Clause | Updated to 1.27.5. |
| Unlocking | [amonet](https://github.com/R0rt1z2) by R0rt1z2 | Not included | Unchanged. You download it yourself. |

[NOTICE](NOTICE) names further projects, libraries and findings we build on, with authors and licenses.

All of this is only possible thanks to the great work of the TECHO5, LibreEcho, ESPHome and Home Assistant teams and
communities.

## License

[MIT](LICENSE). The Linux kernel (GPL-2.0) and several programs in the images have licenses of their own;
[NOTICE](NOTICE) lists them, with authors and where to get the source code.

<sub>Reverbox is an independent project, not affiliated with or endorsed by TECHO5, LibreEcho, ESPHome, Home Assistant
or Amazon. Amazon, Echo, Alexa and Fire OS are trademarks of Amazon.com, Inc. or its affiliates. No warranty; you
install it at your own risk.</sub>
