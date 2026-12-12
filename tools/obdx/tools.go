//go:build tools

// tools.go keeps golang.org/x/mobile in go.mod. `gomobile bind` (android/build-core.sh) builds the phone's Go core and
// needs the module in the dependency graph, but no obdx package imports it, so `go mod tidy` (and Dependabot) would
// otherwise drop it and the phone build would fail with "gomobile: missing golang.org/x/mobile dependency".
package main

import _ "golang.org/x/mobile/bind"
