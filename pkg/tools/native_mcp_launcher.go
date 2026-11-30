//go:build unix

package tools

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"
)

// withNativeMCPJob is not registered as a tool. Its control credential must
// come from a trusted launcher, not a model or tool argument.
func withNativeMCPJob(ctx context.Context, endpoint, socket, control string, run func(context.Context, *nativeMCPPrototype) error) (result error) {
	fail := errors.New("per-job MCP admission unavailable")
	rawControl, err := base64.RawURLEncoding.DecodeString(control)
	id, ok := SenderIdentityFromContext(ctx)
	if err != nil || len(rawControl) < 32 || !ok || id.Channel != "discord" || run == nil || requireNativePersonalDM(ctx) != nil {
		return fail
	}
	expires := time.Now().Add(10 * time.Minute)
	if deadline, ok := ctx.Deadline(); ok && deadline.Before(expires) {
		expires = deadline
	}
	if expires.Unix() <= time.Now().Unix() {
		return fail
	}
	client, err := nativeConnectorClient(socket)
	if err != nil {
		return fail
	}
	defer client.CloseIdleConnections()
	var nonce [32]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return fail
	}
	jobID := base64.RawURLEncoding.EncodeToString(nonce[:])
	request := func(ctx context.Context, path string, body interface{}, expected int) (json.RawMessage, error) {
		data, err := json.Marshal(body)
		if err != nil {
			return nil, fail
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://unix"+path, bytes.NewReader(data))
		if err != nil {
			return nil, fail
		}
		req.Header.Set("Authorization", "Bearer "+control)
		req.Header.Set("Content-Type", "application/json")
		resp, err := client.Do(req)
		if err != nil {
			return nil, fail
		}
		defer resp.Body.Close()
		if resp.StatusCode != expected {
			return nil, fail
		}
		data, err = io.ReadAll(io.LimitReader(resp.Body, 4097))
		if err != nil || len(data) > 4096 {
			return nil, fail
		}
		return data, nil
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if _, err := request(cleanup, "/v1/jobs/cancel", map[string]interface{}{"job_id": jobID, "expires_at": expires.Unix()}, http.StatusNoContent); err != nil {
			result = errors.Join(result, errors.New("per-job MCP cancellation unconfirmed"))
		}
	}()
	data, err := request(ctx, "/v1/jobs", map[string]interface{}{
		"job_id": jobID, "flux_user": id.RawID, "personal_dm": true, "expires_at": expires.Unix(),
	}, http.StatusCreated)
	if err != nil {
		return fail
	}
	var admission struct {
		Capability string `json:"capability"`
	}
	if json.Unmarshal(data, &admission) != nil {
		return fail
	}
	mcp, err := nativeMCPForJob(ctx, endpoint, socket, admission.Capability)
	if err != nil {
		return fail
	}
	if run(ctx, mcp) != nil {
		return errors.New("per-job MCP request failed; reconcile remote state before retrying")
	}
	return nil
}
