<a id="english"></a>
<img src="images/flag-gb.svg" alt="English" height="18"> &nbsp; <a href="#deutsch"><img src="images/flag-de.svg" alt="Deutsch" height="18"></a>

# Contributing to Reverbox

Thank you for helping. Reverbox is firmware for one device, the Amazon Echo (2nd generation). Please be kind to each
other: see the [Code of Conduct](CODE_OF_CONDUCT.md).

## Report a problem or suggest something

- Open an [issue](https://github.com/kewe87/reverbox/issues/new/choose) and pick the form that fits.
- Say which version you run, what you did, what you expected and what happened.
- Leave out private data: passwords, keys, tokens, Wi-Fi names, IP and MAC addresses, serial numbers, and names of
  people or rooms.
- **Security problems never go into an issue.** Report them privately, as described in [SECURITY.md](SECURITY.md).

## Where a change belongs

Reverbox stays close to the projects it is built on.

- **It helps other devices too:** please send it to [TECHO5](https://github.com/HuskerMinion/techo5). Reverbox gets it
  from there.
- **It is only about the Echo 2nd gen or Reverbox:** send it here.
- **It changes the voice software of Reverbox:** it is in this repository, in `echod/` (it began as TECHO5's). Send it
  here; if it helps TECHO5's devices too, send it there as well.

## Send a pull request

1. Keep it small: one topic per pull request.
2. Build and try it as described in [Building it yourself](docs/building.md).
3. Run the tests. The [check workflow](.github/workflows/check.yml) lists all of them, for example
   `python3 tools/test_rootfs.py`.
4. Say what you tried on a real Echo, and what you did not.
5. If you change a page that exists in English and German, change both.

What you contribute is published under the [MIT License](LICENSE). Kernel changes are GPL-2.0, like the kernel.

---

<a id="deutsch"></a>
<a href="#english"><img src="images/flag-gb.svg" alt="English" height="18"></a> &nbsp; <img src="images/flag-de.svg" alt="Deutsch" height="18">

# Bei Reverbox mitmachen

Danke für deine Hilfe. Reverbox ist Firmware für genau ein Gerät, den Amazon Echo der 2. Generation. Geht freundlich
miteinander um: siehe die [Verhaltensregeln](CODE_OF_CONDUCT.md).

## Einen Fehler melden oder etwas vorschlagen

- Öffne ein [Issue](https://github.com/kewe87/reverbox/issues/new/choose) und wähle das passende Formular.
- Nenne deine Version, was du getan hast, was du erwartet hast und was passiert ist.
- Lass private Daten weg: Passwörter, Schlüssel, Tokens, WLAN-Namen, IP- und MAC-Adressen, Seriennummern sowie Namen
  von Personen oder Räumen.
- **Sicherheitsprobleme gehören nie in ein Issue.** Melde sie vertraulich, wie in [SECURITY.md](SECURITY.md) beschrieben
  (englisch).

## Wohin eine Änderung gehört

Reverbox bleibt nah an den Projekten, auf denen es aufbaut.

- **Sie hilft auch anderen Geräten:** Reiche sie bitte bei [TECHO5](https://github.com/HuskerMinion/techo5) ein.
  Reverbox übernimmt sie von dort.
- **Sie betrifft nur den Echo der 2. Generation oder Reverbox:** Reiche sie hier ein.
- **Sie ändert die Sprachsoftware von Reverbox:** Die liegt in diesem Repository, in `echod/` (sie ging aus TECHO5s
  Software hervor). Reiche sie hier ein; hilft sie auch TECHO5s Geräten, zusätzlich dort.

## Einen Pull Request schicken

1. Halte ihn klein: ein Thema je Pull Request.
2. Baue und teste ihn wie in [Building it yourself](docs/building.md) beschrieben (englisch).
3. Lass die Tests laufen. Alle stehen im [Prüf-Workflow](.github/workflows/check.yml), zum Beispiel
   `python3 tools/test_rootfs.py`.
4. Schreib dazu, was du auf einem echten Echo ausprobiert hast und was nicht.
5. Änderst du eine Seite, die es auf Deutsch und Englisch gibt, ändere beide.

Dein Beitrag erscheint unter der [MIT-Lizenz](LICENSE). Änderungen am Kernel stehen wie der Kernel unter GPL-2.0.
