package main

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io/ioutil"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// blocksXML renders blocks to WordprocessingML. width is the available width in twips.
func (d *Doc) blocksXML(blocks []Block, width int) (string, error) {
	var b strings.Builder
	for i, bl := range blocks {
		x, err := d.blockXML(bl, width)
		if err != nil {
			return "", fmt.Errorf("block %d (%s): %v", i, bl.Type, err)
		}
		b.WriteString(x)
	}
	return b.String(), nil
}

func (d *Doc) blockXML(bl Block, width int) (string, error) {
	switch strings.ToLower(bl.Type) {
	case "", "paragraph", "p", "text":
		return d.paragraphXML(bl, d.resolveStyle(bl.Style, "paragraph"), width)
	case "heading", "h", "title":
		style := ""
		if strings.EqualFold(bl.Type, "title") {
			style = d.resolveStyle("Title", "paragraph")
		} else if bl.Style != "" {
			style = d.resolveStyle(bl.Style, "paragraph")
		} else {
			style = d.headingStyle(maxInt(bl.Level, 1))
		}
		return d.paragraphXML(bl, style, width)
	case "list", "bullets", "numbered":
		if strings.EqualFold(bl.Type, "numbered") {
			bl.Ordered = true
		}
		return d.listXML(bl, width)
	case "table":
		return d.tableXML(bl, width)
	case "image", "img", "picture":
		run, err := d.imageRunXML(bl, width)
		if err != nil {
			return "", err
		}
		ppr := pPrInner(d.resolveStyle(bl.Style, "paragraph"), bl.Caption != "", "", bl.SpaceBefore, bl.SpaceAfter, 0, 0, bl.Align)
		x := "<w:p>" + wrapPPr(ppr) + run + "</w:p>"
		if bl.Caption != "" {
			cs := d.resolveStyle("Caption", "paragraph")
			x += "<w:p>" + wrapPPr(pPrInner(cs, false, "", nil, nil, 0, 0, bl.Align)) + textRuns(bl.Caption, "") + "</w:p>"
		}
		return x, nil
	case "pagebreak", "page_break", "break":
		return `<w:p><w:r><w:br w:type="page"/></w:r></w:p>`, nil
	}
	return "", fmt.Errorf("unknown block type %q (expected paragraph, heading, list, table, image, pagebreak)", bl.Type)
}

func wrapPPr(inner string) string {
	if inner == "" {
		return ""
	}
	return "<w:pPr>" + inner + "</w:pPr>"
}

func (d *Doc) paragraphXML(bl Block, styleID string, width int) (string, error) {
	ppr := pPrInner(styleID, bl.KeepNext, bl.Shading, bl.SpaceBefore, bl.SpaceAfter, 0, bl.Indent, bl.Align)
	def := Run{Bold: bl.Bold, Italic: bl.Italic, Color: bl.Color, Size: bl.Size, Font: bl.Font}
	runs, err := d.runsXML(bl.Text, bl.Runs, def, width)
	if err != nil {
		return "", err
	}
	return "<w:p>" + wrapPPr(ppr) + runs + "</w:p>", nil
}

// runsXML renders either the explicit runs or the plain text with default formatting.
func (d *Doc) runsXML(text string, runs []Run, def Run, width int) (string, error) {
	if len(runs) == 0 {
		if text == "" {
			return "", nil
		}
		runs = []Run{{Text: text}}
	}
	var b strings.Builder
	for _, r := range runs {
		r = mergeRun(def, r)
		x, err := d.runXML(r, width)
		if err != nil {
			return "", err
		}
		b.WriteString(x)
	}
	return b.String(), nil
}

func mergeRun(def, r Run) Run {
	r.Bold = r.Bold || def.Bold
	r.Italic = r.Italic || def.Italic
	if r.Color == "" {
		r.Color = def.Color
	}
	if r.Size == 0 {
		r.Size = def.Size
	}
	if r.Font == "" {
		r.Font = def.Font
	}
	return r
}

func (d *Doc) runXML(r Run, width int) (string, error) {
	if r.Image != nil {
		return d.imageRunXML(*r.Image, width)
	}
	if r.Style != "" {
		r.Style = d.resolveStyle(r.Style, "character")
	}
	if r.Link != "" {
		if r.Style == "" {
			r.Style = d.resolveStyle("Hyperlink", "character")
		}
		rpr := rPrInner(r)
		if strings.HasPrefix(r.Link, "#") {
			return `<w:hyperlink w:anchor="` + esc(r.Link[1:]) + `" w:history="1">` + textRuns(r.Text, rpr) + `</w:hyperlink>`, nil
		}
		id := d.addRel(relHyperlink, r.Link, true)
		return `<w:hyperlink r:id="` + id + `" w:history="1">` + textRuns(r.Text, rpr) + `</w:hyperlink>`, nil
	}
	return textRuns(r.Text, rPrInner(r)), nil
}

// textRuns renders text into a run, converting \n to line breaks and \t to tabs.
func textRuns(text, rpr string) string {
	var b strings.Builder
	b.WriteString("<w:r>")
	if rpr != "" {
		b.WriteString("<w:rPr>" + rpr + "</w:rPr>")
	}
	var cur strings.Builder
	flush := func() {
		if cur.Len() > 0 {
			b.WriteString(`<w:t xml:space="preserve">` + escT(cur.String()) + `</w:t>`)
			cur.Reset()
		}
	}
	for _, c := range strings.ReplaceAll(text, "\r\n", "\n") {
		switch c {
		case '\n':
			flush()
			b.WriteString("<w:br/>")
		case '\t':
			flush()
			b.WriteString("<w:tab/>")
		default:
			if c < 0x20 {
				continue // invalid in XML
			}
			cur.WriteRune(c)
		}
	}
	flush()
	b.WriteString("</w:r>")
	return b.String()
}

// ---- lists ----

func (d *Doc) abstractNum(ordered bool) string {
	if ordered && d.decAbs != "" {
		return d.decAbs
	}
	if !ordered && d.bulletAbs != "" {
		return d.bulletAbs
	}
	d.ensureNumberingPart()
	root := d.numbering.Root()
	maxID := 0
	for _, a := range root.ChildrenNamed("abstractNum") {
		if n, err := strconv.Atoi(a.Attr("abstractNumId")); err == nil && n > maxID {
			maxID = n
		}
	}
	id := strconv.Itoa(maxID + 1)
	var b strings.Builder
	b.WriteString(`<w:abstractNum w:abstractNumId="` + id + `"><w:multiLevelType w:val="hybridMultilevel"/>`)
	bullets := []string{"•", "◦", "▪"}
	fmts := []string{"decimal", "lowerLetter", "lowerRoman"}
	for lvl := 0; lvl < 9; lvl++ {
		ind := 720 * (lvl + 1)
		if ordered {
			fmt.Fprintf(&b, `<w:lvl w:ilvl="%d"><w:start w:val="1"/><w:numFmt w:val="%s"/><w:lvlText w:val="%%%d."/><w:lvlJc w:val="left"/>`+
				`<w:pPr><w:ind w:left="%d" w:hanging="360"/></w:pPr></w:lvl>`, lvl, fmts[lvl%3], lvl+1, ind)
		} else {
			fmt.Fprintf(&b, `<w:lvl w:ilvl="%d"><w:start w:val="1"/><w:numFmt w:val="bullet"/><w:lvlText w:val="%s"/><w:lvlJc w:val="left"/>`+
				`<w:pPr><w:ind w:left="%d" w:hanging="360"/></w:pPr></w:lvl>`, lvl, bullets[lvl%3], ind)
		}
	}
	b.WriteString(`</w:abstractNum>`)
	n := mustFragment(b.String())[0]
	// abstractNum elements must precede num elements.
	idx := len(root.Children)
	for i, c := range root.Children {
		if c.Kind == kindElem && (c.Local() == "num" || c.Local() == "numIdMacAtCleanup") {
			idx = i
			break
		}
	}
	root.InsertAt(idx, n)
	if ordered {
		d.decAbs = id
	} else {
		d.bulletAbs = id
	}
	return id
}

func (d *Doc) newNum(ordered bool) string {
	abs := d.abstractNum(ordered)
	root := d.numbering.Root()
	maxID := 0
	for _, a := range root.ChildrenNamed("num") {
		if n, err := strconv.Atoi(a.Attr("numId")); err == nil && n > maxID {
			maxID = n
		}
	}
	id := strconv.Itoa(maxID + 1)
	x := `<w:num w:numId="` + id + `"><w:abstractNumId w:val="` + abs + `"/>`
	if ordered {
		x += `<w:lvlOverride w:ilvl="0"><w:startOverride w:val="1"/></w:lvlOverride>`
	}
	x += `</w:num>`
	n := mustFragment(x)[0]
	idx := len(root.Children)
	for i, c := range root.Children {
		if c.Kind == kindElem && c.Local() == "numIdMacAtCleanup" {
			idx = i
		}
	}
	root.InsertAt(idx, n)
	return id
}

func (d *Doc) listXML(bl Block, width int) (string, error) {
	if len(bl.Items) == 0 {
		return "", nil
	}
	numID := d.newNum(bl.Ordered)
	style := d.resolveStyle(firstNonEmpty(bl.Style, "List Paragraph"), "paragraph")
	def := Run{Bold: bl.Bold, Italic: bl.Italic, Color: bl.Color, Size: bl.Size, Font: bl.Font}
	var b strings.Builder
	for _, it := range bl.Items {
		lvl := it.Level
		if lvl < 0 {
			lvl = 0
		}
		if lvl > 8 {
			lvl = 8
		}
		ppr := ""
		if style != "" {
			ppr += `<w:pStyle w:val="` + esc(style) + `"/>`
		}
		ppr += fmt.Sprintf(`<w:numPr><w:ilvl w:val="%d"/><w:numId w:val="%s"/></w:numPr>`, lvl, numID)
		if jc := jcVal(bl.Align); jc != "" {
			ppr += `<w:jc w:val="` + jc + `"/>`
		}
		runs, err := d.runsXML(it.Text, it.Runs, def, width)
		if err != nil {
			return "", err
		}
		b.WriteString("<w:p><w:pPr>" + ppr + "</w:pPr>" + runs + "</w:p>")
	}
	return b.String(), nil
}

func firstNonEmpty(s ...string) string {
	for _, x := range s {
		if x != "" {
			return x
		}
	}
	return ""
}

// ---- tables ----

func (d *Doc) tableXML(bl Block, width int) (string, error) {
	if len(bl.Rows) == 0 {
		return "", fmt.Errorf("table has no rows")
	}
	ncols := 0
	for _, row := range bl.Rows {
		n := 0
		for _, c := range row {
			n += maxInt(c.Colspan, 1)
		}
		ncols = maxInt(ncols, n)
	}
	cols := make([]int, ncols)
	if len(bl.Widths) > 0 {
		for i := range cols {
			if i < len(bl.Widths) && bl.Widths[i] > 0 {
				cols[i] = cmToTw(bl.Widths[i])
			}
		}
		// columns without explicit width share the rest
		used, free := 0, 0
		for _, w := range cols {
			if w == 0 {
				free++
			}
			used += w
		}
		for i := range cols {
			if cols[i] == 0 {
				cols[i] = maxInt((width-used)/maxInt(free, 1), 567)
			}
		}
	} else {
		for i := range cols {
			cols[i] = width / ncols
		}
	}
	total := 0
	for _, w := range cols {
		total += w
	}
	style := d.resolveStyle(firstNonEmpty(bl.Style, "Table Grid"), "table")
	var b strings.Builder
	b.WriteString("<w:tbl><w:tblPr>")
	if style != "" {
		b.WriteString(`<w:tblStyle w:val="` + esc(style) + `"/>`)
	}
	fmt.Fprintf(&b, `<w:tblW w:w="%d" w:type="dxa"/>`, total)
	if jc := jcVal(bl.Align); jc != "" && jc != "both" {
		b.WriteString(`<w:jc w:val="` + jc + `"/>`)
	}
	b.WriteString(`<w:tblLayout w:type="fixed"/>`)
	firstRow := "0"
	if bl.Header {
		firstRow = "1"
	}
	b.WriteString(`<w:tblLook w:val="04A0" w:firstRow="` + firstRow + `" w:lastRow="0" w:firstColumn="0" w:lastColumn="0" w:noHBand="0" w:noVBand="1"/>`)
	b.WriteString("</w:tblPr><w:tblGrid>")
	for _, w := range cols {
		fmt.Fprintf(&b, `<w:gridCol w:w="%d"/>`, w)
	}
	b.WriteString("</w:tblGrid>")
	for ri, row := range bl.Rows {
		header := bl.Header && ri == 0
		b.WriteString("<w:tr>")
		if header {
			b.WriteString("<w:trPr><w:tblHeader/></w:trPr>")
		}
		col := 0
		for _, c := range row {
			span := maxInt(c.Colspan, 1)
			cw := 0
			for k := col; k < col+span && k < ncols; k++ {
				cw += cols[k]
			}
			col += span
			if header {
				c.Bold = true
				if c.Shading == "" {
					c.Shading = bl.HeaderShading
				}
			}
			x, err := d.cellXML(c, cw, span)
			if err != nil {
				return "", fmt.Errorf("row %d: %v", ri, err)
			}
			b.WriteString(x)
		}
		// pad short rows so the grid stays consistent
		for ; col < ncols; col++ {
			fmt.Fprintf(&b, `<w:tc><w:tcPr><w:tcW w:w="%d" w:type="dxa"/></w:tcPr><w:p/></w:tc>`, cols[col])
		}
		b.WriteString("</w:tr>")
	}
	b.WriteString("</w:tbl>")
	return b.String(), nil
}

func (d *Doc) cellXML(c Cell, width, span int) (string, error) {
	var b strings.Builder
	fmt.Fprintf(&b, `<w:tc><w:tcPr><w:tcW w:w="%d" w:type="dxa"/>`, width)
	if span > 1 {
		fmt.Fprintf(&b, `<w:gridSpan w:val="%d"/>`, span)
	}
	switch strings.ToLower(c.Vmerge) {
	case "restart":
		b.WriteString(`<w:vMerge w:val="restart"/>`)
	case "continue":
		b.WriteString(`<w:vMerge/>`)
	}
	if c.Shading != "" {
		b.WriteString(`<w:shd w:val="clear" w:color="auto" w:fill="` + esc(cleanColor(c.Shading)) + `"/>`)
	}
	switch strings.ToLower(c.VAlign) {
	case "center", "middle":
		b.WriteString(`<w:vAlign w:val="center"/>`)
	case "bottom":
		b.WriteString(`<w:vAlign w:val="bottom"/>`)
	}
	b.WriteString("</w:tcPr>")
	inner := width - 216
	content := ""
	if strings.EqualFold(c.Vmerge, "continue") {
		content = "<w:p/>"
	} else if len(c.Blocks) > 0 {
		x, err := d.blocksXML(c.Blocks, inner)
		if err != nil {
			return "", err
		}
		content = x
		if !strings.HasSuffix(content, "</w:p>") && !strings.HasSuffix(content, "<w:p/>") {
			content += "<w:p/>" // a cell must end with a paragraph
		}
	} else {
		def := Run{Bold: c.Bold, Italic: c.Italic, Color: c.Color}
		runs, err := d.runsXML(c.Text, c.Runs, def, inner)
		if err != nil {
			return "", err
		}
		content = "<w:p>" + wrapPPr(pPrInner("", false, "", nil, nil, 0, 0, c.Align)) + runs + "</w:p>"
	}
	b.WriteString(content + "</w:tc>")
	return b.String(), nil
}

// ---- images ----

func (d *Doc) loadImage(bl Block) ([]byte, error) {
	if bl.Data != "" {
		s := bl.Data
		if strings.HasPrefix(s, "data:") {
			if i := strings.Index(s, ","); i >= 0 {
				s = s[i+1:]
			}
		}
		s = strings.Map(func(r rune) rune {
			if r == '\n' || r == '\r' || r == ' ' {
				return -1
			}
			return r
		}, s)
		data, err := base64.StdEncoding.DecodeString(s)
		if err != nil {
			if data, err = base64.RawStdEncoding.DecodeString(strings.TrimRight(s, "=")); err != nil {
				return nil, fmt.Errorf("invalid base64 image data: %v", err)
			}
		}
		return data, nil
	}
	if bl.Path == "" {
		return nil, fmt.Errorf("image requires \"path\" or \"data\"")
	}
	p := bl.Path
	if !filepath.IsAbs(p) && d.baseDir != "" {
		if _, err := os.Stat(p); err != nil {
			p = filepath.Join(d.baseDir, p)
		}
	}
	return ioutil.ReadFile(p)
}

func (d *Doc) imageRunXML(bl Block, maxWidth int) (string, error) {
	data, err := d.loadImage(bl)
	if err != nil {
		return "", err
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	ext := format
	if err != nil {
		if len(data) > 2 && data[0] == 'B' && data[1] == 'M' {
			ext = "bmp"
			cfg = image.Config{Width: 400, Height: 300}
			if bl.Width == 0 || bl.Height == 0 {
				return "", fmt.Errorf("BMP images require explicit width and height")
			}
		} else {
			return "", fmt.Errorf("unsupported image format (supported: PNG, JPEG, GIF, BMP): %v", err)
		}
	}
	wcm, hcm := bl.Width, bl.Height
	natW := float64(cfg.Width) / 96 * 2.54
	natH := float64(cfg.Height) / 96 * 2.54
	switch {
	case wcm > 0 && hcm > 0:
	case wcm > 0:
		hcm = wcm * natH / natW
	case hcm > 0:
		wcm = hcm * natW / natH
	default:
		wcm, hcm = natW, natH
		if maxCm := float64(maxWidth) / 566.929; wcm > maxCm {
			hcm = hcm * maxCm / wcm
			wcm = maxCm
		}
	}
	cx := int64(math.Round(wcm * 360000))
	cy := int64(math.Round(hcm * 360000))
	rid, part := d.addMedia(data, ext)
	id := d.nextDocPr
	d.nextDocPr++
	name := filepath.Base(part)
	alt := esc(bl.Alt)
	return fmt.Sprintf(`<w:r><w:drawing><wp:inline distT="0" distB="0" distL="0" distR="0">`+
		`<wp:extent cx="%d" cy="%d"/><wp:effectExtent l="0" t="0" r="0" b="0"/>`+
		`<wp:docPr id="%d" name="Picture %d" descr="%s"/>`+
		`<wp:cNvGraphicFramePr><a:graphicFrameLocks xmlns:a="%s" noChangeAspect="1"/></wp:cNvGraphicFramePr>`+
		`<a:graphic xmlns:a="%s"><a:graphicData uri="%s"><pic:pic xmlns:pic="%s">`+
		`<pic:nvPicPr><pic:cNvPr id="%d" name="%s" descr="%s"/><pic:cNvPicPr/></pic:nvPicPr>`+
		`<pic:blipFill><a:blip r:embed="%s"/><a:stretch><a:fillRect/></a:stretch></pic:blipFill>`+
		`<pic:spPr><a:xfrm><a:off x="0" y="0"/><a:ext cx="%d" cy="%d"/></a:xfrm><a:prstGeom prst="rect"><a:avLst/></a:prstGeom></pic:spPr>`+
		`</pic:pic></a:graphicData></a:graphic></wp:inline></w:drawing></w:r>`,
		cx, cy, id, id, alt, nsA, nsA, nsPic, nsPic, id, esc(name), alt, rid, cx, cy), nil
}

// ---- high level operations ----

func (d *Doc) prepareRoot() {
	root := d.doc.Root()
	root.ensureNS("w", nsW)
	root.ensureNS("r", nsR)
	root.ensureNS("wp", nsWP)
}

// insertBlocks inserts blocks into the body. If after is non-nil, blocks are
// inserted right after that body child; otherwise at the end (before sectPr).
func (d *Doc) insertBlocks(spec *Spec, after *Node, before *Node) error {
	d.prepareRoot()
	for _, s := range spec.Styles {
		if err := d.addCustomStyle(s); err != nil {
			return err
		}
	}
	x, err := d.blocksXML(spec.Blocks, d.contentWidth())
	if err != nil {
		return err
	}
	nodes, err := parseFragment(x)
	if err != nil {
		return err
	}
	body := d.body()
	idx := len(body.Children)
	switch {
	case after != nil:
		idx = body.IndexOf(after) + 1
	case before != nil:
		idx = body.IndexOf(before)
	default:
		for i := len(body.Children) - 1; i >= 0; i-- {
			c := body.Children[i]
			if c.Kind == kindElem && c.Local() == "sectPr" {
				idx = i
				break
			}
		}
	}
	body.InsertAt(idx, nodes...)
	for _, n := range nodes {
		d.markInsertedTree(n)
	}
	return nil
}

// createDoc builds a new document from a spec, optionally on top of a template.
func createDoc(spec *Spec, template, baseDir string) (*Doc, error) {
	var d *Doc
	if template != "" {
		var err error
		if d, err = loadDoc(template); err != nil {
			return nil, fmt.Errorf("template: %v", err)
		}
		d.setOverrideCT(d.docPath, ctDocument) // .dotx -> .docx
		body := d.body()
		var keep []*Node
		for _, c := range body.Children {
			if c.Kind == kindElem && c.Local() == "sectPr" {
				keep = append(keep, c)
			}
		}
		body.Children = nil
		body.Append(keep...)
	} else {
		d = newBlankDoc()
	}
	d.baseDir = baseDir
	if spec.Page != nil {
		body := d.body()
		if old := body.Child("sectPr"); old != nil {
			nsp := mustFragment(sectPrXML(spec.Page))[0]
			// keep header/footer references of the template
			var refs []*Node
			for _, c := range old.Elems() {
				if c.Local() == "headerReference" || c.Local() == "footerReference" {
					c.Parent = nsp
					refs = append(refs, c)
				}
			}
			nsp.Children = append(refs, nsp.Children...)
			body.Children[body.IndexOf(old)] = nsp
			nsp.Parent = body
		}
	}
	d.setProperties(spec.Properties)
	if err := d.insertBlocks(spec, nil, nil); err != nil {
		return nil, err
	}
	return d, nil
}

// maxInt is used instead of the max builtin to keep compatibility with Go < 1.21.
func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
