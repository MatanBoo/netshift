package web

import "embed"

//go:embed all:static
var assets embed.FS
