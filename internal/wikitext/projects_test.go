package wikitext

import (
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/vajra-wielder/nabu/internal/dump"
)

func renderOn(t *testing.T, db, title, src string) string {
	t.Helper()
	cs := "first-letter"
	if strings.HasSuffix(db, "wiktionary") {
		cs = "case-sensitive" // as Wiktionary is
	}
	si, err := dump.ParseSiteinfo(strings.NewReader(`<mediawiki xml:lang="en"><siteinfo><sitename>Wiki</sitename><dbname>` + db + `</dbname>
<case>` + cs + `</case><namespaces><namespace key="0" case="` + cs + `" /><namespace key="6" case="first-letter">File</namespace>
<namespace key="14" case="first-letter">Category</namespace><namespace key="102" case="first-letter">Cookbook</namespace></namespaces></siteinfo>`))
	if err != nil {
		t.Fatal(err)
	}
	return Render(src, &Context{
		Title:    title,
		Site:     si,
		PageURL:  func(s string) string { return "/w/" + url.PathEscape(strings.ReplaceAll(s, " ", "_")) },
		ImageURL: func(f string, w int) string { return "https://img.example/" + f },
		Now:      time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
	}).HTML
}

func TestEnglishWiktionary(t *testing.T) {
	html := renderOn(t, "enwiktionary", "water", `==English==
===Etymology===
From {{inh|en|enm|water}}, from {{inh|en|ang|wæter}}, from {{inh|en|gem-pro|*watōr}}. Cognate with {{cog|de|Wasser}}.
===Pronunciation===
* {{IPA|en|/ˈwɔːtə/}}
* {{audio|en|en-us-water.ogg|a=US}}
* {{rhymes|en|ɔːtə(ɹ)|s=2}}
===Noun===
{{en-noun|-|s}}
# {{lb|en|uncountable}} A clear liquid {{gloss|H2O}}.
#: {{ux|en|I drank some '''water'''.}}
#* {{quote-book|en|year=1899|author=w:Stephen Crane|title=s:Twelve O'Clock|passage=Roddle was left '''free'''.}}
#* {{RQ:Economist|date=2013-08-10|author=Schumpeter|passage=a '''free''' society}}
# {{plural of|en|wave}}
====Synonyms====
* {{syn|en|aqua|Adam's ale}}
====Translations====
{{trans-top|clear liquid}}
* French: {{t+|fr|eau|f}}
{{trans-bottom}}
`)
	has(t, html, "Middle English", `href="/w/water#Middle_English"`, "Old English", "German", "Wasser",
		"IPA: /ˈwɔːtə/", "Rhymes: -ɔːtə(ɹ)", "<b>water</b>", "<i>uncountable</i>", "<i>H2O</i>",
		"<i>I drank some <b>water</b>.</i>", "<b>1899</b>, Stephen Crane, <i>Twelve O'Clock</i>", "a <b>free</b> society",
		"Proto-Germanic <i>*watōr</i>", "plural of", `href="/w/wave#English"`, "Synonyms:", "aqua",
		"clear liquid", `href="/w/eau#French"`, "<i>f</i>")
	if strings.Contains(html, "<li></li>") || strings.Contains(html, "en-us-water") {
		t.Errorf("empty item or sound file left:\n%s", html)
	}
}

func TestSimpleWiktionary(t *testing.T) {
	html := renderOn(t, "simplewiktionary", "water", `=== Pronunciation ===
* {{UK}}
** {{IPA|/ˈwɔːtə/}}
** {{SAMPA|/"wO:t@/}}
* {{audio|en-uk-water.ogg|UK}}
== Noun ==
{{noun}}
# {{uncountable}}; {{chemistry}} '''Water''' is a clear [[liquid]]. {{syn|dihydrogen monoxide}}
# {{context|US}} {{biology}} '''Water''' is [[amniotic fluid]].
`)
	has(t, html, "<i>UK</i>", "IPA: /ˈwɔːtə/", "<b>water</b>", "<i>uncountable</i>", "<i>chemistry</i>",
		"Synonyms:", `href="/w/dihydrogen_monoxide#English"`, "<i>US</i>", "<i>biology</i>")
	if strings.Contains(html, "wO:t@") || strings.Contains(html, "<li></li>") {
		t.Errorf("SAMPA or an empty item left:\n%s", html)
	}
}

func TestWikivoyageListings(t *testing.T) {
	html := renderOn(t, "enwikivoyage", "Kathmandu", `{{pagebanner|Kathmandu banner.jpg}}
==See==
* {{see | name=Durbar Square | alt=Hanuman Dhoka | url=https://example.org | address=Basantapur | directions=centre of the old town | phone=+977 1 4268969 | hours=7AM-7PM | price=Rs 1000 | content=Palaces and temples.}}
{{warningbox|Traffic is heavy.}}
`)
	has(t, html, `Durbar Square`, `href="https://example.org"`, "(Hanuman Dhoka)", "Basantapur", "<i>centre of the old town</i>",
		"☎ +977 1 4268969", "7AM-7PM", "Rs 1000", "Palaces and temples.", "Warning:", "Traffic is heavy.")
	if strings.Contains(html, "banner") {
		t.Errorf("page banner left:\n%s", html)
	}
}

func TestProjectTemplatesStayInTheirProject(t *testing.T) {
	// On Wikipedia, {{l}} and {{see}} are not Wiktionary's or Wikivoyage's.
	html := renderOn(t, "enwiki", "Test", "A {{see|name=Nothing}} B {{countable}} C")
	if strings.Contains(html, "Nothing") || strings.Contains(html, "countable") {
		t.Errorf("a project's templates used on Wikipedia:\n%s", html)
	}
}

func TestProjectsOfDumps(t *testing.T) {
	for db, want := range map[string][2]string{
		"enwiki": {"wikipedia", "en"}, "simplewiktionary": {"wiktionary", "simple"}, "enwikivoyage": {"wikivoyage", "en"},
		"zh_yuewiki": {"wikipedia", "zh-yue"}, "frwikibooks": {"wikibooks", "fr"},
	} {
		if p, l := dump.Project(db), dump.LangOf(db); p != want[0] || l != want[1] {
			t.Errorf("%s: %s %s", db, p, l)
		}
	}
	if !dump.ContentNS("enwikibooks", 102) || dump.ContentNS("enwiki", 102) || dump.ContentNS("enwikibooks", 103) {
		t.Error("content namespaces")
	}
}
