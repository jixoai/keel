package auth

import (
	"strings"
	"testing"
)

func TestMintServiceKeyFormat(t *testing.T) {
	first, err := MintServiceKey()
	if err != nil {
		t.Fatal(err)
	}
	second, err := MintServiceKey()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(first.Plaintext, ServiceKeyScheme) {
		t.Fatalf("plaintext = %q", first.Plaintext)
	}
	if len(first.Prefix) != ServiceKeyPrefixLength || !strings.HasPrefix(first.Plaintext, first.Prefix) {
		t.Fatalf("prefix = %q (len %d)", first.Prefix, len(first.Prefix))
	}
	if len(first.Hash) != 32 {
		t.Fatalf("hash length = %d", len(first.Hash))
	}
	if first.Plaintext == second.Plaintext || string(first.Hash) == string(second.Hash) {
		t.Fatal("two minted service keys collide")
	}
	if !LooksLikeServiceKey(first.Plaintext) {
		t.Fatal("a minted service key does not look like one")
	}
	if got := HashServiceKey(first.Plaintext); string(got) != string(first.Hash) {
		t.Fatal("HashServiceKey disagrees with the minted hash")
	}
}

func TestLooksLikeServiceKeyRejectsForeignShapes(t *testing.T) {
	minted, _ := MintServiceKey()
	bot, _ := MintBotKey()
	cases := []string{
		"",
		"keel_svc_",
		"keel_svc_short",
		minted.Plaintext[:len(minted.Plaintext)-1],
		minted.Plaintext + "x",
		bot.Plaintext,
		"keel_tenant_abcdefgh_" + strings.Repeat("A", 43),
		"bearer " + minted.Plaintext,
	}
	for _, value := range cases {
		if LooksLikeServiceKey(value) {
			t.Fatalf("foreign credential accepted: %q", value)
		}
	}
	if !LooksLikeServiceKey("  " + minted.Plaintext + "  ") {
		t.Fatal("surrounding whitespace was not trimmed")
	}
	// The two schemes never satisfy each other's look-alike test.
	if LooksLikeBotKey(minted.Plaintext) || LooksLikeServiceKey(bot.Plaintext) {
		t.Fatal("bot and service credential shapes overlap")
	}
}
