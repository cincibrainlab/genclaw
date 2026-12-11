//go:build !unix

package providers

import "testing"

func TestPrivateOllamaUnsupportedFailsClosed(test *testing.T) {
	if provider, err := NewPrivateOllamaProvider("model.sock"); provider != nil || err == nil {
		test.Fatal("unsupported platform admitted private provider")
	}
}
