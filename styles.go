package main

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

const defaultStylesXML = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
	`<w:styles xmlns:w="` + nsW + `">` +
	`<w:docDefaults><w:rPrDefault><w:rPr><w:rFonts w:ascii="Calibri" w:hAnsi="Calibri" w:eastAsia="Calibri" w:cs="Calibri"/>` +
	`<w:sz w:val="22"/><w:szCs w:val="22"/><w:lang w:val="fr-FR" w:eastAsia="en-US" w:bidi="ar-SA"/></w:rPr></w:rPrDefault>` +
	`<w:pPrDefault><w:pPr><w:spacing w:after="160" w:line="259" w:lineRule="auto"/></w:pPr></w:pPrDefault></w:docDefaults>` +
	`<w:style w:type="paragraph" w:default="1" w:styleId="Normal"><w:name w:val="Normal"/><w:qFormat/></w:style>` +
	`<w:style w:type="character" w:default="1" w:styleId="DefaultParagraphFont"><w:name w:val="Default Paragraph Font"/><w:uiPriority w:val="1"/><w:semiHidden/><w:unhideWhenUsed/></w:style>` +
	`<w:style w:type="table" w:default="1" w:styleId="TableNormal"><w:name w:val="Normal Table"/><w:uiPriority w:val="99"/><w:semiHidden/><w:unhideWhenUsed/>` +
	`<w:tblPr><w:tblInd w:w="0" w:type="dxa"/><w:tblCellMar><w:top w:w="0" w:type="dxa"/><w:left w:w="108" w:type="dxa"/><w:bottom w:w="0" w:type="dxa"/><w:right w:w="108" w:type="dxa"/></w:tblCellMar></w:tblPr></w:style>` +
	`<w:style w:type="numbering" w:default="1" w:styleId="NoList"><w:name w:val="No List"/><w:uiPriority w:val="99"/><w:semiHidden/><w:unhideWhenUsed/></w:style>` +
	`</w:styles>`

func headingStyleXML(level int) string {
	sizes := []int{32, 26, 24, 22, 22, 22, 22, 22, 22}
	colors := []string{"2F5496", "2F5496", "1F3763", "2F5496", "2F5496", "1F3763", "1F3763", "272727", "272727"}
	before := 360
	if level > 1 {
		before = 160
	}
	extra := "<w:b/><w:bCs/>"
	if level >= 4 {
		extra = "<w:i/><w:iCs/>"
	}
	return fmt.Sprintf(`<w:style w:type="paragraph" w:styleId="Heading%d"><w:name w:val="heading %d"/>`+
		`<w:basedOn w:val="Normal"/><w:next w:val="Normal"/><w:uiPriority w:val="9"/><w:qFormat/>`+
		`<w:pPr><w:keepNext/><w:keepLines/><w:spacing w:before="%d" w:after="80"/><w:outlineLvl w:val="%d"/></w:pPr>`+
		`<w:rPr><w:rFonts w:asciiTheme="majorHAnsi" w:eastAsiaTheme="majorEastAsia" w:hAnsiTheme="majorHAnsi" w:cstheme="majorBidi"/>%s`+
		`<w:color w:val="%s"/><w:sz w:val="%d"/><w:szCs w:val="%d"/></w:rPr></w:style>`,
		level, level, before, level-1, extra, colors[level-1], sizes[level-1], sizes[level-1])
}

// builtinStyles: definitions inserted on demand when a document lacks them.
var builtinStyles = map[string]string{
	"Normal":               `<w:style w:type="paragraph" w:default="1" w:styleId="Normal"><w:name w:val="Normal"/><w:qFormat/></w:style>`,
	"DefaultParagraphFont": `<w:style w:type="character" w:default="1" w:styleId="DefaultParagraphFont"><w:name w:val="Default Paragraph Font"/><w:uiPriority w:val="1"/><w:semiHidden/><w:unhideWhenUsed/></w:style>`,
	"TableNormal": `<w:style w:type="table" w:default="1" w:styleId="TableNormal"><w:name w:val="Normal Table"/><w:uiPriority w:val="99"/><w:semiHidden/><w:unhideWhenUsed/>` +
		`<w:tblPr><w:tblInd w:w="0" w:type="dxa"/><w:tblCellMar><w:top w:w="0" w:type="dxa"/><w:left w:w="108" w:type="dxa"/><w:bottom w:w="0" w:type="dxa"/><w:right w:w="108" w:type="dxa"/></w:tblCellMar></w:tblPr></w:style>`,
	"Title": `<w:style w:type="paragraph" w:styleId="Title"><w:name w:val="Title"/><w:basedOn w:val="Normal"/><w:next w:val="Normal"/><w:uiPriority w:val="10"/><w:qFormat/>` +
		`<w:pPr><w:spacing w:after="80" w:line="240" w:lineRule="auto"/><w:contextualSpacing/></w:pPr>` +
		`<w:rPr><w:rFonts w:asciiTheme="majorHAnsi" w:eastAsiaTheme="majorEastAsia" w:hAnsiTheme="majorHAnsi" w:cstheme="majorBidi"/><w:spacing w:val="-10"/><w:kern w:val="28"/><w:sz w:val="56"/><w:szCs w:val="56"/></w:rPr></w:style>`,
	"Subtitle": `<w:style w:type="paragraph" w:styleId="Subtitle"><w:name w:val="Subtitle"/><w:basedOn w:val="Normal"/><w:next w:val="Normal"/><w:uiPriority w:val="11"/><w:qFormat/>` +
		`<w:pPr><w:spacing w:after="160"/></w:pPr><w:rPr><w:color w:val="595959"/><w:spacing w:val="15"/><w:sz w:val="28"/><w:szCs w:val="28"/></w:rPr></w:style>`,
	"Quote": `<w:style w:type="paragraph" w:styleId="Quote"><w:name w:val="Quote"/><w:basedOn w:val="Normal"/><w:next w:val="Normal"/><w:uiPriority w:val="29"/><w:qFormat/>` +
		`<w:pPr><w:spacing w:before="160"/><w:ind w:left="864" w:right="864"/><w:jc w:val="center"/></w:pPr><w:rPr><w:i/><w:iCs/><w:color w:val="404040"/></w:rPr></w:style>`,
	"Caption": `<w:style w:type="paragraph" w:styleId="Caption"><w:name w:val="caption"/><w:basedOn w:val="Normal"/><w:next w:val="Normal"/><w:uiPriority w:val="35"/><w:unhideWhenUsed/><w:qFormat/>` +
		`<w:pPr><w:spacing w:after="200" w:line="240" w:lineRule="auto"/></w:pPr><w:rPr><w:i/><w:iCs/><w:color w:val="44546A"/><w:sz w:val="18"/><w:szCs w:val="18"/></w:rPr></w:style>`,
	"ListParagraph": `<w:style w:type="paragraph" w:styleId="ListParagraph"><w:name w:val="List Paragraph"/><w:basedOn w:val="Normal"/><w:uiPriority w:val="34"/><w:qFormat/>` +
		`<w:pPr><w:ind w:left="720"/><w:contextualSpacing/></w:pPr></w:style>`,
	"NoSpacing": `<w:style w:type="paragraph" w:styleId="NoSpacing"><w:name w:val="No Spacing"/><w:uiPriority w:val="1"/><w:qFormat/>` +
		`<w:pPr><w:spacing w:after="0" w:line="240" w:lineRule="auto"/></w:pPr></w:style>`,
	"Hyperlink": `<w:style w:type="character" w:styleId="Hyperlink"><w:name w:val="Hyperlink"/><w:basedOn w:val="DefaultParagraphFont"/><w:uiPriority w:val="99"/><w:unhideWhenUsed/>` +
		`<w:rPr><w:color w:val="0563C1"/><w:u w:val="single"/></w:rPr></w:style>`,
	"TableGrid": `<w:style w:type="table" w:styleId="TableGrid"><w:name w:val="Table Grid"/><w:basedOn w:val="TableNormal"/><w:uiPriority w:val="39"/>` +
		`<w:pPr><w:spacing w:after="0" w:line="240" w:lineRule="auto"/></w:pPr>` +
		`<w:tblPr><w:tblBorders><w:top w:val="single" w:sz="4" w:space="0" w:color="auto"/><w:left w:val="single" w:sz="4" w:space="0" w:color="auto"/>` +
		`<w:bottom w:val="single" w:sz="4" w:space="0" w:color="auto"/><w:right w:val="single" w:sz="4" w:space="0" w:color="auto"/>` +
		`<w:insideH w:val="single" w:sz="4" w:space="0" w:color="auto"/><w:insideV w:val="single" w:sz="4" w:space="0" w:color="auto"/></w:tblBorders></w:tblPr></w:style>`,
	"Code": `<w:style w:type="paragraph" w:customStyle="1" w:styleId="Code"><w:name w:val="Code"/><w:basedOn w:val="Normal"/><w:qFormat/>` +
		`<w:pPr><w:shd w:val="clear" w:color="auto" w:fill="F2F2F2"/><w:spacing w:after="0" w:line="240" w:lineRule="auto"/></w:pPr>` +
		`<w:rPr><w:rFonts w:ascii="Consolas" w:hAnsi="Consolas" w:cs="Consolas"/><w:sz w:val="20"/><w:szCs w:val="20"/></w:rPr></w:style>`,
}

func init() {
	for i := 1; i <= 9; i++ {
		builtinStyles["Heading"+strconv.Itoa(i)] = headingStyleXML(i)
	}
}

func normKey(s string) string {
	return strings.ToLower(strings.NewReplacer(" ", "", "-", "", "_", "").Replace(s))
}

// builtinKey maps a style reference to a builtin style id.
func builtinKey(ref string) string {
	k := normKey(ref)
	aliases := map[string]string{"caption": "Caption", "legende": "Caption", "titre": "Title", "soustitre": "Subtitle",
		"citation": "Quote", "paragraphedeliste": "ListParagraph", "grilledutableau": "TableGrid", "lienhypertexte": "Hyperlink",
		"sansinterligne": "NoSpacing", "normaltable": "TableNormal"}
	if v, ok := aliases[k]; ok {
		return v
	}
	for id := range builtinStyles {
		if normKey(id) == k {
			return id
		}
	}
	for i := 1; i <= 9; i++ {
		if k == "titre"+strconv.Itoa(i) {
			return "Heading" + strconv.Itoa(i)
		}
	}
	return ""
}

func (d *Doc) styleNodes() []*Node {
	if d.styles == nil {
		return nil
	}
	return d.styles.Root().ChildrenNamed("style")
}

func styleNodeName(s *Node) string {
	if n := s.Child("name"); n != nil {
		return n.Val()
	}
	return s.Attr("styleId")
}

func (d *Doc) listStyles() []StyleInfo {
	var out []StyleInfo
	for _, s := range d.styleNodes() {
		info := StyleInfo{ID: s.Attr("styleId"), Name: styleNodeName(s), Type: s.Attr("type")}
		if b := s.Child("basedOn"); b != nil {
			info.BasedOn = b.Val()
		}
		info.Default = isTrue(s.Attr("default"))
		info.Custom = isTrue(s.Attr("customStyle"))
		out = append(out, info)
	}
	return out
}

func isTrue(v string) bool { return v == "1" || v == "true" || v == "on" }

func (d *Doc) styleByID(id string) *Node {
	for _, s := range d.styleNodes() {
		if s.Attr("styleId") == id {
			return s
		}
	}
	return nil
}

func (d *Doc) styleName(id string) string {
	if s := d.styleByID(id); s != nil {
		return styleNodeName(s)
	}
	return ""
}

// resolveStyle converts a style reference (id or display name, any case) into a
// style id existing in the document, adding a builtin definition if needed.
func (d *Doc) resolveStyle(ref, typ string) string {
	if ref == "" {
		return ""
	}
	nodes := d.styleNodes()
	match := func(f func(*Node) bool) string {
		for _, s := range nodes {
			if (typ == "" || s.Attr("type") == typ) && f(s) {
				return s.Attr("styleId")
			}
		}
		return ""
	}
	if id := match(func(s *Node) bool { return s.Attr("styleId") == ref }); id != "" {
		return id
	}
	if id := match(func(s *Node) bool { return strings.EqualFold(styleNodeName(s), ref) }); id != "" {
		return id
	}
	k := normKey(ref)
	if id := match(func(s *Node) bool { return normKey(styleNodeName(s)) == k || normKey(s.Attr("styleId")) == k }); id != "" {
		return id
	}
	if b := builtinKey(ref); b != "" {
		// The document may already hold the builtin under a localized id (e.g. "Titre1").
		bn := mustFragment(builtinStyles[b])[0]
		name := styleNodeName(bn)
		if id := match(func(s *Node) bool { return strings.EqualFold(styleNodeName(s), name) }); id != "" {
			return id
		}
		return d.addBuiltinStyle(b)
	}
	d.warn("style %q not found in document; ignored (use the 'styles' command to list available styles)", ref)
	return ""
}

func (d *Doc) headingStyle(level int) string {
	if level < 1 {
		level = 1
	}
	if level > 9 {
		level = 9
	}
	return d.resolveStyle("heading "+strconv.Itoa(level), "paragraph")
}

func (d *Doc) addBuiltinStyle(id string) string {
	d.ensureStylesPart()
	if d.styleByID(id) != nil {
		return id
	}
	n := mustFragment(builtinStyles[id])[0]
	if b := n.Child("basedOn"); b != nil && d.styleByID(b.Val()) == nil {
		if _, ok := builtinStyles[b.Val()]; ok {
			d.addBuiltinStyle(b.Val())
		}
	}
	d.styles.Root().Append(n)
	return id
}

func twips(pt float64) int  { return int(math.Round(pt * 20)) }
func cmToTw(cm float64) int { return int(math.Round(cm * 566.929)) }
func halfPt(pt float64) int { return int(math.Round(pt * 2)) }
func cleanColor(c string) string {
	c = strings.TrimPrefix(strings.TrimSpace(c), "#")
	if c == "" {
		return ""
	}
	if named, ok := namedColors[strings.ToLower(c)]; ok {
		return named
	}
	return strings.ToUpper(c)
}

var namedColors = map[string]string{"black": "000000", "white": "FFFFFF", "red": "FF0000", "green": "00B050",
	"blue": "0070C0", "yellow": "FFFF00", "orange": "FFC000", "gray": "808080", "grey": "808080", "purple": "7030A0"}

func jcVal(align string) string {
	switch strings.ToLower(align) {
	case "center", "centre":
		return "center"
	case "right", "droite", "end":
		return "right"
	case "justify", "justified", "both", "justifie":
		return "both"
	case "left", "gauche", "start":
		return "left"
	}
	return ""
}

func (d *Doc) addCustomStyle(s StyleSpec) error {
	if s.Name == "" && s.ID == "" {
		return fmt.Errorf("style definition requires a name")
	}
	if s.Name == "" {
		s.Name = s.ID
	}
	if s.ID == "" {
		s.ID = strings.NewReplacer(" ", "", "-", "", "_", "").Replace(s.Name)
	}
	typ := s.Type
	if typ == "" {
		typ = "paragraph"
	}
	if typ != "paragraph" && typ != "character" && typ != "table" {
		return fmt.Errorf("style %q: type must be paragraph, character or table", s.Name)
	}
	d.ensureStylesPart()
	var b strings.Builder
	fmt.Fprintf(&b, `<w:style w:type="%s" w:customStyle="1" w:styleId="%s"><w:name w:val="%s"/>`, typ, esc(s.ID), esc(s.Name))
	if s.BasedOn != "" {
		if id := d.resolveStyle(s.BasedOn, typ); id != "" {
			fmt.Fprintf(&b, `<w:basedOn w:val="%s"/>`, esc(id))
		}
	} else if typ == "paragraph" {
		b.WriteString(`<w:basedOn w:val="` + esc(d.resolveStyle("Normal", "paragraph")) + `"/>`)
	} else if typ == "table" {
		b.WriteString(`<w:basedOn w:val="` + esc(d.resolveStyle("TableNormal", "table")) + `"/>`)
	}
	if s.Next != "" && typ == "paragraph" {
		if id := d.resolveStyle(s.Next, "paragraph"); id != "" {
			fmt.Fprintf(&b, `<w:next w:val="%s"/>`, esc(id))
		}
	}
	b.WriteString(`<w:qFormat/>`)
	if typ != "character" {
		ppr := pPrInner("", s.KeepNext, s.Shading, s.SpaceBefore, s.SpaceAfter, s.LineSpacing, s.Indent, s.Align)
		if ppr != "" {
			b.WriteString("<w:pPr>" + ppr + "</w:pPr>")
		}
	}
	rpr := rPrInner(Run{Font: s.Font, Size: s.Size, Color: s.Color, Bold: s.Bold, Italic: s.Italic, Underline: s.Underline})
	if typ == "character" && s.Shading != "" {
		rpr += `<w:shd w:val="clear" w:color="auto" w:fill="` + esc(cleanColor(s.Shading)) + `"/>`
	}
	if rpr != "" {
		b.WriteString("<w:rPr>" + rpr + "</w:rPr>")
	}
	if typ == "table" && s.Borders {
		b.WriteString(`<w:tblPr><w:tblBorders>`)
		for _, e := range []string{"top", "left", "bottom", "right", "insideH", "insideV"} {
			fmt.Fprintf(&b, `<w:%s w:val="single" w:sz="4" w:space="0" w:color="auto"/>`, e)
		}
		b.WriteString(`</w:tblBorders></w:tblPr>`)
	}
	b.WriteString("</w:style>")
	nodes, err := parseFragment(b.String())
	if err != nil {
		return err
	}
	if old := d.styleByID(s.ID); old != nil {
		idx := d.styles.Root().IndexOf(old)
		d.styles.Root().Remove(old)
		d.styles.Root().InsertAt(idx, nodes[0])
	} else {
		d.styles.Root().Append(nodes[0])
	}
	return nil
}

// pPrInner builds paragraph properties in schema order.
func pPrInner(styleID string, keepNext bool, shading string, before, after *float64, line, indent float64, align string) string {
	var b strings.Builder
	if styleID != "" {
		b.WriteString(`<w:pStyle w:val="` + esc(styleID) + `"/>`)
	}
	if keepNext {
		b.WriteString(`<w:keepNext/>`)
	}
	if shading != "" {
		b.WriteString(`<w:shd w:val="clear" w:color="auto" w:fill="` + esc(cleanColor(shading)) + `"/>`)
	}
	if before != nil || after != nil || line > 0 {
		b.WriteString(`<w:spacing`)
		if before != nil {
			fmt.Fprintf(&b, ` w:before="%d"`, twips(*before))
		}
		if after != nil {
			fmt.Fprintf(&b, ` w:after="%d"`, twips(*after))
		}
		if line > 0 {
			fmt.Fprintf(&b, ` w:line="%d" w:lineRule="auto"`, int(math.Round(line*240)))
		}
		b.WriteString(`/>`)
	}
	if indent != 0 {
		fmt.Fprintf(&b, `<w:ind w:left="%d"/>`, cmToTw(indent))
	}
	if jc := jcVal(align); jc != "" {
		b.WriteString(`<w:jc w:val="` + jc + `"/>`)
	}
	return b.String()
}

// rPrInner builds run properties in schema order (style id must already be resolved).
func rPrInner(r Run) string {
	var b strings.Builder
	if r.Style != "" {
		b.WriteString(`<w:rStyle w:val="` + esc(r.Style) + `"/>`)
	}
	if r.Font != "" {
		f := esc(r.Font)
		b.WriteString(`<w:rFonts w:ascii="` + f + `" w:hAnsi="` + f + `" w:eastAsia="` + f + `" w:cs="` + f + `"/>`)
	}
	if r.Bold {
		b.WriteString(`<w:b/><w:bCs/>`)
	}
	if r.Italic {
		b.WriteString(`<w:i/><w:iCs/>`)
	}
	if r.Strike {
		b.WriteString(`<w:strike/>`)
	}
	if c := cleanColor(r.Color); c != "" {
		b.WriteString(`<w:color w:val="` + esc(c) + `"/>`)
	}
	if r.Size > 0 {
		fmt.Fprintf(&b, `<w:sz w:val="%d"/><w:szCs w:val="%d"/>`, halfPt(r.Size), halfPt(r.Size))
	}
	if r.Highlight != "" {
		b.WriteString(`<w:highlight w:val="` + esc(r.Highlight) + `"/>`)
	}
	if r.Underline {
		b.WriteString(`<w:u w:val="single"/>`)
	}
	if r.Superscript {
		b.WriteString(`<w:vertAlign w:val="superscript"/>`)
	} else if r.Subscript {
		b.WriteString(`<w:vertAlign w:val="subscript"/>`)
	}
	return b.String()
}
