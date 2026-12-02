package wikitext

import (
	"reflect"
	"testing"
)

func TestEachLink(t *testing.T) {
	site := site(t)
	text := `[[Euphrates]] and [[mesopotamia|old]] [[Star Wars: Episode IV]] [[New_York  City#History]]
[[#Here]] [[File:A.jpg|thumb|a [[stylus]] here]] [[:Category:Not in it]] [[Category:Ancient cities|Babylon]]
[[wikt:word]] [[fr:Babylone]] [[Wikipedia:About]] [[broken [[Tablet]] [[a{{b}}]] [[AT&amp;T]]`
	var got []string
	EachLink(text, site, func(t string, cat bool) {
		if cat {
			t = "cat:" + t
		}
		got = append(got, t)
	})
	want := []string{"Euphrates", "Mesopotamia", "Star Wars: Episode IV", "New York City", "Stylus",
		"cat:Ancient cities", "Tablet", "AT&T"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
}

func TestGeo(t *testing.T) {
	c, ok := PrimaryCoord("{{pagebanner}}\n{{geo|27.7172|85.3240|zoom=13}}\nKathmandu is...")
	if !ok || c.Lat < 27.7 || c.Lat > 27.72 || c.Lon < 85.3 || c.Lon > 85.33 || !c.Primary {
		t.Fatalf("geo: %+v %v", c, ok)
	}
}
