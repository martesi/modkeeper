//go:build !e2e || !modkeeper_test_network

package main

func runNativeTestNetworkProbe() (bool, error) { return false, nil }
