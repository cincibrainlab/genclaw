package agent

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/sipeed/picoclaw/pkg/providers"
	"github.com/sipeed/picoclaw/pkg/workspaceaccess"
)

type accessRetryProvider struct {
	accessFlightProvider
	onCall func(int32) (*providers.LLMResponse, error)
}

func (provider *accessRetryProvider) Chat(context.Context, []providers.Message, []providers.ToolDefinition, string, map[string]interface{}) (*providers.LLMResponse, error) {
	return provider.onCall(provider.calls.Add(1))
}

func TestWorkspaceAccessRetryBoundaries(test *testing.T) {
	for _, mode := range []string{"revoked before retry", "allowed", "final provider error", "revoked after retry response"} {
		test.Run(mode, func(test *testing.T) {
			fixture := liveAccessSocket(test)
			provider := &accessRetryProvider{}
			provider.onCall = func(call int32) (*providers.LLMResponse, error) {
				if call == 1 {
					if mode == "revoked before retry" {
						fixture.revoked.Store(true)
					}
					return nil, &providers.APIError{StatusCode: http.StatusTooManyRequests, RetryAfter: time.Millisecond}
				}
				if mode == "revoked after retry response" {
					fixture.revoked.Store(true)
				}
				if mode == "final provider error" {
					return nil, &providers.APIError{StatusCode: http.StatusTooManyRequests, RetryAfter: time.Millisecond}
				}
				return &providers.LLMResponse{Content: "Genuine allowed reply"}, nil
			}
			loop, messageBus := protectedTestLoop(test, provider)
			result, err := loop.RunJob(test.Context(), trustedAccessMessage(), nil)
			expectedCalls := int32(2)
			if mode == "revoked before retry" {
				expectedCalls = 1
			}
			if provider.calls.Load() != expectedCalls {
				test.Fatalf("provider calls = %d, want %d", provider.calls.Load(), expectedCalls)
			}
			switch mode {
			case "revoked before retry", "revoked after retry response":
				if !errors.Is(err, workspaceaccess.ErrUnavailable) || result != "" {
					test.Fatalf("revoked turn returned result=%q err=%v", result, err)
				}
				if _, _, visible := UserError(err); visible {
					test.Fatal("access denial became a user-visible provider error")
				}
			case "final provider error":
				_, presentation, visible := UserError(err)
				if !visible || presentation == nil {
					test.Fatalf("lost provider error reporting: err=%v", err)
				}
			case "allowed":
				if err != nil || result != "Genuine allowed reply" {
					test.Fatalf("allowed retry returned result=%q err=%v", result, err)
				}
			}
			if mode == "allowed" || mode == "final provider error" {
				outbound, ok := messageBus.SubscribeOutbound(test.Context())
				if !ok || outbound.WorkspaceIdentity == nil || outbound.Content != result || (mode == "final provider error" && outbound.Error == nil) {
					test.Fatal("authorized response lost identity or error presentation")
				}
			} else {
				requireNoProtectedOutbound(test, messageBus)
			}
		})
	}
}

func TestWorkspaceAccessRetryCanceledBackoff(test *testing.T) {
	fixture := liveAccessSocket(test)
	provider := &accessRetryProvider{}
	provider.onCall = func(int32) (*providers.LLMResponse, error) {
		return nil, &providers.APIError{StatusCode: http.StatusTooManyRequests, RetryAfter: time.Second}
	}
	loop, messageBus := protectedTestLoop(test, provider)
	message := trustedAccessMessage()
	ctx, cancel := context.WithCancel(test.Context())
	defer cancel()
	authorized := workspaceAuthorizedProvider{LLMProvider: provider, authorize: func(ctx context.Context) error {
		return loop.checkWorkspace(ctx, message.WorkspaceIdentity, message.Channel, message.ChatID)
	}}
	response, attempts, recovered, err := providers.RetryChat(ctx, authorized, nil, nil, "fixture", nil, func(providers.RetryAttempt) {
		cancel()
	})
	if !errors.Is(err, context.Canceled) || response != nil || attempts != 1 || recovered == nil || provider.calls.Load() != 1 || fixture.checks.Load() != 1 {
		test.Fatalf("canceled backoff: attempts=%d err=%v calls=%d checks=%d", attempts, err, provider.calls.Load(), fixture.checks.Load())
	}
	requireNoProtectedOutbound(test, messageBus)
}
