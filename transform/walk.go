// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package transform

import (
	"fmt"
	"io"

	"github.com/go-openapi/go-yaml/ast"
	"github.com/go-openapi/go-yaml/internal/parserpool"
	"github.com/go-openapi/go-yaml/parser"
	"github.com/go-openapi/go-yaml/token"
)

// Transformer writes a document out one piece at a time.
//
// [Walk] calls Piece once for every piece of the source, in the order the document wrote them. Writing
// [Piece.Lead] and [Piece.Text] unchanged copies the document; a transform writes something else for some of the
// pieces.
type Transformer interface {
	Piece(w io.Writer, p Piece) error
}

// Flusher is a [Transformer] that holds output back between pieces. [Walk] calls Flush once, after the last piece,
// for the transform to write what it still holds.
type Flusher interface {
	Flush(w io.Writer) error
}

// Func adapts a function to [Transformer].
type Func func(w io.Writer, p Piece) error

// Piece calls f.
func (f Func) Piece(w io.Writer, p Piece) error { return f(w, p) }

// Copy writes a piece as the document wrote it.
//
// It is the identity transform. Call it for a piece a transform leaves alone.
func Copy(w io.Writer, p Piece) error {
	if _, err := w.Write(p.Lead); err != nil {
		return err
	}
	_, err := w.Write(p.Text)

	return err
}

// Option configures [Walk].
type Option func(*config)

type config struct {
	version   parser.YAMLVersion
	parse     []parser.Option
	nodePaths bool
}

// WithYAMLVersion sets the version of the specification a document is read under where it declares none. See
// [parser.WithYAMLVersion]. The version sets how a plain scalar resolves, so it sets the [ast.NodeType] of a
// piece's node: "yes" is a boolean under 1.1 and a string under 1.2.
func WithYAMLVersion(v parser.YAMLVersion) Option {
	return func(c *config) { c.version = v }
}

// WithNodePaths records each node's path in the document, so a [Transformer] can read
// [ast.Node.GetPath] on [Piece.Node].
//
// It is off by default. The path trie grows with the document's length, where everything else a
// transform holds grows with its depth: a flat document of 10,000 keys pays 370 KB for it, a tenth
// of what the whole transform allocates, and nothing in this module reads a path.
func WithNodePaths() Option {
	return func(c *config) { c.nodePaths = true }
}

// WithParserOptions passes options on to the parse.
//
// Do not pass [parser.WithComments].
// Without it, each comment reaches a transform as a piece of its own.
// With it, a directive written after a comment reaches the transform twice.
//
// Use [WithNodePaths] to have the paths recorded.
func WithParserOptions(opts ...parser.Option) Option {
	return func(c *config) { c.parse = append(c.parse, opts...) }
}

// Walk reads src through and calls t for each piece of it, writing to w.
//
// The pieces tile the source, so a t that calls [Copy] for every piece writes src back byte for byte.
// The walk holds one token between pieces, and a transform keeps whatever else it needs itself.
// When t is a [Flusher], Walk calls its Flush after the last piece.
//
// When the parse fails, Walk returns its error, and w holds what was written up to that point.
// Write to a buffer to avoid a partial document.
func Walk(w io.Writer, src []byte, t Transformer, opts ...Option) error {
	cfg := config{version: parser.YAML12}
	for _, opt := range opts {
		opt(&cfg)
	}

	wk := &walker{src: src, out: w, t: t, labels: make(map[int]label)}

	parse := append([]parser.Option{
		parser.WithYAMLVersion(cfg.version),
		parser.WithTokens(wk.take),
	}, cfg.parse...)
	if cfg.nodePaths {
		// A walk records no path unless asked: the paths cost memory that grows with the document, and a piece is
		// named by its own token.
		parse = append(parse, parser.WithNodePaths())
	}
	// The parser comes from a pool, and returns to it when the walk returns no error.
	// A piece gives the transform slices of src and tokens the walker copied.
	// Its node is valid only during the call.
	p := parserpool.Take(parse...)
	if _, err := p.Walk(src, wk); err != nil {
		return err
	}
	wk.parsed = true
	if wk.err != nil {
		return wk.err
	}
	if err := wk.finish(); err != nil {
		return err
	}
	if flusher, ok := t.(Flusher); ok {
		if err := flusher.Flush(w); err != nil {
			return err
		}
	}
	parserpool.Put(p, src)

	return nil
}

// label holds the node the parse opened at one offset, and the role that
// node gives the token there.
//
// role is set where the node alone does not give the right one: an anchor's
// name is a plain string node and belongs to the anchor.
type label struct {
	node ast.Node
	// depth and key are copied from the cursor,
	// because the walk moves its cursor to the next node before the labeled piece reaches the transform.
	depth int
	key   bool
	role  Role
	fixed bool
}

// walker joins the token stream to the node stream.
//
// The tokens tile the document, and the nodes cover only part of it, so the tokens drive the output and each
// node labels the token it opens on.
//
// Both streams come from one parse:
// [parser.WithTokens] passes each token the scanner cuts, and [parser.Parser.Walk] passes each node.
// Scanning the source a second time would add a tenth to a transform's cost.
//
// When a node arrives at offset X, the walker writes every token before X and holds the one at X.
// A deeper node may open on the same token, and labels it better:
// a mapping opens on its first key, and so does the key.
type walker struct {
	src []byte
	out io.Writer
	t   Transformer

	// queue holds, from qat on, the tokens the parse has passed and the transform has not written.
	// The scanner runs ahead of the descent, so a token arrives before its node.
	// Over the corpus the queue reached 67 tokens, and take empties it whenever the transform catches up.
	queue []token.Token
	qat   int
	// parsed records that the parse is over, so an empty queue is the end of the document and not a wait.
	parsed bool

	// held is the token taken from the queue and not yet written, and holding records whether there is one. done
	// records that the tokens have run out.
	held    token.Token
	holding bool
	done    bool
	// prev is the offset where the last written piece ended.
	prev int
	// labels holds what the parse opened at each offset not yet written.
	labels map[int]label
	err    error
}

// Enter labels the token the node opens on and writes out everything before it.
func (wk *walker) Enter(node ast.Node, at parser.Cursor) error {
	if wk.err != nil {
		return wk.err
	}

	tk := node.GetToken()
	if tk == nil {
		return nil
	}
	from := tk.Position.Offset()
	if from < wk.prev {
		// The parse reads a construct's own tokens again after everything under it,
		// so a node may open on a token that is already written, and too late to label.
		return nil
	}

	wk.flush(from)
	wk.labels[from] = label{node: node, depth: at.Depth(), key: at.IsKey()}
	wk.labelParts(node, at)

	return wk.err
}

// Leave labels what the node holds and writes the node's own piece out.
//
// It does two things.
// It labels a tag's value: a tag opens before the node it types is parsed,
// so TagNode.Value is nil in Enter and set here.
// It also writes the piece while its node is still valid.
// The parse reuses a node's cells once the walk moves past it, and Leave is the last call before that.
func (wk *walker) Leave(node ast.Node, at parser.Closing) error {
	if wk.err != nil || node == nil {
		return wk.err
	}
	wk.labelParts(node, at)
	wk.emitLabeled(node)

	return wk.err
}

// emitLabeled writes the piece that node labels, while node is still valid.
//
// The walk reuses a node's cells behind the descent, so a piece written later would carry another node.
// When pieces were written later, 610 of the corpus's 88,473 labeled pieces carried a wrong node:
// one gave the string 'a: b: c' the text of an anchor 23 bytes further on.
//
// It writes the piece only if both conditions hold, and neither compares nodes.
// The label must still be there:
// the deepest node at an offset leaves first and removes the label, so a shallower one finds none and writes nothing.
// The held token must be the one node opened on:
// a collection opens on its first entry's token, which is written when the entry arrives,
// while the collection is still open and its node valid.
//
// Do not add a node comparison.
// The walk reuses its cells behind the descent, so two nodes of one document often have the same pointer:
// a check keyed on the pointer reported 5,226 repeats over 12,597 documents, and every one was false.
// The offset and the label are enough: over the corpus, comparing nodes changes no result.
func (wk *walker) emitLabeled(node ast.Node) {
	tk := node.GetToken()
	if tk == nil {
		return
	}
	from := tk.Position.Offset()
	if _, named := wk.labels[from]; !named {
		return
	}
	held, ok := wk.peek()
	if !ok || held.Position.Offset() != from {
		return
	}
	wk.emit()
}

// labelParts labels the tokens of the nodes that the walk holds and never passes on their own.
//
// An anchor and an alias each have two tokens, the marker and the name, and only the marker opens the node.
// The parse reads the body of a literal as a node, and does not pass it to the walk.
// The walk does not pass a tagged scalar or the words of a directive either.
//
// It runs on Enter and again on Leave, since a tag's value is parsed between the two.
// labelPart takes the first label offered for an offset and skips the tokens already written,
// so the second run adds labels and never overwrites one.
func (wk *walker) labelParts(node ast.Node, at parser.Cursor) {
	switch n := node.(type) {
	case *ast.AnchorNode:
		wk.labelPart(n.Name, at, RoleAnchor)
	case *ast.AliasNode:
		wk.labelPart(n.Value, at, RoleAlias)
	case *ast.LiteralNode:
		wk.labelPart(n.Value, at, RoleValue)
	case *ast.TagNode:
		wk.labelPart(n.Value, at, RoleValue)
	case *ast.DirectiveNode:
		wk.labelPart(n.Name, at, RoleDirective)
		for _, value := range n.Values {
			wk.labelPart(value, at, RoleDirective)
		}
	}
}

func (wk *walker) labelPart(part ast.Node, at parser.Cursor, role Role) {
	if part == nil {
		return
	}
	tk := part.GetToken()
	if tk == nil {
		return
	}
	from := tk.Position.Offset()
	if from < wk.prev {
		return
	}
	if _, taken := wk.labels[from]; taken {
		return
	}
	wk.labels[from] = label{node: part, depth: at.Depth(), key: at.IsKey(), role: role, fixed: true}

	// The walk calls neither Enter nor Leave for a part, so write it now, with everything before it.
	// Later, the arena may have reused the cells of a scalar, even while the anchor around it is still open.
	wk.emitThrough(from)
}

// emitThrough writes every piece up to and including the token starting at upTo.
func (wk *walker) emitThrough(upTo int) {
	for wk.err == nil {
		tk, ok := wk.peek()
		if !ok || tk.Position.Offset() > upTo {
			return
		}
		wk.emit()
	}
}

// flush writes every piece whose text starts before upTo.
func (wk *walker) flush(upTo int) {
	for wk.err == nil {
		tk, ok := wk.peek()
		if !ok || tk.Position.Offset() >= upTo {
			return
		}
		wk.emit()
	}
}

// finish writes the remaining tokens, and the text after the last of them.
func (wk *walker) finish() error {
	for wk.err == nil {
		if _, ok := wk.peek(); !ok {
			break
		}
		wk.emit()
	}
	if wk.err != nil {
		return wk.err
	}
	if wk.prev >= len(wk.src) {
		return nil
	}

	// The scanner opens no token on the line break that ends a document,
	// so this last stretch reaches the transform as a piece with no token.
	return wk.t.Piece(wk.out, Piece{
		Lead: wk.src[wk.prev:wk.prev],
		Text: wk.src[wk.prev:],
		At:   wk.prev,
		Role: RoleFill,
	})
}

// implicitNull reports whether n is a null node on a token of another type, such as a ":".
func implicitNull(n ast.Node, tk *token.Token) bool {
	if _, isNull := n.(*ast.NullNode); !isNull {
		return false
	}

	switch tk.Type {
	case token.NullType, token.ImplicitNullType:
		return false
	default:
		return true
	}
}

// extent is the stretch of the source a token covers, and false where the
// scanner placed it outside the text still to write.
//
// The scanner's extents tile the source: a token starts where the text written so far ends, or after it, and
// ends inside the document. One that does not is a scanner fault, and extent fails the walk on it. Clamping it
// into place would write the document back byte for byte and hide the fault: "- single multiline\n - sequence
// entry\n" is 37 bytes, and a scanner fault once had its scalar end at 56. extentLedger in
// internal/ledgers/scanner/extent_test.go records any document that breaks the tiling.
func (wk *walker) extent(tk *token.Token) (int, int, bool) {
	from, end := tk.Position.Offset(), tk.EndOffset()
	if from < wk.prev || end < from || end > len(wk.src) {
		wk.err = fmt.Errorf("the scanner placed %q at bytes %d to %d, outside the text from %d to %d still to write",
			tk.Value, from, end, wk.prev, len(wk.src))

		return 0, 0, false
	}

	return from, end, true
}

// compactAt is how many written tokens the queue holds before it moves the rest to the front.
//
// Emptying the queue only when the transform has caught up is not enough,
// because it is almost always a few tokens behind: 5 at the high-water mark over a flat 10,000-key document.
// The queue would never empty, and would grow to hold every token of the document.
const compactAt = 32

// take receives one token from the parse. It is [parser.WithTokens]'s hook.
func (wk *walker) take(tk token.Token) {
	switch {
	case wk.qat == len(wk.queue):
		wk.queue, wk.qat = wk.queue[:0], 0
	case wk.qat >= compactAt:
		wk.queue = append(wk.queue[:0], wk.queue[wk.qat:]...)
		wk.qat = 0
	}
	wk.queue = append(wk.queue, tk)
}

// peek reads the next token, holding it until emit writes it.
//
// An empty queue during the parse does not mean the end of the document.
// The transform only asks for a token inside a node the walk has already passed,
// and the parse read that token before it built the node.
func (wk *walker) peek() (*token.Token, bool) {
	if wk.holding {
		return &wk.held, true
	}
	if wk.done || wk.qat >= len(wk.queue) {
		wk.done = wk.parsed

		return nil, false
	}
	wk.held, wk.holding = wk.queue[wk.qat], true
	wk.qat++

	return &wk.held, true
}

// emit writes the held token as a piece, with whatever the parse labeled it.
func (wk *walker) emit() {
	tk, ok := wk.peek()
	if !ok {
		return
	}
	wk.holding = false

	from, end, ok := wk.extent(tk)
	if !ok {
		return
	}
	lead := wk.src[wk.prev:from]
	p := Piece{
		Lead:  lead,
		Text:  wk.src[from:end],
		At:    from,
		Token: tk,
		Role:  roleOfToken(tk.Type),
	}
	if l, named := wk.labels[from]; named {
		delete(wk.labels, from)
		p.Node, p.Depth, p.Key = l.node, l.depth, l.key
		switch {
		case l.fixed:
			p.Role = l.role
		case implicitNull(l.node, tk):
			// A key with no value gets a null node on the ":" that closed the key,
			// since the null has no text of its own.
			// The piece holds that ":", so it stays an indicator.
			p.Role = RoleIndicator
		default:
			p.Role = roleOfNode(l.node, l.key)
		}
	}
	wk.prev = end

	if err := wk.t.Piece(wk.out, p); err != nil {
		wk.err = err
	}
}
