package webpush

// Environment configuration coverage (design §3.1): all-or-none, typed errors
// that name the variable and never the value, the optional TTL/urgency knobs,
// and the unconfigured decision (which the VAPID route turns into 503
// push_unconfigured).

import (
	"encoding/base64"
	"errors"
	"strings"
	"testing"
)

// envMap returns an EnvFunc over a map; a missing key reads as empty.
func envMap(values map[string]string) EnvFunc {
	return func(key string) string { return values[key] }
}

func TestVAPIDConfigFromEnvUnconfiguredBoots(t *testing.T) {
	config, err := ConfigFromEnv(envMap(nil))
	if err != nil {
		t.Fatalf("an empty environment failed the boot: %v", err)
	}
	if config.Configured || config.VAPID != nil {
		t.Fatalf("config = %+v, want unconfigured", config)
	}
	if config.TTL != defaultTTL || config.Urgency != urgencyDefault {
		t.Fatalf("defaults = ttl:%d urgency:%q", config.TTL, config.Urgency)
	}
}

func TestVAPIDConfigFromEnvComplete(t *testing.T) {
	publicKey, privateKey, _ := testVAPIDKeys(t)
	config, err := ConfigFromEnv(envMap(map[string]string{
		EnvVAPIDPublicKey:  publicKey,
		EnvVAPIDPrivateKey: privateKey,
		EnvVAPIDSubject:    "mailto:owner@example.test",
		EnvTTL:             "60",
		EnvUrgency:         "high",
	}))
	if err != nil {
		t.Fatalf("complete config: %v", err)
	}
	if !config.Configured || config.VAPID == nil {
		t.Fatalf("config = %+v", config)
	}
	if config.VAPID.PublicKey() != publicKey || config.VAPID.Subject() != "mailto:owner@example.test" {
		t.Fatalf("vapid projection = %q/%q", config.VAPID.PublicKey(), config.VAPID.Subject())
	}
	if config.TTL != 60 || config.Urgency != "high" {
		t.Fatalf("knobs = ttl:%d urgency:%q", config.TTL, config.Urgency)
	}
}

func TestVAPIDConfigFromEnvPartialFailsStartup(t *testing.T) {
	publicKey, privateKey, _ := testVAPIDKeys(t)
	for name, values := range map[string]map[string]string{
		"public only":  {EnvVAPIDPublicKey: publicKey},
		"private only": {EnvVAPIDPrivateKey: privateKey},
		"subject only": {EnvVAPIDSubject: "mailto:owner@example.test"},
		"no subject":   {EnvVAPIDPublicKey: publicKey, EnvVAPIDPrivateKey: privateKey},
	} {
		_, err := ConfigFromEnv(envMap(values))
		if !errors.Is(err, ErrVAPIDConfig) {
			t.Fatalf("%s err = %v, want ErrVAPIDConfig", name, err)
		}
	}
}

func TestVAPIDConfigFromEnvMalformedFailsStartup(t *testing.T) {
	publicKey, privateKey, _ := testVAPIDKeys(t)
	complete := func(public, private, subject string) map[string]string {
		return map[string]string{
			EnvVAPIDPublicKey: public, EnvVAPIDPrivateKey: private, EnvVAPIDSubject: subject,
		}
	}
	for name, values := range map[string]map[string]string{
		"padded public": complete(publicKey+"=", privateKey, "mailto:owner@example.test"),
		"short private": complete(publicKey, base64.RawURLEncoding.EncodeToString([]byte{1, 2, 3}), "mailto:owner@example.test"),
		"bad subject":   complete(publicKey, privateKey, "owner@example.test"),
		"mismatch":      complete(mustOtherPublicTest(t), privateKey, "mailto:owner@example.test"),
		"bad ttl":       {EnvTTL: "soon"},
		"negative ttl":  {EnvTTL: "-5"},
		"bad urgency":   {EnvUrgency: "urgent"},
	} {
		_, err := ConfigFromEnv(envMap(values))
		if !errors.Is(err, ErrVAPIDConfig) && !errors.Is(err, ErrVAPIDMismatch) {
			t.Fatalf("%s err = %v, want a typed config error", name, err)
		}
	}
}

// TestVAPIDConfigFromEnvDoesNotEchoSecrets pins the redaction rule at the env
// boundary too: no returned error may contain the private key value.
func TestVAPIDConfigFromEnvDoesNotEchoSecrets(t *testing.T) {
	publicKey, privateKey, _ := testVAPIDKeys(t)
	for name, values := range map[string]map[string]string{
		"missing subject": {EnvVAPIDPublicKey: publicKey, EnvVAPIDPrivateKey: privateKey},
		"padded private":  {EnvVAPIDPublicKey: publicKey, EnvVAPIDPrivateKey: privateKey + "=", EnvVAPIDSubject: "mailto:x@example.test"},
	} {
		_, err := ConfigFromEnv(envMap(values))
		if err == nil {
			t.Fatalf("%s: accepted", name)
		}
		if strings.Contains(err.Error(), privateKey) || strings.Contains(err.Error(), publicKey) {
			t.Fatalf("%s error echoes key material: %v", name, err)
		}
	}
}

// mustOtherPublicTest generates a fresh point for a config test whose private
// scalar is not the caller's: any new key pair is distinct from it.
func mustOtherPublicTest(t *testing.T) string {
	t.Helper()
	candidate, _, _ := testVAPIDKeys(t)
	return candidate
}
