package messaging

import "testing"

func TestLocalEndpoints(t *testing.T) {
	for _, endpoint := range []string{"", "https://sqs.us-east-1.amazonaws.com:443", "http://floci:4566@external:4566", "http://localhost"} {
		if _, err := New(endpoint); err == nil {
			t.Fatalf("accepted %q", endpoint)
		}
	}
	for _, endpoint := range []string{"http://floci:4566", "http://127.0.0.1:34567"} {
		if _, err := New(endpoint); err != nil {
			t.Fatal(err)
		}
	}
}
