// Package assets embeds the desktop shell's native icon images.
package assets

import _ "embed"

// Icon32 is the 32x32 tray/window icon PNG.
//
//go:embed icons/32x32.png
var Icon32 []byte
