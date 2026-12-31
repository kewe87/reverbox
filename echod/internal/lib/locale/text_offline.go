package locale

// The words for the speech recognizer used while Home Assistant is away (feature/offlinecmd), added to
// the tables from here so that they are left as they are. Wyoming is the name of a protocol.
func init() {
	for key, texts := range map[string]map[string]string{
		"web_brain_offline_stt": {
			"en":          "Speech recognizer without Home Assistant",
			"ca":          "Reconeixedor de veu sense Home Assistant",
			"ca-valencia": "Reconeixedor de veu sense Home Assistant",
			"es":          "Reconocimiento de voz sin Home Assistant",
			"fr":          "Reconnaissance vocale sans Home Assistant",
			"gl":          "Recoñecemento de voz sen Home Assistant",
			"it":          "Riconoscimento vocale senza Home Assistant",
			"nl":          "Spraakherkenning zonder Home Assistant",
			"ja":          "Home Assistantなしの音声認識",
			"de":          "Spracherkennung ohne Home Assistant",
			"ro":          "Recunoaștere vocală fără Home Assistant",
			"tr":          "Home Assistant olmadan konuşma tanıma",
			"pl":          "Rozpoznawanie mowy bez Home Assistant",
		},
		"web_brain_offline_stt_note": {
			"en":          "Optional: the address of a speech recognizer (Wyoming). While Home Assistant cannot be reached, you can then still set a timer or an alarm, say stop and ask for the time. English and German. A service that can also speak says back what it understood. Empty: off.",
			"ca":          "Opcional: l'adreça d'un reconeixedor de veu (Wyoming). Quan no es pot arribar a Home Assistant, encara pots posar un temporitzador o una alarma, dir que pari i demanar l'hora. Només en anglés i alemany. Si el servei també parla, diu el que ha entés. Buit: desactivat.",
			"ca-valencia": "Opcional: l'adreça d'un reconeixedor de veu (Wyoming). Quan no es pot arribar a Home Assistant, encara pots posar un temporitzador o una alarma, dir que pare i demanar l'hora. Només en anglés i alemany. Si el servici també parla, diu el que ha entés. Buit: desactivat.",
			"es":          "Opcional: la dirección de un reconocedor de voz (Wyoming). Mientras no se pueda llegar a Home Assistant, aún puedes poner un temporizador o una alarma, decir que pare y preguntar la hora. Solo en inglés y alemán. Si el servicio también habla, repite lo que ha entendido. Vacío: desactivado.",
			"fr":          "Facultatif : l'adresse d'un service de reconnaissance vocale (Wyoming). Quand Home Assistant est injoignable, vous pouvez encore lancer un minuteur ou une alarme, dire stop et demander l'heure. En anglais et en allemand. Si le service sait aussi parler, il redit ce qu'il a compris. Vide : désactivé.",
			"gl":          "Opcional: o enderezo dun recoñecedor de voz (Wyoming). Mentres non se poida chegar a Home Assistant, aínda podes poñer un temporizador ou unha alarma, dicir que pare e preguntar a hora. Só en inglés e alemán. Se o servizo tamén fala, repite o que entendeu. Baleiro: desactivado.",
			"it":          "Facoltativo: l'indirizzo di un riconoscitore vocale (Wyoming). Quando Home Assistant non è raggiungibile, puoi comunque impostare un timer o una sveglia, dire stop e chiedere l'ora. In inglese e tedesco. Se il servizio sa anche parlare, ripete ciò che ha capito. Vuoto: disattivato.",
			"nl":          "Optioneel: het adres van een spraakherkenner (Wyoming). Als Home Assistant niet bereikbaar is, kun je dan nog een timer of wekker zetten, stop zeggen en de tijd vragen. In het Engels en Duits. Kan de dienst ook spreken, dan zegt hij wat hij verstond. Leeg: uit.",
			"ja":          "任意：音声認識サーバー（Wyoming）のアドレス。Home Assistantにつながらないときも、タイマーやアラームの設定、停止、時刻の問い合わせができます。英語とドイツ語のみ。音声合成もできるサービスなら、聞き取った内容を読み上げます。空欄で無効。",
			"de":          "Freiwillig: die Adresse einer Spracherkennung (Wyoming). Ist Home Assistant nicht erreichbar, kannst du trotzdem Timer und Wecker stellen, „Stopp“ sagen und nach der Uhrzeit fragen. Auf Englisch und Deutsch. Kann der Dienst auch sprechen, sagt das Gerät, was es verstanden hat. Leer: aus.",
			"ro":          "Opțional: adresa unui server de recunoaștere vocală (Wyoming). Când Home Assistant nu poate fi contactat, poți totuși seta un cronometru sau o alarmă, spune stop și întreba ora. În engleză și germană. Dacă serviciul poate și vorbi, spune ce a înțeles. Gol: dezactivat.",
			"tr":          "İsteğe bağlı: bir konuşma tanıma sunucusunun (Wyoming) adresi. Home Assistant'a ulaşılamazken yine de zamanlayıcı veya alarm kurabilir, dur diyebilir ve saati sorabilirsin. İngilizce ve Almanca. Hizmet konuşabiliyorsa anladığını söyler. Boş: kapalı.",
			"pl":          "Opcjonalnie: adres serwera rozpoznawania mowy (Wyoming). Gdy nie można połączyć się z Home Assistant, nadal możesz ustawić minutnik lub budzik, powiedzieć stop i zapytać o godzinę. Po angielsku i niemiecku. Jeśli usługa potrafi też mówić, powtarza, co zrozumiała. Puste: wyłączone.",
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
