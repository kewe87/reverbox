# Reverbox auf einem Echo Show installieren

Diese Anleitung installiert Reverbox auf einem Echo Show 5 oder Echo Show 8 der 2. Generation und verbindet ihn mit
Home Assistant. [Englische Fassung](install-show.md). Für den Echo (2. Generation) gibt es eine
[eigene Anleitung](install.md).

> [!WARNING]
> **Das Entsperren nutzt eine Lücke im Bootloader und kann den Show dauerhaft unbrauchbar machen.** Nimm ein Gerät,
> dessen Verlust du verschmerzt. Lass das Netzteil angeschlossen und zieh das USB-Kabel nicht, während geschrieben wird.

## Voraussetzungen

> [!IMPORTANT]
> Unterstützt wird nur die 2. Generation: Show 5 (`cronos`) und Show 8 (`athena`). Für die 1. Generation gibt es kein
> Reverbox-Paket. Das Installationsprogramm lehnt diese Geräte ab, ohne etwas zu schreiben.

- Der Show mit seinem Netzteil.
- Ein USB-Kabel mit Datenadern.
- Ein Computer mit Windows, macOS oder Linux und Internetverbindung.
- [Python 3](https://www.python.org/downloads/) und die
  [Platform Tools](https://developer.android.com/tools/releases/platform-tools) von Android (`adb`, `fastboot`).
- Für den Show 5: OpenSSH (`ssh`, `ssh-keygen`) und ein WLAN, über das Show und Computer einander erreichen.
- Für den Show 8: etwa 4 GB freier Speicherplatz für die Sicherung.
- Home Assistant mit der ESPHome-Integration. Sie ist bereits enthalten.

Unter Windows schreibst du `python` statt `python3`. Unter Linux muss dein Benutzer in der Gruppe `dialout` sein, und
ModemManager muss beendet sein.

## Installationsprogramme laden

1. Lade `Reverbox-<Version>.zip` aus dem [neuesten Release](https://github.com/kewe87/reverbox/releases/latest).
2. Entpacke die ganze ZIP-Datei.
3. Öffne ein Terminal im entpackten Ordner `Reverbox`.

Dieselbe ZIP-Datei enthält das Programm für den Echo (2. Generation). Dieses Programm installiert keine Shows.

## Show entsperren

Folge dem XDA-Beitrag zu deinem Modell. Danach hat der Show TWRP, ein kleines Wiederherstellungssystem.

- Show 5: [amonet-cronos](https://xdaforums.com/t/unlock-root-twrp-unbrick-amazon-echo-show-5-2nd-gen-2021-cronos.4772596/).
  Nimm Version 2.0.1.
- Show 8: [athena](https://xdaforums.com/t/unlock-root-twrp-unbrick-amazon-echo-show-8-2nd-gen-2021-athena.4804958/).
  Verbinde den Show vor dem Entsperren nicht mit dem WLAN, damit Fire OS sich nicht aktualisiert.

## Auf einem Show 5 installieren

Die Installation hat zwei Stufen, ein Befehl erledigt beide. Zwischendurch erscheint für einige Minuten TECHO5, das
Projekt, auf dem Reverbox aufbaut. Das Installationsprogramm lädt diese Zwischenstufe unverändert von TECHO5.

> [!WARNING]
> Das Installationsprogramm löscht das System des Shows und schreibt ein Startlogo in den Bootloader. Zieh weder
> Netzteil noch USB-Kabel, bis es fertig ist. Mit `--amazon-logo` bleibt Amazons Logo.

1. Lade
   [lineage-18.1-20260904-UNOFFICIAL-cronos.zip](https://github.com/amazon-oss/releases/releases/tag/lineage-18.1-cronos-v0.4)
   in den Ordner `Reverbox`. Nur dieser Stand passt. Das Programm übernimmt daraus den WLAN-Treiber.
2. Starte auf dem Show TWRP und verbinde ihn per USB mit dem Computer.
3. Starte das Installationsprogramm:

   ```
   python3 show/tools/install-show.py --lineage-zip lineage-18.1-20260904-UNOFFICIAL-cronos.zip --wifi "Name deines WLANs"
   ```

4. Gib das WLAN-Passwort und einen Namen für den Show ein. Bestätige die Zusammenfassung.
5. Warte. Installiere kein Update, das während der Zwischenstufe angeboten wird.
6. Fragt das Programm nach der Adresse, wische am Show nach unten und öffne **Settings** > **Connections**.

**Ergebnis:** Das Programm meldet `Done. The Show runs Reverbox` und nennt die Datei mit dem Home-Assistant-Schlüssel.

Bricht die Installation nach der Zwischenstufe ab, starte denselben Befehl erneut. Er setzt bei Stufe 2 fort. Hat der
Show eine neue Adresse, ergänze `--host <Adresse>`.

## Auf einem Show 8 installieren

> [!WARNING]
> Das Installationsprogramm ersetzt Fire OS und schreibt ein Startlogo in den Bootloader. Zieh weder Netzteil noch
> USB-Kabel, bis es fertig ist. Mit `--amazon-logo` bleibt Amazons Logo. Später holt das Programm es nicht zurück.

1. Starte auf dem Show TWRP und verbinde ihn per USB mit dem Computer.
2. Prüfe Gerät und Download. Dabei wird nichts geschrieben:

   ```
   python3 show/tools/install-athena.py --dry-run
   ```

3. Installiere:

   ```
   python3 show/tools/install-athena.py --name Kueche --wifi "Name deines WLANs"
   ```

4. Gib das WLAN-Passwort ein und bestätige die Zusammenfassung.

**Ergebnis:** Das Programm meldet `Done`, zeigt den Home-Assistant-Schlüssel und startet den Show neu.

Nach einem Abbruch startest du zuerst TWRP und dann das Programm erneut.

## Show in Home Assistant hinzufügen

1. Öffne in Home Assistant **Einstellungen** > **Geräte & Dienste**.
2. Der Show erscheint unter **Entdeckt**. Wähle **Hinzufügen**.
3. Füge den Schlüssel ein. Er steht auch in `show/backups/<Seriennummer>/home-assistant.key`.
4. Öffne den ESPHome-Eintrag des Geräts, wähle **Konfigurieren** und erlaube dem Gerät Home-Assistant-Aktionen.

Spätere Versionen kommen über die Update-Karte von Home Assistant.

Das Programm speichert Sicherung und Schlüssel des Shows in `show/backups`. Bewahre den Ordner auf und gib ihn nicht
weiter.

## Wenn es nicht klappt

| Was du siehst | Was du tust |
| --- | --- |
| `Reverbox has no package for the ... yet` | Das Modell wird nicht unterstützt. Es wurde nichts geschrieben. |
| `restricted on locked hw` | Der Bootloader ist noch gesperrt. Flashe beim Show 5 amonet 2.0.1 in TWRP. |
| Der Show 5 antwortet nicht über SSH | Prüfe das WLAN am Show und starte den Befehl erneut mit `--host <Adresse>`. |
| Home Assistant findet den Show nicht | Füge die ESPHome-Integration von Hand hinzu, mit Adresse des Shows und Port 6053. |

## Bekannte Einschränkungen

- Die Installation eines Shows mit diesen Programmen ist noch nicht vollständig an einem echten Gerät getestet.
- Der Rettungsmodus der Shows ist, aus einem Release installiert, noch nicht an einem Gerät getestet.
- Beim Show 5 gibt es `--for-someone-else` und `--let-home-assistant-add` nicht.
