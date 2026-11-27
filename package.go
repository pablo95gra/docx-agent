package main

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io/ioutil"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	nsW   = "http://schemas.openxmlformats.org/wordprocessingml/2006/main"
	nsR   = "http://schemas.openxmlformats.org/officeDocument/2006/relationships"
	nsWP  = "http://schemas.openxmlformats.org/drawingml/2006/wordprocessingDrawing"
	nsA   = "http://schemas.openxmlformats.org/drawingml/2006/main"
	nsPic = "http://schemas.openxmlformats.org/drawingml/2006/picture"
	nsRel = "http://schemas.openxmlformats.org/package/2006/relationships"
	nsCT  = "http://schemas.openxmlformats.org/package/2006/content-types"

	relOfficeDoc = "http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument"
	relStyles    = "http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles"
	relNumbering = "http://schemas.openxmlformats.org/officeDocument/2006/relationships/numbering"
	relSettings  = "http://schemas.openxmlformats.org/officeDocument/2006/relationships/settings"
	relImage     = "http://schemas.openxmlformats.org/officeDocument/2006/relationships/image"
	relHyperlink = "http://schemas.openxmlformats.org/officeDocument/2006/relationships/hyperlink"
	relCore      = "http://schemas.openxmlformats.org/package/2006/relationships/metadata/core-properties"
	relApp       = "http://schemas.openxmlformats.org/officeDocument/2006/relationships/extended-properties"

	ctDocument  = "application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"
	ctTemplate  = "application/vnd.openxmlformats-officedocument.wordprocessingml.template.main+xml"
	ctStyles    = "application/vnd.openxmlformats-officedocument.wordprocessingml.styles+xml"
	ctNumbering = "application/vnd.openxmlformats-officedocument.wordprocessingml.numbering+xml"
	ctSettings  = "application/vnd.openxmlformats-officedocument.wordprocessingml.settings+xml"
	ctCore      = "application/vnd.openxmlformats-package.core-properties+xml"
	ctApp       = "application/vnd.openxmlformats-officedocument.extended-properties+xml"
	ctRels      = "application/vnd.openxmlformats-package.relationships+xml"
)

// Package is an in-memory OPC (zip) package preserving entry order.
type Package struct {
	names []string
	files map[string][]byte
}

func openPackage(p string) (*Package, error) {
	data, err := ioutil.ReadFile(p)
	if err != nil {
		return nil, err
	}
	if len(data) >= 8 && bytes.Equal(data[:8], []byte{0xD0, 0xCF, 0x11, 0xE0, 0xA1, 0xB1, 0x1A, 0xE1}) {
		return nil, fmt.Errorf("%s is a legacy binary .doc (or encrypted) file; only .docx/.dotx are supported", p)
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, fmt.Errorf("%s is not a valid .docx (zip) file: %v", p, err)
	}
	pkg := &Package{files: map[string][]byte{}}
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return nil, err
		}
		b, err := ioutil.ReadAll(rc)
		rc.Close()
		if err != nil {
			return nil, err
		}
		pkg.set(f.Name, b)
	}
	return pkg, nil
}

func (p *Package) get(name string) []byte { return p.files[name] }

func (p *Package) has(name string) bool { _, ok := p.files[name]; return ok }

func (p *Package) set(name string, data []byte) {
	if _, ok := p.files[name]; !ok {
		p.names = append(p.names, name)
	}
	p.files[name] = data
}

func (p *Package) save(out string) error {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	names := append([]string(nil), p.names...)
	// [Content_Types].xml first, as Word does.
	sort.SliceStable(names, func(i, j int) bool {
		return names[i] == "[Content_Types].xml" && names[j] != "[Content_Types].xml"
	})
	now := time.Now()
	for _, n := range names {
		w, err := zw.CreateHeader(&zip.FileHeader{Name: n, Method: zip.Deflate, Modified: now})
		if err != nil {
			return err
		}
		if _, err := w.Write(p.files[n]); err != nil {
			return err
		}
	}
	if err := zw.Close(); err != nil {
		return err
	}
	if dir := filepath.Dir(out); dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	tmp := out + ".tmp"
	if err := ioutil.WriteFile(tmp, buf.Bytes(), 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, out); err != nil {
		os.Remove(tmp)
		return ioutil.WriteFile(out, buf.Bytes(), 0o644)
	}
	return nil
}

func relsPathFor(part string) string {
	dir, base := path.Split(part)
	return dir + "_rels/" + base + ".rels"
}

// resolveTarget resolves a relationship target relative to the source part.
func resolveTarget(sourcePart, target string) string {
	if strings.HasPrefix(target, "/") {
		return strings.TrimPrefix(target, "/")
	}
	return path.Clean(path.Join(path.Dir(sourcePart), target))
}

// Doc is a loaded Word document with its main parsed parts.
type Doc struct {
	pkg       *Package
	docPath   string
	doc       *Node
	rels      *Node
	styles    *Node
	stylesP   string
	numbering *Node
	numberP   string
	ct        *Node

	relIDs    map[string]bool
	nextRel   int
	nextDocPr int
	nextMedia int
	bulletAbs string
	decAbs    string

	baseDir  string
	warnings []string
	warned   map[string]bool

	// revisions & comments
	track     bool
	author    string
	revDate   string
	nextAnnot int
	comments  *Node
	commentsP string
}

func (d *Doc) warn(format string, a ...interface{}) {
	msg := fmt.Sprintf(format, a...)
	if d.warned == nil {
		d.warned = map[string]bool{}
	}
	if !d.warned[msg] {
		d.warned[msg] = true
		d.warnings = append(d.warnings, msg)
	}
}

func loadDoc(file string) (*Doc, error) {
	pkg, err := openPackage(file)
	if err != nil {
		return nil, err
	}
	return docFromPackage(pkg)
}

func docFromPackage(pkg *Package) (*Doc, error) {
	d := &Doc{pkg: pkg, relIDs: map[string]bool{}, nextRel: 1, nextDocPr: 1, nextMedia: 1}
	var err error
	if b := pkg.get("[Content_Types].xml"); b != nil {
		if d.ct, err = parseXML(b); err != nil {
			return nil, fmt.Errorf("[Content_Types].xml: %v", err)
		}
	} else {
		return nil, fmt.Errorf("not a valid OOXML package: [Content_Types].xml missing")
	}
	d.docPath = "word/document.xml"
	if b := pkg.get("_rels/.rels"); b != nil {
		if root, err := parseXML(b); err == nil {
			for _, r := range root.Root().ChildrenNamed("Relationship") {
				if r.Attr("Type") == relOfficeDoc {
					d.docPath = resolveTarget("", r.Attr("Target"))
				}
			}
		}
	}
	db := pkg.get(d.docPath)
	if db == nil {
		return nil, fmt.Errorf("main document part %s not found (is this a Word file?)", d.docPath)
	}
	if d.doc, err = parseXML(db); err != nil {
		return nil, fmt.Errorf("%s: %v", d.docPath, err)
	}
	rp := relsPathFor(d.docPath)
	if b := pkg.get(rp); b != nil {
		if d.rels, err = parseXML(b); err != nil {
			return nil, fmt.Errorf("%s: %v", rp, err)
		}
	} else {
		d.rels, _ = parseXML([]byte(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
			`<Relationships xmlns="` + nsRel + `"></Relationships>`))
	}
	for _, r := range d.rels.Root().ChildrenNamed("Relationship") {
		id := r.Attr("Id")
		d.relIDs[id] = true
		if n, err := strconv.Atoi(strings.TrimPrefix(id, "rId")); err == nil && n >= d.nextRel {
			d.nextRel = n + 1
		}
		target := resolveTarget(d.docPath, r.Attr("Target"))
		switch r.Attr("Type") {
		case relStyles:
			d.stylesP = target
		case relNumbering:
			d.numberP = target
		case relComments:
			d.commentsP = target
		}
	}
	if d.stylesP != "" && pkg.has(d.stylesP) {
		if d.styles, err = parseXML(pkg.get(d.stylesP)); err != nil {
			return nil, fmt.Errorf("%s: %v", d.stylesP, err)
		}
	}
	if d.numberP != "" && pkg.has(d.numberP) {
		if d.numbering, err = parseXML(pkg.get(d.numberP)); err != nil {
			return nil, fmt.Errorf("%s: %v", d.numberP, err)
		}
	}
	if d.commentsP != "" && pkg.has(d.commentsP) {
		if d.comments, err = parseXML(pkg.get(d.commentsP)); err != nil {
			return nil, fmt.Errorf("%s: %v", d.commentsP, err)
		}
	}
	d.setRevisionMode(false, "")
	for _, dp := range d.doc.FindAll("docPr") {
		if n, err := strconv.Atoi(dp.Attr("id")); err == nil && n >= d.nextDocPr {
			d.nextDocPr = n + 1
		}
	}
	return d, nil
}

func (d *Doc) save(out string) error {
	d.pkg.set(d.docPath, d.doc.Bytes())
	d.pkg.set(relsPathFor(d.docPath), d.rels.Bytes())
	if d.styles != nil {
		d.pkg.set(d.stylesP, d.styles.Bytes())
	}
	if d.numbering != nil {
		d.pkg.set(d.numberP, d.numbering.Bytes())
	}
	if d.comments != nil {
		d.pkg.set(d.commentsP, d.comments.Bytes())
	}
	d.pkg.set("[Content_Types].xml", d.ct.Bytes())
	return d.pkg.save(out)
}

func (d *Doc) body() *Node { return d.doc.Root().Child("body") }

func (d *Doc) relTarget(id string) (target string, external bool) {
	for _, r := range d.rels.Root().ChildrenNamed("Relationship") {
		if r.Attr("Id") == id {
			if r.Attr("TargetMode") == "External" {
				return r.Attr("Target"), true
			}
			return resolveTarget(d.docPath, r.Attr("Target")), false
		}
	}
	return "", false
}

func (d *Doc) addRel(typ, target string, external bool) string {
	id := ""
	for {
		id = "rId" + strconv.Itoa(d.nextRel)
		d.nextRel++
		if !d.relIDs[id] {
			break
		}
	}
	d.relIDs[id] = true
	r := &Node{Kind: kindElem, Name: "Relationship"}
	r.SetAttr("Id", id)
	r.SetAttr("Type", typ)
	r.SetAttr("Target", target)
	if external {
		r.SetAttr("TargetMode", "External")
	}
	d.rels.Root().Append(r)
	return id
}

func (d *Doc) ensureDefaultCT(ext, contentType string) {
	root := d.ct.Root()
	for _, n := range root.ChildrenNamed("Default") {
		if strings.EqualFold(n.Attr("Extension"), ext) {
			return
		}
	}
	n := &Node{Kind: kindElem, Name: "Default"}
	n.SetAttr("Extension", ext)
	n.SetAttr("ContentType", contentType)
	root.InsertAt(0, n)
}

func (d *Doc) setOverrideCT(part, contentType string) {
	root := d.ct.Root()
	pn := "/" + part
	for _, n := range root.ChildrenNamed("Override") {
		if n.Attr("PartName") == pn {
			n.SetAttr("ContentType", contentType)
			return
		}
	}
	n := &Node{Kind: kindElem, Name: "Override"}
	n.SetAttr("PartName", pn)
	n.SetAttr("ContentType", contentType)
	root.Append(n)
}

func (d *Doc) relTargetFromDoc(part string) string {
	dir := path.Dir(d.docPath)
	if strings.HasPrefix(part, dir+"/") {
		return strings.TrimPrefix(part, dir+"/")
	}
	return "/" + part
}

// addMedia stores an image in the package and returns its relationship id.
func (d *Doc) addMedia(data []byte, ext string) (string, string) {
	dir := path.Dir(d.docPath)
	var part string
	for {
		part = fmt.Sprintf("%s/media/image_agent%d.%s", dir, d.nextMedia, ext)
		d.nextMedia++
		if !d.pkg.has(part) {
			break
		}
	}
	d.pkg.set(part, data)
	ct := map[string]string{"png": "image/png", "jpeg": "image/jpeg", "gif": "image/gif", "bmp": "image/bmp"}[ext]
	d.ensureDefaultCT(ext, ct)
	return d.addRel(relImage, d.relTargetFromDoc(part), false), part
}

// ensureStylesPart creates an empty styles part if the document has none.
func (d *Doc) ensureStylesPart() {
	if d.styles != nil {
		return
	}
	d.stylesP = path.Dir(d.docPath) + "/styles.xml"
	d.styles, _ = parseXML([]byte(defaultStylesXML))
	d.addRel(relStyles, d.relTargetFromDoc(d.stylesP), false)
	d.setOverrideCT(d.stylesP, ctStyles)
}

func (d *Doc) ensureNumberingPart() {
	if d.numbering != nil {
		return
	}
	d.numberP = path.Dir(d.docPath) + "/numbering.xml"
	d.numbering, _ = parseXML([]byte(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
		`<w:numbering xmlns:w="` + nsW + `"></w:numbering>`))
	d.addRel(relNumbering, d.relTargetFromDoc(d.numberP), false)
	d.setOverrideCT(d.numberP, ctNumbering)
}

// newBlankDoc builds a minimal, valid, Word-compatible document.
func newBlankDoc() *Doc {
	pkg := &Package{files: map[string][]byte{}}
	pkg.set("[Content_Types].xml", []byte(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>`+
		`<Types xmlns="`+nsCT+`">`+
		`<Default Extension="rels" ContentType="`+ctRels+`"/>`+
		`<Default Extension="xml" ContentType="application/xml"/>`+
		`<Override PartName="/word/document.xml" ContentType="`+ctDocument+`"/>`+
		`<Override PartName="/word/styles.xml" ContentType="`+ctStyles+`"/>`+
		`<Override PartName="/word/settings.xml" ContentType="`+ctSettings+`"/>`+
		`<Override PartName="/docProps/core.xml" ContentType="`+ctCore+`"/>`+
		`<Override PartName="/docProps/app.xml" ContentType="`+ctApp+`"/>`+
		`</Types>`))
	pkg.set("_rels/.rels", []byte(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>`+
		`<Relationships xmlns="`+nsRel+`">`+
		`<Relationship Id="rId1" Type="`+relOfficeDoc+`" Target="word/document.xml"/>`+
		`<Relationship Id="rId2" Type="`+relCore+`" Target="docProps/core.xml"/>`+
		`<Relationship Id="rId3" Type="`+relApp+`" Target="docProps/app.xml"/>`+
		`</Relationships>`))
	pkg.set("word/document.xml", []byte(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>`+
		`<w:document xmlns:w="`+nsW+`" xmlns:r="`+nsR+`" xmlns:wp="`+nsWP+`" xmlns:a="`+nsA+`" xmlns:pic="`+nsPic+`">`+
		`<w:body>`+sectPrXML(nil)+`</w:body></w:document>`))
	pkg.set("word/_rels/document.xml.rels", []byte(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>`+
		`<Relationships xmlns="`+nsRel+`">`+
		`<Relationship Id="rId1" Type="`+relStyles+`" Target="styles.xml"/>`+
		`<Relationship Id="rId2" Type="`+relSettings+`" Target="settings.xml"/>`+
		`</Relationships>`))
	pkg.set("word/styles.xml", []byte(defaultStylesXML))
	pkg.set("word/settings.xml", []byte(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>`+
		`<w:settings xmlns:w="`+nsW+`"><w:defaultTabStop w:val="708"/><w:characterSpacingControl w:val="doNotCompress"/>`+
		`<w:compat><w:compatSetting w:name="compatibilityMode" w:uri="http://schemas.microsoft.com/office/word" w:val="15"/></w:compat>`+
		`</w:settings>`))
	pkg.set("docProps/app.xml", []byte(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>`+
		`<Properties xmlns="http://schemas.openxmlformats.org/officeDocument/2006/extended-properties"><Application>docx-agent</Application></Properties>`))
	pkg.set("docProps/core.xml", coreXML(nil))
	d, err := docFromPackage(pkg)
	if err != nil {
		panic(err)
	}
	return d
}

func coreXML(p *Properties) []byte {
	if p == nil {
		p = &Properties{}
	}
	now := time.Now().UTC().Format("2006-01-02T15:04:05Z")
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
		`<cp:coreProperties xmlns:cp="http://schemas.openxmlformats.org/package/2006/metadata/core-properties" ` +
		`xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:dcterms="http://purl.org/dc/terms/" ` +
		`xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance">`)
	if p.Title != "" {
		b.WriteString("<dc:title>" + escT(p.Title) + "</dc:title>")
	}
	if p.Subject != "" {
		b.WriteString("<dc:subject>" + escT(p.Subject) + "</dc:subject>")
	}
	if p.Author != "" {
		b.WriteString("<dc:creator>" + escT(p.Author) + "</dc:creator>")
	}
	b.WriteString(`<dcterms:created xsi:type="dcterms:W3CDTF">` + now + `</dcterms:created>`)
	b.WriteString(`<dcterms:modified xsi:type="dcterms:W3CDTF">` + now + `</dcterms:modified>`)
	b.WriteString(`</cp:coreProperties>`)
	return []byte(b.String())
}

func (d *Doc) setProperties(p *Properties) {
	if p == nil {
		return
	}
	if !d.pkg.has("docProps/core.xml") {
		if b := d.pkg.get("_rels/.rels"); b != nil {
			if root, err := parseXML(b); err == nil {
				r := &Node{Kind: kindElem, Name: "Relationship"}
				r.SetAttr("Id", "rIdCoreAgent")
				r.SetAttr("Type", relCore)
				r.SetAttr("Target", "docProps/core.xml")
				root.Root().Append(r)
				d.pkg.set("_rels/.rels", root.Bytes())
			}
		}
		d.setOverrideCT("docProps/core.xml", ctCore)
	}
	d.pkg.set("docProps/core.xml", coreXML(p))
}

func (d *Doc) readProperties() *Properties {
	b := d.pkg.get("docProps/core.xml")
	if b == nil {
		return nil
	}
	root, err := parseXML(b)
	if err != nil || root.Root() == nil {
		return nil
	}
	p := &Properties{}
	if n := root.Root().Child("title"); n != nil {
		p.Title = n.InnerText()
	}
	if n := root.Root().Child("creator"); n != nil {
		p.Author = n.InnerText()
	}
	if n := root.Root().Child("subject"); n != nil {
		p.Subject = n.InnerText()
	}
	if *p == (Properties{}) {
		return nil
	}
	return p
}

var pageSizes = map[string][2]int{ // twips
	"A3": {16838, 23811}, "A4": {11906, 16838}, "A5": {8391, 11906},
	"LETTER": {12240, 15840}, "LEGAL": {12240, 20160},
}

func sectPrXML(p *PageSpec) string {
	w, h := 11906, 16838
	margin := 1418 // 2.5 cm
	orient := ""
	if p != nil {
		if sz, ok := pageSizes[strings.ToUpper(p.Size)]; ok {
			w, h = sz[0], sz[1]
		}
		if p.Margin != nil {
			margin = cmToTw(*p.Margin)
		}
		if strings.EqualFold(p.Orientation, "landscape") {
			w, h = h, w
			orient = ` w:orient="landscape"`
		}
	}
	m := strconv.Itoa(margin)
	return fmt.Sprintf(`<w:sectPr><w:pgSz w:w="%d" w:h="%d"%s/>`+
		`<w:pgMar w:top="%s" w:right="%s" w:bottom="%s" w:left="%s" w:header="709" w:footer="709" w:gutter="0"/>`+
		`<w:cols w:space="708"/><w:docGrid w:linePitch="360"/></w:sectPr>`, w, h, orient, m, m, m, m)
}

// contentWidth returns the usable text width in twips of the last section.
func (d *Doc) contentWidth() int {
	body := d.body()
	sp := body.Child("sectPr")
	if sp == nil {
		return 9070
	}
	w, _ := strconv.Atoi(sp.Child("pgSz").Attr("w"))
	l, _ := strconv.Atoi(sp.Child("pgMar").Attr("left"))
	r, _ := strconv.Atoi(sp.Child("pgMar").Attr("right"))
	if cw := w - l - r; cw > 1000 {
		return cw
	}
	return 9070
}
