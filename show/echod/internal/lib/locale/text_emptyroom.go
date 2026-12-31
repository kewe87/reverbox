package locale

// The words for the empty room's two switches on the setup page (feature/setup, emptyroom.go), added to
// the tables from here so that they are left as they are. Presence sensor and Empty room after are the
// names Home Assistant shows, and stay as they are.
func init() {
	for key, texts := range map[string]map[string]string{
		"web_empty_room_ignore": {
			"en":          "Ignore the wake word in an empty room",
			"ca":          "Ignora la paraula d'activació en una habitació buida",
			"ca-valencia": "Ignora la paraula d'activació en una habitació buida",
			"es":          "Ignorar la palabra de activación en una habitación vacía",
			"fr":          "Ignorer le mot d'activation dans une pièce vide",
			"gl":          "Ignorar a palabra de activación nun cuarto baleiro",
			"it":          "Ignora la parola di attivazione in una stanza vuota",
			"nl":          "Het wekwoord negeren in een lege kamer",
			"ja":          "無人の部屋ではウェイクワードを無視する",
			"de":          "Weckwort im leeren Raum überhören",
			"ro":          "Ignoră cuvântul de trezire într-o cameră goală",
			"tr":          "Boş odada uyandırma sözcüğünü yok say",
			"pl":          "Ignoruj słowo budzące w pustym pokoju",
		},
		"web_empty_room_mute": {
			"en":          "Mute the microphone in an empty room",
			"ca":          "Silencia el micròfon en una habitació buida",
			"ca-valencia": "Silencia el micròfon en una habitació buida",
			"es":          "Silenciar el micrófono en una habitación vacía",
			"fr":          "Couper le micro dans une pièce vide",
			"gl":          "Silenciar o micrófono nun cuarto baleiro",
			"it":          "Disattiva il microfono in una stanza vuota",
			"nl":          "De microfoon dempen in een lege kamer",
			"ja":          "無人の部屋ではマイクをミュートする",
			"de":          "Mikrofon im leeren Raum stummschalten",
			"ro":          "Oprește microfonul într-o cameră goală",
			"tr":          "Boş odada mikrofonu kapat",
			"pl":          "Wyciszaj mikrofon w pustym pokoju",
		},
		"web_empty_room_note": {
			"en":          "Both need the room's Presence sensor, set in Home Assistant under the device's configuration, and wait for Empty room after. Muted, the mute light is on where there is one and the ring stays dark; the microphone is back as soon as the sensor sees somebody. It stays on while something needs it, such as the baby monitor, the ambient noise sensor, the clap gesture or an add-on that listens.",
			"ca":          "Totes dues necessiten el Presence sensor de l'habitació, que es posa a Home Assistant a la configuració del dispositiu, i esperen el temps d'Empty room after. Silenciat, el llum de silenci s'encén on n'hi ha i l'anell queda apagat; el micròfon torna així que el sensor veu algú. Es queda actiu mentre alguna cosa el necessita, com el vigilabebés, el sensor de soroll ambiental, el gest de picar de mans o un complement que escolta.",
			"ca-valencia": "Les dos necessiten el Presence sensor de l'habitació, que es posa en Home Assistant en la configuració del dispositiu, i esperen el temps d'Empty room after. Silenciat, el llum de silenci s'encén on n'hi ha i l'anell queda apagat; el micròfon torna en quant el sensor veu algú. Es queda actiu mentres alguna cosa el necessita, com el vigilabebés, el sensor de soroll ambiental, el gest de picar de mans o un complement que escolta.",
			"es":          "Ambas necesitan el Presence sensor de la habitación, que se indica en Home Assistant en la configuración del dispositivo, y esperan el tiempo de Empty room after. Silenciado, la luz de silencio se enciende donde la hay y el anillo queda apagado; el micrófono vuelve en cuanto el sensor ve a alguien. Sigue activo mientras algo lo necesita, como el vigilabebés, el sensor de ruido ambiental, el gesto de palmas o un complemento que escucha.",
			"fr":          "Les deux demandent le Presence sensor de la pièce, à indiquer dans Home Assistant dans la configuration de l'appareil, et attendent la durée Empty room after. Micro coupé, le voyant de coupure est allumé là où il y en a un et l'anneau reste éteint ; le micro revient dès que le capteur voit quelqu'un. Il reste actif tant que quelque chose en a besoin, comme l'écoute-bébé, le capteur de bruit ambiant, le geste de claquement de mains ou un module qui écoute.",
			"gl":          "As dúas precisan o Presence sensor do cuarto, que se indica en Home Assistant na configuración do dispositivo, e agardan o tempo de Empty room after. Silenciado, a luz de silencio acéndese onde a hai e o anel queda apagado; o micrófono volve en canto o sensor ve alguén. Segue activo mentres algo o precisa, como o vixiabebés, o sensor de ruído ambiental, o xesto de palmas ou un complemento que escoita.",
			"it":          "Entrambe richiedono il Presence sensor della stanza, indicato in Home Assistant nella configurazione del dispositivo, e aspettano il tempo di Empty room after. A microfono disattivato la spia è accesa dove c'è e l'anello resta spento; il microfono torna appena il sensore vede qualcuno. Resta attivo finché qualcosa lo richiede, come il baby monitor, il sensore di rumore ambientale, il gesto del battito di mani o un componente aggiuntivo che ascolta.",
			"nl":          "Beide hebben de Presence sensor van de kamer nodig, in te stellen in Home Assistant bij de configuratie van het apparaat, en wachten zo lang als Empty room after. Gedempt brandt het dempingslampje waar dat er is en blijft de ring donker; de microfoon is terug zodra de sensor iemand ziet. Hij blijft aan zolang iets hem nodig heeft, zoals de babyfoon, de sensor voor omgevingsgeluid, het klapgebaar of een add-on die luistert.",
			"ja":          "どちらも部屋のPresence sensorが必要です。Home Assistantのデバイスの設定で指定し、Empty room afterの時間だけ待ちます。ミュート中は、ミュートランプのある機器ではランプが点き、リングは消えたままです。センサーが人を検知するとすぐにマイクが戻ります。ベビーモニター、周囲の騒音センサー、拍手ジェスチャー、聞き取りを行うアドオンなど、マイクを必要とするものがある間はオンのままです。",
			"de":          "Beide brauchen den Presence sensor des Raums, den du in Home Assistant in der Konfiguration des Geräts einträgst, und warten so lange wie Empty room after. Stumm leuchtet die Stummtaste, wo es eine gibt, und der Ring bleibt aus; das Mikrofon ist zurück, sobald der Sensor jemanden sieht. Es bleibt an, solange etwas es braucht, etwa das Babyphone, der Sensor für Umgebungsgeräusche, die Klatschgeste oder ein Add-on, das zuhört.",
			"ro":          "Ambele au nevoie de Presence sensor al camerei, indicat în Home Assistant în configurația dispozitivului, și așteaptă timpul din Empty room after. Cu microfonul oprit, lumina de oprire este aprinsă unde există, iar inelul rămâne stins; microfonul revine imediat ce senzorul vede pe cineva. Rămâne pornit cât timp ceva are nevoie de el, cum ar fi monitorul pentru bebeluși, senzorul de zgomot ambiental, gestul de bătut din palme sau un supliment care ascultă.",
			"tr":          "İkisi de odanın Presence sensor'ünü gerektirir; Home Assistant'ta cihazın yapılandırmasında belirtilir ve Empty room after süresi kadar beklenir. Mikrofon kapalıyken, varsa sessize alma ışığı yanar ve halka karanlık kalır; sensör birini görür görmez mikrofon geri gelir. Bebek monitörü, ortam gürültüsü sensörü, alkış hareketi veya dinleyen bir eklenti gibi bir şey ona ihtiyaç duyduğu sürece açık kalır.",
			"pl":          "Oba wymagają czujnika Presence sensor dla pokoju, podanego w Home Assistant w konfiguracji urządzenia, i czekają tyle, ile ustawiono w Empty room after. Przy wyciszeniu świeci lampka wyciszenia, jeśli urządzenie ją ma, a pierścień pozostaje ciemny; mikrofon wraca, gdy tylko czujnik kogoś zobaczy. Pozostaje włączony, dopóki coś go potrzebuje, na przykład niania elektroniczna, czujnik hałasu otoczenia, gest klaśnięcia albo dodatek, który słucha.",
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
