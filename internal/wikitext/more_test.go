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
