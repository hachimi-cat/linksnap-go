package linksnap

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

var pngBytes = []byte("\x89PNG\r\n\x1a\n")

type uploadSeen struct {
	method, path, auth, filename, partType string
	content                                []byte
}

// uploadServer parses each request's multipart body the way the server does (multer
// reads the `logo` part, and takes it by its Content-Type).
func uploadServer(t *testing.T, status int, answer string, seen *[]uploadSeen) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s := uploadSeen{method: r.Method, path: r.URL.Path, auth: r.Header.Get("Authorization")}
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Errorf("not multipart: %v (Content-Type %q)", err, r.Header.Get("Content-Type"))
		} else if fhs := r.MultipartForm.File["logo"]; len(fhs) == 1 {
			s.filename, s.partType = fhs[0].Filename, fhs[0].Header.Get("Content-Type")
			f, _ := fhs[0].Open()
			s.content, _ = io.ReadAll(f)
			_ = f.Close()
		}
		*seen = append(*seen, s)
		w.WriteHeader(status)
		_, _ = w.Write([]byte(answer))
	}))
}

// client.API.QrCodesUploadLogo sends the file as multipart/form-data with the API key and
// returns the envelope's data.
func TestAPIUploadsTheLogoAsMultipart(t *testing.T) {
	var seen []uploadSeen
	srv := uploadServer(t, 200, `{"data":{"logoData":"data:image/png;base64,AA=="},"error":null,"meta":{"requestId":"r"}}`, &seen)
	defer srv.Close()
	c := NewClient(ClientOptions{APIKey: "lsk_live_abc", BaseURL: srv.URL})

	out, err := c.API.QrCodesUploadLogo(context.Background(), &QrCodesUploadLogoArgs{Logo: FormFile{Name: "brand/logo.png", Content: bytes.NewReader(pngBytes)}})
	if err != nil {
		t.Fatal(err)
	}
	if string(out) != `{"logoData":"data:image/png;base64,AA=="}` {
		t.Fatalf("data = %s", out)
	}
	if len(seen) != 1 {
		t.Fatalf("%d requests", len(seen))
	}
	s := seen[0]
	if s.method != "POST" || s.path != "/api/v1/qr-codes/upload-logo" || s.auth != "ApiKey lsk_live_abc" {
		t.Fatalf("sent %+v", s)
	}
	if s.filename != "logo.png" || s.partType != "image/png" || !bytes.Equal(s.content, pngBytes) {
		t.Fatalf("part %q %q %q", s.filename, s.partType, s.content)
	}
}

// A part's type comes from the file name: an SVG goes as image/svg+xml, which the server
// takes; a name without a known extension as application/octet-stream.
func TestAPIUploadPartTypeFromName(t *testing.T) {
	var seen []uploadSeen
	srv := uploadServer(t, 200, `{"data":{},"error":null,"meta":{}}`, &seen)
	defer srv.Close()
	c := NewClient(ClientOptions{APIKey: "lsk_live_abc", BaseURL: srv.URL})
	ctx := context.Background()
	if _, err := c.API.QrCodesUploadLogo(ctx, &QrCodesUploadLogoArgs{Logo: FormFile{Name: "mark.svg", Content: strings.NewReader("<svg/>")}}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.API.QrCodesUploadLogo(ctx, &QrCodesUploadLogoArgs{Logo: FormFile{Content: bytes.NewReader(pngBytes)}}); err != nil {
		t.Fatal(err)
	}
	if seen[0].partType != "image/svg+xml" || seen[0].filename != "mark.svg" {
		t.Fatalf("svg part %+v", seen[0])
	}
	if seen[1].partType != "application/octet-stream" || seen[1].filename != "logo" {
		t.Fatalf("unnamed part %+v", seen[1])
	}
}

// The server's refusal comes back as an *Error with its code and status.
func TestAPIUploadRefusal(t *testing.T) {
	var seen []uploadSeen
	srv := uploadServer(t, 403, `{"data":null,"error":{"code":"FORBIDDEN","message":"QR logo is available on Pro and Business plans only"},"meta":{"requestId":"req_1"}}`, &seen)
	defer srv.Close()
	c := NewClient(ClientOptions{APIKey: "lsk_live_abc", BaseURL: srv.URL})
	_, err := c.API.QrCodesUploadLogo(context.Background(), &QrCodesUploadLogoArgs{Logo: FormFile{Name: "logo.png", Content: bytes.NewReader(pngBytes)}})
	var e *Error
	if !errors.As(err, &e) || e.Code != "FORBIDDEN" || e.Status != 403 || e.RequestID != "req_1" {
		t.Fatalf("err = %v", err)
	}
}

// A required file left unset is an error before any request.
func TestAPIUploadNeedsTheFile(t *testing.T) {
	var seen []uploadSeen
	srv := uploadServer(t, 200, `{}`, &seen)
	defer srv.Close()
	c := NewClient(ClientOptions{APIKey: "lsk_live_abc", BaseURL: srv.URL})
	if _, err := c.API.QrCodesUploadLogo(context.Background(), nil); err == nil || len(seen) != 0 {
		t.Fatalf("err = %v, %d requests", err, len(seen))
	}
}
