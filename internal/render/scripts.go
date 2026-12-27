package render

import (
	"bytes"

	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

var scriptKind = ast.NewNodeKind("ScriptText")

type scriptText struct {
	ast.BaseInline
	Value []byte
	Sup   bool
}

func (n *scriptText) Kind() ast.NodeKind            { return scriptKind }
func (n *scriptText) Dump(source []byte, level int) { ast.DumpHelper(n, source, level, nil, nil) }

type scriptParser struct{}

func (scriptParser) Trigger() []byte { return []byte{'^', '~'} }
func (scriptParser) Parse(parent ast.Node, reader text.Reader, pc parser.Context) ast.Node {
	line, _ := reader.PeekLine()
	if len(line) < 4 || (line[0] != '^' && line[0] != '~') || line[1] != '{' {
		return nil
	}
	end := bytes.IndexByte(line[2:], '}')
	if end < 1 {
		return nil
	}
	value := append([]byte(nil), line[2:2+end]...)
	reader.Advance(end + 3)
	return &scriptText{Value: value, Sup: line[0] == '^'}
}

type scriptRenderer struct{}

func (scriptRenderer) RegisterFuncs(r renderer.NodeRendererFuncRegisterer) {
	r.Register(scriptKind, func(w util.BufWriter, source []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		n := node.(*scriptText)
		tag := "sub"
		if n.Sup {
			tag = "sup"
		}
		w.WriteString("<" + tag + ">")
		w.Write(util.EscapeHTML(n.Value))
		w.WriteString("</" + tag + ">")
		return ast.WalkSkipChildren, nil
	})
}
