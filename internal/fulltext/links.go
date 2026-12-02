package fulltext

import "sort"

// Links and categories: while search inside articles is built, every
// article's [[links]] and [[Category:...]] are kept as terms no word can
// be (linkMark or catMark and the title), so the same lists and merging
// give "What links here" and the members of each category.

// sortedUpTo: lists up to this long are put in the order of their titles
// (every title is read); longer ones stay in the dump's order, read a
// page at a time.
var sortedUpTo = 5000

// HasLinks reports whether the index was built with the articles' links
// and categories (an index built before they were kept has neither).
func (ix *Index) HasLinks() bool { return ix.Meta.HasLinks }

// LinksTo returns the articles linking to title, from offset up to
// limit, and how many there are.
func (ix *Index) LinksTo(title string, offset, limit int) ([]Doc, int, error) {
	return ix.marked(linkMark+title, offset, limit)
}

// Members returns the articles in category cat (its name without the
// namespace), from offset up to limit, and how many there are.
func (ix *Index) Members(cat string, offset, limit int) ([]Doc, int, error) {
	return ix.marked(catMark+cat, offset, limit)
}

func (ix *Index) marked(term string, offset, limit int) ([]Doc, int, error) {
	row, ok, err := ix.lookup(term)
	if err != nil || !ok {
		return nil, 0, err
	}
	ps, err := ix.postings(row)
	if err != nil {
		return nil, 0, err
	}
	total := len(ps)
	if offset < 0 {
		offset = 0
	}
	if offset >= total {
		return nil, total, nil
	}
	end := total
	if limit > 0 && offset+limit < end {
		end = offset + limit
	}
	if total > sortedUpTo {
		ps = ps[offset:end]
	}
	docs := make([]Doc, 0, len(ps))
	for _, p := range ps {
		d, err := ix.Doc(p.doc)
		if err != nil {
			return nil, 0, err
		}
		docs = append(docs, d)
	}
	if total > sortedUpTo {
		return docs, total, nil
	}
	sort.Slice(docs, func(i, j int) bool { return docs[i].Title < docs[j].Title })
	return docs[offset:end], total, nil
}
