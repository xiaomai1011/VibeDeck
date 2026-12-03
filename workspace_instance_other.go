//go:build !windows && !js

package main

func workspaceInstanceIdentity(canonicalDir string) string { return canonicalDir }
