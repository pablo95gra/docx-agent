// docx-agent: a single, dependency-free binary letting AI agents read and write
// Word (.docx) documents with styles, tables and images.
package main

import (
	"encoding/json"
	"fmt"
	"io/ioutil"
	"os"
	"strconv"
	"strings"
)

var version = "dev"

const usage = `docx-agent %s - read and write Word (.docx) files, for humans and AI agents.

USAGE
  docx-agent read <file.docx> [--format json|markdown|text] [--ids] [--images-dir DIR] [--styles]
  docx-agent styles <file.docx>
  docx-agent create <out.docx> [--spec spec.json | --json '<json>' | stdin] [--template tpl.docx]
  docx-agent append <file.docx> [--spec ... | --json ... | stdin] [--after TEXT | --before TEXT] [-o out.docx]
  docx-agent edit <file.docx> [--spec edits.json | --json ... | stdin] [-o out.docx]
  docx-agent replace <file.docx> --find TEXT --replace TEXT [--find ... --replace ...] [-o out.docx]
  docx-agent delete <file.docx> --text TEXT [--all] [-o out.docx]
  docx-agent comment <file.docx> (--block ID | --match TEXT) --text COMMENT [--anchor TEXT] [-o out.docx]
  docx-agent schema            print the JSON document format
  docx-agent mcp               run as an MCP server (stdio) for AI agents
  docx-agent version

Commands that modify a document (append, edit, replace, delete) accept
  --track-changes   record changes as Word tracked changes (accept/reject in Word)
  --author NAME     author of tracked changes and comments (default "docx-agent")
Block ids for edit/comment are shown by: read --format markdown --ids (or "id" in JSON).

Results of write commands are printed as JSON: {"ok":true,"file":...,"warnings":[...]}.
Errors are printed as JSON on stdout ({"ok":false,"error":...}) with exit code 1.
`

type args struct {
	pos   []string
	flags map[string][]string
	bools map[string]bool
}

func parseArgs(in []string, valued map[string]bool) (*args, error) {
	a := &args{flags: map[string][]string{}, bools: map[string]bool{}}
	for i := 0; i < len(in); i++ {
		s := in[i]
		if s == "-" || !strings.HasPrefix(s, "-") {
			a.pos = append(a.pos, s)
			continue
		}
		name := strings.TrimLeft(s, "-")
		val, hasVal := "", false
		if k := strings.IndexByte(name, '='); k >= 0 {
			name, val, hasVal = name[:k], name[k+1:], true
		}
		if valued[name] {
			if !hasVal {
				if i+1 >= len(in) {
					return nil, fmt.Errorf("flag --%s requires a value", name)
				}
				i++
				val = in[i]
			}
			a.flags[name] = append(a.flags[name], val)
		} else {
			a.bools[name] = true
		}
	}
	return a, nil
}

func (a *args) get(names ...string) string {
	for _, n := range names {
		if v := a.flags[n]; len(v) > 0 {
			return v[len(v)-1]
		}
	}
	return ""
}

func fail(err error) {
	b, _ := json.Marshal(map[string]interface{}{"ok": false, "error": err.Error()})
	fmt.Println(string(b))
	os.Exit(1)
}

func printJSON(v interface{}) {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		fail(err)
	}
	fmt.Println(string(b))
}

func readInput(a *args) ([]byte, string, error) {
	var data []byte
	var err error
	baseDir := absDir("")
	switch {
	case a.get("json") != "":
		data = []byte(a.get("json"))
	case a.get("spec") != "" && a.get("spec") != "-":
		data, err = ioutil.ReadFile(a.get("spec"))
		baseDir = absDir(a.get("spec"))
	default:
		data, err = ioutil.ReadAll(os.Stdin)
	}
	if err != nil {
		return nil, "", err
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		return nil, "", fmt.Errorf("no JSON input given (use --spec FILE, --json '...' or stdin)")
	}
	return data, baseDir, nil
}

func readSpec(a *args) (*Spec, string, error) {
	data, baseDir, err := readInput(a)
	if err != nil {
		return nil, "", err
	}
	spec, err := parseSpec(data)
	return spec, baseDir, err
}

func revOpts(a *args) RevOpts {
	return RevOpts{Track: a.bools["track-changes"] || a.bools["track"], Author: a.get("author")}
}

func needPos(a *args, n int, what string) {
	if len(a.pos) < n {
		fail(fmt.Errorf("missing argument: %s", what))
	}
}

func main() {
	if len(os.Args) < 2 {
		fmt.Printf(usage, version)
		os.Exit(2)
	}
	cmd := os.Args[1]
	valued := map[string]bool{"format": true, "f": true, "images-dir": true, "spec": true, "json": true,
		"template": true, "t": true, "after": true, "before": true, "o": true, "output": true,
		"find": true, "replace": true, "text": true, "author": true, "block": true, "match": true, "anchor": true, "item": true}
	a, err := parseArgs(os.Args[2:], valued)
	if err != nil {
		fail(err)
	}
	switch cmd {
	case "read":
		needPos(a, 1, "file.docx")
		out, err := opRead(a.pos[0], a.get("format", "f"), a.get("images-dir"), a.bools["styles"], a.bools["ids"])
		if err != nil {
			fail(err)
		}
		fmt.Print(out)
		if !strings.HasSuffix(out, "\n") {
			fmt.Println()
		}
	case "styles":
		needPos(a, 1, "file.docx")
		st, err := opStyles(a.pos[0])
		if err != nil {
			fail(err)
		}
		printJSON(st)
	case "create":
		needPos(a, 1, "out.docx")
		spec, base, err := readSpec(a)
		if err != nil {
			fail(err)
		}
		res, err := opCreate(a.pos[0], spec, a.get("template", "t"), base)
		if err != nil {
			fail(err)
		}
		printJSON(res)
	case "append", "insert":
		needPos(a, 1, "file.docx")
		spec, base, err := readSpec(a)
		if err != nil {
			fail(err)
		}
		res, err := opAppend(a.pos[0], a.get("o", "output"), spec, a.get("after"), a.get("before"), base, revOpts(a))
		if err != nil {
			fail(err)
		}
		printJSON(res)
	case "replace":
		needPos(a, 1, "file.docx")
		finds, repls := a.flags["find"], a.flags["replace"]
		if len(finds) == 0 || len(finds) != len(repls) {
			fail(fmt.Errorf("give one --replace for each --find"))
		}
		var pairs [][2]string
		for i := range finds {
			pairs = append(pairs, [2]string{finds[i], repls[i]})
		}
		res, err := opReplace(a.pos[0], a.get("o", "output"), pairs, revOpts(a))
		if err != nil {
			fail(err)
		}
		printJSON(res)
	case "delete":
		needPos(a, 1, "file.docx")
		if a.get("text") == "" {
			fail(fmt.Errorf("--text is required"))
		}
		res, err := opDelete(a.pos[0], a.get("o", "output"), a.get("text"), a.bools["all"], revOpts(a))
		if err != nil {
			fail(err)
		}
		printJSON(res)
	case "edit":
		needPos(a, 1, "file.docx")
		data, base, err := readInput(a)
		if err != nil {
			fail(err)
		}
		spec, err := parseEditSpec(data)
		if err != nil {
			fail(err)
		}
		res, err := opEdit(a.pos[0], a.get("o", "output"), spec, revOpts(a), base)
		if err != nil {
			fail(err)
		}
		printJSON(res)
	case "comment":
		needPos(a, 1, "file.docx")
		text := a.get("text")
		if text == "" {
			fail(fmt.Errorf("--text (the comment) is required"))
		}
		e := Edit{Op: "comment", Text: &text, Match: a.get("match"), Anchor: a.get("anchor")}
		if s := a.get("block"); s != "" {
			n, err := strconv.Atoi(s)
			if err != nil {
				fail(fmt.Errorf("--block must be a number"))
			}
			e.Block = &n
		}
		if s := a.get("item"); s != "" {
			n, err := strconv.Atoi(s)
			if err != nil {
				fail(fmt.Errorf("--item must be a number"))
			}
			e.Item = &n
		}
		res, err := opEdit(a.pos[0], a.get("o", "output"), &EditSpec{Edits: []Edit{e}}, revOpts(a), absDir(""))
		if err != nil {
			fail(err)
		}
		printJSON(res)
	case "schema":
		fmt.Print(schemaDoc + "\nEDIT FORMAT (docx-agent edit FILE --spec edits.json [--track-changes] [--author NAME])\n" + editDoc + "\n")
	case "mcp":
		if err := runMCP(os.Stdin, os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	case "version", "--version", "-v":
		fmt.Println(version)
	case "help", "--help", "-h":
		fmt.Printf(usage, version)
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n\n", cmd)
		fmt.Printf(usage, version)
		os.Exit(2)
	}
}
