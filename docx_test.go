package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io/ioutil"
	"path/filepath"
	"strings"
	"testing"
)

func testPNG(t *testing.T) string {
	img := image.NewRGBA(image.Rect(0, 0, 192, 96))
	for x := 0; x < 192; x++ {
		for y := 0; y < 96; y++ {
			img.Set(x, y, color.RGBA{40, 80, 160, 255})
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(b.Bytes())
}

func TestCreateReadRoundTrip(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "a.docx")
	specJSON := `{
	  "properties": {"title": "T"},
	  "styles": [{"name": "Important", "color": "C00000", "bold": true}],
	  "blocks": [
	    {"type": "heading", "level": 1, "text": "Titre"},
	    {"type": "paragraph", "runs": [{"text": "a "}, {"text": "gras", "bold": true}, {"text": " lien", "link": "https://x.org"}]},
	    {"type": "paragraph", "style": "Important", "text": "imp"},
	    {"type": "list", "ordered": true, "items": ["un", {"text": "deux", "level": 1}]},
	    {"type": "table", "header": true, "rows": [["A", "B"], [{"text": "fus", "colspan": 2}]]},
	    {"type": "image", "data": "` + testPNG(t) + `", "width": 4, "alt": "img"},
	    {"type": "paragraph", "text": "Bonjour {{NOM}} !"}
	  ]}`
	spec, err := parseSpec([]byte(specJSON))
	if err != nil {
		t.Fatal(err)
	}
	res, err := opCreate(out, spec, "", dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Warnings) > 0 {
		t.Fatalf("unexpected warnings: %v", res.Warnings)
	}
	js, err := opRead(out, "json", filepath.Join(dir, "img"), false)
	if err != nil {
		t.Fatal(err)
	}
	var rr ReadResult
	if err := json.Unmarshal([]byte(js), &rr); err != nil {
		t.Fatal(err)
	}
	types := []string{}
	for _, b := range rr.Blocks {
		types = append(types, b.Type)
	}
	want := "heading,paragraph,paragraph,list,table,image,paragraph"
	if got := strings.Join(types, ","); got != want {
		t.Fatalf("block types = %s, want %s", got, want)
	}
	if rr.Blocks[0].Level != 1 || rr.Blocks[0].Text != "Titre" {
		t.Errorf("heading: %+v", rr.Blocks[0])
	}
	if p := rr.Blocks[1]; len(p.Runs) != 3 || !p.Runs[1].Bold || p.Runs[2].Link != "https://x.org" {
		t.Errorf("runs: %+v", p.Runs)
	}
	if rr.Blocks[2].StyleName != "Important" {
		t.Errorf("custom style: %+v", rr.Blocks[2])
	}
	if l := rr.Blocks[3]; !l.Ordered || len(l.Items) != 2 || l.Items[1].Level != 1 {
		t.Errorf("list: %+v", l)
	}
	if tb := rr.Blocks[4]; !tb.Header || tb.Rows[1][0].Colspan != 2 || tb.Rows[0][1].Text != "B" {
		t.Errorf("table: %+v", tb)
	}
	if im := rr.Blocks[5]; im.Width != 4 || im.Height != 2 || im.Alt != "img" || !fileExists(im.Path) {
		t.Errorf("image: %+v", im)
	}

	// replace + append + delete
	if r, err := opReplace(out, "", [][2]string{{"{{NOM}}", "Alice"}}); err != nil || *r.Replacements != 1 {
		t.Fatalf("replace: %v %v", r, err)
	}
	add, _ := parseSpec([]byte(`[{"type":"paragraph","text":"inséré"}]`))
	if _, err := opAppend(out, "", add, "Titre", "", dir); err != nil {
		t.Fatal(err)
	}
	md, _ := opRead(out, "markdown", "", false)
	if !strings.Contains(md, "Bonjour Alice !") || !strings.Contains(md, "# Titre\n\ninséré") {
		t.Errorf("markdown after edit:\n%s", md)
	}
	if r, err := opDelete(out, "", "inséré", false); err != nil || *r.Deleted != 1 {
		t.Fatalf("delete: %v %v", r, err)
	}
}

func TestReplaceAcrossRuns(t *testing.T) {
	nodes := mustFragment(`<w:p><w:r><w:t>Hello {{</w:t></w:r><w:r><w:rPr><w:b/></w:rPr><w:t>NA</w:t></w:r><w:r><w:t>ME}} and {{NAME}}</w:t></w:r></w:p>`)
	if n := replaceInParagraph(nodes[0], "{{NAME}}", "Bob"); n != 2 {
		t.Fatalf("replacements = %d", n)
	}
	if got := nodes[0].InnerText(); got != "Hello Bob and Bob" {
		t.Fatalf("got %q", got)
	}
}

func TestTemplateKeepsStyles(t *testing.T) {
	dir := t.TempDir()
	tpl := filepath.Join(dir, "tpl.docx")
	spec, _ := parseSpec([]byte(`{"styles":[{"name":"Maison","font":"Georgia"}],"blocks":[{"type":"paragraph","text":"old"}]}`))
	if _, err := opCreate(tpl, spec, "", dir); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "new.docx")
	spec2, _ := parseSpec([]byte(`[{"type":"paragraph","style":"maison","text":"new"}]`))
	res, err := opCreate(out, spec2, tpl, dir)
	if err != nil || len(res.Warnings) > 0 {
		t.Fatalf("%v %v", err, res)
	}
	txt, _ := opRead(out, "text", "", false)
	if strings.TrimSpace(txt) != "new" {
		t.Errorf("template body not cleared: %q", txt)
	}
}

func TestLegacyDocRejected(t *testing.T) {
	p := filepath.Join(t.TempDir(), "x.doc")
	ioutil.WriteFile(p, []byte{0xD0, 0xCF, 0x11, 0xE0, 0xA1, 0xB1, 0x1A, 0xE1, 0, 0}, 0o644)
	if _, err := loadDoc(p); err == nil || !strings.Contains(err.Error(), "legacy") {
		t.Fatalf("expected legacy error, got %v", err)
	}
}
