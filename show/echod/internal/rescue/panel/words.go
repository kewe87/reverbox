//go:build linux

// Package panel is the rescue system's own screen on a device that has one: what it draws (render.go) and
// what a touch does (ui.go). The web page stays beside it and is the way when touch does not work.
package panel

// The columns of words.
const (
	English = iota
	German
)

var words = map[string][2]string{
	"mode":          {"Rescue Mode", "Rettungsmodus"},
	"other_lang":    {"Deutsch", "English"},
	"wifi":          {"Set up Wi-Fi", "WLAN einrichten"},
	"wifi_sub":      {"Choose a network and type its password", "Netzwerk wählen und Passwort eingeben"},
	"flash":         {"Reinstall firmware", "Firmware neu aufspielen"},
	"flash_sub":     {"Downloads the newest version", "Lädt die neueste Version"},
	"flash_offline": {"Needs Wi-Fi first", "Braucht zuerst WLAN"},
	"phone":         {"Use my phone", "Mit dem Handy"},
	"restart":       {"Restart normally", "Normal starten"},
	"back":          {"Back", "Zurück"},
	"waiting":       {"Request waiting", "Anfrage wartet"},
	"more":          {"More", "Weitere"},
	"own_wifi":      {"This device's Wi-Fi", "WLAN dieses Geräts"},
	"its_wifi":      {"Connected to", "Verbunden mit"},
	"address":       {"Address", "Adresse"},
	"search":        {"Looking for Wi-Fi", "Suche WLAN"},
	"online":        {"Online", "Online"},
	"ap":            {"Waiting for your phone", "Warte auf dein Handy"},
	"offline":       {"No Wi-Fi", "Kein WLAN"},
	"help_off": {
		"Your device finds no Wi-Fi. Tap “Set up Wi-Fi”. Or tap “Use my phone”: the device then opens its own Wi-Fi.",
		"Dein Gerät findet kein WLAN. Tippe auf „WLAN einrichten“. Oder auf „Mit dem Handy“: Dann öffnet es sein eigenes WLAN.",
	},
	"help_search": {
		"Your device is looking for Wi-Fi. Wait a moment, or tap “Set up Wi-Fi”. “Use my phone” opens its own Wi-Fi.",
		"Dein Gerät sucht nach WLAN. Warte kurz oder tippe auf „WLAN einrichten“. „Mit dem Handy“ öffnet sein eigenes WLAN.",
	},
	"no_start_online": {
		"There is no system to start. Tap “Reinstall firmware”.",
		"Es gibt kein startbares System. Tippe auf „Firmware neu aufspielen“.",
	},
	"no_start_offline": {
		"There is no system to start. Set up Wi-Fi first, then reinstall the firmware.",
		"Es gibt kein startbares System. Richte zuerst WLAN ein und spiele dann die Firmware neu auf.",
	},
	"scan_join":    {"Scan to connect", "Zum Verbinden scannen"},
	"scan_open":    {"Scan to open the page", "Zum Öffnen der Seite scannen"},
	"pick":         {"Choose your Wi-Fi", "Wähle dein WLAN"},
	"none_found":   {"No network found yet. Wait a moment.", "Noch kein Netzwerk gefunden. Warte kurz."},
	"password_for": {"Password for", "Passwort für"},
	"connect":      {"Connect", "Verbinden"},
	"space":        {"Space", "Leertaste"},
	"show":         {"Show", "Zeigen"},
	"hide":         {"Hide", "Verbergen"},
	"flash_ask": {
		"Load the newest firmware and install it again? Keep the device plugged in. The version on the device now stays as the way back.",
		"Die neueste Firmware laden und neu aufspielen? Gerät eingesteckt lassen. Die jetzige Version bleibt als Rückweg erhalten.",
	},
	"install_ask": {
		"Install version %s now? Keep the device plugged in.",
		"Version %s jetzt installieren? Gerät dabei eingesteckt lassen.",
	},
	"older":        {"It is older than the one on the device.", "Sie ist älter als die auf dem Gerät."},
	"yes":          {"Yes, install", "Ja, installieren"},
	"no":           {"No", "Nein"},
	"discard":      {"Discard", "Verwerfen"},
	"busy_upload":  {"Receiving the files", "Empfange die Dateien"},
	"busy_fetch":   {"Downloading", "Lade herunter"},
	"busy_install": {"Installing", "Installiere"},
	"busy_link":    {"Downloading", "Lade herunter"},
	"busy_slot":    {"Switching to the other version", "Wechsle auf die andere Version"},
	"busy_restart": {"Restarting", "Starte neu"},
	"busy_restore": {"Putting the previous version back", "Stelle die vorherige Version wieder her"},
	// Below what runs: whether it may be stopped, and what to do when it does not move.
	"cancel": {"Cancel", "Abbrechen"},
	"safe_to_cancel": {
		"Nothing on the device is changed yet. You may cancel.",
		"Noch ist am Gerät nichts verändert. Du darfst abbrechen.",
	},
	"lost": {
		"The Wi-Fi is gone. The download carries on once it is back. You may also cancel.",
		"Das WLAN ist weg. Das Laden geht weiter, sobald es wieder da ist. Du darfst auch abbrechen.",
	},
	"quiet": {
		"Nothing has arrived for %d min. You may wait or cancel.",
		"Seit %d Min. kommt nichts an. Du kannst warten oder abbrechen.",
	},
	"keep_plugged": {"Please keep the device plugged in.", "Bitte das Gerät eingesteckt lassen."},
	"long": {
		"This takes unusually long. Keep waiting. If nothing changes for another 15 minutes, pull the plug: the version from before is kept.",
		"Das dauert ungewöhnlich lange. Warte noch. Tut sich weitere 15 Minuten nichts, zieh den Stecker: Die bisherige Version bleibt erhalten.",
	},
	"join_failed": {
		"Could not connect to “%s”. Is the password right?",
		"Keine Verbindung mit „%s“. Stimmt das Passwort?",
	},
	// What a refused touch says where the page's sentence does not fit a screen.
	"refused_err_wifi": {"A password has 8 to 64 characters.", "Ein Passwort hat 8 bis 64 Zeichen."},
	"refused_err_gone": {"That is not there any more. Try again.", "Das ist nicht mehr da. Versuch es noch einmal."},
	"refused_other":    {"That did not work.", "Das hat nicht geklappt."},
	"allow_failed": {
		"That did not work. Load the page on your phone again, then tap “Allow”.",
		"Das hat nicht geklappt. Lade die Seite am Handy neu und tippe dann auf „Erlauben“.",
	},
	"allow_failed_key": {
		"The key could not be confirmed here. It was not taken.",
		"Der Schlüssel ließ sich hier nicht bestätigen. Er wurde nicht übernommen.",
	},
	"allow_ask": {
		"A phone or computer wants to use this device for 15 minutes. Anyone on the same Wi-Fi can ask. Allow it only if that is you. Not sure? Tap “Not now”.",
		"Ein Handy oder Computer möchte dieses Gerät 15 Minuten lang bedienen. Jeder im selben WLAN kann fragen. Erlaube es nur, wenn du das selbst bist. Im Zweifel „Jetzt nicht“.",
	},
	"key_ask": {
		"A new signing key was uploaded. It replaces your key, and the device then takes firmware signed with it, a stranger's too. Allow only if you uploaded it yourself and your page shows the same code. Not sure? Tap “Not now”.",
		"Ein neuer Signierschlüssel wurde hochgeladen. Er ersetzt deinen, und das Gerät nimmt dann Firmware an, die damit signiert ist, auch fremde. Nur erlauben, wenn du ihn selbst hochgeladen hast und deine Seite denselben Code zeigt. Kennst du das nicht, tippe „Jetzt nicht“.",
	},
	"allow":     {"Allow", "Erlauben"},
	"not_now":   {"Not now", "Jetzt nicht"},
	"phone_1":   {"Connect your phone to the Wi-Fi", "Verbinde dein Handy mit dem WLAN"},
	"phone_net": {"Your phone in the same Wi-Fi can open", "Dein Handy im selben WLAN kann öffnen:"},
	"phone_2":   {"Then open", "Dann öffne"},
	"phone_3":   {"Confirm here or with a volume key.", "Bestätige hier oder mit einer Lautstärketaste."},
	"opening":   {"Opening the device's own Wi-Fi…", "Öffne das eigene WLAN …"},
	"joining":   {"Connecting…", "Verbinde …"},
}

func say(lang int, key string) string {
	w, ok := words[key]
	if !ok {
		return key
	}
	return w[lang]
}
