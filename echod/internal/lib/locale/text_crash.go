package locale

// The crash reports' two entities in Home Assistant (feature/crashreport): their names, and what
// happened in the latest.
func init() {
	for key, texts := range map[string]map[string]string{
		"crash_count": {
			"en": "Crashes in the last 7 days", "ca": "Fallades dels últims 7 dies",
			"ca-valencia": "Fallades dels últims 7 dies", "de": "Abstürze der letzten 7 Tage",
			"es": "Fallos de los últimos 7 días", "fr": "Plantages des 7 derniers jours",
			"gl": "Fallos dos últimos 7 días", "it": "Arresti anomali negli ultimi 7 giorni",
			"ja": "過去7日間のクラッシュ", "nl": "Crashes in de laatste 7 dagen", "pl": "Awarie z ostatnich 7 dni",
			"ro": "Blocări din ultimele 7 zile", "tr": "Son 7 gündeki çökmeler",
		},
		"crash_last": {
			"en": "Last crash", "ca": "Última fallada", "ca-valencia": "Última fallada", "de": "Letzter Absturz",
			"es": "Último fallo", "fr": "Dernier plantage", "gl": "Último fallo", "it": "Ultimo arresto anomalo",
			"ja": "直近のクラッシュ", "nl": "Laatste crash", "pl": "Ostatnia awaria", "ro": "Ultima blocare",
			"tr": "Son çökme",
		},
		"crash_none": {
			"en": "None", "ca": "Cap", "ca-valencia": "Cap", "de": "Keiner", "es": "Ninguno", "fr": "Aucun",
			"gl": "Ningún", "it": "Nessuno", "ja": "なし", "nl": "Geen", "pl": "Brak", "ro": "Niciuna", "tr": "Yok",
		},
		"crash_panic": {
			"en": "program error", "ca": "error del programa", "ca-valencia": "error del programa",
			"de": "Programmfehler", "es": "error del programa", "fr": "erreur du programme",
			"gl": "erro do programa", "it": "errore del programma", "ja": "プログラムエラー", "nl": "programmafout",
			"pl": "błąd programu", "ro": "eroare de program", "tr": "program hatası",
		},
		"crash_stopped": {
			"en": "stopped unexpectedly", "ca": "s'ha aturat inesperadament",
			"ca-valencia": "s'ha parat inesperadament", "de": "unerwartet beendet", "es": "se detuvo inesperadamente",
			"fr": "arrêt inattendu", "gl": "detívose inesperadamente", "it": "interrotto in modo imprevisto",
			"ja": "予期せず停止", "nl": "onverwacht gestopt", "pl": "niespodziewane zatrzymanie",
			"ro": "oprit neașteptat", "tr": "beklenmedik şekilde durdu",
		},
		"crash_memory": {
			"en": "out of memory", "ca": "sense memòria", "ca-valencia": "sense memòria", "de": "Speicher voll",
			"es": "sin memoria", "fr": "mémoire saturée", "gl": "sen memoria", "it": "memoria esaurita",
			"ja": "メモリ不足", "nl": "geheugen vol", "pl": "brak pamięci", "ro": "memorie insuficientă",
			"tr": "bellek doldu",
		},
		"crash_hang": {
			"en": "hung and was restarted", "ca": "s'ha penjat i s'ha reiniciat",
			"ca-valencia": "s'ha penjat i s'ha reiniciat", "de": "hing und wurde neu gestartet",
			"es": "se colgó y se reinició", "fr": "bloqué puis redémarré", "gl": "quedou colgado e reiniciouse",
			"it": "bloccato e riavviato", "ja": "応答がなくなり再起動", "nl": "vastgelopen en herstart",
			"pl": "zawieszenie i restart", "ro": "blocat și repornit", "tr": "takıldı ve yeniden başlatıldı",
		},
		"crash_kernel": {
			"en": "kernel crash", "ca": "fallada del nucli", "ca-valencia": "fallada del nucli",
			"de": "Kernelabsturz", "es": "fallo del núcleo", "fr": "plantage du noyau", "gl": "fallo do núcleo",
			"it": "arresto anomalo del kernel", "ja": "カーネルのクラッシュ", "nl": "kernelcrash", "pl": "awaria jądra",
			"ro": "blocare de nucleu", "tr": "çekirdek çökmesi",
		},
		"crash_fallback": {
			"en": "went back to the other system slot", "ca": "ha tornat a l'altra ranura del sistema",
			"ca-valencia": "ha tornat a l'altra ranura del sistema", "de": "auf den anderen Slot zurückgefallen",
			"es": "volvió a la otra ranura del sistema", "fr": "retour à l'autre emplacement système",
			"gl": "volveu á outra rañura do sistema", "it": "tornato all'altro slot di sistema",
			"ja": "もう一方のシステムスロットに戻りました", "nl": "teruggevallen op het andere systeemslot",
			"pl": "powrót do drugiego slotu systemu", "ro": "revenire la celălalt slot de sistem",
			"tr": "diğer sistem yuvasına dönüldü",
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
