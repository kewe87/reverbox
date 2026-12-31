package locale

// The consent line of panel.keep, added to the tables from here so that they are left as they are.
func init() {
	const key = "web_addon_cap_panel_keep"
	uiEnglish[key] = "As the home screen, stays up during voice turns, ringing timers and alarms, notifications, announcements, the doorbell and the night, and shows them itself; it can stop or snooze what rings, dismiss a notification and end a voice turn; it is told the words of notifications and announcements."
	for lang, text := range map[string]string{
		"ca":          "Com a pantalla d'inici, es manté durant els torns de veu, els temporitzadors i les alarmes que sonen, les notificacions, els anuncis, el timbre i la nit, i els mostra ell mateix; pot aturar o posposar el que sona, descartar una notificació i acabar un torn de veu; rep el text de les notificacions i dels anuncis.",
		"ca-valencia": "Com a pantalla d'inici, es manté durant els torns de veu, els temporitzadors i les alarmes que sonen, les notificacions, els anuncis, el timbre i la nit, i els mostra ell mateix; pot aturar o posposar el que sona, descartar una notificació i acabar un torn de veu; rep el text de les notificacions i dels anuncis.",
		"es":          "Como pantalla de inicio, se mantiene durante los turnos de voz, los temporizadores y las alarmas que suenan, las notificaciones, los anuncios, el timbre y la noche, y los muestra él mismo; puede parar o posponer lo que suena, descartar una notificación y terminar un turno de voz; recibe el texto de las notificaciones y de los anuncios.",
		"fr":          "Comme écran d'accueil, reste affiché pendant les échanges vocaux, les minuteurs et les alarmes qui sonnent, les notifications, les annonces, la sonnette et la nuit, et les affiche lui-même ; il peut arrêter ou reporter ce qui sonne, écarter une notification et mettre fin à un échange vocal ; le texte des notifications et des annonces lui est transmis.",
		"gl":          "Como pantalla de inicio, mantense durante as quendas de voz, os temporizadores e as alarmas que soan, as notificacións, os anuncios, o timbre e a noite, e móstraos el mesmo; pode parar ou adiar o que soa, descartar unha notificación e rematar unha quenda de voz; recibe o texto das notificacións e dos anuncios.",
		"it":          "Come schermata principale, resta visibile durante i turni vocali, i timer e le sveglie che suonano, le notifiche, gli annunci, il campanello e la notte, e li mostra da sé; può fermare o rimandare ciò che suona, chiudere una notifica e terminare un turno vocale; riceve il testo delle notifiche e degli annunci.",
		"nl":          "Blijft als startscherm staan bij spraakbeurten, aflopende timers en wekkers, meldingen, omroepberichten, de deurbel en de nacht, en toont die zelf; het kan stoppen of snoozen wat er afgaat, een melding wegvegen en een spraakbeurt beëindigen; het krijgt de tekst van meldingen en omroepberichten.",
		"ja":          "ホーム画面として、音声でのやり取り、鳴っているタイマーやアラーム、通知、アナウンス、ドアベル、夜間も画面を使い続け、それらを自分で表示します。鳴っているものの停止やスヌーズ、通知の消去、音声でのやり取りの終了もできます。通知とアナウンスの本文が渡されます。",
		"de":          "Bleibt als Startbildschirm auch bei Sprachdialogen, klingelnden Timern und Weckern, Benachrichtigungen, Durchsagen, der Türklingel und nachts stehen und zeigt diese selbst an; er kann Klingeln beenden oder auf Schlummern stellen, eine Benachrichtigung wegwischen und einen Sprachdialog beenden; die Texte von Benachrichtigungen und Durchsagen werden ihm mitgeteilt.",
		"ro":          "Ca ecran de pornire, rămâne afișat în timpul conversațiilor vocale, al cronometrelor și alarmelor care sună, al notificărilor, anunțurilor, soneriei și noaptea și le afișează el însuși; poate opri sau amâna ceea ce sună, închide o notificare și încheia o conversație vocală; primește textul notificărilor și al anunțurilor.",
		"tr":          "Ana ekran olarak sesli konuşmalarda, çalan zamanlayıcı ve alarmlarda, bildirimlerde, duyurularda, kapı zili çaldığında ve gece ekranda kalır ve bunları kendisi gösterir; çalanı durdurabilir veya erteleyebilir, bir bildirimi kapatabilir ve sesli konuşmayı bitirebilir; bildirim ve duyuru metinleri ona iletilir.",
		"pl":          "Jako ekran główny pozostaje na ekranie podczas rozmów głosowych, dzwoniących minutników i alarmów, powiadomień, ogłoszeń, dzwonka do drzwi i w nocy, i sam je pokazuje; może wyłączyć lub odłożyć to, co dzwoni, zamknąć powiadomienie i zakończyć rozmowę głosową; otrzymuje treść powiadomień i ogłoszeń.",
	} {
		uiTranslations[lang][key] = text
	}
}
