package main

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"filippo.io/age"
	"filippo.io/age/armor"
)

const challengeTag = "quietseal/pair/v1\x00"
const messageTag = "quietseal/message/v1\x00"
const lifetime = 10 * time.Minute

func digest(s string) string                    { return fmt.Sprintf("%x", sha256.Sum256([]byte(s))) }
func fingerprint(r *age.HybridRecipient) string { return digest(r.String()) }

func encrypt(r *age.HybridRecipient, tag string, data []byte) ([]byte, error) {
	var buf bytes.Buffer
	a := armor.NewWriter(&buf)
	if err := sealAge(a, r, tag, data); err != nil {
		return nil, err
	}
	if err := a.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func sealAge(dst io.Writer, r *age.HybridRecipient, tag string, data []byte) error {
	w, err := age.Encrypt(dst, r)
	if err != nil {
		return err
	}
	if _, err := io.WriteString(w, tag); err != nil {
		return err
	}
	if _, err := w.Write(data); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return nil
}

func decrypt(id *age.HybridIdentity, wire []byte, tag string, max int64) ([]byte, error) {
	return openAge(id, armor.NewReader(bytes.NewReader(wire)), tag, max)
}

func openAge(id *age.HybridIdentity, src io.Reader, tag string, max int64) ([]byte, error) {
	r, err := age.Decrypt(src, id)
	if err != nil {
		return nil, errors.New("invalid ciphertext or wrong identity")
	}
	buf, err := limited(r, int64(len(tag))+max)
	if err != nil || !bytes.HasPrefix(buf, []byte(tag)) {
		return nil, errors.New("ciphertext exceeds limit, failed authentication, or has the wrong purpose")
	}
	return buf[len(tag):], nil
}

type clientState struct {
	Recipient string
	Expected  string // SHA-256 of the expected proof, only while pending
	Expires   int64
	Paired    bool
}
type challenge struct {
	Nonce       string
	Fingerprint string
	Expires     int64
}

func state(dir string) (clientState, error) {
	var s clientState
	b, err := privateRead(filepath.Join(dir, "pair.json"), 16384)
	if err != nil {
		return s, err
	}
	if json.Unmarshal(b, &s) != nil {
		return s, errors.New("invalid pairing state")
	}
	return s, nil
}

func writeJSON(path string, v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return publish(path, data, true)
}

func identity(dir string) (*age.HybridIdentity, error) {
	data, err := privateRead(filepath.Join(dir, "identity"), 16384)
	if err != nil {
		return nil, errors.New("cannot read agent identity; check initialization and permissions")
	}
	id, err := age.ParseHybridIdentity(strings.TrimSpace(string(data)))
	if err != nil {
		return nil, errors.New("invalid agent identity")
	}
	return id, nil
}

func start(dir, recipient, pin string, now time.Time) ([]byte, error) {
	r, err := age.ParseHybridRecipient(strings.TrimSpace(recipient))
	if err != nil {
		return nil, errors.New("invalid hybrid age recipient")
	}
	if fingerprint(r) != strings.ToLower(pin) {
		return nil, errors.New("fingerprint mismatch")
	}
	s, err := state(dir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if s.Paired {
		return nil, errors.New("already paired; refusing to replace pinned recipient")
	}
	if s.Expires > now.Unix() {
		return nil, errors.New("challenge pending; retry after expiry")
	}

	var random [32]byte
	if _, err := rand.Read(random[:]); err != nil {
		return nil, err
	}
	c := challenge{hex.EncodeToString(random[:]), fingerprint(r), now.Add(lifetime).Unix()}
	payload, err := json.Marshal(c)
	if err != nil {
		return nil, err
	}
	var wire bytes.Buffer
	if err := sealAge(&wire, r, challengeTag, payload); err != nil {
		return nil, err
	}
	s = clientState{Recipient: r.String(), Expected: digest(c.Nonce), Expires: c.Expires}
	if err := writeJSON(filepath.Join(dir, "pair.json"), s); err != nil {
		return nil, err
	}
	return []byte(pack(requestKind, wire.Bytes()) + "\n"), nil
}

func respond(dir string, id *age.HybridIdentity, wire []byte, now time.Time) (string, error) {
	_, raw, err := unpack(wire, requestKind)
	if err != nil {
		return "", err
	}
	payload, err := openAge(id, bytes.NewReader(raw), challengeTag, 1024)
	if err != nil {
		return "", err
	}
	var c challenge
	if json.Unmarshal(payload, &c) != nil || c.Fingerprint != fingerprint(id.Recipient()) {
		return "", errors.New("invalid challenge or recipient fingerprint")
	}
	nonce, err := hex.DecodeString(c.Nonce)
	if err != nil || len(nonce) != 32 || hex.EncodeToString(nonce) != c.Nonce {
		return "", errors.New("invalid challenge nonce")
	}
	if c.Expires <= now.Unix() || c.Expires > now.Add(lifetime).Unix() {
		return "", errors.New("expired challenge or inconsistent clocks")
	}

	path := filepath.Join(dir, "used.json")
	used := make(map[string]int64)
	b, err := privateRead(path, 1<<20)
	if err == nil {
		if json.Unmarshal(b, &used) != nil || used == nil {
			return "", errors.New("invalid replay state")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	for k, exp := range used {
		if exp <= now.Unix() {
			delete(used, k)
		}
	}
	key := digest(c.Nonce)
	if _, ok := used[key]; ok {
		return "", errors.New("challenge already used")
	}
	if len(used) >= 4096 {
		return "", errors.New("too many active challenges")
	}
	used[key] = c.Expires
	if err := writeJSON(path, used); err != nil {
		return "", err
	}
	return pack(receiptKind, nonce), nil
}

func finish(dir, proof string, now time.Time) error {
	s, err := state(dir)
	if err != nil || s.Paired || s.Expected == "" {
		return errors.New("no pending pairing")
	}
	if s.Expires <= now.Unix() {
		return errors.New("challenge expired")
	}
	_, nonce, err := unpack([]byte(proof), receiptKind)
	if err != nil {
		return err
	}
	if len(nonce) != 32 {
		return errors.New("invalid confirmation nonce length")
	}
	hash := digest(hex.EncodeToString(nonce))
	if subtle.ConstantTimeCompare([]byte(hash), []byte(s.Expected)) != 1 {
		return errors.New("confirmation mismatch")
	}
	return writeJSON(filepath.Join(dir, "pair.json"), clientState{Recipient: s.Recipient, Paired: true})
}

func paired(dir string) (*age.HybridRecipient, error) {
	s, err := state(dir)
	if err != nil || !s.Paired {
		return nil, errors.New("pairing required")
	}
	r, err := age.ParseHybridRecipient(s.Recipient)
	if err != nil {
		return nil, errors.New("invalid pinned recipient")
	}
	return r, nil
}
