//go:build unix

package modes

import (
	"golang.org/x/sys/unix"
	"os"
)

func silenceStderr(file *os.File) error { return unix.Dup2(int(file.Fd()), 2) }
