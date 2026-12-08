//go:build server && !modkeeper_test_network

package main

import "embed"

//go:embed web
var webAssets embed.FS

const webAssetsDir = "web"
