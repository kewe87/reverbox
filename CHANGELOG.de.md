# Änderungen

<a href="CHANGELOG.md"><img src="images/flag-gb.svg" alt="English" height="18"></a> &nbsp; <img src="images/flag-de.svg" alt="Deutsch" height="18">

Alle wichtigen Änderungen an Reverbox. Eine Version besteht aus Jahr, Monat und laufender Nummer im Monat:
`2026.12.2` ist die zweite Veröffentlichung im Dezember 2026. Jeder Abschnitt nennt die TECHO5-Version, auf der er
aufbaut.

## 2027.1.4

Veröffentlicht am 2. Januar 2027 · [Release und Dateien](https://github.com/kewe87/reverbox/releases/tag/v2027.1.4)

Diese Version baut wie 2027.1.3 auf TECHO5 auf, mit dessen ausgewählten Korrekturen aus v1.6.94. Neu gegenüber
2027.1.3:

### 📱 Android-Tablets

- Reverbox gibt es jetzt auch für Android-Tablets, als App `reverbox-panel-v2027.1.4.apk`. Sie liegt ab jetzt jedem
  Release bei, mit derselben Versionsnummer. So geht es:
  [Reverbox auf einem Android-Tablet installieren](docs/install-tablet.de.md).

## 2027.1.3

Veröffentlicht am 2. Januar 2027 · [Release und Dateien](https://github.com/kewe87/reverbox/releases/tag/v2027.1.3)

Diese Version baut wie 2027.1.2 auf TECHO5 auf, mit dessen ausgewählten Korrekturen aus v1.6.94. Neu gegenüber
2027.1.2:

### 📺 Echo Show 5 und 8

- Der Weckton kommt jetzt auch, wenn im Raum ein gleichmäßiges Geräusch läuft, etwa eine Dunstabzugshaube. Bisher
  wurde es für Weitersprechen gehalten.

## 2027.1.2

Veröffentlicht am 2. Januar 2027 · [Release und Dateien](https://github.com/kewe87/reverbox/releases/tag/v2027.1.2)

Diese Version übernimmt ausgewählte Korrekturen aus TECHO5 v1.6.94. Neu gegenüber 2027.1.1:

### 📺 Echo Show 5 und 8

- Vorbereitet für ein Dashboard, das mit der Startansicht *Browser* sofort da ist, wenn du den Show ansprichst oder
  jemand ins Zimmer kommt, und bei dunklem Bildschirm angehalten statt beendet wird. Die Firmware ist dafür bereit; das
  nötige Add-on Reverbox View folgt gesondert.
- Nach einem Neustart lädt das Dashboard auch bei dunklem Bildschirm. Das Startlogo bleibt nicht mehr stehen.
- Steht die Nachtzeit auf *Never*, gelten auch alte Wochenend-Zeiten nicht mehr.
- Ein DLNA-Video, dessen Ton erst später beginnt, läuft weiter.

### 🗣️ Sprache und Ton, alle Geräte

- „Stopp“ bricht eine Anfrage auch ab, während das Gerät noch auf die Antwort wartet.
- Über Musik löst das Stoppwort seltener versehentlich aus.
- Die Stille vor dem ersten Wort einer Antwort entfällt.
- Spricht jemand leise, antwortet das nächste Gerät zuverlässiger. Aktualisiere dafür alle Geräte.
- Die Erkennung des Weckworts und FLAC-Musik brauchen weniger Rechenleistung.
- AirPlay: Ein Gerät, das du in einer Gruppe anhältst, kann wieder einsteigen.
- Bluetooth-Proxy: Kommt keine brauchbare Verbindung zustande, kann Home Assistant ein anderes Gerät nehmen.

## 2027.1.1

Veröffentlicht am 2. Januar 2027 · [Release und Dateien](https://github.com/kewe87/reverbox/releases/tag/v2027.1.1)

Diese Version baut auf TECHO5 v1.6.91 mit eigenen Änderungen von Reverbox auf. Die Sprachsoftware gehört jetzt zu
Reverbox und liegt in diesem Repository. Neu gegenüber 2026.12.4:

### 📺 Echo Show 5 (1. und 2. Generation) und Echo Show 8 (2. Generation)

- Zum ersten Mal bringt ein Release auch sie: System, Kernel (Linux 6.18.71) und Sprachdienst, signiert wie beim Echo.
- Ein Show, auf dem schon Reverbox läuft, aktualisiert sich in Home Assistant.
- Einen Show 5 der 1. Generation richtest du mit dem Programm ein: `Reverbox.cmd` starten und den Show per USB
  anschließen. Das gelang an einem Gerät, von einem Windows-Rechner aus. Der Rückweg zu Fire OS und der Rettungsmodus
  sind an diesem Modell noch nicht getestet.
- Einen Show der 2. Generation ohne Reverbox richtest du mit den Installationsprogrammen aus der ZIP-Datei ein:
  [Reverbox auf einem Echo Show installieren](docs/install-show.de.md). Sie sind noch nicht an einem echten Gerät
  getestet. Beim Show 5 erscheint für einige Minuten TECHO5 als Zwischenschritt.
- Beim Start zeigen die Shows das Logo auf schwarzem Grund.
- Die Meldungen der Installationsprogramme nennen Reverbox.
- Mit der Startansicht *Browser* öffnet ein Wisch von oben direkt die Einstellungen; schließt du sie, ist das
  Dashboard sofort wieder da.
- Die Grafik ist neuer: Mesa 26.3.3.
- Die Startabbilder der Shows enthalten den Lader für den Rettungsmodus. Die Dateien des Rettungsmodus selbst
  liegen beim Release. Vorerst sind sie nur für Fortgeschrittene:
  [so geht es](docs/building.md#rescue-mode-package-of-a-show) (englisch).
- Der Show 8 der 1. Generation wird nicht unterstützt. Die Programme lehnen ihn ab, ohne etwas zu schreiben.
- Ihr Quellcode liegt in [show/](show/), aus einem Stand übernommen mit `tools/import-show.py`.

### ⚠️ Vor dem Update wichtig

- 🔇 **„Weckwort während der Antwort“ ist nach dem Update aus.** Du schaltest es wieder ein mit dem Schalter *Wake word
  during replies* in Home Assistant.
- 🗣️ **Amazons Weckwort gibt es nicht mehr.** Hattest du es gewählt, hört der Echo jetzt auf das eingebaute Wort mit
  demselben Namen, zum Beispiel Alexa. Gibt es keines, springt ein anderes Wort ein, und *Wake word problem* in Home
  Assistant sagt es dir. Dort kannst du jederzeit ein anderes wählen.
- 🧩 **Add-ons mit Netzzugriff brauchen Linux 6.18.** Läuft dein Echo noch mit Linux 6.1, starte das Reverbox-Programm
  am PC: Es spielt 6.18 über WLAN auf. Die Karte des Add-ons sagt dir, wenn das der Fall ist.
- ↩️ **Zurück zu 2026.12.4?** Hast du inzwischen ein Add-on mit Netzzugriff aktualisiert, installiere es in der alten
  Fassung neu.

### 🩹 Behoben

- Der Ring bleibt an, wenn das Weckwort eine Antwort unterbricht oder ein Update länger dauert.
- Musik über Sendspin in FLAC kann den Speicher nicht mehr füllen: Wartender Ton ist begrenzt.
- Nach einer Rückfrage aus Home Assistant hört sich das Gerät nicht mehr selbst: Es nimmt den Ton für
  Anschlussfragen statt des Wecktons.
- Echo 2. Generation: Eine abgelaufene WLAN-Bindung wird wieder gelöst.
- Echo Shows: Absturz der Bildausgabe bei bestimmten Videobreiten.
- Echo Shows: Nach einem Neustart wacht der Bildschirm wieder auf, wenn jemand da ist.
- Echo Shows: Sie melden sich in Home Assistant mit dem Hersteller Reverbox.

### 🧹 Entfallen

Das gehört nicht mehr zu Reverbox, und die zugehörigen Einträge in Home Assistant verschwinden mit:

- Snapcast
- das Babyfon
- der Zugriff auf die Bedienung des Echos durch andere Programme (Fern-Schnittstelle)
- das Teilen von Einstellungen zwischen Echos
- die direkte Verbindung zu einem Online-Assistenten ohne Home Assistant (Timer, Wecker, Stopp und Uhrzeit gehen weiter
  auch ohne Home Assistant, mit einem eigenen Server für die Spracherkennung)
- Amazons Weckwort

### 🔧 Geändert

- ⬆️ **Grundsystem:** Alpine Linux 3.25.1 mit neueren Paketen.
- 🎧 **Bluetooth** ist neuer: BlueZ 5.88 und bluez-alsa 5.
- 🎞️ **FFmpeg** ist neuer: 9.1.
- 🎵 **AirPlay** ist neuer: Shairport Sync 5.9.
- 📶 Die **WLAN-Anmeldung** ist neuer: wpa_supplicant 2.12.2.
- 🔒 **Das System ist im Betrieb schreibgeschützt.** Deine Einstellungen und Daten bleiben wie bisher.
- ♻️ **Eine neue Version bleibt erst, wenn der Echo wieder in deinem Netz ist.** Schafft er das nicht, kehrt er zur
  vorigen Version zurück.
- 🗒️ Das Protokoll der Sprachsoftware reicht höchstens eine Woche zurück.
- 🔒 **Sicherheits- und Stabilitätsupdates.**

### ✅ Getestet

- 📶 Der Wechsel von TECHO5 Dot zu Reverbox über WLAN ist jetzt an einem echten Echo der 2. Generation gelungen.

## 2026.12.4

Veröffentlicht am 29. Dezember 2026 · [Release und Dateien](https://github.com/kewe87/reverbox/releases/tag/v2026.12.4)

Diese Version baut auf TECHO5 Dot v1.0.117 und den Änderungen dort seither auf. Die Sprachsoftware ist dieselbe wie in
2026.12.3. Neu gegenüber 2026.12.3:

### ✨ Neu

- 🧰 **Ein Programm zum Aktualisieren, Einrichten und Retten.** Lade `Reverbox-v2026.12.4.zip`, entpacke die Datei und
  doppelklicke auf `Reverbox.cmd` (macOS und Linux: `sh reverbox.sh`). Unter Windows holt es selbst, was fehlt.
- 🔎 Es **findet deine Echos** im WLAN.
- 🛟 Es erkennt einen Echo im [Rettungsmodus](docs/rescue.md) und **repariert ihn**.
- 🔌 **Ersteinrichtung über das USB-Kabel.** Dafür musst du den Echo öffnen und löten. ⚠️ Noch nicht am echten Gerät
  getestet. Siehe [Installationsanleitung](docs/install.md) (englisch).
- 📶 **Von TECHO5 Dot zu Reverbox über WLAN**, ganz ohne USB-Kabel. Das Programm sichert den Echo vorher; Name, WLAN,
  Home-Assistant-Schlüssel und Einstellungen bleiben. ⚠️ Noch nicht am echten Gerät getestet.
  Siehe [Von TECHO5 Dot kommen](docs/install.md#coming-from-techo5-dot) (englisch).

### 🔧 Geändert

- 🐧 **Neuinstallationen gehen direkt auf Linux 6.18.** Nur der Rettungsmodus nutzt Linux 6.1.
- 💡 Geht direkt nach einem Update ein Start verloren, bevor der Rettungsmodus geprüft ist, bleibt der Echo auf
  Linux 6.18.
- ✅ **Releases werden von GitHub gebaut und signiert**, mit einem Herkunftsnachweis.
- 📄 Die Lizenztexte und die Datei [NOTICE](NOTICE) liegen jedem Release bei.

## 2026.12.3

Veröffentlicht am 29. Dezember 2026 · [Release und Dateien](https://github.com/kewe87/reverbox/releases/tag/v2026.12.3)

Diese Version baut auf TECHO5 Dot v1.0.117 und den Änderungen dort seither auf. Neu gegenüber 2026.12.2:

### ✨ Neu

- 🩺 **Selbstneustart bei Hängern.** Antwortet das Programm auf dem Echo etwa 90 Sekunden lang nicht mehr, wird es neu gestartet.
  Hilft das nicht, startet der Echo neu, allerdings nur begrenzt oft.
- 📊 **Neue Sensoren** für WLAN-Abbrüche, Tonaussetzer und abgelehnte Weckwörter.
- 📢 **Er sagt, wenn Home Assistant weg ist.** Nach zwei Minuten ohne Verbindung meldet der Echo das nach dem Weckwort
  (auf Deutsch und Englisch, in anderen Sprachen mit einem Ton). Das lässt sich auf der Einrichtungsseite abschalten.
- ⏰ **Auf Wunsch: eigene Geräte** in Home Assistant für Wecker und Timer sowie für die Systemwerte. Ab Werk aus.
  Schalte es wieder aus, bevor du zu einer älteren Version zurückgehst.

### 🔧 Geändert

- 🔒 **Sicherheits- und Stabilitätsupdates.**
- 🐧 **Linux 6.18** für den Echo der 2. Generation. Es kommt nicht mit dem Update in Home Assistant: Du spielst es
  einmal von einem Computer auf, **über WLAN, ohne USB-Kabel und ohne den Echo zu öffnen**. Du brauchst eingeschaltetes
  SSH, `tools/update-boot.py` aus dieser Version und den Ordner `backups/<serial>/` aus deiner Installation. Fehlt der
  Ordner, holt `tools/backup.py` zuerst eine neue Sicherung über SSH. Siehe
  [Updating the boot image](docs/details.md#updating-the-boot-image) (englisch). Der Rückweg auf Linux 6.1 bleibt offen:
  `tools/update-boot.py ... --linux-61`.
- 📅 **Länger gepflegt.** Linux 6.18 ist ein Kernel mit langer Pflege: Seine Entwickler planen Sicherheitsupdates bis
  Dezember 2028, ein Jahr länger als für Linux 6.1. Auf den Echo kommen sie mit neuen Reverbox-Versionen und
  `tools/update-boot.py`.
- 🛟 **Der [Rettungsmodus](docs/rescue.md) ist immer dabei**, bei jeder Installation und beim Wechsel auf Linux 6.18.
  `update-boot.py` richtet ihn zuerst ein oder bringt ihn auf den neuesten Stand, testet ihn auf dem Echo und schreibt
  Linux 6.18 erst nach bestandenem Test. Startet das neue Boot-Image nicht sauber, spielt der Rettungsmodus das ganze
  letzte funktionierende zurück, nicht nur den Kernel. Auf seiner Seite kannst du außerdem zum anderen System wechseln,
  das auf dem Echo liegt, oder eine signierte Reverbox-Version neu einspielen. Die Option `--no-rescue` des
  Installationsprogramms entfällt.
- 🔑 **Sicherere Einrichtung.**
  - Gibst du einen Browser für die Einrichtungsseite frei, zeigen der Browser und der Echo denselben vierstelligen Code.
    Prüfe, ob beide gleich sind.
  - Ein neuer Echo hat noch keinen Schlüssel. Das erste Home Assistant kann ihn nur in den ersten 30 Minuten nach einem
    Start hinzufügen. Danach musst du es selbst freigeben.
- 💡 **Schnelleres Licht.** Es geht an, sobald das Weckwort erkannt ist. Der Ton wartet weiter auf die Prüfung durch
  Home Assistant.
- 📦 **Neue Installationen** starten mit Linux 6.1. Wechsle danach mit `update-boot.py` auf 6.18.

### ⚠️ Gut zu wissen bei Linux 6.18

- 📶 **WLAN wechseln:** Halte die Stummtaste fünf Sekunden lang und schicke das neue WLAN über Bluetooth, aus Home
  Assistant oder von [improv-wifi.com](https://www.improv-wifi.com) ([Anleitung](docs/details.md#changing-wi-fi),
  englisch). Unter Linux 6.18 haben wir das noch nicht ausprobiert.
- 🏨 **WLANs mit Anmeldeseite**, zum Beispiel im Hotel: Unter Linux 6.18 kann der Echo den eigenen Hotspot nicht öffnen,
  über den er diese Seite sonst an dein Handy weiterreicht.
- 🛟 **Der Rettungsmodus springt ein, wenn ein neues Boot-Image nicht startet.** Startet das neue Boot-Image, aber das WLAN
  nicht, wechselt der Echo nicht von selbst zurück: siehe
  [Updating the boot image](docs/details.md#updating-the-boot-image) (englisch).

## 2026.12.2 (Beta)

Veröffentlicht am 26. Dezember 2026 · [Release und Dateien](https://github.com/kewe87/reverbox/releases/tag/v2026.12.2)

Diese Version baut auf TECHO5 Dot v1.0.116 und den Änderungen dort seither auf. Neu gegenüber 2026.12.1:

### ✨ Neu

- Ein Schalter in Home Assistant für jedes installierte Add-on, um es anzuhalten und zu starten. Danke an gitze.

### 🚀 Verbessert

- „Stop“ wird deutlich besser verstanden, während der Lautsprecher selbst spricht.
- Das Hilfsprogramm für Amazons Weckwörter ist kleiner.

### 🐞 Behoben

- Prüft Home Assistant das Weckwort, blitzt der Lichtring bei einem abgelehnten Weckwort nicht mehr auf. Er geht erst
  an, wenn Home Assistant das Weckwort annimmt.
- Musik aus Music Assistant bleibt nicht mehr stumm, wenn die Uhr erst gestellt wird, nachdem die Musik schon
  eingereiht war. Snapcast richtet sich jetzt nach derselben Zeit.
- Nach dem Aus- und Einschalten des Sendspin-Schalters findet Music Assistant den Lautsprecher wieder.
- Startet der AirPlay-Empfänger neu, bleibt der Ton im Takt und wird nicht mehr zu lautem Rauschen.
- Ein Add-on, das beim Starten noch am Anhalten ist, startet jetzt wieder.
- Auf der Einrichtungsseite bleiben geöffnete Einstellungen offen, während ein Add-on installiert oder der Lautsprecher
  aktualisiert wird.

## 2026.12.1 (Beta)

Veröffentlicht am 25. Dezember 2026 · [Release und Dateien](https://github.com/kewe87/reverbox/releases/tag/v2026.12.1)

Die erste öffentliche Version, nur für den Echo der 2. Generation. Sie baut auf TECHO5 Dot v1.0.115 auf. Neu gegenüber
dieser Version:

### 🔒 Sicherheit

- Sicherheits- und Stabilitätsupdates.
- Updates werden nur mit dem Signaturschlüssel von Reverbox angenommen.

### ✨ Neu

- **Ein eigener Kernel mit Linux 6.1** auf aktuellem Stand (6.1.196).
- Wer von TECHO5 Dot kommt, installiert einmal neu von einem Computer aus: siehe
  [Coming from TECHO5 Dot](docs/install.md#coming-from-techo5-dot) (englisch).
- Der Kernel mit Linux 6.1 unterstützt ein eigenes WLAN des Lautsprechers.
- **Rettungsmodus**: ein kleines zweites System mit eigenem geschütztem WLAN und einer Reparaturseite. Es installiert
  Firmware aus diesem Repository, von einem Link oder aus einer Datei und läuft auf demselben Kernel 6.1. Das
  Installationsprogramm richtet es im selben Durchgang ein, und der Lautsprecher testet es, bevor er sich darauf
  verlässt ([docs/rescue.md](docs/rescue.md), englisch). Solange es da ist, startet Fire OS nicht mehr, bis du es
  entfernst.
- **Automatische Updates im Leerlauf**: Der Lautsprecher kann stündlich nach Updates suchen und sie installieren, wenn
  ihn niemand benutzt. Er wartet auf Musik, Gespräche und das Babyfon.
- **Mikrofonabgleich ab Werk**: Die sieben Mikrofone jedes Echos wurden in der Fabrik vermessen. Reverbox liest diese
  Werte aus dem Gerät und gleicht die Mikrofone damit ab.
- Eine schärfere Mikrofonmischung zum Ausprobieren (*Superdirective beam*).

### 🚀 Verbessert

- Ein eigener gesprochener Weckton wird vor der Spracherkennung aus der Aufnahme herausgeschnitten.
- Musik aus Music Assistant im Takt zu halten kostet weniger Rechenzeit, und WLAN-Prüfungen unterbrechen sie nicht mehr.
- *Music during a turn: Pause* gilt jetzt auch für Musik aus Music Assistant (Sendspin): Vom Rufen bis zum Ende des
  Gesprächs ist es im Raum still, während die Musik weiterläuft. Spielt der Raum in einer Gruppe, wird er nur leiser.

### 🗑️ Entfernt

- Spotify Connect auf dem Gerät. Spotify läuft stattdessen über Music Assistant.
- Dateien für andere Echo-Modelle gehören nicht zu den Veröffentlichungen.

### ⚠️ Bekannte Grenzen

- Bisher auf zwei Geräten getestet. Das Installationsprogramm lief nur in Simulationen, noch nicht auf einem Gerät.
- Unter Linux 6.1 sind das eigene WLAN (auch das des Rettungsmodus), AirPlay 2 und Bluetooth noch nicht ausprobiert.
- Linux 6.1 hat keine USB-Konsole.
- Der Rettungsmodus ist neu und hat noch keinen defekten Lautsprecher repariert. Lass die Drähte dran, bis du ihn
  ausprobiert hast.
