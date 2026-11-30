package hotrestart

import (
	"encoding/binary"
	"errors"
	"hash/crc32"
	"net"
	"testing"
)

func TestRequestFrameRoundTrip(t *testing.T) {
	token := tokenDigest("correct horse battery staple")
	frame, err := encodeRequest(token, "billing")
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	if len(frame) != requestFrameSize {
		t.Fatalf("frame length = %d, want %d", len(frame), requestFrameSize)
	}
	req, err := decodeRequest(frame)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if req.listenerID != "billing" {
		t.Fatalf("listener id = %q", req.listenerID)
	}
	if !tokenMatches(req.token, token) {
		t.Fatal("token digest did not round-trip")
	}
	if tokenMatches(req.token, tokenDigest("wrong")) {
		t.Fatal("different tokens matched")
	}
}

func TestEncodeRequestRejectsBadIDs(t *testing.T) {
	long := make([]byte, maxListenerID+1)
	for i := range long {
		long[i] = 'a'
	}
	for _, id := range []string{"", string(long), "a\x00b"} {
		if _, err := encodeRequest(tokenDigest("t"), id); err == nil {
			t.Fatalf("encode accepted listener id %q", id)
		}
	}
}

func TestDecodeRequestRejects(t *testing.T) {
	token := tokenDigest("t")
	base, err := encodeRequest(token, "billing")
	if err != nil {
		t.Fatal(err)
	}
	fixCRC := func(b []byte) []byte {
		binary.BigEndian.PutUint32(b[108:112], crc32.ChecksumIEEE(b[:108]))
		return b
	}
	tests := []struct {
		name string
		b    []byte
		want error
	}{
		{name: "short", b: base[:requestFrameSize-1], want: ErrBadFrame},
		{name: "magic", b: append([]byte("XXXXHS01"), base[8:]...), want: errBadMagic},
		{name: "version", b: func() []byte {
			b := append([]byte(nil), base...)
			b[8] = protocolVersion + 1
			return fixCRC(b)
		}(), want: errBadVersion},
		{name: "kind", b: func() []byte {
			b := append([]byte(nil), base...)
			b[9] = 9
			return fixCRC(b)
		}(), want: ErrBadFrame},
		{name: "checksum", b: func() []byte {
			b := append([]byte(nil), base...)
			b[20] ^= 0xff
			return b
		}(), want: ErrBadFrame},
		{name: "unterminated id", b: func() []byte {
			b := append([]byte(nil), base...)
			for i := 44; i < 108; i++ {
				b[i] = 'x'
			}
			return fixCRC(b)
		}(), want: ErrBadFrame},
		{name: "trailing id bytes", b: func() []byte {
			b := append([]byte(nil), base...)
			b[52] = 'x' // first byte after the NUL at 51
			return fixCRC(b)
		}(), want: ErrBadFrame},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := decodeRequest(tc.b)
			if !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
		})
	}
}

func TestStatusFor(t *testing.T) {
	if got := statusFor(errBadMagic); got != statusBadMagic {
		t.Fatalf("statusFor(bad magic) = %d", got)
	}
	if got := statusFor(errBadVersion); got != statusBadVersion {
		t.Fatalf("statusFor(bad version) = %d", got)
	}
	if got := statusFor(ErrBadFrame); got != statusBadFrame {
		t.Fatalf("statusFor(other) = %d", got)
	}
}

func TestStatusError(t *testing.T) {
	tests := []struct {
		status byte
		want   error
	}{
		{statusBadMagic, ErrBadFrame},
		{statusBadVersion, ErrBadFrame},
		{statusBadFrame, ErrBadFrame},
		{statusBadToken, ErrTokenRejected},
		{statusTokenConsumed, ErrTokenConsumed},
		{statusUnknownListener, ErrUnknownListener},
		{statusUnavailable, ErrListenerUnavailable},
		{statusFallback, ErrRebindRequired},
		{statusInternal, ErrProtocol},
	}
	for _, tc := range tests {
		if err := statusError(tc.status, "detail"); !errors.Is(err, tc.want) {
			t.Fatalf("status %d: err = %v, want %v", tc.status, err, tc.want)
		}
	}
}

func TestMessageRoundTrip(t *testing.T) {
	left, right := net.Pipe()
	defer left.Close()
	defer right.Close()
	go func() {
		_ = writeMessage(left, "diagnostic text")
	}()
	msg, err := readMessage(right)
	if err != nil {
		t.Fatalf("readMessage: %v", err)
	}
	if msg != "diagnostic text" {
		t.Fatalf("message = %q", msg)
	}
}
