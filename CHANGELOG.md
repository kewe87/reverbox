# Changelog

All notable changes to Reverbox. A version is the year, the month and a count within that month: `2026.12.2` is the
second release of December 2026. Each version's section names the TECHO5 version it is built on.

## 2026.12.2 (Beta)

This version is based on TECHO5 Dot v1.0.116 and the changes made there since. Compared with 2026.12.1:

### Added

- A switch in Home Assistant for each installed add-on, to stop and start it. Thanks to gitze.

### Improved

- "Stop" is heard far better over the speaker's own voice.
- The helper for Amazon's wake words is smaller.

### Fixed

- With Home Assistant's wake word check on, the light ring no longer flashes at a wake word that the check turns
  down. It comes on once Home Assistant accepts the wake word.
- Music from Music Assistant no longer stays silent when the clock is set after the music was already queued.
  Snapcast is timed the same way now.
- After the Sendspin switch is turned off and on again, Music Assistant finds the speaker again.
- When the AirPlay receiver restarts, the sound stays in step instead of turning into loud static.
- Starting an add-on while it is still stopping now starts it again.
- On the setup page, settings you opened stay open while an add-on installs or the speaker updates.

## 2026.12.1 (Beta)

The first public version, for the Echo 2nd gen only. This version is based on TECHO5 Dot v1.0.115. Compared with that
version:

### Security

- Security and stability improvements.
- Tighter network and performance counter settings from the first moment of the start.
- Updates are accepted only with the Reverbox signing key.

### Added

- **Its own Linux 6.1 kernel**, up to date (6.1.196).
- Coming from TECHO5 Dot, you install once again from a computer: see
  [Coming from TECHO5 Dot](docs/install.md#coming-from-techo5-dot).
- The Linux 6.1 kernel supports a Wi-Fi hotspot of the speaker's own.
- **Rescue mode**: a small second system with its own protected Wi-Fi network and a repair page. It installs
  firmware from this repository, from a link or from a file. It runs on the same 6.1 kernel. The installer sets
  it up in the same run, and the speaker tests it before counting on it
  ([docs/rescue.md](docs/rescue.md)). While it is there, Fire OS no longer starts until you remove it.
- **Automatic updates while idle**: the speaker can look for updates every hour and install them when it is not
  in use. It waits for music, conversations and the baby monitor.
- **Factory microphone calibration**: each Echo's seven microphones were measured at the factory. Reverbox reads
  these values from the device and evens out the microphones with them.
- A sharper microphone mix to try out (*Superdirective beam*).

### Improved

- A spoken wake sound of your own is cut out of the recording before speech-to-text.
- Music from Music Assistant takes less work to keep in step, and Wi-Fi checks no longer interrupt it.
- *Music during a turn: Pause* now applies to music from Music Assistant (Sendspin) too: the room is silent from
  the moment you call until the conversation ends, while the music runs on. A room playing in a group is only
  turned down.

### Removed

- Spotify Connect on the device. Spotify plays through Music Assistant instead.
- Files for other Echo models are not part of the releases.

### Known limits

- Tested on two devices so far. The installer has only run in simulations, not on a device yet.
- On Linux 6.1, the Wi-Fi hotspot (the one of Rescue mode too), AirPlay 2 and Bluetooth have not been tried yet.
- Linux 6.1 has no USB console.
- Rescue mode is new and has not repaired a broken speaker yet. Keep the wires on until you have tried it.
