package main

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestServerURL(t *testing.T) {
	for _, raw := range []string{"https://reforge.example", "https://reforge.example:5173/", "https://[::1]:5173"} {
		got, err := serverURL(raw)
		if err != nil || got != strings.TrimSuffix(raw, "/") {
			t.Errorf("serverURL(%q) = %q, %v", raw, got, err)
		}
	}
	for _, raw := range []string{"http://reforge.example", "https://", "https://user:pass@reforge.example", "https://reforge.example/api", "https://reforge.example?x=1", "https://reforge.example#fragment", "//reforge.example"} {
		if _, err := serverURL(raw); err == nil {
			t.Errorf("accepted invalid origin %q", raw)
		}
	}
}

func TestPostResponseValidation(t *testing.T) {
	cases := []struct {
		name string
		status int
		body string
		wantError bool
	}{
		{"valid response", 200, `{"ok":true}`, false},
		{"trailing JSON", 200, `{"ok":true}{}`, true},
		{"invalid JSON", 200, `not JSON`, true},
		{"oversized response", 200, strings.Repeat(" ", 65537), true},
		{"unauthorized", 401, `{"detail":"invalid credential"}`, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.URL.Path != "/api/agents/check-in" || r.Header.Get("Authorization") != "Bearer test-token" {
					t.Error("unexpected request")
				}
				w.WriteHeader(tc.status)
				fmt.Fprint(w, tc.body)
			}))
			defer server.Close()
			old := client
			client = server.Client()
			client.CheckRedirect = old.CheckRedirect
			defer func() { client = old }()
			var out map[string]any
			err := post(server.URL, "/api/agents/check-in", "test-token", map[string]string{"os":"linux"}, &out)
			if (err != nil) != tc.wantError {
				t.Fatalf("post error = %v, want error %v", err, tc.wantError)
			}
			if tc.status == 401 {
				var status *responseError
				if !errors.As(err, &status) || status.status != 401 {
					t.Fatalf("expected typed 401 error, got %v", err)
				}
			}
		})
	}
}

func TestPostDoesNotFollowRedirects(t *testing.T) {
	for _, code := range []int{301, 302, 307, 308} {
		t.Run(fmt.Sprint(code), func(t *testing.T) {
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/redirected" {
					t.Error("agent followed redirect with an authenticated request")
					w.WriteHeader(200)
					return
				}
				http.Redirect(w, r, "/redirected", code)
			}))
			defer server.Close()
			old := client
			client = server.Client()
			client.CheckRedirect = old.CheckRedirect
			defer func() { client = old }()
			var out map[string]any
			err := post(server.URL, "/api/agents/check-in", "test-token", nil, &out)
			var status *responseError
			if !errors.As(err, &status) || status.status != code {
				t.Fatalf("expected redirect rejection, got %v", err)
			}
		})
	}
}
