// Package web holds the built web client, served by the API binary.
package web

import "embed"

// Dist is the output of the web build. web/dist/.keep lets the Go build run before the first web build.
//
//go:embed all:dist
var Dist embed.FS
