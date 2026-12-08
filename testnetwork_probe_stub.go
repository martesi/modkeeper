//go:build !e2e || !modkeeper_test_network || server || js || wasm

package main

func runNativeTestNetworkProbe() (bool, error) { return false, nil }
