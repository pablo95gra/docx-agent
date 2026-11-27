package main

import (
	"fmt"
	"strings"
)

// replaceInParagraph replaces all occurrences of find in the paragraph's text,
// even when the text is split across several runs. Formatting of the first run
// of each match is kept.
func replaceInParagraph(p *Node, find, repl string) int {
	type seg struct {
		n     *Node
		start int
	}
	var segs []seg
	var full strings.Builder
	var walk func(n *Node)
	walk = func(n *Node) {
		for _, c := range n.Elems() {
			switch c.Local() {
			case "t":
				if c.Parent != nil && c.Parent.Local() == "r" {
					segs = append(segs, seg{c, full.Len()})
					full.WriteString(c.InnerText())
				}
			case "p", "txbxContent", "del", "instrText", "delText":
				// nested paragraphs are handled separately; skip deleted text
			default:
				walk(c)
			}
		}
	}
	walk(p)
	text := full.String()
	if find == "" || !strings.Contains(text, find) {
		return 0
	}
	var occ []int
	for i := 0; ; {
		j := strings.Index(text[i:], find)
		if j < 0 {
			break
		}
		occ = append(occ, i+j)
		i += j + len(find)
	}
	segAt := func(pos int) int {
		for i := len(segs) - 1; i >= 0; i-- {
			if segs[i].start <= pos {
				return i
			}
		}
		return 0
	}
	for k := len(occ) - 1; k >= 0; k-- {
		s, e := occ[k], occ[k]+len(find)
		i, j := segAt(s), segAt(e-1)
		cur := segs[i].n.InnerText()
		prefix := cur[:s-segs[i].start]
		if i == j {
			suffix := cur[e-segs[i].start:]
			segs[i].n.SetText(prefix + repl + suffix)
		} else {
			segs[i].n.SetText(prefix + repl)
			for m := i + 1; m < j; m++ {
				segs[m].n.SetText("")
			}
			last := segs[j].n.InnerText()
			segs[j].n.SetText(last[e-segs[j].start:])
			segs[j].n.SetAttr("xml:space", "preserve")
		}
		segs[i].n.SetAttr("xml:space", "preserve")
	}
	return len(occ)
}

// replaceText performs find/replace in the body, headers, footers and notes.
func (d *Doc) replaceText(find, repl string) (int, error) {
	if find == "" {
		return 0, fmt.Errorf("find text must not be empty")
	}
	count := 0
	replaceIn := func(root *Node) int {
		if d.track {
			return d.replaceTracked(root, find, repl)
		}
		c := 0
		for _, p := range root.FindAll("p") {
			c += replaceInParagraph(p, find, repl)
		}
		return c
	}
	count += replaceIn(d.doc)
	for _, rel := range d.rels.Root().ChildrenNamed("Relationship") {
		t := rel.Attr("Type")
		if !(strings.HasSuffix(t, "/header") || strings.HasSuffix(t, "/footer") ||
			strings.HasSuffix(t, "/footnotes") || strings.HasSuffix(t, "/endnotes")) {
			continue
		}
		part := resolveTarget(d.docPath, rel.Attr("Target"))
		n, err := parseXML(d.pkg.get(part))
		if err != nil {
			continue
		}
		if c := replaceIn(n); c > 0 {
			d.pkg.set(part, n.Bytes())
			count += c
		}
	}
	return count, nil
}

// findBodyChild returns the first top-level body element whose text contains s.
func (d *Doc) findBodyChild(s string) *Node {
	r := &reader{d: d}
	for _, c := range d.body().Elems() {
		var txt string
		switch c.Local() {
		case "p":
			txt = r.paragraphText(c)
		case "tbl", "sdt":
			var parts []string
			for _, p := range c.FindAll("p") {
				parts = append(parts, r.paragraphText(p))
			}
			txt = strings.Join(parts, "\n")
		default:
			continue
		}
		if strings.Contains(txt, s) {
			return c
		}
	}
	return nil
}

// deleteBlocks removes top-level paragraphs/tables containing the text. Returns count.
func (d *Doc) deleteBlocks(s string, all bool) int {
	n := 0
	for {
		c := d.findBodyChild(s)
		if c == nil {
			return n
		}
		d.deleteNode(c)
		n++
		if !all {
			return n
		}
	}
}
