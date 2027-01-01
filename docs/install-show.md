# Putting Reverbox on an Echo Show

This guide installs Reverbox on an Echo Show 5 or an Echo Show 8 and connects it to Home Assistant.
[German version](install-show.de.md). The Echo 2nd gen has its [own guide](install.md).

| Device | How |
| --- | --- |
| Show 5, 1st gen (`checkers`) | [with the program](#install-on-a-show-5-1st-gen) |
| Show 5, 2nd gen (`cronos`) | [with the installer](#install-on-a-show-5-2nd-gen) |
| Show 8, 2nd gen (`athena`) | [with the installer](#install-on-a-show-8-2nd-gen) |
| Show 8, 1st gen (`crown`) | no Reverbox package yet |

> [!WARNING]
> **Unlocking uses a bootloader exploit and can make the Show permanently unusable.** Use a device you can live
> without. Keep it on its power adapter, and don't pull the USB cable while anything is being written.

## Install on a Show 5 (1st gen)

One program finds the Show on the USB cable, saves it and installs Reverbox. You don't type any commands.

**You need**

- An unlocked Show 5 (1st gen) with TWRP, a small recovery system, and its power adapter.
- A USB cable that carries data.
- A computer with Windows, macOS or Linux, an internet connection and several GB of free disk space.
- On macOS and Linux: [Python](https://www.python.org/downloads/) 3.8 or newer. On Windows, nothing else.
- Home Assistant with the ESPHome integration. It's built in.

**Unlock**

Unlocking is a step of its own before this one. Follow the XDA thread
[amonet-checkers](https://xdaforums.com/t/unlock-root-twrp-unbrick-amazon-echo-show-5-1st-gen-2019-checkers.4762900/).
The program sets the Reverbox boot logo only after amonet-checkers 2.0.1. Otherwise the logo stays as it is.

**Install**

1. Download `Reverbox-<version>.zip` from the [latest release](https://github.com/kewe87/reverbox/releases/latest).
2. Unpack the whole ZIP.
3. Connect the Show to the computer with the USB data cable.
4. Unplug the Show's power adapter.
5. Hold **volume up** and plug the power adapter in again.
6. Release the button when TWRP appears on the screen.
7. Windows: double-click `Reverbox.cmd`. macOS and Linux: run `sh reverbox.sh` in the unpacked folder.
   The program first asks for the language. Type **1** for German or **2** for English, or press Enter.
8. Wait while the program saves the Show and checks the copy.
9. Read the warning. Answer **y** to install. All data on the Show is erased.
10. Enter your Wi-Fi name, its password and a name for the Show.
11. Keep the power and the USB cable connected until the program is done.

**Result:** the program says `Done. Reverbox is running.` and names the folder with the backup.

> [!IMPORTANT]
> Keep the folder `Reverbox-Backup` in your user folder. The backup in it cannot be replaced. It holds data of your
> device, so don't share it.

**If something goes wrong**

| What the program says | What to do |
| --- | --- |
| No Show to be seen yet | Take a data cable, check that TWRP is on the screen, and follow the named steps for the driver or USB rights. The program goes on waiting. |
| Keep the power plugged in, do not unplug it | Don't unplug the power adapter and don't restart the Show. Only replug the USB cable and start the program again: it repairs the bootloader first. |
| Windows lacks the driver | Install the named driver as the program describes. |
| Your user may not access the device (Linux) | Type the two lines it names in a terminal, then plug the cable in again. |
| The Show did not answer | Check that the cable carries data and that TWRP is on the screen. |
| The bootloader is locked | Unlock the Show first. |
| The Show is not finished | Don't restart it. Start the program again and choose **Carry on**. |

**Restore the old system:** start TWRP and the program again, on the same computer. Choose
**Restore the old system (Fire OS)**. All data on the Show is lost.

Then go on with steps 1 and 2 of [Add the Show to Home Assistant](#add-the-show-to-home-assistant).

## Requirements for the 2nd gen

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

The same ZIP holds the program `Reverbox.cmd` for the Echo 2nd gen and the Show 5 (1st gen). It recognises the 2nd
gen Shows, but does not install them.

## Unlock a 2nd gen Show

Follow the XDA thread for your model. When the unlock is done, the Show has TWRP, a small recovery system.

- Show 5: [amonet-cronos](https://xdaforums.com/t/unlock-root-twrp-unbrick-amazon-echo-show-5-2nd-gen-2021-cronos.4772596/).
  Use version 2.0.1.
- Show 8: [athena](https://xdaforums.com/t/unlock-root-twrp-unbrick-amazon-echo-show-8-2nd-gen-2021-athena.4804958/).
  Keep the Show off Wi-Fi before the unlock, so that Fire OS doesn't update itself.

## Install on a Show 5 (2nd gen)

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

## Install on a Show 8 (2nd gen)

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

- Show 5 (1st gen): the setup with `Reverbox.cmd` has been tested on one device, from a Windows computer. The way
  back to Fire OS has not been tested on a device yet.
- 2nd gen Shows: installing with these installers has not been tested from start to end on a real device yet.
- Rescue Mode on the Shows, installed from a release, has not been tested on a device yet.
- On the Show 5, `--for-someone-else` and `--let-home-assistant-add` are not available.
