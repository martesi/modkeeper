//go:build e2e && !server

package main

// Path reserved by isolated test fixtures for checking that legacy UI task
// state does not change. The production Task Center does not read this path.
var desktopTaskStateDir string
