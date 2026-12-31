package locale

// The status page's line for a device Home Assistant has added but that has no access of its own to
// Home Assistant (feature/setup/status.go). %s is the address of the page's section that sets it up.
func init() {
	const key = "web_status_ha_no_access_s"
	for lang, text := range map[string]string{
		"en":          "<strong>Home Assistant</strong> has added this device, but the device has no access of its own to Home Assistant yet: the forecast and cameras wait for it. <a href=\"%s\">Home Assistant access</a>",
		"ca":          "<strong>Home Assistant</strong> ha afegit aquest dispositiu, però el dispositiu encara no té accés propi a Home Assistant: la previsió i les càmeres l'esperen. <a href=\"%s\">Accés a Home Assistant</a>",
		"ca-valencia": "<strong>Home Assistant</strong> ha afegit este dispositiu, però el dispositiu encara no té accés propi a Home Assistant: la previsió i les càmeres l'esperen. <a href=\"%s\">Accés a Home Assistant</a>",
		"de":          "<strong>Home Assistant</strong> hat dieses Gerät eingebunden, aber das Gerät hat noch keinen eigenen Zugang zu Home Assistant: Vorhersage und Kameras warten darauf. <a href=\"%s\">Zugang zu Home Assistant</a>",
		"es":          "<strong>Home Assistant</strong> ha añadido este dispositivo, pero el dispositivo aún no tiene acceso propio a Home Assistant: la previsión y las cámaras lo esperan. <a href=\"%s\">Acceso a Home Assistant</a>",
		"fr":          "<strong>Home Assistant</strong> a ajouté cet appareil, mais l'appareil n'a pas encore d'accès propre à Home Assistant : les prévisions et les caméras l'attendent. <a href=\"%s\">Accès à Home Assistant</a>",
		"gl":          "<strong>Home Assistant</strong> engadiu este dispositivo, pero o dispositivo aínda non ten acceso propio a Home Assistant: a previsión e as cámaras agardan por el. <a href=\"%s\">Acceso a Home Assistant</a>",
		"it":          "<strong>Home Assistant</strong> ha aggiunto questo dispositivo, ma il dispositivo non ha ancora un proprio accesso a Home Assistant: le previsioni e le telecamere lo aspettano. <a href=\"%s\">Accesso a Home Assistant</a>",
		"ja":          "<strong>Home Assistant</strong>にこのデバイスは追加されていますが、デバイス独自のHome Assistantへのアクセスがまだありません。天気予報とカメラはアクセスを待っています。<a href=\"%s\">Home Assistantへのアクセス</a>",
		"nl":          "<strong>Home Assistant</strong> heeft dit apparaat toegevoegd, maar het apparaat heeft nog geen eigen toegang tot Home Assistant: de verwachting en camera's wachten erop. <a href=\"%s\">Toegang tot Home Assistant</a>",
		"pl":          "<strong>Home Assistant</strong> dodał to urządzenie, ale urządzenie nie ma jeszcze własnego dostępu do Home Assistant: prognoza i kamery na niego czekają. <a href=\"%s\">Dostęp do Home Assistant</a>",
		"ro":          "<strong>Home Assistant</strong> a adăugat acest dispozitiv, dar dispozitivul nu are încă propriul acces la Home Assistant: prognoza și camerele îl așteaptă. <a href=\"%s\">Acces la Home Assistant</a>",
		"tr":          "<strong>Home Assistant</strong> bu cihazı ekledi, ancak cihazın henüz kendine ait bir Home Assistant erişimi yok: hava tahmini ve kameralar bunu bekliyor. <a href=\"%s\">Home Assistant erişimi</a>",
	} {
		if lang == "en" {
			uiEnglish[key] = text
		} else {
			uiTranslations[lang][key] = text
		}
	}
}
