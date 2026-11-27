package main

import (
	"encoding/json"
	"strings"
)

// Spec is the JSON document description used to create or append content.
// The output of "read" uses the same structures, so a read result can be
// edited and written back.
type Spec struct {
	Properties *Properties `json:"properties,omitempty"`
	Page       *PageSpec   `json:"page,omitempty"`
	Styles     []StyleSpec `json:"styles,omitempty"`
	Blocks     []Block     `json:"blocks"`

	// Fields produced by "read", accepted and ignored so a read result can be written back.
	File     string   `json:"file,omitempty"`
	Headers  []string `json:"headers,omitempty"`
	Footers  []string `json:"footers,omitempty"`
	Warnings []string `json:"warnings,omitempty"`

	warnings []string
}

type Properties struct {
	Title   string `json:"title,omitempty"`
	Author  string `json:"author,omitempty"`
	Subject string `json:"subject,omitempty"`
}

type PageSpec struct {
	Size        string   `json:"size,omitempty"`        // A4 (default), A3, A5, Letter, Legal
	Orientation string   `json:"orientation,omitempty"` // portrait (default) | landscape
	Margin      *float64 `json:"margin,omitempty"`      // cm, all sides (default 2.5)
}

type StyleSpec struct {
	ID          string   `json:"id,omitempty"`
	Name        string   `json:"name"`
	Type        string   `json:"type,omitempty"` // paragraph (default) | character | table
	BasedOn     string   `json:"basedOn,omitempty"`
	Next        string   `json:"next,omitempty"`
	Font        string   `json:"font,omitempty"`
	Size        float64  `json:"size,omitempty"` // pt
	Color       string   `json:"color,omitempty"`
	Bold        bool     `json:"bold,omitempty"`
	Italic      bool     `json:"italic,omitempty"`
	Underline   bool     `json:"underline,omitempty"`
	Align       string   `json:"align,omitempty"`
	SpaceBefore *float64 `json:"spaceBefore,omitempty"` // pt
	SpaceAfter  *float64 `json:"spaceAfter,omitempty"`  // pt
	LineSpacing float64  `json:"lineSpacing,omitempty"` // multiple, e.g. 1.15
	Indent      float64  `json:"indent,omitempty"`      // cm
	Shading     string   `json:"shading,omitempty"`     // background hex color
	Borders     bool     `json:"borders,omitempty"`     // table styles: single borders
	KeepNext    bool     `json:"keepNext,omitempty"`
}

type Run struct {
	Text        string  `json:"text,omitempty"`
	Bold        bool    `json:"bold,omitempty"`
	Italic      bool    `json:"italic,omitempty"`
	Underline   bool    `json:"underline,omitempty"`
	Strike      bool    `json:"strike,omitempty"`
	Superscript bool    `json:"superscript,omitempty"`
	Subscript   bool    `json:"subscript,omitempty"`
	Color       string  `json:"color,omitempty"`
	Size        float64 `json:"size,omitempty"`
	Font        string  `json:"font,omitempty"`
	Highlight   string  `json:"highlight,omitempty"`
	Style       string  `json:"style,omitempty"` // character style
	Link        string  `json:"link,omitempty"`
	Image       *Block  `json:"image,omitempty"` // inline image (image fields of Block)
}

func (r Run) hasFormat() bool {
	return r.Bold || r.Italic || r.Underline || r.Strike || r.Superscript || r.Subscript ||
		r.Color != "" || r.Size != 0 || r.Font != "" || r.Highlight != "" || r.Style != "" ||
		r.Link != "" || r.Image != nil
}

func (r Run) sameFormat(o Run) bool {
	r.Text, o.Text = "", ""
	if r.Image != nil || o.Image != nil {
		return false
	}
	return r == o
}

type Block struct {
	Type string `json:"type"` // paragraph | heading | list | table | image | pagebreak

	// paragraph / heading
	Text        string   `json:"text,omitempty"`
	Runs        []Run    `json:"runs,omitempty"`
	Style       string   `json:"style,omitempty"`
	StyleName   string   `json:"styleName,omitempty"` // informational (read)
	Level       int      `json:"level,omitempty"`
	Align       string   `json:"align,omitempty"` // left | center | right | justify
	SpaceBefore *float64 `json:"spaceBefore,omitempty"`
	SpaceAfter  *float64 `json:"spaceAfter,omitempty"`
	Indent      float64  `json:"indent,omitempty"`
	KeepNext    bool     `json:"keepNext,omitempty"`
	Shading     string   `json:"shading,omitempty"`
	// default run formatting applied to "text"
	Bold   bool    `json:"bold,omitempty"`
	Italic bool    `json:"italic,omitempty"`
	Color  string  `json:"color,omitempty"`
	Size   float64 `json:"size,omitempty"`
	Font   string  `json:"font,omitempty"`

	// list
	Ordered bool       `json:"ordered,omitempty"`
	Items   []ListItem `json:"items,omitempty"`

	// table
	Rows          [][]Cell  `json:"rows,omitempty"`
	Header        bool      `json:"header,omitempty"`
	HeaderShading string    `json:"headerShading,omitempty"`
	Widths        []float64 `json:"widths,omitempty"` // cm

	// image
	Path    string  `json:"path,omitempty"`
	Data    string  `json:"data,omitempty"`   // base64 (or data: URI)
	Width   float64 `json:"width,omitempty"`  // cm
	Height  float64 `json:"height,omitempty"` // cm
	Alt     string  `json:"alt,omitempty"`
	Caption string  `json:"caption,omitempty"`
	Media   string  `json:"media,omitempty"` // informational (read): part name in the package

	// ID is the index of a top-level block in a read result, used to target edits.
	ID *int `json:"id,omitempty"`

	nodes []*Node // source XML nodes (read only)
}

type ListItem struct {
	Text  string `json:"text,omitempty"`
	Runs  []Run  `json:"runs,omitempty"`
	Level int    `json:"level,omitempty"`
}

func (li *ListItem) UnmarshalJSON(b []byte) error {
	if s := strings.TrimSpace(string(b)); strings.HasPrefix(s, `"`) {
		return json.Unmarshal(b, &li.Text)
	}
	type alias ListItem
	return json.Unmarshal(b, (*alias)(li))
}

func (li ListItem) MarshalJSON() ([]byte, error) {
	if li.Level == 0 && len(li.Runs) == 0 {
		return json.Marshal(li.Text)
	}
	type alias ListItem
	return json.Marshal(alias(li))
}

type Cell struct {
	Text    string  `json:"text,omitempty"`
	Runs    []Run   `json:"runs,omitempty"`
	Blocks  []Block `json:"blocks,omitempty"`
	Bold    bool    `json:"bold,omitempty"`
	Italic  bool    `json:"italic,omitempty"`
	Color   string  `json:"color,omitempty"`
	Shading string  `json:"shading,omitempty"`
	Align   string  `json:"align,omitempty"`
	VAlign  string  `json:"valign,omitempty"` // top | center | bottom
	Colspan int     `json:"colspan,omitempty"`
	Vmerge  string  `json:"vmerge,omitempty"` // restart | continue
}

func (c *Cell) UnmarshalJSON(b []byte) error {
	s := strings.TrimSpace(string(b))
	if strings.HasPrefix(s, `"`) {
		return json.Unmarshal(b, &c.Text)
	}
	if s == "null" {
		return nil
	}
	if !strings.HasPrefix(s, "{") { // numbers, booleans
		c.Text = s
		return nil
	}
	type alias Cell
	return json.Unmarshal(b, (*alias)(c))
}

func (c Cell) MarshalJSON() ([]byte, error) {
	if len(c.Runs) == 0 && len(c.Blocks) == 0 && !c.Bold && !c.Italic && c.Color == "" &&
		c.Shading == "" && c.Align == "" && c.VAlign == "" && c.Colspan <= 1 && c.Vmerge == "" {
		return json.Marshal(c.Text)
	}
	type alias Cell
	return json.Marshal(alias(c))
}

type StyleInfo struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Type    string `json:"type"`
	BasedOn string `json:"basedOn,omitempty"`
	Default bool   `json:"default,omitempty"`
	Custom  bool   `json:"custom,omitempty"`
}

type ReadResult struct {
	File       string      `json:"file"`
	Properties *Properties `json:"properties,omitempty"`
	Blocks     []Block     `json:"blocks"`
	Headers    []string    `json:"headers,omitempty"`
	Footers    []string    `json:"footers,omitempty"`
	Styles     []StyleInfo `json:"styles,omitempty"`
	Comments   []Comment   `json:"comments,omitempty"`
	// TrackedChanges counts pending tracked insertions/deletions (the text shown
	// in blocks is the document as if all changes were accepted).
	TrackedChanges int      `json:"trackedChanges,omitempty"`
	Warnings       []string `json:"warnings,omitempty"`
}

type Comment struct {
	ID     string `json:"id"`
	Author string `json:"author,omitempty"`
	Date   string `json:"date,omitempty"`
	Text   string `json:"text"`
}
