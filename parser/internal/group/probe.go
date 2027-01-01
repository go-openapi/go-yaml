// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

//go:build !yamlprobe

package group

// poisonLeaves and poisonGroups stamp released cells,
// and reviveLeaf and reviveGroup clear the stamp of a cell in use again.
// They do nothing in this build.
// See probe_on.go for the yamlprobe build.
func poisonLeaves(_ []TapeToken) {}

func poisonGroups(_ []TokenGroup) {}

func reviveLeaf(_ *TapeToken) {}

func reviveGroup(_ *TokenGroup) {}

// checkLive does nothing in this build.
// Under yamlprobe it reports a read of a cell the grouper has released, and at names the accessor that read it.
func (t *TapeToken) checkLive(_ string) {}

func (g *TokenGroup) checkLive(_ string) {}
