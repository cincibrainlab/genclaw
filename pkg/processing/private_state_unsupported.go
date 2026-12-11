//go:build !unix

package processing

func privateStateRoot(path string) (string, bool) {
	return "", false
}
