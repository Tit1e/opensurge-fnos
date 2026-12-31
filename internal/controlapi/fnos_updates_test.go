package controlapi

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type updateTransport func(*http.Request) *http.Response

func (f updateTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r), nil }
func TestReleaseValidation(t *testing.T) {
	if !newerRelease("v0.4.10", "v0.4.9") || newerRelease("v0.4.7", "v0.4.7") || newerRelease("v1.0.1-rc.2", "v0.4.7") || newerRelease("v0.4.6", "v0.4.7") || releaseFile("v1.2.3", "arm64") != "opensurge_1.2.3_arm.fpk" || releaseFile("v1.2.3", "386") != "" {
		t.Fatal("version or architecture")
	}
	payload := []byte("package")
	sum := copyDigest(payload)
	if !verifiedPackage(payload, sum) || verifiedPackage([]byte("wrong"), sum) {
		t.Fatal("checksum")
	}
	for _, tt := range []struct {
		name, body, location, sums string
		ok                         bool
	}{
		{"release", `{"tag_name":"v1.2.3"}`, "", sum + "  opensurge_1.2.3_x86.fpk", true},
		{"limited", "", releasesURL + "tag/v1.2.3", sum + "  opensurge_1.2.3_x86.fpk", true},
		{"redirect", "", "https://example.org/tag/v1.2.3", "", false},
		{"draft", `{"tag_name":"v1.2.3","draft":true}`, "", "", false},
		{"duplicate", `{"tag_name":"v1.2.3"}`, "", strings.Repeat(sum+"  opensurge_1.2.3_x86.fpk\n", 2), false},
		{"wrong arch", `{"tag_name":"v1.2.3"}`, "", sum + "  opensurge_1.2.3_arm.fpk", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			c := releaseClient()
			c.Transport = updateTransport(func(r *http.Request) *http.Response {
				code, body := 200, tt.body
				header := http.Header{}
				switch r.URL.String() {
				case releasesAPI:
					if tt.body == "" {
						code = 403
					}
				case releasesURL + "latest":
					code = 302
					header.Set("Location", tt.location)
				case releasesURL + "download/v1.2.3/SHA256SUMS":
					body = tt.sums
				default:
					t.Fatal("unexpected URL")
				}
				return &http.Response{StatusCode: code, Header: header, Body: io.NopCloser(strings.NewReader(body)), Request: r}
			})
			info, err := latestRelease(context.Background(), c, "amd64")
			if (err == nil) != tt.ok || tt.ok && info.SHA != sum {
				t.Fatalf("%v %v", info, err)
			}
		})
	}
}
func TestUpdateRefusesUnverifiedDownload(t *testing.T) {
	s := &Server{}
	s.updates.status = updateStatus{Newer: true, Checked: time.Now().Unix(), Release: &releaseInfo{Tag: "v1.0.0"}}
	w := httptest.NewRecorder()
	s.handleUpdateDownload(w, httptest.NewRequest("GET", "/api/v1/updates/download?tag=v2.0.0", nil))
	if w.Code != 409 {
		t.Fatal(w.Code)
	}
}
