//go:build e2e

package main

// The automation plugin lets a script drive the app over a local socket. It
// is compiled only into explicit end-to-end builds:
//
//	$env:GOFLAGS = "-tags=e2e";
//	$env:MYGO_AUTOMATION = "tcp::9000";
//	go tool mygo build -debug
import _ "github.com/egoist/mygo/plugins/automation"
