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
