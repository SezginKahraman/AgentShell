// Package packages yerleşik (built-in) marketplace tariflerini ikiliye gömer: builtin/<ad>/ klasörleri bir bildirim (agentshell-package.yaml) ve compose dosyasından oluşur.
package packages

import "embed"

// Builtin yerleşik tarifleri içerir; kök klasör "builtin"dir.
//
//go:embed all:builtin
var Builtin embed.FS
