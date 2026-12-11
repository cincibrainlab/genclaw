//go:build !unix

package processing

import "testing"

func TestPrivateStateUnsupportedFailsClosed(test *testing.T) {
	if path, valid := privateStateRoot(test.TempDir()); valid || path != "" {
		test.Fatal("unsupported platform admitted private state")
	}
}
