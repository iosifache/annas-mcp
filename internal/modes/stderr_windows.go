package modes

import (
	"golang.org/x/sys/windows"
	"os"
)

func silenceStderr(file *os.File) error {
	return windows.SetStdHandle(windows.STD_ERROR_HANDLE, windows.Handle(file.Fd()))
}
