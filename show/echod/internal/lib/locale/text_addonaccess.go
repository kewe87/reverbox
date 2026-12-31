package locale

// What an add-on used and was refused (feature/addons, access.go): the setup page's card and the two
// diagnostic sensors in Home Assistant.
func init() {
	for key, texts := range map[string]map[string]string{
		"web_addons_history_title": {
			"en": "Access in the last 7 days", "ca": "Accessos dels últims 7 dies",
			"ca-valencia": "Accessos dels últims 7 dies", "de": "Zugriffe der letzten 7 Tage",
			"es": "Accesos de los últimos 7 días", "fr": "Accès des 7 derniers jours",
			"gl": "Accesos dos últimos 7 días", "it": "Accessi negli ultimi 7 giorni", "ja": "過去7日間のアクセス",
			"nl": "Toegang in de laatste 7 dagen", "pl": "Dostęp z ostatnich 7 dni", "ro": "Accesări din ultimele 7 zile",
			"tr": "Son 7 gündeki erişimler",
		},
		"web_addons_history_note": {
			"en":          "Sensitive rights it used and everything it was refused. Allowed network traffic and ordinary rights are not listed; no sound, text, values or web pages are recorded.",
			"ca":          "Permisos sensibles que ha fet servir i tot el que se li ha denegat. El trànsit permès i els permisos corrents no surten; no es desa so, text, valors ni pàgines web.",
			"ca-valencia": "Permisos sensibles que ha usat i tot el que se li ha denegat. El trànsit permés i els permisos corrents no apareixen; no es guarda so, text, valors ni pàgines web.",
			"de":          "Heikle Rechte, die genutzt wurden, und alles Abgelehnte. Erlaubter Netzverkehr und gewöhnliche Rechte stehen nicht darin; Ton, Text, Werte und Internetseiten werden nicht aufgezeichnet.",
			"es":          "Permisos sensibles que ha usado y todo lo que se le ha denegado. El tráfico permitido y los permisos corrientes no aparecen; no se guarda sonido, texto, valores ni páginas web.",
			"fr":          "Les droits sensibles utilisés et tout ce qui a été refusé. Le trafic autorisé et les droits ordinaires n'y figurent pas ; ni son, ni texte, ni valeurs, ni pages web ne sont enregistrés.",
			"gl":          "Permisos sensibles que usou e todo o que se lle denegou. O tráfico permitido e os permisos correntes non aparecen; non se garda son, texto, valores nin páxinas web.",
			"it":          "I permessi delicati usati e tutto ciò che è stato negato. Il traffico consentito e i permessi ordinari non compaiono; non vengono registrati suoni, testi, valori o pagine web.",
			"ja":          "使用した注意が必要な権限と、拒否されたすべての内容です。許可された通信と通常の権限は表示されません。音声、テキスト、値、ウェブページは記録しません。",
			"nl":          "Gevoelige rechten die zijn gebruikt en alles wat is geweigerd. Toegestaan netwerkverkeer en gewone rechten staan er niet in; geluid, tekst, waarden en webpagina's worden niet vastgelegd.",
			"pl":          "Wrażliwe uprawnienia, z których korzystał, i wszystko, czego mu odmówiono. Dozwolonego ruchu i zwykłych uprawnień tu nie ma; dźwięk, tekst, wartości i strony nie są zapisywane.",
			"ro":          "Drepturile sensibile folosite și tot ce i-a fost refuzat. Traficul permis și drepturile obișnuite nu apar; nu se înregistrează sunet, text, valori sau pagini web.",
			"tr":          "Kullandığı hassas izinler ve reddedilen her şey. İzin verilen ağ trafiği ve sıradan izinler listelenmez; ses, metin, değerler ve web sayfaları kaydedilmez.",
		},
		"web_addons_history_uncounted": {
			"en":          "Blocked connections could not be counted, so this list may be incomplete.",
			"ca":          "No s'han pogut comptar les connexions bloquejades: la llista pot ser incompleta.",
			"ca-valencia": "No s'han pogut comptar les connexions bloquejades: la llista pot estar incompleta.",
			"de":          "Gesperrte Verbindungen konnten nicht gezählt werden, die Liste kann unvollständig sein.",
			"es":          "No se han podido contar las conexiones bloqueadas: la lista puede estar incompleta.",
			"fr":          "Les connexions bloquées n'ont pas pu être comptées : la liste peut être incomplète.",
			"gl":          "Non se puideron contar as conexións bloqueadas: a lista pode estar incompleta.",
			"it":          "Non è stato possibile contare le connessioni bloccate: l'elenco può essere incompleto.",
			"ja":          "遮断した接続を数えられなかったため、この一覧は不完全な可能性があります。",
			"nl":          "Geblokkeerde verbindingen konden niet worden geteld; de lijst kan onvolledig zijn.",
			"pl":          "Nie udało się policzyć zablokowanych połączeń, lista może być niepełna.",
			"ro":          "Conexiunile blocate nu au putut fi numărate, lista poate fi incompletă.",
			"tr":          "Engellenen bağlantılar sayılamadı; liste eksik olabilir.",
		},
		"web_addons_history_once": {
			"en": "once", "ca": "1 vegada", "ca-valencia": "1 vegada", "de": "1-mal", "es": "1 vez", "fr": "1 fois",
			"gl": "1 vez", "it": "1 volta", "ja": "1回", "nl": "1 keer", "pl": "1 raz", "ro": "o dată", "tr": "1 kez",
		},
		"web_addons_history_times_d": {
			"en": "%d times", "ca": "%d vegades", "ca-valencia": "%d vegades", "de": "%d-mal", "es": "%d veces",
			"fr": "%d fois", "gl": "%d veces", "it": "%d volte", "ja": "%d回", "nl": "%d keer", "pl": "%d razy",
			"ro": "%d ori", "tr": "%d kez",
		},
		"web_addons_history_last_s": {
			"en": "last %s", "ca": "l'última %s", "ca-valencia": "l'última %s", "de": "zuletzt %s", "es": "la última %s",
			"fr": "la dernière %s", "gl": "a última %s", "it": "l'ultima %s", "ja": "最終 %s", "nl": "laatst %s",
			"pl": "ostatnio %s", "ro": "ultima %s", "tr": "son %s",
		},
		"web_addons_history_more": {
			"en": "and further destinations", "ca": "i altres destinacions", "ca-valencia": "i altres destinacions",
			"de": "und weitere Ziele", "es": "y otros destinos", "fr": "et d'autres destinations", "gl": "e outros destinos",
			"it": "e altre destinazioni", "ja": "その他の接続先", "nl": "en andere bestemmingen", "pl": "i inne cele",
			"ro": "și alte destinații", "tr": "ve diğer hedefler",
		},
		"web_addons_history_none": {
			"en": "Nothing recorded.", "ca": "No s'ha registrat res.", "ca-valencia": "No s'ha registrat res.",
			"de": "Nichts aufgezeichnet.", "es": "No se ha registrado nada.", "fr": "Rien d'enregistré.",
			"gl": "Non se rexistrou nada.", "it": "Nessuna registrazione.", "ja": "記録はありません。",
			"nl": "Niets vastgelegd.", "pl": "Nic nie zapisano.", "ro": "Nimic înregistrat.", "tr": "Kayıt yok.",
		},
		"web_addons_history_used": {
			"en": "Used:", "ca": "Utilitzat:", "ca-valencia": "Usat:", "de": "Genutzt:", "es": "Usado:", "fr": "Utilisé :",
			"gl": "Usado:", "it": "Usato:", "ja": "使用：", "nl": "Gebruikt:", "pl": "Użyto:", "ro": "Folosit:",
			"tr": "Kullanıldı:",
		},
		"web_addons_history_refused": {
			"en": "Refused:", "ca": "Denegat:", "ca-valencia": "Denegat:", "de": "Abgelehnt:", "es": "Denegado:",
			"fr": "Refusé :", "gl": "Denegado:", "it": "Negato:", "ja": "拒否：", "nl": "Geweigerd:", "pl": "Odmówiono:",
			"ro": "Refuzat:", "tr": "Reddedildi:",
		},
		"web_addons_tag_refused_d": {
			"en": "%d refused", "ca": "%d denegats", "ca-valencia": "%d denegats", "de": "%d abgelehnt",
			"es": "%d denegados", "fr": "%d refusés", "gl": "%d denegados", "it": "%d negati", "ja": "拒否 %d件",
			"nl": "%d geweigerd", "pl": "odmowy: %d", "ro": "%d refuzate", "tr": "%d reddedildi",
		},
		"addon_denied_count": {
			"en": "Add-on access refused in the last 7 days", "ca": "Accessos de complements denegats en 7 dies",
			"ca-valencia": "Accessos de complements denegats en 7 dies", "de": "Abgelehnte Add-on-Zugriffe der letzten 7 Tage",
			"es": "Accesos de complementos denegados en 7 días", "fr": "Accès de modules refusés sur 7 jours",
			"gl": "Accesos de complementos denegados en 7 días", "it": "Accessi di componenti negati in 7 giorni",
			"ja": "過去7日間に拒否したアドオンのアクセス", "nl": "Geweigerde add-on-toegang in de laatste 7 dagen",
			"pl": "Odmowy dostępu dodatków z ostatnich 7 dni", "ro": "Accesări de suplimente refuzate în 7 zile",
			"tr": "Son 7 günde reddedilen eklenti erişimleri",
		},
		"addon_denied_last": {
			"en": "Last refused add-on access", "ca": "Últim accés de complement denegat",
			"ca-valencia": "Últim accés de complement denegat", "de": "Letzter abgelehnter Add-on-Zugriff",
			"es": "Último acceso de complemento denegado", "fr": "Dernier accès de module refusé",
			"gl": "Último acceso de complemento denegado", "it": "Ultimo accesso di componente negato",
			"ja": "直近に拒否したアドオンのアクセス", "nl": "Laatst geweigerde add-on-toegang",
			"pl": "Ostatnia odmowa dostępu dodatku", "ro": "Ultima accesare de supliment refuzată",
			"tr": "Son reddedilen eklenti erişimi",
		},
		"addon_denied_none": {
			"en": "None", "ca": "Cap", "ca-valencia": "Cap", "de": "Keiner", "es": "Ninguno", "fr": "Aucun",
			"gl": "Ningún", "it": "Nessuno", "ja": "なし", "nl": "Geen", "pl": "Brak", "ro": "Niciunul", "tr": "Yok",
		},
	} {
		for lang, text := range texts {
			if lang == "en" {
				uiEnglish[key] = text
			} else {
				uiTranslations[lang][key] = text
			}
		}
	}
}
