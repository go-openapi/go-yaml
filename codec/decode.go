// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package codec

import (
	"bytes"
	"cmp"
	"encoding"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"maps"
	"math"
	"math/big"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/go-openapi/go-yaml/ast"
	"github.com/go-openapi/go-yaml/codec/internal/astutils"
	"github.com/go-openapi/go-yaml/codec/internal/codecutils"
	"github.com/go-openapi/go-yaml/codec/internal/structfields"
	yamlerrors "github.com/go-openapi/go-yaml/errors"
	"github.com/go-openapi/go-yaml/internal/format"
	"github.com/go-openapi/go-yaml/internal/limits"
	"github.com/go-openapi/go-yaml/internal/merges"
	"github.com/go-openapi/go-yaml/internal/nocopy"
	"github.com/go-openapi/go-yaml/parser"
	"github.com/go-openapi/go-yaml/token"
)

// Decoder reads the documents of a YAML stream into Go values, one document for each call to [Decoder.Decode].
type Decoder struct {
	// source holds the document being decoded.
	// An error uses it to print the lines around its position.
	source yamlerrors.Source
	// entryKey holds the key token of the mapping entry whose value is being decoded.
	// It is nil for a sequence element.
	// Decoding is depth first: each step saves entryKey and restores it, so the field behaves as a stack.
	//
	// missingFieldToken reads entryKey to place a validation error about a field missing from the document,
	// which has no node to point at.
	// For a sequence element, it points at the element's first key.
	// The parser keeps the "- " entry node only under WithComments,
	// and the position of the error must not depend on that option.
	// The walk does not pass the ':' token, so the error points at the key and not at the ':'.
	entryKey         *token.Token
	reader           io.Reader
	referenceReaders []io.Reader
	anchorNodeMap    map[string]ast.Node
	anchorNodeMaps   []map[string]ast.Node
	// referenceAnchorNodeMap holds the anchors of ReferenceFiles and ReferenceDirs.
	// Every document of the input can use them.
	// The documents of one stream do not share their own anchors.
	referenceAnchorNodeMap map[string]ast.Node
	anchorValueMap         map[string]reflect.Value
	// openAnchors counts, by anchor name, the anchored nodes being decoded.
	// An alias to one of them is inside its own anchor, and a Go value cannot hold that cycle.
	// openAnchors is a count and not a set,
	// because a document may define the same anchor again inside the anchored node.
	openAnchors map[string]int
	// merging is set while the decoder reads the mapping a "<<" merges, and everything under it.
	merging              bool
	customUnmarshalerMap map[reflect.Type]func(any, []byte) error
	commentMaps          []CommentMap
	toCommentMap         CommentMap
	opts                 []DecodeOption
	referenceFiles       []string
	referenceDirs        []string
	isRecursiveDir       bool
	isResolvedReference  bool
	validator            func(any) error
	disallowUnknownField bool
	allowedFieldPrefixes []string
	allowDuplicateMapKey bool
	extraParserOptions   []parser.Option
	shareAliases         bool
	useOrderedMap        bool
	useStringKeys        bool
	useJSONUnmarshaler   bool
	useJSONTags          bool
	useInferredNames     bool

	// stream walks the source into Go values, one document for each Decode, without building a tree.
	// The decoder keeps src, so that a later Decode can still build the tree when the walk cannot read its document.
	// See canWalk.
	// walkedFirst records that Unmarshal filled its destination with the walk.
	// firstOnly marks a Decoder made by Unmarshal, which reads one document.
	stream      *walkStream
	walkedFirst bool
	firstOnly   bool
	// streamErr holds the error that stopped the stream:
	// reading the source, resolving its references, or parsing it into a tree.
	// Every later Decode returns it, as encoding/json.Decoder does, and as the walk does for a parse error.
	// Without it, the next Decode would read the drained reader as an empty source and return io.EOF,
	// which a Decode loop takes for the end of a valid stream.
	streamErr error
	// pendingErr holds the parse error of the document after the last one in the tree.
	// The parse keeps the documents before a broken one, so those decode.
	// The Decode that reaches the broken document returns pendingErr and makes it the streamErr.
	// Unmarshal reads one document and returns pendingErr after that document.
	pendingErr error
	// strs holds the text of every decoded string, copied out of the document so that the values outlive it.
	strs codecutils.Arena
	// built counts the values this decode has read again for an alias, and budget is their limit.
	// merged counts the entries read by "<<" keys, and mergeBudget is their limit.
	// meter measures both.
	// See limits.Values and limits.Merges.
	// expanding holds the outermost alias being read through, and expanded the last one.
	// The over-budget error names one of them.
	built       int
	budget      int
	merged      int
	mergeBudget int
	meter       *astutils.AliasMeter
	// text counts the bytes copied for an alias.
	// A decoder made by typedBuilder shares the builder's count.
	text        *aliasText
	expanding   *ast.AliasNode
	expanded    *ast.AliasNode
	src         []byte
	parsedFile  *ast.File
	streamIndex int
	decodeDepth int
	// docSchema holds the resolution schema of the document being decoded.
	// See unmarshalableDocument.
	docSchema token.Schema

	// walkParser is the parser of the stream's walk.
	// ResetWithReader keeps it for the next stream, unless failed records that a Decode returned an error:
	// the error points at a token in the parser's arena, which the next stream would overwrite.
	walkParser *parser.Parser
	failed     bool

	// pieces reads the stream one document at a time.
	// It is nil for a stream held in memory.
	// See decodePiece.
	// spare holds the pieceReader of the stream before a reset, to reuse its buffer.
	pieces, spare *pieceReader
	// maxDocumentSize bounds a document read by pieces, in bytes. See MaxDocumentSize.
	maxDocumentSize int
	// firstLine numbers the first line of src in the stream, where src is one document of it, and is 0 otherwise.
	firstLine int
}

// NewDecoder returns a decoder that reads the stream from r, with the given options.
//
// The decoder reads r as [Decoder.Decode] needs it and holds one document at a time, so a long stream takes the memory
// of its longest document. Use [MaxDocumentSize] to bound that one. When r is a [bytes.Buffer] the decoder reads the
// documents where they are, without copying them: do not write to the buffer until the stream is decoded.
func NewDecoder(r io.Reader, opts ...DecodeOption) *Decoder {
	d := &Decoder{}
	d.init(r, opts)

	return d
}

// ResetWithReader makes d a decoder of the stream from r, with the given options, as [NewDecoder] makes one.
//
// The options given to NewDecoder or to an earlier reset are dropped, so pass every option the next stream needs.
// d keeps the parser it walked the last stream with, so a decoder reused for many small streams does not build one
// for each. It drops the parser instead if a Decode returned an error other than io.EOF, because that error
// points into the parser's memory.
//
// Values decoded before the reset stay valid. Do not call ResetWithReader while another goroutine uses d.
func (d *Decoder) ResetWithReader(r io.Reader, opts ...DecodeOption) {
	if d.stream != nil {
		d.stream.close()
	}
	walkParser := d.walkParser
	if d.failed {
		walkParser = nil
	}
	// Keep the arena's chunk: it holds the text of strings already returned,
	// and the next stream can use its free space.
	strs := d.strs

	pieces := d.pieces
	if d.failed {
		pieces = nil
	}

	d.init(r, opts)
	d.walkParser, d.strs, d.spare = walkParser, strs, pieces
}

const (
	// maxDecodeDepth bounds the nested calls of the tree decoder.
	// It guards a tree built by hand and passed to NodeToValue.
	// It is never reached for a parsed document:
	// the parser rejects one nested past 10,000 levels with ErrExceededMaxDepth,
	// and a level costs the decoder at most three calls, for a struct behind a pointer.
	maxDecodeDepth = 50000
)

// Decode reads the next document of the stream into the value v points to, and returns [io.EOF] once the stream holds
// no more document.
//
// A value that does not fit its field leaves that field alone, and Decode reads the rest of the document, then returns
// the first such error. An error that stops one document, such as a repeated key, fails that call only: the next call
// reads the next document. An error of the parser stops the stream, and every later call returns it: a syntax error, an
// alias naming no anchor, or a document nested past the depth limit. So does an error of the reader, and a document
// longer than [MaxDocumentSize] allows.
//
// A document ends at the "---" of the next one, at a "...", or at the end of the stream. Reading from a connection,
// Decode returns the last document sent once one of them arrives, so a sender ends each document with "..." to have it
// decoded at once. When the reader fails, Decode returns its error after the documents already complete.
//
// The limits on aliases and merges that [Unmarshal] describes cover the stream: a document may use what the bytes read
// up to its end allow, less what the documents before it used.
//
// The line of an error counts from the start of the stream. The offset of its token counts from the start of the
// document, unless the stream is a [bytes.Buffer].
//
// See [Unmarshal] for how a document maps to a Go value.
func (d *Decoder) Decode(v any) error {
	// failed stays set if decodeNext panics, so ResetWithReader drops a parser left mid-walk.
	failed := d.failed
	d.failed = true
	err := d.decodeNext(v)
	d.failed = failed || (err != nil && !errors.Is(err, io.EOF))

	return err
}

// DecodeFromNode decodes node into the value v points to, with the decoder's options. It reads nothing from the stream.
func (d *Decoder) DecodeFromNode(node ast.Node, v any) error {
	rv := reflect.ValueOf(v)
	if !codecutils.IsPointer(rv) {
		return yamlerrors.ErrDecodeRequiredPointerType
	}
	if !d.isInitialized() {
		byPiece, err := d.openPieces()
		if err != nil {
			return err
		}
		if !byPiece {
			// The caller passes a tree, so this never takes the walking path.
			if err := d.decodeInit(reflect.Value{}); err != nil {
				return err
			}
		}
	}
	// A node has no source of its own, and decodeInit set the budgets for the reader's source.
	// Set them for this node, and restart the counts.
	d.resetBudgets(astutils.CountNodes(node))
	d.text.tree = node
	if err := d.countMerges(node); err != nil {
		return err
	}
	// Resolve references to the anchors of the same file.
	if _, err := d.nodeToValue(node); err != nil {
		return err
	}
	// The decode below reads the same aliases again.
	d.built, d.text.written = 0, 0
	if err := d.decodeValue(rv.Elem(), node); err != nil {
		return err
	}
	return nil
}

// init makes d a new decoder of the stream from r.
func (d *Decoder) init(r io.Reader, opts []DecodeOption) {
	*d = Decoder{
		reader:                 r,
		anchorNodeMap:          map[string]ast.Node{},
		referenceAnchorNodeMap: map[string]ast.Node{},
		anchorValueMap:         map[string]reflect.Value{},
		openAnchors:            map[string]int{},
		customUnmarshalerMap:   map[reflect.Type]func(any, []byte) error{},
		opts:                   opts,
		referenceReaders:       []io.Reader{},
		referenceFiles:         []string{},
		referenceDirs:          []string{},
		isRecursiveDir:         false,
		isResolvedReference:    false,
		disallowUnknownField:   false,
		allowDuplicateMapKey:   false,
		useOrderedMap:          false,
		useStringKeys:          false,
	}
}

// decodeNext reads the next document of the stream into the value v points to. Decode records whether it failed.
func (d *Decoder) decodeNext(v any) error {
	rv := reflect.ValueOf(v)
	if !codecutils.IsPointer(rv) {
		return yamlerrors.ErrDecodeRequiredPointerType
	}
	if d.streamErr != nil {
		return yamlerrors.WithSource(d.streamErr, d.source)
	}
	if d.pieces != nil {
		return yamlerrors.WithSource(d.decodePiece(rv), d.source)
	}
	if d.isInitialized() {
		if err := d.decode(rv); err != nil {
			return yamlerrors.WithSource(err, d.source)
		}

		return nil
	}
	if byPiece, err := d.openPieces(); err != nil {
		d.streamErr = err

		return yamlerrors.WithSource(err, d.source)
	} else if byPiece {
		return yamlerrors.WithSource(d.decodePiece(rv), d.source)
	}
	if err := d.decodeInit(rv); err != nil {
		d.streamErr = err

		return yamlerrors.WithSource(err, d.source)
	}
	if err := d.decode(rv); err != nil {
		return yamlerrors.WithSource(err, d.source)
	}
	if d.firstOnly && d.pendingErr != nil {
		// Unmarshal rejects a stream whose later documents do not parse, as the walk does.
		// It has decoded the first document into v by then, as the walk has.
		return yamlerrors.WithSource(d.pendingErr, d.source)
	}

	return nil
}

func (d *Decoder) stepIn() {
	d.decodeDepth++
}

func (d *Decoder) stepOut() {
	d.decodeDepth--
}

// enterAnchor records that the node anchored as name is being decoded, and returns the function that undoes it.
func (d *Decoder) enterAnchor(name string) (leave func()) {
	d.openAnchors[name]++

	return func() {
		if d.openAnchors[name]--; d.openAnchors[name] == 0 {
			delete(d.openAnchors, name)
		}
	}
}

// enterMerge sets merging for the mapping a "<<" merges.
// It returns the function that restores the previous value.
func (d *Decoder) enterMerge() (leave func()) {
	was := d.merging
	d.merging = true

	return func() { d.merging = was }
}

func (d *Decoder) isExceededMaxDepth() bool {
	return d.decodeDepth > maxDecodeDepth
}

// resetBudgets sets the budgets for a source of size n, in bytes or in nodes, and restarts the counts at 0.
func (d *Decoder) resetBudgets(n int) {
	d.built, d.budget = 0, limits.Values(n)
	d.merged, d.mergeBudget = 0, limits.Merges(n)
	d.meter = nil
	d.text = &aliasText{budget: limits.Text(n)}
	d.strs.Share(false)
	d.expanding, d.expanded = nil, nil
}

// aliasMeter returns the meter of the documents being decoded.
func (d *Decoder) aliasMeter() *astutils.AliasMeter {
	if d.meter == nil {
		d.meter = astutils.NewAliasMeter(func(n *ast.AliasNode) ast.Node {
			target, _ := d.aliasTarget(n)

			return target
		})
	}

	return d.meter
}

// countMerges counts the entries read by the "<<" keys of a document, through its aliases, before the decode reads
// them. It returns an error past limits.Merges.
func (d *Decoder) countMerges(body ast.Node) error {
	if d.mergeBudget == 0 {
		return nil
	}
	d.merged = limits.Add(d.merged, d.aliasMeter().MergeCost(body).Held)
	if d.merged > d.mergeBudget {
		return yamlerrors.NewExcessiveMerging(d.merged, d.mergeBudget, d.meter.LastAlias())
	}

	return nil
}

// countAlias counts the values under target, which the decode reads again for alias. The values of an alias inside
// target count when the decode reaches it.
func (d *Decoder) countAlias(alias *ast.AliasNode, target ast.Node) {
	if d.budget == 0 {
		return
	}
	if d.expanding == nil {
		d.expanded = alias
	}
	d.text.follow(d.expanded.GetToken())
	d.strs.Share(true)
	d.built = limits.Add(d.built, d.aliasMeter().TargetValues(target))
}

// isOverBudget reports whether the decode has built more values for the aliases than budget allows.
func (d *Decoder) isOverBudget() bool {
	return d.budget > 0 && d.built > d.budget
}

// refuseOverBudget returns the error for a decode past its budget.
//
// The error names an alias, as the walk does, and not the current node,
// which may be in an anchored tree of another document.
// It names the outermost alias being read through, or else the last one read:
// getMapNode and getArrayNode follow an alias without setting expanding.
func (d *Decoder) refuseOverBudget(at ast.Node) error {
	switch {
	case d.expanding != nil:
		at = d.expanding
	case d.expanded != nil:
		at = d.expanded
	}
	var tk *token.Token
	if at != nil {
		tk = at.GetToken()
	}

	return yamlerrors.NewExcessiveAliasing(d.built, d.budget, tk)
}

func (d *Decoder) castToFloat(v any) any {
	return codecutils.CastToFloatValue(v)
}

func (d *Decoder) mapKeyNodeToString(node ast.MapKeyNode) (string, error) {
	key, err := d.nodeToValue(node)
	if err != nil {
		return "", err
	}

	name, err := astutils.MapKeyString(node, key)
	if err != nil {
		return "", err
	}

	return d.strs.Clone(name), nil
}

// mapKeyNodeToValue returns the key of a [MapSlice] entry.
//
// It returns the resolved value of the key, as for a map[any]any:
// an integer for "1:", a float for "1.0:", nil for "null:".
// Do not return the key's text.
// YAML 1.2.2 section 3.2.1.1 makes a string and a float two keys.
// By text, `"1.0": a` and `1.0: b` would be one key, and a merge would let one override the other.
//
// [UseStringKeys] selects the text instead, for every scalar.
// In both cases, astutils.MapKeyString rejects a collection:
// a MapSlice key must be comparable, and Go cannot compare a slice or a map.
func (d *Decoder) mapKeyNodeToValue(node ast.MapKeyNode) (any, error) {
	key, err := d.nodeToValue(node)
	if err != nil {
		return nil, err
	}
	if d.useStringKeys || !codecutils.HashableKey(key) {
		name, err := astutils.MapKeyString(node, key)
		if err != nil {
			return nil, err
		}

		return d.strs.Clone(name), nil
	}

	return key, nil
}

// setToMapValue fills m from node.
//
// merged marks entries that come from a "<<" and not from the mapping itself.
// A mapping's own keys take precedence over the merged ones, on either side of the "<<",
// and an earlier "<<" over a later one.
// So setToMapValue writes a merged key only when m does not hold it yet.
// keyToNodeMap applies the same rule for a struct.
// Without it, "x: 9" over "<<: *a" would take the merged x, and "<<: [*a, *b]" the value of b.
func (d *Decoder) setToMapValue(node ast.Node, m *codecutils.KeyedMap, merged bool) error {
	d.stepIn()
	defer d.stepOut()
	if d.isExceededMaxDepth() {
		return yamlerrors.ErrExceededMaxDepth
	}

	d.setPathToCommentMap(node)
	switch n := node.(type) {
	case *ast.MappingValueNode:
		if n.Key.IsMergeKey() {
			return d.eachMergedEntry([]ast.Node{n.Value}, func(entry *ast.MappingValueNode) error {
				if entry.Key.IsMergeKey() {
					d.setPathToCommentMap(entry)

					return nil
				}

				return d.setToMapValue(entry, m, true)
			})
		}
		key, err := d.mapKeyNodeToValue(n.Key)
		if err != nil {
			return err
		}
		if m.FloatErr == nil {
			m.FloatErr = d.refuseFloatCollision(&m.Floats, key, n.Key)
		}
		if merged && m.Holds(key) {
			return nil
		}

		v, err := d.nodeToValue(n.Value)
		if err != nil {
			if errors.Is(err, yamlerrors.ErrDuplicateKey) {
				// Keep the value as decoded up to its own repeat.
				m.Put(key, v)
			}

			return err
		}
		m.Put(key, v)
	case *ast.MappingNode:
		return astutils.EachEntryOwnFirst(n, func(value ast.Node, isMerge bool) error {
			return d.setToMapValue(value, m, merged || isMerge)
		})
	case *ast.AnchorNode:
		anchorName := n.Name.GetToken().Value
		d.anchorNodeMap[anchorName] = n.Value
	}
	return nil
}

// setToOrderedMapValue fills m from node, reading merged as [Decoder.setToMapValue] does.
//
// It replaces the value of a key already present in place, and does not append the key again.
// "x: 9" after "<<: *a" gives one entry holding 9, at the position of the x that the merge brought in.
// Appending would give a MapSlice with x twice, which json.Marshal writes as a repeated member.
func (d *Decoder) setToOrderedMapValue(node ast.Node, m *orderedBuilder, merged bool) error {
	d.stepIn()
	defer d.stepOut()
	if d.isExceededMaxDepth() {
		return yamlerrors.ErrExceededMaxDepth
	}

	d.setPathToCommentMap(node)
	switch n := node.(type) {
	case *ast.MappingValueNode:
		if n.Key.IsMergeKey() {
			return d.eachMergedEntry([]ast.Node{n.Value}, func(entry *ast.MappingValueNode) error {
				if entry.Key.IsMergeKey() {
					d.setPathToCommentMap(entry)

					return nil
				}

				return d.setToOrderedMapValue(entry, m, true)
			})
		}
		key, err := d.mapKeyNodeToValue(n.Key)
		if err != nil {
			return err
		}
		if m.floatErr == nil {
			m.floatErr = d.refuseFloatCollision(&m.floats, key, n.Key)
		}
		if merged && m.holds(key) {
			return nil
		}
		value, err := d.nodeToValue(n.Value)
		if err != nil {
			if errors.Is(err, yamlerrors.ErrDuplicateKey) {
				// Keep the value as decoded up to its own repeat.
				_ = m.set(key, value)
			}

			return err
		}

		return m.set(key, value)
	case *ast.MappingNode:
		return astutils.EachEntryOwnFirst(n, func(value ast.Node, isMerge bool) error {
			return d.setToOrderedMapValue(value, m, merged || isMerge)
		})
	}
	return nil
}

func (d *Decoder) setPathToCommentMap(node ast.Node) {
	if node == nil {
		return
	}
	if d.toCommentMap == nil {
		return
	}
	astutils.EachComment(node, func(path string, place astutils.CommentPlace, texts []string) {
		d.addCommentToMap(path, &Comment{Texts: texts, Position: commentPositionOf(place)})
	})
}

// commentPositionOf returns the CommentMap position of a comment found by astutils.EachComment at place.
func commentPositionOf(place astutils.CommentPlace) CommentPosition {
	switch place {
	case astutils.LinePlace:
		return CommentLinePosition
	case astutils.FootPlace:
		return CommentFootPosition
	default:
		return CommentHeadPosition
	}
}

func (d *Decoder) addCommentToMap(path string, comment *Comment) {
	for _, c := range d.toCommentMap[path] {
		if c.Position == comment.Position {
			// The comment is already in the map.
			return
		}
	}
	d.toCommentMap[path] = append(d.toCommentMap[path], comment)
	sort.Slice(d.toCommentMap[path], func(i, j int) bool {
		return d.toCommentMap[path][i].Position < d.toCommentMap[path][j].Position
	})
}

//nolint:gocyclo,cyclop,maintidx,gocognit // one case per node kind, and the tag case one per ast.TagNode.Resolve verdict
func (d *Decoder) nodeToValue(node ast.Node) (any, error) {
	d.stepIn()
	defer d.stepOut()
	if d.isExceededMaxDepth() {
		return nil, yamlerrors.ErrExceededMaxDepth
	}
	if d.isOverBudget() {
		return nil, d.refuseOverBudget(node)
	}

	d.setPathToCommentMap(node)
	switch n := node.(type) {
	case *ast.NullNode:
		return nil, nil
	case *ast.StringNode:
		return d.strs.Value(n.Value), nil
	case *ast.IntegerNode:
		return n.GetValue(), nil
	case *ast.FloatNode:
		return n.GetValue(), nil
	case *ast.BoolNode:
		return n.GetValue(), nil
	case *ast.InfinityNode:
		return n.GetValue(), nil
	case *ast.NanNode:
		return n.GetValue(), nil
	case *ast.TagNode:
		// ast.TagNode.Resolve decides how the tag applies to the node.
		// The converter in codec/tojson.go calls it too,
		// so that both agree about "!!timestamp not-a-date" and about "!!binary" on an empty node.
		res := n.Resolve()

		switch res.Verdict {
		case ast.TagUnresolved:
			// A local tag such as "!Ref", a foreign one, or a name YAML's type repository does not define.
			// YAML 1.2.2 section 6.9.1 leaves it to the application, so read the node by its kind.
			v, err := d.nodeToValue(n.Value)
			if err != nil || !res.Empty {
				return v, err
			}

			// The empty node under such a tag is a scalar with no characters (section 7.2).
			// Only the core schema resolves an untagged empty node to null,
			// so "k: !a" is the empty string, like "k: !a ''".
			// Reading it as null would give one node two values depending on its scalar style,
			// which section 3.3.2 forbids.
			v = d.strs.Value("")
			if anchor, anchored := n.Value.(*ast.AnchorNode); anchored {
				d.anchorValueMap[anchor.Name.GetToken().Value] = reflect.ValueOf(v)
			}

			return v, nil
		case ast.TagKindMismatch:
			return nil, yamlerrors.NewSyntax(
				fmt.Sprintf("%s does not support this kind of node", res.Tag), n.GetToken())
		case ast.TagValueMismatch:
			if res.Lax {
				// Under parser.WithLaxTags, the source text of the scalar replaces a value the tag cannot read.
				return d.strs.Value(res.Text), nil
			}

			return nil, yamlerrors.NewSyntax(
				fmt.Sprintf("cannot read %q as %s", res.Text, res.Tag), tagErrorToken(n))
		default:
			// Nothing to do.
		}

		v, err := d.taggedValue(n, res)
		if err != nil {
			return nil, err
		}

		// A tag and an anchor belong to one node, in either order (section 6.9), so the anchor names the tagged value.
		// Record it here: the AnchorNode case below runs first, and records the node under the tag, without its tag.
		// For "a: !!int &a1 \"5\"", an alias "b: *a1" would then read the string "5" where a reads 5.
		if anchor, anchored := n.Value.(*ast.AnchorNode); anchored && v != nil {
			d.anchorValueMap[anchor.Name.GetToken().Value] = reflect.ValueOf(v)
		}

		return v, nil
	case *ast.AnchorNode:
		anchorName := n.Name.GetToken().Value

		// The node may hold an alias to this anchor, so set the anchor's node to nil first.
		d.anchorNodeMap[anchorName] = nil
		leave := d.enterAnchor(anchorName)
		anchorValue, err := d.nodeToValue(n.Value)
		leave()
		if err != nil {
			delete(d.anchorNodeMap, anchorName)
			return nil, err
		}
		d.anchorNodeMap[anchorName] = n.Value
		d.anchorValueMap[anchorName] = reflect.ValueOf(anchorValue)
		return anchorValue, nil
	case *ast.AliasNode:
		text := n.Value.String()
		if d.openAnchors[text] > 0 {
			// The alias is inside its own anchored node, directly or through another anchor.
			// The parser accepts that document, and its tree holds a cycle, because the YAML representation is a graph.
			// A decoded Go value cannot hold one.
			// Returning nil would give a mapping with a null in it and no error.
			return nil, yamlerrors.NewRecursiveAlias(text, n.Value.GetToken())
		}
		if v, exists := d.anchorValueMap[text]; exists && d.shareAliases {
			// ShareAliases: every alias of the anchor gets the same Go value.
			if !v.IsValid() {
				return nil, nil
			}

			return v.Interface(), nil
		}
		if target, _ := d.aliasTarget(n); target != nil {
			// Decode the node again, and do not return its earlier value.
			// Two aliases of one anchor must give two Go values:
			// a caller who writes through one must not change the other.
			//
			// limits.Values bounds what this costs.
			d.countAlias(n, target)
			if d.expanding == nil {
				d.expanding, d.expanded = n, n
				defer func() { d.expanding = nil }()
			}

			return d.nodeToValue(target)
		}
		if v, exists := d.anchorValueMap[text]; exists {
			// There is no node to read:
			// the anchor comes from ReferenceFiles, and has a value but no tree in this document.
			if !v.IsValid() {
				return nil, nil
			}
			return v.Interface(), nil
		}
		return nil, yamlerrors.NewUnknownAnchor(text, n.Value.GetToken())
	case *ast.LiteralNode:
		return d.strs.Value(n.Value.Value), nil
	case *ast.MappingKeyNode:
		return d.nodeToValue(n.Value)
	case *ast.MappingValueNode:
		if n.Key.IsMergeKey() {
			return d.mergeKeyValue(n.Value)
		}
		if d.useOrderedMap {
			key, err := d.mapKeyNodeToValue(n.Key)
			if err != nil {
				return nil, err
			}
			v, err := d.nodeToValue(n.Value)
			if err != nil {
				return nil, err
			}
			var m MapSlice
			if err := m.Set(key, v); err != nil {
				return nil, err
			}

			return m, nil
		}
		key, err := d.mapKeyNodeToString(n.Key)
		if err != nil {
			return nil, err
		}
		v, err := d.nodeToValue(n.Value)
		if err != nil {
			return nil, err
		}
		return map[string]any{key: v}, nil
	case *ast.MappingNode:
		// Under UseStringKeys, an any keys its entries by name.
		// A repeat stops the document after this mapping, as on the walk:
		// decode the entries first, keep the last value of the repeated key, and return the mapping beside the error.
		repeatErr := astutils.RefuseRepeats(n, d.useStringKeys)
		if d.useOrderedMap {
			var m orderedBuilder
			if len(n.Values) > 0 {
				m.items = make([]MapItem, 0, len(n.Values))
			}
			if err := astutils.EachEntryOwnFirst(n, func(value ast.Node, isMerge bool) error {
				if isMerge && repeatErr != nil {
					// The walk merges nothing once it finds a repeat.
					return repeatErr
				}

				return skipUnhashableBeside(repeatErr, d.setToOrderedMapValue(value, &m, isMerge))
			}); err != nil {
				if errors.Is(err, yamlerrors.ErrDuplicateKey) {
					return m.value(), err
				}

				return nil, err
			}
			return m.value(), cmp.Or(repeatErr, m.floatErr)
		}
		m := codecutils.NewKeyedMap(len(n.Values))
		if err := astutils.EachEntryOwnFirst(n, func(value ast.Node, isMerge bool) error {
			if isMerge && repeatErr != nil {
				// The walk merges nothing once it finds a repeat.
				return repeatErr
			}

			return skipUnhashableBeside(repeatErr, d.setToMapValue(value, m, isMerge))
		}); err != nil {
			if errors.Is(err, yamlerrors.ErrDuplicateKey) {
				return m.Value(), err
			}

			return nil, err
		}
		return m.Value(), cmp.Or(repeatErr, m.FloatErr)
	case *ast.SequenceNode:
		v := make([]any, 0, len(n.Values))
		for _, value := range n.Values {
			vv, err := d.nodeToValue(value)
			if err != nil {
				if errors.Is(err, yamlerrors.ErrDuplicateKey) {
					// Keep the element as decoded up to its own repeat, and the sequence up to that element.
					return append(v, vv), err
				}

				return nil, err
			}
			v = append(v, vv)
		}
		return v, nil
	}
	return nil, nil
}

// mergeSequence returns the sequence under node, the value of a "<<", through an anchor, an alias or a tag.
// It returns nil for any other node.
// It records an anchor it goes through, as getMapNode does.
func (d *Decoder) mergeSequence(node ast.Node) *ast.SequenceNode {
	for {
		switch n := node.(type) {
		case *ast.SequenceNode:
			return n
		case *ast.AnchorNode:
			d.anchorNodeMap[n.Name.GetToken().Value] = n.Value
			node = n.Value
		case *ast.AliasNode:
			target, _ := d.aliasTarget(n)
			if target == nil {
				// getMapNode returns the unknown anchor error.
				return nil
			}
			node = target
		case *ast.TagNode:
			node = n.Value
		default:
			return nil
		}
	}
}

// refuseMergeTags returns an error for an invalid tag on the value of a "<<".
// See mergeTagError.
func (d *Decoder) refuseMergeTags(node ast.Node) error {
	return mergeTagError(node, func(n *ast.AliasNode) ast.Node {
		target, _ := d.aliasTarget(n)

		return target
	})
}

// mergeTagError returns an error for a tag that does not fit its node, on value, the value of a "<<",
// or on an element of its sequence.
// It is the error taggedValue returns for the same node decoded as a value.
// It reads the tags through anchors, and through aliases with target, which returns the node of an alias, or nil.
//
// A tag naming another kind than its node, such as "!!seq" on a mapping, is an error. So is an "!!omap" that is
// not a sequence of one-entry mappings with no key repeated across them. A valid "!!omap" merges as the sequence of
// mappings it is written as.
//
// The decoder and jsonTokener both call it, so they accept the same tags on a merge.
func mergeTagError(value ast.Node, target func(*ast.AliasNode) ast.Node) error {
	core, err := underMergeTags(value, target)
	if err != nil {
		return err
	}
	if seq, isSeq := core.(*ast.SequenceNode); isSeq {
		for _, one := range seq.Values {
			if _, err := underMergeTags(one, target); err != nil {
				return err
			}
		}
	}

	return nil
}

// underMergeTags returns the node under the anchors, aliases and tags of node,
// or an error for the first tag that does not fit.
// See mergeTagError.
// It returns nil for an alias with no node.
func underMergeTags(node ast.Node, target func(*ast.AliasNode) ast.Node) (ast.Node, error) {
	for range maxMergeWrappers {
		switch n := node.(type) {
		case *ast.AnchorNode:
			node = n.Value
		case *ast.AliasNode:
			node = target(n)
		case *ast.TagNode:
			res := n.Resolve()
			if res.Verdict == ast.TagKindMismatch {
				return nil, yamlerrors.NewSyntax(fmt.Sprintf("%s does not support this kind of node", res.Tag), n.GetToken())
			}
			if res.Tag == token.OrderedMapTag {
				if err := refuseBadOrderedMap(n); err != nil {
					return nil, err
				}
			}
			node = n.Value
		default:
			return node, nil
		}
	}

	return node, nil
}

// maxMergeWrappers bounds the aliases underMergeTags follows.
// An alias to an anchor around itself would otherwise loop forever.
// The parser rejects such a document, so this is only a safeguard.
const maxMergeWrappers = 64

// refuseBadOrderedMap returns an error for n, tagged "!!omap", when it is not an ordered map.
func refuseBadOrderedMap(n *ast.TagNode) error {
	seq, entries, ordered := ast.OrderedMapOf(n)
	if !ordered {
		return astutils.NotAnOrderedMap(n.Value)
	}
	for _, entry := range entries {
		if err := astutils.RefuseDuplicateKeys(entry); err != nil {
			return err
		}
	}

	return astutils.RefuseOrderedMapDuplicates(seq)
}

func (d *Decoder) getMapNode(node ast.Node, isMerge bool) (ast.MapNode, error) {
	return d.mapNodeOf(node, isMerge, true)
}

// decodableMapNode returns the mapping under node, as getMapNode does, but accepts a repeated key.
//
// decodeMap and rangeMapEntries call it.
// They decode the mapping first and return the error of the repeat after,
// so the caller keeps the decoded mapping, as on the walk.
func (d *Decoder) decodableMapNode(node ast.Node, isMerge bool) (ast.MapNode, error) {
	return d.mapNodeOf(node, isMerge, false)
}

// mapNodeOf returns the mapping under node, through its anchors, aliases and tags.
// With refuse, a mapping that repeats a key is an error.
func (d *Decoder) mapNodeOf(node ast.Node, isMerge, refuse bool) (ast.MapNode, error) {
	d.stepIn()
	defer d.stepOut()
	if d.isExceededMaxDepth() {
		return nil, yamlerrors.ErrExceededMaxDepth
	}

	if node == nil {
		// The parse did not finish this node, such as the value of a tag
		// when the document ends inside a flow collection.
		// The walk passes such a node as the parse fails, and the decode returns the parse error.
		return nil, yamlerrors.NewSyntax("a mapping holds no node", nil)
	}
	if refuse {
		if err := astutils.RefuseDuplicateKeys(node); err != nil {
			return nil, err
		}
	}

	switch n := node.(type) {
	case ast.MapNode:
		return n, nil
	case *ast.AnchorNode:
		anchorName := n.Name.GetToken().Value
		d.anchorNodeMap[anchorName] = n.Value
		return d.mapNodeOf(n.Value, isMerge, refuse)
	case *ast.AliasNode:
		target, name := d.aliasTarget(n)
		if target == nil {
			return nil, yamlerrors.NewUnknownAnchor(name, n.GetToken())
		}
		d.countAlias(n, target)
		return d.mapNodeOf(target, isMerge, refuse)
	case *ast.TagNode:
		return d.mapNodeOf(n.Value, isMerge, refuse)
	case *ast.SequenceNode:
		if !isMerge {
			return nil, yamlerrors.NewUnexpectedNodeType(node.Type(), ast.MappingType, node.GetToken())
		}
		var mapNodes []ast.MapNode
		for _, value := range n.Values {
			mapNode, err := d.getMapNode(value, false)
			if err != nil {
				return nil, err
			}
			mapNodes = append(mapNodes, mapNode)
		}
		return ast.SequenceMergeValue(mapNodes...), nil
	}
	return nil, yamlerrors.NewUnexpectedNodeType(node.Type(), ast.MappingType, node.GetToken())
}

// aliasTarget returns the node an alias refers to, and the name in the alias.
//
// It reads [ast.AliasNode.Target], which the parser sets, so it works for a node passed on its own,
// as DecodeFromNode and expressions.Path.Read receive one.
// anchorNodeMap is built from a whole file, and does not hold an anchor outside that node.
//
// It reads anchorNodeMap only for a tree that was not parsed: one built by hand or by the encoder.
func (d *Decoder) aliasTarget(n *ast.AliasNode) (ast.Node, string) {
	name := n.Value.GetToken().Value
	if n.Target != nil {
		return n.Target, name
	}

	return d.anchorNodeMap[name], name
}

func (d *Decoder) getArrayNode(node ast.Node) (*ast.SequenceNode, error) {
	d.stepIn()
	defer d.stepOut()
	if d.isExceededMaxDepth() {
		return nil, yamlerrors.ErrExceededMaxDepth
	}

	if node == nil {
		// The parse did not finish this node.
		// See mapNodeOf.
		return nil, nil
	}
	if _, ok := node.(*ast.NullNode); ok {
		return nil, nil
	}
	if anchor, ok := node.(*ast.AnchorNode); ok {
		return d.getArrayNode(anchor.Value)
	}
	if alias, ok := node.(*ast.AliasNode); ok {
		target, name := d.aliasTarget(alias)
		if target == nil {
			return nil, yamlerrors.NewUnknownAnchor(name, alias.GetToken())
		}
		d.countAlias(alias, target)
		return d.getArrayNode(target)
	}
	if tag, ok := node.(*ast.TagNode); ok {
		return d.getArrayNode(tag.Value)
	}
	arrayNode, ok := node.(*ast.SequenceNode)
	if !ok {
		return nil, yamlerrors.NewUnexpectedNodeType(node.Type(), ast.SequenceType, node.GetToken())
	}
	return arrayNode, nil
}

// binaryBytes returns the bytes of a "!!binary" node.
// It returns false for any other node.
//
// decodeSlice and decodeArray call it, because a []byte is the Go type for the tag.
// Reading the node as a sequence would return `string was used where sequence is expected`.
func (d *Decoder) binaryBytes(node ast.Node) ([]byte, bool) {
	switch n := node.(type) {
	case *ast.AnchorNode:
		return d.binaryBytes(n.Value)
	case *ast.AliasNode:
		target, _ := d.aliasTarget(n)
		if target == nil {
			return nil, false
		}

		return d.binaryBytes(target)
	case *ast.TagNode:
		res := n.Resolve()
		if res.Tag != token.BinaryTag || res.Verdict != ast.TagResolved {
			return nil, false
		}
		if res.Empty {
			// "k: !!binary" with nothing after it gives the tag's default value, which is empty.
			// See tagZero.
			return []byte{}, true
		}
		b, err := base64.StdEncoding.DecodeString(token.CanonicalBase64(res.Text))

		return b, err == nil
	default:
		return nil, false
	}
}

// mergeKeyValue decodes the mapping of a "<<" into a value of its own.
// Under UseOrderedMap, the value is a MapSlice.
func (d *Decoder) mergeKeyValue(node ast.Node) (any, error) {
	if d.useOrderedMap {
		var m orderedBuilder
		err := d.eachMergedEntry([]ast.Node{node}, func(entry *ast.MappingValueNode) error {
			if entry.Key.IsMergeKey() {
				return nil
			}

			return d.setToOrderedMapValue(entry, &m, true)
		})

		return m.value(), err
	}
	m := codecutils.NewKeyedMap(0)
	err := d.eachMergedEntry([]ast.Node{node}, func(entry *ast.MappingValueNode) error {
		if entry.Key.IsMergeKey() {
			return nil
		}

		return d.setToMapValue(entry, m, true)
	})
	if err != nil {
		return nil, err
	}

	return m.Value(), nil
}

func (d *Decoder) convertValue(v reflect.Value, typ reflect.Type, src ast.Node) (reflect.Value, error) {
	if converted, ok := codecutils.ConvertBigNumber(v, typ); ok {
		return converted, nil
	}
	if codecutils.IsBigNumber(v) && codecutils.IsFloatKind(typ.Kind()) {
		return reflect.Value{}, yamlerrors.NewOverflow(typ, fmt.Sprint(v.Interface()), src.GetToken())
	}
	if typ.Kind() != reflect.String {
		return codecutils.ConvertToKind(v, typ, src)
	}
	// Cast the value to a string.
	var strVal string
	switch v.Type().Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		strVal = strconv.FormatInt(v.Int(), 10)
	case reflect.Float32, reflect.Float64:
		strVal = fmt.Sprint(v.Float())
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		strVal = strconv.FormatUint(v.Uint(), 10)
	case reflect.Bool:
		strVal = strconv.FormatBool(v.Bool())
	case reflect.Struct:
		// Write a timestamp as its instant in RFC 3339, in its own zone, as ast.KeyName and ToJSON do.
		// "2001-12-14" under YAML 1.1 is "2001-12-14T00:00:00Z".
		t, isTime := reflect.TypeAssert[time.Time](v)
		if !isTime {
			return reflect.Zero(typ), yamlerrors.NewTypeMismatch(typ, v.Type(), src.GetToken())
		}
		strVal = t.Format(time.RFC3339Nano)
	default:
		if !v.Type().ConvertibleTo(typ) {
			return reflect.Zero(typ), yamlerrors.NewTypeMismatch(typ, v.Type(), src.GetToken())
		}
		return v.Convert(typ), nil
	}

	val := reflect.ValueOf(strVal)
	if val.Type() != typ {
		// Handle named types, such as `type MyString string`.
		val = val.Convert(typ)
	}
	return val, nil
}

// tagMode returns the encoding/json rules this decoder adds to the `yaml`
// tag. With neither option set, the mode matches go.yaml.in/yaml/v3 exactly.
func (d *Decoder) tagMode() structfields.Mode {
	mode := structfields.YAMLTags
	if d.useJSONTags {
		mode |= structfields.JSONTags
	}
	if d.useInferredNames {
		mode |= structfields.InferredNames
	}

	return mode
}

func (d *Decoder) deleteStructKeys(structType reflect.Type, unknownFields map[string]ast.Node) error {
	for structType.Kind() == reflect.Pointer {
		structType = structType.Elem()
	}
	if structType.Kind() == reflect.Map {
		// A `,inline` map takes every entry that matches no field,
		// so a mapping read into this struct leaves no unknown field.
		clear(unknownFields)

		return nil
	}
	if structType.Kind() != reflect.Struct {
		return nil
	}

	structFieldMap, err := structfields.MapOf(structType, d.tagMode())
	if err != nil {
		return err
	}

	for field := range structType.Fields() {
		if structfields.Ignored(field, d.tagMode()) {
			continue
		}

		structField, exists := structFieldMap[field.Name]
		if !exists {
			continue
		}

		if structField.IsInline {
			_ = d.deleteStructKeys(field.Type, unknownFields)
		} else {
			delete(unknownFields, structField.RenderName)
		}
	}
	return nil
}

// unmarshalableDocument renders node as a document, for an unmarshaler that takes bytes.
//
// When the document was read under YAML 1.1, the text opens with "%YAML 1.1".
// A nested Unmarshal then reads the fragment under the same version: "<<" merges and "yes" is true.
// Without that line, the fragment would parse as 1.2, and a merge inside it would be an ordinary key named "<<".
//
// The text holds every alias written out, so unmarshalableDocument counts their
// values first, and returns an error past limits.Values.
func (d *Decoder) unmarshalableDocument(node ast.Node) ([]byte, error) {
	if d.budget > 0 {
		d.built = limits.Add(d.built, d.aliasMeter().AliasValues(node))
		if d.isOverBudget() {
			return nil, yamlerrors.NewExcessiveAliasing(d.built, d.budget, d.meter.LastAlias())
		}
	}
	doc := format.NodeWithResolvedAlias(node, d.anchorNodeMap)
	if err := d.text.add(len(doc)); err != nil {
		return nil, err
	}
	if d.docSchema == token.Schema11 {
		return []byte("%YAML 1.1\n---\n" + doc), nil
	}
	return []byte(doc), nil
}

// unmarshalableText decodes node as a string field would, for an
// encoding.TextUnmarshaler: under the document's YAML version, through its
// anchors, and with an error at the node's own position.
//
// Do not render the node back to text and decode that as a document: it would be read under YAML 1.2, and from line 1.
// Under 1.1, "yes" would reach UnmarshalText as "yes" where a string field holds "true",
// and a "!!timestamp" that the string field accepts would be rejected.
func (d *Decoder) unmarshalableText(node ast.Node) ([]byte, error) {
	var v string
	if err := d.decodeValue(reflect.ValueOf(&v).Elem(), node); err != nil {
		return nil, err
	}
	if err := d.text.add(len(v)); err != nil {
		return nil, err
	}
	return []byte(v), nil
}

func (d *Decoder) existsTypeInCustomUnmarshalerMap(t reflect.Type) bool {
	if _, exists := d.customUnmarshalerMap[t]; exists {
		return true
	}

	customUnmarshalerMx.RLock()
	_, exists := customUnmarshalerMap[t]
	customUnmarshalerMx.RUnlock()

	return exists
}

func (d *Decoder) unmarshalerFromCustomUnmarshalerMap(t reflect.Type) (func(any, []byte) error, bool) {
	if unmarshaler, exists := d.customUnmarshalerMap[t]; exists {
		return unmarshaler, exists
	}

	customUnmarshalerMx.RLock()
	defer customUnmarshalerMx.RUnlock()
	if unmarshaler, exists := customUnmarshalerMap[t]; exists {
		return unmarshaler, exists
	}
	return nil, false
}

func (d *Decoder) canDecodeByUnmarshaler(dst reflect.Value) bool {
	ptrValue := dst.Addr()
	if d.existsTypeInCustomUnmarshalerMap(ptrValue.Type()) {
		return true
	}

	return decodesItself(ptrValue, d.useJSONUnmarshaler)
}

// decodesItself reports whether the value ptr points to decodes itself, through an interface it implements,
// or has a type the decoder reads specially.
// A json.Unmarshaler counts only with useJSONUnmarshaler.
func decodesItself(ptr reflect.Value, useJSONUnmarshaler bool) bool {
	if v3NodeHook(ptr.Type()) != nil {
		// UnmarshalYAML(*yaml.Node), go.yaml.in/yaml/v3's own hook.
		return true
	}
	switch ptr.Interface().(type) {
	case *MapSlice, *MapSliceSeq, *MapItem, *Base64:
		// The decoder reads these itself, before it checks any interface they implement.
		// [UseJSONUnmarshaler] is a last resort, like [UseJSONMarshaler].
		// A MapSlice read through ToJSON would receive JSON keys,
		// which are strings, and lose every key that it keeps distinct by type.
		return false
	case Unmarshaler,
		GoYAMLUnmarshaler,
		NodeUnmarshaler,
		*time.Time,
		*time.Duration,
		encoding.TextUnmarshaler:
		return true
	case jsonUnmarshaler:
		return useJSONUnmarshaler
	}
	return false
}

// decodeByUnmarshaler decodes src into dst with dst's own unmarshaler, or with the function registered for its type.
//
// It returns an error of the unmarshaler as ErrUnmarshaler, with the position of src.
// It returns an error of this package unchanged,
// with its own position, such as a type mismatch from the unmarshal callback of a GoYAMLUnmarshaler.
func (d *Decoder) decodeByUnmarshaler(dst reflect.Value, src ast.Node) error {
	err := d.callUnmarshaler(dst, src)
	if err == nil {
		return nil
	}
	if _, ours := errors.AsType[*yamlerrors.Error](err); ours {
		return err
	}

	return yamlerrors.NewUnmarshaler(err, src.GetToken())
}

func (d *Decoder) callUnmarshaler(dst reflect.Value, src ast.Node) error {
	ptrValue := dst.Addr()
	if unmarshaler, exists := d.unmarshalerFromCustomUnmarshalerMap(ptrValue.Type()); exists {
		b, err := d.unmarshalableDocument(src)
		if err != nil {
			return err
		}
		if err := unmarshaler(ptrValue.Interface(), b); err != nil {
			return err
		}
		return nil
	}
	if layout := v3NodeHook(ptrValue.Type()); layout != nil {
		return d.callV3NodeHook(ptrValue, layout, src)
	}
	iface := ptrValue.Interface()

	if unmarshaler, ok := iface.(Unmarshaler); ok {
		b, err := d.unmarshalableDocument(src)
		if err != nil {
			return err
		}
		if err := unmarshaler.UnmarshalYAML(b); err != nil {
			return err
		}
		return nil
	}

	if unmarshaler, ok := iface.(GoYAMLUnmarshaler); ok {
		if err := unmarshaler.UnmarshalYAML(func(v any) error {
			rv := reflect.ValueOf(v)
			if !codecutils.IsPointer(rv) {
				return yamlerrors.ErrDecodeRequiredPointerType
			}
			if err := d.decodeValue(rv.Elem(), src); err != nil {
				return err
			}
			return nil
		}); err != nil {
			return err
		}
		return nil
	}

	if unmarshaler, ok := iface.(NodeUnmarshaler); ok {
		if err := unmarshaler.UnmarshalYAML(src); err != nil {
			return err
		}

		return nil
	}

	if _, ok := iface.(*time.Time); ok {
		return d.decodeTime(dst, src)
	}

	if _, ok := iface.(*time.Duration); ok {
		return d.decodeDuration(dst, src)
	}

	// textErr holds the error of converting the node to text.
	// Return it when no other interface reads the node:
	// "!!timestamp nope" into a TextUnmarshaler is rejected because it is not a valid timestamp.
	var textErr error
	if unmarshaler, isText := iface.(encoding.TextUnmarshaler); isText {
		b, err := d.unmarshalableText(src)
		if err == nil {
			return unmarshaler.UnmarshalText(b)
		}
		textErr = err
	}

	if d.useJSONUnmarshaler {
		if unmarshaler, ok := iface.(jsonUnmarshaler); ok {
			return d.unmarshalJSON(unmarshaler, src)
		}
	}
	if textErr != nil {
		return textErr
	}

	return errors.New("does not implemented GoYAMLUnmarshaler")
}

// unmarshalJSON converts src to a JSON document and passes it to unmarshaler.
func (d *Decoder) unmarshalJSON(unmarshaler jsonUnmarshaler, src ast.Node) error {
	b, err := d.unmarshalableDocument(src)
	if err != nil {
		return err
	}
	jsonBytes, err := ToJSON(b)
	if err != nil {
		return err
	}

	return unmarshaler.UnmarshalJSON(bytes.TrimRight(jsonBytes, "\n"))
}

//nolint:gocyclo,cyclop,maintidx,gocognit // one case per reflect.Kind of the destination
func (d *Decoder) decodeValue(dst reflect.Value, src ast.Node) error {
	d.stepIn()
	defer d.stepOut()
	if d.isExceededMaxDepth() {
		return yamlerrors.ErrExceededMaxDepth
	}
	if d.isOverBudget() {
		return d.refuseOverBudget(src)
	}
	if !dst.IsValid() {
		return nil
	}
	if layout := v3NodeLayoutOf(dst.Type()); layout != nil {
		// A yaml.Node of go.yaml.in/yaml/v3 receives the node itself, with its anchor or alias, as in v3.
		dst.Set(d.newV3NodeBuilder(layout).build(src).Elem())

		return nil
	}

	if src.Type() == ast.AnchorType {
		anchor, _ := src.(*ast.AnchorNode)
		anchorName := anchor.Name.GetToken().Value
		leave := d.enterAnchor(anchorName)
		err := d.decodeValue(dst, anchor.Value)
		leave()
		if err != nil {
			return err
		}
		d.anchorValueMap[anchorName] = dst
		return nil
	}
	if d.canDecodeByUnmarshaler(dst) {
		if err := d.decodeByUnmarshaler(dst, src); err != nil {
			return err
		}
		return nil
	}
	valueType := dst.Type()
	switch valueType.Kind() {
	case reflect.Pointer:
		// Allocate a value for a nil pointer, as at the root of "var p *int; Unmarshal(src, &p)".
		// A field is never nil here, because createDecodedNewValue allocates it first.
		// ast.IsNull also detects a null under a tag, such as "!!null null", which src.Type() does not.
		if ast.IsNull(src) {
			// Set the pointer to nil.
			dst.Set(reflect.Zero(valueType))
			return nil
		}
		v := d.createDecodableValue(dst.Type())
		decodeErr := d.decodeValue(v, src)
		castedValue, err := codecutils.CastToAssignableValue(v, dst.Type(), src)
		if err != nil {
			return errors.Join(decodeErr, err)
		}
		// Keep the decoded value, error or not. See createDecodedNewValue.
		dst.Set(castedValue)

		// Return here: the value is written.
		// After the switch, the node would be decoded again, into the pointer type itself,
		// and would return a type mismatch.
		return decodeErr
	case reflect.Interface:
		if dst.Type() == reflect.TypeFor[ast.Node]() {
			dst.Set(reflect.ValueOf(src))
			return nil
		}
		srcVal, err := d.nodeToValue(src)
		if err != nil && !errors.Is(err, yamlerrors.ErrDuplicateKey) {
			return err
		}
		// A repeat is returned beside the value decoded up to it.
		// Keep that value.
		repeatErr := err
		v := reflect.ValueOf(srcVal)
		if v.IsValid() && !v.Type().AssignableTo(valueType) {
			// An interface with methods holds only a type that implements them.
			// Without this check, setting a string into a fmt.Stringer panics.
			return yamlerrors.NewTypeMismatch(valueType, v.Type(), src.GetToken())
		}
		if v.IsValid() {
			dst.Set(v)
		} else {
			dst.Set(reflect.Zero(valueType))
		}

		// Return here: the value is written.
		// After the switch, the node would be decoded and set again.
		return repeatErr
	case reflect.Map:
		if ast.IsNull(src) {
			// A null sets a root map to nil, as for a field. Only a root map reaches here with one:
			// createDecodedNewValue reads a field's null first.
			dst.Set(reflect.Zero(valueType))

			return nil
		}

		return d.decodeMap(dst, src)
	case reflect.Array:
		return d.decodeArray(dst, src)
	case reflect.Slice:
		if ast.IsNull(src) {
			// A null sets a root slice to nil, as for a map.
			dst.Set(reflect.Zero(valueType))

			return nil
		}

		return d.decodeSlice(dst, src)
	case reflect.Struct:
		if mapSlice, ok := reflect.TypeAssert[*MapSlice](dst.Addr()); ok {
			return d.decodeMapSlice(mapSlice, src)
		}
		if seq, ok := reflect.TypeAssert[*MapSliceSeq](dst.Addr()); ok {
			return d.decodeOrderedMapSeq(seq, src)
		}
		if mapItem, ok := reflect.TypeAssert[*MapItem](dst.Addr()); ok {
			return d.decodeMapItem(mapItem, src)
		}
		return d.decodeStruct(dst, src)
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		v, err := d.nodeToValue(src)
		if err != nil {
			return err
		}
		switch vv := v.(type) {
		case nil:
			// A null writes nothing, as for a field, and the value keeps what it holds.
			return nil
		case int64:
			if !dst.OverflowInt(vv) {
				dst.SetInt(vv)
				return nil
			}
		case uint64:
			if vv <= math.MaxInt64 && !dst.OverflowInt(int64(vv)) {
				dst.SetInt(int64(vv))
				return nil
			}
		case float64:
			if vv != math.Trunc(vv) {
				return yamlerrors.NewTypeMismatch(valueType, reflect.TypeOf(v), src.GetToken())
			}
			if fitsInt64(vv) && !dst.OverflowInt(int64(vv)) {
				dst.SetInt(int64(vv))
				return nil
			}
		case *big.Int, *big.Float:
			// The AST returns one of these only for a number too large for int64, uint64 or float64,
			// so no integer kind here can hold it.
			// Go on to the overflow error, which names the number.
		case string: // Handle scientific notation.
			i, err := strconv.ParseFloat(vv, 64)
			if err != nil || i != math.Trunc(i) {
				return yamlerrors.NewTypeMismatch(valueType, reflect.TypeOf(v), src.GetToken())
			}
			if fitsInt64(i) && !dst.OverflowInt(int64(i)) {
				dst.SetInt(int64(i))
				return nil
			}
		default:
			return yamlerrors.NewTypeMismatch(valueType, reflect.TypeOf(v), src.GetToken())
		}
		return yamlerrors.NewOverflow(valueType, fmt.Sprint(v), src.GetToken())
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		v, err := d.nodeToValue(src)
		if err != nil {
			return err
		}
		switch vv := v.(type) {
		case nil:
			// A null writes nothing, as for a field, and the value keeps what it holds.
			return nil
		case int64:
			if 0 <= vv && !dst.OverflowUint(uint64(vv)) {
				dst.SetUint(uint64(vv))
				return nil
			}
		case uint64:
			if !dst.OverflowUint(vv) {
				dst.SetUint(vv)
				return nil
			}
		case float64:
			if vv != math.Trunc(vv) {
				return yamlerrors.NewTypeMismatch(valueType, reflect.TypeOf(v), src.GetToken())
			}
			if fitsUint64(vv) && !dst.OverflowUint(uint64(vv)) {
				dst.SetUint(uint64(vv))
				return nil
			}
		case *big.Int, *big.Float:
			// See the signed case above.
		case string: // Handle scientific notation.
			i, err := strconv.ParseFloat(vv, 64)
			if err != nil || i != math.Trunc(i) {
				return yamlerrors.NewTypeMismatch(valueType, reflect.TypeOf(v), src.GetToken())
			}
			if fitsUint64(i) && !dst.OverflowUint(uint64(i)) {
				dst.SetUint(uint64(i))
				return nil
			}

		default:
			return yamlerrors.NewTypeMismatch(valueType, reflect.TypeOf(v), src.GetToken())
		}
		return yamlerrors.NewOverflow(valueType, fmt.Sprint(v), src.GetToken())
	default:
		// Nothing to do.
	}
	srcVal, err := d.nodeToValue(src)
	if err != nil {
		return err
	}
	v := reflect.ValueOf(srcVal)
	if v.IsValid() {
		convertedValue, err := d.convertValue(v, dst.Type(), src)
		if err != nil {
			return err
		}
		dst.Set(convertedValue)
	}
	return nil
}

// fitsInt64 reports whether the whole number f lies in the range of int64.
//
// The bounds are -2^63 and 2^63, which a float64 holds exactly.
// Do not compare with math.MaxInt64: the constant rounds up to 2^63, so 2^63 would pass and int64(f) would wrap.
func fitsInt64(f float64) bool {
	return -(1<<63) <= f && f < 1<<63
}

// fitsUint64 reports whether the whole number f lies in the range of uint64.
// The upper bound is 2^64, for the reason fitsInt64 gives.
func fitsUint64(f float64) bool {
	return 0 <= f && f < 1<<64
}

func (d *Decoder) createDecodableValue(typ reflect.Type) reflect.Value {
	for {
		if typ.Kind() == reflect.Pointer {
			typ = typ.Elem()
			continue
		}
		break
	}
	return reflect.New(typ).Elem()
}

/*
func (d *Decoder) keyToKeyNodeMap(node ast.Node, ignoreMergeKey bool) (map[string]ast.Node, error) {
	m, err := d.keyToNodeMap(node, ignoreMergeKey, func(entry *ast.MappingValueNode) ast.Node { return entry.Key })
	if err != nil {
		return nil, err
	}
	return m, nil
}
*/

// aliasedValue returns the decoded value of the anchor of alias, cast to typ, when the value can be reused.
// Otherwise, it returns the anchored node, for the caller to decode again, or nil for an anchor with no node.
//
// It reuses the decoded value under ShareAliases,
// and when there is no node to decode again, as for an anchor of ReferenceFiles.
func (d *Decoder) aliasedValue(alias *ast.AliasNode, typ reflect.Type) (reflect.Value, ast.Node, bool) {
	target, name := d.aliasTarget(alias)
	if value := d.anchorValueMap[name]; value.IsValid() && (d.shareAliases || target == nil) {
		if v, err := codecutils.CastToAssignableValue(value, typ, alias); err == nil {
			return v, nil, true
		}
	}

	return reflect.Value{}, target, false
}

// nilsOnNull reports whether a null sets a value of kind k to nil: a pointer, a slice or a map, as encoding/json
// and go.yaml.in/yaml/v3 set them. A null leaves a value of any other kind as it stands.
func nilsOnNull(k reflect.Kind) bool {
	switch k {
	case reflect.Pointer, reflect.Slice, reflect.Map:
		return true
	default:
		return false
	}
}

func (d *Decoder) createDecodedNewValue(
	typ reflect.Type, defaultVal reflect.Value, node ast.Node,
) (reflect.Value, error) {
	if alias, aliased := node.(*ast.AliasNode); aliased {
		if d.expanding == nil {
			d.expanding, d.expanded = alias, alias
			defer func() { d.expanding = nil }()
		}
		v, target, reused := d.aliasedValue(alias, typ)
		if reused {
			return v, nil
		}
		if target != nil {
			// Decode the node again, so that two aliases of one anchor give two values.
			// See the AliasNode case of nodeToValue.
			d.countAlias(alias, target)
			node = target
		}
	}
	var newValue reflect.Value
	if ast.IsNull(node) {
		newValue = reflect.New(typ).Elem()
	} else {
		newValue = d.createDecodableValue(typ)
	}
	for defaultVal.Kind() == reflect.Pointer {
		defaultVal = defaultVal.Elem()
	}
	if defaultVal.IsValid() && defaultVal.Type().AssignableTo(newValue.Type()) && (!ast.IsNull(node) || !nilsOnNull(typ.Kind())) {
		// A null keeps the default, unless it sets the value to nil.
		newValue.Set(defaultVal)
	}
	if !ast.IsNull(node) {
		if err := d.decodeValue(newValue, node); err != nil {
			// Decode in place, as encoding/json does,
			// and return the part decoded before the error beside the error, for the caller to write.
			// Without that part, a nested struct would lose its other fields,
			// and a map would lose the entry, because SetMapIndex deletes it for an invalid value.
			if v, castErr := codecutils.CastToAssignableValue(newValue, typ, node); castErr == nil {
				return v, err
			}

			return reflect.Value{}, err
		}
	}
	return codecutils.CastToAssignableValue(newValue, typ, node)
}

func (d *Decoder) keyToNodeMap(node ast.Node, ignoreMergeKey bool, getKeyOrValueNode func(*ast.MappingValueNode) ast.Node) (map[string]ast.Node, error) {
	d.stepIn()
	defer d.stepOut()
	if d.isExceededMaxDepth() {
		return nil, yamlerrors.ErrExceededMaxDepth
	}

	mapNode, err := d.getMapNode(node, false)
	if err != nil {
		return nil, err
	}
	// The map is keyed by name.
	if m, isMapping := mapNode.(*ast.MappingNode); isMapping {
		if err := astutils.RefuseRepeats(m, true); err != nil {
			return nil, err
		}
	}
	keyToNodeMap := map[string]ast.Node{}
	var from []ast.Node
	for _, entry := range astutils.EntriesOf(mapNode) {
		keyNode := entry.Key
		if keyNode.IsMergeKey() {
			if ignoreMergeKey {
				continue
			}
			from = append(from, entry.Value)

			continue
		}

		// Name the entry as decodeStruct does,
		// so that "1: x" goes to an inline map under "1", as it does for a map[string]any.
		// Keeping only the keys that decode to a Go string would return an empty map,
		// and no error, at the first key that does not.
		key, named, err := d.entryName(keyNode)
		if err != nil {
			return nil, err
		}
		if !named {
			// A collection key names no field and no string-keyed entry.
			continue
		}
		// astutils.RefuseRepeats has rejected any repeat the parse does not allow.
		// For an allowed repeat, keep the last value.
		keyToNodeMap[key] = getKeyOrValueNode(entry)
	}

	// A mapping's own keys take precedence over the merged ones, on either side of the "<<",
	// and an earlier "<<" over a later one.
	// Do not report a merged key equal to an own key as a duplicate:
	// it is the override that a merge allows, and each key is written once in its own mapping.
	err = d.eachMergedEntry(from, func(entry *ast.MappingValueNode) error {
		if entry.Key.IsMergeKey() {
			return nil
		}
		key, named, err := d.entryName(entry.Key)
		if err != nil {
			return err
		}
		if _, held := keyToNodeMap[key]; named && !held {
			keyToNodeMap[key] = getKeyOrValueNode(entry)
		}

		return nil
	})
	if err != nil {
		return nil, err
	}

	return keyToNodeMap, nil
}

// tagZero returns the value of a tag with no value under it:
// the empty string for "k: !!str", and no bytes for "k: !!binary".
// [ast.TagNode.Resolve] rejects the empty node under "!!int", "!!float", "!!bool" and "!!timestamp",
// so tagZero never receives those tags.
func tagZero(tag token.ReservedTagKeyword) (any, error) {
	switch tag {
	case token.StringTag:
		return "", nil
	case token.BinaryTag:
		return Base64(""), nil
	default:
		return nil, nil
	}
}

// tagErrorToken returns the token of the node under n, for an error to point at.
// It returns the tag's token when n.Value is nil, as it can be in a tree built by hand.
func tagErrorToken(n *ast.TagNode) *token.Token {
	if n.Value == nil {
		return n.GetToken()
	}

	return n.Value.GetToken()
}

// mergeSource holds the value of a "<<": a mapping, or a sequence of them.
type mergeSource struct {
	node ast.Node
	// element marks an element of a merge sequence, which must be a mapping.
	element bool
	// depth counts the "<<" keys followed to reach the node.
	depth int
}

// eachMergedEntry calls visit for each entry that the "<<" keys of a mapping bring in.
// from holds the values of those keys, in document order.
//
// It calls visit in the order of [merges.Fold].
// A caller that reads the mapping's own entries first,
// and keeps the first entry of each key, then applies the precedence of the merge type.
// eachMergedEntry reads each mapping of a merge sequence whole, with the entries of its own "<<", before the next one.
//
// visit also receives the "<<" entries of the sources, for their comments. eachMergedEntry follows them itself.
func (d *Decoder) eachMergedEntry(from []ast.Node, visit func(*ast.MappingValueNode) error) error {
	if len(from) == 0 {
		return nil
	}
	sources := make([]mergeSource, 0, len(from))
	for _, node := range from {
		sources = append(sources, mergeSource{node: node, depth: 1})
	}
	depth := d.decodeDepth
	defer func() { d.decodeDepth = depth }()

	return merges.Fold(sources, func(src mergeSource) ([]mergeSource, error) {
		d.decodeDepth = depth + src.depth
		if d.isExceededMaxDepth() {
			return nil, yamlerrors.ErrExceededMaxDepth
		}
		if !src.element {
			if err := d.refuseMergeTags(src.node); err != nil {
				return nil, err
			}
			if seq := d.mergeSequence(src.node); seq != nil {
				elements := make([]mergeSource, 0, len(seq.Values))
				for _, one := range seq.Values {
					elements = append(elements, mergeSource{node: one, element: true, depth: src.depth})
				}

				return elements, nil
			}
		}

		mapNode, err := d.getMapNode(src.node, false)
		if err != nil {
			return nil, err
		}
		var nested []mergeSource
		for _, entry := range astutils.EntriesOf(mapNode) {
			if entry.Key.IsMergeKey() {
				nested = append(nested, mergeSource{node: entry.Value, depth: src.depth + 1})
			}
			if err := visit(entry); err != nil {
				return nil, err
			}
		}

		return nested, nil
	})
}

func (d *Decoder) keyToValueNodeMap(node ast.Node, ignoreMergeKey bool) (map[string]ast.Node, error) {
	m, err := d.keyToNodeMap(node, ignoreMergeKey, func(entry *ast.MappingValueNode) ast.Node { return entry.Value })
	if err != nil {
		return nil, err
	}
	return m, nil
}

// taggedValue returns the value of a tagged node, once ast.TagNode.Resolve has found
// that the tag applies.
func (d *Decoder) taggedValue(n *ast.TagNode, res ast.Resolution) (any, error) {
	if res.Empty {
		// "k: !!str" and "k: !!binary" with nothing after the tag.
		return tagZero(res.Tag)
	}

	switch res.Tag {
	case token.TimestampTag:
		return d.castToTime(n.Value)
	case token.IntegerTag:
		// Read the text under the tag, in the base the document's schema gives its digits.
		// Do not read the value of the node:
		// a quoted scalar is a string there, and `!!int "017"` must equal `!!int 017`, which is 15 under 1.1.
		// YAML 1.2.2 section 3.3.2 gives the "!" non-specific tag only to a node with no explicit tag,
		// so the two forms are one node.
		//
		// The result has the Go type of the untagged number: uint64, int64 or *big.Int.
		// If "!!int 1" gave int(1) where "1" gives uint64(1), they would be two keys of a Go map,
		// and an own "!!int 1" would not override the "1" that a "<<" brings in.
		return taggedInteger(res.Text, res.Schema), nil
	case token.FloatTag:
		return d.castToFloat(taggedFloat(res.Text, res.Schema)), nil
	case token.NullTag:
		return nil, nil
	case token.BinaryTag:
		// Return a Base64, and not a []byte.
		// A Base64 is comparable, so "? !!binary" can be a mapping key.
		// It also records that the value is binary, so that an encoder writes "!!binary" again.
		// Resolve has already read the text as base64.
		return Base64(res.Text), nil
	case token.BooleanTag:
		// The tag makes the value a boolean, so read the text in lower case:
		// "!!bool Yes" and "!!bool YES" give the same value, although neither schema resolves them both.
		// Resolve has already checked that the text is a boolean.
		b, _ := token.ParseBool(strings.ToLower(res.Text))

		return b, nil
	case token.StringTag:
		// The tag sets the type, so keep the source text, and not the value the core schema resolves:
		// "!!str 0x10" is "0x10" and not "16", and "!!str False" keeps its capital F.
		// An anchor on that scalar names the same string, so replace its recorded value too.
		text := d.strs.Clone(res.Text)
		if anchor, anchored := n.Value.(*ast.AnchorNode); anchored {
			d.anchorValueMap[anchor.Name.GetToken().Value] = reflect.ValueOf(text)
		}

		return text, nil
	case token.OrderedMapTag:
		seq, entries, ordered := ast.OrderedMapOf(n)
		if !ordered {
			return nil, astutils.NotAnOrderedMap(n.Value)
		}

		return d.orderedMapOf(seq, entries)
	default:
		// The tag names a kind: !!seq, !!map, !!set or !!merge.
		// Read the node as it is.
		return d.nodeToValue(n.Value)
	}
}

// orderedMapOf decodes the sequence under an "!!omap" into a [MapSliceSeq].
//
// [ast.OrderedMapOf] has checked that every element holds one entry, and the result keeps the order of the sequence.
// The parser records a key repeated across entries on the sequence,
// and astutils.RefuseOrderedMapDuplicates returns its error.
// When the parse allowed the repeat, the later value replaces the earlier one, as in a mapping.
func (d *Decoder) orderedMapOf(seq *ast.SequenceNode, entries []ast.Node) (MapSliceSeq, error) {
	// Check for a repeat inside an entry first, then for one across entries.
	// The walk and the converters find the first when the entry's mapping closes,
	// and the second only when the "!!omap" closes.
	for _, entry := range entries {
		if err := astutils.RefuseDuplicateKeys(entry); err != nil {
			return MapSliceSeq{}, err
		}
	}
	if err := astutils.RefuseOrderedMapDuplicates(seq); err != nil {
		return MapSliceSeq{}, err
	}

	var m orderedBuilder
	for _, entry := range entries {
		var one orderedBuilder
		if err := d.setToOrderedMapValue(entry, &one, false); err != nil {
			return MapSliceSeq{}, err
		}
		if len(one.items) != 1 {
			// [ast.OrderedMapOf] could not count the entries behind a "<<", so check here.
			return MapSliceSeq{}, astutils.NotAnOrderedMap(seq)
		}
		for _, item := range one.items {
			if err := m.refuseFloatCollision(item.Key, d.allowDuplicateMapKey, entry.GetToken()); err != nil {
				return MapSliceSeq{}, err
			}
			if err := m.set(item.Key, item.Value); err != nil {
				return MapSliceSeq{}, err
			}
		}
	}

	return MapSliceSeq(m.value()), nil
}

// mapEntryFunc receives one entry of a mapping.
// merged marks an entry that comes from a "<<" and not from the mapping itself.
type mapEntryFunc func(name string, keyNode, valueNode, entryNode ast.Node, merged bool) error

func (d *Decoder) castToTime(src ast.Node) (time.Time, error) {
	if src == nil {
		return time.Time{}, nil
	}
	v, err := d.nodeToValue(src)
	if err != nil {
		return time.Time{}, err
	}
	if t, ok := v.(time.Time); ok {
		return t, nil
	}
	if v == nil || v == "" {
		// An untagged empty node or null gives the zero time.
		// ast.TagNode.Resolve rejects them under "!!timestamp" before this call.
		return time.Time{}, nil
	}
	s, ok := v.(string)
	if !ok {
		return time.Time{}, yamlerrors.NewTypeMismatch(reflect.TypeFor[time.Time](), reflect.TypeOf(v), src.GetToken())
	}
	if t, ok := token.ParseTimestamp(s); ok {
		return t, nil
	}

	// Return an error instead of the zero time, so a text that is no timestamp does not decode to 0001-01-01.
	return time.Time{}, yamlerrors.NewSyntax(
		fmt.Sprintf("cannot read %q as a timestamp", s), src.GetToken())
}

func (d *Decoder) decodeTime(dst reflect.Value, src ast.Node) error {
	t, err := d.castToTime(src)
	if err != nil {
		return err
	}
	dst.Set(reflect.ValueOf(t))
	return nil
}

func (d *Decoder) castToDuration(src ast.Node) (time.Duration, error) {
	if src == nil {
		return 0, nil
	}
	v, err := d.nodeToValue(src)
	if err != nil {
		return 0, err
	}
	if t, ok := v.(time.Duration); ok {
		return t, nil
	}
	s, ok := v.(string)
	if !ok {
		return 0, yamlerrors.NewTypeMismatch(reflect.TypeFor[time.Duration](), reflect.TypeOf(v), src.GetToken())
	}
	t, err := time.ParseDuration(s)
	if err != nil {
		return 0, err
	}
	return t, nil
}

// writtenFields records which fields a mapping has set, so that the entries merged by a "<<"
// do not overwrite them. A struct of 64 fields or fewer costs no
// allocation.
type writtenFields struct {
	first uint64
	rest  []uint64
}

func (w *writtenFields) mark(i int) {
	if i < 64 {
		w.first |= 1 << uint(i%64)

		return
	}
	word := i/64 - 1
	for len(w.rest) <= word {
		w.rest = append(w.rest, 0)
	}
	w.rest[word] |= 1 << uint(i%64)
}

func (w *writtenFields) has(i int) bool {
	if i < 64 {
		return w.first&(1<<uint(i%64)) != 0
	}
	word := i/64 - 1

	return word < len(w.rest) && w.rest[word]&(1<<uint(i%64)) != 0
}

func (d *Decoder) decodeDuration(dst reflect.Value, src ast.Node) error {
	t, err := d.castToDuration(src)
	if err != nil {
		return err
	}
	dst.Set(reflect.ValueOf(t))
	return nil
}

// located describes the field that a mapping key selects in a destination.
//
// sf is nil when no field of the type has the name.
// ord is the field's bit in writtenFields.
// at holds the index path, and is empty for a type that embeds nothing.
type located struct {
	value reflect.Value
	sf    *structfields.Info
	ord   int
	at    []int
}

// name returns the field as a Go path, such as "U.T.A" for a field A promoted from an
// embedded T of U. encoding/json names a field the same way in a type error.
func (l located) name(structType reflect.Type) string {
	if len(l.at) == 0 {
		return structType.Name() + "." + l.sf.FieldName
	}

	var b strings.Builder
	b.WriteString(structType.Name())
	t := structType
	for _, step := range l.at {
		for t.Kind() == reflect.Pointer {
			t = t.Elem()
		}
		field := t.Field(step)
		b.WriteByte('.')
		b.WriteString(field.Name)
		t = field.Type
	}

	return b.String()
}

// fieldFor returns the field that a mapping key selects in dst.
//
// For a type that embeds another, it gets the index path of a promoted field from structfields.Fields.Lookup,
// and codecutils.FieldAt allocates the nil pointers on the path.
// For a type that embeds nothing, the common case, it reads the field directly.
func fieldFor(dst reflect.Value, fields *structfields.Fields, name string) (located, error) {
	ff, known := fields.Lookup(name)
	if !known {
		return located{}, nil
	}
	if ff.At == nil {
		return located{value: dst.Field(ff.SF.Index), sf: ff.SF, ord: ff.Ord}, nil
	}

	field, ok := codecutils.FieldAt(dst, ff.At)
	if !ok {
		// codecutils.FieldAt could not allocate a pointer on the path, because the embedded pointer is unexported.
		// encoding/json rejects such a type too.
		return located{}, fmt.Errorf(
			"cannot set embedded pointer to unexported struct on the way to %q in %s",
			name, dst.Type(),
		)
	}

	return located{value: field, sf: ff.SF, ord: ff.Ord, at: ff.At}, nil
}

// rangeMapEntries calls visit for each entry of the mapping under src:
// its own entries first, in document order, then the entries of each "<<", the earliest "<<" first.
//
// This is the order of precedence in the YAML 1.1 merge type, so rangeMapEntries collects nothing.
// The caller skips a merged entry whose field is already set.
//
// claims returns true for a name the caller reads, such as a field of a struct.
// For such a name, a merged key with the same name as an earlier key, but another identity, is an error.
// A nil claims checks nothing.
func (d *Decoder) rangeMapEntries(src ast.Node, ignoreMergeKey bool, claims func(string) bool, visit mapEntryFunc) error {
	d.stepIn()
	defer d.stepOut()
	if d.isExceededMaxDepth() {
		return yamlerrors.ErrExceededMaxDepth
	}

	mapNode, err := d.decodableMapNode(src, false)
	if err != nil {
		return err
	}
	// In a struct, two keys of one name are one field.
	// A repeat stops the document after this mapping, as on the walk:
	// visit every entry first, keep the last value of the repeated key, and return the error at the end.
	var repeatErr error
	if m, isMapping := mapNode.(*ast.MappingNode); isMapping {
		repeatErr = astutils.RefuseRepeats(m, true)
	}

	var from []ast.Node

	for _, entry := range astutils.EntriesOf(mapNode) {
		keyNode := entry.Key
		if keyNode.IsMergeKey() {
			if !ignoreMergeKey {
				from = append(from, entry.Value)
			}

			continue
		}

		name, named, err := d.entryName(keyNode)
		if err != nil {
			return err
		}
		if !named {
			continue
		}
		if err := visit(name, keyNode, entry.Value, entry, false); err != nil {
			return err
		}
	}

	if repeatErr != nil {
		// The walk applies the merges once the mapping closes, after it finds the repeat, so it merges nothing.
		return repeatErr
	}
	if len(from) == 0 {
		return nil
	}
	var clashErr error
	if claims != nil && !d.allowDuplicateMapKey {
		visit = d.refuseNameClash(mapNode, claims, visit, &clashErr)
	}
	err = d.eachMergedEntry(from, func(entry *ast.MappingValueNode) error {
		if entry.Key.IsMergeKey() {
			return nil
		}
		name, named, err := d.entryName(entry.Key)
		if err != nil || !named {
			return err
		}

		return visit(name, entry.Key, entry.Value, entry, true)
	})
	if err != nil {
		return err
	}

	return clashErr
}

// refuseNameClash wraps visit for the entries a "<<" brings into mapNode, and reports a name clash in clash.
// A merged key does not override an earlier key of the same name when the two are different keys, such as 1 and "1":
// a struct reads them as one field, and rejects them, as it does in one mapping.
//
// The check skips a name for which claims returns false, because the struct drops both keys.
// clash keeps the first error, and the calls to visit go on, so that the whole mapping is decoded, as for a repeat.
func (d *Decoder) refuseNameClash(
	mapNode ast.MapNode, claims func(string) bool, visit mapEntryFunc, clash *error,
) mapEntryFunc {
	ids := map[string]codecutils.KeyID{}
	for _, entry := range astutils.EntriesOf(mapNode) {
		if entry.Key.IsMergeKey() {
			continue
		}
		if name, named, err := d.entryName(entry.Key); err == nil && named {
			if id, ok := codecutils.IDOf(entry.Key); ok {
				ids[name] = id
			}
		}
	}

	return func(name string, keyNode, valueNode, entry ast.Node, merged bool) error {
		if id, ok := codecutils.IDOf(keyNode); ok {
			held, written := ids[name]
			switch {
			case !written:
				ids[name] = id
			case *clash == nil && (held.Kind != id.Kind || held.Name != id.Name) && claims(name):
				*clash = yamlerrors.NewDuplicateKey(codecutils.NameClash(name, held), keyNode.GetToken())
			}
		}

		return visit(name, keyNode, valueNode, entry, merged)
	}
}

// entryName returns the entry name of a mapping key.
// named is false for a key that cannot name a field, such as "[a]:".
//
// The name is the canonical one from [ast.KeyName],
// so "true: x" selects a field tagged "true" and "1.0: x" one tagged "1.0", as for a map[string]any.
// Do not require the key to be an ast string: that would drop every such entry.
func (d *Decoder) entryName(keyNode ast.Node) (string, bool, error) {
	if tag := keyTag(keyNode); tag != nil && !tag.IsMergeKey() {
		// ast.KeyName does not check the tag against the text.
		// Decode the key too, as a map's key is decoded,
		// so that "!!float x: 1" fails with `cannot read "x" as !!float`, and does not select the field "x".
		if _, err := d.nodeToValue(tag); err != nil {
			return "", false, err
		}
	}
	name, kind := ast.KeyName(keyNode)

	return name, kind != token.KeyOther, nil
}

// keyTag returns the tag of a mapping key, under any "?" and anchor, or nil.
// It also returns a "!!merge" tag, which the callers leave to the merge.
func keyTag(key ast.Node) *ast.TagNode {
	for {
		switch n := key.(type) {
		case *ast.MappingKeyNode:
			key = n.Value
		case *ast.AnchorNode:
			key = n.Value
		case *ast.TagNode:
			return n
		default:
			return nil
		}
	}
}

// decodeInlineFields decodes the three kinds of `,inline` field that have no index path.
// It decodes each from the whole mapping, and not from one entry.
//
// An ordinary embedded struct is not one of them:
// structfields.Fields.flat holds every field it promotes,
// and setField writes each entry straight into its field, as the walk does.
// The three kinds are:
//   - a map, which takes the entries that match no field, known only when the mapping ends;
//   - a field tagged `,alias`, which takes the value of the anchor that the "<<" merges;
//   - a field whose type decodes its own node. go.yaml.in/yaml/v3 also passes such a field the whole mapping.
//
// A `,inline` map receives the entries missing from structfields.Fields.flat,
// which holds the struct's own fields and every field its embedded structs promote.
// When no entry is left, the map stays nil, as in v3.
func (d *Decoder) decodeInlineFields(
	dst reflect.Value, src ast.Node, fields *structfields.Fields,
	ignoreMergeKey bool, unknownFields map[string]ast.Node, foundErr *error,
) error {
	structType := dst.Type()
	aliasName := d.getMergeAliasName(src)

	var entries map[string]ast.Node

	for _, sf := range fields.Inline {
		fieldValue := dst.Field(sf.Index)
		if sf.IsAutoAlias {
			if err := d.setAliasedField(fieldValue, aliasName); err != nil {
				return err
			}

			continue
		}

		fieldType := fieldValue.Type()
		takesUnclaimed := structfields.InlineTakesUnclaimedEntries(fieldType)
		if !takesUnclaimed && !structfields.InlineReadsItsOwnNode(fieldType) {
			// An embedded struct. setField has already filled its fields.
			continue
		}
		if !fieldValue.CanSet() {
			field := structType.Field(sf.Index)

			return fmt.Errorf("cannot set embedded type as unexported field %s.%s", field.PkgPath, field.Name)
		}
		if fieldValue.Type().Kind() == reflect.Pointer && ast.IsNull(src) {
			// Set the pointer to nil.
			fieldValue.Set(reflect.Zero(fieldValue.Type()))

			continue
		}

		if entries == nil {
			var err error
			if entries, err = d.keyToValueNodeMap(src, ignoreMergeKey); err != nil {
				return err
			}
		}
		mapNode := inlineMapNode(entries, fields, takesUnclaimed)
		if takesUnclaimed && len(mapNode.Values) == 0 {
			// Every entry went to a field, so leave the map nil, and not empty:
			// the caller can then tell that the mapping wrote nothing else.
			continue
		}

		newFieldValue, err := d.createDecodedNewValue(fieldValue.Type(), fieldValue, mapNode)
		if unknownFields != nil {
			if err := d.deleteStructKeys(fieldValue.Type(), unknownFields); err != nil {
				return err
			}
		}
		codecutils.SetDecoded(fieldValue, newFieldValue)
		if stopsTheDocument(err) {
			return err
		}
		if err != nil {
			recordFieldError(foundErr, err, func(te *yamlerrors.Error) string {
				leaf := te.StructField()
				if leaf == "" {
					leaf = sf.FieldName
				}

				return structType.Name() + "." + leaf
			})
		}
	}

	return nil
}

// setAliasedField sets a field tagged `,alias` to the value of the anchor aliasName,
// which the "<<" of the mapping merges.
// It leaves the field as it is when the mapping merges no alias, or the anchor has no value.
func (d *Decoder) setAliasedField(fieldValue reflect.Value, aliasName string) error {
	if aliasName == "" {
		return nil
	}
	anchored := d.anchorValueMap[aliasName]
	if !anchored.IsValid() {
		return nil
	}
	value, err := codecutils.CastToAssignableValue(anchored, fieldValue.Type(), d.anchorNodeMap[aliasName])
	if err != nil {
		return err
	}
	fieldValue.Set(value)

	return nil
}

// inlineMapNode builds the mapping that an inline field decodes.
// It holds every entry, or with takesUnclaimed, only the entries that match no field of fields.
func inlineMapNode(entries map[string]ast.Node, fields *structfields.Fields, takesUnclaimed bool) *ast.MappingNode {
	mapNode := ast.Mapping(nil, false)
	for k, v := range entries {
		if takesUnclaimed && fields.Claims(k) {
			continue
		}
		key := &ast.StringNode{Value: k}
		mapNode.Values = append(mapNode.Values, ast.MappingValue(nil, key, v))
	}

	return mapNode
}

// stopsTheDocument reports whether err ends the decoding of its document, at any depth. These errors stop it:
//   - a repeated key, which makes the document invalid YAML. Both paths decode the mapping's own entries
//     first and return the repeat before its merges, so the stop applies to what comes after it;
//   - the limits, ErrExceededMaxDepth and the alias budget;
//   - an unknown field, when the caller set DisallowUnknownField.
//
// Any other error is a field error.
// The decoder keeps the first one, and goes on to the next fields.
//
// The decoder returns ErrExceededMaxDepth only for a tree built by hand.
// The parser returns it for a document nested too deep, which stops the stream, like any parse error.
func stopsTheDocument(err error) bool {
	if err == nil {
		return false
	}

	return errors.Is(err, yamlerrors.ErrDuplicateKey) ||
		errors.Is(err, yamlerrors.ErrExceededMaxDepth) ||
		errors.Is(err, yamlerrors.ErrExcessiveAliasing) ||
		errors.Is(err, yamlerrors.ErrRecursiveAlias) ||
		errors.Is(err, yamlerrors.ErrUnknownAnchor) ||
		errors.Is(err, yamlerrors.ErrUnknownField)
}

// recordFieldError keeps err in foundErr unless an earlier field error is there already. It tags a type mismatch
// with the struct field returned by fieldName.
func recordFieldError(foundErr *error, err error, fieldName func(*yamlerrors.Error) string) {
	if *foundErr != nil {
		return
	}
	var te *yamlerrors.Error
	if errors.As(err, &te) && errors.Is(te, yamlerrors.ErrTypeMismatch) {
		te.SetStructField(fieldName(te))
		*foundErr = te

		return
	}
	*foundErr = err
}

// findEntry returns the value and the key of the entry called name in the mapping under src.
// Both are nil when there is no such entry.
//
// It scans the mapping, because the decoder calls it only for a field that fails validation.
// A map of the entries would cost every document.
func (d *Decoder) findEntry(src ast.Node, ignoreMergeKey bool, name string) (value, key ast.Node) {
	_ = d.rangeMapEntries(src, ignoreMergeKey, nil,
		func(entryName string, keyNode, valueNode, _ ast.Node, _ bool) error {
			if value == nil && entryName == name {
				value, key = valueNode, keyNode
			}

			return nil
		})

	return value, key
}

// getMergeAliasName returns the name of the alias under a "<<" of src.
// It supports a single alias only.
func (d *Decoder) getMergeAliasName(src ast.Node) string {
	mapNode, err := d.getMapNode(src, true)
	if err != nil {
		return ""
	}
	for _, entry := range astutils.EntriesOf(mapNode) {
		if alias, isAlias := entry.Value.(*ast.AliasNode); isAlias && entry.Key.IsMergeKey() {
			return alias.Value.GetToken().Value
		}
	}
	return ""
}

func (d *Decoder) decodeStruct(dst reflect.Value, src ast.Node) error {
	if src == nil || ast.IsNull(src) {
		// A null writes nothing, so the struct keeps its values.
		// This is the null of a document that holds only "~": createDecodedNewValue handles the null of a field first.
		return nil
	}
	d.stepIn()
	defer d.stepOut()
	if d.isExceededMaxDepth() {
		return yamlerrors.ErrExceededMaxDepth
	}

	structType := dst.Type()
	srcValue := reflect.ValueOf(src)
	srcType := srcValue.Type()
	if srcType.Kind() == reflect.Pointer {
		srcType = srcType.Elem()
		srcValue = srcValue.Elem()
	}
	if structType == srcType {
		// dst has the type of the AST node itself.
		dst.Set(srcValue)
		return nil
	}
	fields, err := structfields.Of(structType, d.tagMode())
	if err != nil {
		return err
	}
	ignoreMergeKey := fields.ByGoName.HasMergeProperty()

	var unknownFields map[string]ast.Node
	if d.disallowUnknownField {
		unknownFields = map[string]ast.Node{}
	}

	var (
		written  writtenFields
		foundErr error
	)

	// Go over the entries and look up the field of each one.
	// Going over the fields would need a map of every entry of the mapping.
	// The fields are read once per type, and shared.
	setField := func(name string, keyNode, valueNode, _ ast.Node, merged bool) error {
		found, err := fieldFor(dst, fields, name)
		if err != nil {
			return err
		}
		if found.sf == nil {
			if unknownFields != nil {
				if _, seen := unknownFields[name]; !seen {
					unknownFields[name] = keyNode
				}
			}

			return nil
		}
		if merged && written.has(found.ord) {
			// The mapping itself, or an earlier "<<", already wrote this field.
			return nil
		}
		written.mark(found.ord)

		fieldValue := found.value
		if nilsOnNull(fieldValue.Kind()) && ast.IsNull(src) {
			// Set the pointer, the slice or the map to nil.
			fieldValue.Set(reflect.Zero(fieldValue.Type()))

			return nil
		}

		if found.sf.IsString && d.decodesStringField(found.sf, fieldValue, valueNode, &foundErr,
			func(*yamlerrors.Error) string { return found.name(structType) }) {
			return nil
		}

		prevEntry := d.enterEntry(keyNode.GetToken())
		newFieldValue, err := d.createDecodedNewValue(fieldValue.Type(), fieldValue, valueNode)
		d.entryKey = prevEntry
		codecutils.SetDecoded(fieldValue, newFieldValue)
		if stopsTheDocument(err) {
			return err
		}
		if err != nil {
			// Only the first field error is kept, and decoding goes on, as encoding/json does.
			recordFieldError(&foundErr, err, func(*yamlerrors.Error) string { return found.name(structType) })
		}

		return nil
	}

	claims := func(name string) bool {
		_, known := fields.Lookup(name)

		return known
	}
	if err := d.rangeMapEntries(src, ignoreMergeKey, claims, setField); err != nil {
		return err
	}

	return d.finishStruct(dst, src, fields, ignoreMergeKey, unknownFields, foundErr)
}

// finishStruct completes a struct after its own entries.
// In this order, it decodes the `,inline` fields, returns the first field error,
// rejects an unknown field under DisallowUnknownField, and runs the validator.
func (d *Decoder) finishStruct(
	dst reflect.Value, src ast.Node, fields *structfields.Fields, ignoreMergeKey bool,
	unknownFields map[string]ast.Node, foundErr error,
) error {
	if len(fields.Inline) > 0 {
		if err := d.decodeInlineFields(dst, src, fields, ignoreMergeKey, unknownFields, &foundErr); err != nil {
			return err
		}
	}

	if foundErr != nil {
		return foundErr
	}

	// Ignore unknown fields when parsing an inline struct, recognized by a nil token.
	// Unknown fields are expected there, because they may be fields of the parent struct.
	if d.disallowUnknownField && src.GetToken() != nil {
		if err := d.refuseUnknownFields(unknownFields); err != nil {
			return err
		}
	}

	return d.validateStruct(dst, src, fields, ignoreMergeKey)
}

// refuseUnknownFields returns an error for the unknown field written first in the document, among those whose name
// carries none of the allowed field prefixes. The typed walk reports the same field.
func (d *Decoder) refuseUnknownFields(unknownFields map[string]ast.Node) error {
	var (
		first     string
		firstNode ast.Node
	)
	for key, node := range unknownFields {
		allowed := slices.ContainsFunc(d.allowedFieldPrefixes, func(prefix string) bool {
			return strings.HasPrefix(key, prefix)
		})
		if allowed {
			continue
		}
		if firstNode == nil || node.GetToken().Position.Offset() < firstNode.GetToken().Position.Offset() {
			first, firstNode = key, node
		}
	}
	if firstNode == nil {
		return nil
	}

	return yamlerrors.NewUnknownField(fmt.Sprintf(`unknown field "%s"`, first), firstNode.GetToken())
}

// validateStruct runs the validator of the decoder on dst, once src is decoded into it.
//
// It places a validation error at the field's value, or at the field's key for a mapping or a sequence.
// It looks the entry up only then, because a valid document never needs it.
func (d *Decoder) validateStruct(dst reflect.Value, src ast.Node, fields *structfields.Fields, ignoreMergeKey bool) error {
	if d.validator == nil {
		return nil
	}
	err := d.validator(dst.Interface())
	if err == nil {
		return nil
	}

	return validationError(err, fields, treePlaces{d: d, src: src, ignoreMergeKey: ignoreMergeKey})
}

// validationPlaces returns the tokens at which to place the error of a validator on one struct.
type validationPlaces interface {
	// field returns where to place an error about the field rendered as name, or nil when the mapping
	// does not write it.
	field(name string) *token.Token
	// missing returns where to place an error about a field the mapping leaves out.
	missing() *token.Token
	// whole returns the token of the struct's mapping.
	whole() *token.Token
}

// validationError returns the error of a validator, at a token from places.
//
// An error that is a slice of fieldError values names the struct fields that failed, as go-playground/validator
// does. The first element that names a field of the struct places the error: at the field's entry when the
// mapping writes it, and at places.missing otherwise. Any other error goes to the struct's mapping.
func validationError(err error, fields *structfields.Fields, places validationPlaces) error {
	ev := reflect.ValueOf(err)
	if ev.Kind() != reflect.Slice {
		// The error names no field, so it goes to the mapping of the struct.
		return yamlerrors.NewValidation(err, places.whole())
	}
	for i := range ev.Len() {
		fieldErr, ok := reflect.TypeAssert[fieldError](ev.Index(i))
		if !ok {
			continue
		}
		renderName, exists := fields.RenderNameOf(fieldErr.StructField())
		if !exists {
			continue
		}
		if t := places.field(renderName); t != nil {
			return yamlerrors.NewValidation(err, t)
		}
		if t := places.missing(); t != nil {
			// A missing field has no entry of its own, so the error goes to
			// the mapping that should have held it.
			return yamlerrors.NewValidation(err, t)
		}
	}

	// No element names a field written by the document or held by the struct.
	return yamlerrors.NewValidation(err, places.whole())
}

// treePlaces places a validation error on the tree, by reading the struct's mapping again.
type treePlaces struct {
	d              *Decoder
	src            ast.Node
	ignoreMergeKey bool
}

func (p treePlaces) field(name string) *token.Token {
	value, key := p.d.findEntry(p.src, p.ignoreMergeKey, name)
	if value == nil {
		return nil
	}

	return astutils.ValidationErrorToken(value, key.GetToken())
}

func (p treePlaces) missing() *token.Token { return p.d.missingFieldToken(p.src) }

func (p treePlaces) whole() *token.Token { return p.src.GetToken() }

// missingFieldToken returns the token at which to report a field missing from the document.
//
// The field has no entry to point at.
// missingFieldToken returns d.entryKey, the key of the struct's own entry, when it is set.
// Otherwise, it returns the first key of the mapping that should have held the field.
func (d *Decoder) missingFieldToken(src ast.Node) *token.Token {
	if d.entryKey != nil {
		return d.entryKey
	}
	if m, ok := src.(*ast.MappingNode); ok && len(m.Values) > 0 {
		return m.Values[0].Key.GetToken()
	}

	return src.GetToken()
}

// enterEntry records the key token of the entry about to be decoded.
// It returns the previous token, for the caller to restore.
func (d *Decoder) enterEntry(key *token.Token) *token.Token {
	prev := d.entryKey
	d.entryKey = key

	return prev
}

func (d *Decoder) decodeArray(dst reflect.Value, src ast.Node) error {
	d.stepIn()
	defer d.stepOut()
	if d.isExceededMaxDepth() {
		return yamlerrors.ErrExceededMaxDepth
	}

	if b, ok := d.binaryBytes(src); ok && codecutils.ByteArray(dst.Type()) {
		// Read "!!binary" into a byte array, as decodeSlice does for a byte slice.
		// The text is a scalar, which the array reader below rejects with "string was used where sequence is expected".
		if err := d.text.add(len(b)); err != nil {
			return err
		}

		return codecutils.CopyIntoByteArray(dst, b, src)
	}

	arrayNode, err := d.getArrayNode(src)
	if err != nil {
		return err
	}
	if arrayNode == nil {
		return nil
	}
	arrayValue := reflect.New(dst.Type()).Elem()
	arrayType := dst.Type()
	elemType := arrayType.Elem()
	idx := 0

	var foundErr error
	for v := range arrayNode.ArrayRange() {
		if idx == arrayType.Len() {
			// The array is full.
			// Drop the remaining elements, as encoding/json does.
			// Indexing past the end would panic.
			if foundErr == nil {
				foundErr = yamlerrors.NewOverflow(arrayType, fmt.Sprintf("a sequence of %d entries", arrayNode.Len()), v.GetToken())
			}

			break
		}
		if elemType.Kind() == reflect.Pointer && ast.IsNull(v) {
			// Set the pointer to nil.
			arrayValue.Index(idx).Set(reflect.Zero(elemType))
		} else {
			dstValue, err := d.createDecodedNewValue(elemType, reflect.Value{}, v)
			if stopsTheDocument(err) {
				return err
			}
			if err != nil && foundErr == nil {
				foundErr = err
			}
			if dstValue.IsValid() {
				arrayValue.Index(idx).Set(dstValue)
			}
		}
		idx++
	}
	dst.Set(arrayValue)
	if foundErr != nil {
		return foundErr
	}
	return nil
}

func (d *Decoder) decodeSlice(dst reflect.Value, src ast.Node) error {
	d.stepIn()
	defer d.stepOut()
	if d.isExceededMaxDepth() {
		return yamlerrors.ErrExceededMaxDepth
	}

	if b, ok := d.binaryBytes(src); ok && codecutils.ByteSlice(dst.Type()) {
		if err := d.text.add(len(b)); err != nil {
			return err
		}
		dst.Set(reflect.ValueOf(b).Convert(dst.Type()))

		return nil
	}

	arrayNode, err := d.getArrayNode(src)
	if err != nil {
		return err
	}
	if arrayNode == nil {
		return nil
	}
	sliceType := dst.Type()
	sliceValue := reflect.MakeSlice(sliceType, 0, arrayNode.Len())
	elemType := sliceType.Elem()

	var foundErr error
	for v := range arrayNode.ArrayRange() {
		if elemType.Kind() == reflect.Pointer && ast.IsNull(v) {
			// Set the pointer to nil.
			sliceValue = reflect.Append(sliceValue, reflect.Zero(elemType))
			continue
		}
		prevEntry := d.enterEntry(nil)
		dstValue, err := d.createDecodedNewValue(elemType, reflect.Value{}, v)
		d.entryKey = prevEntry
		if stopsTheDocument(err) {
			return err
		}
		if err != nil && foundErr == nil {
			foundErr = err
		}
		if !dstValue.IsValid() {
			// The element gave no value.
			// Add a zero value to keep the position of the next ones.
			dstValue = reflect.Zero(elemType)
		}
		sliceValue = reflect.Append(sliceValue, dstValue)
	}
	dst.Set(sliceValue)
	if foundErr != nil {
		return foundErr
	}
	return nil
}

func (d *Decoder) decodeMapItem(dst *MapItem, src ast.Node) error {
	d.stepIn()
	defer d.stepOut()
	if d.isExceededMaxDepth() {
		return yamlerrors.ErrExceededMaxDepth
	}

	mapNode, err := d.getMapNode(src, d.merging)
	if err != nil {
		return err
	}
	entries := astutils.EntriesOf(mapNode)
	if len(entries) == 0 {
		return nil
	}
	key, value := entries[0].Key, entries[0].Value
	if key.IsMergeKey() {
		leave := d.enterMerge()
		err := d.decodeMapItem(dst, value)
		leave()
		if err != nil {
			return err
		}
		return nil
	}
	k, err := d.nodeToValue(key)
	if err != nil {
		return err
	}
	v, err := d.nodeToValue(value)
	if err != nil {
		return err
	}
	*dst = MapItem{Key: k, Value: v}
	return nil
}

// admitMapKey checks k, the decoded key of an entry to write into mapValue.
// While the decoder reads a merge, it returns true for a key already written, and the caller skips the entry.
//
// An invalid k is a null key, and passes unchecked.
// Any other k must be comparable:
// for a sequence or a mapping used as a key, SetMapIndex would panic with "hash of unhashable type".
func (d *Decoder) admitMapKey(mapValue reflect.Value, keyMap map[any]struct{}, k reflect.Value, key ast.Node, folded bool) (bool, error) {
	if !k.IsValid() {
		return false, nil
	}
	if !k.Comparable() {
		return false, yamlerrors.NewUnhashableKey(codecutils.DynamicTypeOf(k), key.GetToken())
	}
	if folded {
		return mapValue.MapIndex(k).IsValid(), nil
	}

	return false, d.validateDuplicateKey(keyMap, k.Interface(), key)
}

// mapEntryKey decodes the key of a map entry for decodeMap, and checks it.
// skip reports an entry to leave out:
// a key already written under a merge, or, when the mapping holds a repeat, a key Go cannot hash.
// The error of the repeat takes precedence over that of the key, as on the walk.
func (d *Decoder) mapEntryKey(
	mapValue reflect.Value, keyMap map[any]struct{}, key ast.Node, folded bool, repeatErr error,
) (k reflect.Value, decodeKeyAs reflect.Type, skip bool, err error) {
	k, decodeKeyAs, err = d.decodeMapKey(mapValue.Type().Key(), key)
	if err == nil {
		skip, err = d.admitRepeatedMapKey(mapValue, keyMap, k, key, folded, repeatErr != nil)
	}
	if err != nil && skipUnhashableBeside(repeatErr, err) == nil {
		return k, decodeKeyAs, true, nil
	}

	return k, decodeKeyAs, skip, err
}

// admitRepeatedMapKey checks the key k as admitMapKey does.
// When repeated is set, the parse recorded a repeat in the mapping.
// The later value then replaces the earlier one, as under AllowDuplicateMapKey,
// and decodeMap returns the error once the mapping is decoded.
// Go must still be able to hash the key.
func (d *Decoder) admitRepeatedMapKey(
	mapValue reflect.Value, keyMap map[any]struct{}, k reflect.Value, key ast.Node, folded, repeated bool,
) (bool, error) {
	if !repeated {
		return d.admitMapKey(mapValue, keyMap, k, key, folded)
	}
	if k.IsValid() && !k.Comparable() {
		return false, yamlerrors.NewUnhashableKey(codecutils.DynamicTypeOf(k), key.GetToken())
	}

	return false, nil
}

// refuseFloatCollision returns an error for a key of an any or a MapSlice that decodes
// to the float64 of an earlier key written under another name, such as "1.0" and "1.00000000000000000001".
// The parse records no repeat for them.
//
// The tree decoder reads a mapping's own keys before the merged ones.
// A merged key with the name of an own key is overridden by it, as a merge requires.
// A merged key with another name and the same float64 is a second key, and an error.
//
// The caller goes on writing the mapping and returns the error once it is complete, as for a repeat the parse records.
// Under AllowDuplicateMapKey, the last value wins.
func (d *Decoder) refuseFloatCollision(names *codecutils.FloatNames, key any, keyNode ast.Node) error {
	if d.allowDuplicateMapKey || d.useStringKeys {
		return nil
	}
	name, _, named := ast.ComparedKeyName(keyNode, nil)
	if !named {
		return nil
	}
	held, collides := names.Collision(key, name)
	if !collides {
		return nil
	}
	return yamlerrors.NewDuplicateKey(codecutils.FloatCollision(held, name), keyNode.GetToken())
}

// validateDuplicateKey rejects two entries that have one key in the Go destination.
// The parse does not record them as a repeat:
// "1: a" and "\"1\": b" are two YAML keys and one key of a map[string]T,
// and "1: a" and "1.0: b" are two YAML keys and one key of a map[float64]T.
//
// It checks every comparable key, and not only a string:
// a float-keyed map would otherwise drop one of two keys that resolve to one float, with no error.
// Under AllowDuplicateMapKey, the last one wins, as for a repeat recorded by the parse.
func (d *Decoder) validateDuplicateKey(keyMap map[any]struct{}, key any, keyNode ast.Node) error {
	if key != nil && !reflect.TypeOf(key).Comparable() {
		return nil
	}
	if !d.allowDuplicateMapKey {
		if _, exists := keyMap[key]; exists {
			return yamlerrors.NewDuplicateKey(fmt.Sprintf(`duplicate key "%v"`, key), keyNode.GetToken())
		}
	}
	keyMap[key] = struct{}{}
	return nil
}

// decodeMapSlice reads a mapping into dst.
//
// It reads the mapping with setToOrderedMapValue,
// as nodeToValue does under [UseOrderedMap], so the two destinations resolve a merge alike.
// Do not loop over the entries and check each key with validateDuplicateKey:
// a key that a mapping or an earlier source overrides is not a duplicate.
// "x: 9" under a "<<: *a" that also writes x would be rejected,
// and so would a merge sequence whose mappings share a key.
func (d *Decoder) decodeMapSlice(dst *MapSlice, src ast.Node) error {
	d.stepIn()
	defer d.stepOut()
	if d.isExceededMaxDepth() {
		return yamlerrors.ErrExceededMaxDepth
	}

	if seq, entries, ordered := ast.OrderedMapOf(src); ordered {
		one, err := d.orderedMapOf(seq, entries)
		if err != nil {
			return err
		}
		*dst = MapSlice(one)

		return nil
	}

	mapNode, err := d.getMapNode(src, d.merging)
	if err != nil {
		return err
	}

	var m orderedBuilder
	switch n := mapNode.(type) {
	case *ast.MappingNode:
		if len(n.Values) > 0 {
			m.items = make([]MapItem, 0, len(n.Values))
		}
		if err := d.setToOrderedMapValue(n, &m, d.merging); err != nil {
			return err
		}
	case *ast.MappingValueNode:
		if err := d.setToOrderedMapValue(n, &m, d.merging); err != nil {
			return err
		}
	}
	*dst = m.value()

	return m.floatErr
}

// decodeOrderedMapSeq reads a mapping or an "!!omap" into dst.
//
// The destination's type sets how the value is written back.
// A plain mapping read into a MapSliceSeq is written as an "!!omap",
// and an "!!omap" read into a MapSlice as a plain mapping.
func (d *Decoder) decodeOrderedMapSeq(dst *MapSliceSeq, src ast.Node) error {
	m, err := d.orderedEntriesOf(src)
	if err != nil {
		return err
	}
	*dst = MapSliceSeq(m)

	return nil
}

// orderedEntriesOf reads the entries of a mapping or of an "!!omap".
func (d *Decoder) orderedEntriesOf(src ast.Node) (MapSlice, error) {
	if seq, entries, ordered := ast.OrderedMapOf(src); ordered {
		one, err := d.orderedMapOf(seq, entries)

		return MapSlice(one), err
	}

	var m MapSlice
	err := d.decodeMapSlice(&m, src)

	return m, err
}

// decodeMap decodes the mapping under src into dst.
//
// It keeps the entries already in dst, and writes those of the mapping over them,
// as encoding/json, go.yaml.in/yaml/v3 and the walk do.
// A merged entry also replaces an entry of the caller, as it replaces the default of a struct field.
// It does not replace an entry that the mapping or an earlier "<<" wrote.
func (d *Decoder) decodeMap(dst reflect.Value, src ast.Node) error {
	d.stepIn()
	defer d.stepOut()
	if d.isExceededMaxDepth() {
		return yamlerrors.ErrExceededMaxDepth
	}

	mapNode, err := d.mapNodeOf(src, d.merging, d.merging)
	if err != nil {
		return err
	}
	mapType := dst.Type()
	// A repeat stops the document after this mapping, as on the walk:
	// decode the entries first, keep the last value of the repeated key, and return the error at the end.
	repeatErr := d.mapRepeat(mapNode, mapType)
	mapValue := dst
	if mapValue.IsNil() {
		mapValue = reflect.MakeMap(mapType)
	}
	keyType := mapValue.Type().Key()
	// keyMap records the keys this mapping writes, its own and the merged ones, which a later merge must skip.
	// It leaves out the keys already in the caller's map.
	keyMap := map[any]struct{}{}
	// Under a merge, getMapNode returns one mapping for "<<: [a, b]".
	// Two equal keys in it come from two mappings of the sequence, and the earlier one wins.
	// They are not the repeated key that section 3.2.1.1 rejects.
	folded := d.merging
	var clashErr error
	entries := astutils.MapEntriesOwnFirst(mapNode)
	var ids codecutils.KeyIDs
	if slices.ContainsFunc(entries, func(e astutils.MapEntry) bool { return e.Merged }) {
		ids = codecutils.KeyIDs{}
	}
	w := mapWriter{dst: dst, value: mapValue, written: keyMap}

	var from []ast.Node
	for _, entry := range entries {
		if entry.Merged {
			from = append(from, entry.Value)

			continue
		}
		k, decodeKeyAs, skip, err := d.mapEntryKey(mapValue, keyMap, entry.Key, folded, repeatErr)
		if err != nil {
			return err
		}
		if skip {
			continue
		}
		ids.Record(k, entry.Key)
		if err := d.writeMapEntry(&w, k, decodeKeyAs, entry.Key, entry.Value); err != nil {
			return err
		}
	}
	if repeatErr != nil {
		// The walk applies the merges once the mapping closes, after it finds the repeat, so it merges nothing.
		from = nil
	}

	// A mapping's own keys take precedence over the merged ones, so the own entries went in first.
	// Write a merged key only when neither the mapping nor an earlier source wrote it.
	//
	// Do not call validateDuplicateKey here.
	// Two mappings of a merge sequence may define one key, and an own key may override a merged one.
	// Neither is the repeated key that section 3.2.1.1 rejects.
	err = d.eachMergedEntry(from, func(entry *ast.MappingValueNode) error {
		if entry.Key.IsMergeKey() {
			return nil
		}
		k, decodeKeyAs, err := d.decodeMapKey(keyType, entry.Key)
		if err != nil {
			return err
		}
		held := k
		if !k.IsValid() {
			held = d.createDecodableValue(decodeKeyAs)
		}
		if !held.Comparable() {
			return yamlerrors.NewUnhashableKey(codecutils.DynamicTypeOf(k), entry.Key.GetToken())
		}
		if _, wrote := keyMap[held.Interface()]; wrote {
			if id, named := codecutils.IDOf(entry.Key); named && clashErr == nil && !d.allowDuplicateMapKey {
				clashErr = ids.Clash(held.Interface(), id, mapType)
			}

			return nil
		}
		keyMap[held.Interface()] = struct{}{}
		ids.Record(k, entry.Key)

		return d.writeMapEntry(&w, k, decodeKeyAs, entry.Key, entry.Value)
	})
	if err != nil {
		return err
	}
	dst.Set(mapValue)
	if repeatErr != nil {
		// The repeat stops the document, so return it even after a field error.
		return repeatErr
	}
	if clashErr != nil {
		return clashErr
	}

	return w.fieldErr
}

// mapWriter holds the state of decodeMap: the destination, the map being filled, and the keys written.
type mapWriter struct {
	dst, value reflect.Value
	// written holds the keys the mapping has written, its own and the merged ones.
	written map[any]struct{}
	// fieldErr keeps the first error that does not stop the document.
	fieldErr error
}

// writeMapEntry decodes value, and writes it in w under k, the decoded form of key. It returns an error that stops the
// document, and keeps any other in w.
func (d *Decoder) writeMapEntry(w *mapWriter, k reflect.Value, decodeKeyAs reflect.Type, key, value ast.Node) error {
	valueType := w.value.Type().Elem()
	if valueType.Kind() == reflect.Pointer && ast.IsNull(value) {
		// Set the pointer to nil.
		w.value.SetMapIndex(k, reflect.Zero(valueType))

		return nil
	}
	prevEntry := d.enterEntry(key.GetToken())
	dstValue, err := d.createDecodedNewValue(valueType, reflect.Value{}, value)
	d.entryKey = prevEntry
	if stopsTheDocument(err) {
		keepBeforeRepeat(err, w.dst, w.value, k, dstValue, decodeKeyAs)

		return err
	}
	if err != nil && w.fieldErr == nil {
		w.fieldErr = err
	}
	if !dstValue.IsValid() {
		// Return here: for an invalid value, SetMapIndex would delete the caller's entry.
		return nil
	}
	if !k.IsValid() {
		// Expect a nil key.
		nilKey := d.createDecodableValue(decodeKeyAs)
		w.written[nilKey.Interface()] = struct{}{}
		w.value.SetMapIndex(nilKey, dstValue)

		return nil
	}
	if decodeKeyAs.Kind() != k.Kind() {
		return yamlerrors.NewSyntax(
			fmt.Sprintf("cannot convert %q type to %q type", k.Kind(), w.value.Type().Key().Kind()),
			key.GetToken(),
		)
	}
	w.value.SetMapIndex(k, dstValue)

	return nil
}

// mapRepeat returns the error for a key the parse recorded as repeated in mapNode, read into a map of mapType.
//
// A string-keyed map holds one entry for two keys of one name, so it rejects a repeat by name.
// A map keyed by value rejects a repeat by value.
// admitMapKey checks the decoded keys: 1 and 1.0 are two names and one float64.
// Under a merge, mapNodeOf has already rejected the repeats.
func (d *Decoder) mapRepeat(mapNode ast.MapNode, mapType reflect.Type) error {
	m, isMapping := mapNode.(*ast.MappingNode)
	if !isMapping || d.merging {
		return nil
	}

	return astutils.RefuseRepeats(m, mapType.Key().Kind() == reflect.String)
}

// skipUnhashableBeside drops err, and returns nil,
// when err reports a key Go cannot hash and the mapping holds a repeat.
// The decoder returns the repeat, as the walk does, and skips the entry under that key.
func skipUnhashableBeside(repeatErr, err error) error {
	if repeatErr != nil && errors.Is(err, yamlerrors.ErrUnhashableKey) {
		return nil
	}

	return err
}

// keepBeforeRepeat writes the entry k and the map into dst when err is a repeat inside the entry's value.
// The caller then keeps what was decoded before the repeat, as on the walk.
func keepBeforeRepeat(err error, dst, mapValue, k, value reflect.Value, decodeKeyAs reflect.Type) {
	if !errors.Is(err, yamlerrors.ErrDuplicateKey) || !value.IsValid() || !k.IsValid() || decodeKeyAs.Kind() != k.Kind() {
		return
	}
	mapValue.SetMapIndex(k, value)
	dst.Set(mapValue)
}

// decodeMapKey decodes key into a map whose keys are of keyType, and returns the key with the type it was decoded as.
// Under UseStringKeys a map that takes any key reads its keys as strings.
func (d *Decoder) decodeMapKey(keyType reflect.Type, key ast.Node) (reflect.Value, reflect.Type, error) {
	decodeKeyAs := keyType
	if d.useStringKeys && keyType.Kind() == reflect.Interface {
		// The map takes any key, so a scalar key would have the Go type its text resolves to.
		// Decode it as a string, as for a map[string]any, so that the two give the same key names.
		decodeKeyAs = reflect.TypeFor[string]()
	}
	k := d.createDecodableValue(decodeKeyAs)
	switch {
	case d.canDecodeByUnmarshaler(k):
		if err := d.decodeByUnmarshaler(k, key); err != nil {
			return reflect.Value{}, nil, err
		}
	case decodeKeyAs.Kind() == reflect.String:
		name, err := d.stringMapKey(key)
		if err != nil {
			return reflect.Value{}, nil, err
		}
		k = reflect.ValueOf(name).Convert(decodeKeyAs)
	default:
		keyVal, err := d.createDecodedNewValue(decodeKeyAs, reflect.Value{}, key)
		if err != nil {
			return reflect.Value{}, nil, err
		}
		k = keyVal
	}

	return k, decodeKeyAs, nil
}

// stringMapKey returns the string for key in a map keyed by a string kind.
//
// It returns the same key as nodeToValue gives a map[string]any.
// Do not decode the key with createDecodedNewValue:
// a null would give "", the Go zero value, and "null: a" beside "\"\": b" would be rejected as a duplicate key.
func (d *Decoder) stringMapKey(key ast.Node) (string, error) {
	keyValue, err := d.nodeToValue(key)
	if err != nil {
		return "", err
	}
	if _, named := ast.KeyName(key); named == token.KeyOther &&
		keyValue != nil && !reflect.TypeOf(keyValue).Comparable() {
		// The key is a sequence or a mapping.
		// Return the error with its Go type, before astutils.MapKeyString rejects it.
		//
		// The check uses the name of the key, and not only whether its decoded value is comparable,
		// because the destination is keyed by a string.
		// ast.KeyName names every scalar, and returns token.KeyOther for a collection alone.
		// "!!binary aGVsbG8=: x" is valid here, and gives {"aGVsbG8=": "x"}, as it does in an any.
		return "", yamlerrors.NewUnhashableKey(reflect.TypeOf(keyValue), key.GetToken())
	}
	name, err := astutils.MapKeyString(key, keyValue)
	if err != nil {
		return "", err
	}
	return d.strs.Clone(name), nil
}

func (d *Decoder) fileToReader(file string) (io.Reader, error) {
	reader, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	return reader, nil
}

func (d *Decoder) isYAMLFile(file string) bool {
	ext := filepath.Ext(file)
	if ext == ".yml" {
		return true
	}
	if ext == ".yaml" {
		return true
	}
	return false
}

func (d *Decoder) readersUnderDir(dir string) ([]io.Reader, error) {
	pattern := dir + "/*"
	matches, err := filepath.Glob(pattern)
	if err != nil {
		return nil, err
	}
	readers := []io.Reader{}
	for _, match := range matches {
		if !d.isYAMLFile(match) {
			continue
		}
		reader, err := d.fileToReader(match)
		if err != nil {
			return nil, err
		}
		readers = append(readers, reader)
	}
	return readers, nil
}

func (d *Decoder) readersUnderDirRecursive(dir string) ([]io.Reader, error) {
	readers := []io.Reader{}
	if err := filepath.Walk(dir, func(path string, _ os.FileInfo, _ error) error {
		if !d.isYAMLFile(path) {
			return nil
		}
		reader, readerErr := d.fileToReader(path)
		if readerErr != nil {
			return readerErr
		}
		readers = append(readers, reader)
		return nil
	}); err != nil {
		return nil, err
	}
	return readers, nil
}

func (d *Decoder) resolveReference() error {
	for _, opt := range d.opts {
		if err := opt(d); err != nil {
			return err
		}
	}
	for _, file := range d.referenceFiles {
		reader, err := d.fileToReader(file)
		if err != nil {
			return err
		}
		d.referenceReaders = append(d.referenceReaders, reader)
	}
	for _, dir := range d.referenceDirs {
		if !d.isRecursiveDir {
			readers, err := d.readersUnderDir(dir)
			if err != nil {
				return err
			}
			d.referenceReaders = append(d.referenceReaders, readers...)
		} else {
			readers, err := d.readersUnderDirRecursive(dir)
			if err != nil {
				return err
			}
			d.referenceReaders = append(d.referenceReaders, readers...)
		}
	}
	for _, reader := range d.referenceReaders {
		bytes, err := io.ReadAll(reader)
		if err != nil {
			return err
		}

		// parse adds the anchors of the file to d.anchorNodeMaps.
		if _, err := d.parse(bytes); err != nil {
			return err
		}

		// Every later file, and every document of the input, can use the anchors of a reference file.
		// Its documents are not part of the input, so merge their anchor maps here,
		// and do not leave them to be indexed by stream position later.
		for _, m := range d.anchorNodeMaps {
			maps.Copy(d.referenceAnchorNodeMap, m)
		}
		d.anchorNodeMaps = nil
		d.commentMaps = nil
	}
	d.isResolvedReference = true
	return nil
}

// parserOptions returns the parser options set by the options of this decoder.
func (d *Decoder) parserOptions() []parser.Option {
	var opts []parser.Option
	if d.toCommentMap != nil {
		opts = append(opts, parser.WithComments())
	}
	if d.allowDuplicateMapKey {
		opts = append(opts, parser.WithAllowDuplicateMapKey())
	}
	if len(d.referenceAnchorNodeMap) > 0 {
		// The parser rejects an alias with no anchor in its own document.
		// parser.WithAnchors declares the anchors of the reference files, so that the parser accepts an alias to them.
		opts = append(opts, parser.WithAnchors(d.referenceAnchorNodeMap))
	}
	if d.firstLine > 1 {
		opts = append(opts, parser.WithFirstLine(d.firstLine))
	}

	// Append these last, so that a parser option from the caller overrides one set by a decode option.
	opts = append(opts, d.extraParserOptions...)

	return opts
}

// parse reads bytes into a tree of the documents that hold a value.
//
// On a parse error, it returns the error with the documents read before the broken one, which a Decoder still decodes.
// It returns a nil file only when the parser read none.
func (d *Decoder) parse(bytes []byte) (*ast.File, error) {
	f, parseErr := parser.ParseBytes(bytes, d.parserOptions()...)
	if f == nil {
		return nil, parseErr
	}
	normalizedFile := &ast.File{}
	// The map belongs to the caller.
	// A stream read by pieces parses a document after decoding the ones before it,
	// so collect the comments in another map, and keep those the caller already has.
	callers := d.toCommentMap
	if callers != nil {
		d.toCommentMap = CommentMap{}
		defer func() { d.toCommentMap = callers }()
	}
	for _, doc := range f.Docs {
		if !doc.HoldsValue() {
			continue
		}
		normalizedFile.Docs = append(normalizedFile.Docs, doc)

		// Each document of a stream is independent, and gets its own anchor map.
		// An alias to an anchor of an earlier document finds nothing.
		// The maps are kept beside the documents, as the comment maps are,
		// because parse reads the whole stream, and decode then reads one document at a time.
		//
		// The parser has collected the anchors in ast.DocumentNode.Anchors, so copy them from there.
		anchors := make(map[string]ast.Node, len(doc.Anchors)+len(d.referenceAnchorNodeMap))
		maps.Copy(anchors, d.referenceAnchorNodeMap)
		maps.Copy(anchors, doc.Anchors)
		d.anchorNodeMaps = append(d.anchorNodeMaps, anchors)

		if d.toCommentMap == nil {
			continue
		}

		// Read the comments only when the caller passed a CommentMap.
		d.anchorNodeMap = anchors
		d.anchorValueMap = make(map[string]reflect.Value)
		if err := d.collectComments(doc.Body); err != nil {
			return nil, err
		}

		cm := CommentMap{}
		maps.Copy(cm, d.toCommentMap)
		d.commentMaps = append(d.commentMaps, cm)
		clear(d.toCommentMap)
		if len(callers) > 0 && (d.pieces == nil || d.pieces.delivered == 0) {
			clear(callers)
		}
	}

	return normalizedFile, parseErr
}

// collectComments fills the caller's map of CommentToMap.
//
// It reads the document as the decode does, because the map is keyed by the path of the node that holds each comment.
func (d *Decoder) collectComments(body ast.Node) error {
	// The next decode counts the same merges and aliases again, so restore the counts after this one.
	merged, built, written := d.merged, d.built, d.text.written
	defer func() { d.merged, d.built, d.text.written = merged, built, written }()
	d.merged, d.built, d.text.written = 0, 0, 0
	if err := d.countMerges(body); err != nil {
		return err
	}
	_, err := d.nodeToValue(body)

	return err
}

func (d *Decoder) isInitialized() bool {
	return d.parsedFile != nil || d.stream != nil
}

// canWalk reports whether this decode can walk the source into v, without building a tree.
//
// valueBuilder builds a bare "any" during the parse, anchors and aliases included.
// typedBuilder fills a struct, and stops at a node it cannot read.
// See errNeedsTheTree.
// Everything else needs the tree:
//   - a CommentMap is keyed by the paths of the nodes carrying the comments;
//   - ReferenceFiles, ReferenceDirs and ReferenceReaders declare anchors from other documents;
//   - [CustomUnmarshaler] needs the node of each value it decodes,
//     and so does [UseJSONUnmarshaler] for any destination but a bare "any";
//   - walkableType rejects some destination types, and a yaml.Node of go.yaml.in/yaml/v3 at the root needs the tree.
func (d *Decoder) canWalk(v reflect.Value) bool {
	if d.toCommentMap != nil {
		return false
	}
	if len(d.referenceFiles) > 0 || len(d.referenceDirs) > 0 || len(d.referenceReaders) > 0 {
		return false
	}
	if len(d.customUnmarshalerMap) > 0 {
		return false
	}
	if !v.IsValid() || v.Kind() != reflect.Pointer || v.IsNil() {
		return false
	}

	dst := v.Elem()
	if v3NodeLayoutOf(dst.Type()) != nil {
		// A yaml.Node at the root holds the document node, which the decode builds from the tree.
		return false
	}
	if codecutils.HoldsAnything(dst) {
		return true
	}

	// A struct can be walked, unless an option needs the tree.
	if d.useJSONUnmarshaler {
		return false
	}
	if !dst.CanSet() {
		return false
	}

	return walkableType(dst.Type(), d.tagMode())
}

func (d *Decoder) decodeInit(v reflect.Value) error {
	if !d.isResolvedReference {
		if err := d.resolveReference(); err != nil {
			return err
		}
	}
	src, err := codecutils.ReadAll(d.reader)
	if err != nil {
		return err
	}
	// Keep the document: an error found while decoding prints the lines around its position.
	// d.source shares the bytes the tree was built from, and does not copy them.
	d.source = yamlerrors.Source{Text: nocopy.String(src), FirstLine: 1}
	d.src = src
	d.resetBudgets(len(src))

	if d.canWalk(v) {
		if !d.firstOnly {
			d.stream = newWalkStream(d, src)

			return nil
		}
		switch _, err := unmarshalWalking(d, src, v); {
		case err == nil:
			d.walkedFirst = true

			return nil
		case !errors.Is(err, errNeedsTheTree):
			return err
		}
		// The walk could not fill v.
		// Read the source again into a tree.
	}

	file, err := d.parse(src)
	if file == nil {
		return err
	}
	d.parsedFile, d.pendingErr = file, err

	return nil
}

// decodeWalking reads the next document of the stream into v by walking it, and
// returns true when it has.
//
// It returns false when the document or v needs a tree.
// The walk then stops for good:
// decodeWalking reads the source into a tree,
// and the decode starts the current document again, over the values the walk already wrote.
func (d *Decoder) decodeWalking(v reflect.Value) (bool, error) {
	w := d.stream
	if d.canWalk(v) {
		err := w.decode(v)
		d.streamIndex = w.st.delivered
		switch {
		case err == nil:
			return true, nil
		case errors.Is(err, errEndOfStream):
			return true, io.EOF
		case !errors.Is(err, errNeedsTheTree):
			return true, err
		}
	}

	w.close()
	d.stream = nil
	d.streamIndex = w.st.delivered

	return false, d.buildTree()
}

// buildTree reads the source into a tree, for a decode the walk cannot serve.
//
// One Decoder may receive different destinations for the documents of one stream,
// and the first one may have selected the walk.
func (d *Decoder) buildTree() error {
	file, err := d.parse(d.src)
	if file == nil {
		d.streamErr = err

		return err
	}
	d.parsedFile, d.pendingErr = file, err

	return nil
}

func (d *Decoder) decode(v reflect.Value) error {
	if d.walkedFirst {
		// The walk has already filled the destination of Unmarshal.
		d.walkedFirst = false
		d.streamIndex++

		return nil
	}
	if d.stream != nil {
		if done, err := d.decodeWalking(v); done || err != nil {
			return err
		}
	}

	d.decodeDepth = 0
	d.anchorValueMap = make(map[string]reflect.Value)
	if d.streamIndex >= len(d.parsedFile.Docs) && d.pendingErr != nil {
		// The stream stops at the broken document, for this Decode and every later one.
		d.streamErr = d.pendingErr

		return d.pendingErr
	}
	if len(d.parsedFile.Docs) == 0 {
		// An empty document.
		dst := v.Elem()
		if dst.IsValid() {
			dst.Set(reflect.Zero(dst.Type()))
		}
	}
	if len(d.parsedFile.Docs) <= d.streamIndex {
		return io.EOF
	}
	doc := d.parsedFile.Docs[d.streamIndex]
	d.docSchema = doc.Schema
	body := doc.Body
	if doc.IsEmpty() {
		// A document with only a "---" or a "..." holds the empty node, which decodes to null.
		// Move the stream index past it too: otherwise, every later Decode would stop at this document.
		if dst := v.Elem(); dst.IsValid() {
			dst.Set(reflect.Zero(dst.Type()))
		}
		d.streamIndex++

		return nil
	}
	if body == nil {
		return nil
	}
	if len(d.commentMaps) > d.streamIndex {
		maps.Copy(d.toCommentMap, d.commentMaps[d.streamIndex])
	}
	d.anchorNodeMap = d.anchorNodeMaps[d.streamIndex]
	// Move to the next document even when this one fails,
	// as encoding/json.Decoder moves past a value that does not fit.
	// Otherwise, every later Decode would return the same error, and a Decode loop would never end.
	if root := v.Elem(); root.IsValid() {
		if layout := v3NodeLayoutOf(root.Type()); layout != nil {
			// A yaml.Node at the root receives the document node, as in v3.
			root.Set(d.newV3NodeBuilder(layout).document(doc, body).Elem())
			d.streamIndex++

			return nil
		}
	}
	err := d.countMerges(body)
	if err == nil {
		err = d.decodeValue(v.Elem(), body)
	}
	d.streamIndex++

	return err
}
