package webhooks

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strconv"
	"strings"
)

// The requests are signed as the Standard Webhooks specification says
// (standardwebhooks.com), so its libraries check them: the headers
// webhook-id (the message's id, the same on every attempt),
// webhook-timestamp (the attempt's Unix time) and webhook-signature -
// "v1," and the base64 of the HMAC-SHA256 of "<id>.<timestamp>.<body>"
// keyed with the secret's bytes (the base64 after "whsec_").

// secretPrefix - the start of a webhook's secret.
const secretPrefix = "whsec_"

// ErrSecret - a secret not of the form "whsec_<base64>".
var ErrSecret = errors.New("not a webhook secret")

// NewSecret - a new secret: "whsec_" and the base64 of 32 random bytes.
func NewSecret() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b) // never fails (crypto/rand)
	return secretPrefix + base64.StdEncoding.EncodeToString(b)
}

// secretKey - the HMAC key of secret.
func secretKey(secret string) ([]byte, error) {
	if !strings.HasPrefix(secret, secretPrefix) {
		return nil, ErrSecret
	}
	key, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(secret, secretPrefix))
	if err != nil || len(key) == 0 {
		return nil, ErrSecret
	}
	return key, nil
}

// Sign - the webhook-signature header of the message msgID sent at ts
// (Unix seconds) with body, signed with secret.
func Sign(secret, msgID string, ts int64, body []byte) (string, error) {
	key, err := secretKey(secret)
	if err != nil {
		return "", err
	}
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(msgID + "." + strconv.FormatInt(ts, 10) + "."))
	mac.Write(body)
	return "v1," + base64.StdEncoding.EncodeToString(mac.Sum(nil)), nil
}

// newMessageID - a new message's id: "msg_" and 32 random hex digits.
func newMessageID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return "msg_" + hex.EncodeToString(b)
}
