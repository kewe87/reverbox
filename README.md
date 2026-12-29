<p align="center">
  <img src="docs/images/banner.png" alt="Reverbox: open-source voice for the Echo you already own. Built for Home Assistant." width="860">
</p>

<p align="center">
  <a href="https://github.com/kewe87/reverbox/releases"><img alt="Release" src="https://img.shields.io/github/v/release/kewe87/reverbox?include_prereleases&label=release&color=DE8F3C&labelColor=0F2A2C"></a>
  <img alt="Status: stable" src="https://img.shields.io/badge/status-stable-DE8F3C?labelColor=0F2A2C">
  <img alt="Device: Echo 2nd gen" src="https://img.shields.io/badge/device-Echo%202nd%20gen-DE8F3C?labelColor=0F2A2C">
  <a href="LICENSE"><img alt="License: MIT" src="https://img.shields.io/badge/license-MIT-DE8F3C?labelColor=0F2A2C"></a>
</p>

<p align="center">
  <a href="#getting-started">Getting started</a> ·
  <a href="#what-you-get">What you get</a> ·
  <a href="#status">Status</a> ·
  <a href="CHANGELOG.md">Changelog</a> ·
  <a href="#license">License</a>
</p>

---

**Reverbox is firmware for the Amazon Echo (2nd generation) built around three priorities: current Linux kernels,
hardened firmware and the best possible integration with [Home Assistant](https://www.home-assistant.io).**

It replaces Fire OS and Alexa with a small Linux system that turns the speaker into a voice satellite and music player.
It looks after this one device: the Echo 2nd gen from 2017, model **XC56PY**, codename `radar`. No other Echo is
supported.

It is for people who run Home Assistant. A new Echo has to be opened and soldered; one that runs TECHO5 Dot does
not.

> [!WARNING]
> **Setting up a new Echo takes soldering, and it is not yet tested on a real device.** The Echo 2nd gen has no USB
> socket outside. An Echo that already runs Reverbox needs no cable: it updates over Wi-Fi. An Echo with
> [TECHO5 Dot](docs/install.md#coming-from-techo5-dot) changes to Reverbox over Wi-Fi too, without a cable; that way
> is not yet tested on a real device either.
>
> For a new Echo you have to open it and solder three wires to it. The unlock uses a bootloader exploit and can leave the
> speaker permanently unusable. Only use a device you can afford to lose.

## Requirements

| | |
|---|---|
| **Echo** | Amazon Echo 2nd gen with its power adapter, on Fire OS 6 (the guide shows how to update from Fire OS 5) |
| **Tools** | For a new Echo: soldering iron, a USB cable with data wires that you can cut open |
| **Computer** | Windows, macOS or Linux, with internet and an SSH client (part of current systems). macOS and Linux also need Python 3.8 or newer |
| **Accounts** | A free XDA account for the unlock download |
| **Smart home** | A running Home Assistant with the ESPHome integration (built in) |
| **Time** | Several waits of up to about ten minutes each, plus about 30 minutes for the optional full backup, plus opening and soldering |

## Getting started

One program sets up a new Echo, updates it and reinstalls it. Download, unpack, double-click.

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
| 🐧 **A current kernel** | Reverbox runs on Linux 6.18, a long-term kernel. Rescue Mode runs on Linux 6.1. |
| 🔒 **Hardened and private** | Only signed updates, a firewall, tighter system settings and SSH off by default. No Amazon account, no telemetry. On its own, the Echo goes online only to look for updates and add-ons, and to set its clock. Without a connection to Home Assistant it also sends a short request to a Google test address, to notice a sign-in page. |
| 🎙️ **Voice, on your terms** | The wake word is recognized on the device. What you say goes to your Home Assistant and the voice pipeline you chose there. |
| 🎵 **Music** | A Home Assistant media player. Plays from Music Assistant, over AirPlay 2, and from your phone over Bluetooth. |
| 💡 **The whole Echo** | Light ring, buttons, light sensor and microphones show up in Home Assistant. The microphones are evened out with the values measured for your Echo at the factory. |
| 🔄 **Updates that wait for you** | Signed updates that can install themselves once nobody is using the speaker. If a new version does not start properly, the Echo returns to the previous one. |
| 🛟 **Rescue Mode** | A second system for repairs over Wi-Fi, for the day the main one no longer starts. |

## Status

Version 2026.12.4. What changed in each version is in the changelog:
<a href="CHANGELOG.md"><img src="images/flag-gb.svg" alt="English" height="18"></a> &nbsp; <a href="CHANGELOG.de.md"><img src="images/flag-de.svg" alt="Deutsch" height="18"></a>

**Tested on devices**

- Linux 6.18 runs on two units in daily use, including one 24-hour test without errors.
- The change to 6.18 over Wi-Fi, with setup and test of Rescue Mode, worked on two units.

**Known limitations**

- A new installation with the current installer has not been tested on a device yet.
- Setting up a new Echo with the program, over the USB cable, has not been tested on a real device yet.
- Changing from TECHO5 Dot over Wi-Fi has not been tested on a real device yet.
- Rescue Mode's own Wi-Fi network has not been tested on a device yet.
- Changing the Wi-Fi over Bluetooth has not been tested with Linux 6.18 yet.
- AirPlay 2 and Bluetooth music have not been tested with Linux 6.x yet.
- With Linux 6.18, the Echo cannot open its own hotspot for networks with a sign-in page.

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

## Credits

Reverbox is based on [TECHO5](https://github.com/HuskerMinion/techo5) and
[TECHO5 Dot](https://github.com/HuskerMinion/techo5-dot) (MIT) and uses kernel work from
[LibreEcho](https://github.com/aslater3/LibreEcho-Linux) (GPL-2.0).

It connects to Home Assistant the way an [ESPHome](https://esphome.io) device does: it speaks ESPHome's native API,
through [go-esphome-device](https://github.com/ygelfand/go-esphome-device) (MIT). It hears its wake words with
[microWakeWord](https://github.com/kahrendt/microWakeWord).

All of this is only possible thanks to the great work of the TECHO5, LibreEcho, ESPHome and Home Assistant teams and
communities. The voice software is developed in [kewe87/techo5](https://github.com/kewe87/techo5).

## License

[MIT](LICENSE). The Linux kernel (GPL-2.0) and several programs in the images have licenses of their own;
[NOTICE](NOTICE) lists them, with authors and where to get the source code.

<sub>Reverbox is an independent project, not affiliated with or endorsed by TECHO5, LibreEcho, ESPHome, Home Assistant
or Amazon. Amazon, Echo, Alexa and Fire OS are trademarks of Amazon.com, Inc. or its affiliates. No warranty; you
install it at your own risk.</sub>
