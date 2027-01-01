// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package group

import (
	"reflect"
	"runtime"
	"strings"

	yamlerrors "github.com/go-openapi/go-yaml/errors"
	"github.com/go-openapi/go-yaml/token"
)

// The grouping as a state machine.
//
// Each token goes through the stages one at a time, before the next token is read.
// A stage that does not read the token's type passes it on, for the cost of a type test.
// A stage that holds a token keeps it until a later token settles how to group it.
//
// The alternative is one pass over the whole run per stage, with a buffer between two passes.
// For a document that takes eight passes and eight buffers,
// and 4,318,536 token visits for the 539,817 tokens of the workloads.
// Only 46.2% of those tokens matter to any stage: no stage reads a String, an Integer or a Float.
//
// The order of the stages matters, because a later stage reads the groups an earlier one made:
// stageMapKeysByValue sees an anchor group, and not the '&' that opened it.
//
// A stage passes a token on by calling [Grouper.pass] with its own index, so no buffer is needed between two stages.

// stage reads one token and passes on the tokens it has settled:
// none, the token itself, or a group built from the tokens it was holding.
//
// at is the index of the stage in the chain.
// To pass a token to the next stage, it calls g.pass(at, tk, out).
type stage func(g *Grouper, at int, tk *TapeToken, out []*TapeToken) []*TapeToken

// flusher passes on the tokens a stage still holds when the stream ends.
type flusher func(g *Grouper, at int, out []*TapeToken) []*TapeToken

// stages lists the stages in the order they run.
// flushers holds the flusher of each one at the same index, or nil for a stage that holds nothing.
//
// init fills both.
// A stage calls Grouper.pass, which reads stages, so an initializer here would be a cycle that the compiler rejects.
var (
	stages   []stage
	flushers []flusher
)

func init() {
	stages = []stage{
		stageLineComments,
		stageBlockScalars,
		stageProperties,
		stageExplicitKeys,
		stageMapKeysByValue,
		stageDirectives,
	}
	flushers = []flusher{
		nil,
		flushBlockScalars,
		flushProperties,
		flushExplicitKeys,
		flushMapKeysByValue,
		flushDirectives,
	}
}

// Feed sends tk through the stages and appends the settled tokens to out.
//
// Most tokens matter to no stage: String, Integer, Float and Bool make up 53.8% of the tokens in the workloads.
// When no stage is waiting for a token, Feed tests the type of tk once,
// with readByAStage, and sends such a token straight to the stage at alwaysLooking.
// This saves a call and a type test for each stage before it.
func (g *Grouper) Feed(tk *TapeToken, out []*TapeToken) []*TapeToken {
	typ := tk.Type()
	g.fedBefore, g.fedLast = g.fedLast, typ

	// Brackets may bypass stageProperties below, so count them here, once each, for joins.
	switch typ {
	case token.MappingStartType, token.SequenceStartType:
		g.propFlowDepth++
	case token.MappingEndType, token.SequenceEndType:
		if g.propFlowDepth > 0 {
			g.propFlowDepth--
		}
	default:
		// nothing to count
	}

	if g.settled() && !readsByAStage(typ) {
		// stageLineComments records each token it passes on,
		// because a comment at the end of a line attaches to the token before it.
		// This branch skips that stage, so it records the token itself.
		g.LineComment = tk

		return g.pass(alwaysLooking-1, tk, out)
	}

	return g.pass(-1, tk, out)
}

// alwaysLooking is the index of the first stage that must see every token, whatever its type.
// Feed sends a token straight to it when no earlier stage needs the token.
//
// stageExplicitKeys counts the flow collections open around it,
// and stageMapKeysByValue keeps a window of the tokens that a later ':' may take as its key.
// If either one missed a token, a bracket would not be counted, or the window would lack a token.
// The three stages before them hold one property or header at a time and read a few types each,
// so Feed can skip them when none is holding a token and none reads this one.
//
// Adding a stage before stageExplicitKeys moves this index, because init builds stages.
// TestStageIndicesMatchTheChain checks it.
const alwaysLooking = 3

// settled reports whether no stage is holding a token that a later one must complete.
// If a stage is waiting, the next token must go through the chain whatever its type, because the stage may need it.
//
// settled does not test g.LineComment.
// That field does not hold a token back: it records the last token passed on, for a comment that ends the line.
// Feed updates it when it skips stageLineComments.
func (g *Grouper) settled() bool {
	return g.blockHeader == nil &&
		g.prop == propNone &&
		g.explicit.key == nil && g.directive.head == nil
}

// readByAStage is the set of token types that the stages before alwaysLooking read, one bit per type.
// Feed skips those stages for every other type.
//
// The types are a dense uint8 range, so the set fits one word and a test is a shift and an AND.
// A map here costs 4.2% of a decode, because it hashes a type for every token.
const readByAStage = 1<<token.CommentType | // stageLineComments
	1<<token.LiteralType | // stageBlockScalars
	1<<token.FoldedType |
	1<<token.AnchorType | // stageProperties
	1<<token.AliasType |
	1<<token.SequenceEntryType |
	1<<token.TagType

// readByAStage shifts by the token type, so a type past bit 63 would drop out of the set silently.
// This line fails to compile if there is one.
const _ = uint(63 - token.InvalidType)

// readsByAStage reports whether readByAStage holds typ.
func readsByAStage(typ token.Type) bool {
	return readByAStage&(uint64(1)<<typ) != 0
}

// pass sends tk to the stage after at, or appends it to out when at is the last stage.
func (g *Grouper) pass(at int, tk *TapeToken, out []*TapeToken) []*TapeToken {
	next := at + 1
	if next >= len(stages) {
		return append(out, tk)
	}

	return stages[next](g, next, tk, out)
}

// Finish passes on the tokens each stage still holds, through the stages after it, and appends the result to out.
func (g *Grouper) Finish(out []*TapeToken) []*TapeToken {
	for i, flush := range flushers {
		if flush != nil {
			out = flush(g, i, out)
		}
	}

	return out
}

// stageLineComments attaches a comment to the token it follows on the same line.
func stageLineComments(g *Grouper, at int, tk *TapeToken, out []*TapeToken) []*TapeToken {
	typ, raw := tk.Type(), tk.RawToken()
	if typ == token.CommentType && g.LineComment != nil && g.LineComment.Line() == tk.Line() {
		g.setLineComment(g.LineComment, raw)

		return out
	}

	g.LineComment = tk
	if typ == token.StringType && raw.EndOffset() == raw.Position.Offset() {
		// The content of an empty block scalar is a token of no width, at the start of the line after the header.
		// A comment on that line stands on its own and must not attach to the content:
		// "a: >" over "# c7" would then render as "a: > # c7",
		// and a verbatim rendering would keep the comment as part of the scalar.
		g.LineComment = nil
	}

	return g.pass(at, tk, out)
}

// stageBlockScalars joins a "|" or ">" header with the content that follows it.
func stageBlockScalars(g *Grouper, at int, tk *TapeToken, out []*TapeToken) []*TapeToken {
	if g.blockHeader != nil {
		// The token after the header is its content, whatever its type: a second "|" is content, not another header.
		grouped := g.group2(g.blockType, g.blockHeader, tk)
		g.blockHeader = nil

		return g.pass(at, grouped, out)
	}

	switch tk.Type() {
	case token.LiteralType:
		g.blockHeader, g.blockType = tk, TokenGroupLiteral

		return out
	case token.FoldedType:
		g.blockHeader, g.blockType = tk, TokenGroupFolded

		return out
	default:
		return g.pass(at, tk, out)
	}
}

// flushBlockScalars passes on a header that ended the stream.
// It has no content, so it forms a group of one.
func flushBlockScalars(g *Grouper, at int, out []*TapeToken) []*TapeToken {
	if g.blockHeader == nil {
		return out
	}

	grouped := g.group1(g.blockType, g.blockHeader)
	g.blockHeader = nil

	return g.pass(at, grouped, out)
}

// stageExplicitKeys joins a '?' with the body of its key.
//
// It reads the whole body, then groups it with groupExplicitKeyBody, which runs the grouping nested:
// the body may hold a mapping, and only the stage after this one finds its keys.
func stageExplicitKeys(g *Grouper, at int, tk *TapeToken, out []*TapeToken) []*TapeToken {
	if g.explicit.key != nil {
		if !endsExplicitKeyBody(tk, g.explicit.keyColumn, g.explicit.keyInFlow,
			g.explicit.body, &g.explicit.bodyDepth) {
			if tk.Type() == token.CommentType {
				// Hold the comment instead of adding it to the body.
				// A comment is not a node, and one written between the key and its ':' belongs after the key.
				// Added to the key's group, it would reach no node,
				// and "? key" over "  # comment" over ": value" would lose it.
				// The same comment at column 1 ends the body, and is read as the head comment of the ':' line:
				// both columns must give the same result.
				g.explicit.comments = append(g.explicit.comments, tk)

				return out
			}
			// More of the body follows, so the comments were inside it and go back where they were written.
			g.explicit.body = append(g.explicit.body, g.explicit.comments...)
			g.explicit.comments = g.explicit.comments[:0]
			g.explicit.body = append(g.explicit.body, tk)

			return out
		}

		var ok bool
		if out, ok = g.emitExplicitKey(at, out); !ok {
			return out
		}
		// The token that ended the body is not part of it.
		// Read it as any other token.
	}

	switch tk.Type() {
	case token.MappingStartType, token.SequenceStartType:
		g.explicit.flowDepth++

		return g.pass(at, tk, out)
	case token.MappingEndType, token.SequenceEndType:
		if g.explicit.flowDepth > 0 {
			g.explicit.flowDepth--
		}

		return g.pass(at, tk, out)
	case token.MappingKeyType:
		g.explicit.key, g.explicit.keyColumn = tk, tk.Column()
		g.explicit.keyInFlow, g.explicit.bodyDepth = g.explicit.flowDepth > 0, 0

		return out
	default:
		return g.pass(at, tk, out)
	}
}

// buildExplicitKey groups the '?' with its body, and clears the state for the next '?'.
func (g *Grouper) buildExplicitKey() (*TapeToken, bool) {
	grouped, err := g.groupExplicitKeyBody(g.explicit.body)
	if err != nil {
		g.fail(err)

		return nil, false
	}

	// A '?' with no body has the empty node as its key: a '?' alone on its line, or one whose ':' is on the next line.
	// Supply that null here.
	members := []*TapeToken{g.explicit.key}
	if len(grouped) == 0 {
		members = append(members, g.implicitNullKeyToken(g.explicit.key))
	}
	members = append(members, grouped...)

	g.explicit.key, g.explicit.body = nil, g.explicit.body[:0]

	return g.group(TokenGroupMapKey, members), true
}

// emitExplicitKey groups the '?' with its body and passes the group on.
func (g *Grouper) emitExplicitKey(at int, out []*TapeToken) ([]*TapeToken, bool) {
	grouped, ok := g.buildExplicitKey()
	if !ok {
		return out, false
	}
	out = g.pass(at, grouped, out)

	// The comments held at the end of the key come after it,
	// where the parser reads them as the ':' line's head comment.
	for _, comment := range g.explicit.comments {
		out = g.pass(at, comment, out)
	}
	g.explicit.comments = g.explicit.comments[:0]

	return out, true
}

// groupExplicitKeysIn groups the explicit keys written inside another key's body.
// stageExplicitKeys cannot group them, because it is holding the outer '?'.
//
// It does the work of that stage over a slice, as groupMapKeysByValue does for stageMapKeysByValue.
// It saves the state of the outer run and restores it at the end.
//
// Without it, a nested '?' stays a bare indicator in the body, where the parser expects a node:
// "? ? a" over "  : 1" over ": 2" fails with "unexpected scalar value type", though the grammar accepts it.
//
// The open '?'s form a stack, and the innermost key is built first.
// Each finished key goes into the body around it as one group token, which keeps the cost linear.
// Recursion would read each deep token again at every level:
// 20,000 nested '?' take 4.05s with recursion and 180ms this way, and 100,000 take 693ms this way.
func (g *Grouper) groupExplicitKeysIn(in []*TapeToken) []*TapeToken {
	out := g.out(len(in))

	// g.explicit belongs to the '?' being read around this run, so save it and restore it on return.
	saved := g.explicit
	defer func() { g.explicit = saved }()

	var (
		open      []explicitKey // the '?'s still reading a body, innermost last
		flowDepth int
	)

	// hold adds tk to the innermost open body, or to the output when no body is open.
	hold := func(tk *TapeToken) {
		if n := len(open); n > 0 {
			open[n-1].body = append(open[n-1].body, tk)

			return
		}

		out = append(out, tk)
	}

	// closeKey builds the innermost key and adds it to the body or the output that holds it.
	closeKey := func() bool {
		n := len(open)
		g.explicit = open[n-1]
		open = open[:n-1]

		grouped, ok := g.buildExplicitKey()
		if !ok {
			return false
		}
		hold(grouped)

		return true
	}

	for _, tk := range in {
		for n := len(open); n > 0; n = len(open) {
			k := &open[n-1]
			if !endsExplicitKeyBody(tk, k.keyColumn, k.keyInFlow, k.body, &k.bodyDepth) {
				break
			}
			if !closeKey() {
				return out
			}
		}

		// A group returns the type of its first token,
		// so a grouped key looks like one more '?', and a flow collection like one more '{'.
		// A group is balanced and complete, so add it to the body as it is.
		//
		// buildExplicitKey runs this function again over the body it is about to group,
		// when the inner keys are already groups.
		// Without this test, the innermost key is pushed a second time and takes its own ':' into a new body:
		// "?" over "  ?" over "    ? a" over "    : 1" loses the a and reads as {{null: 1}: ...}.
		if tk.GroupType() != TokenGroupNone {
			hold(tk)

			continue
		}

		switch tk.Type() {
		case token.MappingStartType, token.SequenceStartType:
			flowDepth++
		case token.MappingEndType, token.SequenceEndType:
			if flowDepth > 0 {
				flowDepth--
			}
		case token.MappingKeyType:
			if inFlowMapping(open, saved, flowDepth) {
				// This '?' is directly inside the flow mapping that holds the outer key.
				// Section 7.4.2 defines a flow mapping's explicit key as an ns-flow-node,
				// which a '?' does not start, so "{? ? a: 1}" is invalid.
				// "{? {? a: 1}: v}" is valid, because the inner '?' opens a key of a new flow mapping.
				// Leave the '?' ungrouped, so that the parser rejects it.
				break
			}

			open = append(open, explicitKey{
				key:       tk,
				keyColumn: tk.Column(),
				keyInFlow: flowDepth > 0,
				flowDepth: flowDepth,
			})

			continue
		default:
			// nothing to do
		}

		hold(tk)
	}

	for len(open) > 0 {
		if !closeKey() {
			return out
		}
	}

	return out
}

// inFlowMapping reports whether a '?' met here is directly inside the flow mapping of the key around it,
// with no flow collection opened in between.
//
// The key around it is the innermost open one, or the key whose body this run reads when none is open.
// explicitKey.flowDepth records the number of flow collections open when that key began,
// so a '?' at the same depth has opened none since.
func inFlowMapping(open []explicitKey, run explicitKey, flowDepth int) bool {
	if n := len(open); n > 0 {
		return open[n-1].keyInFlow && flowDepth == open[n-1].flowDepth
	}

	return run.keyInFlow && flowDepth == 0
}

// flushExplicitKeys groups a '?' whose body ran to the end of the stream.
func flushExplicitKeys(g *Grouper, at int, out []*TapeToken) []*TapeToken {
	if g.explicit.key == nil {
		return out
	}

	out, _ = g.emitExplicitKey(at, out)

	return out
}

// stageMapKeysByValue joins a key with the ':' that follows it.
//
// It holds a window of the tokens that a later ':' may take as its key.
// After every token, releaseWindow passes on those the window no longer needs.
// The window keeps every token since the opener of a flow collection that may still become a key.
func stageMapKeysByValue(g *Grouper, at int, tk *TapeToken, out []*TapeToken) []*TapeToken {
	w := &g.keys

	switch tk.Type() {
	case token.MappingStartType, token.SequenceStartType:
		w.open(tk)
	case token.MappingEndType, token.SequenceEndType:
		w.close(tk)
	case token.MappingValueType:
		if !g.keyBefore(w, tk) {
			return out
		}
		w.keyed(tk)
	default:
		w.hold(tk)
	}

	if len(w.held) > g.HeldHigh {
		g.HeldHigh = len(w.held)
	}

	return g.releaseWindow(at, w, out)
}

// releaseWindow passes on the tokens the window no longer needs.
func (g *Grouper) releaseWindow(at int, w *keyWindow, out []*TapeToken) []*TapeToken {
	keep := w.releasable()
	if keep == 0 {
		return out
	}

	for _, held := range w.held[:keep] {
		out = g.pass(at, held, out)
	}
	w.shiftOut(keep)

	return out
}

// flushMapKeysByValue passes on the whole window, because no ':' can follow.
func flushMapKeysByValue(g *Grouper, at int, out []*TapeToken) []*TapeToken {
	w := &g.keys
	for _, held := range w.held {
		out = g.pass(at, held, out)
	}
	w.held = w.held[:0]

	return out
}

// stageNameAt returns the name of the stage at index i.
// TestStageIndicesMatchTheChain uses it to check alwaysLooking.
func stageNameAt(i int) string {
	if i < 0 || i >= len(stages) {
		return ""
	}

	return runtime.FuncForPC(reflect.ValueOf(stages[i]).Pointer()).Name()[strings.LastIndex(
		runtime.FuncForPC(reflect.ValueOf(stages[i]).Pointer()).Name(), ".")+1:]
}

// stageDirectives joins a '%' with the name and values on its line, and holds
// the comments written under it until the '---' that ends the directives.
func stageDirectives(g *Grouper, at int, tk *TapeToken, out []*TapeToken) []*TapeToken {
	d := &g.directive
	if d.head != nil {
		switch {
		case d.name == nil:
			d.name = g.group2(TokenGroupDirectiveName, d.head, tk)

			return out
		case tk.Line() == d.head.Line():
			d.values = append(d.values, tk)

			return out
		case tk.Type() == token.CommentType:
			d.comments = append(d.comments, tk)

			return out
		case tk.Type() != token.DocumentHeaderType && tk.Type() != token.DirectiveType:
			g.fail(yamlerrors.NewSyntax("a directive must be followed by a '---' line", d.head.RawToken()))

			return out
		}

		// The directive ends here, at the '---' or at the '%' of the next directive.
		// Section 6.8 does not limit the number of directives in a document,
		// and a "%YAML" line next to a "%TAG" line is common.
		out = g.emitDirective(at, out)
		// The '---' or the next '%' is not part of this directive.
		// It is read below like any other token.
	}

	switch tk.Type() {
	case token.DirectiveType:
		if d.opened {
			// l-yaml-stream (section 9.2) allows a directive only at the start of the stream or after a "...".
			g.fail(yamlerrors.NewSyntax("a '...' line must end the document above a directive", tk.RawToken()))

			return out
		}
		d.head = tk

		return out
	case token.DocumentHeaderType:
		d.opened = true
	case token.DocumentEndType:
		d.opened = false
	default:
		// nothing to do
	}

	return g.pass(at, tk, out)
}

// emitDirective passes on the directive and the comments written under it.
func (g *Grouper) emitDirective(at int, out []*TapeToken) []*TapeToken {
	d := &g.directive

	head := d.name
	if len(d.values) != 0 {
		head = g.group(TokenGroupDirective, append([]*TapeToken{d.name}, d.values...))
	}
	out = g.pass(at, head, out)
	for _, comment := range d.comments {
		out = g.pass(at, comment, out)
	}
	d.head, d.name, d.values, d.comments = nil, nil, nil, nil

	return out
}

// flushDirectives reports an error for a directive that ends the stream,
// because a directive applies to a document after it.
func flushDirectives(g *Grouper, _ int, out []*TapeToken) []*TapeToken {
	switch d := &g.directive; {
	case d.head != nil && d.name == nil:
		// This guards against a scanner bug, and is normally unreachable: the scanner rejects a '%' with no name.
		// TestADirectiveWithNoNameIsRefused builds the tokens by hand.
		g.fail(yamlerrors.NewSyntax("a directive must be named right after its '%'", d.head.RawToken()))
	case d.head != nil:
		g.fail(yamlerrors.NewSyntax("a directive must be followed by a '---' line", d.head.RawToken()))
	}

	return out
}
