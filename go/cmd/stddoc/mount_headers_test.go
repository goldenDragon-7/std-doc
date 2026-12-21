package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"stddoc/pkg/stddocserve"
)

func TestMountOnHostForwardsOwnerHeadersWhenSet(t *testing.T) {
	var gotCitizen, gotHost, gotUser string
	var hasCitizen, hasHost, hasUser bool

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/mounts" {
			t.Fatalf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		_, hasCitizen = r.Header["X-Cf-Citizen"]
		_, hasHost = r.Header["X-Cf-Host"]
		_, hasUser = r.Header["X-Cf-User"]
		gotCitizen = r.Header.Get("X-Cf-Citizen")
		gotHost = r.Header.Get("X-Cf-Host")
		gotUser = r.Header.Get("X-Cf-User")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok": true,
			"mount": stddocserve.Mount{
				Slug: "test-doc",
				Dir:  "/tmp/test-doc",
			},
		})
	}))
	defer srv.Close()

	// Case 1: env vars set -> forwarded as X-Cf-* headers.
	t.Setenv("CF_CITIZEN_NAME", "builder-std-doc")
	t.Setenv("CF_HOST_ID", "mac-studio")
	t.Setenv("CF_USER_ID", "david")

	m, err := mountOnHost(srv.URL, stddocserve.MountOptions{Dir: "/tmp/test-doc", Slug: "test-doc"})
	if err != nil {
		t.Fatalf("mountOnHost (with env): %v", err)
	}
	if m.Slug != "test-doc" {
		t.Fatalf("unexpected slug: %q", m.Slug)
	}
	if !hasCitizen || gotCitizen != "builder-std-doc" {
		t.Errorf("X-Cf-Citizen: present=%v val=%q, want builder-std-doc", hasCitizen, gotCitizen)
	}
	if !hasHost || gotHost != "mac-studio" {
		t.Errorf("X-Cf-Host: present=%v val=%q, want mac-studio", hasHost, gotHost)
	}
	if !hasUser || gotUser != "david" {
		t.Errorf("X-Cf-User: present=%v val=%q, want david", hasUser, gotUser)
	}

	// Case 2: env vars unset/whitespace -> headers omitted entirely.
	t.Setenv("CF_CITIZEN_NAME", "")
	t.Setenv("CF_HOST_ID", "   ")
	t.Setenv("CF_USER_ID", "")

	if _, err := mountOnHost(srv.URL, stddocserve.MountOptions{Dir: "/tmp/test-doc", Slug: "test-doc"}); err != nil {
		t.Fatalf("mountOnHost (without env): %v", err)
	}
	if hasCitizen || hasHost || hasUser {
		t.Errorf("expected X-Cf-* headers omitted when env unset, got present citizen=%v host=%v user=%v",
			hasCitizen, hasHost, hasUser)
	}
}
