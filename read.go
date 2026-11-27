package main

import (
	"fmt"
	"io/ioutil"
	"math"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

type reader struct {
	d         *Doc
	imagesDir string
	extracted map[string]string
	numFmt    map[string]map[int]string // numId -> ilvl -> numFmt
	numAbs    map[string]string         // numId -> abstractNumId
	styleNum  map[string]string         // paragraph style id -> numId
}

var headingRe = regexp.MustCompile(`(?i)^heading\s*([1-9])$`)

func readDoc(d *Doc, imagesDir string) *ReadResult {
	r := &reader{d: d, imagesDir: imagesDir, extracted: map[string]string{}}
	r.loadNumbering()
	res := &ReadResult{Properties: d.readProperties()}
	res.Blocks = r.blocks(d.body())
	for i := range res.Blocks {
		id := i
		res.Blocks[i].ID = &id
	}
	if d.comments != nil {
		for _, c := range d.comments.Root().ChildrenNamed("comment") {
			var lines []string
			for _, p := range c.ChildrenNamed("p") {
				lines = append(lines, r.paragraphText(p))
			}
			res.Comments = append(res.Comments, Comment{ID: c.Attr("id"), Author: c.Attr("author"),
				Date: c.Attr("date"), Text: strings.Join(lines, "\n")})
		}
	}
	for _, n := range d.doc.FindAll("ins") {
		if n.Parent.Local() != "rPr" {
			res.TrackedChanges++
		}
	}
	for _, n := range d.doc.FindAll("del") {
		if n.Parent.Local() != "rPr" {
			res.TrackedChanges++
		}
	}
	for _, rel := range d.rels.Root().ChildrenNamed("Relationship") {
		t := rel.Attr("Type")
		if strings.HasSuffix(t, "/header") || strings.HasSuffix(t, "/footer") {
			part := resolveTarget(d.docPath, rel.Attr("Target"))
			n, err := parseXML(d.pkg.get(part))
			if err != nil || n.Root() == nil {
				continue
			}
			var lines []string
			for _, p := range n.Root().FindAll("p") {
				if s := strings.TrimSpace(r.paragraphText(p)); s != "" {
					lines = append(lines, s)
				}
			}
			if txt := strings.Join(lines, "\n"); txt != "" {
				if strings.HasSuffix(t, "/header") {
					res.Headers = append(res.Headers, txt)
				} else {
					res.Footers = append(res.Footers, txt)
				}
			}
		}
	}
	res.Warnings = d.warnings
	return res
}

func (r *reader) loadNumbering() {
	r.numFmt = map[string]map[int]string{}
	r.styleNum = map[string]string{}
	r.numAbs = map[string]string{}
	for _, s := range r.d.styleNodes() {
		if np := s.Child("pPr").Child("numPr"); np != nil {
			if id := np.Child("numId").Val(); id != "" {
				r.styleNum[s.Attr("styleId")] = id
			}
		}
	}
	if r.d.numbering == nil {
		return
	}
	root := r.d.numbering.Root()
	abs := map[string]map[int]string{}
	for _, a := range root.ChildrenNamed("abstractNum") {
		m := map[int]string{}
		for _, l := range a.ChildrenNamed("lvl") {
			lvl, _ := strconv.Atoi(l.Attr("ilvl"))
			m[lvl] = l.Child("numFmt").Val()
		}
		abs[a.Attr("abstractNumId")] = m
	}
	for _, n := range root.ChildrenNamed("num") {
		r.numFmt[n.Attr("numId")] = abs[n.Child("abstractNumId").Val()]
		r.numAbs[n.Attr("numId")] = n.Child("abstractNumId").Val()
	}
}

// blocks reads block-level content of a container (body, cell, sdtContent).
func (r *reader) blocks(container *Node) []Block {
	var out []Block
	for _, c := range container.Elems() {
		switch c.Local() {
		case "p":
			out = r.appendParagraph(out, c)
		case "tbl":
			out = append(out, r.table(c))
		case "sdt":
			if sc := c.Child("sdtContent"); sc != nil {
				out = append(out, r.blocks(sc)...)
			}
		case "customXml", "ins", "smartTag":
			out = append(out, r.blocks(c)...)
		}
	}
	return out
}

type listInfo struct {
	numID   string
	level   int
	ordered bool
}

func (r *reader) paraList(p *Node, styleID string) *listInfo {
	numID, lvl := "", 0
	if np := p.Child("pPr").Child("numPr"); np != nil {
		numID = np.Child("numId").Val()
		lvl, _ = strconv.Atoi(np.Child("ilvl").Val())
	} else if id, ok := r.styleNum[styleID]; ok {
		numID = id
	}
	if numID == "" || numID == "0" {
		return nil
	}
	f := r.numFmt[numID][lvl]
	key := numID
	if a, ok := r.numAbs[numID]; ok {
		key = "abs" + a
	}
	return &listInfo{numID: key, level: lvl, ordered: f != "" && f != "bullet" && f != "none"}
}

func (r *reader) appendParagraph(out []Block, p *Node) []Block {
	ppr := p.Child("pPr")
	styleID := ppr.Child("pStyle").Val()
	runs, images, pageBreak := r.runs(p)
	text := runsText(runs)
	align := ""
	switch ppr.Child("jc").Val() {
	case "center":
		align = "center"
	case "right", "end":
		align = "right"
	case "both", "distribute":
		align = "justify"
	}
	formatted := false
	for _, x := range runs {
		if x.hasFormat() {
			formatted = true
		}
	}
	// paragraph removed with tracked changes: hide it (document shown as if accepted)
	if ppr.Child("rPr").Child("del") != nil && text == "" && len(images) == 0 {
		return out
	}
	// paragraph made only of images -> image blocks
	if strings.TrimSpace(text) == "" && len(images) > 0 && len(images) == countImages(runs) {
		for _, im := range images {
			im.Align = align
			im.nodes = []*Node{p}
			out = append(out, im)
		}
		if pageBreak {
			out = append(out, Block{Type: "pagebreak"})
		}
		return out
	}
	if li := r.paraList(p, styleID); li != nil {
		item := ListItem{Text: text, Level: li.level}
		if formatted {
			item.Runs = runs
		}
		if n := len(out); n > 0 && out[n-1].Type == "list" && out[n-1].Ordered == li.ordered && out[n-1].Media == li.numID {
			out[n-1].Items = append(out[n-1].Items, item)
			out[n-1].nodes = append(out[n-1].nodes, p)
		} else {
			out = append(out, Block{Type: "list", Ordered: li.ordered, Items: []ListItem{item}, Media: li.numID, nodes: []*Node{p}})
		}
		if pageBreak {
			out = append(out, Block{Type: "pagebreak"})
		}
		return out
	}
	b := Block{Type: "paragraph", Text: text, Style: styleID, Align: align, nodes: []*Node{p}}
	if styleID != "" {
		b.StyleName = r.d.styleName(styleID)
		if m := headingRe.FindStringSubmatch(b.StyleName); m != nil {
			b.Type = "heading"
			b.Level, _ = strconv.Atoi(m[1])
		} else if lvl := ppr.Child("outlineLvl"); lvl != nil {
			if n, err := strconv.Atoi(lvl.Val()); err == nil && n < 9 {
				b.Type, b.Level = "heading", n+1
			}
		}
	}
	if formatted {
		b.Runs = runs
	}
	if text != "" || len(runs) > 0 || !pageBreak {
		out = append(out, b)
	}
	if pageBreak {
		out = append(out, Block{Type: "pagebreak"})
	}
	return out
}

func countImages(runs []Run) int {
	n := 0
	for _, r := range runs {
		if r.Image != nil {
			n++
		}
	}
	return n
}

func runsText(runs []Run) string {
	var b strings.Builder
	for _, r := range runs {
		b.WriteString(r.Text)
	}
	return b.String()
}

func onOff(n *Node) bool {
	if n == nil {
		return false
	}
	v := n.Val()
	return v == "" || isTrue(v)
}

func (r *reader) runProps(rpr *Node) Run {
	var x Run
	if rpr == nil {
		return x
	}
	x.Bold = onOff(rpr.Child("b"))
	x.Italic = onOff(rpr.Child("i"))
	x.Strike = onOff(rpr.Child("strike")) || onOff(rpr.Child("dstrike"))
	if u := rpr.Child("u"); u != nil && u.Val() != "none" && u.Val() != "0" {
		x.Underline = true
	}
	if c := rpr.Child("color").Val(); c != "" && !strings.EqualFold(c, "auto") {
		x.Color = c
	}
	if s := rpr.Child("sz").Val(); s != "" {
		if n, err := strconv.ParseFloat(s, 64); err == nil {
			x.Size = n / 2
		}
	}
	if f := rpr.Child("rFonts"); f != nil {
		x.Font = firstNonEmpty(f.Attr("ascii"), f.Attr("hAnsi"))
	}
	if h := rpr.Child("highlight").Val(); h != "" && h != "none" {
		x.Highlight = h
	}
	switch rpr.Child("vertAlign").Val() {
	case "superscript":
		x.Superscript = true
	case "subscript":
		x.Subscript = true
	}
	if s := rpr.Child("rStyle").Val(); s != "" {
		x.Style = s
	}
	return x
}

// runs extracts the formatted runs of a paragraph.
func (r *reader) runs(p *Node) (runs []Run, images []Block, pageBreak bool) {
	add := func(x Run) {
		if n := len(runs); n > 0 && x.Image == nil && runs[n-1].sameFormat(x) {
			runs[n-1].Text += x.Text
			return
		}
		runs = append(runs, x)
	}
	var walk func(n *Node, link string)
	walk = func(n *Node, link string) {
		for _, c := range n.Elems() {
			switch c.Local() {
			case "r":
				props := r.runProps(c.Child("rPr"))
				if link != "" {
					props.Link = link
					if r.d.styleName(props.Style) == "Hyperlink" || props.Style == "Hyperlink" {
						props.Style = ""
					}
					props.Underline, props.Color = false, ""
				}
				var txt strings.Builder
				flush := func() {
					if txt.Len() > 0 {
						x := props
						x.Text = txt.String()
						add(x)
						txt.Reset()
					}
				}
				for _, e := range c.Elems() {
					switch e.Local() {
					case "t":
						txt.WriteString(e.InnerText())
					case "tab", "ptab":
						txt.WriteString("\t")
					case "br", "cr":
						if e.Attr("type") == "page" {
							pageBreak = true
						} else {
							txt.WriteString("\n")
						}
					case "noBreakHyphen":
						txt.WriteString("-")
					case "drawing", "pict", "object":
						flush()
						if im := r.image(e); im != nil {
							images = append(images, *im)
							add(Run{Image: im})
						}
					case "AlternateContent":
						flush()
						if ch := e.Child("Choice"); ch != nil {
							if im := r.image(ch); im != nil {
								images = append(images, *im)
								add(Run{Image: im})
							}
						}
					}
				}
				flush()
			case "hyperlink":
				l := ""
				if id := c.Attr("id"); id != "" {
					l, _ = r.d.relTarget(id)
				} else if a := c.Attr("anchor"); a != "" {
					l = "#" + a
				}
				walk(c, l)
			case "ins", "smartTag", "fldSimple", "customXml", "bdo", "dir":
				walk(c, link)
			case "sdt":
				if sc := c.Child("sdtContent"); sc != nil {
					walk(sc, link)
				}
			}
		}
	}
	walk(p, "")
	return
}

func (r *reader) paragraphText(p *Node) string {
	runs, _, _ := r.runs(p)
	return runsText(runs)
}

func round2(f float64) float64 { return math.Round(f*100) / 100 }

func (r *reader) image(n *Node) *Block {
	id := ""
	if blip := n.Find("blip"); blip != nil {
		id = blip.Attr("embed")
	} else if im := n.Find("imagedata"); im != nil {
		id = im.Attr("id")
	}
	if id == "" {
		return nil
	}
	target, external := r.d.relTarget(id)
	if target == "" {
		return nil
	}
	b := &Block{Type: "image"}
	if external {
		b.Path = target
	} else {
		b.Media = target
	}
	if ext := n.Find("extent"); ext != nil {
		cx, _ := strconv.ParseFloat(ext.Attr("cx"), 64)
		cy, _ := strconv.ParseFloat(ext.Attr("cy"), 64)
		b.Width, b.Height = round2(cx/360000), round2(cy/360000)
	}
	if dp := n.Find("docPr"); dp != nil {
		b.Alt = firstNonEmpty(dp.Attr("descr"), dp.Attr("title"))
	}
	if r.imagesDir != "" && !external {
		if p, ok := r.extracted[target]; ok {
			b.Path = p
		} else if data := r.d.pkg.get(target); data != nil {
			if err := os.MkdirAll(r.imagesDir, 0o755); err == nil {
				out := filepath.Join(r.imagesDir, path.Base(target))
				for i := 2; fileExists(out); i++ {
					ext := path.Ext(target)
					out = filepath.Join(r.imagesDir, fmt.Sprintf("%s_%d%s", strings.TrimSuffix(path.Base(target), ext), i, ext))
				}
				if err := ioutil.WriteFile(out, data, 0o644); err == nil {
					if abs, err := filepath.Abs(out); err == nil {
						out = abs
					}
					r.extracted[target] = out
					b.Path = out
				}
			}
		}
	}
	return b
}

func fileExists(p string) bool { _, err := os.Stat(p); return err == nil }

func (r *reader) table(t *Node) Block {
	b := Block{Type: "table", nodes: []*Node{t}}
	if s := t.Child("tblPr").Child("tblStyle").Val(); s != "" {
		b.Style = s
		b.StyleName = r.d.styleName(s)
	}
	for _, gc := range t.Child("tblGrid").ChildrenNamed("gridCol") {
		w, _ := strconv.ParseFloat(gc.Attr("w"), 64)
		b.Widths = append(b.Widths, round2(w/566.929))
	}
	rows := t.ChildrenNamed("tr")
	var live []*Node
	for _, tr := range rows {
		if tr.Child("trPr").Child("del") == nil {
			live = append(live, tr)
		}
	}
	rows = live
	for i, tr := range rows {
		if i == 0 && tr.Child("trPr").Child("tblHeader") != nil {
			b.Header = true
		}
		var row []Cell
		for _, tc := range tr.Elems() {
			cells := []*Node{tc}
			if tc.Local() == "sdt" {
				cells = tc.Child("sdtContent").ChildrenNamed("tc")
			} else if tc.Local() != "tc" {
				continue
			}
			for _, c := range cells {
				row = append(row, r.cell(c))
			}
		}
		b.Rows = append(b.Rows, row)
	}
	return b
}

func (r *reader) cell(tc *Node) Cell {
	var c Cell
	tcpr := tc.Child("tcPr")
	if s, err := strconv.Atoi(tcpr.Child("gridSpan").Val()); err == nil && s > 1 {
		c.Colspan = s
	}
	if vm := tcpr.Child("vMerge"); vm != nil {
		if vm.Val() == "restart" {
			c.Vmerge = "restart"
		} else {
			c.Vmerge = "continue"
		}
	}
	if shd := tcpr.Child("shd").Attr("fill"); shd != "" && !strings.EqualFold(shd, "auto") {
		c.Shading = shd
	}
	blocks := r.blocks(tc)
	var texts []string
	for _, b := range blocks {
		texts = append(texts, blockPlainText(b))
	}
	c.Text = strings.Join(texts, "\n")
	simple := len(blocks) <= 1
	if len(blocks) == 1 {
		b := blocks[0]
		simple = b.Type == "paragraph" && (b.Style == "" || b.StyleName == "Normal")
		if simple && len(b.Runs) > 0 {
			c.Runs = b.Runs
		}
		if simple {
			c.Align = b.Align
		}
	}
	if !simple {
		c.Blocks = blocks
	}
	if c.Vmerge == "continue" {
		c.Text, c.Runs, c.Blocks = "", nil, nil
	}
	return c
}

func blockPlainText(b Block) string {
	switch b.Type {
	case "list":
		var s []string
		for _, it := range b.Items {
			s = append(s, it.Text)
		}
		return strings.Join(s, "\n")
	case "table":
		var rows []string
		for _, row := range b.Rows {
			var cells []string
			for _, c := range row {
				cells = append(cells, c.Text)
			}
			rows = append(rows, strings.Join(cells, "\t"))
		}
		return strings.Join(rows, "\n")
	case "image":
		return ""
	}
	return b.Text
}

// cleanForOutput removes internal bookkeeping fields.
func cleanForOutput(blocks []Block) {
	for i := range blocks {
		if blocks[i].Type == "list" {
			blocks[i].Media = ""
		}
		for ri := range blocks[i].Rows {
			for ci := range blocks[i].Rows[ri] {
				cleanForOutput(blocks[i].Rows[ri][ci].Blocks)
			}
		}
	}
}

// ---- Markdown / text rendering ----

func toMarkdown(res *ReadResult, ids bool) string {
	var b strings.Builder
	if res.Properties != nil && res.Properties.Title != "" {
		b.WriteString("<!-- title: " + res.Properties.Title + " -->\n\n")
	}
	writeMarkdownBlocks(&b, res.Blocks, ids)
	return strings.TrimRight(b.String(), "\n") + "\n"
}

func writeMarkdownBlocks(b *strings.Builder, blocks []Block, ids bool) {
	for _, bl := range blocks {
		tag := ""
		if ids && bl.ID != nil {
			tag = "[#" + strconv.Itoa(*bl.ID) + "] "
			if bl.Type == "list" || bl.Type == "table" || bl.Type == "image" || bl.Type == "pagebreak" {
				b.WriteString("[#" + strconv.Itoa(*bl.ID) + " " + bl.Type + "]\n")
			}
		}
		switch bl.Type {
		case "heading":
			b.WriteString(strings.Repeat("#", maxInt(bl.Level, 1)) + " " + tag + mdInline(bl.Text, bl.Runs) + "\n\n")
		case "paragraph":
			s := tag + mdInline(bl.Text, bl.Runs)
			if strings.EqualFold(bl.StyleName, "Title") {
				s = "# " + s
			} else if strings.Contains(strings.ToLower(bl.StyleName), "quote") {
				s = "> " + strings.ReplaceAll(s, "\n", "\n> ")
			} else {
				s = strings.ReplaceAll(s, "\n", "  \n")
			}
			if strings.TrimSpace(s) == "" {
				if tag != "" {
					b.WriteString(tag + "(empty paragraph)\n\n")
				}
				continue
			}
			b.WriteString(s + "\n\n")
		case "list":
			n := 0
			for _, it := range bl.Items {
				n++
				marker := "-"
				if bl.Ordered {
					marker = strconv.Itoa(n) + "."
				}
				if ids {
					marker += " [item " + strconv.Itoa(n-1) + "]"
				}
				b.WriteString(strings.Repeat("  ", it.Level) + marker + " " + mdInline(it.Text, it.Runs) + "\n")
			}
			b.WriteString("\n")
		case "table":
			for ri, row := range bl.Rows {
				b.WriteString("|")
				for _, c := range row {
					t := mdCell(c)
					t = strings.ReplaceAll(strings.ReplaceAll(t, "|", `\|`), "\n", "<br>")
					b.WriteString(" " + t + " |")
					for k := 1; k < c.Colspan; k++ {
						b.WriteString("  |")
					}
				}
				b.WriteString("\n")
				if ri == 0 {
					b.WriteString("|")
					n := 0
					for _, c := range row {
						n += maxInt(c.Colspan, 1)
					}
					b.WriteString(strings.Repeat(" --- |", n) + "\n")
				}
			}
			b.WriteString("\n")
		case "image":
			b.WriteString(mdImage(bl) + "\n\n")
		case "pagebreak":
			b.WriteString("---\n\n")
		}
	}
}

func mdImage(bl Block) string {
	return "![" + bl.Alt + "](" + firstNonEmpty(bl.Path, bl.Media) + ")"
}

func mdInline(text string, runs []Run) string {
	if len(runs) == 0 {
		return text
	}
	var b strings.Builder
	for _, r := range runs {
		if r.Image != nil {
			b.WriteString(mdImage(*r.Image))
			continue
		}
		t := r.Text
		core := strings.TrimSpace(t)
		if core == "" {
			b.WriteString(t)
			continue
		}
		lead := t[:strings.Index(t, core)]
		trail := t[len(lead)+len(core):]
		if r.Bold && r.Italic {
			core = "***" + core + "***"
		} else if r.Bold {
			core = "**" + core + "**"
		} else if r.Italic {
			core = "*" + core + "*"
		}
		if r.Strike {
			core = "~~" + core + "~~"
		}
		if r.Link != "" {
			core = "[" + core + "](" + r.Link + ")"
		}
		b.WriteString(lead + core + trail)
	}
	return b.String()
}

func toText(res *ReadResult, ids bool) string {
	var b strings.Builder
	for _, bl := range res.Blocks {
		if ids && bl.ID != nil {
			b.WriteString("[#" + strconv.Itoa(*bl.ID) + "] ")
		}
		if bl.Type == "image" {
			b.WriteString("[image: " + firstNonEmpty(bl.Alt, bl.Path, bl.Media) + "]\n")
			continue
		}
		if bl.Type == "pagebreak" {
			b.WriteString("\f\n")
			continue
		}
		b.WriteString(blockPlainText(bl) + "\n")
	}
	return b.String()
}

func mdCell(c Cell) string {
	if len(c.Blocks) > 0 {
		var b strings.Builder
		writeMarkdownBlocks(&b, c.Blocks, false)
		return strings.TrimSpace(b.String())
	}
	if len(c.Runs) > 0 {
		return mdInline(c.Text, c.Runs)
	}
	return c.Text
}
