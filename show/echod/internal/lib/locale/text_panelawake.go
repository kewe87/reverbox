package locale

// The consent line and the short name of panel.awake, added to the tables from here so that they are
// left as they are.
func init() {
	const key, name = "web_addon_cap_panel_awake", "addon_right_panel.awake"
	uiEnglish[key] = "As the home screen, keeps the screen from dimming and from going off in an empty room while its page asks, for at most three hours without a touch; sleep, nobody home, the night and switching the screen off still apply."
	uiEnglish[name] = "Screen stays awake"
	for lang, text := range map[string][2]string{
		"ca":          {"Com a pantalla d'inici, evita que la pantalla s'atenuï o s'apagui en una habitació buida mentre la seva pàgina ho demana, com a màxim tres hores sense cap toc; el son, l'absència de tothom, la nit i l'apagada manual continuen valent.", "La pantalla es manté activa"},
		"ca-valencia": {"Com a pantalla d'inici, evita que la pantalla s'atenue o s'apague en una habitació buida mentres la seua pàgina ho demana, com a màxim tres hores sense cap toc; el son, l'absència de tots, la nit i l'apagada manual continuen valent.", "La pantalla es manté activa"},
		"es":          {"Como pantalla de inicio, evita que la pantalla se atenúe o se apague en una habitación vacía mientras su página lo pide, como máximo tres horas sin tocarla; el sueño, que no haya nadie en casa, la noche y apagarla a mano siguen valiendo.", "La pantalla sigue activa"},
		"fr":          {"Comme écran d'accueil, empêche l'écran de s'assombrir et de s'éteindre dans une pièce vide tant que sa page le demande, au plus trois heures sans être touché ; le sommeil, l'absence de tous, la nuit et l'extinction manuelle s'appliquent toujours.", "L'écran reste éveillé"},
		"gl":          {"Como pantalla de inicio, evita que a pantalla se atenúe ou se apague nun cuarto baleiro mentres a súa páxina o pida, como máximo tres horas sen tocala; o sono, que non haxa ninguén na casa, a noite e apagala á man seguen valendo.", "A pantalla segue activa"},
		"it":          {"Come schermata principale, impedisce allo schermo di attenuarsi e di spegnersi in una stanza vuota finché la sua pagina lo chiede, al massimo per tre ore senza un tocco; il sonno, nessuno in casa, la notte e lo spegnimento a mano valgono sempre.", "Lo schermo resta attivo"},
		"nl":          {"Houdt als startscherm het scherm aan en ongedimd in een lege kamer zolang zijn pagina erom vraagt, hoogstens drie uur zonder aanraking; slapen, niemand thuis, de nacht en zelf uitzetten gaan nog steeds voor.", "Scherm blijft wakker"},
		"ja":          {"ホーム画面として、ページが求めている間は、部屋が無人でも画面を暗くしたり消したりしません（タッチなしで最長3時間）。就寝、全員の外出、夜間、手動での消灯は引き続き優先されます。", "画面をつけたままにする"},
		"de":          {"Verhindert als Startbildschirm das Abdunkeln und das Ausschalten im leeren Raum, solange seine Seite darum bittet, höchstens drei Stunden ohne Berührung; Schlaf, niemand zu Hause, die Nacht und Ausschalten von Hand gehen weiterhin vor.", "Bildschirm bleibt wach"},
		"ro":          {"Ca ecran de pornire, împiedică estomparea ecranului și stingerea lui într-o cameră goală cât timp pagina sa o cere, cel mult trei ore fără atingere; somnul, lipsa tuturor de acasă, noaptea și oprirea manuală rămân prioritare.", "Ecranul rămâne activ"},
		"tr":          {"Ana ekran olarak, sayfası istediği sürece boş bir odada ekranın kararmasını ve kapanmasını önler; dokunulmadan en fazla üç saat. Uyku, evde kimsenin olmaması, gece ve ekranı elle kapatma yine önceliklidir.", "Ekran açık kalır"},
		"pl":          {"Jako ekran główny nie pozwala przyciemnić ani wyłączyć ekranu w pustym pokoju, dopóki jego strona o to prosi, najwyżej trzy godziny bez dotknięcia; sen, nieobecność domowników, noc i ręczne wyłączenie nadal mają pierwszeństwo.", "Ekran nie zasypia"},
	} {
		uiTranslations[lang][key], uiTranslations[lang][name] = text[0], text[1]
	}
}
