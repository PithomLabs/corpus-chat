// Package web embeds the single-page chat UI.
package web

import "embed"

// FS is the static UI served by the Go process.
//
//go:embed index.html app.js style.css
var FS embed.FS
