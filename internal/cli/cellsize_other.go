//go:build !unix

package cli

import "os"

// cellSize is not known here, so pictures are drawn as text.
func cellSize(*os.File) (cellW, cellH int, ok bool) { return 0, 0, false }
