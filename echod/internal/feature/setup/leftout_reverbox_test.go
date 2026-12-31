//go:build reverbox

package setup

import (
	"html"
	"regexp"
	"strings"
	"testing"

	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/lib/locale"
)

// leftOutCards are the sections of what this edition does not carry.
var leftOutCards = []string{"baby", "brain", "realtime", "remote", "deck", "share", "devices", "wallclock",
	"netbird", "tailscale", "zigbee"}

// leftOutWords name them, in the languages the page is drawn in. Spotify and Snapcast are names, the same
// in all of them; then the baby monitor and realtime voice as each catalog calls them.
var leftOutWords = regexp.MustCompile(`(?i)spotify|snapcast|tessera|netbird|wall ?clock|(?-i:\bOBS\b)|amazon|` +
	`chat model|built-in assistant|answers directly|remote access|` +
	`baby monitor|babyphone|babyfoon|vigilabebés|écoute-bébé|vixiabebés|ベビーモニター|bebeluși|bebek|niani|` +
	`realtime|real-time|temps real|temps réel|tiempo real|tempo real|tempo reale|echtzeit|リアルタイム音声|timp real|gerçek zamanlı|czasie rzeczywistym`)

// No tab has a section or a line of what is left out, in any language.
func TestNothingLeftOutOnThePage(t *testing.T) {
	config.DirectBuilt = directShipped
	t.Cleanup(func() { config.DirectBuilt = true })
	f, c := in(t)
	t.Cleanup(func() { _ = config.Set().Screen().Language("") })
	hidden := regexp.MustCompile(`(?s)<style.*?</style>|<script.*?</script>|<[^>]+>`)

	for _, lang := range []string{"en", "ca", "ca-valencia", "de", "es", "fr", "gl", "it", "ja", "nl", "pl", "ro", "tr"} {
		if err := config.Set().Screen().Language(lang); err != nil {
			t.Fatal(err)
		}
		// A language with no catalog of its own would read the English page a second time.
		if lang != "en" && locale.Text(lang, "web_save") == locale.Text("en", "web_save") {
			t.Fatalf("%s has no catalog", lang)
		}
		var all strings.Builder
		for _, tab := range shownTabs() {
			body := get(f, "/setup?tab="+tab.id, c).Body.String()
			all.WriteString(body)
			for _, id := range leftOutCards {
				if strings.Contains(body, `id="sec-`+id+`"`) {
					t.Errorf("%s, %s: the %s section is on the page", lang, tab.id, id)
				}
			}
			for _, line := range strings.Split(html.UnescapeString(hidden.ReplaceAllString(body, "\n")), "\n") {
				if word := leftOutWords.FindString(line); word != "" {
					t.Errorf("%s, %s: %q in %q", lang, tab.id, word, strings.TrimSpace(line))
				}
			}
		}
		// The cards the words were cut from are still there.
		for _, id := range []string{"streaming", "music", "listening", "wakecall", "replyplayer", "thispage", "settingsfile"} {
			if !strings.Contains(all.String(), `id="sec-`+id+`"`) {
				t.Errorf("%s: the %s section is gone", lang, id)
			}
		}
	}
}

// A form left open on a page a build with those cards drew changes nothing that is saved.
func TestLeftOutFormsKeepWhatIsSaved(t *testing.T) {
	config.DirectBuilt = directShipped
	t.Cleanup(func() { config.DirectBuilt = true })
	f, c := in(t)
	for _, err := range []error{
		config.Set().Brain().Set(config.Brain{Mode: config.BrainDirect, STT: "stt.invalid:1", TTS: "tts.invalid:1", LLM: "http://llm.invalid"}),
		config.Set().Streaming().Spotify(true),
		config.Set().Streaming().SpotifyBitrate(320),
		config.Set().Streaming().SpotifyNormalize(true),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, form := range []string{"brain", "realtime", "streaming"} {
		post(t, f, c, map[string][]string{"what": {form}})
	}
	got := config.Get()
	if got.Brain.Mode != config.BrainDirect || got.Brain.LLM != "http://llm.invalid" {
		t.Errorf("the direct pipeline's settings are %+v", got.Brain)
	}
	if s := got.Streaming; !s.Spotify || s.SpotifyKbps() != 320 || !s.SpotifyNormalize {
		t.Errorf("Spotify's settings are %+v", s)
	}
}
