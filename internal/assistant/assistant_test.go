package assistant

import (
	"context"
	"errors"
	"testing"
)

// The dialer refuses a resolved address that is not loopback, whatever the name was.
func TestTheDialerRefusesAnAddressOffThisComputer(t *testing.T) {
	for _, a := range []string{"10.0.0.1:11434", "192.168.1.2:80", "[2001:db8::1]:80", "8.8.8.8:53", "nonsense"} {
		if err := dialLoopback("tcp", a, nil); !errors.Is(err, ErrNotLocal) {
			t.Errorf("dial %s = %v, want ErrNotLocal", a, err)
		}
	}
	for _, a := range []string{"127.0.0.1:11434", "127.9.9.9:1", "[::1]:11434"} {
		if err := dialLoopback("tcp", a, nil); err != nil {
			t.Errorf("dial %s refused: %v", a, err)
		}
	}
}

func TestOnlyALocalHTTPAddressIsAccepted(t *testing.T) {
	for _, ep := range []string{"", "http://192.168.0.9/v1/chat/completions", "https://localhost/v1", "http://localhost.evil.com/",
		"http://u:p@127.0.0.1/", "127.0.0.1:11434", "http:///v1", "http://0.0.0.0:11434/"} {
		if _, err := CheckEndpoint(ep); err == nil {
			t.Errorf("CheckEndpoint(%q) accepted", ep)
		}
	}
	for _, ep := range []string{DefaultEndpoint, "http://localhost:1234/v1/chat/completions", "http://[::1]:8080/v1/chat/completions"} {
		if _, err := CheckEndpoint(ep); err != nil {
			t.Errorf("CheckEndpoint(%q) = %v", ep, err)
		}
	}
}

// Every call judges the address again, before any dial: an https address on loopback would pass the dialer and is
// still refused, so a setting that reached the vault some other way sends nothing.
func TestACallRefusesAnAddressTheSettingWouldRefuse(t *testing.T) {
	for _, ep := range []string{"https://127.0.0.1:1/v1/chat/completions", "http://u@127.0.0.1:1/v1/chat/completions"} {
		if _, err := Ask(context.Background(), ep, "m", []Message{{Role: "user", Content: "x"}}); !errors.Is(err, ErrNotLocal) {
			t.Errorf("Ask(%q) = %v, want ErrNotLocal", ep, err)
		}
		if _, err := Models(context.Background(), ep); !errors.Is(err, ErrNotLocal) {
			t.Errorf("Models(%q) = %v, want ErrNotLocal", ep, err)
		}
	}
}
