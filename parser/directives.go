// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package parser

import (
	"fmt"

	"github.com/go-openapi/go-yaml/ast"
	yamlerrors "github.com/go-openapi/go-yaml/errors"
	"github.com/go-openapi/go-yaml/internal/scanner"
	"github.com/go-openapi/go-yaml/parser/internal/group"
)

// tagDirectiveLen counts the tokens of a "%TAG" line: the directive, the handle and the prefix.
const tagDirectiveLen = 3

func (p *Parser) parseDirective(ctx context, g *group.TokenGroup) (*ast.DirectiveNode, error) {
	// Section 6.8 puts a directive outside the node graph, so its name and arguments are not nodes of the document.
	// Keep the walk quiet here.
	// The caller passes the DirectiveNode, and a walk skips it.
	// In "%&AML 1.2" the scanner cuts "&AML" as an anchor, and parseScalarValue builds an anchor node from it,
	// which a walk would otherwise pass as the document's root.
	defer p.quiet()()

	directiveNameGroup := g.First().Group
	directive, err := p.parseDirectiveName(ctx.withGroup(p, directiveNameGroup))
	if err != nil {
		return nil, err
	}

	switch directiveNameOf(directive) {
	case "YAML":
		if g.Len() != 2 {
			return nil, yamlerrors.NewSyntax("the YAML directive takes one version number", g.First().RawToken())
		}
		valueTk := g.At(1)
		valueRawTk := valueTk.RawToken()
		value := valueRawTk.Value
		ver, exists := yamlVersionMap[value]
		if !exists {
			return nil, yamlerrors.NewSyntax(fmt.Sprintf("unknown YAML version %q", value), valueRawTk)
		}
		if p.yamlVersion != "" {
			return nil, yamlerrors.NewSyntax("a document takes at most one YAML directive", valueRawTk)
		}
		p.yamlVersion = ver

		// The scanner resolves plain scalars, and a schema applies from the next scalar it cuts.
		// The directive comes before the document's body, so the schema set here applies to the body,
		// and retypeAhead retypes the scalars already cut past the directive.
		p.scan.SetSchema(ver.Schema())
		p.retypeAhead(ver.Schema(), valueTk.Seq())

		versionNode, err := newStringNode(ctx, valueTk)
		if err != nil {
			return nil, err
		}
		directive.Values = append(directive.Values, versionNode)
	case "TAG":
		if g.Len() != tagDirectiveLen {
			return nil, yamlerrors.NewSyntax("the TAG directive takes a handle and a prefix", g.First().RawToken())
		}
		tagKey, err := newStringNode(ctx, g.At(1))
		if err != nil {
			return nil, err
		}
		tagValue, err := newStringNode(ctx, g.At(2))
		if err != nil {
			return nil, err
		}
		if why := scanner.CheckTagPrefix(tagValue.Value); why != "" {
			// "%TAG ! t|": the prefix takes URI characters only, and "|" is none.
			return nil, yamlerrors.NewSyntax(why, g.At(2).RawToken())
		}
		if p.tagHandles == nil {
			p.tagHandles = make(map[string]string)
		}
		if _, declared := p.tagHandles[tagKey.Value]; declared {
			// Section 6.8.2.2:
			// "It is an error to specify more than one '%TAG' directive for the same handle in the same document."
			// The "%YAML" case above applies the same rule to the version.
			return nil, yamlerrors.NewSyntax(
				fmt.Sprintf("tag handle %s has already been declared by a TAG directive", tagKey.Value),
				g.At(1).RawToken())
		}
		p.tagHandles[tagKey.Value] = tagValue.Value
		directive.Values = append(directive.Values, tagKey, tagValue)
	default:
		if g.Len() > 1 {
			for i := 1; i < g.Len(); i++ {
				tk := g.At(i)
				value, err := newStringNode(ctx, tk)
				if err != nil {
					return nil, err
				}
				directive.Values = append(directive.Values, value)
			}
		}
	}
	return directive, nil
}

// parseBareDirective parses a directive written with no parameters.
//
// A reserved directive may have none.
// "%YAML" takes a version, and "%TAG" a handle and a prefix, so parseBareDirective rejects both,
// as parseDirective rejects them with the wrong number of parameters.
func (p *Parser) parseBareDirective(ctx context) (*ast.DirectiveNode, error) {
	directive, err := p.parseDirectiveName(ctx)
	if err != nil {
		return nil, err
	}

	switch directiveNameOf(directive) {
	case "YAML":
		return nil, yamlerrors.NewSyntax("the YAML directive takes one version number", directive.GetToken())
	case "TAG":
		return nil, yamlerrors.NewSyntax("the TAG directive takes a handle and a prefix", directive.GetToken())
	default:
		return directive, nil
	}
}

// directiveNameOf returns the name written in a directive, "YAML" for "%YAML 1.2".
//
// It reads the name's token and not [ast.Node.String], which also writes the comment closing the line.
// "%YAML #1.1" has no version.
// With String its name is "YAML #1.1", which matches neither "YAML" nor "TAG",
// and the parser accepts it as a reserved directive.
func directiveNameOf(directive *ast.DirectiveNode) string {
	if directive.Name == nil || directive.Name.GetToken() == nil {
		return ""
	}

	return directive.Name.GetToken().Value
}

func (p *Parser) parseDirectiveName(ctx context) (*ast.DirectiveNode, error) {
	// emitDirective wraps a group.TokenGroupDirective only around a directive with values of its own.
	// A directive without them arrives as a bare group.TokenGroupDirectiveName and skips parseDirective,
	// so keep the walk quiet here as well.
	// "%&AML 1.2" is such a directive:
	// stageProperties runs before stageDirectives and puts the "1.2" into the anchor group.
	defer p.quiet()()

	directive, err := newDirectiveNode(ctx, ctx.currentToken())
	if err != nil {
		return nil, err
	}
	ctx.goNext()
	if ctx.isTokenNotFound() {
		// A sanity guard between the grouper and the parser, normally unreachable:
		// group2 pairs the '%' with its name, and the scanner rejects a '%' with no name.
		return nil, yamlerrors.NewSyntax("a directive must be named right after its '%'", directive.GetToken())
	}

	directiveName, err := p.parseScalarValue(ctx, ctx.currentToken())
	if err != nil {
		return nil, err
	}
	directive.Name = directiveName
	return directive, nil
}
