package federation

import (
	"net/url"
	"strings"
	"testing"

	"github.com/navidrome/navidrome/model"
)

func TestBuildURLSecurity(t *testing.T) {
	tests := []struct {
		name        string
		server      model.FederatedServer
		expectError bool
		errContains string
	}{
		{
			name: "HTTPS with password allowed",
			server: model.FederatedServer{
				URL:      "https://example.com",
				Username: "admin",
				Password: "password123",
			},
			expectError: false,
		},
		{
			name: "HTTP with localhost allowed",
			server: model.FederatedServer{
				URL:      "http://localhost:4533",
				Username: "admin",
				Password: "password123",
			},
			expectError: false,
		},
		{
			name: "HTTP with token allowed",
			server: model.FederatedServer{
				URL:      "http://example.com",
				Username: "admin",
				Token:    "abcdef",
				Salt:     "123456",
			},
			expectError: false,
		},
		{
			name: "HTTP with password blocked",
			server: model.FederatedServer{
				URL:      "http://example.com",
				Username: "admin",
				Password: "password123",
			},
			expectError: true,
			errContains: "refusing to transmit cleartext password",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			client := NewClient(&tc.server)
			_, err := client.buildURL("ping", url.Values{})
			if tc.expectError {
				if err == nil {
					t.Fatalf("expected error containing %q, got nil", tc.errContains)
				}
				if !strings.Contains(err.Error(), tc.errContains) {
					t.Errorf("expected error containing %q, got %q", tc.errContains, err.Error())
				}
			} else {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
			}
		})
	}
}

// Dummy Test so go test doesn't complain
func TestClientInitialization(t *testing.T) {
	client := NewClient(&model.FederatedServer{URL: "https://example.com"})
	if client == nil {
		t.Fatal("expected client to not be nil")
	}
}
