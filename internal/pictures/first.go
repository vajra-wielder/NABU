package pictures

import (
	"context"

	"github.com/vajra-wielder/nabu/internal/dump"
	"github.com/vajra-wielder/nabu/internal/wikitext"
)

// runFirst keeps, before the rest, the pictures of j.First (all of them,
// or the main one, as the job keeps) and the main picture of every
// article they link to: what matters most is there first, in an hour or
// two, where the whole of English takes a week.
func runFirst(ctx context.Context, j *Job, rd *dump.Reader, st Stores, f *Fetcher, host string, busy Busy, full func() bool, report func(Progress), save func()) error {
	site := rd.Site()
	load := func(title string) *dump.Page {
		e, _, err := rd.Index.Find(title)
		if err != nil {
			return nil
		}
		p, err := rd.Load(e)
		if err == nil && p.Redirect != "" {
			if e, _, err = rd.Index.Find(p.Redirect); err == nil {
				p, err = rd.Load(e)
			}
		}
		if err != nil || p.Redirect != "" {
			return nil
		}
		return p
	}
	var names []string
	seen := map[string]bool{}
	want := func(ns []string) {
		for _, n := range ns {
			if !seen[n] && !st.Has(n) {
				seen[n] = true
				names = append(names, n)
			}
		}
	}
	first := map[string]bool{}
	var linked []string
	for _, t := range j.First {
		p := load(t)
		if p == nil {
			continue
		}
		first[p.Title] = true
		want(PageNames(p.Title, p.Text, site, j.Mode == Lead))
		wikitext.EachLink(p.Text, site, func(target string, cat bool) {
			if !cat {
				linked = append(linked, target)
			}
		})
	}
	say := func(done, total int) {
		report(Progress{Job: *j, Waiting: "first the Essentials and the articles they link to (" +
			itoa(done) + " of " + itoa(total) + " articles)"})
	}
	done, total := len(j.First), len(j.First)
	for _, t := range linked {
		if !first[t] {
			first[t] = true
			total++
		}
	}
	keep := func() error {
		if len(names) == 0 {
			return nil
		}
		if full != nil && full() {
			return ErrFull
		}
		err := fetchAll(ctx, names, st, f, host, busy, func(w string) { report(Progress{Job: *j, Waiting: w}) }, j)
		names = names[:0]
		save()
		return err
	}
	say(done, total)
	if err := keep(); err != nil {
		return err
	}
	asked := map[string]bool{}
	for _, t := range linked {
		if asked[t] {
			continue
		}
		asked[t] = true
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if p := load(t); p != nil {
			want(PageNames(p.Title, p.Text, site, true))
		}
		done++
		if len(names) >= apiBatch {
			say(done, total)
			if err := keep(); err != nil {
				return err
			}
		}
	}
	return keep()
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}
