package frontend

import "embed"

// Dist holds the compiled static frontend assets bundled into the Wails binary.
//
//go:embed all:dist
var Dist embed.FS
