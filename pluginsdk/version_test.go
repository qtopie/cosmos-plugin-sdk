package pluginsdk_test

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/qtopie/cosmos-plugin-sdk/pluginsdk"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestVersionCompat_SPEC_SDK_007(t *testing.T) {
	v, err := pluginsdk.ParseSemVer("v0.1.2-rc.1+build.9")
	require.NoError(t, err)
	assert.Equal(t, 0, v.Major)
	assert.Equal(t, 1, v.Minor)
	assert.Equal(t, 2, v.Patch)
	assert.Equal(t, "rc.1", v.Prerelease)

	// Empty constraint allows any valid version
	require.NoError(t, pluginsdk.CheckVersionCompat("", pluginsdk.SDKVersion))

	// Exact & Pre-1.0 range constraints
	require.NoError(t, pluginsdk.CheckVersionCompat("0.1.0", "0.1.0"))
	require.NoError(t, pluginsdk.CheckVersionCompat(">=0.1.0 <0.2.0", "0.1.5"))
	require.NoError(t, pluginsdk.CheckVersionCompat(">= 0.1.0, < 0.2.0", "0.1.0"))
	require.NoError(t, pluginsdk.CheckVersionCompat("^0.1.0", "0.1.9"))
	require.NoError(t, pluginsdk.CheckVersionCompat("^1.2.0", "1.9.0"))

	// Breaking Pre-1.0 minor bump must fail CheckVersionCompat
	err = pluginsdk.CheckVersionCompat(">=0.1.0 <0.2.0", "0.2.0")
	require.Error(t, err)
	assert.True(t, errors.Is(err, pluginsdk.ErrIncompatibleSDKVersion))

	err = pluginsdk.CheckVersionCompat("^0.1.0", "0.2.0")
	require.Error(t, err)
	assert.True(t, errors.Is(err, pluginsdk.ErrIncompatibleSDKVersion))

	err = pluginsdk.CheckVersionCompat(">=0.2.0", pluginsdk.SDKVersion)
	require.Error(t, err)
	assert.True(t, errors.Is(err, pluginsdk.ErrIncompatibleSDKVersion))

	err = pluginsdk.CheckVersionCompat("=0.1.0", "invalid-semver")
	require.Error(t, err)
	assert.True(t, errors.Is(err, pluginsdk.ErrIncompatibleSDKVersion))
}

func TestDependencyIsolation_SPEC_SDK_001(t *testing.T) {
	wd, err := os.Getwd()
	require.NoError(t, err)
	repoRoot := filepath.Dir(wd)

	// 1. starclient must use only Go stdlib
	scCmd := exec.Command("go", "list", "-f", "{{.Imports}}", "./starclient")
	scCmd.Dir = repoRoot
	out, err := scCmd.CombinedOutput()
	require.NoError(t, err, string(out))
	for _, pkg := range strings.Fields(strings.Trim(string(out), "[]\n")) {
		assert.False(t, strings.Contains(pkg, "."), "starclient must stay 100%% stdlib, unexpected import %q", pkg)
	}

	// 2. wasmsdk under wasip1/wasm must use only Go stdlib
	wasmCmd := exec.Command("go", "list", "-f", "{{.Imports}}", "./wasmsdk")
	wasmCmd.Dir = repoRoot
	wasmCmd.Env = append(os.Environ(), "GOOS=wasip1", "GOARCH=wasm")
	wasmOut, err := wasmCmd.CombinedOutput()
	require.NoError(t, err, string(wasmOut))
	for _, pkg := range strings.Fields(strings.Trim(string(wasmOut), "[]\n")) {
		assert.False(t, strings.Contains(pkg, "."), "wasmsdk must stay 100%% stdlib, unexpected import %q", pkg)
	}

	// 3. pluginsdk under wasip1/wasm must exclude gRPC, go-plugin, protobuf, cosmos-star
	psCmd := exec.Command("go", "list", "-f", "{{.Deps}}", "./pluginsdk")
	psCmd.Dir = repoRoot
	psCmd.Env = append(os.Environ(), "GOOS=wasip1", "GOARCH=wasm")
	psOut, err := psCmd.CombinedOutput()
	require.NoError(t, err, string(psOut))
	deps := string(psOut)
	for _, forbidden := range []string{
		"github.com/hashicorp/go-plugin",
		"google.golang.org/grpc",
		"google.golang.org/protobuf",
		"github.com/qtopie/cosmos-star",
	} {
		assert.NotContains(t, deps, forbidden)
	}
}
