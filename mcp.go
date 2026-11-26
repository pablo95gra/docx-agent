package main

// Minimal Model Context Protocol server (JSON-RPC 2.0 over stdio, one message per line).

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

type rpcMsg struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcErr struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func obj(props map[string]any, required ...string) map[string]any {
	m := map[string]any{"type": "object", "properties": props}
	if len(required) > 0 {
		m["required"] = required
	}
	return m
}

func str(desc string) map[string]any { return map[string]any{"type": "string", "description": desc} }

var documentSchema = map[string]any{
	"type":        "object",
	"description": "Document spec: {properties?, page?, styles?, blocks:[...]}. See the docx_schema tool for the full format.",
	"properties": map[string]any{
		"blocks": map[string]any{"type": "array", "items": map[string]any{"type": "object"},
			"description": "Blocks: heading, title, paragraph, list, table, image, pagebreak."},
		"styles":     map[string]any{"type": "array", "items": map[string]any{"type": "object"}, "description": "Custom style definitions."},
		"properties": map[string]any{"type": "object", "description": "{title, author, subject}"},
		"page":       map[string]any{"type": "object", "description": "{size, orientation, margin} (create only)"},
	},
	"required": []string{"blocks"},
}

func mcpTools() []map[string]any {
	return []map[string]any{
		{"name": "docx_read", "description": "Read a Word .docx file. Returns its content as structured JSON (headings, paragraphs with styles and run formatting, lists, tables, images), or as Markdown/plain text. The JSON uses the same format as docx_create, so it can be modified and written back.",
			"inputSchema": obj(map[string]any{
				"path":           str("Path of the .docx file"),
				"format":         map[string]any{"type": "string", "enum": []string{"json", "markdown", "text"}, "description": "Output format (default json)"},
				"images_dir":     str("Optional directory where embedded images are extracted (their paths are then returned)"),
				"include_styles": map[string]any{"type": "boolean", "description": "Also return the list of styles defined in the document"},
			}, "path")},
		{"name": "docx_list_styles", "description": "List the styles (id, name, type) available in a .docx file or template.",
			"inputSchema": obj(map[string]any{"path": str("Path of the .docx file")}, "path")},
		{"name": "docx_create", "description": "Create a new .docx file from a JSON document spec, optionally using an existing .docx/.dotx as template (its styles, page setup, headers and footers are kept).\n\n" + schemaDoc,
			"inputSchema": obj(map[string]any{
				"path":     str("Output .docx path"),
				"document": documentSchema,
				"template": str("Optional .docx/.dotx template path"),
			}, "path", "document")},
		{"name": "docx_append", "description": "Insert content (same block format as docx_create) into an existing .docx: at the end by default, or after/before the first paragraph or table containing a given text. Existing content and formatting are preserved.",
			"inputSchema": obj(map[string]any{
				"path":     str("Existing .docx path"),
				"document": documentSchema,
				"after":    str("Insert after the first paragraph/table containing this text"),
				"before":   str("Insert before the first paragraph/table containing this text"),
				"output":   str("Optional output path (default: modify in place)"),
			}, "path", "document")},
		{"name": "docx_replace", "description": "Find and replace text in a .docx (body, tables, headers, footers, notes), keeping formatting, even when the text is split across runs. Ideal for filling templates with {{placeholders}}.",
			"inputSchema": obj(map[string]any{
				"path": str("Existing .docx path"),
				"replacements": map[string]any{"type": "array", "description": "List of {find, replace}",
					"items": obj(map[string]any{"find": str("Text to find"), "replace": str("Replacement text")}, "find", "replace")},
				"output": str("Optional output path (default: modify in place)"),
			}, "path", "replacements")},
		{"name": "docx_delete", "description": "Delete the first (or all) top-level paragraphs/tables containing a text.",
			"inputSchema": obj(map[string]any{
				"path":   str("Existing .docx path"),
				"text":   str("Text contained in the paragraph(s)/table(s) to delete"),
				"all":    map[string]any{"type": "boolean", "description": "Delete all matches (default: first only)"},
				"output": str("Optional output path (default: modify in place)"),
			}, "path", "text")},
		{"name": "docx_schema", "description": "Return the full documentation of the JSON document format.",
			"inputSchema": obj(map[string]any{})},
	}
}

func callTool(name string, raw json.RawMessage) (string, error) {
	var p struct {
		Path          string          `json:"path"`
		Format        string          `json:"format"`
		ImagesDir     string          `json:"images_dir"`
		IncludeStyles bool            `json:"include_styles"`
		Document      json.RawMessage `json:"document"`
		Template      string          `json:"template"`
		After         string          `json:"after"`
		Before        string          `json:"before"`
		Output        string          `json:"output"`
		Text          string          `json:"text"`
		All           bool            `json:"all"`
		Replacements  []struct {
			Find    string `json:"find"`
			Replace string `json:"replace"`
		} `json:"replacements"`
	}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &p); err != nil {
			return "", fmt.Errorf("invalid arguments: %v", err)
		}
	}
	spec := func() (*Spec, error) {
		doc := p.Document
		// some clients send the document as a JSON string
		var s string
		if json.Unmarshal(doc, &s) == nil {
			doc = json.RawMessage(s)
		}
		if len(doc) == 0 {
			return nil, fmt.Errorf("'document' is required")
		}
		return parseSpec(doc)
	}
	toJSON := func(v any, err error) (string, error) {
		if err != nil {
			return "", err
		}
		b, err := json.MarshalIndent(v, "", "  ")
		return string(b), err
	}
	switch name {
	case "docx_read":
		return opRead(p.Path, p.Format, p.ImagesDir, p.IncludeStyles)
	case "docx_list_styles":
		return toJSON(opStyles(p.Path))
	case "docx_create":
		s, err := spec()
		if err != nil {
			return "", err
		}
		return toJSON(opCreate(p.Path, s, p.Template, absDir("")))
	case "docx_append":
		s, err := spec()
		if err != nil {
			return "", err
		}
		return toJSON(opAppend(p.Path, p.Output, s, p.After, p.Before, absDir("")))
	case "docx_replace":
		var pairs [][2]string
		for _, r := range p.Replacements {
			pairs = append(pairs, [2]string{r.Find, r.Replace})
		}
		if len(pairs) == 0 {
			return "", fmt.Errorf("'replacements' is required")
		}
		return toJSON(opReplace(p.Path, p.Output, pairs))
	case "docx_delete":
		return toJSON(opDelete(p.Path, p.Output, p.Text, p.All))
	case "docx_schema":
		return schemaDoc, nil
	}
	return "", fmt.Errorf("unknown tool %q", name)
}

func runMCP(in io.Reader, out io.Writer) error {
	sc := bufio.NewScanner(in)
	sc.Buffer(make([]byte, 1024*1024), 512*1024*1024)
	w := bufio.NewWriter(out)
	send := func(id json.RawMessage, result any, e *rpcErr) {
		m := map[string]any{"jsonrpc": "2.0", "id": id}
		if e != nil {
			m["error"] = e
		} else {
			m["result"] = result
		}
		b, _ := json.Marshal(m)
		w.Write(b)
		w.WriteByte('\n')
		w.Flush()
	}
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var msg rpcMsg
		if err := json.Unmarshal([]byte(line), &msg); err != nil {
			send(json.RawMessage("null"), nil, &rpcErr{-32700, "parse error"})
			continue
		}
		isRequest := len(msg.ID) > 0 && string(msg.ID) != "null"
		switch msg.Method {
		case "initialize":
			var p struct {
				ProtocolVersion string `json:"protocolVersion"`
			}
			json.Unmarshal(msg.Params, &p)
			pv := p.ProtocolVersion
			if pv == "" {
				pv = "2025-06-18"
			}
			send(msg.ID, map[string]any{
				"protocolVersion": pv,
				"capabilities":    map[string]any{"tools": map[string]any{}},
				"serverInfo":      map[string]any{"name": "docx-agent", "version": version},
				"instructions":    "Tools to read and write Word .docx files. Use docx_read to inspect a document (format=markdown for a compact view), docx_create/docx_append with the JSON block format (see docx_schema), docx_replace to fill templates.",
			}, nil)
		case "ping":
			send(msg.ID, map[string]any{}, nil)
		case "tools/list":
			send(msg.ID, map[string]any{"tools": mcpTools()}, nil)
		case "tools/call":
			var p struct {
				Name      string          `json:"name"`
				Arguments json.RawMessage `json:"arguments"`
			}
			if err := json.Unmarshal(msg.Params, &p); err != nil {
				send(msg.ID, nil, &rpcErr{-32602, "invalid params"})
				continue
			}
			text, err := safeCall(p.Name, p.Arguments)
			isErr := false
			if err != nil {
				text, isErr = "Error: "+err.Error(), true
			}
			send(msg.ID, map[string]any{"content": []map[string]any{{"type": "text", "text": text}}, "isError": isErr}, nil)
		default:
			if isRequest {
				send(msg.ID, nil, &rpcErr{-32601, "method not found: " + msg.Method})
			}
		}
	}
	return sc.Err()
}

func safeCall(name string, args json.RawMessage) (s string, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("internal error: %v", r)
		}
	}()
	return callTool(name, args)
}
