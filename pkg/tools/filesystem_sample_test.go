package tools

import (
	"strings"
	"testing"
)

func TestBinarySampleUTF8Boundary(test *testing.T) {
	for _, prefix := range []int{4093, 4094, 4095} {
		if looksBinaryFileContent([]byte(strings.Repeat("a", prefix) + "🌍tail")) {
			test.Fatal("valid UTF-8 crossing sample boundary rejected")
		}
	}
	for _, content := range [][]byte{[]byte("abc\x00"), []byte("abc\xff"), append([]byte(strings.Repeat("a", 4095)), 0xff, 'a')} {
		if !looksBinaryFileContent(content) {
			test.Fatal("invalid sample accepted")
		}
	}
}
