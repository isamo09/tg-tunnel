// Adapted from Flowseal/tg-ws-proxy (MIT; see LICENSE).
package core

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
)

const maxPacket = 16 << 20

type route struct {
	dc          int
	media, test bool
	tag         byte
}

func parseDC(raw int16) (route, error) {
	n := int(raw)
	r := route{media: n < 0}
	if n < 0 {
		n = -n
	}
	if n >= 10000 {
		r.test = true
		n -= 10000
	}
	r.dc = n
	if r.test && n >= 1 && n <= 3 {
		return r, nil
	}
	if !r.test && ((n >= 1 && n <= 5) || n == 203) {
		return r, nil
	}
	return r, fmt.Errorf("unsupported DC %d", raw)
}

// An obfuscated2 key uses bytes 8..55; reverse all 48 bytes for the return stream.
func stream(init []byte, secret []byte, reverse bool) cipher.Stream {
	var keyiv [48]byte
	copy(keyiv[:], init[8:56])
	if reverse {
		for i, j := 0, 47; i < j; i, j = i+1, j-1 {
			keyiv[i], keyiv[j] = keyiv[j], keyiv[i]
		}
	}
	key := keyiv[:32]
	if len(secret) > 0 {
		h := sha256.New()
		h.Write(key)
		h.Write(secret)
		key = h.Sum(nil)
	}
	b, _ := aes.NewCipher(key)
	return cipher.NewCTR(b, keyiv[32:])
}

func acceptInit(init, secret []byte) (route, cipher.Stream, cipher.Stream, error) {
	if len(init) != 64 {
		return route{}, nil, nil, errors.New("invalid init size")
	}
	dec := stream(init, secret, false)
	plain := make([]byte, 64)
	dec.XORKeyStream(plain, init)
	t := plain[56]
	if (t != 0xdd && t != 0xee && t != 0xef) || !bytes.Equal(plain[56:60], bytes.Repeat([]byte{t}, 4)) {
		return route{}, nil, nil, errors.New("invalid proxy secret or transport")
	}
	r, err := parseDC(int16(binary.LittleEndian.Uint16(plain[60:62])))
	if err != nil {
		return route{}, nil, nil, err
	}
	r.tag = t
	return r, dec, stream(init, secret, true), nil
}

func makeInit(r route, secret []byte) ([]byte, cipher.Stream, cipher.Stream, error) {
	raw := make([]byte, 64)
	for {
		if _, err := rand.Read(raw); err != nil {
			return nil, nil, nil, err
		}
		p := string(raw[:4])
		if raw[0] == 0xef || p == "HEAD" || p == "POST" || p == "GET " || p == "OPTI" || p == "\xee\xee\xee\xee" || p == "\xdd\xdd\xdd\xdd" || p == "\x16\x03\x01\x02" || binary.LittleEndian.Uint32(raw[4:8]) == 0 {
			continue
		}
		break
	}
	for i := 56; i < 60; i++ {
		raw[i] = r.tag
	}
	dc := r.dc
	// Upstream test route uses /apiws_test; client test index is normalized.
	if r.media {
		dc = -dc
	}
	binary.LittleEndian.PutUint16(raw[60:62], uint16(int16(dc)))
	enc := stream(raw, secret, false)
	dec := stream(raw, secret, true)
	encrypted := make([]byte, 64)
	enc.XORKeyStream(encrypted, raw)
	copy(raw[56:], encrypted[56:])
	return raw, enc, dec, nil
}

type streamReader struct {
	r io.Reader
	s cipher.Stream
}

func (r streamReader) Read(p []byte) (int, error) {
	n, e := r.r.Read(p)
	r.s.XORKeyStream(p[:n], p[:n])
	return n, e
}

// Read one complete client-to-DC transport packet, including its length header.
// Quick-ack request bits are preserved; their presence does not change length.
func readPacket(r io.Reader, tag byte) ([]byte, error) {
	var h [4]byte
	head := 4
	var n uint32
	if tag == 0xef {
		if _, e := io.ReadFull(r, h[:1]); e != nil {
			return nil, e
		}
		head = 1
		n = uint32(h[0]&0x7f) * 4
		if h[0]&0x7f == 0x7f {
			head = 4
			if _, e := io.ReadFull(r, h[1:]); e != nil {
				return nil, e
			}
			n = (uint32(h[1]) | uint32(h[2])<<8 | uint32(h[3])<<16) * 4
		}
	} else {
		if _, e := io.ReadFull(r, h[:]); e != nil {
			return nil, e
		}
		n = binary.LittleEndian.Uint32(h[:]) & 0x7fffffff
	}
	if n == 0 || n > maxPacket {
		return nil, fmt.Errorf("invalid packet length %d", n)
	}
	p := make([]byte, head+int(n))
	copy(p, h[:head])
	_, e := io.ReadFull(r, p[head:])
	return p, e
}
