// SPDX-FileCopyrightText: Copyright 2025 go-swagger maintainers
// SPDX-License-Identifier: Apache-2.0

//go:build !js && !wasip1

package run

import (
	"bytes"
	"io"
	"os"
)

// capture points os.Stdout at a pipe and reads it back when the run ends.
// Interpreted code calls the compiled fmt, which writes to os.Stdout, so it
// sees the swap.
func capture() func() string {
	pr, pw, err := os.Pipe()
	if err != nil {
		return func() string { return "" }
	}

	saved := os.Stdout
	os.Stdout = pw

	var buf bytes.Buffer
	done := make(chan struct{})
	go func() {
		_, _ = io.Copy(&buf, pr)
		close(done)
	}()

	return func() string {
		os.Stdout = saved
		_ = pw.Close()
		<-done
		_ = pr.Close()

		return buf.String()
	}
}
