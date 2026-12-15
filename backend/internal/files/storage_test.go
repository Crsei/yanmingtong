package files

import (
	"context"
	"crypto/rand"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestPresignResolvesRegionInternallyButSignsPublicStagingURL(t *testing.T) {
	bucket := "private-teaching-materials"
	internal := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/"+bucket+"/" || !r.URL.Query().Has("location") {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/xml")
		fmt.Fprint(w, `<LocationConstraint>eu-west-1</LocationConstraint>`)
	}))
	defer internal.Close()
	cfg := Config{Endpoint: strings.TrimPrefix(internal.URL, "http://"), PublicEndpoint: "materials.invalid:8443", PublicSecure: true,
		Bucket: bucket, AccessKey: rand.Text(), SecretKey: rand.Text()}
	s, err := newStorage(cfg)
	if err != nil {
		t.Fatal(err)
	}
	const object = "8ccbe773-fab0-47e6-97dc-e282edc6e8c0"
	up, err := s.presign(context.Background(), "7031ba21-54e4-469a-b438-74f87c3ed537", object, "application/pdf", 300)
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(up.URL)
	if err != nil {
		t.Fatal(err)
	}
	if u.Scheme != "https" || u.Host != cfg.PublicEndpoint || u.Path != "/"+bucket+"/staging/"+object {
		t.Fatal("signed URL did not isolate the public staging endpoint/key")
	}
	q := u.Query()
	if !strings.Contains(q.Get("X-Amz-Credential"), "/eu-west-1/s3/") || q.Get("X-Amz-SignedHeaders") != "content-length;content-type;host" || q.Get("X-Amz-Signature") == "" {
		t.Fatal("signature does not bind the region, size, MIME and public host")
	}
	seconds, err := strconv.Atoi(q.Get("X-Amz-Expires"))
	if err != nil || seconds < 1 || seconds > 900 {
		t.Fatal("not a short-lived staging grant")
	}
	signedAt, err := time.Parse("20060102T150405Z", q.Get("X-Amz-Date"))
	if err != nil || !up.ExpiresAt.Equal(signedAt.Add(time.Duration(seconds)*time.Second)) {
		t.Fatal("advertised expiry differs from signature expiry")
	}
	if len(up.Headers) != 1 || up.Headers["Content-Type"] != "application/pdf" {
		t.Fatal("returned headers must suffice for a browser PUT of the declared blob")
	}
}
