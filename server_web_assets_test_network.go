//go:build server && modkeeper_test_network

package main

import "embed"

// Test server artifacts embed their guarded WASM separately from production assets.
//
//go:embed build/e2e-web
var webAssets embed.FS

const webAssetsDir = "build/e2e-web"
