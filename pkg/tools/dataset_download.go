package tools

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net"
	"net/http"
	"time"
)

var ErrDatasetAdmissionDisabled = errors.New("dataset admission disabled: authenticated catalog grants, durable admission, enforced storage quotas and isolated transfer/import service are required")

// DownloadReceipt hashes the exact bytes written, not the HTTP wire representation.
type DownloadReceipt struct {
	RelativePath string
	Bytes        int64
	SHA256       string
}

// RedeemDatasetGrant deliberately has no URL, path, headers or policy arguments.
// It remains unavailable until a trusted external admission and isolation boundary exists.
func RedeemDatasetGrant(ctx context.Context, grantID string) (DownloadReceipt, error) {
	return DownloadReceipt{}, ErrDatasetAdmissionDisabled
}

func newDatasetClient() *http.Client {
	dialer := &net.Dialer{Timeout: 15 * time.Second}
	return &http.Client{
		Transport: &http.Transport{
			DialContext:            webFetchDialer(net.DefaultResolver.LookupNetIP, dialer.DialContext),
			DisableCompression:     true,
			IdleConnTimeout:        30 * time.Second,
			MaxResponseHeaderBytes: 64 * 1024,
			ResponseHeaderTimeout:  30 * time.Second,
			TLSHandshakeTimeout:    15 * time.Second,
			ForceAttemptHTTP2:      true,
		},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("dataset redirect limit exceeded")
			}
			if err := validateWebFetchURL(req.URL); err != nil {
				return errors.New("dataset redirect denied")
			}
			for _, previous := range via {
				if previous.URL.Scheme == "https" && req.URL.Scheme != "https" {
					return errors.New("dataset redirect downgrade denied")
				}
			}
			req.Header.Del("Authorization")
			req.Header.Del("Cookie")
			req.Header.Del("Proxy-Authorization")
			return nil
		},
	}
}

func copyDataset(ctx context.Context, destination io.Writer, source io.Reader, maximum int64) (DownloadReceipt, error) {
	receipt := DownloadReceipt{}
	if maximum <= 0 {
		return receipt, errors.New("invalid dataset byte limit")
	}
	hash := sha256.New()
	buffer := make([]byte, 64*1024)
	emptyReads := 0
	for {
		if err := ctx.Err(); err != nil {
			return receipt, err
		}
		capacity := int64(len(buffer))
		remaining := maximum - receipt.Bytes
		if capacity > remaining {
			capacity = remaining
		}
		if capacity == 0 {
			capacity = 1
		}
		count, readErr := source.Read(buffer[:int(capacity)])
		if count < 0 || count > int(capacity) {
			return receipt, errors.New("invalid dataset reader")
		}
		if err := ctx.Err(); err != nil {
			return receipt, err
		}
		if int64(count) > remaining {
			return receipt, errors.New("dataset byte limit exceeded")
		}
		if count > 0 {
			emptyReads = 0
			written, writeErr := destination.Write(buffer[:count])
			if written < 0 || written > count {
				return receipt, errors.New("invalid dataset writer")
			}
			hash.Write(buffer[:written])
			receipt.Bytes += int64(written)
			if writeErr != nil || written != count {
				return receipt, errors.New("dataset storage write failed")
			}
		} else {
			emptyReads++
			if emptyReads >= 100 {
				return receipt, io.ErrNoProgress
			}
		}
		if readErr == io.EOF {
			receipt.SHA256 = hex.EncodeToString(hash.Sum(nil))
			return receipt, nil
		}
		if readErr != nil {
			return receipt, errors.New("dataset stream read failed")
		}
	}
}

type datasetActivityReader struct {
	source     io.Reader
	timer      *time.Timer
	inactivity time.Duration
}

func (reader datasetActivityReader) Read(buffer []byte) (int, error) {
	count, err := reader.source.Read(buffer)
	if count > 0 {
		reader.timer.Reset(reader.inactivity)
	}
	return count, err
}

func streamDataset(ctx context.Context, destination io.Writer, source io.ReadCloser, maximum int64, inactivity, overall time.Duration) (DownloadReceipt, error) {
	defer source.Close()
	if inactivity <= 0 || overall <= 0 {
		return DownloadReceipt{}, errors.New("invalid dataset deadlines")
	}
	transferContext, cancel := context.WithTimeout(ctx, overall)
	defer cancel()
	stopClose := context.AfterFunc(transferContext, func() { source.Close() })
	defer stopClose()
	timer := time.AfterFunc(inactivity, cancel)
	defer timer.Stop()
	return copyDataset(transferContext, destination, datasetActivityReader{source, timer, inactivity}, maximum)
}
