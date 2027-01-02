# Reverbox edition (Echo Show, tablet)

The same firmware, built with a profile. Without the tag nothing changes.

- Daemon: `go build -tags reverbox ./cmd/echod` (in `echod/`).
- Tablet: the Android app carries the daemon built with `-tags panel,reverbox`. A tablet set up before keeps
  its entities and its name in Home Assistant, and takes the Jarvis look once. A tablet listens only while its
  screen is on: **Listen only while the screen is on** is on from the start, and stays off once you turn it off.
  It keeps **Home view keeps the screen**; there is no **Home view** choice. **Bass** and **Treble**, which did
  nothing on a tablet, are gone. The app looks for no updates until Reverbox has releases of it.
- Rootfs: `python3 -B tools/reverbox_rootfs.py <Show rootfs.tar.gz> <out.tar.gz>`, then put the daemon in.
  Build the Show rootfs with `BUILD_TAGS=reverbox` (`tools/linux/deploy-rootfs.sh`): Amazon's wake engine
  is then neither asked for nor put in.
- A test rootfs for a unit reached only by Wi-Fi: build it with `TRIAL_NEEDS_NETWORK=1`
  (`tools/linux/deploy-rootfs.sh`). Its slot then commits only with a network, and goes back to the other
  slot after three boots without one.
- `athena` and `cronos618` take wpa_supplicant 2.12.2 built by `tools/linux/build-wpa-supplicant-show.sh`.
- Boot logo: `tools/install-show.py` and `tools/install-athena.py` put the Reverbox logo into the Show 5 and
  Show 8 boot loader. `--logo techo5` puts TECHO5's in, `--amazon-logo` leaves the logo as it is (Amazon's
  on a first install; the installer does not put Amazon's back later). The Echo 2 has no screen.
- A device already installed keeps the boot loader picture it has: an update does not change it. Running the
  installer again puts the chosen one in.
- The list of what is left out and what is kept out of sight is one file:
  `echod/internal/component/profile_reverbox.go`.
- Version: one number for every Reverbox device, `v2026.12.4`, a test build `v2026.12.5-test1`, stamped
  with `-X .../internal/layout.Version=...` and `-X .../internal/layout.TECHO5Base=v1.6.91`.
- Updates come from the releases of `kewe87/reverbox`, signed with the Reverbox key; TECHO5's releases are
  never offered. A Show takes only the root filesystem of its own board (`arm-athena`, `arm-cronos618`).
- Add-ons come from TECHO5's catalog and from [kewe87 add-ons](https://github.com/kewe87/techo5-addons), which
  is there from the start under a key of its own (`editionSource` in `echod/internal/feature/addons/sources.go`).
  Either can be switched off, and further sources added by their address, on the setup page under Add-ons. An
  add-on is updated only from the source it was installed from.
- [Crash reports](crash-reports.md) stay on the device for a week; Home Assistant shows **Crashes in the
  last 7 days** and **Last crash**.
- A kernel fault restarts an Echo Show after five seconds, where its kernel would otherwise carry on
  damaged, and is then in the crash reports.
- Without Home Assistant, timers, alarms, stop and the time still work by voice once you enter a speech
  recognizer of your own ([setup.md](setup.md#timers-alarms-stop-and-the-time-without-home-assistant)).

## What you see

- **Add-ons are kept apart.** The browser sees only its own files, reaches Home Assistant (the address
  in its settings) and the name server, and nothing else at home. A live picture from another machine:
  name it in the browser's camera setting or in `net.allow` ([addon-api.md](addon-api.md#isolation)).
  Where the box cannot be built, the browser is not started and the device draws the home screen.
- **Home view** (Home Assistant, or Display on the screen): **Browser** (the default) or **Standard**.
  With Browser, an add-on's browser view is the home screen and shows voice turns, timers, alarms,
  notifications, announcements, the doorbell and the night itself; where it does not answer within a
  second, the device draws it. Sounds are always the device's. With Standard the device draws everything.
  Without a browser view installed it is Standard, and the setting says so. It takes the place of
  **Home view keeps the screen** and of the add-on's entry in Clock style.
- **Not included:** playing to the device straight from the Spotify app, Tailscale, Snapcast, Google Cast,
  Amazon's Alexa wake word, a voice assistant without Home Assistant (own AI servers, realtime voice), the
  Tessera screen, the Deck page (OBS), the baby monitor, the Echo Wall Clock, the access for your own
  scripts, copying settings between devices, built-in NetBird. None of this is in the program. Spotify
  through Music Assistant still works. Spotify, Tailscale and NetBird come as add-ons.
  - A wake word saved as one of Amazon's is replaced by the standard one, and **Wake word problem** says so.
  - A dashboard saved as Tessera shows as Off.
  - A conversation with an add-on still counts toward a daily limit: 30 minutes, or what was saved. Change
    it on the add-on's card under **Wake words it answers**; all add-ons share it.
- **Calls while asleep:** while the Sleep sensor has the device asleep, a call from another device is
  turned away as with do not disturb, Drop In included. A call over the phone line comes in without
  ringing and does not light the screen or the ring; a tap on the screen shows it. Quiet hours alone do
  not silence calls, and without a Sleep sensor nothing changes.
- **Mute the microphone in an empty room** (off by default): the screen shows nothing for it, only Home
  Assistant does. A touch, or the camera seeing somebody, brings the microphone back; your own mute stays.
  Details in [setup.md](setup.md).
- **Out of sight until you use it:** DLNA, photo slideshow, calendar, weather on the screen, clock
  styles, themes and fonts, lyrics, radio, built-in dashboards, call button setting. The radio goes from
  the drawer too. A date tapped on the clock opens the calendar only once a calendar is chosen. A new
  device, and one reset for someone else, starts with the weather on its screen off.
- **Show all settings** (Home Assistant, the setup page under System, or General on the screen) brings
  them back.
- Home Assistant keeps entities it already has. An entity it first added as disabled stays disabled
  until you enable it there, also with Show all settings on.
- **Gone from Home Assistant:** the entities `spotify_connect`, `tailscale`, `tailscale_status`,
  `setup_tailnet_only`, `snapcast`, `snapcast_server`, `snapcast_state`, `cast`, `cast_state`,
  `settings_sharing`, `remote_api`, `baby_monitor`, `baby_monitor_listening`, `baby_monitor_light`,
  `tessera_screen` and `wall_clock` with `wall_clock_last_sync`, `wall_clock_pair`, `wall_clock_status`,
  `wall_clock_sync`; the actions `copy_settings` and `deck_press`. An automation that names one has to be
  changed.
- What was switched on for a part that is not included stays saved, so it is on again on a build that
  has it.
- A setup page saved as for the VPN only stays closed to the home network, as there is no Tailscale
  here (a connected NetBird add-on still opens it). The screen's Privacy card then shows the switch.

## Deutsch

- **Tablet:** Ein schon eingerichtetes Tablet behält in Home Assistant seine Entitäten und seinen Namen und
  bekommt einmal das Jarvis-Aussehen. Ein Tablet hört nur bei eingeschaltetem Bildschirm zu: **Listen only
  while the screen is on** ist ab Werk an und bleibt aus, wenn du es ausschaltest. **Home view keeps the
  screen** bleibt; die Wahl **Home view** (Startansicht) gibt es dort nicht. **Bass** und **Treble**, die am
  Tablet nichts bewirkt haben, fallen weg. Die App sucht keine Updates, solange es keine von Reverbox gibt.
- **Add-ons** kommen aus dem Katalog von TECHO5 und aus [kewe87 add-ons](https://github.com/kewe87/techo5-addons),
  die ab Werk mit eigenem Schlüssel dabei ist. Beide lassen sich auf der Einrichtungsseite unter Add-ons
  abschalten, weitere Quellen fügst du dort per Adresse hinzu. Ein Add-on bekommt Updates nur aus seiner Quelle.
- **Add-ons sind abgeschottet.** Der Browser sieht nur seine eigenen Dateien und erreicht im Heimnetz nur
  Home Assistant (die Adresse aus seinen Einstellungen) und den Namensserver. Kommt ein Livebild von einem
  anderen Rechner, trägst du ihn in der Kamera-Einstellung des Browsers oder in `net.allow` ein. Lässt sich
  die Abschottung nicht aufbauen, startet der Browser nicht und das Gerät zeichnet die Startseite selbst.
- **Updates** kommen nur noch aus den Reverbox-Releases, nie von TECHO5. Liegt dort nichts für dein Gerät,
  steht da „Kein Update für dieses Gerät“. Die Version heißt zum Beispiel „Reverbox 2026.12.5“; Home
  Assistant zeigt sie als `v2026.12.5`.
- **Absturzberichte** bleiben sieben Tage auf dem Gerät und löschen sich dann; nichts wird verschickt.
  Home Assistant zeigt **Abstürze der letzten 7 Tage** und **Letzter Absturz**. Was aufgehoben wird und wie
  man es prüft, steht in [crash-reports.md](crash-reports.md) (englisch).
- Bei einem **Kernelfehler** startet ein Echo Show nach fünf Sekunden neu, statt beschädigt
  weiterzulaufen; danach steht er in den Absturzberichten.
- **Ohne Home Assistant** gehen Timer, Wecker, „Stopp“ und die Uhrzeit weiter per Sprache, wenn du auf der
  Einrichtungsseite die Adresse einer eigenen Spracherkennung einträgst
  ([setup.md](setup.md#timers-alarms-stop-and-the-time-without-home-assistant), englisch).

- **Startansicht** (Home Assistant oder am Gerät unter Anzeige): **Browser** (Vorgabe) oder
  **Standard**. Mit Browser ist die Browser-Ansicht eines Add-ons die Startseite und zeigt Gespräche,
  Timer, Wecker, Benachrichtigungen, Durchsagen, Türklingel und Nacht selbst; antwortet sie nicht binnen
  einer Sekunde, zeichnet das Gerät. Die Töne macht immer das Gerät. Mit Standard zeichnet das Gerät
  alles. Ist keine Browser-Ansicht installiert, gilt Standard, und die Einstellung sagt das.
- **Nicht dabei:** direktes Abspielen aus der Spotify-App, Tailscale, Snapcast, Google Cast, Amazons
  Alexa-Weckwort, ein Sprachassistent ohne Home Assistant (eigene KI-Server, Echtzeit-Sprache), der
  Tessera-Bildschirm, die Deck-Seite (OBS), das Babyphone, die Echo-Wanduhr, der Zugang für eigene Skripte,
  der Abgleich von Einstellungen zwischen Geräten, das eingebaute NetBird. Nichts davon steckt im
  Programm. Spotify über Music Assistant geht weiter. Spotify, Tailscale und NetBird gibt es als Add-ons.
  - War ein Amazon-Weckwort gespeichert, hört das Gerät auf das Standardwort, und unter
    **Wake word problem** steht warum.
  - Ein als Tessera gespeichertes Dashboard zeigt sich als Aus.
  - Gespräche mit einem Add-on zählen weiter auf eine Tagesgrenze: 30 Minuten oder der gespeicherte Wert.
    Ändern lässt sie sich auf der Karte des Add-ons unter **Weckwörter, auf die es antwortet**; alle
    Add-ons teilen sie sich.
- **Anrufe im Schlaf:** Solange der Schlafsensor „schläft“ meldet, wird ein Anruf von einem anderen Gerät
  wie bei „Nicht stören“ abgewiesen, auch Drop In. Ein Anruf über die Telefonleitung geht ohne Klingelton
  ein und schaltet weder Bildschirm noch Ring ein; ein Tipp auf den Bildschirm zeigt ihn. Die Ruhezeit
  allein schaltet Anrufe nicht stumm, und ohne Schlafsensor ändert sich nichts.
- **Mikrofon aus im leeren Raum** (ab Werk aus): Am Bildschirm ist davon nichts zu sehen, nur in Home
  Assistant. Eine Berührung oder die Kamera, die jemanden sieht, schaltet das Mikrofon wieder ein; deine
  eigene Stummschaltung bleibt.
- **Ausgeblendet, solange du es nicht nutzt:** DLNA, Diashow, Kalender, Wetter auf dem Bildschirm,
  Uhrstile, Themen und Schriften, Liedtexte, Radio, eingebaute Dashboards, die Einstellung zum Anrufknopf.
  Das Radio verschwindet auch aus der Schublade. Ein Tipp aufs Datum öffnet den Kalender erst, wenn einer
  gewählt ist. Ein neues oder für jemand anderen zurückgesetztes Gerät startet ohne Wetter auf dem
  Bildschirm.
- **Alle Einstellungen zeigen** (Home Assistant, Einrichtungsseite unter System oder Allgemein am Gerät)
  holt alles zurück.
- Entitäten, die Home Assistant schon kennt, bleiben. Eine, die es als deaktiviert angelegt hat, bleibt
  deaktiviert, bis du sie dort aktivierst, auch mit „Alle Einstellungen zeigen“.
- **Nicht mehr in Home Assistant:** die Entitäten `spotify_connect`, `tailscale`, `tailscale_status`,
  `setup_tailnet_only`, `snapcast`, `snapcast_server`, `snapcast_state`, `cast`, `cast_state`,
  `settings_sharing`, `remote_api`, `baby_monitor`, `baby_monitor_listening`, `baby_monitor_light`,
  `tessera_screen` und `wall_clock` mit `wall_clock_last_sync`, `wall_clock_pair`, `wall_clock_status`,
  `wall_clock_sync`; die Aktionen `copy_settings` und `deck_press`. Eine Automation, die eine davon nennt,
  muss angepasst werden.
- Was für einen fehlenden Teil eingeschaltet war, bleibt gespeichert und ist auf einer Ausgabe mit
  diesem Teil wieder an.
- Eine Einrichtungsseite, die als „nur über VPN“ gespeichert ist, bleibt im Heimnetz gesperrt, da es
  hier kein Tailscale gibt (ein verbundenes NetBird-Add-on öffnet sie weiterhin). Die Datenschutz-Karte
  am Gerät zeigt dann den Schalter.
