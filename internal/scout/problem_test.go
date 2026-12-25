// Layer 2 (tools): scout says why GitHub gave no answer in a fixed phrase.
// TestProblem, with constructed errors: a proxy that does not answer, or
// whose name does not resolve, is named as the proxy, not as GitHub; a
// proxy whose certificate is not trusted points at the CA certificates.
// Run go test ./internal/scout -run '^TestProblem$'.
package scout

import (
	"crypto/x509"
	"net"
	"net/url"
	"testing"
)

func TestProblem(t *testing.T) {
	proxy := func(err error) error {
		return &url.Error{Op: "Head", URL: "https://github.com", Err: &net.OpError{Op: "proxyconnect", Net: "tcp", Err: err}}
	}
	for _, err := range []error{proxy(&net.DNSError{Err: "no such host", Name: "proxy.invalid"}), proxy(&net.OpError{Op: "dial", Net: "tcp"})} {
		if got, want := problem(err), "the proxy did not answer; check the proxy variables"; got != want {
			t.Errorf("problem(%v) = %q, want %q", err, got, want)
		}
	}
	if got := problem(proxy(x509.UnknownAuthorityError{})); got != "the certificate is not trusted here; the CA certificates may be missing (the package ca-certificates)" {
		t.Errorf("proxy with an untrusted certificate: %q", got)
	}
	if got := problem(&url.Error{Op: "Head", URL: "https://github.com", Err: &net.DNSError{Err: "no such host", Name: "github.com"}}); got != "the name does not resolve" {
		t.Errorf("github's name: %q", got)
	}
}
