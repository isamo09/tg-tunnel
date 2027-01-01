package general

import (
	"bufio"
	"bytes"
	"crypto/tls"
	"io"
	"net"
	"testing"
	"time"
)

func TestVideoTarget(t *testing.T) {
	const address = "172.217.119.4:443"
	for _, tc := range []struct {
		name, want string
		ech        bool
	}{
		{"rr2---sn-test.googlevideo.com", "rr2---sn-test.googlevideo.com:443", false},
		{"youtubei.googleapis.com", "youtubei.googleapis.com:443", false},
		{"notyoutube.com", address, false},
		{"www.youtube.com", address, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, b := net.Pipe()
			defer a.Close()
			defer b.Close()
			_ = a.SetDeadline(time.Now().Add(2 * time.Second))
			var sent bytes.Buffer
			if tc.ech {
				sent.Write(helloWithECH(t, tc.name))
				go a.Write(sent.Bytes())
			} else {
				go tls.Client(a, &tls.Config{ServerName: tc.name}).Handshake()
			}
			var received bytes.Buffer
			reader := bufio.NewReaderSize(io.TeeReader(b, &received), 16389)
			if got := videoTarget(b, reader, address); got != tc.want {
				t.Fatalf("got %s want %s", got, tc.want)
			}
			raw, err := reader.Peek(reader.Buffered())
			if err != nil || !bytes.Equal(raw, received.Bytes()) || len(raw) == 0 {
				t.Fatal("ClientHello changed")
			}
		})
	}
	if videoTarget(nil, nil, address) != address {
		t.Fatal("UDP address changed")
	}
}
