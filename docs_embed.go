// Package dutyattendance exposes repository documentation to the application.
package dutyattendance

import "embed"

// DocsFS contains the Markdown and brand documentation shipped with the
// binary. MCP resources are backed by this filesystem.
//
//go:embed docs
var DocsFS embed.FS
