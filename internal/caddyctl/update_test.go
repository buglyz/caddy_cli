package caddyctl

import (
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestUpdateBinaryVerifiesAndKeepsBackup(t *testing.T) {
	current, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	payload, err := os.ReadFile(current)
	if err != nil {
		t.Fatal(err)
	}
	asset := "caddyctl-linux-" + runtime.GOARCH
	sum := sha256.Sum256(payload)
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		switch filepath.Base(request.URL.Path) {
		case asset:
			_, _ = writer.Write(payload)
		case "caddyctl-checksums.txt":
			_, _ = fmt.Fprintf(writer, "%x  %s\n", sum, asset)
		default:
			http.NotFound(writer, request)
		}
	}))
	defer server.Close()
	t.Setenv("CADDYCTL_GO_RELEASE_BASE_URL", server.URL)
	destination := filepath.Join(t.TempDir(), "caddyctl-go")
	old := []byte("#!/bin/sh\nexit 0\n")
	if err := os.WriteFile(destination, old, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := updateBinary(destination, "latest"); err != nil {
		t.Fatal(err)
	}
	updated, _ := os.ReadFile(destination)
	if string(updated) != string(payload) {
		t.Fatal("destination does not contain verified release binary")
	}
	backup, _ := os.ReadFile(destination + ".bak")
	if string(backup) != string(old) {
		t.Fatal("previous binary backup was not preserved")
	}
}

func TestUpdateBinaryRejectsBadChecksum(t *testing.T) {
	asset := "caddyctl-linux-" + runtime.GOARCH
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if strings.HasSuffix(request.URL.Path, "checksums.txt") {
			_, _ = fmt.Fprintf(writer, "%064d  %s\n", 0, asset)
			return
		}
		_, _ = fmt.Fprint(writer, "not a binary")
	}))
	defer server.Close()
	t.Setenv("CADDYCTL_GO_RELEASE_BASE_URL", server.URL)
	destination := filepath.Join(t.TempDir(), "caddyctl-go")
	old := []byte("old")
	if err := os.WriteFile(destination, old, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := updateBinary(destination, "latest"); err == nil {
		t.Fatal("bad checksum unexpectedly succeeded")
	}
	after, _ := os.ReadFile(destination)
	if string(after) != string(old) {
		t.Fatal("destination changed after checksum failure")
	}
}

func TestReleaseIdentifiersAreStrictlyValidated(t *testing.T) {
	for _, value := range []string{"latest", "go-latest", "v0.1.1", "release+build.1"} {
		if !validReleaseRef(value) {
			t.Errorf("valid release ref rejected: %q", value)
		}
	}
	for _, value := range []string{"../latest", "v1?download=1", "v1#asset", ".", ""} {
		if validReleaseRef(value) {
			t.Errorf("invalid release ref accepted: %q", value)
		}
	}
	for _, value := range []string{"buglyz/caddy_cli", "owner-name/repo.name"} {
		if !validRepository(value) {
			t.Errorf("valid repository rejected: %q", value)
		}
	}
	for _, value := range []string{"buglyz", "../repo", "owner/repo/extra", "owner/repo?x"} {
		if validRepository(value) {
			t.Errorf("invalid repository accepted: %q", value)
		}
	}
}

func TestUpdateVersionDefaultsToRollingRelease(t *testing.T) {
	t.Setenv("CADDYCTL_GO_VERSION", "")
	tests := []struct {
		name string
		args []string
		want string
	}{
		{name: "default", want: "go-latest"},
		{name: "latest flag", args: []string{"--latest"}, want: "go-latest"},
		{name: "fixed ref", args: []string{"--ref", "v0.1.0"}, want: "v0.1.0"},
		{name: "GitHub latest fixed release", args: []string{"--ref", "latest"}, want: "latest"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := updateVersion(test.args)
			if err != nil {
				t.Fatal(err)
			}
			if got != test.want {
				t.Fatalf("version=%q, want %q", got, test.want)
			}
		})
	}
}

func TestUpdateVersionAcceptsShellCompatibleRefForms(t *testing.T) {
	for _, test := range []struct {
		args []string
		want string
	}{
		{[]string{"--ref=v0.2.0"}, "v0.2.0"},
		{[]string{"--main"}, defaultReleaseRef},
	} {
		got, err := updateVersion(test.args)
		if err != nil || got != test.want {
			t.Errorf("updateVersion(%v)=%q,%v want %q", test.args, got, err, test.want)
		}
	}
}

func TestUpdateOptionsAcceptCaddyBinaryAliases(t *testing.T) {
	for _, flag := range []string{"--binary", "--with-binary"} {
		options, err := parseUpdateOptions([]string{flag})
		if err != nil || !options.caddyBinary {
			t.Errorf("parseUpdateOptions(%q)=%+v,%v", flag, options, err)
		}
	}
}
