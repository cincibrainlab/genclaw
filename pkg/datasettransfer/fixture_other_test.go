//go:build !linux

package datasettransfer

import "testing"

func provisionFixture(t *testing.T, name string, catalog map[string]CatalogEntry, ceiling, reserve int64) string {
	t.Helper()
	t.Skip("protected authority requires Linux fixture")
	return ""
}
