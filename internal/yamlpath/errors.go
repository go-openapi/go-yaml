// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

package yamlpath

import "errors"

var (
	// ErrInvalidQuery is returned when a step does not apply to its node, such as an index into a mapping.
	ErrInvalidQuery = errors.New("invalid query")
	// ErrInvalidPath is returned for a Path with no step, which neither PathString nor PathBuilder built.
	ErrInvalidPath = errors.New("invalid path instance")
	// ErrInvalidPathString is returned for text that is not a YAML path.
	ErrInvalidPathString = errors.New("invalid path string")
	// ErrNotFoundNode is returned when a path matches no node of the document.
	ErrNotFoundNode = errors.New("node not found")
)
