package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

type OpResult struct {
	OK           bool     `json:"ok"`
	File         string   `json:"file"`
	Replacements *int     `json:"replacements,omitempty"`
	Deleted      *int     `json:"deleted,omitempty"`
	Warnings     []string `json:"warnings,omitempty"`
}

func parseSpec(data []byte) (*Spec, error) {
	data = bytes.TrimSpace(data)
	var spec Spec
	if len(data) > 0 && data[0] == '[' { // bare list of blocks
		if err := json.Unmarshal(data, &spec.Blocks); err != nil {
			return nil, fmt.Errorf("invalid JSON blocks: %v", err)
		}
		return &spec, nil
	}
	if err := json.Unmarshal(data, &spec); err != nil {
		return nil, fmt.Errorf("invalid document spec: %v (run 'docx-agent schema' for the format)", err)
	}
	// Unknown fields are not fatal (a read result can be fed back) but are reported.
	var strict Spec
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&strict); err != nil {
		if len(spec.Blocks) == 0 && len(spec.Styles) == 0 {
			return nil, fmt.Errorf("%v: the content must be in \"blocks\", e.g. {\"blocks\":[{\"type\":\"paragraph\",\"text\":\"Hello\"}]} (run 'docx-agent schema' for the format)", err)
		}
		spec.warnings = append(spec.warnings, "ignored: "+err.Error())
	}
	return &spec, nil
}

func opRead(file, format, imagesDir string, withStyles bool) (string, error) {
	d, err := loadDoc(file)
	if err != nil {
		return "", err
	}
	res := readDoc(d, imagesDir)
	res.File = file
	cleanForOutput(res.Blocks)
	if withStyles {
		res.Styles = d.listStyles()
	}
	switch format {
	case "", "json":
		b, err := json.MarshalIndent(res, "", "  ")
		return string(b), err
	case "markdown", "md":
		return toMarkdown(res), nil
	case "text", "txt":
		return toText(res), nil
	}
	return "", fmt.Errorf("unknown format %q (json, markdown, text)", format)
}

func opStyles(file string) ([]StyleInfo, error) {
	d, err := loadDoc(file)
	if err != nil {
		return nil, err
	}
	return d.listStyles(), nil
}

func opCreate(out string, spec *Spec, template, baseDir string) (*OpResult, error) {
	if out == "" {
		return nil, fmt.Errorf("output path required")
	}
	d, err := createDoc(spec, template, baseDir)
	if err != nil {
		return nil, err
	}
	if err := d.save(out); err != nil {
		return nil, err
	}
	return &OpResult{OK: true, File: out, Warnings: append(spec.warnings, d.warnings...)}, nil
}

func opAppend(file, out string, spec *Spec, after, before, baseDir string) (*OpResult, error) {
	d, err := loadDoc(file)
	if err != nil {
		return nil, err
	}
	d.baseDir = baseDir
	var a, b *Node
	if after != "" {
		if a = d.findBodyChild(after); a == nil {
			return nil, fmt.Errorf("no paragraph or table containing %q", after)
		}
	}
	if before != "" {
		if b = d.findBodyChild(before); b == nil {
			return nil, fmt.Errorf("no paragraph or table containing %q", before)
		}
	}
	if spec.Properties != nil {
		d.setProperties(spec.Properties)
	}
	if err := d.insertBlocks(spec, a, b); err != nil {
		return nil, err
	}
	if out == "" {
		out = file
	}
	if err := d.save(out); err != nil {
		return nil, err
	}
	return &OpResult{OK: true, File: out, Warnings: append(spec.warnings, d.warnings...)}, nil
}

func opReplace(file, out string, pairs [][2]string) (*OpResult, error) {
	d, err := loadDoc(file)
	if err != nil {
		return nil, err
	}
	total := 0
	for _, p := range pairs {
		n, err := d.replaceText(p[0], p[1])
		if err != nil {
			return nil, err
		}
		if n == 0 {
			d.warn("text %q not found", p[0])
		}
		total += n
	}
	if out == "" {
		out = file
	}
	if err := d.save(out); err != nil {
		return nil, err
	}
	return &OpResult{OK: true, File: out, Replacements: &total, Warnings: d.warnings}, nil
}

func opDelete(file, out, text string, all bool) (*OpResult, error) {
	d, err := loadDoc(file)
	if err != nil {
		return nil, err
	}
	n := d.deleteBlocks(text, all)
	if n == 0 {
		d.warn("no paragraph or table containing %q", text)
	}
	if out == "" {
		out = file
	}
	if err := d.save(out); err != nil {
		return nil, err
	}
	return &OpResult{OK: true, File: out, Deleted: &n, Warnings: d.warnings}, nil
}

func absDir(p string) string {
	if p == "" || p == "-" {
		wd, _ := os.Getwd()
		return wd
	}
	a, err := filepath.Abs(filepath.Dir(p))
	if err != nil {
		return filepath.Dir(p)
	}
	return a
}
