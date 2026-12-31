//go:build !linux

package webui

import "embed"

const assetDir = "dist"

//go:embed dist
var assets embed.FS
