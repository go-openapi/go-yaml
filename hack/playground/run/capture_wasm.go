// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

//go:build js || wasip1

package run

import (
	"os"
)

// capture points os.Stdout at a file in os.TempDir, since os.Pipe does not
// exist on WebAssembly, and reads it back when the run ends. The browser host
// preopens an in-memory /tmp for it.
func capture() func() string {
	f, err := os.CreateTemp("", "stdout-*")
	if err != nil {
		return func() string { return "" }
	}

	saved := os.Stdout
	os.Stdout = f

	return func() string {
		os.Stdout = saved
		_ = f.Close()
		b, _ := os.ReadFile(f.Name())
		_ = os.Remove(f.Name())

		return string(b)
	}
}
