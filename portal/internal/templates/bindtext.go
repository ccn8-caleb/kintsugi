package templates

import (
	"fmt"
	"strconv"
	"strings"
	"text/template/parse"
)

// bindText returns a block's text with its parameters replaced by what they
// are bound to: a fixed value (or the default) is filled in, and a binding to
// template parameters ("{{% .app %}}") becomes a placeholder for them. Parts
// that depend only on fixed values ({{% if .versioning %}}) are decided here.
// problems maps parameter names to messages.
func bindText(b Block, body string, bind map[string]string) (text string, problems map[string]string, err error) {
	b2 := binder{values: map[string]parse.Node{}, raw: map[string]string{}}
	problems = map[string]string{}
	fixed := map[string]any{}
	for _, name := range sortedKeys(bind) {
		if _, known := b.Params.Properties[name]; !known {
			problems[name] = "unknown parameter"
			continue
		}
		if !strings.Contains(bind[name], leftDelim) {
			fixed[name] = bind[name]
			continue
		}
		node, err := bindingNode(bind[name])
		if err != nil {
			problems[name] = err.Error()
			continue
		}
		b2.values[name], b2.raw[name] = node, bind[name]
	}
	// Defaults and checks, for what isn't left to the template's own parameters.
	schema := Schema{Properties: map[string]Param{}}
	for name, p := range b.Params.Properties {
		if _, open := b2.values[name]; !open {
			schema.Properties[name] = p
		}
	}
	for _, r := range b.Params.Required {
		if _, ok := schema.Properties[r]; ok {
			schema.Required = append(schema.Required, r)
		}
	}
	resolved, errs := Resolve(schema, fixed)
	for name, msg := range errs {
		if problems[name] == "" {
			problems[name] = msg
		}
	}
	if len(problems) > 0 {
		return "", problems, nil
	}
	for name, v := range resolved {
		b2.values[name] = literalNode(v)
	}

	tmpl, err := renderTextParseOnly(b.Slug, body)
	if err != nil {
		return "", nil, err
	}
	if tmpl.Tree == nil {
		return "", nil, nil
	}
	if err := b2.list(tmpl.Root, false); err != nil {
		return "", nil, err
	}
	return b2.out.String(), nil, nil
}

func literalNode(v any) parse.Node {
	switch v := v.(type) {
	case bool:
		return &parse.BoolNode{NodeType: parse.NodeBool, True: v}
	case int64:
		return &parse.NumberNode{NodeType: parse.NodeNumber, Text: strconv.FormatInt(v, 10)}
	case float64:
		return &parse.NumberNode{NodeType: parse.NodeNumber, Text: strconv.FormatFloat(v, 'f', -1, 64)}
	}
	s := fmt.Sprint(v)
	return &parse.StringNode{NodeType: parse.NodeString, Quoted: strconv.Quote(s), Text: s}
}

// bindingNode turns a binding into an argument: "{{% .app %}}" is .app, and
// "{{% .app %}}-db" is (printf "%v-db" .app).
func bindingNode(binding string) (parse.Node, error) {
	tmpl, err := renderTextParseOnly("setting", binding)
	if err != nil {
		return nil, err
	}
	var format strings.Builder
	var args []parse.Node
	for _, n := range tmpl.Root.Nodes {
		switch n := n.(type) {
		case *parse.TextNode:
			format.WriteString(strings.ReplaceAll(string(n.Text), "%", "%%"))
		case *parse.ActionNode:
			if len(n.Pipe.Decl) > 0 {
				return nil, fmt.Errorf("can't set variables")
			}
			format.WriteString("%v")
			args = append(args, unwrap(n.Pipe))
		default:
			return nil, fmt.Errorf("can only use inputs, not conditions")
		}
	}
	if len(args) == 1 && format.String() == "%v" {
		return args[0], nil
	}
	cmd := &parse.CommandNode{NodeType: parse.NodeCommand, Args: append([]parse.Node{
		parse.NewIdentifier("printf"),
		&parse.StringNode{NodeType: parse.NodeString, Quoted: strconv.Quote(format.String()), Text: format.String()},
	}, args...)}
	return &parse.PipeNode{NodeType: parse.NodePipe, Cmds: []*parse.CommandNode{cmd}}, nil
}

// unwrap returns a pipeline's only operand, or the pipeline.
func unwrap(p *parse.PipeNode) parse.Node {
	if len(p.Cmds) == 1 && len(p.Cmds[0].Args) == 1 && len(p.Decl) == 0 {
		return p.Cmds[0].Args[0]
	}
	return p
}

type binder struct {
	values map[string]parse.Node
	raw    map[string]string // bindings as written
	out    strings.Builder
}

// list writes the nodes. scoped is set inside range and with, where .x isn't a parameter.
func (b *binder) list(l *parse.ListNode, scoped bool) error {
	if l == nil {
		return nil
	}
	for _, n := range l.Nodes {
		switch n := n.(type) {
		case *parse.TextNode:
			b.out.Write(n.Text)
		case *parse.CommentNode:
		case *parse.ActionNode:
			// The parameter on its own: its binding as written reads best.
			if f, ok := unwrap(n.Pipe).(*parse.FieldNode); ok && !scoped && len(f.Ident) == 1 && b.raw[f.Ident[0]] != "" {
				b.out.WriteString(b.raw[f.Ident[0]])
				continue
			}
			if err := b.pipe(n.Pipe, scoped); err != nil {
				return err
			}
			if !isFixed(n.Pipe) {
				b.out.WriteString(leftDelim + " " + n.Pipe.String() + " " + rightDelim)
				continue
			}
			text, err := renderText("block", leftDelim+" "+n.Pipe.String()+" "+rightDelim, nil)
			if err != nil {
				return err
			}
			b.out.WriteString(text)
		case *parse.IfNode:
			if err := b.pipe(n.Pipe, scoped); err != nil {
				return err
			}
			if isFixed(n.Pipe) {
				yes, err := renderText("block", leftDelim+" if "+n.Pipe.String()+" "+rightDelim+"y"+leftDelim+" end "+rightDelim, nil)
				if err != nil {
					return err
				}
				branch := n.ElseList
				if yes == "y" {
					branch = n.List
				}
				if err := b.list(branch, scoped); err != nil {
					return err
				}
				continue
			}
			if err := b.branch("if", &n.BranchNode, scoped, scoped); err != nil {
				return err
			}
		case *parse.WithNode:
			if err := b.pipe(n.Pipe, scoped); err != nil {
				return err
			}
			if err := b.branch("with", &n.BranchNode, true, scoped); err != nil {
				return err
			}
		case *parse.RangeNode:
			if err := b.pipe(n.Pipe, scoped); err != nil {
				return err
			}
			if err := b.branch("range", &n.BranchNode, true, scoped); err != nil {
				return err
			}
		default:
			return fmt.Errorf("the block uses %q, which can't be added as text", n.String())
		}
	}
	return nil
}

func (b *binder) branch(word string, n *parse.BranchNode, inner, scoped bool) error {
	b.control(word + " " + n.Pipe.String())
	if err := b.list(n.List, inner); err != nil {
		return err
	}
	if n.ElseList != nil {
		b.control("else")
		if err := b.list(n.ElseList, scoped); err != nil {
			return err
		}
	}
	b.control("end")
	return nil
}

// control writes an action that decides what's included on a line of its own.
// Parsing dropped the spaces it trims, so the line break is trimmed again.
func (b *binder) control(action string) {
	s := b.out.String()
	if last := s[strings.LastIndexByte(s, '\n')+1:]; strings.TrimSpace(last) != "" {
		b.out.WriteString("\n" + leftDelim + "- " + action + " " + rightDelim)
		return
	}
	b.out.WriteString(leftDelim + " " + action + " " + rightDelim)
}

// pipe replaces the parameters in a pipeline by what they're bound to.
func (b *binder) pipe(p *parse.PipeNode, scoped bool) error {
	for _, cmd := range p.Cmds {
		for i, arg := range cmd.Args {
			name := ""
			switch arg := arg.(type) {
			case *parse.FieldNode:
				if !scoped && len(arg.Ident) == 1 {
					name = arg.Ident[0]
				}
			case *parse.VariableNode:
				if len(arg.Ident) == 2 && arg.Ident[0] == "$" {
					name = arg.Ident[1]
				}
			case *parse.PipeNode:
				if err := b.pipe(arg, scoped); err != nil {
					return err
				}
			}
			if name == "" {
				continue
			}
			value, ok := b.values[name]
			if !ok {
				return fmt.Errorf("%s has no value", name)
			}
			if f, isField := value.(*parse.FieldNode); isField && scoped {
				value = &parse.VariableNode{NodeType: parse.NodeVariable, Ident: append([]string{"$"}, f.Ident...)}
			}
			cmd.Args[i] = value
		}
	}
	// {{% (.app) %}} reads better without the parentheses.
	if len(p.Cmds) == 1 && len(p.Cmds[0].Args) == 1 {
		if inner, ok := p.Cmds[0].Args[0].(*parse.PipeNode); ok && len(p.Decl) == 0 {
			*p = *inner
		}
	}
	return nil
}

// isFixed reports whether a pipeline uses nothing but fixed values.
func isFixed(n parse.Node) bool {
	switch n := n.(type) {
	case *parse.PipeNode:
		if len(n.Decl) > 0 {
			return false
		}
		for _, cmd := range n.Cmds {
			for _, arg := range cmd.Args {
				if !isFixed(arg) {
					return false
				}
			}
		}
		return true
	case *parse.StringNode, *parse.NumberNode, *parse.BoolNode, *parse.IdentifierNode:
		return true
	}
	return false
}
