//go:build !unix

package dbmigrate

import (
	"errors"
	"os"
)

func freeSpace(string) (int64, error) { return 0, errors.New("not available on this system") }

func chownGroup(*os.File, os.FileInfo) {}
