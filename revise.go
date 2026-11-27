package main

// Targeted edits of existing documents: paragraph rewrite (word-level diff that
// keeps formatting), table cells and rows, styles, comments, and Word tracked
// changes (revision marks) so that a human can accept or reject each change.

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"path"
	"strconv"
	"strings"
	"time"
	"unicode"
)

const (
	relComments = "http://schemas.openxmlformats.org/officeDocument/2006/relationships/comments"
	ctComments  = "application/vnd.openxmlformats-officedocument.wordprocessingml.comments+xml"
)

type EditSpec struct {
	Author       string      `json:"author,omitempty"`
	TrackChanges *bool       `json:"trackChanges,omitempty"`
	Styles       []StyleSpec `json:"styles,omitempty"`
	Edits        []Edit      `json:"edits"`
}

type Edit struct {
	Op       string  `json:"op"`
	Block    *int    `json:"block,omitempty"`
	Match    string  `json:"match,omitempty"`
	Item     *int    `json:"item,omitempty"`
	Row      *int    `json:"row,omitempty"`
	Col      *int    `json:"col,omitempty"`
	Text     *string `json:"text,omitempty"`
	Runs     []Run   `json:"runs,omitempty"`
	Style    string  `json:"style,omitempty"`
	Position string  `json:"position,omitempty"`
	Blocks   []Block `json:"blocks,omitempty"`
	Cells    []Cell  `json:"cells,omitempty"`
	Find     string  `json:"find,omitempty"`
	Replace  *string `json:"replace,omitempty"`
	Anchor   string  `json:"anchor,omitempty"`
}

func parseEditSpec(data []byte) (*EditSpec, error) {
	data = bytes.TrimSpace(data)
	var spec EditSpec
	if len(data) > 0 && data[0] == '[' {
		dec := json.NewDecoder(bytes.NewReader(data))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&spec.Edits); err != nil {
			return nil, fmt.Errorf("invalid edits: %v (run 'docx-agent schema' for the format)", err)
		}
		return &spec, nil
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&spec); err != nil {
		return nil, fmt.Errorf("invalid edit spec: %v (expected {\"edits\":[...]}, run 'docx-agent schema' for the format)", err)
	}
	if len(spec.Edits) == 0 {
		return nil, fmt.Errorf("no edits given: expected {\"edits\":[{\"op\":...}]}")
	}
	return &spec, nil
}

// ---------------------------------------------------------------------------
// XML helpers

func (n *Node) Clone() *Node {
	c := &Node{Kind: n.Kind, Name: n.Name, Text: n.Text}
	c.Attrs = append([]xml.Attr(nil), n.Attrs...)
	for _, ch := range n.Children {
		cc := ch.Clone()
		cc.Parent = c
		c.Children = append(c.Children, cc)
	}
	return c
}

func innerXML(n *Node) string {
	var b bytes.Buffer
	for _, c := range n.Children {
		c.write(&b)
	}
	return b.String()
}

func newElem(name string) *Node { return &Node{Kind: kindElem, Name: name} }

func prefixOf(name string) string {
	if i := strings.IndexByte(name, ':'); i >= 0 {
		return name[:i+1]
	}
	return ""
}

// ---------------------------------------------------------------------------
// revisions

func (d *Doc) setRevisionMode(track bool, author string) {
	d.track = track
	d.author = strings.TrimSpace(author)
	if d.author == "" {
		d.author = "docx-agent"
	}
	d.revDate = time.Now().UTC().Format("2006-01-02T15:04:05Z")
}

func (d *Doc) nextAnnotID() int {
	if d.nextAnnot == 0 {
		maxID := 0
		scan := func(root *Node) {
			if root == nil {
				return
			}
			var walk func(*Node)
			walk = func(x *Node) {
				for _, c := range x.Children {
					if c.Kind != kindElem {
						continue
					}
					switch c.Local() {
					case "ins", "del", "pPrChange", "rPrChange", "sectPrChange", "tblPrChange", "trPrChange",
						"tcPrChange", "commentRangeStart", "commentRangeEnd", "commentReference", "comment",
						"bookmarkStart", "bookmarkEnd", "moveFrom", "moveTo":
						if n, err := strconv.Atoi(c.Attr("id")); err == nil && n > maxID {
							maxID = n
						}
					}
					walk(c)
				}
			}
			walk(root)
		}
		scan(d.doc)
		scan(d.comments)
		d.nextAnnot = maxID + 1
	}
	id := d.nextAnnot
	d.nextAnnot++
	return id
}

func (d *Doc) revNode(local string) *Node {
	n := newElem("w:" + local)
	n.SetAttr("w:id", strconv.Itoa(d.nextAnnotID()))
	n.SetAttr("w:author", d.author)
	n.SetAttr("w:date", d.revDate)
	return n
}

func (d *Doc) wrapInPlace(n *Node, kind string) {
	parent := n.Parent
	idx := parent.IndexOf(n)
	w := d.revNode(kind)
	parent.Children[idx] = w
	w.Parent = parent
	w.Append(n)
}

func (d *Doc) wrapDeleted(run *Node) {
	var conv func(*Node)
	conv = func(x *Node) {
		for _, c := range x.Children {
			if c.Kind != kindElem {
				continue
			}
			switch c.Local() {
			case "t":
				c.Name = prefixOf(c.Name) + "delText"
			case "instrText":
				c.Name = prefixOf(c.Name) + "delInstrText"
			}
			conv(c)
		}
	}
	conv(run)
	d.wrapInPlace(run, "del")
}

// markParaMark flags the paragraph mark as inserted or deleted.
func (d *Doc) markParaMark(p *Node, kind string) {
	ppr := p.Child("pPr")
	if ppr == nil {
		ppr = newElem("w:pPr")
		p.InsertAt(0, ppr)
	}
	rpr := ppr.Child("rPr")
	if rpr == nil {
		rpr = newElem("w:rPr")
		idx := len(ppr.Children)
		for i, c := range ppr.Children {
			if c.Kind == kindElem && (c.Local() == "sectPr" || c.Local() == "pPrChange") {
				idx = i
				break
			}
		}
		ppr.InsertAt(idx, rpr)
	}
	if rpr.Child(kind) != nil {
		return
	}
	idx := 0
	if kind == "del" {
		if ins := rpr.Child("ins"); ins != nil {
			idx = rpr.IndexOf(ins) + 1
		}
	}
	rpr.InsertAt(idx, d.revNode(kind))
}

func (d *Doc) markRow(tr *Node, kind string) {
	trpr := tr.Child("trPr")
	if trpr == nil {
		trpr = newElem("w:trPr")
		idx := 0
		if ex := tr.Child("tblPrEx"); ex != nil {
			idx = tr.IndexOf(ex) + 1
		}
		tr.InsertAt(idx, trpr)
	}
	if trpr.Child(kind) != nil {
		return
	}
	idx := len(trpr.Children)
	if ch := trpr.Child("trPrChange"); ch != nil {
		idx = trpr.IndexOf(ch)
	}
	trpr.InsertAt(idx, d.revNode(kind))
}

// ---------------------------------------------------------------------------
// text atoms: the visible characters of a paragraph mapped to XML nodes

type atom struct {
	run, child *Node
	start, end int
}

var runContainers = map[string]bool{"hyperlink": true, "ins": true, "smartTag": true, "fldSimple": true,
	"customXml": true, "bdo": true, "dir": true, "moveTo": true}

func collectAtoms(p *Node) ([]atom, string) {
	var atoms []atom
	var b strings.Builder
	var walk func(n *Node)
	walk = func(n *Node) {
		for _, c := range n.Children {
			if c.Kind != kindElem {
				continue
			}
			switch l := c.Local(); {
			case l == "r":
				for _, e := range c.Children {
					if e.Kind != kindElem {
						continue
					}
					s := ""
					switch e.Local() {
					case "t":
						s = e.InnerText()
					case "tab", "ptab":
						s = "\t"
					case "br", "cr":
						if e.Attr("type") == "page" {
							continue
						}
						s = "\n"
					case "noBreakHyphen":
						s = "-"
					default:
						continue
					}
					atoms = append(atoms, atom{c, e, b.Len(), b.Len() + len(s)})
					b.WriteString(s)
				}
			case runContainers[l]:
				walk(c)
			case l == "sdt":
				if sc := c.Child("sdtContent"); sc != nil {
					walk(sc)
				}
			}
		}
	}
	walk(p)
	return atoms, b.String()
}

func collectRuns(p *Node) []*Node {
	var runs []*Node
	var walk func(n *Node)
	walk = func(n *Node) {
		for _, c := range n.Children {
			if c.Kind != kindElem {
				continue
			}
			switch l := c.Local(); {
			case l == "r":
				runs = append(runs, c)
			case runContainers[l]:
				walk(c)
			case l == "sdt":
				if sc := c.Child("sdtContent"); sc != nil {
					walk(sc)
				}
			}
		}
	}
	walk(p)
	return runs
}

// splitRun splits run before child (k == 0) or inside the text of child (k > 0).
func splitRun(run, child *Node, k int) {
	r2 := &Node{Kind: kindElem, Name: run.Name, Attrs: append([]xml.Attr(nil), run.Attrs...)}
	if rpr := run.Child("rPr"); rpr != nil {
		r2.Append(rpr.Clone())
	}
	i := run.IndexOf(child)
	var moved []*Node
	if k > 0 {
		txt := child.InnerText()
		child.SetText(txt[:k])
		child.SetAttr("xml:space", "preserve")
		t2 := &Node{Kind: kindElem, Name: child.Name}
		t2.SetAttr("xml:space", "preserve")
		t2.SetText(txt[k:])
		moved = append([]*Node{t2}, run.Children[i+1:]...)
		run.Children = append([]*Node(nil), run.Children[:i+1]...)
	} else {
		moved = append([]*Node(nil), run.Children[i:]...)
		run.Children = append([]*Node(nil), run.Children[:i]...)
	}
	r2.Append(moved...)
	parent := run.Parent
	parent.InsertAt(parent.IndexOf(run)+1, r2)
}

func elemAfter(run, child *Node) *Node {
	found := false
	for _, c := range run.Children {
		if c == child {
			found = true
			continue
		}
		if found && c.Kind == kindElem {
			return c
		}
	}
	return nil
}

func contentBefore(run, child *Node) bool {
	for _, c := range run.Children {
		if c == child {
			return false
		}
		if c.Kind == kindElem && c.Local() != "rPr" {
			return true
		}
	}
	return false
}

// splitAt makes sure a run boundary exists at the given text offset.
func splitAt(p *Node, off int) {
	for guard := 0; guard < 10000; guard++ {
		atoms, _ := collectAtoms(p)
		done := true
		for _, a := range atoms {
			if a.start < off && off < a.end {
				splitRun(a.run, a.child, off-a.start)
				done = false
				break
			}
			if a.end == off && a.end > a.start {
				if nx := elemAfter(a.run, a.child); nx != nil {
					splitRun(a.run, nx, 0)
					done = false
					break
				}
			}
			if a.start == off && contentBefore(a.run, a.child) {
				splitRun(a.run, a.child, 0)
				done = false
				break
			}
		}
		if done {
			return
		}
	}
}

func cleanRPrXML(rpr *Node) string {
	c := rpr.Clone()
	var keep []*Node
	for _, ch := range c.Children {
		if ch.Kind == kindElem {
			switch ch.Local() {
			case "ins", "del", "rPrChange", "moveFrom", "moveTo":
				continue
			}
		}
		keep = append(keep, ch)
	}
	c.Children = keep
	return innerXML(c)
}

// applyTextChange replaces the text range [s,e) of paragraph p with newText (using
// the formatting of the replaced text) or with prebuilt nodes. In tracked mode the
// old runs are marked deleted and the new ones inserted.
func (d *Doc) applyTextChange(p *Node, s, e int, newText string, newNodes []*Node) {
	splitAt(p, s)
	if e > s {
		splitAt(p, e)
	}
	atoms, _ := collectAtoms(p)
	var in []*Node
	seen := map[*Node]bool{}
	var before, after *Node
	for _, a := range atoms {
		switch {
		case s < e && a.start >= s && a.end <= e:
			if !seen[a.run] {
				seen[a.run] = true
				in = append(in, a.run)
			}
		case a.end <= s && a.start < s:
			before = a.run
		case a.start >= e && after == nil:
			after = a.run
		}
	}
	src := before
	if len(in) > 0 {
		src = in[0]
	} else if src == nil {
		src = after
	}
	if newNodes == nil && newText != "" {
		rpr := ""
		if src != nil {
			if r := src.Child("rPr"); r != nil {
				rpr = cleanRPrXML(r)
			}
		}
		newNodes = mustFragment(textRuns(newText, rpr))
	}
	if len(newNodes) > 0 {
		var parent *Node
		idx := 0
		switch {
		case len(in) > 0:
			parent = in[len(in)-1].Parent
			idx = parent.IndexOf(in[len(in)-1]) + 1
		case before != nil:
			parent = before.Parent
			idx = parent.IndexOf(before) + 1
		case after != nil:
			parent = after.Parent
			idx = parent.IndexOf(after)
		default:
			parent = p
			idx = len(p.Children)
		}
		parent.InsertAt(idx, newNodes...)
		if d.track {
			for _, n := range newNodes {
				if n.Local() == "r" {
					d.wrapInPlace(n, "ins")
				} else {
					for _, r := range collectRuns(n) {
						d.wrapInPlace(r, "ins")
					}
				}
			}
		}
	}
	for _, r := range in {
		if d.track {
			d.wrapDeleted(r)
		} else {
			r.Parent.Remove(r)
		}
	}
}

// ---------------------------------------------------------------------------
// word-level diff

type hunk struct {
	s, e int
	text string
}

func runeClass(r rune) int {
	if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' {
		return 0
	}
	if r == ' ' || r == ' ' {
		return 1
	}
	return 2
}

func tokenize(s string) []string {
	var toks []string
	rs := []rune(s)
	for i := 0; i < len(rs); {
		j := i + 1
		if cls := runeClass(rs[i]); cls != 2 {
			for j < len(rs) && runeClass(rs[j]) == cls {
				j++
			}
		}
		toks = append(toks, string(rs[i:j]))
		i = j
	}
	return toks
}

func diffHunks(a, b string) []hunk {
	if a == b {
		return nil
	}
	ta, tb := tokenize(a), tokenize(b)
	offA := make([]int, len(ta)+1)
	for i, t := range ta {
		offA[i+1] = offA[i] + len(t)
	}
	p := 0
	for p < len(ta) && p < len(tb) && ta[p] == tb[p] {
		p++
	}
	q := 0
	for q < len(ta)-p && q < len(tb)-p && ta[len(ta)-1-q] == tb[len(tb)-1-q] {
		q++
	}
	A, B := ta[p:len(ta)-q], tb[p:len(tb)-q]
	n, m := len(A), len(B)
	if n == 0 || m == 0 || n*m > 4000000 {
		return []hunk{{offA[p], offA[len(ta)-q], strings.Join(B, "")}}
	}
	L := make([][]int32, n+1)
	for i := range L {
		L[i] = make([]int32, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if A[i] == B[j] {
				L[i][j] = L[i+1][j+1] + 1
			} else if L[i+1][j] >= L[i][j+1] {
				L[i][j] = L[i+1][j]
			} else {
				L[i][j] = L[i][j+1]
			}
		}
	}
	var hunks []hunk
	i, j := 0, 0
	for i < n || j < m {
		if i < n && j < m && A[i] == B[j] {
			i++
			j++
			continue
		}
		i0, j0 := i, j
		for (i < n || j < m) && !(i < n && j < m && A[i] == B[j]) {
			if j >= m || (i < n && L[i+1][j] >= L[i][j+1]) {
				i++
			} else {
				j++
			}
		}
		hunks = append(hunks, hunk{offA[p+i0], offA[p+i], strings.Join(B[j0:j], "")})
	}
	// merge changes separated only by a space, for readable revisions
	var merged []hunk
	for _, h := range hunks {
		if k := len(merged); k > 0 {
			gap := a[merged[k-1].e:h.s]
			if strings.TrimSpace(gap) == "" && len(gap) <= 2 {
				merged[k-1] = hunk{merged[k-1].s, h.e, merged[k-1].text + gap + h.text}
				continue
			}
		}
		merged = append(merged, h)
	}
	return merged
}

// setParagraphContent rewrites a paragraph, changing only what differs.
func (d *Doc) setParagraphContent(p *Node, text *string, runs []Run) error {
	_, old := collectAtoms(p)
	if len(runs) > 0 {
		x, err := d.runsXML("", runs, Run{}, d.contentWidth())
		if err != nil {
			return err
		}
		nodes, err := parseFragment(x)
		if err != nil {
			return err
		}
		d.applyTextChange(p, 0, len(old), "", nodes)
		return nil
	}
	if text == nil {
		return fmt.Errorf("\"text\" or \"runs\" is required")
	}
	hunks := diffHunks(old, *text)
	for k := len(hunks) - 1; k >= 0; k-- {
		d.applyTextChange(p, hunks[k].s, hunks[k].e, hunks[k].text, nil)
	}
	return nil
}

func (d *Doc) deleteParagraph(p *Node) {
	if !d.track {
		p.Parent.Remove(p)
		return
	}
	for _, r := range collectRuns(p) {
		d.wrapDeleted(r)
	}
	d.markParaMark(p, "del")
}

func (d *Doc) deleteNode(n *Node) {
	switch n.Local() {
	case "p":
		d.deleteParagraph(n)
	default:
		if !d.track {
			n.Parent.Remove(n)
			return
		}
		for _, p := range n.FindAll("p") {
			d.deleteParagraph(p)
		}
		trs := n.FindAll("tr")
		if n.Local() == "tr" {
			trs = append(trs, n)
		}
		for _, tr := range trs {
			d.markRow(tr, "del")
		}
	}
}

func (d *Doc) markInsertedTree(n *Node) {
	if !d.track {
		return
	}
	ps := n.FindAll("p")
	if n.Local() == "p" {
		ps = append([]*Node{n}, ps...)
	}
	for _, p := range ps {
		for _, r := range collectRuns(p) {
			d.wrapInPlace(r, "ins")
		}
		d.markParaMark(p, "ins")
	}
	trs := n.FindAll("tr")
	if n.Local() == "tr" {
		trs = append(trs, n)
	}
	for _, tr := range trs {
		d.markRow(tr, "ins")
	}
}

func (d *Doc) setParaStyle(p *Node, id string) {
	ppr := p.Child("pPr")
	if ppr == nil {
		ppr = newElem("w:pPr")
		p.InsertAt(0, ppr)
	}
	if d.track && ppr.Child("pPrChange") == nil {
		old := newElem("w:pPr")
		for _, c := range ppr.Elems() {
			switch c.Local() {
			case "rPr", "sectPr", "pPrChange":
				continue
			}
			old.Append(c.Clone())
		}
		ch := d.revNode("pPrChange")
		ch.Append(old)
		ppr.Append(ch)
	}
	ps := ppr.Child("pStyle")
	switch {
	case id == "" && ps != nil:
		ppr.Remove(ps)
	case id != "" && ps == nil:
		n := newElem("w:pStyle")
		n.SetAttr("w:val", id)
		ppr.InsertAt(0, n)
	case id != "":
		ps.SetAttr("w:val", id)
	}
}

// ---------------------------------------------------------------------------
// tables

// tableRows returns the rows of a table, skipping rows deleted with tracked changes
// (same numbering as the read output).
func tableRows(tbl *Node) []*Node {
	var out []*Node
	for _, tr := range tbl.ChildrenNamed("tr") {
		if tr.Child("trPr").Child("del") == nil {
			out = append(out, tr)
		}
	}
	return out
}

func rowCells(tr *Node) []*Node {
	var out []*Node
	for _, c := range tr.Elems() {
		switch c.Local() {
		case "tc":
			out = append(out, c)
		case "sdt":
			out = append(out, c.Child("sdtContent").ChildrenNamed("tc")...)
		}
	}
	return out
}

func newParaLike(ref *Node) *Node {
	p := newElem("w:p")
	if ppr := ref.Child("pPr"); ppr != nil {
		c := ppr.Clone()
		var keep []*Node
		for _, ch := range c.Children {
			if ch.Kind == kindElem && (ch.Local() == "pPrChange" || ch.Local() == "rPr" || ch.Local() == "sectPr") {
				continue
			}
			keep = append(keep, ch)
		}
		c.Children = keep
		p.Append(c)
	}
	return p
}

func firstRPr(p *Node) string {
	for _, r := range collectRuns(p) {
		if rpr := r.Child("rPr"); rpr != nil {
			return cleanRPrXML(rpr)
		}
	}
	return ""
}

func (d *Doc) setCellContent(tc *Node, text *string, runs []Run) error {
	ps := tc.ChildrenNamed("p")
	if len(ps) == 0 {
		p := newElem("w:p")
		tc.Append(p)
		ps = []*Node{p}
	}
	if len(runs) > 0 || len(ps) == 1 {
		return d.setParagraphContent(ps[0], text, runs)
	}
	if text == nil {
		return fmt.Errorf("\"text\" or \"runs\" is required")
	}
	lines := strings.Split(*text, "\n")
	for i, p := range ps {
		if i < len(lines) {
			if err := d.setParagraphContent(p, &lines[i], nil); err != nil {
				return err
			}
		} else {
			d.deleteParagraph(p)
		}
	}
	last := ps[len(ps)-1]
	rpr := firstRPr(last)
	for i := len(ps); i < len(lines); i++ {
		np := newParaLike(last)
		np.Append(mustFragment(textRuns(lines[i], rpr))...)
		tc.InsertAt(tc.IndexOf(last)+1, np)
		d.markInsertedTree(np)
		last = np
	}
	return nil
}

func (d *Doc) newRowLike(ref *Node, cells []Cell) (*Node, error) {
	tr := ref.Clone()
	if trpr := tr.Child("trPr"); trpr != nil {
		for _, k := range []string{"ins", "del", "trPrChange"} {
			if c := trpr.Child(k); c != nil {
				trpr.Remove(c)
			}
		}
	}
	for i, tc := range rowCells(tr) {
		if tcpr := tc.Child("tcPr"); tcpr != nil {
			if vm := tcpr.Child("vMerge"); vm != nil {
				tcpr.Remove(vm)
			}
		}
		ps := tc.ChildrenNamed("p")
		var refP *Node
		if len(ps) > 0 {
			refP = ps[0]
		}
		rpr := ""
		if refP != nil {
			rpr = firstRPr(refP)
		}
		var keep []*Node
		for _, c := range tc.Children {
			if c.Kind == kindElem && c.Local() == "tcPr" {
				keep = append(keep, c)
			}
		}
		tc.Children = nil
		tc.Append(keep...)
		p := newElem("w:p")
		if refP != nil {
			p = newParaLike(refP)
		}
		tc.Append(p)
		if i < len(cells) {
			c := cells[i]
			x := ""
			if len(c.Runs) > 0 {
				var err error
				if x, err = d.runsXML("", c.Runs, Run{}, d.contentWidth()); err != nil {
					return nil, err
				}
			} else if c.Text != "" {
				x = textRuns(c.Text, rpr)
			}
			if x != "" {
				nodes, err := parseFragment(x)
				if err != nil {
					return nil, err
				}
				p.Append(nodes...)
			}
		}
	}
	return tr, nil
}

// ---------------------------------------------------------------------------
// comments

func (d *Doc) ensureComments() {
	if d.comments != nil {
		return
	}
	d.commentsP = path.Dir(d.docPath) + "/comments.xml"
	d.comments, _ = parseXML([]byte(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
		`<w:comments xmlns:w="` + nsW + `"></w:comments>`))
	d.addRel(relComments, d.relTargetFromDoc(d.commentsP), false)
	d.setOverrideCT(d.commentsP, ctComments)
}

func initials(name string) string {
	var b strings.Builder
	for _, f := range strings.Fields(name) {
		r := []rune(f)
		b.WriteRune(unicode.ToUpper(r[0]))
	}
	return b.String()
}

func (d *Doc) addComment(paras []*Node, anchor, text string) error {
	if len(paras) == 0 {
		return fmt.Errorf("nothing to comment")
	}
	if strings.TrimSpace(text) == "" {
		return fmt.Errorf("comment \"text\" is required")
	}
	d.ensureComments()
	ids := strconv.Itoa(d.nextAnnotID())
	start := newElem("w:commentRangeStart")
	start.SetAttr("w:id", ids)
	end := newElem("w:commentRangeEnd")
	end.SetAttr("w:id", ids)
	ref := mustFragment(`<w:r><w:commentReference w:id="` + ids + `"/></w:r>`)[0]
	if anchor != "" {
		found := false
		for _, p := range paras {
			_, txt := collectAtoms(p)
			i := strings.Index(txt, anchor)
			if i < 0 {
				continue
			}
			s, e := i, i+len(anchor)
			splitAt(p, s)
			splitAt(p, e)
			atoms, _ := collectAtoms(p)
			var first, last *Node
			for _, a := range atoms {
				if a.start >= s && a.end <= e && a.end > a.start {
					if first == nil {
						first = a.run
					}
					last = a.run
				}
			}
			first.Parent.InsertAt(first.Parent.IndexOf(first), start)
			last.Parent.InsertAt(last.Parent.IndexOf(last)+1, end, ref)
			found = true
			break
		}
		if !found {
			return fmt.Errorf("anchor text %q not found in the target block", anchor)
		}
	} else {
		p1, p2 := paras[0], paras[len(paras)-1]
		idx := 0
		if ppr := p1.Child("pPr"); ppr != nil {
			idx = p1.IndexOf(ppr) + 1
		}
		p1.InsertAt(idx, start)
		p2.Append(end, ref)
	}
	var cb strings.Builder
	fmt.Fprintf(&cb, `<w:comment w:id="%s" w:author="%s" w:date="%s" w:initials="%s">`, ids, esc(d.author), d.revDate, esc(initials(d.author)))
	for i, line := range strings.Split(text, "\n") {
		cb.WriteString("<w:p>")
		if i == 0 {
			cb.WriteString(`<w:r><w:annotationRef/></w:r>`)
		}
		if line != "" {
			cb.WriteString(textRuns(line, ""))
		}
		cb.WriteString("</w:p>")
	}
	cb.WriteString("</w:comment>")
	d.comments.Root().Append(mustFragment(cb.String())...)
	return nil
}

// ---------------------------------------------------------------------------
// tracked find/replace

func (d *Doc) replaceTracked(root *Node, find, repl string) int {
	count := 0
	for _, p := range root.FindAll("p") {
		_, txt := collectAtoms(p)
		var occ []int
		for i := 0; ; {
			j := strings.Index(txt[i:], find)
			if j < 0 {
				break
			}
			occ = append(occ, i+j)
			i += j + len(find)
		}
		for k := len(occ) - 1; k >= 0; k-- {
			d.applyTextChange(p, occ[k], occ[k]+len(find), repl, nil)
		}
		count += len(occ)
	}
	return count
}

// ---------------------------------------------------------------------------
// edit batch

func (d *Doc) topBlocks() []Block {
	r := &reader{d: d}
	r.loadNumbering()
	blocks := r.blocks(d.body())
	for i := range blocks {
		id := i
		blocks[i].ID = &id
	}
	return blocks
}

func findBlock(blocks []Block, e Edit) (*Block, error) {
	if e.Block != nil {
		if *e.Block < 0 || *e.Block >= len(blocks) {
			return nil, fmt.Errorf("block %d does not exist (document has %d blocks, see ids in 'read')", *e.Block, len(blocks))
		}
		return &blocks[*e.Block], nil
	}
	if e.Match != "" {
		for i := range blocks {
			if strings.Contains(blockPlainText(blocks[i]), e.Match) {
				return &blocks[i], nil
			}
		}
		return nil, fmt.Errorf("no block contains %q", e.Match)
	}
	return nil, fmt.Errorf("\"block\" (id from 'read') or \"match\" (text) is required")
}

// paragraphsOf returns the paragraphs targeted by an edit in a block.
func paragraphsOf(b *Block, e Edit, single bool) ([]*Node, error) {
	if len(b.nodes) == 0 {
		return nil, fmt.Errorf("block %s cannot be edited", b.Type)
	}
	switch b.Type {
	case "list":
		if e.Item != nil {
			if *e.Item < 0 || *e.Item >= len(b.nodes) {
				return nil, fmt.Errorf("item %d does not exist (list has %d items)", *e.Item, len(b.nodes))
			}
			return []*Node{b.nodes[*e.Item]}, nil
		}
		if e.Match != "" {
			for i, it := range b.Items {
				if strings.Contains(it.Text, e.Match) {
					return []*Node{b.nodes[i]}, nil
				}
			}
		}
		if single {
			return nil, fmt.Errorf("\"item\" (0-based index) is required for a list")
		}
		return b.nodes, nil
	case "table":
		if single {
			return nil, fmt.Errorf("use set_cell to change the text of a table")
		}
		return b.nodes[0].FindAll("p"), nil
	case "image":
		if single {
			return nil, fmt.Errorf("an image has no text to change")
		}
	}
	return b.nodes[:1], nil
}

func (d *Doc) tableCell(b *Block, e Edit) (*Node, error) {
	tr, err := d.tableRow(b, e.Row)
	if err != nil {
		return nil, err
	}
	if e.Col == nil {
		return nil, fmt.Errorf("\"col\" (0-based) is required")
	}
	cells := rowCells(tr)
	if *e.Col < 0 || *e.Col >= len(cells) {
		return nil, fmt.Errorf("col %d does not exist (row has %d cells)", *e.Col, len(cells))
	}
	return cells[*e.Col], nil
}

func (d *Doc) tableRow(b *Block, row *int) (*Node, error) {
	if b.Type != "table" {
		return nil, fmt.Errorf("block %d is a %s, not a table", *b.ID, b.Type)
	}
	rows := tableRows(b.nodes[0])
	if row == nil {
		return nil, fmt.Errorf("\"row\" (0-based) is required")
	}
	if *row < 0 || *row >= len(rows) {
		return nil, fmt.Errorf("row %d does not exist (table has %d rows)", *row, len(rows))
	}
	return rows[*row], nil
}

func (d *Doc) applyEdits(spec *EditSpec) (int, error) {
	for _, s := range spec.Styles {
		if err := d.addCustomStyle(s); err != nil {
			return 0, err
		}
	}
	blocks := d.topBlocks()
	// Targets are resolved before any change, so block ids always refer to the
	// document as it was read.
	targets := make([]*Block, len(spec.Edits))
	for i, e := range spec.Edits {
		op := strings.ToLower(e.Op)
		if op == "replace" {
			continue
		}
		b, err := findBlock(blocks, e)
		if err != nil {
			return 0, fmt.Errorf("edit %d (%s): %v", i, e.Op, err)
		}
		targets[i] = b
	}
	for i, e := range spec.Edits {
		if err := d.applyEdit(e, targets[i]); err != nil {
			return 0, fmt.Errorf("edit %d (%s): %v", i, e.Op, err)
		}
	}
	return len(spec.Edits), nil
}

func (d *Doc) applyEdit(e Edit, b *Block) error {
	switch strings.ToLower(e.Op) {
	case "set_text":
		ps, err := paragraphsOf(b, e, true)
		if err != nil {
			return err
		}
		return d.setParagraphContent(ps[0], e.Text, e.Runs)
	case "set_style":
		ps, err := paragraphsOf(b, e, false)
		if err != nil {
			return err
		}
		if b.Type == "table" {
			return fmt.Errorf("set_style applies to paragraphs, headings and lists")
		}
		id := d.resolveStyle(e.Style, "paragraph")
		if id == "" && e.Style != "" {
			return fmt.Errorf("style %q not found", e.Style)
		}
		for _, p := range ps {
			d.setParaStyle(p, id)
		}
	case "delete":
		if len(b.nodes) == 0 {
			return fmt.Errorf("block %s cannot be deleted", b.Type)
		}
		if b.Type == "list" && (e.Item != nil || e.Match != "") {
			ps, err := paragraphsOf(b, e, true)
			if err != nil {
				return err
			}
			d.deleteParagraph(ps[0])
			return nil
		}
		for _, n := range b.nodes {
			d.deleteNode(n)
		}
	case "insert":
		if len(b.nodes) == 0 {
			return fmt.Errorf("cannot insert relative to a %s block", b.Type)
		}
		if len(e.Blocks) == 0 {
			return fmt.Errorf("\"blocks\" is required")
		}
		anchors := b.nodes
		if b.Type == "list" && e.Item != nil {
			ps, err := paragraphsOf(b, e, true)
			if err != nil {
				return err
			}
			anchors = ps
		}
		x, err := d.blocksXML(e.Blocks, d.contentWidth())
		if err != nil {
			return err
		}
		nodes, err := parseFragment(x)
		if err != nil {
			return err
		}
		var parent *Node
		idx := 0
		switch strings.ToLower(e.Position) {
		case "before":
			parent = anchors[0].Parent
			idx = parent.IndexOf(anchors[0])
		case "", "after":
			last := anchors[len(anchors)-1]
			parent = last.Parent
			idx = parent.IndexOf(last) + 1
		default:
			return fmt.Errorf("position must be \"before\" or \"after\"")
		}
		parent.InsertAt(idx, nodes...)
		for _, n := range nodes {
			d.markInsertedTree(n)
		}
	case "set_cell":
		tc, err := d.tableCell(b, e)
		if err != nil {
			return err
		}
		return d.setCellContent(tc, e.Text, e.Runs)
	case "insert_row":
		if b.Type != "table" {
			return fmt.Errorf("block %d is a %s, not a table", *b.ID, b.Type)
		}
		rows := tableRows(b.nodes[0])
		r := len(rows) - 1
		if e.Row != nil {
			r = *e.Row
		}
		ref, err := d.tableRow(b, &r)
		if err != nil {
			return err
		}
		tr, err := d.newRowLike(ref, e.Cells)
		if err != nil {
			return err
		}
		if trpr := tr.Child("trPr"); trpr != nil {
			if h := trpr.Child("tblHeader"); h != nil {
				trpr.Remove(h)
			}
		}
		idx := ref.Parent.IndexOf(ref) + 1
		if strings.EqualFold(e.Position, "before") {
			idx--
		}
		ref.Parent.InsertAt(idx, tr)
		d.markInsertedTree(tr)
	case "delete_row":
		tr, err := d.tableRow(b, e.Row)
		if err != nil {
			return err
		}
		d.deleteNode(tr)
	case "comment":
		ps, err := paragraphsOf(b, Edit{Item: e.Item}, false)
		if err != nil {
			return err
		}
		if e.Text == nil {
			return fmt.Errorf("\"text\" (the comment) is required")
		}
		return d.addComment(ps, e.Anchor, *e.Text)
	case "replace":
		if e.Find == "" || e.Replace == nil {
			return fmt.Errorf("\"find\" and \"replace\" are required")
		}
		n, err := d.replaceText(e.Find, *e.Replace)
		if err != nil {
			return err
		}
		if n == 0 {
			d.warn("text %q not found", e.Find)
		}
	default:
		return fmt.Errorf("unknown op %q (set_text, set_style, delete, insert, set_cell, insert_row, delete_row, comment, replace)", e.Op)
	}
	return nil
}
