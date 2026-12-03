//go:build !windows && !js

package deck

func workspaceInstanceIdentity(canonicalDir string) string { return canonicalDir }
