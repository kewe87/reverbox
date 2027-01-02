# Changelog

<img src="images/flag-gb.svg" alt="English" height="18"> &nbsp; <a href="CHANGELOG.de.md"><img src="images/flag-de.svg" alt="Deutsch" height="18"></a>

All notable changes to Reverbox. A version is the year, the month and a count within that month: `2026.12.2` is the
second release of December 2026. Each version's section names the TECHO5 version it is built on.

## 2027.1.4

Released 2 January 2027 · [Release and files](https://github.com/kewe87/reverbox/releases/tag/v2027.1.4)

This version is built on TECHO5 as 2027.1.3 is, with its selected fixes from v1.6.94. New since 2027.1.3:

### 📱 Android tablets

- Reverbox now also runs on Android tablets, as the app `reverbox-panel-v2027.1.4.apk`. From now on it comes with every
  release, with the same version number. How to:
  [Putting Reverbox on an Android tablet](docs/install-tablet.md).

## 2027.1.3

Released 2 January 2027 · [Release and files](https://github.com/kewe87/reverbox/releases/tag/v2027.1.3)

This version is built on TECHO5 as 2027.1.2 is, with its selected fixes from v1.6.94. New since 2027.1.2:

### 📺 Echo Show 5 and 8

- The wake sound now also comes when a steady noise runs in the room, such as a range hood. Until now it was taken
  for someone still talking.

## 2027.1.2

Released 2 January 2027 · [Release and files](https://github.com/kewe87/reverbox/releases/tag/v2027.1.2)

This version takes selected fixes from TECHO5 v1.6.94. New since 2027.1.1:

### 📺 Echo Show 5 and 8

- Prepared for a dashboard that is there at once, with the home view *Browser*, when you speak to the Show or someone
  enters the room, and that is paused instead of ended while the screen is dark. The firmware is ready for this; the
  add-on it needs, Reverbox View, follows separately.
- After a restart the dashboard loads on a dark screen too. The start logo no longer stays on the screen.
- With the night hours set to *Never*, old weekend hours no longer apply either.
- A DLNA video whose sound starts later plays on.

### 🗣️ Voice and sound, all devices

- "Stop" also ends a request while the device is still waiting for the answer.
- Over music, the stop word is triggered by mistake less often.
- The silence before the first word of a reply is gone.
- When someone speaks quietly, the nearest device answers more reliably. Update all devices for this.
- Listening for the wake word and FLAC music need less computing power.
- AirPlay: a device you pause in a group can join again.
- Bluetooth proxy: when no usable connection comes about, Home Assistant can take another device.

## 2027.1.1

Released 2 January 2027 · [Release and files](https://github.com/kewe87/reverbox/releases/tag/v2027.1.1)

This version is based on TECHO5 v1.6.91 with Reverbox's own changes. The voice software is now part of Reverbox and
in this repository. Compared with 2026.12.4:

### 📺 Echo Show 5 (1st and 2nd gen) and Echo Show 8 (2nd gen)

- For the first time, a release brings them too: system, kernel (Linux 6.18.71) and daemon, signed like the Echo's.
- A Show that already runs Reverbox updates in Home Assistant.
- A Show 5 of the 1st gen is set up with the program: start `Reverbox.cmd` and connect the Show by USB. This worked on
  one device, from a Windows computer. The way back to Fire OS and Rescue Mode are not tested on this model yet.
- A 2nd gen Show without Reverbox is set up with the installers in the program's ZIP:
  [Putting Reverbox on an Echo Show](docs/install-show.md). They are not yet tested on a real device. On a Show 5,
  TECHO5 appears for a few minutes as an intermediate step.
- At start, the Shows show the logo on a black background.
- The installers' messages name Reverbox.
- With the home view *Browser*, one swipe down from the top opens the settings, and the dashboard is back as soon as
  you close them.
- Graphics are newer: Mesa 26.3.3.
- The boot images of the Shows contain the Rescue Mode loader. Rescue Mode's own files come with the release. For now
  they are only for experienced users: [how it works](docs/building.md#rescue-mode-package-of-a-show).
- The 1st gen Show 8 is not supported; the installers refuse it without writing anything.
- Their source is in [show/](show/), taken from one commit by `tools/import-show.py`.

### ⚠️ Good to know before you update

- 🔇 **Wake word during replies is off after the update.** To turn it on again, use the switch *Wake word during
  replies* in Home Assistant.
- 🗣️ **Amazon's wake word is gone.** If you had chosen it, the Echo now listens for the built-in word of the same name,
  for example Alexa. If there is none, another word takes its place and *Wake word problem* in Home Assistant says so.
  You can choose a different word there at any time.
- 🧩 **Add-ons that use the network need Linux 6.18.** If your Echo still runs Linux 6.1, start the Reverbox program on
  your computer: it puts 6.18 on the Echo over Wi-Fi. The add-on's card tells you when this is the case.
- ↩️ **Going back to 2026.12.4?** If you have updated an add-on that uses the network in the meantime, install it
  again in its old version.

### 🩹 Fixed

- The ring stays on when the wake word interrupts a reply, or when an update takes longer.
- Music over Sendspin in FLAC can no longer fill the memory: waiting audio is limited.
- After a question from Home Assistant, the device no longer hears itself: it uses the follow-up tone instead of the
  wake sound.
- Echo 2nd gen: an expired Wi-Fi pin is released again.
- Echo Shows: a crash of the picture output with certain video widths.
- Echo Shows: after a restart, the screen wakes again when someone is there.
- Echo Shows: Home Assistant now lists them with Reverbox as the maker.

### 🧹 Removed

These are no longer part of Reverbox, and their entries in Home Assistant disappear with them:

- Snapcast
- the baby monitor
- remote access to the Echo's controls from other programs
- sharing settings between Echos
- the direct connection to an online assistant without Home Assistant (timers, alarms, stop and the time still work
  without Home Assistant, with a speech-to-text server of your own)
- Amazon's wake word

### 🔧 Changed

- ⬆️ **Base system:** Alpine Linux 3.25.1, with newer packages.
- 🎧 **Bluetooth** is newer: BlueZ 5.88 and bluez-alsa 5.
- 🎞️ **FFmpeg** is newer: 9.1.
- 🎵 **AirPlay** is newer: Shairport Sync 5.9.
- 📶 **Wi-Fi** sign-in is newer: wpa_supplicant 2.12.2.
- 🔒 **The system is read-only while it runs.** Your settings and data are kept as before.
- ♻️ **A new version is only kept once the Echo is back on your network.** If it cannot get there, it returns to the
  previous version.
- 🗒️ The daemon's log holds at most a week.
- 🔒 **Security and stability updates.**

### ✅ Tested

- 📶 Changing from TECHO5 Dot to Reverbox over Wi-Fi has now worked on a real Echo 2nd gen.

## 2026.12.4

Released 29 December 2026 · [Release and files](https://github.com/kewe87/reverbox/releases/tag/v2026.12.4)

This version is based on TECHO5 Dot v1.0.117 and the changes made there since. The voice software is the same as in
2026.12.3. Compared with 2026.12.3:

### ✨ Added

- 🧰 **One program to update, set up and repair.** Download `Reverbox-v2026.12.4.zip`, unpack it and double-click
  `Reverbox.cmd` (macOS and Linux: `sh reverbox.sh`). On Windows it fetches what is missing by itself.
- 🔎 It **finds your Echos** on the Wi-Fi.
- 🛟 It recognizes an Echo in [Rescue Mode](docs/rescue.md) and **repairs it**.
- 🔌 **First setup over the USB cable.** You have to open the Echo and solder. ⚠️ Not yet tested on a real device.
  See [Installing](docs/install.md).
- 📶 **From TECHO5 Dot to Reverbox over Wi-Fi**, with no USB cable. The program backs the Echo up first; name, Wi-Fi,
  Home Assistant key and settings stay. ⚠️ Not yet tested on a real device.
  See [Coming from TECHO5 Dot](docs/install.md#coming-from-techo5-dot).

### 🔧 Changed

- 🐧 **New installs go straight to Linux 6.18.** Only Rescue Mode uses Linux 6.1.
- 💡 If a start is lost right after an update, before Rescue Mode has been tested, the Echo stays on Linux 6.18.
- ✅ **Releases are built and signed by GitHub**, with a proof of where they come from.
- 📄 The license texts and the [NOTICE](NOTICE) file come with every release.

## 2026.12.3

Released 29 December 2026 · [Release and files](https://github.com/kewe87/reverbox/releases/tag/v2026.12.3)

This version is based on TECHO5 Dot v1.0.117 and the changes made there since. Compared with 2026.12.2:

### ✨ Added

- 🩺 **Hang watch.** When the daemon stops answering for about 90 seconds, it is started again; if that does not help,
  the Echo restarts, a limited number of times.
- 📊 **New sensors** for dropped Wi-Fi connections, audio dropouts and wake words that were turned down.
- 📢 **It tells you when Home Assistant is gone.** After two minutes without it, the Echo says so after the wake word
  (English and German; a tone in other languages). It can be turned off on the setup page.
- ⏰ **Optional: separate devices** in Home Assistant for alarms and timers, and for system entities. Off by default;
  turn it off again before you go back to an older version.

### 🔧 Changed

- 🔒 **Security and stability updates.**
- 🐧 **Linux 6.18** for the Echo 2nd gen. It does not arrive with the update in Home Assistant: you write it once from
  a computer, **over Wi-Fi, with no USB cable and without opening the Echo**. You need SSH switched on, this version's
  `tools/update-boot.py` and the `backups/<serial>/` folder from your install. If that folder is gone,
  `tools/backup.py` takes a new backup over SSH first. See
  [Updating the boot image](docs/details.md#updating-the-boot-image). Linux 6.1 stays the way back:
  `tools/update-boot.py ... --linux-61`.
- 📅 **Maintained for longer.** Linux 6.18 is a long-term kernel: its developers plan security updates until December
  2028, a year longer than for Linux 6.1. They reach the Echo with new Reverbox versions and `tools/update-boot.py`.
- 🛟 **[Rescue Mode](docs/rescue.md) is always included**, in every install and in the change to Linux 6.18.
  `update-boot.py` sets it up or brings it up to date first, tests it on the Echo, and writes Linux 6.18 only after the
  test has passed. If the new boot image does not start healthily, Rescue Mode puts the whole last good one back, not
  only its kernel. On its page you can also switch to the other system kept on the Echo, or install a signed Reverbox
  version again. The installer's `--no-rescue` is gone.
- 🔑 **Safer setup.**
  - When you let a browser into the setup page, the browser and the Echo's side show the same four-digit code.
    Check that both match.
  - A new Echo has no key yet. The first Home Assistant can add it only in the first 30 minutes after a start.
    Later, you have to allow it yourself.
- 💡 **Quicker light.** It comes on as soon as the wake word is heard; the tone still waits for Home Assistant's check.
- 📦 **New installs** start on Linux 6.1; move them to 6.18 with `update-boot.py` afterwards.

### ⚠️ Good to know about Linux 6.18

- 📶 **Changing your Wi-Fi:** hold the mute button for five seconds and send the new network over Bluetooth, from Home
  Assistant or [improv-wifi.com](https://www.improv-wifi.com) ([how](docs/details.md#changing-wi-fi)). We have not tried
  this on Linux 6.18 yet.
- 🏨 **Networks with a sign-in page**, as in hotels: on Linux 6.18 the Echo cannot open the hotspot of its own that it
  uses to pass that page on to your phone.
- 🛟 **Rescue Mode steps in when a new boot image does not start.** If the new boot image starts but the Wi-Fi does not
  work, the Echo does not go back by itself: see [Updating the boot image](docs/details.md#updating-the-boot-image).

## 2026.12.2 (Beta)

Released 26 December 2026 · [Release and files](https://github.com/kewe87/reverbox/releases/tag/v2026.12.2)

This version is based on TECHO5 Dot v1.0.116 and the changes made there since. Compared with 2026.12.1:

### ✨ Added

- A switch in Home Assistant for each installed add-on, to stop and start it. Thanks to gitze.

### 🚀 Improved

- "Stop" is heard far better over the speaker's own voice.
- The helper for Amazon's wake words is smaller.

### 🐞 Fixed

- With Home Assistant's wake word check on, the light ring no longer flashes at a wake word that the check turns
  down. It comes on once Home Assistant accepts the wake word.
- Music from Music Assistant no longer stays silent when the clock is set after the music was already queued.
  Snapcast is timed the same way now.
- After the Sendspin switch is turned off and on again, Music Assistant finds the speaker again.
- When the AirPlay receiver restarts, the sound stays in step instead of turning into loud static.
- Starting an add-on while it is still stopping now starts it again.
- On the setup page, settings you opened stay open while an add-on installs or the speaker updates.

## 2026.12.1 (Beta)

Released 25 December 2026 · [Release and files](https://github.com/kewe87/reverbox/releases/tag/v2026.12.1)

The first public version, for the Echo 2nd gen only. This version is based on TECHO5 Dot v1.0.115. Compared with that
version:

### 🔒 Security

- Security and stability updates.
- Updates are accepted only with the Reverbox signing key.

### ✨ Added

- **Its own Linux 6.1 kernel**, up to date (6.1.196).
- Coming from TECHO5 Dot, you install once again from a computer: see
  [Coming from TECHO5 Dot](docs/install.md#coming-from-techo5-dot).
- The Linux 6.1 kernel supports a Wi-Fi hotspot of the speaker's own.
- **Rescue Mode**: a small second system with its own protected Wi-Fi network and a repair page. It installs
  firmware from this repository, from a link or from a file. It runs on the same 6.1 kernel. The installer sets
  it up in the same run, and the speaker tests it before counting on it
  ([docs/rescue.md](docs/rescue.md)). While it is there, Fire OS no longer starts until you remove it.
- **Automatic updates while idle**: the speaker can look for updates every hour and install them when it is not
  in use. It waits for music, conversations and the baby monitor.
- **Factory microphone calibration**: each Echo's seven microphones were measured at the factory. Reverbox reads
  these values from the device and evens out the microphones with them.
- A sharper microphone mix to try out (*Superdirective beam*).

### 🚀 Improved

- A spoken wake sound of your own is cut out of the recording before speech-to-text.
- Music from Music Assistant takes less work to keep in step, and Wi-Fi checks no longer interrupt it.
- *Music during a turn: Pause* now applies to music from Music Assistant (Sendspin) too: the room is silent from
  the moment you call until the conversation ends, while the music runs on. A room playing in a group is only
  turned down.

### 🗑️ Removed

- Spotify Connect on the device. Spotify plays through Music Assistant instead.
- Files for other Echo models are not part of the releases.

### ⚠️ Known limits

- Tested on two devices so far. The installer has only run in simulations, not on a device yet.
- On Linux 6.1, the Wi-Fi hotspot (the one of Rescue Mode too), AirPlay 2 and Bluetooth have not been tried yet.
- Linux 6.1 has no USB console.
- Rescue Mode is new and has not repaired a broken speaker yet. Keep the wires on until you have tried it.
