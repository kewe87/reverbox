<p align="center">
  <img src="docs/images/banner.png" alt="Reverbox: freie Sprachsteuerung für den Echo, den du schon hast. Gemacht für Home Assistant." width="860">
</p>

<p align="center">
  <a href="README.md"><img src="images/flag-gb.svg" alt="English" height="18"></a> &nbsp; <img src="images/flag-de.svg" alt="Deutsch" height="18">
</p>

<p align="center">
  <a href="https://github.com/kewe87/reverbox/releases"><img alt="Release" src="https://img.shields.io/github/v/release/kewe87/reverbox?include_prereleases&label=release&color=DE8F3C&labelColor=0F2A2C"></a>
  <img alt="Status: stabil" src="https://img.shields.io/badge/status-stabil-DE8F3C?labelColor=0F2A2C">
  <img alt="Geräte: Echo 2. Generation, Echo Show 5 der 1. und 2. Generation, Echo Show 8 der 2. Generation, Android-Tablets" src="https://img.shields.io/badge/Ger%C3%A4te-Echo%202.%20Gen.%20%7C%20Show%205%201.%20%26%202.%20Gen.%20%7C%20Show%208%202.%20Gen.%20%7C%20Android--Tablets-DE8F3C?labelColor=0F2A2C">
  <a href="LICENSE"><img alt="Lizenz: MIT" src="https://img.shields.io/badge/lizenz-MIT-DE8F3C?labelColor=0F2A2C"></a>
</p>

<p align="center">
  <a href="#erste-schritte">Erste Schritte</a> ·
  <a href="#was-du-bekommst">Was du bekommst</a> ·
  <a href="#stand">Stand</a> ·
  <a href="#was-woher-kommt">Was woher kommt</a> ·
  <a href="CHANGELOG.de.md">Änderungen</a> ·
  <a href="#lizenz">Lizenz</a>
</p>

---

**Reverbox: das eigenständige Betriebssystem für Echo-Geräte. Die besten freien Bausteine, aktuell gehalten,
abgesichert und eng mit [Home Assistant](https://www.home-assistant.io) verbunden.**

Es ersetzt Fire OS und Alexa durch ein kleines Linux-System. Dein Echo wird zum Sprachgerät und Musikspieler, und ein
Echo Show zeigt außerdem dein Dashboard.

| Gerät | Stand |
|---|---|
| Echo 2. Generation (2017, Modell **XC56PY**) | Veröffentlicht |
| Echo Show 8 2. Generation | Veröffentlicht; [Installationsprogramm](docs/install-show.de.md) noch nicht an einem Gerät getestet |
| Echo Show 5 2. Generation | Veröffentlicht; [Installationsprogramm](docs/install-show.de.md) noch nicht an einem Gerät getestet |
| Echo Show 5 1. Generation | Veröffentlicht; [Einrichtung mit dem Programm](docs/install-show.de.md#auf-einem-show-5-der-1-generation-installieren), an einem Gerät getestet |
| Android-Tablet (ARM, Android 7.1 oder neuer) | [Eine App](docs/install-tablet.de.md), die jedem Release beiliegt, installiert über `adb`; Android bleibt |

Andere Echo-Geräte werden nicht unterstützt. Reverbox ist für alle, die Home Assistant betreiben.

> [!WARNING]
> **Für einen neuen Echo der 2. Generation musst du löten, und dieser Weg ist noch nicht an einem echten Gerät
> getestet.** Er hat außen keine USB-Buchse: Du öffnest ihn und lötest drei Drähte an. Das Entsperren nutzt eine Lücke
> im Bootloader und kann den Lautsprecher dauerhaft unbrauchbar machen. Nimm nur ein Gerät, dessen Verlust du
> verschmerzt. Ein Echo mit Reverbox aktualisiert sich über WLAN. Ein Echo mit
> [TECHO5 Dot](docs/install.md#coming-from-techo5-dot) wechselt über WLAN zu Reverbox.

## Voraussetzungen

Die Tabelle gilt für den Echo der 2. Generation. Was du für einen **Echo Show 5 oder 8** brauchst, steht in der
[Anleitung für die Echo Shows](docs/install-show.de.md); dort musst du nichts löten.

| | |
|---|---|
| **Echo** | Amazon Echo 2. Generation mit Netzteil, mit Fire OS 6 (die Anleitung zeigt das Update von Fire OS 5) |
| **Werkzeug** | Für einen neuen Echo: Lötkolben und ein USB-Kabel mit Datenadern, das du aufschneiden kannst |
| **Computer** | Windows, macOS oder Linux, mit Internet und einem SSH-Programm (bei aktuellen Systemen dabei). macOS und Linux brauchen außerdem Python 3.8 oder neuer |
| **Konten** | Ein kostenloses XDA-Konto für den Download zum Entsperren |
| **Smart Home** | Ein laufendes Home Assistant mit der ESPHome-Integration (bereits enthalten) |
| **Zeit** | Mehrmals bis zu etwa zehn Minuten Wartezeit, etwa 30 Minuten für die freiwillige Vollsicherung, dazu Öffnen und Löten |

## Erste Schritte

Ein Programm richtet einen neuen Echo der 2. Generation ein, aktualisiert ihn und installiert ihn neu. Laden,
entpacken, doppelklicken. Für die Echo Shows liegen eigene Installationsprogramme im selben Download:
[Reverbox auf einem Echo Show installieren](docs/install-show.de.md).

1. Lade `Reverbox-<Version>.zip` aus dem [neuesten Release](https://github.com/kewe87/reverbox/releases/latest).
2. Entpacke die ZIP-Datei vollständig.
3. Starte das Programm:
   - Windows: Doppelklicke auf `Reverbox.cmd`.
   - macOS und Linux: Öffne ein Terminal im Ordner und gib `sh reverbox.sh` ein.
4. Folge den Anweisungen am Bildschirm. Bei einem neuen Echo führen sie durch Kabel, Entsperren und Installation. Ein
   Echo mit TECHO5 Dot braucht beides nicht: Das Programm stellt ihn über WLAN um.

Danach zeigt das Programm den Schlüssel für Home Assistant und wie du den Echo dort hinzufügst.

Lies die [Installationsanleitung](https://github.com/kewe87/reverbox/wiki/Installation-Deutsch) ganz, bevor du das
Gehäuse öffnest. Weiter unten in der [englischen Anleitung](docs/install.md) stehen die Befehle für Fortgeschrittene.

Spätere Updates erscheinen in Home Assistant wie bei jedem anderen Gerät. Für Kernel und Rettungsmodus startest du das
Programm erneut. Behalte den Ordner `backups` im Ordner des Programms und gib ihn nicht weiter.

## Was du bekommst

|     |     |
|---|---|
| 🐧 **Ein aktueller Kernel** | Reverbox läuft mit Linux 6.18, einem Langzeit-Kernel. Beim Echo der 2. Generation läuft der Rettungsmodus mit Linux 6.1. |
| 🔒 **Abgesichert und privat** | Nur signierte Updates, eine Firewall, strengere Systemeinstellungen und SSH ab Werk aus. Kein Amazon-Konto, keine Telemetrie. Von sich aus geht der Echo nur für Updates, Add-ons und die Uhrzeit ins Internet. Ohne Verbindung zu Home Assistant ruft er außerdem kurz eine Testadresse von Google auf, um eine Anmeldeseite zu erkennen. |
| 🎙️ **Sprache nach deinen Regeln** | Das Weckwort erkennt das Gerät selbst. Was du sagst, geht an dein Home Assistant und die dort gewählte Sprachverarbeitung. |
| 🎵 **Musik** | Ein Mediaplayer in Home Assistant. Spielt aus Music Assistant, über AirPlay 2 und vom Handy über Bluetooth. |
| 🖥️ **Dashboard** | Ein Echo Show zeigt dein Home-Assistant-Dashboard in einem Browser. |
| 💡 **Der ganze Echo** | Licht, Tasten, Lichtsensor und Mikrofone erscheinen in Home Assistant. Beim Echo der 2. Generation werden die Mikrofone mit den Werkswerten deines Geräts abgeglichen. |
| 🔄 **Updates, die auf dich warten** | Signierte Updates, die sich selbst installieren können, sobald niemand das Gerät nutzt. Startet eine neue Version nicht richtig, kehrt der Echo zur vorigen zurück. |
| 🛟 **Rettungsmodus** | Ein zweites System zum Reparieren über WLAN, falls das erste nicht mehr startet. |

## Stand

Was sich in jeder Version geändert hat, steht im Änderungsprotokoll:
<a href="CHANGELOG.md"><img src="images/flag-gb.svg" alt="English" height="18"></a> &nbsp; <a href="CHANGELOG.de.md"><img src="images/flag-de.svg" alt="Deutsch" height="18"></a>

**An Geräten getestet**

- Echo 2. Generation: Linux 6.18 läuft auf zwei Geräten im Alltag, darunter ein Test über 24 Stunden ohne Fehler.
- Echo 2. Generation: Der Wechsel auf 6.18 über WLAN samt Einrichtung und Test des Rettungsmodus gelang auf zwei Geräten.
- Echo Show 8 und Show 5 der 2. Generation: Sie laufen auf unseren Geräten.
- Echo Show 5 der 1. Generation: Die Einrichtung mit dem Programm gelang an einem Gerät, von einem Windows-Rechner aus.

**Bekannte Einschränkungen**

- Echo Shows: Die Installation eines Shows der 2. Generation mit den Show-Programmen, das Update aus einem Release und
  der Rettungsmodus aus einem Release sind noch nicht an einem Gerät getestet. Der Show 8 der 1. Generation wird nicht
  unterstützt.
- Echo Show 5 der 1. Generation: Der Rückweg zu Fire OS und der Rettungsmodus sind noch nicht an einem Gerät getestet.
- Eine Neuinstallation mit dem aktuellen Installationsprogramm ist noch nicht an einem Gerät getestet.
- Die Ersteinrichtung eines Echo der 2. Generation über das USB-Kabel ist noch nicht an einem echten Gerät getestet.
- Das eigene WLAN des Rettungsmodus ist noch nicht an einem Gerät getestet.
- Echo 2. Generation: Das WLAN über Bluetooth zu ändern, ist mit Linux 6.18 noch nicht getestet.
- Echo 2. Generation: AirPlay 2 und Musik über Bluetooth sind mit Linux 6.x noch nicht getestet.
- Echo 2. Generation: Mit Linux 6.18 kann er keinen eigenen Hotspot für Netze mit Anmeldeseite öffnen.

Weitere Grenzen stehen in [den Einzelheiten](docs/details.md#linux-618-and-61-on-the-echo-2nd-gen) (englisch).

## Hilfe

| Unterlagen | |
|---|---|
| [Wiki](https://github.com/kewe87/reverbox/wiki) | Installation, Home Assistant, Updates, Rettungsmodus und Fehlersuche, deutsch und englisch |
| [Installation](docs/install.md) | Werkzeug, Verkabelung, Entsperren, erster Start (englisch) |
| [Installationsprogramm und Rückweg](docs/details.md) | Alle Optionen und der Weg zurück zu Fire OS (englisch) |
| [Rettungsmodus](docs/rescue.md) | Funktionsweise (englisch) |
| [Hardware](docs/hardware.md) | Platine, Ton und was wir darüber wissen (englisch) |
| [Selbst bauen](docs/building.md) | Vom Quelltext zum fertigen Image (englisch) |

Wenn etwas nicht klappt, beginne mit der [Fehlersuche](https://github.com/kewe87/reverbox/wiki/Troubleshooting).
[Eröffne danach ein Issue](https://github.com/kewe87/reverbox/issues) und nenne deine Version und was du getan hast.
**Sicherheitsprobleme** meldest du vertraulich, wie in [SECURITY.md](SECURITY.md) beschrieben.

## Was wir beigetragen haben

Reverbox ist unser eigenes Projekt. Es baut auf der Arbeit anderer auf und ergänzt Folgendes.

- **Kernel:** Linux 6.18 für den Echo der 2. Generation. Die Kernel aller Geräte halten wir auf dem aktuellen
  Stand von 6.18.
- **Ein Programm**, das einen Echo der 2. Generation einrichtet, aktualisiert und rettet, auch beim Wechsel von TECHO5
  Dot über WLAN. Einen Echo Show 5 der 1. Generation richtet es ebenfalls ein.
- **Rettungsmodus:** Reparatur über WLAN beim Echo der 2. Generation und bei den Echo Shows mit eigener Anzeige.
- **Updates:** GitHub baut und signiert die Releases. Updates können sich installieren, während das Gerät ruht.
- **Add-ons:** Ein Add-on kann die Startansicht stellen und zeigen, worum es in einer Antwort geht. Es meldet seine
  Netzzugriffe an und läuft auf den Echo Shows abgeschottet. Reverbox hat eine eigene Add-on-Quelle.
- **Sprache ohne Home Assistant:** Timer, Wecker, Stopp und Uhrzeit, deutsch und englisch. Dafür brauchst du einen
  eigenen Server für die Spracherkennung.
- **Privatsphäre:** Die Mikrofone können im leeren Raum abschalten. Das Weckwort während einer Antwort ist abschaltbar.
- **Zuverlässigkeit:** Ein hängender Sprachdienst startet neu, Absturzberichte bleiben eine Woche, und Timer klingeln
  auch ohne Home Assistant.
- **Mikrofone des Echo der 2. Generation:** Die Werkswerte je Mikrofon werden angewendet.
- **Aussehen:** die Bildschirmgestaltung Jarvis und der Name Reverbox auf den Echo Shows.
- **Ein kleinerer Kern:** Teile, die wenige nutzen, etwa Cast, Snapcast oder das Babyphone, sind nicht enthalten.

## Was woher kommt

| Teil | Projekt | Lizenz | Was wir geändert haben |
|---|---|---|---|
| Sprachsoftware und Geräteanbindung | [TECHO5](https://github.com/HuskerMinion/techo5) und [TECHO5 Dot](https://github.com/HuskerMinion/techo5-dot) | MIT | Die Beiträge oben. Nicht genutzte Teile sind entfernt. |
| Ursprung der Sprachsoftware | [EchoLocal](https://github.com/ygelfand/echolocal), über TECHO5 | MIT | Als Teil der Sprachsoftware geändert. |
| Kernel, Echo 2. Generation | [LibreEcho-Linux](https://github.com/aslater3/LibreEcho-Linux) auf [Linux](https://git.kernel.org) | GPL-2.0 | Linux 6.18.71 und 6.1 mit späteren stabilen Updates und eigenen Änderungen. |
| Kernel, Echo Shows | [Linux](https://git.kernel.org) 6.18.71 mit Patches von [TECHO5](https://github.com/HuskerMinion/techo5) | GPL-2.0 | Auf 6.18.71 gehoben; beim Show 5 zwei Patches angepasst. |
| Grundsystem | [Alpine Linux](https://alpinelinux.org) 3.25.1 | Je Paket | Pakete unverändert, außer den selbst gebauten. |
| WLAN | [wpa_supplicant](https://w1.fi/wpa_supplicant/) 2.12.2 | BSD-3-Clause | Auf 2.12.2 gehoben, aus dem Quelltext gebaut. |
| AirPlay 2 | [Shairport Sync](https://github.com/mikebrady/shairport-sync) 5.9 und [nqptp](https://github.com/mikebrady/nqptp) | MIT, GPL-2.0 | Auf Shairport Sync 5.9 gehoben. Patches von TECHO5 bleiben, soweit noch nötig. |
| Bluetooth | [BlueZ](https://www.bluez.org) 5.88 | GPL-2.0 | Unverändert. |
| Ton über Bluetooth | [bluez-alsa](https://github.com/arkq/bluez-alsa) 5.0.0 | MIT | Unverändert. |
| Browser, Echo Shows | [WebKitGTK](https://webkitgtk.org) 2.54 | LGPL-2.1, BSD | Unverändert. Er läuft abgeschottet. |
| Verbindung zu Home Assistant | Native API von [ESPHome](https://esphome.io) über [go-esphome-device](https://github.com/ygelfand/go-esphome-device) | MIT | Unverändert. |
| Weckwörter | [microWakeWord](https://github.com/kahrendt/microWakeWord), Go-Engine von [zserge](https://github.com/zserge/microwakeword) | Apache-2.0, MIT | Von uns unverändert. |
| Töne | [Töne der Home Assistant Voice PE](https://github.com/esphome/home-assistant-voice-pe/tree/dev/sounds) | CC BY 4.0 | Von uns unverändert. |
| Programmiersprache | [Go](https://go.dev) 1.27.5 | BSD-3-Clause | Auf 1.27.5 gehoben. |
| Entsperren | [amonet](https://github.com/R0rt1z2) von R0rt1z2 | Nicht enthalten | Unverändert. Du lädst es selbst. |

[NOTICE](NOTICE) nennt weitere Projekte, Bibliotheken und Erkenntnisse, auf denen wir aufbauen, mit Urhebern und
Lizenzen.

All das ist nur möglich dank der großartigen Arbeit der Teams und Gemeinschaften von TECHO5, LibreEcho, ESPHome und
Home Assistant.

## Lizenz

[MIT](LICENSE). Der Linux-Kernel (GPL-2.0) und mehrere Programme in den Images haben eigene Lizenzen;
[NOTICE](NOTICE) nennt sie, mit Urhebern und Fundstelle des Quelltexts.

<sub>Reverbox ist ein unabhängiges Projekt und steht in keiner Verbindung zu TECHO5, LibreEcho, ESPHome, Home Assistant
oder Amazon; keiner davon unterstützt es. Amazon, Echo, Alexa und Fire OS sind Marken von Amazon.com, Inc. oder
verbundenen Unternehmen. Keine Gewähr; du installierst es auf eigenes Risiko.</sub>
