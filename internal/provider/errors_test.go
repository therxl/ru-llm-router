package provider

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestHTTPError(t *testing.T) {
	for _, c := range []struct {
		status int
		body   string
		local  bool
		want   ErrorKind
	}{
		{401, `secret`, false, AuthError}, {403, "", false, PermissionDenied}, {404, `{"error":{"code":"model_not_found"}}`, false, ModelNotFound}, {404, `{"error":"model 'x' not found"}`, true, ModelNotFound}, {404, "", false, EndpointNotFound}, {429, `{"error":{"type":"insufficient_quota"}}`, false, QuotaExceeded}, {429, "", false, RateLimit}, {503, "", false, Unavailable}, {504, "", false, Timeout}, {400, "", false, RequestFailed},
	} {
		var e *Error
		err := HTTPError(c.status, []byte(c.body), c.local)
		if !errors.As(err, &e) || e.Kind != c.want || strings.Contains(err.Error(), "secret") {
			t.Fatalf("status %d: %v", c.status, err)
		}
	}
}
func TestTransportError(t *testing.T) {
	for _, c := range []struct {
		err  error
		want ErrorKind
	}{{context.Canceled, Canceled}, {context.DeadlineExceeded, Timeout}, {errors.New("secret"), Unavailable}} {
		if TransportError(c.err).Error() != string(c.want) {
			t.Fatal(c.want)
		}
	}
}
func TestReadResponse(t *testing.T) {
	if b, e := ReadResponse(strings.NewReader("123"), 3); e != nil || string(b) != "123" {
		t.Fatal(b, e)
	}
	if _, e := ReadResponse(strings.NewReader("1234"), 3); e == nil || e.Error() != string(InvalidResponse) {
		t.Fatal(e)
	}
}
