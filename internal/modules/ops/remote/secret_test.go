package remote

import (
	"strings"
	"testing"
)

func TestSealRoundTripAndGeneratedKey(t *testing.T) {
	secret := []byte("test-secret")
	sealed, err := seal(secret, "s3cret-value")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(sealed, "s3cret-value") {
		t.Fatal("ciphertext contains the password")
	}
	opened, err := open(secret, sealed)
	if err != nil || opened != "s3cret-value" {
		t.Fatalf("open %q %v", opened, err)
	}
	if _, err := open([]byte("other-secret"), sealed); err == nil {
		t.Fatal("wrong key opened the secret")
	}
	privatePEM, public, fingerprint, keyType, err := generatePrivate("ed25519", "ops")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(privatePEM, "OPENSSH PRIVATE KEY") || !strings.HasPrefix(public, "ssh-ed25519 ") {
		t.Fatalf("generated key %s %s", keyType, public)
	}
	if !strings.HasPrefix(fingerprint, "SHA256:") || keyType != "ssh-ed25519" {
		t.Fatalf("fingerprint %s type %s", fingerprint, keyType)
	}
	stored, _, storedFP, storedType, err := parsePrivate(privatePEM, "")
	if err != nil {
		t.Fatal(err)
	}
	if storedFP != fingerprint || storedType != keyType || !strings.Contains(stored, "OPENSSH PRIVATE KEY") {
		t.Fatalf("reparsed %s %s", storedType, storedFP)
	}
	if _, _, _, _, err := parsePrivate(privatePEM, "wrong"); err != nil {
		t.Fatal("unencrypted key should parse without a passphrase")
	}
}
