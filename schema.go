package main

const schemaDoc = `DOCUMENT SPEC FORMAT (JSON) used by "create" and "append"
(the JSON produced by "read" uses the same structures and can be written back).

{
  "properties": {"title": "...", "author": "...", "subject": "..."},       (optional)
  "page": {"size": "A4|A3|A5|Letter|Legal", "orientation": "portrait|landscape",
           "margin": 2.5},                                                   (optional, cm; create only)
  "styles": [ StyleDef, ... ],                                               (optional custom styles)
  "blocks": [ Block, ... ]
}
A bare JSON array of blocks is also accepted.

BLOCK TYPES
  {"type":"heading", "text":"Introduction", "level":1}          level 1..9 -> "heading N" style
  {"type":"title", "text":"My report"}                          Title style
  {"type":"paragraph", "text":"Plain text\nnew line\ttab"}
  {"type":"paragraph", "style":"Quote", "align":"justify", "runs":[
       {"text":"bold ", "bold":true}, {"text":"italic", "italic":true},
       {"text":" red 14pt", "color":"FF0000", "size":14, "font":"Arial"},
       {"text":" link", "link":"https://example.com"} ]}
  {"type":"list", "ordered":false, "items":["one", "two", {"text":"sub item", "level":1}]}
  {"type":"table", "header":true, "style":"Table Grid", "widths":[4,8,4],
       "headerShading":"D9E2F3",
       "rows":[["Name","Description","Qty"],
               ["A", {"text":"bold cell","bold":true,"shading":"FFF2CC"}, "3"],
               [{"text":"spans 2 columns","colspan":2}, "x"]]}
  {"type":"image", "path":"chart.png", "width":12, "align":"center",
       "caption":"Figure 1 - Chart", "alt":"description"}      width/height in cm (ratio kept)
  {"type":"image", "data":"<base64 or data: URI>", "width":5}
  {"type":"pagebreak"}

PARAGRAPH / HEADING FIELDS
  text, runs[], style, align (left|center|right|justify), spaceBefore, spaceAfter (pt),
  indent (cm), keepNext, shading (hex background), and default run formatting applied
  to "text": bold, italic, color, size (pt), font.

RUN FIELDS
  text, bold, italic, underline, strike, superscript, subscript, color (hex or
  black/red/blue/...), size (pt), font, highlight (yellow, green, cyan...), style
  (character style), link (URL or "#bookmark"), image (an image block: inline image).

TABLE CELL: a string, or {text, runs, blocks (nested blocks, incl. tables), bold, italic,
  color, shading, align, valign (top|center|bottom), colspan, vmerge (restart|continue)}.

STYLES
  "style" accepts a style id or display name, case-insensitive ("Heading 1", "Heading1",
  "Titre 1", "Quote", "Caption", "List Paragraph", "Table Grid", "No Spacing", "Code").
  Styles of the document/template are used first; missing common styles are added
  automatically. Use the "styles" command to list a document's styles.

  StyleDef (custom style, added or replaced in the document):
  {"name":"Important", "type":"paragraph|character|table", "basedOn":"Normal",
   "font":"Arial", "size":12, "color":"C00000", "bold":true, "italic":false,
   "underline":false, "align":"center", "spaceBefore":6, "spaceAfter":6,
   "lineSpacing":1.15, "indent":1, "shading":"FFF2CC", "keepNext":false,
   "borders":true (table styles)}
`
