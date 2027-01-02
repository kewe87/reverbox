# Putting Reverbox on an Android tablet

The app turns a tablet into a voice satellite and wall panel for Home Assistant, with the screens of an Echo Show. It
needs no root, and Android stays on the tablet. [German version](install-tablet.de.md).

**You need**

- A tablet with an ARM processor (64-bit or 32-bit) and Android 7.1 or later.
- A computer with Android's [platform tools](https://developer.android.com/tools/releases/platform-tools) (`adb`) and
  a USB cable that carries data.
- Home Assistant with the ESPHome integration (built in), on the same network as the tablet.

Tablets differ, and not every one has been tried.

## Install

1. Download `reverbox-panel-v<version>.apk` and `SHA256SUMS` from the
   [latest release](https://github.com/kewe87/reverbox/releases/latest). The sum of the APK has to be the one in
   `SHA256SUMS`: `sha256sum reverbox-panel-v<version>.apk` on Linux and macOS,
   `certutil -hashfile reverbox-panel-v<version>.apk SHA256` on Windows.
2. On the tablet, turn on developer options: **Settings** > **About** and tap **Build number** seven times (on Fire
   tablets, **Serial Number**). Then turn on **USB debugging** in the developer options.
3. Plug the tablet into the computer, allow the computer on the tablet's screen, and install the app:

   ```
   adb install reverbox-panel-v<version>.apk
   ```

4. Let a video arrive on screen while another app is showing:

   ```
   adb shell appops set app.techo5.panel.webhome SYSTEM_ALERT_WINDOW allow
   ```

5. Open **Reverbox** and allow the microphone. Without it there is no wake word.

## Add the tablet to Home Assistant

A new installation takes a Home Assistant for 15 minutes from its first start.

1. In Home Assistant, open **Settings** > **Devices & services**.
2. The tablet appears under **Discovered**. Select **Add**. Home Assistant sets a key of its own; you type none.
3. Open the device's ESPHome entry, select **Configure**, and allow the device to perform Home Assistant actions.

If Home Assistant doesn't find the tablet, add the ESPHome integration by hand with the tablet's address and port 6053.
If the 15 minutes are over, open another window from the panel's setup page.

## Make it the tablet's home screen (optional)

The app then comes up by itself after a restart.

- Where Android lets you choose: **Settings** > **Apps** > **Default apps** > **Home app** > **Reverbox**, or

  ```
  adb shell cmd package set-home-activity app.techo5.panel.webhome/app.techo5.panel.MainActivity
  ```

- Where it doesn't (Fire tablets), the app has an accessibility service that brings it back to the front:

  ```
  adb shell settings put secure enabled_accessibility_services app.techo5.panel.webhome/app.techo5.panel.HomeGuard
  adb shell settings put secure accessibility_enabled 1
  ```

  The first command replaces the list of accessibility services that are on. If you use another one, list both,
  separated by `:`.

## Updates

The app does not update itself. Download the APK of the newer release and install it over the one on the tablet:

```
adb install -r reverbox-panel-v<version>.apk
```

Settings and the entry in Home Assistant stay. Android takes the update only because every release is signed with the
same certificate; its SHA-256 is `3210bce95df2bdec259937dea7178538d7700f70760b5f22b5fdd115bf0c6e98`
(`apksigner verify --print-certs` shows it).

## Removing it

```
adb uninstall app.techo5.panel.webhome
```

Then delete its entry in Home Assistant.

## TECHO5 Panel on the same tablet

Reverbox is built on [TECHO5 Panel](https://github.com/HuskerMinion/techo5-panel) and is a separate app beside it.
Don't run both: they want the same microphone and the same network port. Uninstall the one you don't use.
