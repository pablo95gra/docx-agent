package main

// Minimal XML tree that preserves namespace prefixes verbatim, so that
// OOXML parts can be modified and written back without being altered.

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"strings"
)

const (
	kindDoc = iota
	kindElem
	kindText
	kindProc
	kindComment
	kindDirective
)

type Node struct {
	Kind     int
	Name     string // qualified name as written, e.g. "w:p"
	Attrs    []xml.Attr
	Children []*Node
	Text     string
	Parent   *Node
}

func qname(n xml.Name) string {
	if n.Space != "" {
		return n.Space + ":" + n.Local
	}
	return n.Local
}

func localName(s string) string {
	if i := strings.LastIndexByte(s, ':'); i >= 0 {
		return s[i+1:]
	}
	return s
}

func parseXML(data []byte) (*Node, error) {
	d := xml.NewDecoder(bytes.NewReader(data))
	root := &Node{Kind: kindDoc}
	cur := root
	for {
		tok, err := d.RawToken()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			n := &Node{Kind: kindElem, Name: qname(t.Name), Parent: cur}
			n.Attrs = append([]xml.Attr(nil), t.Attr...)
			cur.Children = append(cur.Children, n)
			cur = n
		case xml.EndElement:
			if cur.Parent == nil {
				return nil, fmt.Errorf("unbalanced XML end element %s", qname(t.Name))
			}
			cur = cur.Parent
		case xml.CharData:
			cur.Children = append(cur.Children, &Node{Kind: kindText, Text: string(t), Parent: cur})
		case xml.ProcInst:
			cur.Children = append(cur.Children, &Node{Kind: kindProc, Name: t.Target, Text: string(t.Inst), Parent: cur})
		case xml.Comment:
			cur.Children = append(cur.Children, &Node{Kind: kindComment, Text: string(t), Parent: cur})
		case xml.Directive:
			cur.Children = append(cur.Children, &Node{Kind: kindDirective, Text: string(t), Parent: cur})
		}
	}
	return root, nil
}

// parseFragment parses a sequence of elements (no namespace declarations needed).
func parseFragment(s string) ([]*Node, error) {
	root, err := parseXML([]byte("<frag>" + s + "</frag>"))
	if err != nil {
		return nil, fmt.Errorf("internal XML error: %v", err)
	}
	frag := root.Children[0]
	var out []*Node
	for _, c := range frag.Children {
		if c.Kind == kindElem {
			out = append(out, c)
		}
	}
	return out, nil
}

func mustFragment(s string) []*Node {
	n, err := parseFragment(s)
	if err != nil {
		panic(err)
	}
	return n
}

var textEscaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")
var attrEscaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "\n", "&#xA;", "\r", "&#xD;", "\t", "&#x9;")

func esc(s string) string  { return attrEscaper.Replace(s) }
func escT(s string) string { return textEscaper.Replace(s) }

func (n *Node) write(b *bytes.Buffer) {
	switch n.Kind {
	case kindDoc:
		for _, c := range n.Children {
			c.write(b)
		}
	case kindProc:
		b.WriteString("<?" + n.Name + " " + n.Text + "?>")
	case kindText:
		b.WriteString(textEscaper.Replace(n.Text))
	case kindComment:
		b.WriteString("<!--" + n.Text + "-->")
	case kindDirective:
		b.WriteString("<!" + n.Text + ">")
	case kindElem:
		b.WriteString("<" + n.Name)
		for _, a := range n.Attrs {
			b.WriteString(" " + qname(a.Name) + `="` + attrEscaper.Replace(a.Value) + `"`)
		}
		if len(n.Children) == 0 {
			b.WriteString("/>")
			return
		}
		b.WriteString(">")
		for _, c := range n.Children {
			c.write(b)
		}
		b.WriteString("</" + n.Name + ">")
	}
}

func (n *Node) Bytes() []byte {
	var b bytes.Buffer
	if n.Kind == kindDoc && (len(n.Children) == 0 || n.Children[0].Kind != kindProc) {
		b.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n")
	}
	n.write(&b)
	return b.Bytes()
}

func (n *Node) Local() string { return localName(n.Name) }

// Root returns the document element of a parsed document.
func (n *Node) Root() *Node {
	for _, c := range n.Children {
		if c.Kind == kindElem {
			return c
		}
	}
	return nil
}

func (n *Node) Child(local string) *Node {
	if n == nil {
		return nil
	}
	for _, c := range n.Children {
		if c.Kind == kindElem && c.Local() == local {
			return c
		}
	}
	return nil
}

func (n *Node) ChildrenNamed(local string) []*Node {
	var out []*Node
	if n == nil {
		return out
	}
	for _, c := range n.Children {
		if c.Kind == kindElem && c.Local() == local {
			out = append(out, c)
		}
	}
	return out
}

func (n *Node) Elems() []*Node {
	var out []*Node
	for _, c := range n.Children {
		if c.Kind == kindElem {
			out = append(out, c)
		}
	}
	return out
}

// FindAll returns all descendants with the given local name (depth first).
func (n *Node) FindAll(local string) []*Node {
	var out []*Node
	var walk func(*Node)
	walk = func(x *Node) {
		for _, c := range x.Children {
			if c.Kind == kindElem {
				if c.Local() == local {
					out = append(out, c)
				}
				walk(c)
			}
		}
	}
	if n != nil {
		walk(n)
	}
	return out
}

func (n *Node) Find(local string) *Node {
	all := n.FindAll(local)
	if len(all) == 0 {
		return nil
	}
	return all[0]
}

// Attr returns the value of the attribute with the given local name (prefix ignored).
func (n *Node) Attr(local string) string {
	if n == nil {
		return ""
	}
	for _, a := range n.Attrs {
		if a.Name.Local == local && a.Name.Space != "xmlns" {
			return a.Value
		}
	}
	return ""
}

func (n *Node) HasAttr(local string) bool {
	if n == nil {
		return false
	}
	for _, a := range n.Attrs {
		if a.Name.Local == local && a.Name.Space != "xmlns" {
			return true
		}
	}
	return false
}

// SetAttr sets an attribute by full qualified name ("w:val", "Id"...).
func (n *Node) SetAttr(qualified, value string) {
	sp, loc := "", qualified
	if i := strings.IndexByte(qualified, ':'); i >= 0 {
		sp, loc = qualified[:i], qualified[i+1:]
	}
	for i, a := range n.Attrs {
		if a.Name.Space == sp && a.Name.Local == loc {
			n.Attrs[i].Value = value
			return
		}
	}
	n.Attrs = append(n.Attrs, xml.Attr{Name: xml.Name{Space: sp, Local: loc}, Value: value})
}

func (n *Node) Val() string { return n.Attr("val") }

func (n *Node) Append(children ...*Node) {
	for _, c := range children {
		c.Parent = n
		n.Children = append(n.Children, c)
	}
}

func (n *Node) InsertAt(idx int, children ...*Node) {
	for _, c := range children {
		c.Parent = n
	}
	rest := append([]*Node(nil), n.Children[idx:]...)
	n.Children = append(append(n.Children[:idx], children...), rest...)
}

func (n *Node) IndexOf(child *Node) int {
	for i, c := range n.Children {
		if c == child {
			return i
		}
	}
	return -1
}

func (n *Node) Remove(child *Node) {
	if i := n.IndexOf(child); i >= 0 {
		n.Children = append(n.Children[:i], n.Children[i+1:]...)
	}
}

// InnerText concatenates all text nodes below n.
func (n *Node) InnerText() string {
	var b strings.Builder
	var walk func(*Node)
	walk = func(x *Node) {
		for _, c := range x.Children {
			if c.Kind == kindText {
				b.WriteString(c.Text)
			} else if c.Kind == kindElem {
				walk(c)
			}
		}
	}
	walk(n)
	return b.String()
}

func (n *Node) SetText(s string) {
	n.Children = []*Node{{Kind: kindText, Text: s, Parent: n}}
}

// ensureNS declares xmlns:prefix on the element if it is not declared yet.
func (n *Node) ensureNS(prefix, uri string) {
	for _, a := range n.Attrs {
		if a.Name.Space == "xmlns" && a.Name.Local == prefix {
			return
		}
	}
	n.Attrs = append(n.Attrs, xml.Attr{Name: xml.Name{Space: "xmlns", Local: prefix}, Value: uri})
}
