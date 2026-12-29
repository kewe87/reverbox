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
  <a href="#what-you-get">What you get</a> ·
  <a href="#getting-started">Getting started</a> ·
  <a href="#why-reverbox">Why Reverbox</a> ·
  <a href="CHANGELOG.md">Changelog</a> ·
  <a href="#license">License</a>
</p>

---

**Reverbox is firmware for the Amazon Echo (2nd generation).** It replaces Fire OS and Alexa with a small Linux
system and turns the speaker into a voice satellite and music player for your own
[Home Assistant](https://www.home-assistant.io). No Amazon account, no cloud of ours, no telemetry.

> [!WARNING]
> **Installing this is not for everyone.** You have to open the Echo and solder three wires to it. The unlock
> relies on a bootloader exploit and can leave the speaker unusable. Only do this with a device you can afford
> to lose.

## What you get

|     |     |
|---|---|
| 🎙️ **Voice, on your terms** | The wake word is recognized on the device. What you say goes to your Home Assistant and the voice pipeline you chose there. |
| 🎵 **Music** | A Home Assistant media player. Plays from Music Assistant, over AirPlay 2, and from your phone over Bluetooth. |
| 💡 **The whole Echo** | Light ring, buttons, light sensor and microphones all work, and show up in Home Assistant. The microphones are evened out with the values measured for your Echo at the factory. |
| 🔄 **Updates that wait for you** | Signed updates that can install themselves once nobody is using the speaker. If a new version does not start properly, the Echo returns to the previous one. |
| 🛟 **Rescue mode** | A second system for repairs over Wi-Fi, for the day the main one no longer starts. |
| 🔒 **Private by design** | No telemetry, nothing goes to Amazon. On its own, the device goes online only to look for updates and add-ons, and to set its clock; without a connection to Home Assistant it also sends a short request to a Google test address, to notice a sign-in page. |

## Why Reverbox

Most projects of this kind support many speakers. Reverbox looks after a single one, and does that properly:

- **Security updates** and tighter system settings
- **Reliability**: updates that can be undone, and a rescue system
- **Better listening and playback**, tuned for this speaker
- **A small package**, without what this device does not need

What changed in each version is in the changelog: <a href="CHANGELOG.md"><img src="images/flag-gb.svg" alt="English" height="18"></a> &nbsp; <a href="CHANGELOG.de.md"><img src="images/flag-de.svg" alt="Deutsch" height="18"></a>

## Supported device

| | |
|---|---|
| **Device** | Amazon Echo, 2nd generation (2017) |
| **Model** | XC56PY |
| **Codename** | `radar` |

No other Echo is supported.

The speaker runs Reverbox's own build of Linux. A new install starts on Linux 6.1; you then move it to Linux 6.18
from your computer ([how, and the limits of 6.18](docs/details.md#linux-618-and-61-on-the-echo-2nd-gen)). On Linux
6.1, voice and music are in daily use on two units; the Wi-Fi hotspot, AirPlay 2 and Bluetooth have not been tried on
that kernel yet.

## Getting started

You need a soldering iron, a USB cable to sacrifice, a computer, and a running Home Assistant.

1. **Read the [installation guide](docs/install.md) to the end** before you open the case.
2. Wire up USB, unlock the Echo and run the installer.
3. Home Assistant finds the speaker by itself. Add it, choose your voice assistant, and say the wake word.

Already running? Updates appear in Home Assistant like those of any other device.

| Documentation | |
|---|---|
| [Installing](docs/install.md) | Tools, wiring, unlocking, first start |
| [Installer and going back](docs/details.md) | All options, and the way back to Fire OS |
| [Rescue mode](docs/rescue.md) | Setting it up and using it |
| [Hardware](docs/hardware.md) | The board, sound, and what we know about it |
| [Building it yourself](docs/building.md) | From source to a finished image |

The voice software is developed in [kewe87/techo5](https://github.com/kewe87/techo5).

## Help and feedback

Found a bug, or something in the guide that is unclear?
[Open an issue](https://github.com/kewe87/reverbox/issues) and say which version you run and what you did.
Please report **security problems** privately, as described in [SECURITY.md](SECURITY.md).

## License

[MIT](LICENSE). The Linux kernel (GPL-2.0) and several programs in the images have licenses of their own;
[NOTICE](NOTICE) lists them, with authors and where to get the source code.

<sub>Reverbox is based on [TECHO5](https://github.com/HuskerMinion/techo5) and
[TECHO5 Dot](https://github.com/HuskerMinion/techo5-dot) (MIT) and uses kernel work from
[LibreEcho](https://github.com/aslater3/LibreEcho-Linux) (GPL-2.0). It connects to Home Assistant the way an
[ESPHome](https://esphome.io) device does: it speaks ESPHome's native API, through
[go-esphome-device](https://github.com/ygelfand/go-esphome-device) (MIT), and hears its wake words with
[microWakeWord](https://github.com/kahrendt/microWakeWord). All of this is only possible thanks to the great work of the
TECHO5, LibreEcho, ESPHome and Home Assistant teams and communities. Reverbox is an independent project, not affiliated
with or endorsed by them or Amazon. Amazon, Echo, Alexa and Fire OS are trademarks of Amazon.com, Inc. or its affiliates. No
warranty; you install it at your own risk.</sub>
