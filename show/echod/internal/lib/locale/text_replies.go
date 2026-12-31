package locale

// The words for Wake word during replies, on the screen and on the setup page (feature/detect,
// replies.go), added to the tables from here so that they are left as they are.
func init() {
	for key, texts := range map[string]map[string]string{
		"wake_word_during_replies": {
			"en":          "Wake word during replies",
			"ca":          "Paraula d'activació en respondre",
			"ca-valencia": "Paraula d'activació en respondre",
			"es":          "Palabra de activación al responder",
			"fr":          "Mot d'activation pendant les réponses",
			"gl":          "Palabra de activación ao responder",
			"it":          "Parola di attivazione nelle risposte",
			"nl":          "Wekwoord tijdens antwoorden",
			"ja":          "応答中のウェイクワード",
			"de":          "Weckwort während der Antwort",
			"ro":          "Cuvânt de trezire în timpul răspunsului",
			"tr":          "Yanıt sırasında uyandırma sözcüğü",
			"pl":          "Słowo wybudzające podczas odpowiedzi",
		},
		"wake_word_during_replies_sub": {
			"en":          "Off: it can't stop or lower a reply",
			"ca":          "No: ni atura ni abaixa la resposta",
			"ca-valencia": "No: ni para ni abaixa la resposta",
			"es":          "No: ni detiene ni baja la respuesta",
			"fr":          "Non : n'arrête ni ne baisse la réponse",
			"gl":          "Non: nin para nin baixa a resposta",
			"it":          "No: non ferma né abbassa la risposta",
			"nl":          "Uit: stopt of dempt het antwoord niet",
			"ja":          "オフ：応答を止めず、音量も下げません",
			"de":          "Aus: stoppt und dämpft keine Antwort",
			"ro":          "Oprit: nu oprește și nu reduce răspunsul",
			"tr":          "Kapalı: yanıtı durdurmaz, kısmaz",
			"pl":          "Wył.: nie przerywa ani nie ścisza",
		},
		"web_brain_wake_in_replies_note": {
			"en":          "Off, the wake word does nothing while the device speaks: a reply that happens to sound like it is neither stopped nor turned down. The stop word still stops a reply, and a ringing alarm or timer is stopped as before.",
			"ca":          "Desactivat, la paraula d'activació no fa res mentre el dispositiu parla: una resposta que s'hi assembli no s'atura ni s'abaixa. La paraula d'aturada encara atura una resposta, i una alarma o un temporitzador que sona s'atura com abans.",
			"ca-valencia": "Desactivat, la paraula d'activació no fa res mentre el dispositiu parla: una resposta que s'hi assemble no es para ni s'abaixa. La paraula de parada encara para una resposta, i una alarma o un temporitzador que sona es para com abans.",
			"es":          "Desactivada, la palabra de activación no hace nada mientras el dispositivo habla: una respuesta que se le parezca no se detiene ni baja de volumen. La palabra de parada sigue deteniendo una respuesta, y una alarma o un temporizador que suena se detiene como antes.",
			"fr":          "Désactivé, le mot d'activation ne fait rien pendant que l'appareil parle : une réponse qui lui ressemble n'est ni arrêtée ni baissée. Le mot d'arrêt arrête toujours une réponse, et une alarme ou un minuteur qui sonne s'arrête comme avant.",
			"gl":          "Desactivada, a palabra de activación non fai nada mentres o dispositivo fala: unha resposta que se lle pareza nin se para nin baixa de volume. A palabra de parada segue parando unha resposta, e unha alarma ou un temporizador que soa párase coma antes.",
			"it":          "Disattivata, la parola di attivazione non fa nulla mentre il dispositivo parla: una risposta che le somiglia non viene fermata né abbassata. La parola di arresto ferma ancora una risposta, e una sveglia o un timer che suona si ferma come prima.",
			"nl":          "Uit: het wekwoord doet niets terwijl het apparaat spreekt. Een antwoord dat erop lijkt, wordt niet gestopt of zachter gezet. Het stopwoord stopt een antwoord nog steeds, en een wekker of timer die afgaat, stop je zoals voorheen.",
			"ja":          "オフにすると、デバイスが話している間はウェイクワードに反応しません。応答の声がウェイクワードに似ていても、止まったり音量が下がったりしません。停止ワードでは引き続き応答を止められ、鳴っているアラームやタイマーもこれまでどおり止められます。",
			"de":          "Aus: Das Weckwort bewirkt nichts, während das Gerät spricht. Eine Antwort, die zufällig so klingt, wird weder abgebrochen noch leiser. Das Stoppwort beendet eine Antwort weiterhin, und ein klingelnder Wecker oder Timer lässt sich stoppen wie bisher.",
			"ro":          "Oprit, cuvântul de trezire nu face nimic cât timp dispozitivul vorbește: un răspuns care seamănă cu el nu este nici oprit, nici dat mai încet. Cuvântul de oprire oprește în continuare un răspuns, iar o alarmă sau un cronometru care sună se oprește ca înainte.",
			"tr":          "Kapalıyken cihaz konuşurken uyandırma sözcüğü hiçbir şey yapmaz: ona benzeyen bir yanıt ne durdurulur ne de kısılır. Durdurma sözcüğü yanıtı yine durdurur; çalan bir alarm veya zamanlayıcı da eskisi gibi durdurulur.",
			"pl":          "Po wyłączeniu słowo wybudzające nie działa, gdy urządzenie mówi: odpowiedź, która brzmi podobnie, nie jest przerywana ani ściszana. Słowo zatrzymania nadal przerywa odpowiedź, a dzwoniący alarm lub minutnik zatrzymasz tak jak dotąd.",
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
