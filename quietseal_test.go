package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"filippo.io/age"
	"filippo.io/age/armor"
)

func syntheticID(t *testing.T) *age.HybridIdentity {
	t.Helper()
	id, err := age.GenerateHybridIdentity()
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestPairing(t *testing.T) {
	id := syntheticID(t)
	user, agent := t.TempDir(), t.TempDir()
	r := id.Recipient()
	now := time.Unix(1700000000, 0)
	if _, err := paired(user, "default"); err == nil {
		t.Fatal("sealed before pairing")
	}
	if _, err := start(user, "default", r.String(), strings.Repeat("0", 64), now); err == nil {
		t.Fatal("accepted wrong pin")
	}
	wire, err := start(user, "default", r.String(), fingerprint(r), now)
	if err != nil {
		t.Fatal(err)
	}
	if strings.ContainsAny(strings.TrimSpace(string(wire)), " \t\n\r") {
		t.Fatal("multiline request")
	}
	if _, err := paired(user, "default"); err == nil {
		t.Fatal("sealed pending pairing")
	}
	if _, err := start(user, "default", r.String(), fingerprint(r), now); err == nil {
		t.Fatal("replaced live challenge")
	}
	if _, err := respond(t.TempDir(), syntheticID(t), wire, now); err == nil {
		t.Fatal("wrong identity accepted")
	}
	if _, err := decrypt(id, wire, messageTag, maxPlain); err == nil {
		t.Fatal("opened challenge as message")
	}
	if _, err := respond(agent, id, wire, now.Add(lifetime)); err == nil {
		t.Fatal("agent accepted expired challenge")
	}
	proof, err := respond(agent, id, wire, now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := respond(agent, id, wire, now); err == nil {
		t.Fatal("agent replay")
	}
	if err := finish(user, "default", proof+"0", now); err == nil {
		t.Fatal("wrong proof")
	}
	if err := finish(user, "default", proof, now.Add(lifetime)); err == nil {
		t.Fatal("client accepted expired proof")
	}
	if err := finish(user, "default", proof, now); err != nil {
		t.Fatal(err)
	}
	if err := finish(user, "default", proof, now); err == nil {
		t.Fatal("client replay")
	}
	if _, err := start(user, "default", r.String(), fingerprint(r), now.Add(lifetime)); err == nil {
		t.Fatal("replaced paired recipient")
	}
	pinned, err := paired(user, "default")
	if err != nil || pinned.String() != r.String() {
		t.Fatal("lost pin")
	}
}

func TestExpiredPendingReplacement(t *testing.T) {
	id := syntheticID(t)
	user := t.TempDir()
	r := id.Recipient()
	now := time.Now()
	a, err := start(user, "default", r.String(), fingerprint(r), now)
	if err != nil {
		t.Fatal(err)
	}
	p, err := respond(t.TempDir(), id, a, now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := start(user, "default", r.String(), fingerprint(r), now.Add(lifetime)); err != nil {
		t.Fatal(err)
	}
	if err := finish(user, "default", p, now.Add(lifetime)); err == nil {
		t.Fatal("old proof accepted for new nonce")
	}
}

func TestMessageAuthentication(t *testing.T) {
	id := syntheticID(t)
	message := append([]byte("中文正文：合成验收样例。\n"), 0, 255)
	wire, err := encrypt(id.Recipient(), messageTag, message)
	if err != nil {
		t.Fatal(err)
	}
	got, err := decrypt(id, wire, messageTag, maxPlain)
	if err != nil || !bytes.Equal(message, got) {
		t.Fatal("binary round trip")
	}
	if _, err := respond(t.TempDir(), id, wire, time.Now()); err == nil {
		t.Fatal("message used as challenge")
	}
	if _, err := decrypt(syntheticID(t), wire, messageTag, maxPlain); err == nil {
		t.Fatal("wrong message identity")
	}
	raw, err := io.ReadAll(armor.NewReader(bytes.NewReader(wire)))
	if err != nil {
		t.Fatal(err)
	}
	raw[len(raw)-1] ^= 0x80
	var buf bytes.Buffer
	aw := armor.NewWriter(&buf)
	if _, err := aw.Write(raw); err != nil {
		t.Fatal(err)
	}
	if err := aw.Close(); err != nil {
		t.Fatal(err)
	}
	if plain, err := decrypt(id, buf.Bytes(), messageTag, maxPlain); err == nil || len(plain) != 0 {
		t.Fatal("tampered plaintext released")
	}
}

func TestConcurrentReplay(t *testing.T) {
	id := syntheticID(t)
	root := filepath.Join(t.TempDir(), "state")
	r := id.Recipient()
	now := time.Now()
	wire, err := start(t.TempDir(), "default", r.String(), fingerprint(r), now)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	ok := make(chan bool, 6)
	for i := 0; i < cap(ok); i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			err := locked(root, "agent", func(dir string) error {
				_, err := respond(dir, id, wire, now)
				return err
			})
			ok <- err == nil
		}()
	}
	wg.Wait()
	close(ok)
	count := 0
	for success := range ok {
		if success {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("%d responses", count)
	}
}

func TestCLI(t *testing.T) {
	root := t.TempDir()
	t.Setenv("QUIETSEAL_HOME", filepath.Join(root, "state"))
	var stdout, stderr bytes.Buffer
	call := func(args []string, b []byte) error {
		stdout.Reset()
		stderr.Reset()
		return run(args, bytes.NewReader(b), &stdout, &stderr)
	}
	if call([]string{"user", "seal", "--stdin"}, []byte("synthetic")) == nil {
		t.Fatal("unpaired CLI")
	}
	if err := call([]string{"agent", "init"}, nil); err != nil {
		t.Fatal(err)
	}
	key := stdout.String()
	pin := strings.TrimSpace(strings.TrimPrefix(stderr.String(), "SHA-256 "))
	path := filepath.Join(root, "agent.pub")
	if err := os.WriteFile(path, []byte(key), 0600); err != nil {
		t.Fatal(err)
	}
	if call([]string{"agent", "init"}, nil) == nil {
		t.Fatal("overwrote identity")
	}
	if err := call([]string{"user", "pair-start", "--invite", path, "--fingerprint", pin}, nil); err != nil {
		t.Fatal(err)
	}
	wire := bytes.Clone(stdout.Bytes())
	if err := call([]string{"agent", "respond"}, wire); err != nil {
		t.Fatal(err)
	}
	proof := bytes.Clone(stdout.Bytes())
	if err := call([]string{"user", "pair-finish"}, proof); err != nil {
		t.Fatal(err)
	}
	expected := bytes.Repeat([]byte("S"), maxPlain)
	if call([]string{"user", "seal", "--stdin"}, append(bytes.Clone(expected), 0)) == nil {
		t.Fatal("oversize")
	}
	if err := call([]string{"user", "seal", "--stdin"}, expected); err != nil {
		t.Fatal(err)
	}
	wire = bytes.Clone(stdout.Bytes())
	if err := call([]string{"agent", "open", "--out", "-"}, wire); err == nil {
		t.Fatal("plaintext stdout")
	}
	dst := filepath.Join(root, "received")
	if err := call([]string{"agent", "open", "--out", dst}, wire); err != nil {
		t.Fatal(err)
	}
	if stdout.Len() != 0 || stderr.Len() != 0 {
		t.Fatal("unexpected output while opening")
	}
	fi, err := os.Stat(dst)
	if err != nil || fi.Mode().Perm() != 0600 {
		t.Fatal("unsafe output permissions")
	}
	b, err := os.ReadFile(dst)
	if err != nil || !bytes.Equal(b, expected) {
		t.Fatal("wrong file contents")
	}
	if err := os.WriteFile(dst, []byte("KEEP"), 0600); err != nil {
		t.Fatal(err)
	}
	if call([]string{"agent", "open", "--out", dst}, wire) == nil {
		t.Fatal("overwrote file")
	}
	b, err = os.ReadFile(dst)
	if err != nil || string(b) != "KEEP" {
		t.Fatal("changed existing file")
	}
	if call([]string{"agent", "open", "--out", dst + "-bad"}, wire[:len(wire)/2]) == nil {
		t.Fatal("truncated wire")
	}
	if _, err := os.Stat(dst + "-bad"); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("created unauthenticated output")
	}
	if call([]string{"user", "seal", "--file", dst, "--stdin"}, nil) == nil {
		t.Fatal("conflicting input")
	}
	if call([]string{"user", "seal", "--file", dst, "--out", dst}, nil) == nil {
		t.Fatal("overwrote input")
	}
	for _, p := range []string{"agent/identity", "agent/used.json", "user/pair.json"} {
		fi, err := os.Stat(filepath.Join(root, "state", p))
		if err != nil || fi.Mode().Perm() != 0600 {
			t.Fatal(fmt.Sprint("unsafe mode ", p))
		}
	}
	priv := filepath.Join(root, "state", "agent", "identity")
	if err := os.Chmod(priv, 0644); err != nil {
		t.Fatal(err)
	}
	if call([]string{"agent", "public"}, nil) == nil {
		t.Fatal("accepted exposed identity")
	}
}
