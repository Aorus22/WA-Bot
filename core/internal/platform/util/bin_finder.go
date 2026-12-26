package util

import (
	"os"
	"path/filepath"
	"runtime"
)

func GetBinaryPath(binName string) string {
	localBin := filepath.Join("bin", binName)

	if runtime.GOOS == "windows" {
		exeBin := localBin + ".exe"
		if _, err := os.Stat(exeBin); err == nil {
			return exeBin
		}
		if filepath.Ext(localBin) != "" {
			if _, err := os.Stat(localBin); err == nil {
				return localBin
			}
		}
	} else {
		if _, err := os.Stat(localBin); err == nil {
			return localBin
		}
	}

	return binName
}
