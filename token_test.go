package main

import (
	"bytes"
	"encoding/base64"
	"filippo.io/age/armor"
	"io"
	"strings"
	"testing"
	"time"
)

func TestTranscribedRoundTrip(t *testing.T) {
	id := syntheticID(t)
	r := id.Recipient()
	transcribe := func(token string) []byte {
		t.Helper()
		var groups, info bytes.Buffer
		if err := showToken([]byte(token), &groups, &info); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(info.String(), "checksum") {
			t.Fatal("missing transcription checksum")
		}
		return []byte(strings.ReplaceAll(groups.String(), " ", " \t\r\n"))
	}
	_, recipient, err := unpack(transcribe(pack(inviteKind, []byte(r.String()))), inviteKind)
	if err != nil {
		t.Fatal(err)
	}
	user, agent := t.TempDir(), t.TempDir()
	now := time.Now()
	req, err := start(user, "default", string(recipient), fingerprint(r), now)
	if err != nil {
		t.Fatal(err)
	}
	mistyped := bytes.Clone(req)
	if mistyped[15] == 'A' {
		mistyped[15] = 'B'
	} else {
		mistyped[15] = 'A'
	}
	if _, err := respond(agent, id, mistyped, now); err == nil || !strings.Contains(err.Error(), "checksum") {
		t.Fatal("single-letter error not detected")
	}
	proof, err := respond(agent, id, transcribe(string(req)), now)
	if err != nil {
		t.Fatal(err)
	}
	if err := finish(user, "default", string(transcribe(proof)), now); err != nil {
		t.Fatal(err)
	}
}

func TestStrictToken(t *testing.T) {
	// A URL alphabet '-' inside a valid token is data.
	token := pack(receiptKind, bytes.Repeat([]byte{0xfb}, 32))
	if !strings.Contains(token, "-") {
		t.Fatal("fixture must contain '-'")
	}
	if _, _, err := unpack([]byte(token), receiptKind); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{token + "=", token + "\u00a0", token + ".", strings.Replace(token, "-", "", 1)} {
		if _, _, err := unpack([]byte(bad), receiptKind); err == nil {
			t.Fatal("accepted malformed token")
		}
	}
	if _, _, err := unpack([]byte(token), inviteKind); err == nil {
		t.Fatal("accepted wrong token type")
	}
}

func TestRelabeledCiphertexts(t *testing.T) {
	id := syntheticID(t)
	now := time.Now()
	wire, err := encrypt(id.Recipient(), messageTag, []byte("synthetic"))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := io.ReadAll(armor.NewReader(bytes.NewReader(wire)))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := respond(t.TempDir(), id, []byte(pack(requestKind, raw)), now); err == nil {
		t.Fatal("relabeled message yielded proof")
	}
	req, err := start(t.TempDir(), "default", id.Recipient().String(), fingerprint(id.Recipient()), now)
	if err != nil {
		t.Fatal(err)
	}
	_, raw, err = unpack(req, requestKind)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	a := armor.NewWriter(&buf)
	if _, err := a.Write(raw); err != nil {
		t.Fatal(err)
	}
	if err := a.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := decrypt(id, buf.Bytes(), messageTag, maxPlain); err == nil {
		t.Fatal("relabeled challenge yielded plaintext")
	}
	// The complete token uses only the URL-safe base64 alphabet.
	if _, err := base64.RawURLEncoding.Strict().DecodeString(strings.TrimSpace(string(req))); err != nil {
		t.Fatal(err)
	}
}
