// Package envkit embeds the original Ubuntu initialization entry point.
package envkit

import _ "embed"

//go:embed install-ubuntu.sh
var Installer string
