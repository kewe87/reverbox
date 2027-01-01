# Reverbox auf einem Echo Show installieren

Diese Anleitung installiert Reverbox auf einem Echo Show 5 oder Echo Show 8 und verbindet ihn mit Home Assistant.
[Englische Fassung](install-show.md). Für den Echo (2. Generation) gibt es eine [eigene Anleitung](install.md).

| Gerät | Weg |
| --- | --- |
| Show 5, 1. Generation (`checkers`) | [mit dem Programm](#auf-einem-show-5-der-1-generation-installieren) |
| Show 5, 2. Generation (`cronos`) | [mit dem Installationsprogramm](#auf-einem-show-5-der-2-generation-installieren) |
| Show 8, 2. Generation (`athena`) | [mit dem Installationsprogramm](#auf-einem-show-8-der-2-generation-installieren) |
| Show 8, 1. Generation (`crown`) | noch kein Reverbox-Paket |

> [!WARNING]
> **Das Entsperren nutzt eine Lücke im Bootloader und kann den Show dauerhaft unbrauchbar machen.** Nimm ein Gerät,
> dessen Verlust du verschmerzt. Lass das Netzteil angeschlossen und zieh das USB-Kabel nicht, während geschrieben wird.

## Auf einem Show 5 der 1. Generation installieren

Ein Programm erkennt den Show am USB-Kabel, sichert ihn und installiert Reverbox. Du brauchst keine Befehle.

**Voraussetzungen**

- Ein entsperrter Show 5 der 1. Generation mit TWRP, einem kleinen Wiederherstellungssystem, und sein Netzteil.
- Ein USB-Kabel mit Datenadern.
- Ein Computer mit Windows, macOS oder Linux, Internetverbindung und mehreren GB freiem Speicherplatz.
- Unter macOS und Linux: [Python](https://www.python.org/downloads/) 3.8 oder neuer. Unter Windows nichts weiter.
- Home Assistant mit der ESPHome-Integration. Sie ist bereits enthalten.

**Entsperren**

Das Entsperren ist ein eigener Schritt davor. Folge dem XDA-Beitrag
[amonet-checkers](https://xdaforums.com/t/unlock-root-twrp-unbrick-amazon-echo-show-5-1st-gen-2019-checkers.4762900/).
Das Startlogo von Reverbox setzt das Programm nur nach amonet-checkers 2.0.1. Sonst bleibt das Logo unverändert.

**Installieren**

1. Lade `Reverbox-<Version>.zip` aus dem [neuesten Release](https://github.com/kewe87/reverbox/releases/latest).
2. Entpacke die ganze ZIP-Datei.
3. Verbinde den Show mit dem USB-Datenkabel mit dem Computer.
4. Zieh am Show das Netzteil ab.
5. Halte die Taste **Lauter** gedrückt und steck das Netzteil wieder ein.
6. Lass los, wenn TWRP auf dem Bildschirm erscheint.
7. Windows: Doppelklicke auf `Reverbox.cmd`. macOS und Linux: Führe im entpackten Ordner `sh reverbox.sh` aus.
   Zuerst fragt das Programm nach der Sprache. Tippe **1** für Deutsch oder **2** für Englisch, oder drücke Enter.
8. Warte, während das Programm den Show sichert und die Sicherung prüft.
9. Lies die Warnung. Antworte mit **j**, um zu installieren. Alle Daten auf dem Show werden gelöscht.
10. Gib den Namen deines WLANs, das Passwort und einen Namen für den Show ein.
11. Lass Strom und USB-Kabel angeschlossen, bis das Programm fertig ist.

**Ergebnis:** Das Programm meldet `Fertig. Reverbox läuft.` und nennt den Ordner mit der Sicherung.

> [!IMPORTANT]
> Behalte den Ordner `Reverbox-Backup` in deinem Benutzerordner. Die Sicherung darin lässt sich nicht ersetzen. Sie
> enthält Daten deines Geräts: Gib sie nicht weiter.

**Wenn es nicht klappt**

| Was das Programm sagt | Was du tust |
| --- | --- |
| Noch kein Show zu sehen | Nimm ein Datenkabel, prüfe, ob TWRP zu sehen ist, und folge den genannten Schritten für Treiber oder USB-Rechte. Das Programm wartet weiter. |
| Lass den Strom dran, zieh ihn nicht ab | Zieh das Netzteil nicht ab und starte den Show nicht neu. Steck nur das USB-Kabel neu und starte das Programm erneut: Es repariert den Bootloader zuerst. |
| Windows fehlt der Treiber | Installiere den genannten Treiber, wie das Programm es beschreibt. |
| Dein Benutzer darf nicht zugreifen (Linux) | Gib die zwei genannten Zeilen in einem Terminal ein und steck das Kabel neu. |
| Der Show hat sich nicht gemeldet | Prüfe, ob das Kabel Daten überträgt und ob TWRP zu sehen ist. |
| Der Bootloader ist gesperrt | Entsperre den Show zuerst. |
| Der Show ist noch nicht fertig | Starte ihn nicht neu. Starte das Programm erneut und wähle **Weitermachen**. |

**Altes System zurückspielen:** Starte TWRP und das Programm erneut, mit demselben Computer. Wähle
**Altes System (Fire OS) zurückspielen**. Alle Daten auf dem Show gehen dabei verloren.

Danach geht es bei [Show in Home Assistant hinzufügen](#show-in-home-assistant-hinzufügen) mit den Schritten 1 und 2
weiter.

## Voraussetzungen für die 2. Generation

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

Dieselbe ZIP-Datei enthält das Programm `Reverbox.cmd` für den Echo (2. Generation) und den Show 5 der
1. Generation. Die Shows der 2. Generation erkennt es, installiert sie aber nicht.

## Show der 2. Generation entsperren

Folge dem XDA-Beitrag zu deinem Modell. Danach hat der Show TWRP, ein kleines Wiederherstellungssystem.

- Show 5: [amonet-cronos](https://xdaforums.com/t/unlock-root-twrp-unbrick-amazon-echo-show-5-2nd-gen-2021-cronos.4772596/).
  Nimm Version 2.0.1.
- Show 8: [athena](https://xdaforums.com/t/unlock-root-twrp-unbrick-amazon-echo-show-8-2nd-gen-2021-athena.4804958/).
  Verbinde den Show vor dem Entsperren nicht mit dem WLAN, damit Fire OS sich nicht aktualisiert.

## Auf einem Show 5 der 2. Generation installieren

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

## Auf einem Show 8 der 2. Generation installieren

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

- Show 5 der 1. Generation: Die Einrichtung mit `Reverbox.cmd` ist an einem Gerät getestet, von einem Windows-Rechner
  aus. Der Rückweg zu Fire OS ist noch nicht an einem Gerät getestet.
- Shows der 2. Generation: Die Installation mit diesen Programmen ist noch nicht vollständig an einem echten Gerät
  getestet.
- Der Rettungsmodus der Shows ist, aus einem Release installiert, noch nicht an einem Gerät getestet.
- Beim Show 5 gibt es `--for-someone-else` und `--let-home-assistant-add` nicht.
