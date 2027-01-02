# Reverbox auf einem Android-Tablet installieren

Die App macht aus einem Tablet ein Sprachgerät und Wanddisplay für Home Assistant, mit den Bildschirmen eines Echo Show.
Root ist nicht nötig, und Android bleibt auf dem Tablet. [Englische Fassung](install-tablet.md).

**Du brauchst**

- Ein Tablet mit ARM-Prozessor (64 oder 32 Bit) und Android 7.1 oder neuer.
- Einen Computer mit den [Platform Tools](https://developer.android.com/tools/releases/platform-tools) von Android
  (`adb`) und ein USB-Kabel mit Datenadern.
- Home Assistant mit der ESPHome-Integration (bereits enthalten), im selben Netz wie das Tablet.

Tablets sind verschieden, und nicht jedes ist ausprobiert.

## Installieren

1. Lade `reverbox-panel-v<Version>.apk` und `SHA256SUMS` aus dem
   [neuesten Release](https://github.com/kewe87/reverbox/releases/latest). Die Prüfsumme der APK muss die aus
   `SHA256SUMS` sein: `sha256sum reverbox-panel-v<Version>.apk` unter Linux und macOS,
   `certutil -hashfile reverbox-panel-v<Version>.apk SHA256` unter Windows.
2. Schalte auf dem Tablet die Entwickleroptionen ein: **Einstellungen** > **Über das Tablet** und tippe siebenmal auf
   **Build-Nummer** (bei Fire-Tablets auf **Seriennummer**). Schalte dann in den Entwickleroptionen **USB-Debugging** ein.
3. Verbinde das Tablet mit dem Computer, erlaube den Computer auf dem Bildschirm des Tablets und installiere die App:

   ```
   adb install reverbox-panel-v<Version>.apk
   ```

4. Erlaube, dass ein Video erscheint, während eine andere App im Vordergrund ist:

   ```
   adb shell appops set app.techo5.panel.webhome SYSTEM_ALERT_WINDOW allow
   ```

5. Öffne **Reverbox** und erlaube das Mikrofon. Ohne Mikrofon gibt es kein Aktivierungswort.

## Das Tablet in Home Assistant hinzufügen

Eine neue Installation lässt sich in den ersten 15 Minuten nach dem ersten Start hinzufügen.

1. Öffne in Home Assistant **Einstellungen** > **Geräte & Dienste**.
2. Das Tablet erscheint unter **Entdeckt**. Wähle **Hinzufügen**. Home Assistant setzt selbst einen Schlüssel; du tippst
   keinen ein.
3. Öffne den ESPHome-Eintrag des Geräts, wähle **Konfigurieren** und erlaube dem Gerät Home-Assistant-Aktionen.

Findet Home Assistant das Tablet nicht, füge die ESPHome-Integration von Hand hinzu, mit der Adresse des Tablets und
Port 6053. Sind die 15 Minuten vorbei, öffne auf der Einrichtungsseite des Panels ein neues Zeitfenster.

## Als Startbildschirm des Tablets einrichten (freiwillig)

Die App erscheint dann nach einem Neustart von selbst.

- Wo Android die Wahl lässt: **Einstellungen** > **Apps** > **Standard-Apps** > **Start-App** > **Reverbox**, oder

  ```
  adb shell cmd package set-home-activity app.techo5.panel.webhome/app.techo5.panel.MainActivity
  ```

- Wo nicht (Fire-Tablets), hat die App eine Bedienungshilfe, die sie wieder in den Vordergrund holt:

  ```
  adb shell settings put secure enabled_accessibility_services app.techo5.panel.webhome/app.techo5.panel.HomeGuard
  adb shell settings put secure accessibility_enabled 1
  ```

  Der erste Befehl ersetzt die Liste der eingeschalteten Bedienungshilfen. Nutzt du eine weitere, trage beide ein,
  durch `:` getrennt.

## Updates

Die App aktualisiert sich nicht selbst. Lade die APK des neueren Releases und installiere sie über die vorhandene:

```
adb install -r reverbox-panel-v<Version>.apk
```

Einstellungen und der Eintrag in Home Assistant bleiben. Android nimmt das Update nur an, weil jedes Release mit
demselben Zertifikat signiert ist; sein SHA-256 ist
`3210bce95df2bdec259937dea7178538d7700f70760b5f22b5fdd115bf0c6e98` (`apksigner verify --print-certs` zeigt ihn).

## Entfernen

```
adb uninstall app.techo5.panel.webhome
```

Lösche danach den Eintrag in Home Assistant.

## TECHO5 Panel auf demselben Tablet

Reverbox baut auf [TECHO5 Panel](https://github.com/HuskerMinion/techo5-panel) auf und ist eine eigene App daneben. Lass
nicht beide laufen: Sie wollen dasselbe Mikrofon und denselben Netzwerk-Port. Deinstalliere die, die du nicht nutzt.
