package webhooks

import (
	"errors"
	"strings"
	"testing"
)

// TestSign - the signature of the Standard Webhooks specification's
// example (its libraries' tests); a secret not "whsec_<base64>" refused.
func TestSign(t *testing.T) {
	got, err := Sign("whsec_MfKQ9r8GKYqrTwjUPD8ILPZIo2LaLaSw", "msg_p5jXN8AQM9LWM0D4loKWxJek", 1614265330, []byte(`{"test": 2432232314}`))
	if err != nil || got != "v1,g0hM9SsE+OTPJTGt/tmIKtSyZlE3uFJELVlNIOLJ1OE=" {
		t.Errorf("signed %q %v", got, err)
	}
	for _, bad := range []string{"", "MfKQ9r8GKYqrTwjUPD8ILPZIo2LaLaSw", "whsec_", "whsec_not base64!"} {
		if _, err := Sign(bad, "msg_1", 1, nil); !errors.Is(err, ErrSecret) {
			t.Errorf("secret %q: %v", bad, err)
		}
	}
}

// TestNewSecret - a new secret signs, and isn't the same twice.
func TestNewSecret(t *testing.T) {
	a, b := NewSecret(), NewSecret()
	if a == b || !strings.HasPrefix(a, "whsec_") || len(a) != len("whsec_")+44 {
		t.Fatalf("secrets %q %q", a, b)
	}
	if _, err := Sign(a, newMessageID(), 1, []byte("{}")); err != nil {
		t.Error(err)
	}
	if id := newMessageID(); !strings.HasPrefix(id, "msg_") || len(id) != 36 || id == newMessageID() {
		t.Errorf("message id %q", id)
	}
}
