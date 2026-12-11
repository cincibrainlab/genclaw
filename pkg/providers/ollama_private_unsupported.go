//go:build !unix

package providers

import "errors"

func NewPrivateOllamaProvider(socket string) (*OllamaProvider, error) {
	return nil, errors.New("private model unavailable")
}
