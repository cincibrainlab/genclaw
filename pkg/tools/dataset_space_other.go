//go:build !linux && !darwin

package tools

import "os"

func datasetAvailableBytes(*os.File) (uint64, error) { return 0, ErrDatasetDenied }
