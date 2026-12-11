package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"

	"filippo.io/age"
)

const inviteKind = 'I'
const requestKind = 'Q'
const receiptKind = 'R'
const maxToken = 16384

// The outer checksum detects transcription errors. It is public and carries
// no authentication weight. The encrypted challenge supplies the proof.
func pack(kind byte, body []byte) string {
	raw := append([]byte{'Q', 'S', 1, kind}, body...)
	sum := sha256.Sum256(raw)
	return base64.RawURLEncoding.EncodeToString(append(raw, sum[:4]...))
}

func unpack(input []byte, expected byte) (kind byte, body []byte, err error) {
	if len(input) > maxToken {
		return 0, nil, errors.New("pairing token too long")
	}
	compact := make([]byte, 0, len(input))
	for _, c := range input {
		switch c {
		case ' ', '\t', '\n', '\r', '\v', '\f':
			continue
		default:
			compact = append(compact, c)
		}
	}
	raw, err := base64.RawURLEncoding.Strict().DecodeString(string(compact))
	if err != nil || len(raw) < 9 {
		return 0, nil, errors.New("invalid unpadded Base64URL pairing token")
	}
	end := len(raw) - 4
	sum := sha256.Sum256(raw[:end])
	if !bytes.Equal(sum[:4], raw[end:]) {
		return 0, nil, errors.New("token transcription checksum mismatch")
	}
	if string(raw[:2]) != "QS" || raw[2] != 1 {
		return 0, nil, errors.New("unsupported token version")
	}
	kind = raw[3]
	if (kind != inviteKind && kind != requestKind && kind != receiptKind) || (expected != 0 && kind != expected) {
		return 0, nil, errors.New("wrong pairing token type")
	}
	return kind, raw[4:end], nil
}

func showToken(input []byte, out, info io.Writer) error {
	kind, body, err := unpack(input, 0)
	if err != nil {
		return err
	}
	token := pack(kind, body)
	raw, _ := base64.RawURLEncoding.DecodeString(token)
	if _, err := fmt.Fprintf(info, "QuietSeal v1 type %c, transcription checksum %x\n", kind, raw[len(raw)-4:]); err != nil {
		return err
	}
	if kind == inviteKind {
		r, err := age.ParseHybridRecipient(string(body))
		if err != nil {
			return errors.New("invalid invite recipient")
		}
		fp := fingerprint(r)
		if _, err := fmt.Fprintf(info, "Recipient fingerprint %s (short %s)\n", fp, fp[:12]); err != nil {
			return err
		}
	}
	for i := 0; i < len(token); i += 8 {
		if i != 0 {
			if _, err := io.WriteString(out, " "); err != nil {
				return err
			}
		}
		if _, err := io.WriteString(out, token[i:min(i+8, len(token))]); err != nil {
			return err
		}
	}
	_, err = fmt.Fprintln(out)
	return err
}
