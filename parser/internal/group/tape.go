// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package group

import (
	"github.com/go-openapi/go-yaml/token"
)

// TapeToken holds a token read by the scanner, and the group it was joined into, if any.
//
// It holds the scanner's token by value, so a document's token is stored once, on the tape.
// RawToken returns a pointer into the TapeToken, which the tree keeps.
// The pointer stays valid as long as the tape chunk that holds it.
//
// A stage turns a token into a group in place, by setting Group on it.
// The accessors therefore read Group first: raw is the token as read, and Group the group it became.
type TapeToken struct {
	raw   token.Token
	Group *TokenGroup
	// seq is the token's index on the tape, counted from the first token of the scanner.
	// A walk uses it to tell the arena how far the descent has read, and the arena reclaims the tokens behind that.
	seq int
}

// NewSynthetic returns a token holding tk, for a token the parser makes itself:
// an implicit null, or a placeholder for a tag's absent value.
//
// The token is not on the tape, so it stays valid when the tape reclaims its chunks.
// A parse makes few of them, and each is one small allocation.
func NewSynthetic(tk *token.Token) *TapeToken {
	if tk == nil {
		return nil
	}

	return &TapeToken{raw: *tk}
}

// Raw sets t to the token tk read by the scanner, at index seq of the tape, and clears its group.
func (t *TapeToken) Raw(tk token.Token, seq int) {
	t.raw, t.Group, t.seq = tk, nil, seq
}

// Seq returns the token's index on the tape.
//
// A token that became a group keeps the seq of the token it was made from, which is where the group begins.
// Seq reads the group only when seq is zero, for a token made by the grouping and not read from the stream.
// It returns 0 both for the first token of the stream and for a token with no index.
func (t *TapeToken) Seq() int {
	if t == nil {
		return 0
	}
	if t.seq > 0 {
		return t.seq
	}
	if t.Group != nil {
		return t.Group.First().Seq()
	}

	return 0
}

func (t *TapeToken) RawToken() *token.Token {
	if t == nil {
		return nil
	}
	t.checkLive("TapeToken.RawToken")
	if t.Group != nil {
		return t.Group.RawToken()
	}

	return &t.raw
}

func (t *TapeToken) Type() token.Type {
	if t == nil {
		return 0
	}
	t.checkLive("TapeToken.Type")
	if t.Group != nil {
		return t.Group.TokenType()
	}

	return t.raw.Type
}

func (t *TapeToken) GroupType() TokenGroupType {
	if t == nil {
		return TokenGroupNone
	}
	t.checkLive("TapeToken.GroupType")
	if t.Group == nil {
		return TokenGroupNone
	}

	return t.Group.Type
}

func (t *TapeToken) Line() int {
	if t == nil {
		return 0
	}
	if t.Group != nil {
		return t.Group.Line()
	}

	return int(t.raw.Position.Line)
}

func (t *TapeToken) Column() int {
	if t == nil {
		return 0
	}
	if t.Group != nil {
		return t.Group.Column()
	}

	return int(t.raw.Position.Column)
}

func (t *TapeToken) SetGroupType(typ TokenGroupType) {
	if t.Group == nil {
		return
	}
	t.Group.Type = typ
}

/*
func (t *TapeToken) Dump() {
	ctx := new(groupTokenRenderContext)
	if t.Group == nil {
		fmt.Fprint(os.Stdout, t.raw.Value)

		return
	}
	t.Group.dump(ctx)
	fmt.Fprintf(os.Stdout, "\n")
}

func (t *TapeToken) dump(ctx *groupTokenRenderContext) {
	if t.Group == nil {
		fmt.Fprint(os.Stdout, t.raw.Value)

		return
	}
	t.Group.dump(ctx)
}
*/
