package wikitext

import (
	"strings"
	"testing"
)

func TestMoreTemplates(t *testing.T) {
	for _, c := range []struct{ src, want string }{
		{"{{Redirect|Babel}}", `"Babel" redirects here. For other uses, see <a href="/w/Babel_%28disambiguation%29"`},
		{"{{Redirect|Babel|the tower|Tower of Babel}}", `For the tower, see <a href="/w/Tower_of_Babel"`},
		{"{{Other uses}}", `For other uses, see <a href="/w/Test_page_%28disambiguation%29"`},
		{"{{For|the city|Babylon|Babylonia}}", "For the city, see"},
		{"Sailed on {{USS|Enterprise|CV-6}} and {{HMS|Victory}}.", `USS <i>Enterprise</i> (CV-6)</a>`},
		{"{{Ship|HMS|Victory}}", `HMS <i>Victory</i></a>`},
		{"Water is {{chem2|H2O}}, sulfate {{chem2|SO4^2-}}.", "H<sub>2</sub>O"},
		{"{{chem2|SO4^2-}}", "SO<sub>4</sub><sup>2−</sup>"},
		{"See {{Bibleverse|John|3:16|KJV}} and {{bibleverse|1|John|4:8}}.", "John 3:16 and 1 John 4:8"},
		{"{{Section link|Babylon|History}}", `Babylon §&nbsp;History</a>`},
		{"Babel, {{lit|gate of god}}.", "lit.</abbr> 'gate of god'"},
		{"Named {{gloss|wedge}}.", "“wedge”"},
		{"France ({{native name|fr|République française}})", "<i>République française</i>"},
		{"Written {{in lang|fr}}.", "(in French)"},
		{"Cost {{US$|100}}.", "US$100"},
		{"Smith{{'s}} book", "Smith&#39;s book"},
		{"{{legend|#ff0000|Red area}}", `<span style="color:#ff0000" aria-hidden="true">■</span> Red area`},
		{"GDP {{increasepositive}} 3%", "▲ 3%"},
		{"{{Annotated link|Babylon}}", `<a href="/w/Babylon"`},
		{"Arabic {{tlit|ar|kitāb}}", "<i>kitāb</i>"},
		{"B{{music|flat}} major", "B♭ major"},
		{"An {{sclass|Iowa|battleship}}", `<i>Iowa</i>-class battleship</a>`},
		{"Rising {{CO2}}", "CO<sub>2</sub>"},
		{"A note.{{notetag|Explained here.}}", "Explained here."},
		{"Worth {{Format price|{{Inflation|US|100|1900}}}} in {{Inflation/year|US}}.", "Worth (present-day value) in today."},
		{"{{Historical populations|1900|1,000|1950|2,500}}", "<td>1950</td><td style=\"text-align:right\">2,500</td>"},
	} {
		has(t, render(t, c.src).HTML, c.want)
	}
	// In a table: nominated.
	has(t, render(t, "{|\n|-\n| 2001 || Film || {{nom}}\n|}").HTML, "Nominated")
}

func TestNavboxFromTemplatePage(t *testing.T) {
	pages := map[string]string{
		"Planets": `{{Navbox
| name  = Planets
| state = {{{state|autocollapse}}}
| title = [[Planet]]s of the [[Solar System]]
| group1 = Inner
| list1  =
* [[Mercury (planet)|Mercury]]
* [[Venus]]
| group2 = Outer
| list2  = [[Jupiter]] • [[Saturn]]
}}<noinclude>{{Documentation}}[[Category:Navboxes]]</noinclude>`,
		"Not a box": `{| class="wikitable"
|}`,
	}
	ctx := &Context{Title: "Earth", Site: site(t),
		PageURL:  func(s string) string { return "/w/" + s },
		ImageURL: func(string, int) string { return "" },
		Template: func(name string) (string, bool) { s, ok := pages[name]; return s, ok }}
	html := Render("Earth is a planet.\n\n{{Planets}}\n{{Not a box}}\n{{Missing box}}", ctx).HTML
	has(t, html, `<details class="navbox"><summary><a href="/w/Planet"`, `Solar System</a></summary>`,
		`<th scope="row">Inner</th><td><a href="/w/Mercury (planet)" title="Mercury (planet)">Mercury</a> · <a href="/w/Venus"`,
		`<th scope="row">Outer</th>`)
	for _, bad := range []string{"wikitable", "Documentation", "Category:Navboxes", "autocollapse"} {
		if strings.Contains(html, bad) {
			t.Errorf("%q in:\n%s", bad, html)
		}
	}
	// Without the template pages (an older dump): left out, as before.
	ctx.Template = nil
	if html := Render("{{Planets}}", ctx).HTML; strings.Contains(html, "navbox") {
		t.Errorf("navbox from nothing: %s", html)
	}
}

func TestInfoboxImageAndChemistrySections(t *testing.T) {
	html := render(t, "{{Infobox mathematical function\n| name = Exponential\n| image = Image:exp.svg{{!}}class=skin-invert-image\n| caption = Graph\n}}").HTML
	has(t, html, `https://img.example/exp.svg`, "Graph")
	if strings.Contains(html, "skin-invert") || strings.Contains(html, "Image:exp") {
		t.Errorf("image settings shown:\n%s", html)
	}
	html = render(t, "{{Chembox\n| Name = Ammonia\n| Section1 = {{Chembox Identifiers\n| CASNo = 7664-41-7\n| UNII = 5138Q19F1X\n}}\n| Section2 = {{Chembox Properties\n| Formula = NH3\n| BoilingPtC = −33.34\n}}\n}}").HTML
	has(t, html, `<details class="infobox-more"><summary>Identifiers</summary>`, "7664-41-7",
		`class="infobox-title">Properties</th>`)
}

func TestChemistryBoxFields(t *testing.T) {
	html := render(t, "{{Chembox\n| Name = Glucose\n| Section2 = {{Chembox Properties\n| C=6 | H=12 | O=6\n| MeltingPtC = 146\n| pKa = 12.16\n}}\n| Section3 = {{Chembox Hazards\n| GHSSignalWord = Warning\n| NFPA-H = 1\n}}\n| Section4 = {{Chembox Related\n| OtherFunction_label = sugars\n| OtherFunction = [[Fructose]]\n}}\n}}").HTML
	has(t, html, `<th scope="row">Formula</th><td>C<sub>6</sub>H<sub>12</sub>O<sub>6</sub></td>`,
		`<th scope="row">Melting point</th><td>146&nbsp;°C</td>`, `<th scope="row">Acidity (pKa)</th>`,
		`<th scope="row">Signal word</th>`, `<th scope="row">NFPA 704: health</th>`,
		`<th scope="row">Related sugars</th><td><a href="/w/Fructose"`)
	for _, bad := range []string{">C</th>", ">H</th>", "Meltingptc", "Otherfunction"} {
		if strings.Contains(html, bad) {
			t.Errorf("%q in:\n%s", bad, html)
		}
	}
}

func TestDrugBox(t *testing.T) {
	html := render(t, "{{Drugbox\n| Drug_name = Aspirin\n| ATC_prefix = A01\n| ATC_suffix = AD05\n| ATC_supplemental = {{ATC|B01|AC06}}\n| melting_point = 135\n| solubility = 3\n| sol_units = g/L\n| legal_AU = S6\n| legal_AU_comment = (pharmacy)\n| pregnancy_AU = C\n| CAS_number = 50-78-2\n| PubChem = 2244\n| C=9 | H=8 | O=4\n| elimination_half-life = 2–3 h\n}}").HTML
	has(t, html, `<th scope="row">ATC code</th><td>A01AD05, B01AC06</td>`, `<th scope="row">Melting point</th><td>135&nbsp;°C</td>`,
		`<th scope="row">Solubility in water</th><td>3&nbsp;g/L</td>`, `<th scope="row">Legal status (Australia)</th><td>S6 (pharmacy)</td>`,
		`<th scope="row">Pregnancy category (Australia)</th>`, `C<sub>9</sub>H<sub>8</sub>O<sub>4</sub>`,
		`<details class="infobox-more"><summary>Identifiers</summary><table class="infobox-ids"><tr><th scope="row">Cas number</th><td>50-78-2</td>`,
		`<th scope="row">Elimination half-life</th>`)
	for _, bad := range []string{"Atc suffix", "Legal au comment", "Sol units"} {
		if strings.Contains(html, bad) {
			t.Errorf("%q in:\n%s", bad, html)
		}
	}
}

func TestSportsAndPeopleTemplates(t *testing.T) {
	for _, c := range []struct{ src, want string }{
		{"{|\n|-\n| {{gold1}} || Name\n|}", `style="background:#F7F6A8;text-align:center">1</td>`},
		{"Sir Isaac Newton {{post-nominals|country=GBR|PRS}}", "<small>PRS</small>"},
		{"Tall: {{height|m=1.85}}", "1.85&nbsp;m (6&nbsp;ft 1&nbsp;in)"},
		{"Tall: {{height|ft=6|in=1}}", "6&nbsp;ft 1&nbsp;in (1.85&nbsp;m)"},
		{"Won by {{FRA}}", `<a href="/w/France"`},
		{"Team {{flagIOC2|RUS|1996 Summer}}", `<a href="/w/Russia"`},
		{"Died {{death year and age|2020|1950}}.", "2020 (aged 69–70)"},
		{"Marie Curie ({{nee|Skłodowska}})", "<i>née</i> Skłodowska"},
		{"In {{nfl year|1999}}", `1999 NFL season`},
		{"At {{stn|Paddington}}", `href="/w/Paddington_railway_station"`},
		{"{{airport codes|LHR|EGLL}}", "IATA: LHR · ICAO: EGLL"},
	} {
		has(t, render(t, c.src).HTML, c.want)
	}
}
