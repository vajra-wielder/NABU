package wikitext

import (
	"strings"
	"testing"
)

func TestTexToMathML(t *testing.T) {
	for _, c := range []struct{ tex, want string }{
		{`x^2`, `<msup><mi>x</mi><mn>2</mn></msup>`},
		{`\frac{a}{b}`, `<mfrac><mrow><mi>a</mi></mrow><mrow><mi>b</mi></mrow></mfrac>`},
		{`\tfrac12`, `<mfrac><mn>1</mn><mn>2</mn></mfrac>`},
		{`\sqrt{x}`, `<msqrt><mrow><mi>x</mi></mrow></msqrt>`},
		{`\sqrt[3]{x}`, `<mroot><mrow><mi>x</mi></mrow><mrow><mn>3</mn></mrow></mroot>`},
		{`\sum_{i=1}^n i`, `<munderover><mo largeop="true" movablelimits="true">∑</mo>`},
		{`E = mc^2`, `<mi>E</mi><mo>=</mo><mi>m</mi><msup><mi>c</mi><mn>2</mn></msup>`},
		{`\alpha + \beta \leq \infty`, `<mi>α</mi><mo>+</mo><mi>β</mi><mo>≤</mo><mi>∞</mi>`},
		{`\left( \frac{1}{2} \right)`, `<mo stretchy="true">(</mo>`},
		{`\mathbb{R}^n`, `<mi>ℝ</mi>`},
		{`\sin x`, `<mi>sin</mi><mo lspace="0" rspace="0.17em">&#x2061;</mo><mi>x</mi>`},
		{`x \text{ for } y`, `<mtext>&#xa0;for&#xa0;</mtext>`},
		{`\begin{pmatrix} a & b \\ c & d \end{pmatrix}`, `<mtr><mtd><mi>a</mi></mtd><mtd><mi>b</mi></mtd></mtr><mtr><mtd><mi>c</mi></mtd>`},
		{`f(x) = \begin{cases} 1 & x > 0 \\ 0 & \text{otherwise} \end{cases}`, `<mtext>otherwise</mtext>`},
		{`{a \over b}`, `<mfrac><mrow><mi>a</mi></mrow><mrow><mi>b</mi></mrow></mfrac>`},
		{`\hat{x}`, `<mover accent="true"><mrow><mi>x</mi></mrow><mo>^</mo></mover>`},
		{`a \not= b`, `<mo>≠</mo>`},
		{`x < y`, `<mo>&lt;</mo>`},
		{`f'(x)`, `<msup><mi>f</mi><mo>′</mo></msup>`},
		{`\ce{H2O}`, `<msub><mi mathvariant="normal">H</mi><mn>2</mn></msub><mi mathvariant="normal">O</mi>`},
		{`\ce{SO4^2-}`, `<msup><msub><mi mathvariant="normal">O</mi><mn>4</mn></msub><mrow><mn>2</mn><mo>−</mo></mrow></msup>`},
		{`\ce{2H2 + O2 -> 2H2O}`, `<mn>2</mn><msub><mi mathvariant="normal">H</mi><mn>2</mn></msub><mo>+</mo>`},
		{`\ce{^{14}_{6}C}`, `<mmultiscripts><mi mathvariant="normal">C</mi><mprescripts/><mn>6</mn><mn>14</mn></mmultiscripts>`},
		{`\ce{H+}`, `<msup><mi mathvariant="normal">H</mi><mo>+</mo></msup>`},
	} {
		got, ok := TexToMathML(c.tex, false)
		if !ok || !strings.Contains(got, c.want) {
			t.Errorf("%s:\n got  %s\n want %s", c.tex, got, c.want)
		}
	}
	// Not understood: shown as TeX, not wrong.
	for _, tex := range []string{`\unknowncommand{x}`, `\frac{a}`, `x^{`, `\begin{tikzpicture}\end{tikzpicture}`} {
		if _, ok := TexToMathML(tex, false); ok {
			t.Errorf("%s: converted", tex)
		}
	}
	html := render(t, "Water is <chem>H2O</chem>; and <math>x^2</math>, also <math display=\"block\">\\sqrt{2}</math> and <math>\\badcmd</math>.").HTML
	has(t, html, `<math display="inline" alttext="H2O">`, `<math display="inline" alttext="x^2">`, `<div class="math-block"><math display="block"`,
		`<code class="math" title="TeX">\badcmd</code>`)
}

func TestTmath(t *testing.T) {
	has(t, render(t, "It is {{tmath|e^x}} or {{tmath|1= f(x) = b^x }}.").HTML,
		`<math display="inline" alttext="e^x">`, `alttext="f(x) = b^x"`)
}
