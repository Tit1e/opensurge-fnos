//go:build linux

package webui

import "embed"

const assetDir = "dist-fnos"

//go:embed dist-fnos
var assets embed.FS
