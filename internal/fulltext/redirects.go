package fulltext

import (
	"bufio"
	"encoding/binary"
	"io"
	"os"
	"sort"
	"strings"
)

// The titles of redirects are other names of their articles, searched
// for too: kept while the articles are read, and added once every
// article is known.

// redirectTF is the weight of a word of a redirect's title.
const redirectTF = 8

// keepRedirects writes the redirects of a bundle to the redirects file:
// their articles may not have been read yet.
func (b *ftsBuilder) keepRedirects(rs [][2]string) {
	var tmp [binary.MaxVarintLen64]byte
	for _, r := range rs {
		for _, t := range r {
			b.redirects.Write(tmp[:binary.PutUvarint(tmp[:], uint64(len(t)))])
			b.redirects.WriteString(t)
		}
		b.nredir++
	}
}

// addRedirects gives each article the words of its redirects' titles,
// as words of its title: "heart attack" finds Myocardial infarction.
func (b *ftsBuilder) addRedirects(f *os.File, rules Rules, titles *titleSets, lang string) error {
	if err := b.redirects.Flush(); err != nil {
		return friendly(err)
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return err
	}
	r := bufio.NewReaderSize(f, 1<<20)
	read := func() (string, error) {
		n, err := binary.ReadUvarint(r)
		if err != nil {
			return "", err
		}
		buf := make([]byte, n)
		_, err = io.ReadFull(r, buf)
		return string(buf), err
	}
	counts, titled := map[string]int{}, map[string]bool{}
	for i := 0; i < b.nredir; i++ {
		title, err := read()
		if err != nil {
			return err
		}
		target, err := read()
		if err != nil {
			return err
		}
		doc, ok := b.docOfTitle(target)
		if !ok {
			continue // to a redirect, or to nothing
		}
		for k := range counts {
			delete(counts, k)
		}
		for k := range titled {
			delete(titled, k)
		}
		TokenizeBreaks(title, adder(counts, titled, 3, rules, titles, nil, lang))
		for t := range counts {
			// The highest weight: another name of the article counts as
			// much as a word it is full of.
			b.redir.add(t, posting{doc, redirectTF | inTitle})
			if !strings.HasPrefix(t, phraseMark) {
				// known as a word of another name of the article, for the
				// bonus words of titles get when ranking (search.go)
				b.redir.add(altMark+t, posting{doc, 1})
			}
		}
		if b.redir.full() {
			if err := b.redir.flush(); err != nil {
				return err
			}
		}
	}
	return nil
}

// inOrder sorts a word's articles when the redirects added some out of
// order, an article met twice counted once (its weights added).
func inOrder(ps []posting) []posting {
	// The articles' own come first, in order; the redirects' after them.
	k := 1
	for k < len(ps) && ps[k].doc > ps[k-1].doc {
		k++
	}
	if k >= len(ps) {
		return ps
	}
	// Sort only the tail, then merge it in: a list of millions with a few
	// thousand added (English) is not sorted again whole.
	tail := append([]posting(nil), ps[k:]...)
	sort.Slice(tail, func(i, j int) bool { return tail[i].doc < tail[j].doc })
	head := ps[:k]
	out := make([]posting, 0, len(ps))
	add := func(p posting) {
		if n := len(out); n > 0 && out[n-1].doc == p.doc {
			last := &out[n-1]
			tf := int(last.tf&^inTitle) + int(p.tf&^inTitle)
			if tf > 127 {
				tf = 127
			}
			last.tf = uint8(tf) | (last.tf|p.tf)&inTitle
			return
		}
		out = append(out, p)
	}
	i, j := 0, 0
	for i < len(head) || j < len(tail) {
		if j >= len(tail) || i < len(head) && head[i].doc <= tail[j].doc {
			add(head[i])
			i++
		} else {
			add(tail[j])
			j++
		}
	}
	return out
}
