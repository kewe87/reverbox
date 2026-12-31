//go:build reverbox

package locale

import "strings"

// The Reverbox edition's catalogs name nothing it does not carry: the settings page's lines that do are
// cut here, in every language. The catalogs are filled in text.go and text_emptyroom.go, which run
// before this file.
func init() {
	edit := func(key string, change func(lang, text string) string) {
		uiEnglish[key] = change("en", uiEnglish[key])
		for lang, c := range uiTranslations {
			if text, ok := c[key]; ok {
				c[key] = change(lang, text)
			}
		}
	}

	// The Privacy tab holds no baby monitor and no remote access: it is named for the card it has.
	uiEnglish["web_tabs_privacy_blurb"] = uiEnglish["web_lock_title"]
	for _, c := range uiTranslations {
		if title, ok := c["web_lock_title"]; ok {
			c["web_tabs_privacy_blurb"] = title
		}
	}

	// The last sentence is the baby monitor's link.
	edit("web_page_this_page_note", func(lang, text string) string {
		end := sentenceEnd(lang)
		body := strings.TrimSuffix(text, strings.TrimSpace(end))
		if i := strings.LastIndex(body, end); i >= 0 {
			return text[:i] + strings.TrimSpace(end)
		}
		return text
	})
	// Music by voice is the built-in assistant's: the sentences before how Music Assistant gets to know
	// the device go. Japanese says it in two.
	edit("web_music_intro_s", func(lang, text string) string {
		n := 1
		if lang == "ja" {
			n = 2
		}
		for range n {
			_, text, _ = strings.Cut(text, sentenceEnd(lang))
		}
		return text
	})
	// Only the first sentence: the next one names the built-in assistant and realtime voice.
	edit("web_replyplayer_only_ha", func(lang, text string) string {
		first, _, ok := strings.Cut(text, sentenceEnd(lang))
		if !ok {
			return text
		}
		return first + strings.TrimSpace(sentenceEnd(lang))
	})
	// Spotify Connect in the list of what is let in over the network.
	edit("web_settingsfile_left_out", func(_, text string) string {
		return strings.NewReplacer("Spotify Connect, ", "", "Spotify Connect、", "").Replace(text)
	})

	// A wake word for realtime voice, and the baby monitor among what holds the microphone on.
	for lang, cut := range map[string][2]string{
		"en":          {", and a wake word for realtime voice cannot call", "the baby monitor, "},
		"ca":          {", i una paraula d'activació per a la veu en temps real no pot trucar", "el vigilabebés, "},
		"ca-valencia": {", i una paraula d'activació per a veu en temps real no pot cridar", "el vigilabebés, "},
		"es":          {", y una palabra de activación para la voz en tiempo real no puede llamar", "el vigilabebés, "},
		"fr":          {" ; un mot d'activation pour la voix en temps réel ne peut pas appeler", "l'écoute-bébé, "},
		"gl":          {", e unha palabra de activación para voz en tempo real non pode chamar", "o vixiabebés, "},
		"it":          {"; una parola di attivazione per la voce in tempo reale non può chiamare", "il baby monitor, "},
		"nl":          {", en een wekwoord voor realtime spraak kan niet bellen", "de babyfoon, "},
		"ja":          {"で、リアルタイム音声用のウェイクワードでは発信できません", "ベビーモニター、"},
		"de":          {", und ein Weckwort für Echtzeit-Sprache kann nicht anrufen", "das Babyphone, "},
		"ro":          {", iar un cuvânt de trezire pentru vocea în timp real nu poate apela", "monitorul pentru bebeluși, "},
		"tr":          {"; gerçek zamanlı konuşma için olan bir uyandırma sözcüğü arama yapamaz", "Bebek monitörü, "},
		"pl":          {"; słowo wybudzające dla głosu w czasie rzeczywistym nie może dzwonić", "niania elektroniczna, "},
	} {
		c, with := uiTranslations[lang], ""
		if lang == "en" {
			c = uiEnglish
		}
		// Japanese ties the two halves of its sentence together: the first one is given an end of its own.
		if lang == "ja" {
			with = "です"
		}
		c["web_wakecall_note"] = strings.Replace(c["web_wakecall_note"], cut[0], with, 1)
		c["web_empty_room_note"] = strings.Replace(c["web_empty_room_note"], cut[1], "", 1)
	}
	tr := uiTranslations["tr"]
	// The Turkish sentence began with the baby monitor: what follows begins it now.
	tr["web_empty_room_note"] = strings.Replace(tr["web_empty_room_note"], " ortam gürültüsü", " Ortam gürültüsü", 1)
}

// sentenceEnd is what ends a sentence, with what parts it from the next.
func sentenceEnd(lang string) string {
	if lang == "ja" {
		return "。"
	}
	return ". "
}
