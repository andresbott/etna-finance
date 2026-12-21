// Package metainfo holds the version data that the build writes into the binary.
package metainfo

import "time"

func init() {
	if BuildTime == "" {
		BuildTime = time.Now().Format(time.RFC3339)
	}
}

var (
	Version   = "dev-build"
	BuildTime = ""
	ShaVer    = "undefined"
)
