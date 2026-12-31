# Putting Reverbox on an Echo Show

This guide installs Reverbox on an Echo Show 5 (2nd gen) or an Echo Show 8 (2nd gen) and connects it to Home
Assistant. [German version](install-show.de.md). The Echo 2nd gen has its [own guide](install.md).

> [!WARNING]
> **Unlocking uses a bootloader exploit and can make the Show permanently unusable.** Use a device you can live
> without. Keep it on its power adapter, and don't pull the USB cable while anything is being written.

## Requirements

> [!IMPORTANT]
> Only the 2nd gen models are supported: Show 5 (`cronos`) and Show 8 (`athena`). There is no Reverbox package for
> the 1st gen models. The installer refuses them without writing anything.

- The Show and its power adapter.
- A USB cable that carries data.
- A computer with Windows, macOS or Linux and an internet connection.
- [Python 3](https://www.python.org/downloads/) and Android's
  [platform tools](https://developer.android.com/tools/releases/platform-tools) (`adb`, `fastboot`).
- For the Show 5: OpenSSH (`ssh`, `ssh-keygen`), and a Wi-Fi network that reaches both the Show and your computer.
- For the Show 8: about 4 GB of free disk space for the backup.
- Home Assistant with the ESPHome integration. It's built in.

On Windows, type `python` wherever this page says `python3`. On Linux, your user must be in the `dialout` group, and
ModemManager must be stopped.

## Get the installers

1. Download `Reverbox-<version>.zip` from the [latest release](https://github.com/kewe87/reverbox/releases/latest).
2. Unpack the whole ZIP.
3. Open a terminal in the unpacked folder `Reverbox`.

The same ZIP holds the program for the Echo 2nd gen. That program does not install Shows.

## Unlock the Show

Follow the XDA thread for your model. When the unlock is done, the Show has TWRP, a small recovery system.

- Show 5: [amonet-cronos](https://xdaforums.com/t/unlock-root-twrp-unbrick-amazon-echo-show-5-2nd-gen-2021-cronos.4772596/).
  Use version 2.0.1.
- Show 8: [athena](https://xdaforums.com/t/unlock-root-twrp-unbrick-amazon-echo-show-8-2nd-gen-2021-athena.4804958/).
  Keep the Show off Wi-Fi before the unlock, so that Fire OS doesn't update itself.

## Install on a Show 5

The installation has two steps, and one command does both. TECHO5, the project Reverbox builds on, appears for a few
minutes as an intermediate step. The installer downloads it unchanged from TECHO5's own release.

> [!WARNING]
> The installer erases the Show's system and writes a boot logo into the bootloader. Don't pull the power or the USB
> cable until it has finished. Add `--amazon-logo` to keep Amazon's logo.

1. Download
   [lineage-18.1-20260904-UNOFFICIAL-cronos.zip](https://github.com/amazon-oss/releases/releases/tag/lineage-18.1-cronos-v0.4)
   into the folder `Reverbox`. Only this build works. The installer takes its Wi-Fi driver from it.
2. Start TWRP on the Show and connect it to your computer by USB.
3. Run the installer:

   ```
   python3 show/tools/install-show.py --lineage-zip lineage-18.1-20260904-UNOFFICIAL-cronos.zip --wifi "Your Wi-Fi name"
   ```

4. Enter the Wi-Fi password and a name for the Show. Confirm the summary.
5. Wait. Don't install an update that is offered during the intermediate step.
6. If the installer asks for the Show's address, swipe down on the Show and open **Settings** > **Connections**.

**Result:** the installer says `Done. The Show runs Reverbox` and names the file with the Home Assistant key.

If the installation stops after the intermediate step, run the same command again. It goes on with step 2. Add
`--host <address>` if the Show's address has changed.

## Install on a Show 8

> [!WARNING]
> The installer replaces Fire OS and writes a boot logo into the bootloader. Don't pull the power or the USB cable
> until it has finished. Add `--amazon-logo` to keep Amazon's logo. The installer does not bring it back later.

1. Start TWRP on the Show and connect it to your computer by USB.
2. Check the Show and the download. Nothing is written:

   ```
   python3 show/tools/install-athena.py --dry-run
   ```

3. Install:

   ```
   python3 show/tools/install-athena.py --name Kitchen --wifi "Your Wi-Fi name"
   ```

4. Enter the Wi-Fi password and confirm the summary.

**Result:** the installer says `Done`, shows the Home Assistant key and restarts the Show.

Run the installer again after an interruption. Start TWRP first.

## Add the Show to Home Assistant

1. In Home Assistant, open **Settings** > **Devices & services**.
2. The Show appears under **Discovered**. Select **Add**.
3. Paste the key. It is also in `show/backups/<serial>/home-assistant.key`.
4. Open the device's ESPHome entry, select **Configure**, and allow the device to perform Home Assistant actions.

Later versions arrive through Home Assistant's update card.

The installer keeps the Show's backup and keys in `show/backups`. Keep that folder, and keep it private.

## If something goes wrong

| What you see | What to do |
| --- | --- |
| `Reverbox has no package for the ... yet` | The model is not supported. Nothing was written. |
| `restricted on locked hw` | The bootloader is still locked. On a Show 5, flash amonet 2.0.1 in TWRP. |
| The Show 5 does not answer over SSH | Check its Wi-Fi on its screen, then run the command again with `--host <address>`. |
| Home Assistant doesn't find the Show | Add the ESPHome integration by hand with the Show's address and port 6053. |

## Known limitations

- Installing a Show with these installers has not been tested from start to end on a real device yet.
- Rescue Mode on the Shows, installed from a release, has not been tested on a device yet.
- On the Show 5, `--for-someone-else` and `--let-home-assistant-add` are not available.
