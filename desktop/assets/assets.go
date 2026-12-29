// Package assets embeds the desktop shell's native icon images.
package assets

import _ "embed"

// Icon32 is the 32x32 tray/window icon PNG.
//
//go:embed icons/32x32.png
var Icon32 []byte

// Icon128 is the 128x128 window icon PNG.
//
//go:embed icons/128x128.png
var Icon128 []byte

// Icon256 is the 256x256 window icon PNG.
//
//go:embed icons/256x256.png
var Icon256 []byte
